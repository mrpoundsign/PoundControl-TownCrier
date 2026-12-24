package main

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"html"
	"maps"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

const (
	actMode      = "com.github.mrpoundsign.towncrier.wasm.mode"
	actPanic     = "com.github.mrpoundsign.towncrier.wasm.panic"
	actQueue     = "com.github.mrpoundsign.towncrier.wasm.queue"
	actSpeak     = "com.github.mrpoundsign.towncrier.wasm.speak"
	actVolume    = "com.github.mrpoundsign.towncrier.wasm.volume"
	actBotAction = "com.github.mrpoundsign.towncrier.wasm.bot_action"
	actDynamic   = "com.github.mrpoundsign.towncrier.wasm.action"

	optKeyBotActions   = "towncrier.botActions"
	optKeyPluginPrefix = "towncrier.pluginActions."
	paramKeyPrefix     = "param."

	dynPluginPrefix = "com.github.mrpoundsign.towncrier.wasm.plugin."
	dynBotPrefix    = "com.github.mrpoundsign.towncrier.wasm.bot."
)

type slotInstance struct {
	Context    string
	Action     string
	Controller string
	Settings   map[string]any
}

type externalActionVisual struct {
	Title           string `json:"title,omitempty"`
	Subtitle        string `json:"subtitle,omitempty"`
	Color           string `json:"color,omitempty"`
	BackgroundColor string `json:"background_color,omitempty"`
	Image           string `json:"image,omitempty"`
	State           int    `json:"state,omitempty"`
	HasProgress     bool   `json:"has_progress,omitempty"`
	ProgressPercent int    `json:"progress_percent,omitempty"`
	FeedbackValue   string `json:"feedback_value,omitempty"`
}

type externalPluginAction struct {
	PluginUUID     string                `json:"plugin_uuid"`
	PluginName     string                `json:"plugin_name"`
	ActionID       string                `json:"action_id"`
	ActionName     string                `json:"action_name"`
	Description    string                `json:"description,omitempty"`
	Controllers    []string              `json:"controllers,omitempty"`
	DefaultTitle   string                `json:"default_title,omitempty"`
	DefaultColor   string                `json:"default_color,omitempty"`
	DefaultImage   string                `json:"default_image,omitempty"`
	HideTitle      bool                  `json:"hide_title,omitempty"`
	SettingsSchema []map[string]any      `json:"settings_schema,omitempty"`
	Visual         *externalActionVisual `json:"visual,omitempty"`
}

type externalBotAction struct {
	ID           string                `json:"id"`
	Name         string                `json:"name"`
	Group        string                `json:"group,omitempty"`
	Enabled      bool                  `json:"enabled"`
	DefaultTitle string                `json:"default_title,omitempty"`
	DefaultColor string                `json:"default_color,omitempty"`
	DefaultImage string                `json:"default_image,omitempty"`
	HideTitle    bool                  `json:"hide_title,omitempty"`
	Visual       *externalActionVisual `json:"visual,omitempty"`
}

type selectOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type actionCatalog struct {
	BotActions    []externalBotAction    `json:"bot_actions"`
	PluginActions []externalPluginAction `json:"plugin_actions"`
}

type dynTarget struct {
	UUID           string
	Kind           string // "plugin" | "bot"
	PluginUUID     string
	ActionID       string
	DisplayName    string
	DefaultTitle   string
	DefaultColor   string
	DefaultImage   string
	HideTitle      bool
	Controllers    []string
	SettingsSchema []map[string]any
	Visual         *externalActionVisual
}

type catalogState struct {
	targets             map[string]dynTarget
	botByID             map[string]dynTarget
	botByName           map[string]dynTarget
	unifiedPlugins      map[string]string               // unified action UUID -> pluginUUID
	pluginNames         map[string]string               // pluginUUID -> pluginName
	pluginActionsByID   map[string]map[string]dynTarget // pluginUUID -> actionID -> dynTarget
	pluginActionsByName map[string]map[string]dynTarget // pluginUUID -> lowercase actionName -> dynTarget
}

type builtCatalog struct {
	allActions    []map[string]any
	sig           string
	state         catalogState
	botOpts       []selectOption
	botOptsSig    string
	pluginOpts    map[string][]selectOption
	pluginOptsSig map[string]string
}

