//go:build wasip1 && wasm

// Command poundcontrol-wasm builds a native PoundControl WebAssembly (.wasm) plugin
// adhering to PoundControl's WASM Plugin ABI (pc_alloc, pc_free, pc_manifest,
// pc_on_start, pc_handle_event, pc_on_timer, pc_on_global_settings,
// pc_on_config_action, pc_register_actions, pc_set_dynamic_options).
//
// Build with:
//
//	GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o build/bin/poundcontrol-towncrier.wasm .
package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"unsafe"
)

//go:wasmimport poundcontrol pc_update_visual
func pcUpdateVisual(ctxPtr, ctxLen, patchPtr, patchLen uint32) int32

//go:wasmimport poundcontrol pc_get_global_settings
func pcGetGlobalSettings(outPtr, outCap uint32) int32

//go:wasmimport poundcontrol pc_save_global_settings
func pcSaveGlobalSettings(jsonPtr, jsonLen uint32) int32

//go:wasmimport poundcontrol pc_log
func pcLog(msgPtr, msgLen uint32)

//go:wasmimport poundcontrol pc_http_request
func pcHTTPRequest(reqPtr, reqLen, respPtr, respCap uint32) int32

//go:wasmimport poundcontrol pc_set_timer
func pcSetTimer(idPtr, idLen, ctxPtr, ctxLen, intervalMs uint32) int32

//go:wasmimport poundcontrol pc_register_actions
func pcRegisterActions(actionsPtr, actionsLen uint32) int32

//go:wasmimport poundcontrol pc_set_dynamic_options
func pcSetDynamicOptions(keyPtr, keyLen, optsPtr, optsLen uint32) int32

const pluginUUID = "com.github.mrpoundsign.towncrier.wasm"

// PluginVersion is overridden at build time via -ldflags "-X main.PluginVersion=...".
var PluginVersion = "0.6.0"

func (cs catalogState) clone() catalogState {
	out := newCatalogState()
	maps.Copy(out.targets, cs.targets)
	maps.Copy(out.botByID, cs.botByID)
	maps.Copy(out.botByName, cs.botByName)
	maps.Copy(out.unifiedPlugins, cs.unifiedPlugins)
	maps.Copy(out.pluginNames, cs.pluginNames)
	for pid, m := range cs.pluginActionsByID {
		cp := make(map[string]dynTarget, len(m))
		maps.Copy(cp, m)
		out.pluginActionsByID[pid] = cp
	}
	for pid, m := range cs.pluginActionsByName {
		cp := make(map[string]dynTarget, len(m))
		maps.Copy(cp, m)
		out.pluginActionsByName[pid] = cp
	}
	return out
}

func pluginArgsFromSlotSettings(settings map[string]any) map[string]string {
	out := make(map[string]string, len(settings))
	for k, v := range settings {
		cleanKey := strings.TrimSpace(k)
		if cleanKey == "" || v == nil {
			continue
		}
		out[cleanKey] = settingValueToString(v)
	}
	return out
}

func singleEncoderActionID(byID map[string]dynTarget) string {
	found := ""
	for _, t := range byID {
		for _, c := range t.Controllers {
			if strings.EqualFold(c, "Encoder") {
				if found != "" {
					return ""
				}
				found = t.ActionID
				break
			}
		}
	}
	return found
}

type globalSettings struct {
	Host  string
	Port  int
	Token string
}

type actionEvent struct {
	Event      string         `json:"event"`
	Context    string         `json:"context"`
	Action     string         `json:"action"`
	Controller string         `json:"controller"`
	Settings   map[string]any `json:"settings"`
	Ticks      int            `json:"ticks"`
}

type configActionEvent struct {
	Action   string         `json:"action"`
	Settings map[string]any `json:"settings"`
}

type httpResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
	Error   string            `json:"error"`
}

type statusResponse struct {
	Ok    bool   `json:"ok"`
	Error string `json:"error"`
	State *struct {
		TtsEnabled     bool    `json:"ttsEnabled"`
		OutputMode     string  `json:"outputMode"`
		SpeakingActive bool    `json:"speakingActive"`
		Paused         bool    `json:"paused"`
		Panicked       bool    `json:"panicked"`
		QueueDepth     int     `json:"queueDepth"`
		Volume         float64 `json:"volume"`
	} `json:"state"`
}

var (
	allocMu     sync.Mutex
	allocations = make(map[uint32][]byte)

	pollMu sync.Mutex

	mu                sync.Mutex
	slots             = make(map[string]*slotInstance)
	lastSlotPatch     = make(map[string]string)
	catState          = newCatalogState()
	lastActionSig     string
	lastBotOptsSig    string
	botOptsSynced     bool
	lastPluginOptsSig = make(map[string]string)
	gSettings         globalSettings
	gHydrated         bool
	timerArmed        bool
	currentPollMs     uint32
	offlineFailures   int
	onlinePollTicks   uint64
	catalogSynced     bool
	lastOnline        bool
	lastStateRef      = &statusResponse{}
)

//go:wasmexport pc_alloc
func pcAlloc(size uint32) uint32 {
	if size == 0 {
		size = 1
	}
	buf := make([]byte, size)
	ptr := uint32(uintptr(unsafe.Pointer(&buf[0])))
	allocMu.Lock()
	allocations[ptr] = buf
	allocMu.Unlock()
	return ptr
}

//go:wasmexport pc_free
func pcFree(ptr uint32) {
	allocMu.Lock()
	delete(allocations, ptr)
	allocMu.Unlock()
}

func bytesPtrLen(b []byte) (uint32, uint32) {
	if len(b) == 0 {
		return 0, 0
	}
	return uint32(uintptr(unsafe.Pointer(&b[0]))), uint32(len(b))
}

