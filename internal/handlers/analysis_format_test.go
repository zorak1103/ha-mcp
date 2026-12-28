package handlers

import (
	"strings"
	"testing"
)

// TestAnalysisHandlers_FormatAnalysisNatural_NoState pins the natural header and
// summary of an entity analyzed from its registry entry.
func TestAnalysisHandlers_FormatAnalysisNatural_NoState(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()
	analysis := &EntityAnalysis{
		EntityID:     "binary_sensor.x",
		FriendlyName: "Phone AA",
		Domain:       "binary_sensor",
		NoState:      "disabled by user",
		Registry:     &RegistryInfo{DisabledBy: "user", HiddenBy: "integration", Labels: []string{"l1"}},
		References:   &EntityReferences{},
	}

	text := h.formatAnalysisNatural(analysis, false)
	first := firstLine(text)
	if want := "Phone AA (binary_sensor.x) has no state (disabled by user)"; first != want {
		t.Errorf("first line = %q, want %q", first, want)
	}
	if strings.Contains(first, " is ") {
		t.Errorf("first line = %q, want no \" is \" on it", first)
	}
	for _, want := range []string{"- Hidden by: integration", "- Labels: l1"} {
		if !strings.Contains(text, want) {
			t.Errorf("formatAnalysisNatural() missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Last changed") {
		t.Errorf("formatAnalysisNatural() want no \"Last changed\", got:\n%s", text)
	}

	summary := h.generateEntitySummary(analysis)
	if want := "'Phone AA' (binary_sensor) has no state (disabled by user)."; !strings.Contains(summary, want) {
		t.Errorf("generateEntitySummary() = %q, want it to contain %q", summary, want)
	}
}

func TestAnalysisHandlers_formatRegistry(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name            string
		reg             *RegistryInfo
		wantContains    []string
		wantNotContains []string
	}{
		{
			name: "full details",
			reg: &RegistryInfo{
				Platform:     "hue",
				AreaID:       "living_room",
				AreaName:     "Living Room",
				DeviceName:   "Hue Bulb",
				Manufacturer: "Signify",
				Model:        "LCA001",
				Labels:       []string{"indoor"},
				Aliases:      []string{"hall light"},
			},
			wantContains: []string{
				"Registry:",
				"Platform: hue",
				"Area: Living Room (living_room)",
				"Device: Hue Bulb [Signify LCA001]",
				"Labels: indoor",
				"Aliases: hall light",
			},
		},
		{
			name: "area id only when name missing",
			reg: &RegistryInfo{
				AreaID: "office",
			},
			wantContains:    []string{"Area: office"},
			wantNotContains: []string{"("},
		},
		{
			name: "disabled and hidden",
			reg: &RegistryInfo{
				Platform:   "mqtt",
				DisabledBy: "user",
				HiddenBy:   "integration",
			},
			wantContains: []string{
				"Platform: mqtt",
				"Disabled by: user",
				"Hidden by: integration",
			},
		},
		{
			name: "device with no name shows manufacturer model",
			reg: &RegistryInfo{
				Manufacturer: "Sonoff",
				Model:        "ZBMINI",
			},
			wantContains: []string{"Device: Sonoff ZBMINI"},
		},
		{
			name:            "empty registry no device line",
			reg:             &RegistryInfo{Platform: "hue"},
			wantContains:    []string{"Platform: hue"},
			wantNotContains: []string{"Device:", "Area:", "Labels:", "Aliases:"},
		},
		{
			name: "device line carries the device id",
			reg: &RegistryInfo{
				DeviceID:     "dev1",
				DeviceName:   "Hue Bulb",
				Manufacturer: "Signify",
				Model:        "LCA001",
			},
			wantContains: []string{"- Device: Hue Bulb [Signify LCA001] (dev1)"},
		},
		{
			name:         "device id alone",
			reg:          &RegistryInfo{DeviceID: "dev9"},
			wantContains: []string{"- Device: dev9"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			parts := h.formatRegistry([]string{}, tt.reg)
			output := strings.Join(parts, "\n")

			for _, want := range tt.wantContains {
				if !strings.Contains(output, want) {
					t.Errorf("formatRegistry() output missing %q, got:\n%s", want, output)
				}
			}
			for _, notWant := range tt.wantNotContains {
				if strings.Contains(output, notWant) {
					t.Errorf("formatRegistry() output should not contain %q, got:\n%s", notWant, output)
				}
			}
		})
	}
}

func TestAnalysisHandlers_formatHistory(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name            string
		history         []HistoryEntry
		wantContains    []string
		wantNotContains []string
	}{
		{
			name: "shows up to 10 most recent entries",
			history: []HistoryEntry{
				{State: "state_1", LastChanged: "2024-01-01T00:00:00Z"},
				{State: "state_2", LastChanged: "2024-01-01T01:00:00Z"},
				{State: "state_3", LastChanged: "2024-01-01T02:00:00Z"},
				{State: "state_4", LastChanged: "2024-01-01T03:00:00Z"},
				{State: "state_5", LastChanged: "2024-01-01T04:00:00Z"},
				{State: "state_6", LastChanged: "2024-01-01T05:00:00Z"},
				{State: "state_7", LastChanged: "2024-01-01T06:00:00Z"},
				{State: "state_8", LastChanged: "2024-01-01T07:00:00Z"},
				{State: "state_9", LastChanged: "2024-01-01T08:00:00Z"},
				{State: "state_10", LastChanged: "2024-01-01T09:00:00Z"},
				{State: "state_11", LastChanged: "2024-01-01T10:00:00Z"},
				{State: "state_12", LastChanged: "2024-01-01T11:00:00Z"},
			},
			// Should show newest 10 (state_3 through state_12)
			wantContains:    []string{"state_12", "state_11", "state_10", "state_9", "state_8", "state_7", "state_6", "state_5", "state_4", "state_3", "Showing 10 of 12"},
			wantNotContains: []string{"- State: state_1 at", "- State: state_2 at"},
		},
		{
			name: "shows all when less than 10",
			history: []HistoryEntry{
				{State: "state_1", LastChanged: "2024-01-01T00:00:00Z"},
				{State: "state_2", LastChanged: "2024-01-01T01:00:00Z"},
				{State: "state_3", LastChanged: "2024-01-01T02:00:00Z"},
			},
			wantContains:    []string{"state_1", "state_2", "state_3", "3 state changes"},
			wantNotContains: []string{"Showing"},
		},
		{
			name:            "empty history",
			history:         []HistoryEntry{},
			wantContains:    []string{"0 state changes"},
			wantNotContains: []string{"Showing"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			parts := h.formatHistory([]string{}, tt.history)
			output := strings.Join(parts, "\n")

			for _, want := range tt.wantContains {
				if !strings.Contains(output, want) {
					t.Errorf("Expected output to contain %q, got: %s", want, output)
				}
			}

			for _, notWant := range tt.wantNotContains {
				if strings.Contains(output, notWant) {
					t.Errorf("Expected output NOT to contain %q, got: %s", notWant, output)
				}
			}
		})
	}
}