func newCatalogState() catalogState {
	return catalogState{
		targets:             make(map[string]dynTarget),
		botByID:             make(map[string]dynTarget),
		botByName:           make(map[string]dynTarget),
		unifiedPlugins:      make(map[string]string),
		pluginNames:         make(map[string]string),
		pluginActionsByID:   make(map[string]map[string]dynTarget),
		pluginActionsByName: make(map[string]map[string]dynTarget),
	}
}

func svgDataURI(svg string) string {
	encoded := url.PathEscape(strings.TrimSpace(svg))
	encoded = strings.ReplaceAll(encoded, "+", "%2B")
	return "data:image/svg+xml;utf8," + encoded
}

func truncateTileLabel(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if maxRunes <= 0 || s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	if maxRunes == 1 {
		return "…"
	}
	return string(runes[:maxRunes-1]) + "…"
}

func renderTileSVG(bg, _, accent, iconSVG, title, subtitle string) string {
	safeTitle := html.EscapeString(title)
	safeSub := html.EscapeString(subtitle)
	subElem := ""
	if safeSub != "" {
		subElem = fmt.Sprintf(`<text x="72" y="128" text-anchor="middle" font-family="Segoe UI,system-ui,sans-serif" font-size="13" font-weight="600" fill="#94A3B8">%s</text>`, safeSub)
	}
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="144" height="144" viewBox="0 0 144 144">
  <rect width="144" height="144" rx="14" ry="14" fill="%s"/>
  %s
  <text x="72" y="108" text-anchor="middle" font-family="Segoe UI,system-ui,sans-serif" font-size="15" font-weight="700" fill="%s">%s</text>
  %s
</svg>`, bg, iconSVG, accent, safeTitle, subElem)
	return svgDataURI(svg)
}

func renderOfflineSVG(label string) string {
	icon := `<circle cx="72" cy="48" r="20" fill="none" stroke="#52525B" stroke-width="4"/><line x1="58" y1="34" x2="86" y2="62" stroke="#52525B" stroke-width="4" stroke-linecap="round"/>`
	return renderTileSVG("#18181B", "#3F3F46", "#A1A1AA", icon, truncateTileLabel(label, 14), "OFFLINE")
}

func renderModeSVG(mode, color string) string {
	icon := fmt.Sprintf(`<path d="M40,28 H104 A8,8 0 0 1 112,36 V62 A8,8 0 0 1 104,70 H64 L48,82 V70 H40 A8,8 0 0 1 32,62 V36 A8,8 0 0 1 40,28 Z" fill="none" stroke="%s" stroke-width="4"/><circle cx="58" cy="49" r="4" fill="%s"/><circle cx="72" cy="49" r="4" fill="%s"/><circle cx="86" cy="49" r="4" fill="%s"/>`, color, color, color, color)
	return renderTileSVG("#0F172A", color, "#F8FAFC", icon, "TTS MODE", mode)
}

func renderPanicSVG(panicked bool) string {
	if panicked {
		icon := `<path d="M72,22 L102,34 V56 C102,74 72,84 72,84 C72,84 42,74 42,56 V34 Z" fill="none" stroke="#EF4444" stroke-width="4"/><line x1="58" y1="42" x2="86" y2="68" stroke="#EF4444" stroke-width="4" stroke-linecap="round"/><line x1="86" y1="42" x2="58" y2="68" stroke="#EF4444" stroke-width="4" stroke-linecap="round"/>`
		return renderTileSVG("#0F172A", "#EF4444", "#F8FAFC", icon, "PANIC", "MUTED")
	}
	icon := `<path d="M72,22 L102,34 V56 C102,74 72,84 72,84 C72,84 42,74 42,56 V34 Z" fill="none" stroke="#22C55E" stroke-width="4"/><polyline points="58,53 68,63 87,43" fill="none" stroke="#22C55E" stroke-width="4" stroke-linecap="round" stroke-linejoin="round"/>`
	return renderTileSVG("#0F172A", "#22C55E", "#F8FAFC", icon, "AUDIO", "SAFE")
}

func renderQueueSVG(sub, color string, paused bool) string {
	var icon string
	if paused {
		icon = fmt.Sprintf(`<rect x="52" y="28" width="12" height="42" rx="3" fill="%s"/><rect x="80" y="28" width="12" height="42" rx="3" fill="%s"/>`, color, color)
	} else {
		icon = fmt.Sprintf(`<line x1="42" y1="34" x2="102" y2="34" stroke="%s" stroke-width="5" stroke-linecap="round"/><line x1="42" y1="50" x2="90" y2="50" stroke="%s" stroke-width="5" stroke-linecap="round"/><line x1="42" y1="66" x2="78" y2="66" stroke="%s" stroke-width="5" stroke-linecap="round"/>`, color, color, color)
	}
	return renderTileSVG("#0F172A", color, "#F8FAFC", icon, "QUEUE", sub)
}

func renderSpeakSVG(label string) string {
	icon := `<polygon points="38,44 54,44 74,28 74,72 54,56 38,56" fill="#38BDF8"/><path d="M84,38 Q96,50 84,62" fill="none" stroke="#38BDF8" stroke-width="4" stroke-linecap="round"/><path d="M94,30 Q110,50 94,70" fill="none" stroke="#38BDF8" stroke-width="4" stroke-linecap="round"/>`
	return renderTileSVG("#0F172A", "#38BDF8", "#F8FAFC", icon, "SPEAK", truncateTileLabel(label, 14))
}

func renderVolumeSVG(pct int) string {
	pct = min(max(pct, 0), 100)
	barW := max(int(math.Round(float64(pct)*0.96)), 4)
	icon := fmt.Sprintf(`<polygon points="38,38 50,38 64,24 64,66 50,52 38,52" fill="#38BDF8"/><path d="M74,35 Q84,45 74,55" fill="none" stroke="#38BDF8" stroke-width="4" stroke-linecap="round"/><path d="M84,27 Q98,45 84,63" fill="none" stroke="#38BDF8" stroke-width="4" stroke-linecap="round"/><rect x="24" y="76" width="96" height="8" rx="4" fill="#1E293B"/><rect x="24" y="76" width="%d" height="8" rx="4" fill="#38BDF8"/>`, barW)
	return renderTileSVG("#0F172A", "#38BDF8", "#F8FAFC", icon, "TTS VOL", fmt.Sprintf("%d%%", pct))
}

func renderBotActionSVG(name string, online bool) string {
	if !online {
		return renderOfflineSVG(name)
	}
	icon := `<path d="M62,67 L67,66 L70,76 C71.5,79 76.5,77.5 76,74 L73,64 L78,63 L81,75 C83,82 68,85 65,77 Z" fill="#CBD5E1"/>` +
		`<polygon points="45,56 87,22 101,58 52,70" fill="#F8FAFC"/>` +
		`<polygon points="50,66 97,48 101,58 52,70" fill="#CBD5E1"/>` +
		`<polygon points="45,56 51,51 58,68 52,70" fill="#38BDF8"/>` +
		`<path d="M39,59 C37,60 36,62.5 38,65 L41,71.5 C42,74 45,74.5 47,73.5 L50,72 L43,57 Z" fill="#38BDF8"/>` +
		`<path d="M86,19 C82.5,19 83.3,28.4 87.6,39.6 C92.0,50.8 98.3,60 101.8,60 C105.2,60 104.4,50.8 100.1,39.6 C95.7,28.4 89.4,19 86,19 Z" fill="#0F172A" stroke="#38BDF8" stroke-width="3"/>`
	return renderTileSVG("#0F172A", "#38BDF8", "#F8FAFC", icon, truncateTileLabel(name, 14), "")
}

func renderGenericDynamicSVG(title, sub, color string) string {
	if color == "" {
		color = "#34D399"
	}
	icon := fmt.Sprintf(`<polygon points="56,28 96,50 56,72" fill="%s"/>`, color)
	return renderTileSVG("#0F172A", color, "#F8FAFC", icon, truncateTileLabel(title, 12), truncateTileLabel(sub, 14))
}

func strSetting(m map[string]any, key, fallback string) string {
	if m == nil {
		return fallback
	}
	v, ok := m[key].(string)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	return strings.TrimSpace(v)
}

func settingValueToString(v any) string {
	switch tv := v.(type) {
	case string:
		return tv
	case bool:
		return strconv.FormatBool(tv)
	case float64:
		return strconv.FormatFloat(tv, 'f', -1, 64)
	default:
		return fmt.Sprint(tv)
	}
}

func pluginParamSettingKey(actionID, paramKey string) string {
	return paramKeyPrefix + strings.TrimSpace(actionID) + "." + strings.TrimSpace(paramKey)
}

func extractUnifiedPluginArgs(actionID string, settings map[string]any) map[string]string {
	out := make(map[string]string)
	if len(settings) == 0 {
		return out
	}
	prefix := paramKeyPrefix + strings.TrimSpace(actionID) + "."
	for k, v := range settings {
		cleanKey := strings.TrimSpace(k)
		if !strings.HasPrefix(cleanKey, prefix) || v == nil {
			continue
		}
		argKey := strings.TrimPrefix(cleanKey, prefix)
		if argKey == "" {
			continue
		}
		out[argKey] = settingValueToString(v)
	}
	if len(out) > 0 {
		return out
	}
	for k, v := range settings {
		cleanKey := strings.TrimSpace(k)
		if cleanKey == "" || cleanKey == "actionId" || strings.HasPrefix(cleanKey, paramKeyPrefix) || v == nil {
			continue
		}
		out[cleanKey] = settingValueToString(v)
	}
	return out
}

func hashString64(s string) string {
	if s == "" {
		return "0"
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return strconv.FormatUint(h.Sum64(), 16)
}

func builtinGuestActions() []map[string]any {
	return []map[string]any{
		{
			"uuid":         actMode,
			"name":         "TTS Output Mode",
			"category":     "TownCrier",
			"tooltip":      "Cycle or set TownCrier TTS mode",
			"defaultTitle": "TTS MODE",
			"defaultColor": "#38BDF8",
			"defaultImage": renderModeSVG("ALWAYS ON", "#38BDF8"),
			"hideTitle":    true,
			"controllers":  []string{"Keypad"},
			"settingsSchema": []map[string]any{
				{
					"key":     "targetMode",
					"label":   "Press Behavior",
					"type":    "select",
					"default": "cycle",
					"options": []map[string]string{
						{"label": "Cycle Mode", "value": "cycle"},
						{"label": "Always On", "value": "always_on"},
						{"label": "Auto-AFK", "value": "auto_afk"},
						{"label": "Always Off", "value": "always_off"},
					},
				},
			},
		},
		{
			"uuid":         actPanic,
			"name":         "Emergency Panic Mute",
			"category":     "TownCrier",
			"tooltip":      "Instantly mute or unmute TownCrier audio (<50ms)",
			"defaultTitle": "AUDIO",
			"defaultColor": "#22C55E",
			"defaultImage": renderPanicSVG(false),
			"hideTitle":    true,
			"controllers":  []string{"Keypad"},
			"settingsSchema": []map[string]any{
				{
					"key":     "operation",
					"label":   "Operation",
					"type":    "select",
					"default": "toggle",
					"options": []map[string]string{
						{"label": "Toggle Mute / Unmute", "value": "toggle"},
						{"label": "Force Mute", "value": "mute"},
						{"label": "Force Unmute", "value": "unmute"},
					},
				},
			},
		},
		{
			"uuid":         actQueue,
			"name":         "Speech Queue Control",
			"category":     "TownCrier",
			"tooltip":      "Pause, Resume, Skip, or Clear speech queue",
			"defaultTitle": "QUEUE",
			"defaultColor": "#38BDF8",
			"defaultImage": renderQueueSVG("Q:0 LIVE", "#38BDF8", false),
			"hideTitle":    true,
			"controllers":  []string{"Keypad"},
			"settingsSchema": []map[string]any{
				{
					"key":     "queueOperation",
					"label":   "Queue Operation",
					"type":    "select",
					"default": "toggle_pause",
					"options": []map[string]string{
						{"label": "Toggle Pause / Resume", "value": "toggle_pause"},
						{"label": "Skip Current", "value": "skip"},
						{"label": "Clear Queue", "value": "clear"},
					},
				},
			},
		},
		{
			"uuid":         actSpeak,
			"name":         "Custom TTS Announcement",
			"category":     "TownCrier",
			"tooltip":      "Speak a custom phrase through TownCrier TTS",
			"defaultTitle": "SPEAK",
			"defaultColor": "#38BDF8",
			"defaultImage": renderSpeakSVG("SPEAK"),
			"hideTitle":    true,
			"controllers":  []string{"Keypad"},
			"settingsSchema": []map[string]any{
				{"key": "label", "label": "Button Label", "type": "text", "default": "SPEAK"},
				{"key": "text", "label": "Phrase", "type": "text", "default": "Hello chat!"},
				{"key": "voiceId", "label": "Voice ID (optional)", "type": "text"},
				{"key": "speed", "label": "Speed (0.5 - 2.0)", "type": "number", "default": 1.0},
			},
		},
		{
			"uuid":         actVolume,
			"name":         "TTS Master Volume",
			"category":     "TownCrier",
			"tooltip":      "Adjust TownCrier master volume via keypad or dial",
			"defaultTitle": "VOLUME",
			"defaultColor": "#38BDF8",
			"defaultImage": renderVolumeSVG(80),
			"hideTitle":    true,
			"controllers":  []string{"Keypad", "Encoder"},
			"settingsSchema": []map[string]any{
				{"key": "step", "label": "Step % per Press/Tick", "type": "number", "default": 5},
			},
		},
		{
			"uuid":         actBotAction,
			"name":         "Run Bot Action",
			"category":     "TownCrier",
			"tooltip":      "Trigger an exported TownCrier Bot Action with live Deck Visual feedback",
			"defaultTitle": "BOT ACTION",
			"defaultColor": "#38BDF8",
			"defaultImage": renderBotActionSVG("BOT ACTION", true),
			"hideTitle":    true,
			"controllers":  []string{"Keypad"},
			"settingsSchema": []map[string]any{
				{
					"key":         "actionId",
					"label":       "Bot Action",
					"type":        "select",
					"section":     "General",
					"optionsKey":  optKeyBotActions,
					"placeholder": "Search or select an exported Bot Action",
					"required":    true,
					"help":        "Only Bot Actions marked 'Export to Deck' in TownCrier appear here.",
				},
				{
					"key":         "argsJson",
					"label":       "Optional JSON Args",
					"type":        "multiline",
					"section":     "Advanced",
					"placeholder": `{"target": "chat"}`,
					"help":        "Optional JSON object passed as template args to the Bot Action.",
				},
			},
		},
		{
			"uuid":         actDynamic,
			"name":         "Run Bot / Plugin Action",
			"category":     "TownCrier",
			"tooltip":      "Trigger any TownCrier Bot Action or Plugin Action manually by ID",
			"defaultTitle": "PLUGIN",
			"defaultColor": "#34D399",
			"defaultImage": renderGenericDynamicSVG("PLUGIN", "CUSTOM", "#34D399"),
			"hideTitle":    true,
			"hidden":       true,
			"controllers":  []string{"Keypad"},
			"settingsSchema": []map[string]any{
				{
					"key":     "targetType",
					"label":   "Target Type",
					"type":    "select",
					"default": "plugin",
					"options": []map[string]string{
						{"label": "Plugin Action (e.g. CrowdDJ)", "value": "plugin"},
						{"label": "TownCrier Bot Action", "value": "bot"},
					},
				},
				{"key": "pluginUuid", "label": "Plugin UUID (for Plugin Action)", "type": "text", "default": "com.github.mrpoundsign.crowddj"},
				{"key": "actionId", "label": "Action ID (or Bot Action Name)", "type": "text", "default": "play_pause"},
				{"key": "label", "label": "Button Label", "type": "text", "default": "PLAY/PAUSE"},
				{"key": "argsJson", "label": "Optional JSON Args", "type": "text", "placeholder": `{"volume":"60"}`},
			},
		},
	}
}

func lookupBotTargetInMaps(ref string, byID, byName map[string]dynTarget) (dynTarget, bool) {
	clean := strings.TrimSpace(ref)
	if clean == "" {
		return dynTarget{}, false
	}
	if t, ok := byID[clean]; ok {
		return t, true
	}
	if t, ok := byName[strings.ToLower(clean)]; ok {
		return t, true
	}
	return dynTarget{}, false
}

func lookupPluginActionTarget(pluginUUID, ref string, cs catalogState) (dynTarget, bool) {
	clean := strings.TrimSpace(ref)
	if clean == "" {
		return dynTarget{}, false
	}
	if byID := cs.pluginActionsByID[pluginUUID]; byID != nil {
		if t, ok := byID[clean]; ok {
			return t, true
		}
	}
	if byName := cs.pluginActionsByName[pluginUUID]; byName != nil {
		if t, ok := byName[strings.ToLower(clean)]; ok {
			return t, true
		}
	}
	return dynTarget{}, false
}

func resolveSlotTargetInCatalog(s *slotInstance, cs catalogState) *dynTarget {
	if s == nil {
		return nil
	}
	if pluginUUID, isUnified := cs.unifiedPlugins[s.Action]; isUnified {
		if t, ok := lookupPluginActionTarget(pluginUUID, strSetting(s.Settings, "actionId", ""), cs); ok {
			return &t
		}
		return nil
	}
	if t, ok := cs.targets[s.Action]; ok {
		tc := t
		return &tc
	}
	switch {
	case s.Action == actBotAction:
		if t, ok := lookupBotTargetInMaps(strSetting(s.Settings, "actionId", ""), cs.botByID, cs.botByName); ok {
			return &t
		}
	case s.Action == actDynamic && strings.EqualFold(strSetting(s.Settings, "targetType", "plugin"), "bot"):
		if t, ok := lookupBotTargetInMaps(strSetting(s.Settings, "actionId", ""), cs.botByID, cs.botByName); ok {
			return &t
		}
	default:
		if after, ok := strings.CutPrefix(s.Action, dynBotPrefix); ok {
			if t, ok := lookupBotTargetInMaps(after, cs.botByID, cs.botByName); ok {
				return &t
			}
		}
	}
	return nil
}

func normalizeControllersUnion(actions []externalPluginAction) []string {
	hasKeypad := false
	hasEncoder := false
	var extras []string
	seen := make(map[string]struct{})
	for _, pa := range actions {
		ctrls := pa.Controllers
		if len(ctrls) == 0 {
			ctrls = []string{"Keypad"}
		}
		for _, c := range ctrls {
			clean := strings.TrimSpace(c)
			if clean == "" {
				continue
			}
			switch {
			case strings.EqualFold(clean, "Keypad"):
				hasKeypad = true
			case strings.EqualFold(clean, "Encoder"):
				hasEncoder = true
			default:
				low := strings.ToLower(clean)
				if _, ok := seen[low]; !ok {
					seen[low] = struct{}{}
					extras = append(extras, clean)
				}
			}
		}
	}
	var out []string
	if hasKeypad || (!hasEncoder && len(extras) == 0) {
		out = append(out, "Keypad")
	}
	if hasEncoder {
		out = append(out, "Encoder")
	}
	out = append(out, extras...)
	return out
}

func isHiddenPluginUUID(uuid string) bool {
	return strings.EqualFold(strings.TrimSpace(uuid), "com.mrpoundsign.towncrier.sbcompat")
}

func buildDynamicCatalogEntries(cat actionCatalog) builtCatalog {
	allActions := builtinGuestActions()
	cs := newCatalogState()
	pluginOpts := make(map[string][]selectOption)
	pluginOptsSig := make(map[string]string)
	var sigParts []string

	type pluginGroup struct {
		uuid    string
		name    string
		actions []externalPluginAction
	}
	groupByUUID := make(map[string]*pluginGroup)
	for _, pa := range cat.PluginActions {
		pid := strings.TrimSpace(pa.PluginUUID)
		aid := strings.TrimSpace(pa.ActionID)
		if pid == "" || aid == "" {
			continue
		}
		g, ok := groupByUUID[pid]
		if !ok {
			pName := strings.TrimSpace(pa.PluginName)
			if pName == "" {
				pName = pid
			}
			g = &pluginGroup{uuid: pid, name: pName}
			groupByUUID[pid] = g
		}
		g.actions = append(g.actions, pa)
	}

	groups := make([]*pluginGroup, 0, len(groupByUUID))
	for _, g := range groupByUUID {
		slices.SortFunc(g.actions, func(a, b externalPluginAction) int {
			an := strings.TrimSpace(a.ActionName)
			if an == "" {
				an = a.ActionID
			}
			bn := strings.TrimSpace(b.ActionName)
			if bn == "" {
				bn = b.ActionID
			}
			if c := cmp.Compare(strings.ToLower(an), strings.ToLower(bn)); c != 0 {
				return c
			}
			return cmp.Compare(a.ActionID, b.ActionID)
		})
		groups = append(groups, g)
	}
	slices.SortFunc(groups, func(a, b *pluginGroup) int {
		if c := cmp.Compare(strings.ToLower(a.name), strings.ToLower(b.name)); c != 0 {
			return c
		}
		return cmp.Compare(a.uuid, b.uuid)
	})

	for _, g := range groups {
		unifiedUUID := dynPluginPrefix + g.uuid
		optKey := optKeyPluginPrefix + g.uuid
		cs.unifiedPlugins[unifiedUUID] = g.uuid
		cs.pluginNames[g.uuid] = g.name
		byID := make(map[string]dynTarget, len(g.actions))
		byName := make(map[string]dynTarget, len(g.actions))
		cs.pluginActionsByID[g.uuid] = byID
		cs.pluginActionsByName[g.uuid] = byName

		opts := make([]selectOption, 0, len(g.actions))
		optSigParts := make([]string, 0, len(g.actions))
		staticOpts := make([]map[string]string, 0, len(g.actions))
		for _, pa := range g.actions {
			aName := strings.TrimSpace(pa.ActionName)
			if aName == "" {
				aName = pa.ActionID
			}
			opts = append(opts, selectOption{Label: aName, Value: pa.ActionID})
			staticOpts = append(staticOpts, map[string]string{"label": aName, "value": pa.ActionID})
			optSigParts = append(optSigParts, pa.ActionID+"|"+aName)
		}
		pluginOpts[optKey] = opts
		pluginOptsSig[optKey] = strings.Join(optSigParts, ";")

		unifiedSchema := make([]map[string]any, 0, 1+len(g.actions)*2)
		unifiedSchema = append(unifiedSchema, map[string]any{
			"key":         "actionId",
			"label":       "Action",
			"type":        "select",
			"section":     "General",
			"optionsKey":  optKey,
			"options":     staticOpts,
			"placeholder": "Search or select a " + g.name + " action",
			"required":    true,
		})

		defColor := "#34D399"
		if len(g.actions) > 0 && strings.TrimSpace(g.actions[0].DefaultColor) != "" {
			defColor = strings.TrimSpace(g.actions[0].DefaultColor)
		}
		unionCtrls := normalizeControllersUnion(g.actions)
		for _, pa := range g.actions {
			aName := strings.TrimSpace(pa.ActionName)
			if aName == "" {
				aName = pa.ActionID
			}
			fullName := g.name + ": " + aName
			ctrls := pa.Controllers
			if len(ctrls) == 0 {
				ctrls = []string{"Keypad"}
			}
			defTitle := strings.TrimSpace(pa.DefaultTitle)
			if defTitle == "" {
				defTitle = aName
			}
			actColor := strings.TrimSpace(pa.DefaultColor)
			if actColor == "" {
				actColor = "#34D399"
			}
			defImg := strings.TrimSpace(pa.DefaultImage)
			if defImg == "" {
				defImg = renderGenericDynamicSVG(pa.ActionID, defTitle, actColor)
			}
			hideTitle := pa.HideTitle || strings.HasPrefix(defImg, "data:image/")
			tooltip := strings.TrimSpace(pa.Description)
			if tooltip == "" {
				tooltip = fullName
			}

			legacyUUID := dynPluginPrefix + pa.PluginUUID + "." + pa.ActionID
			dt := dynTarget{
				UUID:           legacyUUID,
				Kind:           "plugin",
				PluginUUID:     pa.PluginUUID,
				ActionID:       pa.ActionID,
				DisplayName:    fullName,
				DefaultTitle:   defTitle,
				DefaultColor:   actColor,
				DefaultImage:   defImg,
				HideTitle:      hideTitle,
				Controllers:    ctrls,
				SettingsSchema: pa.SettingsSchema,
				Visual:         pa.Visual,
			}
			cs.targets[legacyUUID] = dt
			byID[pa.ActionID] = dt
			byName[strings.ToLower(aName)] = dt

			legacyEntry := map[string]any{
				"uuid":         legacyUUID,
				"name":         fullName,
				"category":     "TownCrier",
				"tooltip":      tooltip,
				"defaultTitle": defTitle,
				"defaultColor": actColor,
				"defaultImage": defImg,
				"hideTitle":    hideTitle,
				"hidden":       true,
				"controllers":  ctrls,
			}
			schemaHash := "0"
			if len(pa.SettingsSchema) > 0 {
				legacyEntry["settingsSchema"] = pa.SettingsSchema
				schemaHash = hashString64(fmt.Sprint(pa.SettingsSchema))
			}
			allActions = append(allActions, legacyEntry)
			sigParts = append(sigParts, fmt.Sprintf("lp|%s|%s|%s|%v|%s", legacyUUID, fullName, strings.Join(ctrls, ","), hideTitle, schemaHash))

			for _, sf := range pa.SettingsSchema {
				rawKey, _ := sf["key"].(string)
				rawKey = strings.TrimSpace(rawKey)
				if rawKey == "" {
					continue
				}
				cloned := maps.Clone(sf)
				cloned["key"] = pluginParamSettingKey(pa.ActionID, rawKey)
				sec, _ := cloned["section"].(string)
				if strings.TrimSpace(sec) == "" || strings.EqualFold(strings.TrimSpace(sec), "Parameters") {
					cloned["section"] = "General"
				}
				cloned["visibleWhen"] = map[string]any{
					"key":    "actionId",
					"equals": pa.ActionID,
				}
				unifiedSchema = append(unifiedSchema, cloned)
			}
		}

		unifiedEntry := map[string]any{
			"uuid":           unifiedUUID,
			"name":           g.name,
			"category":       "TownCrier",
			"tooltip":        "Run any " + g.name + " action via TownCrier",
			"defaultTitle":   g.name,
			"defaultColor":   defColor,
			"defaultImage":   renderGenericDynamicSVG(g.name, "PLUGIN", defColor),
			"hideTitle":      true,
			"controllers":    unionCtrls,
			"settingsSchema": unifiedSchema,
		}
		if isHiddenPluginUUID(g.uuid) {
			unifiedEntry["hidden"] = true
		}
		allActions = append(allActions, unifiedEntry)
		sigParts = append(sigParts, fmt.Sprintf("up|%s|%s|%s|%s", unifiedUUID, g.name, strings.Join(unionCtrls, ","), pluginOptsSig[optKey]))
	}

	bots := slices.Clone(cat.BotActions)
	slices.SortFunc(bots, func(a, b externalBotAction) int {
		if c := cmp.Compare(strings.ToLower(strings.TrimSpace(a.Group)), strings.ToLower(strings.TrimSpace(b.Group))); c != 0 {
			return c
		}
		if c := cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})

	botOpts := make([]selectOption, 0, len(bots))
	var optSigParts []string
	for _, ba := range bots {
		if !ba.Enabled || strings.TrimSpace(ba.ID) == "" {
			continue
		}
		bName := strings.TrimSpace(ba.Name)
		if bName == "" {
			bName = ba.ID
		}
		grp := strings.TrimSpace(ba.Group)
		optLabel := bName
		if grp != "" {
			optLabel = grp + " / " + bName
		}
		defTitle := strings.TrimSpace(ba.DefaultTitle)
		if defTitle == "" {
			defTitle = bName
		}
		defColor := strings.TrimSpace(ba.DefaultColor)
		if defColor == "" {
			defColor = "#38BDF8"
		}
		defImg := strings.TrimSpace(ba.DefaultImage)
		if defImg == "" {
			defImg = renderBotActionSVG(defTitle, true)
		}
		hideTitle := ba.HideTitle || strings.HasPrefix(defImg, "data:image/")

		legacyUUID := dynBotPrefix + ba.ID
		dt := dynTarget{
			UUID:         legacyUUID,
			Kind:         "bot",
			ActionID:     ba.ID,
			DisplayName:  optLabel,
			DefaultTitle: defTitle,
			DefaultColor: defColor,
			DefaultImage: defImg,
			HideTitle:    hideTitle,
			Controllers:  []string{"Keypad"},
			Visual:       ba.Visual,
		}
		cs.botByID[ba.ID] = dt
		cs.botByName[strings.ToLower(bName)] = dt
		if grp != "" {
			cs.botByName[strings.ToLower(optLabel)] = dt
		}
		allActions = append(allActions, map[string]any{
			"uuid":         legacyUUID,
			"name":         "Bot: " + optLabel,
			"category":     "TownCrier",
			"tooltip":      "Trigger TownCrier Bot Action: " + bName,
			"defaultTitle": defTitle,
			"defaultColor": defColor,
			"defaultImage": defImg,
			"hideTitle":    hideTitle,
			"hidden":       true,
			"controllers":  []string{"Keypad"},
		})
		sigParts = append(sigParts, fmt.Sprintf("lb|%s|%s", legacyUUID, optLabel))
		botOpts = append(botOpts, selectOption{
			Label: optLabel,
			Value: ba.ID,
		})
		optSigParts = append(optSigParts, fmt.Sprintf("%s|%s", ba.ID, optLabel))
	}

	return builtCatalog{
		allActions:    allActions,
		sig:           strings.Join(sigParts, ";"),
		state:         cs,
		botOpts:       botOpts,
		botOptsSig:    strings.Join(optSigParts, ";"),
		pluginOpts:    pluginOpts,
		pluginOptsSig: pluginOptsSig,
	}
}