func readGuestInput(ptr, length uint32) []byte {
	allocMu.Lock()
	buf := allocations[ptr]
	allocMu.Unlock()
	if len(buf) < int(length) {
		return nil
	}
	cp := make([]byte, length)
	copy(cp, buf[:length])
	return cp
}

func returnHostString(s string) uint64 {
	raw := []byte(s)
	ptr := pcAlloc(uint32(len(raw)))
	allocMu.Lock()
	copy(allocations[ptr], raw)
	allocMu.Unlock()
	return (uint64(ptr) << 32) | uint64(len(raw))
}

func hostLog(msg string) {
	raw := []byte(msg)
	p, l := bytesPtrLen(raw)
	pcLog(p, l)
}

func callHostDynamicBuffer(invoke func(ptr, cap uint32) int32) ([]byte, bool) {
	capBytes := uint32(8192)
	buf := make([]byte, capBytes)
	p, _ := bytesPtrLen(buf)
	n := invoke(p, capBytes)
	if n >= 0 {
		return buf[:n], true
	}
	if n < -1 {
		needed := uint32(-n)
		if needed > 4*1024*1024 {
			return nil, false
		}
		buf = make([]byte, needed)
		p, _ = bytesPtrLen(buf)
		n = invoke(p, needed)
		if n >= 0 {
			return buf[:n], true
		}
	}
	return nil, false
}

func hydrateGlobalSettings(force bool) globalSettings {
	mu.Lock()
	if gHydrated && !force {
		gs := gSettings
		mu.Unlock()
		return gs
	}
	mu.Unlock()

	raw, ok := callHostDynamicBuffer(pcGetGlobalSettings)
	gs := globalSettings{Host: "127.0.0.1", Port: 8765}
	if ok && len(raw) > 0 {
		var m map[string]any
		if json.Unmarshal(raw, &m) == nil {
			gs = parseGlobalMap(m)
		}
	}

	mu.Lock()
	gSettings = gs
	gHydrated = true
	mu.Unlock()
	return gs
}

func parseGlobalMap(m map[string]any) globalSettings {
	gs := globalSettings{Host: "127.0.0.1", Port: 8765}
	if h, ok := m["host"].(string); ok && strings.TrimSpace(h) != "" {
		gs.Host = strings.TrimSpace(h)
	}
	switch pv := m["port"].(type) {
	case float64:
		if int(pv) > 0 && int(pv) <= 65535 {
			gs.Port = int(pv)
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(pv)); err == nil && n > 0 && n <= 65535 {
			gs.Port = n
		}
	}
	if tok, ok := m["token"].(string); ok {
		gs.Token = strings.TrimSpace(tok)
	}
	return gs
}

func doHTTP(method, path string, body any, gs globalSettings) (httpResponse, error) {
	var bodyStr string
	headers := map[string]string{}
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return httpResponse{}, err
		}
		bodyStr = string(b)
		headers["Content-Type"] = "application/json"
	}
	if gs.Token != "" {
		headers["Authorization"] = "Bearer " + gs.Token
	}

	reqObj := map[string]any{
		"method":    method,
		"url":       fmt.Sprintf("http://%s:%d%s", gs.Host, gs.Port, path),
		"headers":   headers,
		"body":      bodyStr,
		"timeoutMs": 5000,
	}
	reqBytes, _ := json.Marshal(reqObj)
	rp, rl := bytesPtrLen(reqBytes)

	respBytes, ok := callHostDynamicBuffer(func(outPtr, outCap uint32) int32 {
		return pcHTTPRequest(rp, rl, outPtr, outCap)
	})
	if !ok {
		return httpResponse{}, fmt.Errorf("pc_http_request failed")
	}
	var out httpResponse
	if err := json.Unmarshal(respBytes, &out); err != nil {
		return httpResponse{}, err
	}
	if out.Error != "" {
		return out, fmt.Errorf("%s", out.Error)
	}
	return out, nil
}

func syncPollTimerLocked(desiredMs uint32) {
	if timerArmed && currentPollMs == desiredMs {
		return
	}
	timerArmed = true
	currentPollMs = desiredMs
	id := []byte("poll-state")
	ip, il := bytesPtrLen(id)
	pcSetTimer(ip, il, 0, 0, desiredMs)
}

func hasDynamicSlotLocked() bool {
	for _, s := range slots {
		if s == nil {
			continue
		}
		if s.Action == actBotAction || s.Action == actDynamic ||
			strings.HasPrefix(s.Action, dynPluginPrefix) ||
			strings.HasPrefix(s.Action, dynBotPrefix) {
			return true
		}
	}
	return false
}

func updateVisualPatch(ctxID string, patch map[string]any) {
	pBytes, _ := json.Marshal(patch)
	_, hasFlash := patch["flash"]
	if !hasFlash {
		sig := string(pBytes)
		mu.Lock()
		if lastSlotPatch[ctxID] == sig {
			mu.Unlock()
			return
		}
		lastSlotPatch[ctxID] = sig
		mu.Unlock()
	}
	cBytes := []byte(ctxID)
	cp, cl := bytesPtrLen(cBytes)
	pp, pl := bytesPtrLen(pBytes)
	pcUpdateVisual(cp, cl, pp, pl)
}

func attachWatchFeedback(patch map[string]any, label, sublabel string) {
	lbl := strings.TrimSpace(label)
	sub := strings.TrimSpace(sublabel)
	if lbl == "" && sub == "" {
		return
	}
	fb, _ := patch["feedback"].(map[string]any)
	if fb == nil {
		fb = map[string]any{}
		patch["feedback"] = fb
	}
	if lbl != "" {
		fb["label"] = lbl
	}
	if sub != "" {
		fb["sublabel"] = sub
	}
}

