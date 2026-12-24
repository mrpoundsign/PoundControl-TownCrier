package main

import (
	"slices"
	"testing"
)

func TestBuildDynamicCatalogUnifiedPluginsAndHiddenLegacy(t *testing.T) {
	cat := actionCatalog{
		PluginActions: []externalPluginAction{
			{
				PluginUUID:   "com.github.mrpoundsign.crowddj",
				PluginName:   "CrowdDJ",
				ActionID:     "play_pause",
				ActionName:   "Play / Pause",
				Controllers:  []string{"Keypad"},
				DefaultColor: "#10B981",
			},
			{
				PluginUUID:   "com.github.mrpoundsign.crowddj",
				PluginName:   "CrowdDJ",
				ActionID:     "volume",
				ActionName:   "Volume Control",
				Controllers:  []string{"Keypad", "Encoder"},
				DefaultColor: "#06B6D4",
			},
			{
				PluginUUID:   "com.github.mrpoundsign.towncrier.goxlr",
				PluginName:   "GoXLR",
				ActionID:     "set_fader_mute",
				ActionName:   "Fader Mute",
				Controllers:  []string{"Keypad"},
				DefaultColor: "#22C55E",
				SettingsSchema: []map[string]any{
					{
						"key":     "fader",
						"label":   "Fader",
						"type":    "select",
						"section": "Parameters",
						"options": []map[string]string{{"label": "A", "value": "A"}},
					},
					{
						"key":     "mode",
						"label":   "Mute State",
						"type":    "select",
						"options": []map[string]string{{"label": "Toggle", "value": "toggle"}, {"label": "MutedToAll", "value": "MutedToAll"}},
					},
				},
			},
			{
				PluginUUID:   "com.github.mrpoundsign.towncrier.goxlr",
				PluginName:   "GoXLR",
				ActionID:     "set_fx_enabled",
				ActionName:   "Toggle Voice FX",
				Controllers:  []string{"Keypad"},
				DefaultColor: "#A855F7",
				SettingsSchema: []map[string]any{
					{
						"key":     "mode",
						"label":   "FX State",
						"type":    "select",
						"section": "Advanced",
						"options": []map[string]string{{"label": "Toggle", "value": "toggle"}, {"label": "On", "value": "on"}},
					},
				},
			},
			{
				PluginUUID:  "com.mrpoundsign.towncrier.sbcompat",
				PluginName:  "Streamer.bot C# Sidecar",
				ActionID:    "run_csharp_script",
				ActionName:  "Run C# Script",
				Controllers: []string{"Keypad"},
			},
		},
		BotActions: []externalBotAction{
			{
				ID:      "act-123",
				Name:    "Take a Break",
				Group:   "Stream",
				Enabled: true,
			},
			{
				ID:      "act-disabled",
				Name:    "Disabled Action",
				Enabled: false,
			},
		},
	}

	built := buildDynamicCatalogEntries(cat)

	byUUID := make(map[string]map[string]any, len(built.allActions))
	for _, entry := range built.allActions {
		uuid, _ := entry["uuid"].(string)
		byUUID[uuid] = entry
	}

	// Unified CrowdDJ entry is visible with Keypad+Encoder union.
	crowdUnified, ok := byUUID[dynPluginPrefix+"com.github.mrpoundsign.crowddj"]
	if !ok {
		t.Fatalf("missing unified CrowdDJ action")
	}
	if hidden, _ := crowdUnified["hidden"].(bool); hidden {
		t.Fatalf("expected unified CrowdDJ action to be visible, got hidden=true")
	}
	if ctrls, _ := crowdUnified["controllers"].([]string); !slices.Equal(ctrls, []string{"Keypad", "Encoder"}) {
		t.Fatalf("unexpected CrowdDJ unified controllers: %v", ctrls)
	}

	// Unified GoXLR entry namespaces colliding "mode" keys and sets visibleWhen.
	goxlrUnified, ok := byUUID[dynPluginPrefix+"com.github.mrpoundsign.towncrier.goxlr"]
	if !ok {
		t.Fatalf("missing unified GoXLR action")
	}
	schema, _ := goxlrUnified["settingsSchema"].([]map[string]any)
	if len(schema) != 4 {
		t.Fatalf("expected 4 schema fields (actionId + 3 params), got %d: %+v", len(schema), schema)
	}
	if schema[0]["key"] != "actionId" || schema[0]["optionsKey"] != optKeyPluginPrefix+"com.github.mrpoundsign.towncrier.goxlr" {
		t.Fatalf("unexpected actionId field: %+v", schema[0])
	}

	schemaByKey := make(map[string]map[string]any, len(schema))
	for _, f := range schema {
		k, _ := f["key"].(string)
		schemaByKey[k] = f
	}
	faderField := schemaByKey["param.set_fader_mute.fader"]
	if faderField == nil || faderField["section"] != "General" {
		t.Fatalf("expected fader param normalized to General section, got %+v", faderField)
	}
	faderCond, _ := faderField["visibleWhen"].(map[string]any)
	if faderCond["key"] != "actionId" || faderCond["equals"] != "set_fader_mute" {
		t.Fatalf("unexpected fader visibleWhen: %+v", faderCond)
	}
	fxModeField := schemaByKey["param.set_fx_enabled.mode"]
	if fxModeField == nil || fxModeField["section"] != "Advanced" {
		t.Fatalf("expected explicit Advanced section preserved on fx mode field, got %+v", fxModeField)
	}
	fxCond, _ := fxModeField["visibleWhen"].(map[string]any)
	if fxCond["key"] != "actionId" || fxCond["equals"] != "set_fx_enabled" {
		t.Fatalf("unexpected fx mode visibleWhen: %+v", fxCond)
	}

	// Dynamic options populated per plugin.
	goxlrOpts := built.pluginOpts[optKeyPluginPrefix+"com.github.mrpoundsign.towncrier.goxlr"]
	if len(goxlrOpts) != 2 || goxlrOpts[0].Value != "set_fader_mute" || goxlrOpts[1].Value != "set_fx_enabled" {
		t.Fatalf("unexpected GoXLR dynamic options: %+v", goxlrOpts)
	}

	// Legacy plugin and enabled bot entries remain registered with hidden=true.
	for _, legacyUUID := range []string{
		dynPluginPrefix + "com.github.mrpoundsign.crowddj.play_pause",
		dynPluginPrefix + "com.github.mrpoundsign.crowddj.volume",
		dynPluginPrefix + "com.github.mrpoundsign.towncrier.goxlr.set_fader_mute",
		dynBotPrefix + "act-123",
	} {
		entry, exists := byUUID[legacyUUID]
		if !exists {
			t.Fatalf("expected hidden legacy entry %q to remain registered", legacyUUID)
		}
		if hidden, _ := entry["hidden"].(bool); !hidden {
			t.Fatalf("expected legacy entry %q to have hidden=true", legacyUUID)
		}
	}
	if _, exists := byUUID[dynBotPrefix+"act-disabled"]; exists {
		t.Fatalf("disabled bot action should not be registered")
	}

	// Legacy manual fallback and internal SBCompat sidecar stay hidden from the palette.
	if hidden, _ := byUUID[actDynamic]["hidden"].(bool); !hidden {
		t.Fatalf("expected legacy manual action %q to have hidden=true", actDynamic)
	}
	if hidden, _ := byUUID[actBotAction]["hidden"].(bool); hidden {
		t.Fatalf("expected Run Bot Action %q to remain visible", actBotAction)
	}
	if hidden, _ := byUUID[dynPluginPrefix+"com.mrpoundsign.towncrier.sbcompat"]["hidden"].(bool); !hidden {
		t.Fatalf("expected internal SBCompat plugin to have hidden=true")
	}

	// Target resolution works for unified (by ID and by name), legacy plugin, and legacy bot slots.
	unifiedByID := resolveSlotTargetInCatalog(&slotInstance{
		Action:   dynPluginPrefix + "com.github.mrpoundsign.towncrier.goxlr",
		Settings: map[string]any{"actionId": "set_fader_mute"},
	}, built.state)
	if unifiedByID == nil || unifiedByID.ActionID != "set_fader_mute" {
		t.Fatalf("failed resolving unified slot by ID: %+v", unifiedByID)
	}
	unifiedByName := resolveSlotTargetInCatalog(&slotInstance{
		Action:   dynPluginPrefix + "com.github.mrpoundsign.towncrier.goxlr",
		Settings: map[string]any{"actionId": "Toggle Voice FX"},
	}, built.state)
	if unifiedByName == nil || unifiedByName.ActionID != "set_fx_enabled" {
		t.Fatalf("failed resolving unified slot by name: %+v", unifiedByName)
	}
	legacyBot := resolveSlotTargetInCatalog(&slotInstance{
		Action: dynBotPrefix + "act-123",
	}, built.state)
	if legacyBot == nil || legacyBot.ActionID != "act-123" {
		t.Fatalf("failed resolving legacy bot slot: %+v", legacyBot)
	}
	legacyPlugin := resolveSlotTargetInCatalog(&slotInstance{
		Action: dynPluginPrefix + "com.github.mrpoundsign.crowddj.play_pause",
	}, built.state)
	if legacyPlugin == nil || legacyPlugin.ActionID != "play_pause" {
		t.Fatalf("failed resolving legacy plugin slot: %+v", legacyPlugin)
	}
}