// TestAnalysisHandlers_FormatReferences tests formatReferences with scripts, scenes, and groups.
func TestAnalysisHandlers_FormatReferences(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	refs := &EntityReferences{
		Automations: []AutomationReference{
			{EntityID: "automation.lights", Alias: "Turn on Lights", State: "on", UsedIn: []string{"trigger"}},
		},
		Scripts: []ScriptReference{
			{EntityID: "script.morning", FriendlyName: "Morning Script", UsedIn: "action"},
		},
		Scenes: []SceneReference{
			{EntityID: "scene.bright", FriendlyName: "Bright Scene"},
		},
		Groups:          []string{"group.lights", "group.all"},
		AreaReferences:  []AreaReference{{EntityID: "automation.lights", AreaID: "living_room"}},
		TotalReferences: 5,
	}

	var parts []string
	parts = h.formatReferences(parts, refs, false)

	result := strings.Join(parts, "\n")

	if !strings.Contains(result, "References") {
		t.Errorf("formatReferences should contain 'References', got: %s", result)
	}
	if !strings.Contains(result, "Turn on Lights") {
		t.Errorf("formatReferences should contain automation alias, got: %s", result)
	}
	if !strings.Contains(result, "Morning Script") {
		t.Errorf("formatReferences should contain script name, got: %s", result)
	}
	if !strings.Contains(result, "scene.bright") {
		t.Errorf("formatReferences should contain scene, got: %s", result)
	}
	if !strings.Contains(result, "group.lights") {
		t.Errorf("formatReferences should contain group, got: %s", result)
	}
	if !strings.Contains(result, "Area references") {
		t.Errorf("formatReferences should contain area references, got: %s", result)
	}
}