func updateSlotVisual(s *slotInstance, online bool, title, subtitle, color, imageURI, flash string, pct *int) {
	if s == nil {
		return
	}
	bgColor := "#0F172A"
	if !online {
		bgColor = "#18181B"
	}
	patch := map[string]any{
		"color":           color,
		"backgroundColor": bgColor,
	}
	isEncoder := strings.EqualFold(s.Controller, "Encoder")
	if isEncoder || imageURI == "" {
		patch["title"] = title
		patch["subtitle"] = subtitle
	} else {
		attachWatchFeedback(patch, title, subtitle)
	}
	if imageURI != "" {
		patch["image"] = imageURI
	}
	if flash != "" {
		patch["flash"] = flash
	}
	if pct != nil && isEncoder {
		fb, _ := patch["feedback"].(map[string]any)
		if fb == nil {
			fb = map[string]any{}
			patch["feedback"] = fb
		}
		fb["value"] = fmt.Sprintf("%d%%", *pct)
		fb["indicator"] = map[string]any{"value": *pct}
	}
	updateVisualPatch(s.Context, patch)
}

func renderSlot(s *slotInstance, online bool, st *statusResponse, target *dynTarget, pluginDisplayName string) {
	if s == nil {
		return
	}
	switch s.Action {
	case actMode:
		if !online {
			updateSlotVisual(s, false, "TTS MODE", "OFFLINE", "#3F3F46", renderOfflineSVG("TTS MODE"), "", nil)
			return
		}
		mode := "ALWAYS ON"
		color := "#38BDF8"
		if st != nil && st.State != nil {
			switch st.State.OutputMode {
			case "TTS_OUTPUT_MODE_AUTO_IDLE":
				mode = "AUTO-AFK"
				if st.State.SpeakingActive {
					color = "#22C55E"
				} else {
					color = "#F59E0B"
				}
			case "TTS_OUTPUT_MODE_ALWAYS_OFF":
				mode = "ALWAYS OFF"
				color = "#64748B"
			}
		}
		updateSlotVisual(s, true, "TTS MODE", mode, color, renderModeSVG(mode, color), "", nil)

	case actPanic:
		if !online {
			updateSlotVisual(s, false, "PANIC", "OFFLINE", "#3F3F46", renderOfflineSVG("PANIC"), "", nil)
			return
		}
		panicked := st != nil && st.State != nil && st.State.Panicked
		if panicked {
			updateSlotVisual(s, true, "PANIC", "MUTED", "#EF4444", renderPanicSVG(true), "", nil)
		} else {
			updateSlotVisual(s, true, "AUDIO", "SAFE", "#22C55E", renderPanicSVG(false), "", nil)
		}

	case actQueue:
		if !online {
			updateSlotVisual(s, false, "QUEUE", "OFFLINE", "#3F3F46", renderOfflineSVG("QUEUE"), "", nil)
			return
		}
		paused := st != nil && st.State != nil && st.State.Paused
		depth := 0
		if st != nil && st.State != nil {
			depth = st.State.QueueDepth
		}
		color := "#38BDF8"
		sub := fmt.Sprintf("Q:%d LIVE", depth)
		if paused {
			color = "#F59E0B"
			sub = fmt.Sprintf("Q:%d PAUSE", depth)
		}
		updateSlotVisual(s, true, "QUEUE", sub, color, renderQueueSVG(sub, color, paused), "", nil)

	case actSpeak:
		lbl := strSetting(s.Settings, "label", "SPEAK")
		if !online {
			updateSlotVisual(s, false, "SPEAK", "OFFLINE", "#3F3F46", renderOfflineSVG(lbl), "", nil)
			return
		}
		updateSlotVisual(s, true, "TOWNCRIER", lbl, "#38BDF8", renderSpeakSVG(lbl), "", nil)

	case actVolume:
		if !online {
			pct := 0
			updateSlotVisual(s, false, "VOLUME", "OFFLINE", "#3F3F46", renderOfflineSVG("TTS VOL"), "", &pct)
			return
		}
		pct := 80
		if st != nil && st.State != nil {
			pct = int(st.State.Volume*100 + 0.5)
		}
		updateSlotVisual(s, true, "VOLUME", fmt.Sprintf("%d%%", pct), "#38BDF8", renderVolumeSVG(pct), "", &pct)

	case actDynamic:
		tType := strings.ToUpper(strSetting(s.Settings, "targetType", "plugin"))
		lbl := strSetting(s.Settings, "label", strSetting(s.Settings, "actionId", "ACTION"))
		if tType == "BOT" && target != nil {
			renderDynamicTargetSlot(s, online, target)
			return
		}
		if !online {
			updateSlotVisual(s, false, "ACTION", "OFFLINE", "#3F3F46", renderOfflineSVG(lbl), "", nil)
			return
		}
		color := "#34D399"
		title := "PLUGIN"
		if tType == "BOT" {
			color = "#A855F7"
			title = "BOT"
		}
		updateSlotVisual(s, true, title, lbl, color, renderGenericDynamicSVG(title, lbl, color), "", nil)

	case actBotAction:
		ref := strSetting(s.Settings, "actionId", "")
		if target != nil {
			renderDynamicTargetSlot(s, online, target)
			return
		}
		if ref == "" {
			if !online {
				updateSlotVisual(s, false, "BOT ACTION", "OFFLINE", "#3F3F46", renderOfflineSVG("BOT ACTION"), "", nil)
				return
			}
			updateSlotVisual(s, true, "BOT ACTION", "SELECT ACTION", "#38BDF8", renderGenericDynamicSVG("BOT ACTION", "SELECT", "#38BDF8"), "", nil)
			return
		}
		if !online {
			updateSlotVisual(s, false, ref, "OFFLINE", "#3F3F46", renderOfflineSVG(ref), "", nil)
			return
		}
		updateSlotVisual(s, true, ref, "BOT", "#38BDF8", renderBotActionSVG(ref, true), "", nil)

	default:
		if target != nil {
			renderDynamicTargetSlot(s, online, target)
			return
		}
		if pluginDisplayName != "" {
			ref := strSetting(s.Settings, "actionId", "")
			if !online {
				lbl := ref
				if lbl == "" {
					lbl = pluginDisplayName
				}
				updateSlotVisual(s, false, lbl, "OFFLINE", "#3F3F46", renderOfflineSVG(lbl), "", nil)
				return
			}
			if ref == "" {
				updateSlotVisual(s, true, pluginDisplayName, "SELECT ACTION", "#34D399", renderGenericDynamicSVG(pluginDisplayName, "SELECT", "#34D399"), "", nil)
				return
			}
			updateSlotVisual(s, true, pluginDisplayName, ref, "#34D399", renderGenericDynamicSVG(pluginDisplayName, ref, "#34D399"), "", nil)
			return
		}
		if strings.HasPrefix(s.Action, dynPluginPrefix) || strings.HasPrefix(s.Action, dynBotPrefix) {
			updateSlotVisual(s, false, "OFFLINE", "CONNECT", "#3F3F46", renderOfflineSVG("TownCrier"), "", nil)
		}
	}
}