func TestExtractUnifiedPluginArgs(t *testing.T) {
	settings := map[string]any{
		"actionId":                   "set_fader_mute",
		"param.set_fader_mute.fader": "B",
		"param.set_fader_mute.mode":  "MutedToAll",
		"param.set_fx_enabled.mode":  "on",
		"param.set_volume.volume":    float64(75),
	}

	got := extractUnifiedPluginArgs("set_fader_mute", settings)
	if len(got) != 2 || got["fader"] != "B" || got["mode"] != "MutedToAll" {
		t.Fatalf("extractUnifiedPluginArgs(set_fader_mute) = %+v, want {fader:B mode:MutedToAll}", got)
	}

	fallback := extractUnifiedPluginArgs("custom_action", map[string]any{
		"actionId": "custom_action",
		"channel":  "Music",
		"step":     float64(5),
	})
	if len(fallback) != 2 || fallback["channel"] != "Music" || fallback["step"] != "5" {
		t.Fatalf("extractUnifiedPluginArgs fallback = %+v, want {channel:Music step:5}", fallback)
	}

	empty := extractUnifiedPluginArgs("play_pause", nil)
	if empty == nil || len(empty) != 0 {
		t.Fatalf("extractUnifiedPluginArgs(nil) = %#v, want non-nil empty map", empty)
	}
}