// TestAnalysisHandlers_FormatReferences_EmptyAlias tests formatReferences when alias is empty
// (falls back to EntityID).
func TestAnalysisHandlers_FormatReferences_EmptyAlias(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	refs := &EntityReferences{
		Automations: []AutomationReference{
			{EntityID: "automation.unknown", Alias: "", State: "on", UsedIn: []string{"action"}},
		},
		Scripts: []ScriptReference{
			{EntityID: "script.noname", FriendlyName: "", UsedIn: "trigger"},
		},
		TotalReferences: 2,
	}

	var parts []string
	parts = h.formatReferences(parts, refs, false)
	result := strings.Join(parts, "\n")

	// Should fall back to entity_id when alias/friendly_name is empty
	if !strings.Contains(result, "automation.unknown") {
		t.Errorf("formatReferences should contain entity_id as fallback, got: %s", result)
	}
	if !strings.Contains(result, "script.noname") {
		t.Errorf("formatReferences should contain script entity_id as fallback, got: %s", result)
	}
}

// --- Reference path formatting tests ---

// TestFormatScriptRefs_ShowsPaths verifies that formatScriptRefs includes RFC 6901
// path lines when the ScriptReference has Paths populated.
func TestFormatScriptRefs_ShowsPaths(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()
	scripts := []ScriptReference{
		{
			EntityID:     "script.morning",
			FriendlyName: "Morning Script",
			UsedIn:       "action",
			Paths: []ReferencePath{
				{Path: "/sequence/0/target/entity_id", Context: "action: automation.turn_off"},
				{Path: "/sequence/3/target/entity_id", Context: "action: automation.turn_on"},
			},
		},
	}

	var parts []string
	parts = h.formatScriptRefs(parts, scripts, false)
	result := strings.Join(parts, "\n")

	if !strings.Contains(result, "Morning Script") {
		t.Errorf("should contain script name, got:\n%s", result)
	}
	if !strings.Contains(result, "/sequence/0/target/entity_id") {
		t.Errorf("should contain first path, got:\n%s", result)
	}
	if !strings.Contains(result, "/sequence/3/target/entity_id") {
		t.Errorf("should contain second path, got:\n%s", result)
	}
	if !strings.Contains(result, "action: automation.turn_off") {
		t.Errorf("should contain context label, got:\n%s", result)
	}
}

// TestFormatScriptRefs_NoPaths verifies that formatScriptRefs still works
// cleanly when no Paths are populated (e.g. for scripts with no found references).
func TestFormatScriptRefs_NoPaths(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()
	scripts := []ScriptReference{
		{
			EntityID:     "script.morning",
			FriendlyName: "Morning Script",
			UsedIn:       "action",
		},
	}

	var parts []string
	parts = h.formatScriptRefs(parts, scripts, false)
	result := strings.Join(parts, "\n")

	if !strings.Contains(result, "Morning Script") {
		t.Errorf("should contain script name, got:\n%s", result)
	}
	// No path lines should appear.
	if strings.Contains(result, "/sequence") {
		t.Errorf("should not contain path segments when Paths is empty, got:\n%s", result)
	}
}