func renderDynamicTargetSlot(s *slotInstance, online bool, target *dynTarget) {
	if s == nil {
		return
	}
	ctxID := s.Context
	isEncoder := strings.EqualFold(s.Controller, "Encoder")
	if !online {
		label := target.DefaultTitle
		if label == "" {
			label = target.DisplayName
		}
		patch := map[string]any{
			"color":           "#3F3F46",
			"backgroundColor": "#18181B",
			"image":           renderOfflineSVG(label),
			"state":           0,
		}
		if isEncoder {
			patch["title"] = label
			patch["subtitle"] = "OFFLINE"
		} else {
			attachWatchFeedback(patch, label, "OFFLINE")
		}
		updateVisualPatch(ctxID, patch)
		return
	}

	v := target.Visual
	title := target.DefaultTitle
	color := target.DefaultColor
	img := target.DefaultImage
	if v != nil {
		patch := map[string]any{
			"state": v.State,
		}
		if v.Title != "" {
			title = v.Title
		}
		if v.Color != "" {
			color = v.Color
		}
		if color != "" {
			patch["color"] = color
		}
		if v.BackgroundColor != "" {
			patch["backgroundColor"] = v.BackgroundColor
		} else {
			patch["backgroundColor"] = "#0F172A"
		}
		if v.Image != "" {
			img = v.Image
		}
		if img == "" {
			if target.Kind == "bot" {
				img = renderBotActionSVG(title, true)
			} else {
				img = renderGenericDynamicSVG(target.ActionID, target.DefaultTitle, color)
			}
		}
		patch["image"] = img
		omitText := !isEncoder && (target.HideTitle || strings.HasPrefix(img, "data:image/"))
		if !omitText {
			if title != "" {
				patch["title"] = title
			}
			if v.Subtitle != "" {
				patch["subtitle"] = v.Subtitle
			}
		} else {
			attachWatchFeedback(patch, title, v.Subtitle)
		}
		if isEncoder && (v.HasProgress || v.FeedbackValue != "") {
			fbVal := v.FeedbackValue
			if fbVal == "" {
				fbVal = title
			}
			fb, _ := patch["feedback"].(map[string]any)
			if fb == nil {
				fb = map[string]any{}
				patch["feedback"] = fb
			}
			fb["value"] = fbVal
			if v.HasProgress {
				fb["indicator"] = map[string]any{"value": v.ProgressPercent}
			}
		}
		updateVisualPatch(ctxID, patch)
		return
	}

	if img == "" {
		if target.Kind == "bot" {
			img = renderBotActionSVG(title, true)
		} else {
			img = renderGenericDynamicSVG(target.ActionID, title, color)
		}
	}
	patch := map[string]any{
		"color":           color,
		"backgroundColor": "#0F172A",
		"image":           img,
		"state":           0,
	}
	sub := ""
	if target.Kind == "bot" {
		sub = "BOT"
	}
	if isEncoder || (!target.HideTitle && !strings.HasPrefix(img, "data:image/")) {
		patch["title"] = title
		if sub != "" {
			patch["subtitle"] = sub
		}
	} else {
		attachWatchFeedback(patch, title, sub)
	}
	updateVisualPatch(ctxID, patch)
}

func numSetting(m map[string]any, key string, fallback float64) float64 {
	if m == nil {
		return fallback
	}
	switch v := m[key].(type) {
	case float64:
		return v
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			return f
		}
	}
	return fallback
}

