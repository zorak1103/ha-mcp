package handlers

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// scriptDependenciesText calls get_entity_dependencies for a script with the given sequence.
func scriptDependenciesText(t *testing.T, cfg *homeassistant.ScriptConfig, format string) string {
	t.Helper()
	client := &mockAnalysisClient{
		GetScriptConfigFn: func(context.Context, string) (*homeassistant.ScriptConfig, error) { return cfg, nil },
	}
	result, err := NewAnalysisHandlers().handleGetEntityDependencies(context.Background(), client, map[string]any{
		"entity_id": "script.evening",
		"format":    format,
	})
	if err != nil {
		t.Fatalf("handleGetEntityDependencies() returned error: %v", err)
	}
	if result == nil || len(result.Content) == 0 {
		t.Fatal("handleGetEntityDependencies() returned no content")
	}
	if result.IsError {
		t.Fatalf("IsError = true: %s", result.Content[0].Text)
	}
	return result.Content[0].Text
}

func toggleStep(entityID string) map[string]any {
	return map[string]any{"action": "light.toggle", "target": map[string]any{"entity_id": entityID}}
}

func stateCondition(entityID string) map[string]any {
	return map[string]any{"condition": "state", "entity_id": entityID, "state": "on"}
}

// TestGetEntityDependencies_NestedSteps verifies that entities inside every control-flow
// container of a sequence are listed.
func TestGetEntityDependencies_NestedSteps(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		step map[string]any
		want []string
	}{
		{"repeat count", map[string]any{"repeat": map[string]any{"count": 2, "sequence": []any{toggleStep("light.a")}}}, []string{"light.a"}},
		{"repeat while", map[string]any{"repeat": map[string]any{"while": []any{stateCondition("light.a")}, "sequence": []any{toggleStep("light.b")}}}, []string{"light.a", "light.b"}},
		{"repeat until", map[string]any{"repeat": map[string]any{"until": stateCondition("light.a"), "sequence": []any{}}}, []string{"light.a"}},
		{"parallel", map[string]any{"parallel": []any{toggleStep("light.a"), map[string]any{"sequence": []any{toggleStep("light.b")}}}}, []string{"light.a", "light.b"}},
		{"if", map[string]any{"if": []any{stateCondition("light.a")}, "then": []any{toggleStep("light.b")}}, []string{"light.a", "light.b"}},
		{"if template", map[string]any{"if": "{{ true }}", "then": []any{toggleStep("light.b")}}, []string{"light.b"}},
		{"wait_for_trigger", map[string]any{"wait_for_trigger": []any{map[string]any{"trigger": "state", "entity_id": "light.a"}}}, []string{"light.a"}},
		{"shorthand conditions", map[string]any{"if": []any{map[string]any{"or": []any{
			map[string]any{"and": []any{stateCondition("light.a")}},
			map[string]any{"not": []any{stateCondition("light.b")}},
		}}}, "then": []any{}}, []string{"light.a", "light.b"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			text := scriptDependenciesText(t, &homeassistant.ScriptConfig{Sequence: []any{tt.step}}, "json")
			var deps EntityDependencies
			if err := json.Unmarshal([]byte(text), &deps); err != nil {
				t.Fatalf("json.Unmarshal: %v\n%s", err, text)
			}
			var got []string
			for _, a := range deps.Dependencies.Actions {
				got = append(got, a.EntityID)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("actions = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestGetEntityDependencies_StableEntry verifies that an entity used in several branches of
// one step always gets the same entry, independent of map iteration order.
func TestGetEntityDependencies_StableEntry(t *testing.T) {
	t.Parallel()

	cfg := &homeassistant.ScriptConfig{Sequence: []any{map[string]any{
		"if":   []any{stateCondition("light.a")},
		"then": []any{toggleStep("light.a")},
	}}}
	first := scriptDependenciesText(t, cfg, "json")
	for range 50 {
		if got := scriptDependenciesText(t, cfg, "json"); got != first {
			t.Fatalf("output differs between calls:\n%s\n%s", first, got)
		}
	}
}

// TestGetEntityDependencies_NaturalWithoutEntities verifies that the natural format shows
// services, areas and devices without entity IDs, and tells a missing config from no dependencies.
func TestGetEntityDependencies_NaturalWithoutEntities(t *testing.T) {
	t.Parallel()

	const none = "No entity dependencies found."
	step := func(target map[string]any) *homeassistant.ScriptConfig {
		s := map[string]any{"action": "light.turn_off"}
		if target != nil {
			s["target"] = target
		}
		return &homeassistant.ScriptConfig{Sequence: []any{s}}
	}
	tests := []struct {
		name    string
		cfg     *homeassistant.ScriptConfig
		want    []string
		notWant []string
	}{
		{"service only", step(nil), []string{"- Services: light.turn_off"}, []string{none, "Uses 0"}},
		{"area only", step(map[string]any{"area_id": "kitchen"}), []string{"- Services: light.turn_off", "- Areas: kitchen"}, []string{none}},
		{"device only", step(map[string]any{"device_id": "dev1"}), []string{"- Services: light.turn_off", "- Devices: dev1"}, []string{none}},
		{"entity and device", step(map[string]any{"entity_id": "light.a", "device_id": "dev1"}), []string{"- Actions (1): light.a", "- Devices: dev1", "Uses 1 entities"}, []string{none}},
		{"nothing", &homeassistant.ScriptConfig{Sequence: []any{map[string]any{"delay": "00:00:01"}}}, []string{none}, []string{"Dependencies:"}},
		{"no config", nil, []string{"Script configuration not available"}, []string{none}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			text := scriptDependenciesText(t, tt.cfg, "natural")
			for _, w := range tt.want {
				if !strings.Contains(text, w) {
					t.Errorf("output = %q, want to contain %q", text, w)
				}
			}
			for _, w := range tt.notWant {
				if strings.Contains(text, w) {
					t.Errorf("output = %q, must not contain %q", text, w)
				}
			}
		})
	}
}

// TestGetEntityDependencies_AutomationAreasAndDevices verifies that areas and devices of an
// automation's triggers and conditions are listed, not only those of its actions.
func TestGetEntityDependencies_AutomationAreasAndDevices(t *testing.T) {
	t.Parallel()

	const none = "No entity dependencies found."
	delay := []any{map[string]any{"delay": "00:00:01"}}
	tests := []struct {
		name string
		cfg  *homeassistant.AutomationConfig
		want []string
	}{
		{
			"device trigger",
			&homeassistant.AutomationConfig{
				Triggers: []any{map[string]any{"trigger": "device", "device_id": "dev1", "domain": "zha", "type": "remote_button_short_press"}},
				Actions:  delay,
			},
			[]string{"- Devices: dev1"},
		},
		{
			"trigger target area",
			&homeassistant.AutomationConfig{
				Triggers: []any{map[string]any{"trigger": "light.turned_on", "target": map[string]any{"area_id": "kitchen"}}},
				Actions:  delay,
			},
			[]string{"- Areas: kitchen"},
		},
		{
			"trigger, condition and action devices",
			&homeassistant.AutomationConfig{
				Triggers:   []any{map[string]any{"trigger": "device", "device_id": "dev1"}},
				Conditions: []any{map[string]any{"condition": "device", "device_id": "dev2"}},
				Actions:    []any{map[string]any{"action": "light.turn_on", "target": map[string]any{"device_id": "dev3"}}},
			},
			[]string{"- Devices: dev1, dev2, dev3", "- Services: light.turn_on"},
		},
		{"nothing", &homeassistant.AutomationConfig{Actions: delay}, []string{none}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := &mockAnalysisClient{
				GetAutomationFn: func(context.Context, string) (*homeassistant.Automation, error) {
					return &homeassistant.Automation{EntityID: "automation.evening", Config: tt.cfg}, nil
				},
			}
			result, err := NewAnalysisHandlers().handleGetEntityDependencies(context.Background(), client, map[string]any{
				"entity_id": "automation.evening",
			})
			if err != nil {
				t.Fatalf("handleGetEntityDependencies() returned error: %v", err)
			}
			text := result.Content[0].Text
			for _, w := range tt.want {
				if !strings.Contains(text, w) {
					t.Errorf("output = %q, want to contain %q", text, w)
				}
			}
			if !slices.Contains(tt.want, none) && strings.Contains(text, none) {
				t.Errorf("output = %q, must not contain %q", text, none)
			}
		})
	}
}

// TestGenerateDependencySummary_Devices verifies that the JSON summary names devices.
func TestGenerateDependencySummary_Devices(t *testing.T) {
	t.Parallel()

	got := NewAnalysisHandlers().generateDependencySummary(&EntityDependencies{
		EntityID:     "automation.evening",
		Type:         "automation",
		Dependencies: &DependencyCategories{Devices: []string{"dev1", "dev2"}},
	})
	if want := "'automation.evening' (automation) dependencies: - Devices: dev1, dev2"; got != want {
		t.Errorf("summary = %q, want %q", got, want)
	}
}