// TestFormatAutomationRefs_ShowsPaths verifies that formatAutomationRefs includes
// RFC 6901 path lines when the AutomationReference has Paths populated.
func TestFormatAutomationRefs_ShowsPaths(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()
	autos := []AutomationReference{
		{
			EntityID: "automation.lights",
			Alias:    "Turn on Lights",
			State:    "on",
			UsedIn:   []string{"trigger"},
			Paths: []ReferencePath{
				{Path: "/triggers/0/entity_id", Context: "trigger: state"},
			},
		},
	}

	var parts []string
	parts = h.formatAutomationRefs(parts, autos, false)
	result := strings.Join(parts, "\n")

	if !strings.Contains(result, "Turn on Lights") {
		t.Errorf("should contain automation alias, got:\n%s", result)
	}
	if !strings.Contains(result, "/triggers/0/entity_id") {
		t.Errorf("should contain path, got:\n%s", result)
	}
	if !strings.Contains(result, "trigger: state") {
		t.Errorf("should contain context, got:\n%s", result)
	}
}

// TestAnalysisHandlers_FormatAnalysisNatural_NameOrder pins the "Name (entity_id) is
// state" line shape to match query_entities' natural formatter (internal/handlers/
// formatter/natural.go), so an LLM reading both tools' output can rely on the same
// positional rule to recover the addressable id. Before this fix, analyze_entity
// rendered the inverse "entity_id (Name) is state" order.
func TestAnalysisHandlers_FormatAnalysisNatural_NameOrder(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	withName := &EntityAnalysis{
		EntityID:     "light.living_room",
		FriendlyName: "Living Room Light",
		State:        "on",
		References:   &EntityReferences{},
	}
	result := h.formatAnalysisNatural(withName, false)
	if !strings.Contains(result, "Living Room Light (light.living_room) is on") {
		t.Errorf("formatAnalysisNatural() = %q, want it to contain %q", result, "Living Room Light (light.living_room) is on")
	}

	noName := &EntityAnalysis{
		EntityID:   "light.kitchen",
		State:      "on",
		References: &EntityReferences{},
	}
	result = h.formatAnalysisNatural(noName, false)
	if strings.Contains(result, "(light.kitchen)") {
		t.Errorf("formatAnalysisNatural() = %q, expected no parenthesized duplication when there is no friendly name", result)
	}
	if count := strings.Count(result, "light.kitchen"); count != 1 {
		t.Errorf("formatAnalysisNatural() = %q, expected entity_id to appear exactly once, got %d", result, count)
	}
}

// TestAnalysisHandlers_generateTriggerDescription_State pins get_entity_dependencies'
// state trigger description: HA accepts to/from as a string or a list, a list renders
// as quoted alternatives joined by " or ", and a list without string items reads as
// "field absent" (issue #385). A from/to key present with a null value and no from/to
// value means HA ignores attribute-only changes (issue #388). A from-only trigger with a
// value stays "State trigger".
func TestAnalysisHandlers_generateTriggerDescription_State(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name string
		m    map[string]any
		want string
	}{
		{"to string", map[string]any{"to": "on"}, "State changes to 'on'"},
		{"from and to strings", map[string]any{"from": "off", "to": "on"}, "State change from 'off' to 'on'"},
		{"to list", map[string]any{"to": []any{"on", "unavailable"}}, "State changes to 'on' or 'unavailable'"},
		{"from string to list", map[string]any{"from": "off", "to": []any{"on", "unavailable"}}, "State change from 'off' to 'on' or 'unavailable'"},
		{"from list to string", map[string]any{"from": []any{"off", "unknown"}, "to": "on"}, "State change from 'off' or 'unknown' to 'on'"},
		{"single-item list", map[string]any{"to": []any{"on"}}, "State changes to 'on'"},
		{"non-string item skipped", map[string]any{"to": []any{"on", 5}}, "State changes to 'on'"},
		{"all non-string items", map[string]any{"to": []any{1, 2}}, "State trigger"},
		{"empty list", map[string]any{"to": []any{}}, "State trigger"},
		{"to null", map[string]any{"to": nil}, "State trigger (state changes only)"},
		{"from null", map[string]any{"from": nil}, "State trigger (state changes only)"},
		{"from string to null", map[string]any{"from": "off", "to": nil}, "State trigger"},
		{"from-only list", map[string]any{"from": []any{"off", "unknown"}}, "State trigger"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := h.generateTriggerDescription(tt.m, "state"); got != tt.want {
				t.Errorf("generateTriggerDescription(%v, \"state\") = %q, want %q", tt.m, got, tt.want)
			}
		})
	}
}