//go:wasmexport pc_manifest
func pcManifest() uint64 {
	manifest := map[string]any{
		"uuid":        pluginUUID,
		"name":        "TownCrier & Plugins",
		"version":     strings.TrimPrefix(strings.TrimSpace(PluginVersion), "v"),
		"author":      "mrpoundsign",
		"description": "Control TownCrier neural TTS, Panic Mute, Bot Actions, and installed Plugins (such as CrowdDJ, GoXLR, and SVGTuber) as unified actions & dials.",
		"permissions": map[string]any{
			"allowedHosts": []string{"127.0.0.1:8765", "localhost:8765"},
		},
		"globalSettingsSchema": []map[string]any{
			{"key": "host", "label": "TownCrier Host", "type": "text", "section": "General", "default": "127.0.0.1"},
			{"key": "port", "label": "Control API Port", "type": "number", "section": "General", "default": 8765},
			{"key": "token", "label": "API Bearer Token", "type": "password", "section": "General", "placeholder": "Optional — only needed if Auth Token is set in TownCrier"},
			{"key": "refreshActions", "label": "Discover Live Bot & Plugin Actions", "type": "button", "section": "General", "default": map[string]any{"label": "Refresh Actions from TownCrier"}},
			{"key": "discoveredActions", "label": "Available Bot & Plugin Action IDs", "type": "info", "section": "General", "default": "Each TownCrier plugin registers as one action with a searchable Action dropdown, and exported Bot Actions populate 'Run Bot Action' when connected."},
		},
		"actions": builtinGuestActions(),
	}
	raw, _ := json.Marshal(manifest)
	return returnHostString(string(raw))
}

//go:wasmexport pc_on_start
func pcOnStart() int32 {
	gs := hydrateGlobalSettings(false)
	mu.Lock()
	syncPollTimerLocked(pollIntervalActiveMs)
	mu.Unlock()
	pollAndSync(gs, true)
	return 0
}

//go:wasmexport pc_handle_event
func pcHandleEvent(ptr, length uint32) int32 {
	raw := readGuestInput(ptr, length)
	if len(raw) == 0 {
		return -1
	}
	var ev actionEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		return -2
	}

	gs := hydrateGlobalSettings(false)

	switch ev.Event {
	case "willAppear", "didReceiveSettings":
		mu.Lock()
		inst := &slotInstance{
			Context:    ev.Context,
			Action:     ev.Action,
			Controller: ev.Controller,
			Settings:   ev.Settings,
		}
		slots[ev.Context] = inst
		delete(lastSlotPatch, ev.Context)
		syncPollTimerLocked(nextPollIntervalMs(lastOnline, offlineFailures, len(slots)))
		online := lastOnline
		st := lastStateRef
		targetPtr := resolveSlotTargetInCatalog(inst, catState)
		pluginName := pluginNameForActionLocked(inst.Action)
		mu.Unlock()
		renderSlot(inst, online, st, targetPtr, pluginName)
		return 0

	case "willDisappear":
		mu.Lock()
		delete(slots, ev.Context)
		delete(lastSlotPatch, ev.Context)
		syncPollTimerLocked(nextPollIntervalMs(lastOnline, offlineFailures, len(slots)))
		mu.Unlock()
		return 0

	case "keyDown", "dialPress":
		return handlePress(ev, gs)

	case "dialRotate":
		return handleDialRotate(ev, gs)
	}
	return 0
}

func pluginNameForActionLocked(actionUUID string) string {
	if pid, ok := catState.unifiedPlugins[actionUUID]; ok {
		if name := catState.pluginNames[pid]; name != "" {
			return name
		}
		return pid
	}
	return ""
}

func handleDialRotate(ev actionEvent, gs globalSettings) int32 {
	if ev.Ticks == 0 {
		return 0
	}
	if ev.Action == actVolume {
		step := numSetting(ev.Settings, "step", 5)
		delta := (float64(ev.Ticks) * step) / 100.0
		resp, err := doHTTP("POST", "/api/volume", map[string]any{"delta": delta}, gs)
		if err == nil && resp.Status >= 200 && resp.Status < 300 {
			applyStatusAndRefresh(resp.Body, gs)
			return 0
		}
		return -3
	}

	mu.Lock()
	target, isLegacy := catState.targets[ev.Action]
	pluginUUID, isUnified := catState.unifiedPlugins[ev.Action]
	var resolvedActionID string
	var args map[string]string
	if isUnified {
		actionRef := strSetting(ev.Settings, "actionId", "")
		if t, ok := lookupPluginActionTarget(pluginUUID, actionRef, catState); ok {
			resolvedActionID = t.ActionID
		} else if actionRef != "" {
			resolvedActionID = actionRef
		} else {
			resolvedActionID = singleEncoderActionID(catState.pluginActionsByID[pluginUUID])
		}
		args = extractUnifiedPluginArgs(resolvedActionID, ev.Settings)
	}
	mu.Unlock()

	delta := float64(ev.Ticks) * 0.05
	if isUnified {
		if resolvedActionID == "" {
			return 0
		}
		args["delta"] = fmt.Sprintf("%.2f", delta)
		resp, err := doHTTP("POST", "/api/plugins/run", map[string]any{
			"plugin_uuid": pluginUUID,
			"action_id":   resolvedActionID,
			"args":        args,
		}, gs)
		if err != nil || resp.Status < 200 || resp.Status >= 300 {
			hostLog(fmt.Sprintf("Unified dial rotate %s (%s) failed: err=%v status=%d", ev.Action, resolvedActionID, err, resp.Status))
			return -3
		}
		pollAndSync(gs, false)
		return 0
	}

	if !isLegacy || target.Kind != "plugin" {
		return 0
	}

	legacyArgs := pluginArgsFromSlotSettings(ev.Settings)
	if legacyArgs == nil {
		legacyArgs = make(map[string]string, 1)
	}
	legacyArgs["delta"] = fmt.Sprintf("%.2f", delta)
	resp, err := doHTTP("POST", "/api/plugins/run", map[string]any{
		"plugin_uuid": target.PluginUUID,
		"action_id":   target.ActionID,
		"args":        legacyArgs,
	}, gs)
	if err != nil || resp.Status < 200 || resp.Status >= 300 {
		hostLog(fmt.Sprintf("Dial rotate %s failed: err=%v status=%d", ev.Action, err, resp.Status))
		return -3
	}
	pollAndSync(gs, false)
	return 0
}

func parseOptionalArgsJSON(rawArgs string) (map[string]string, error) {
	trimmed := strings.TrimSpace(rawArgs)
	if trimmed == "" {
		return map[string]string{}, nil
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		return nil, err
	}
	args := make(map[string]string, len(parsed))
	for k, v := range parsed {
		args[k] = fmt.Sprint(v)
	}
	return args, nil
}

func pushDynamicOptions(key string, opts []selectOption) {
	if opts == nil {
		opts = []selectOption{}
	}
	optsBytes, err := json.Marshal(opts)
	if err != nil {
		return
	}
	keyBytes := []byte(key)
	kp, kl := bytesPtrLen(keyBytes)
	op, ol := bytesPtrLen(optsBytes)
	if rc := pcSetDynamicOptions(kp, kl, op, ol); rc != 0 {
		hostLog(fmt.Sprintf("pc_set_dynamic_options(%s) returned %d", key, rc))
	}
}

func handlePress(ev actionEvent, gs globalSettings) int32 {
	mu.Lock()
	pluginUUID, isUnified := catState.unifiedPlugins[ev.Action]
	var unifiedActionID string
	if isUnified {
		actionRef := strSetting(ev.Settings, "actionId", "")
		if t, ok := lookupPluginActionTarget(pluginUUID, actionRef, catState); ok {
			unifiedActionID = t.ActionID
		} else {
			unifiedActionID = actionRef
		}
	}
	target, isDynTarget := catState.targets[ev.Action]
	mu.Unlock()

	if isUnified {
		if unifiedActionID == "" {
			updateSlotVisual(&slotInstance{Context: ev.Context, Action: ev.Action, Controller: ev.Controller}, true, "MISSING", "SET ACTION", "#EF4444", renderGenericDynamicSVG("MISSING", "SET ACTION", "#EF4444"), "alert", nil)
			return -4
		}
		args := extractUnifiedPluginArgs(unifiedActionID, ev.Settings)
		if ev.Event == "dialPress" {
			args["mute_toggle"] = "true"
		}
		resp, err := doHTTP("POST", "/api/plugins/run", map[string]any{
			"plugin_uuid": pluginUUID,
			"action_id":   unifiedActionID,
			"args":        args,
		}, gs)
		if err != nil || resp.Status < 200 || resp.Status >= 300 {
			hostLog(fmt.Sprintf("Unified plugin action %s (%s) failed: err=%v status=%d body=%s", ev.Action, unifiedActionID, err, resp.Status, resp.Body))
			updateVisualPatch(ev.Context, map[string]any{"flash": "alert"})
			return -6
		}
		pollAndSync(gs, false)
		return 0
	}

	if isDynTarget {
		var (
			path string
			body map[string]any
		)
		if target.Kind == "bot" {
			path = "/api/bot/run"
			body = map[string]any{"action_id": target.ActionID}
		} else {
			args := pluginArgsFromSlotSettings(ev.Settings)
			if ev.Event == "dialPress" {
				if args == nil {
					args = make(map[string]string, 1)
				}
				args["mute_toggle"] = "true"
			}
			path = "/api/plugins/run"
			body = map[string]any{
				"plugin_uuid": target.PluginUUID,
				"action_id":   target.ActionID,
				"args":        args,
			}
		}
		resp, err := doHTTP("POST", path, body, gs)
		if err != nil || resp.Status < 200 || resp.Status >= 300 {
			hostLog(fmt.Sprintf("Dynamic action %s failed: err=%v status=%d body=%s", ev.Action, err, resp.Status, resp.Body))
			updateVisualPatch(ev.Context, map[string]any{"flash": "alert"})
			return -6
		}
		if target.Kind == "bot" {
			updateVisualPatch(ev.Context, map[string]any{"flash": "ok"})
		}
		pollAndSync(gs, false)
		return 0
	}

	if actionID, ok := strings.CutPrefix(ev.Action, dynBotPrefix); ok {
		resp, err := doHTTP("POST", "/api/bot/run", map[string]any{"action_id": actionID}, gs)
		if err != nil || resp.Status < 200 || resp.Status >= 300 {
			hostLog(fmt.Sprintf("Legacy bot action %s failed: err=%v status=%d body=%s", ev.Action, err, resp.Status, resp.Body))
			updateVisualPatch(ev.Context, map[string]any{"flash": "alert"})
			return -6
		}
		updateVisualPatch(ev.Context, map[string]any{"flash": "ok"})
		pollAndSync(gs, false)
		return 0
	}

	var (
		path string
		body map[string]any
	)
	switch ev.Action {
	case actMode:
		mode := strSetting(ev.Settings, "targetMode", "cycle")
		if mode == "cycle" {
			path = "/api/mode"
			body = map[string]any{"action": "cycle"}
		} else {
			path = "/api/mode"
			body = map[string]any{"mode": mode}
		}
	case actPanic:
		op := strSetting(ev.Settings, "operation", "toggle")
		path = "/api/panic"
		body = map[string]any{"action": op}
	case actQueue:
		op := strSetting(ev.Settings, "queueOperation", "toggle_pause")
		if op == "toggle_pause" {
			mu.Lock()
			paused := lastStateRef != nil && lastStateRef.State != nil && lastStateRef.State.Paused
			mu.Unlock()
			if paused {
				op = "resume"
			} else {
				op = "pause"
			}
		}
		path = "/api/queue"
		body = map[string]any{"action": op}
	case actSpeak:
		path = "/api/speak"
		body = map[string]any{
			"text":     strSetting(ev.Settings, "text", "Hello chat!"),
			"voice_id": strSetting(ev.Settings, "voiceId", ""),
			"speed":    numSetting(ev.Settings, "speed", 1.0),
		}
	case actVolume:
		step := numSetting(ev.Settings, "step", 5)
		path = "/api/volume"
		body = map[string]any{"delta": step / 100.0}
	case actBotAction:
		actionRef := strSetting(ev.Settings, "actionId", "")
		if actionRef == "" {
			updateSlotVisual(&slotInstance{Context: ev.Context, Action: ev.Action, Controller: ev.Controller}, true, "MISSING", "SET ACTION", "#EF4444", renderGenericDynamicSVG("MISSING", "SET ACTION", "#EF4444"), "alert", nil)
			return -4
		}
		args, err := parseOptionalArgsJSON(strSetting(ev.Settings, "argsJson", ""))
		if err != nil {
			updateSlotVisual(&slotInstance{Context: ev.Context, Action: ev.Action, Controller: ev.Controller}, true, "BAD JSON", "ARGS", "#EF4444", renderGenericDynamicSVG("BAD JSON", "ARGS", "#EF4444"), "alert", nil)
			return -5
		}
		actionID := actionRef
		mu.Lock()
		if matched, ok := lookupBotTargetInMaps(actionRef, catState.botByID, catState.botByName); ok && matched.ActionID != "" {
			actionID = matched.ActionID
		}
		mu.Unlock()
		path = "/api/bot/run"
		body = map[string]any{"action_id": actionID, "args": args}
	case actDynamic:
		tType := strings.ToLower(strSetting(ev.Settings, "targetType", "plugin"))
		actionID := strSetting(ev.Settings, "actionId", "")
		if actionID == "" {
			updateSlotVisual(&slotInstance{Context: ev.Context, Action: ev.Action, Controller: ev.Controller}, true, "MISSING", "SET ID", "#EF4444", renderGenericDynamicSVG("MISSING", "SET ID", "#EF4444"), "alert", nil)
			return -4
		}
		args, err := parseOptionalArgsJSON(strSetting(ev.Settings, "argsJson", ""))
		if err != nil {
			updateSlotVisual(&slotInstance{Context: ev.Context, Action: ev.Action, Controller: ev.Controller}, true, "BAD JSON", "ARGS", "#EF4444", renderGenericDynamicSVG("BAD JSON", "ARGS", "#EF4444"), "alert", nil)
			return -5
		}
		if tType == "bot" {
			mu.Lock()
			if matched, ok := lookupBotTargetInMaps(actionID, catState.botByID, catState.botByName); ok && matched.ActionID != "" {
				actionID = matched.ActionID
			}
			mu.Unlock()
			path = "/api/bot/run"
			body = map[string]any{"action_id": actionID, "args": args}
		} else {
			path = "/api/plugins/run"
			body = map[string]any{
				"plugin_uuid": strSetting(ev.Settings, "pluginUuid", ""),
				"action_id":   actionID,
				"args":        args,
			}
		}
	default:
		return 0
	}

	resp, err := doHTTP("POST", path, body, gs)
	if err != nil || resp.Status < 200 || resp.Status >= 300 {
		hostLog(fmt.Sprintf("Action %s failed: err=%v status=%d body=%s", ev.Action, err, resp.Status, resp.Body))
		updateVisualPatch(ev.Context, map[string]any{"flash": "alert"})
		return -6
	}
	if ev.Action == actBotAction {
		updateVisualPatch(ev.Context, map[string]any{"flash": "ok"})
		pollAndSync(gs, false)
		return 0
	}
	if ev.Action == actDynamic {
		lbl := strSetting(ev.Settings, "label", "DONE")
		updateSlotVisual(&slotInstance{Context: ev.Context, Action: ev.Action, Controller: ev.Controller}, true, "OK", lbl, "#22C55E", renderGenericDynamicSVG("OK", lbl, "#22C55E"), "ok", nil)
		return 0
	}
	applyStatusAndRefresh(resp.Body, gs)
	return 0
}

func applyStatusAndRefresh(body string, gs globalSettings) {
	var sr statusResponse
	if json.Unmarshal([]byte(body), &sr) == nil && sr.State != nil {
		mu.Lock()
		lastOnline = true
		lastStateRef = &sr
		list := make([]*slotInstance, 0, len(slots))
		for _, s := range slots {
			list = append(list, s)
		}
		csCopy := catState.clone()
		mu.Unlock()
		for _, s := range list {
			tp := resolveSlotTargetInCatalog(s, csCopy)
			var pName string
			if pid, ok := csCopy.unifiedPlugins[s.Action]; ok {
				pName = csCopy.pluginNames[pid]
				if pName == "" {
					pName = pid
				}
			}
			renderSlot(s, true, &sr, tp, pName)
		}
		return
	}
	pollAndSync(gs, false)
}

func pollAndSync(gs globalSettings, forceActions bool) (actionCatalog, bool) {
	pollMu.Lock()
	defer pollMu.Unlock()

	var (
		online = false
		st     *statusResponse
		cat    actionCatalog
		hasCat bool
	)

	if sResp, err := doHTTP("GET", "/api/status", nil, gs); err == nil && sResp.Status >= 200 && sResp.Status < 300 {
		var parsed statusResponse
		if json.Unmarshal([]byte(sResp.Body), &parsed) == nil && parsed.State != nil {
			st = &parsed
			online = true
		}
	}

	var (
		wantActions      bool
		registerPayload  []byte
		botOptsToPush    []selectOption
		pushBotOpts      bool
		pluginOptsToPush map[string][]selectOption
	)
	if online {
		mu.Lock()
		nextTick := onlinePollTicks + 1
		onlinePollTicks = nextTick
		hasDyn := hasDynamicSlotLocked()
		synced := catalogSynced
		mu.Unlock()
		wantActions = forceActions || shouldPollActions(true, hasDyn, nextTick, synced)
	}

	if wantActions {
		if aResp, err := doHTTP("GET", "/api/actions", nil, gs); err == nil && aResp.Status >= 200 && aResp.Status < 300 {
			if json.Unmarshal([]byte(aResp.Body), &cat) == nil {
				hasCat = true
			}
		}
	}

	if hasCat {
		built := buildDynamicCatalogEntries(cat)
		mu.Lock()
		catalogSynced = true
		changed := built.sig != lastActionSig
		if changed {
			lastActionSig = built.sig
		}
		catState = built.state
		if !botOptsSynced || built.botOptsSig != lastBotOptsSig {
			lastBotOptsSig = built.botOptsSig
			botOptsSynced = true
			botOptsToPush = built.botOpts
			pushBotOpts = true
		}
		for optKey, optSig := range built.pluginOptsSig {
			if prev, ok := lastPluginOptsSig[optKey]; !ok || prev != optSig {
				if pluginOptsToPush == nil {
					pluginOptsToPush = make(map[string][]selectOption)
				}
				pluginOptsToPush[optKey] = built.pluginOpts[optKey]
			}
		}
		for oldKey := range lastPluginOptsSig {
			if _, still := built.pluginOptsSig[oldKey]; !still {
				if pluginOptsToPush == nil {
					pluginOptsToPush = make(map[string][]selectOption)
				}
				pluginOptsToPush[oldKey] = []selectOption{}
			}
		}
		lastPluginOptsSig = make(map[string]string, len(built.pluginOptsSig))
		maps.Copy(lastPluginOptsSig, built.pluginOptsSig)
		mu.Unlock()
		if changed {
			registerPayload, _ = json.Marshal(built.allActions)
		}
	}

	if len(registerPayload) > 0 {
		rp, rl := bytesPtrLen(registerPayload)
		if rc := pcRegisterActions(rp, rl); rc != 0 {
			hostLog(fmt.Sprintf("pc_register_actions returned %d", rc))
		}
	}
	if pushBotOpts {
		pushDynamicOptions(optKeyBotActions, botOptsToPush)
	}
	for optKey, opts := range pluginOptsToPush {
		pushDynamicOptions(optKey, opts)
	}

	mu.Lock()
	lastOnline = online
	if online {
		offlineFailures = 0
		if st != nil {
			lastStateRef = st
		}
	} else {
		offlineFailures++
		onlinePollTicks = 0
		catalogSynced = false
	}
	syncPollTimerLocked(nextPollIntervalMs(online, offlineFailures, len(slots)))
	curState := lastStateRef
	list := make([]*slotInstance, 0, len(slots))
	for _, s := range slots {
		list = append(list, s)
	}
	csCopy := catState.clone()
	mu.Unlock()

	for _, s := range list {
		tp := resolveSlotTargetInCatalog(s, csCopy)
		var pName string
		if pid, ok := csCopy.unifiedPlugins[s.Action]; ok {
			pName = csCopy.pluginNames[pid]
			if pName == "" {
				pName = pid
			}
		}
		renderSlot(s, online, curState, tp, pName)
	}

	return cat, online
}

//go:wasmexport pc_on_timer
func pcOnTimer(_, _ uint32) int32 {
	gs := hydrateGlobalSettings(false)
	pollAndSync(gs, false)
	return 0
}

//go:wasmexport pc_on_global_settings
func pcOnGlobalSettings(ptr, length uint32) int32 {
	raw := readGuestInput(ptr, length)
	if len(raw) == 0 {
		return 0
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) == nil {
		gs := parseGlobalMap(m)
		mu.Lock()
		gSettings = gs
		gHydrated = true
		offlineFailures = 0
		mu.Unlock()
		pollAndSync(gs, true)
	}
	return 0
}

//go:wasmexport pc_on_config_action
func pcOnConfigAction(ptr, length uint32) int32 {
	raw := readGuestInput(ptr, length)
	if len(raw) == 0 {
		return -1
	}
	var ev configActionEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		return -2
	}
	if ev.Action != "refreshActions" {
		return 0
	}
	gs := parseGlobalMap(ev.Settings)
	mu.Lock()
	offlineFailures = 0
	mu.Unlock()
	cat, online := pollAndSync(gs, true)
	if !online {
		msg := fmt.Sprintf("Failed querying TownCrier at %s:%d", gs.Host, gs.Port)
		saveInfoText(msg)
		return 1
	}
	var lines []string
	for _, pa := range cat.PluginActions {
		lines = append(lines, fmt.Sprintf("[Plugin: %s] %s (%s)", pa.PluginName, pa.ActionName, pa.ActionID))
	}
	for _, ba := range cat.BotActions {
		if ba.Enabled {
			if grp := strings.TrimSpace(ba.Group); grp != "" {
				lines = append(lines, fmt.Sprintf("[Bot Action] %s / %s (%s)", grp, ba.Name, ba.ID))
			} else {
				lines = append(lines, fmt.Sprintf("[Bot Action] %s (%s)", ba.Name, ba.ID))
			}
		}
	}
	if len(lines) == 0 {
		saveInfoText("Connected cleanly to TownCrier! No Plugin actions or exported Bot Actions are currently active.")
	} else {
		saveInfoText("Available Plugin Actions & exported Bot Actions (selectable inside each plugin action or 'Run Bot Action'):\n" + strings.Join(lines, "\n"))
	}
	return 0
}

func saveInfoText(text string) {
	payload, _ := json.Marshal(map[string]any{
		"discoveredActions": text,
	})
	p, l := bytesPtrLen(payload)
	pcSaveGlobalSettings(p, l)
}

func main() {
	// WASI reactor initializes once; keep imports linked cleanly.
	_ = url.QueryEscape("")
}
