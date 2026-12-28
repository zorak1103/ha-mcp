package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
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
		{"scene.apply map keys", map[string]any{"action": "scene.apply", "data": map[string]any{
			"transition": 2,
			"entities": map[string]any{
				"light.b": map[string]any{"state": "on", "brightness": 120},
				"light.a": "on",
			},
		}}, []string{"light.a", "light.b"}},
		{"nested scene.apply map keys", map[string]any{"if": "{{ true }}", "then": []any{
			map[string]any{"action": "scene.apply", "data": map[string]any{"entities": map[string]any{"light.a": "on"}}},
		}}, []string{"light.a"}},
		{"map keys that are no entity IDs", map[string]any{"action": "scene.apply", "data": map[string]any{
			"entities": map[string]any{"light.a": "on", "brightness": 1, "Not.An.ID": "on"},
		}}, []string{"light.a"}},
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

func TestAnalysisHandlers_handleGetEntityDependencies(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		args         map[string]any
		client       *mockAnalysisClient
		wantContains string
		wantError    bool
	}{
		{
			name: "success automation json format",
			args: map[string]any{
				"entity_id": "automation.test_automation",
				"format":    "json",
			},
			client: &mockAnalysisClient{
				GetAutomationFn: func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					return &homeassistant.Automation{
						EntityID:     "automation.test_automation",
						FriendlyName: "Test Automation",
						Config: &homeassistant.AutomationConfig{
							Triggers: []any{
								map[string]any{"platform": "state", "entity_id": "light.living_room"},
							},
							Actions: []any{
								map[string]any{"service": "light.turn_on"},
							},
						},
					}, nil
				},
			},
			wantContains: "automation.test_automation",
			wantError:    false,
		},
		{
			name: "success script json format",
			args: map[string]any{
				"entity_id": "script.test_script",
				"format":    "json",
			},
			client: &mockAnalysisClient{
				GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID: "script.test_script",
						State:    "off",
						Attributes: map[string]any{
							"friendly_name": "Test Script",
						},
					}, nil
				},
				GetScriptConfigFn: func(context.Context, string) (*homeassistant.ScriptConfig, error) {
					return &homeassistant.ScriptConfig{
						Sequence: []any{map[string]any{"service": "light.turn_off"}},
					}, nil
				},
			},
			wantContains: "light.turn_off",
			wantError:    false,
		},
		{
			name: "success automation natural format default",
			args: map[string]any{
				"entity_id": "automation.kitchen_lights",
			},
			client: &mockAnalysisClient{
				GetAutomationFn: func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					return &homeassistant.Automation{
						EntityID:     "automation.kitchen_lights",
						FriendlyName: "Kitchen Lights",
						Config: &homeassistant.AutomationConfig{
							Triggers: []any{
								map[string]any{"platform": "state", "entity_id": "binary_sensor.motion_kitchen"},
							},
							Conditions: []any{
								map[string]any{"condition": "state", "entity_id": "input_boolean.guest_mode"},
							},
							Actions: []any{
								map[string]any{"service": "light.turn_on", "target": map[string]any{"entity_id": "light.kitchen"}},
							},
						},
					}, nil
				},
			},
			wantContains: "Dependencies",
			wantError:    false,
		},
		{
			name: "success automation natural format explicit",
			args: map[string]any{
				"entity_id": "automation.kitchen_lights",
				"format":    "natural",
			},
			client: &mockAnalysisClient{
				GetAutomationFn: func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					return &homeassistant.Automation{
						EntityID:     "automation.kitchen_lights",
						FriendlyName: "Kitchen Lights",
						Config: &homeassistant.AutomationConfig{
							Triggers: []any{
								map[string]any{"platform": "state", "entity_id": "binary_sensor.motion_kitchen"},
							},
						},
					}, nil
				},
			},
			wantContains: "automation",
			wantError:    false,
		},
		{
			name:         "missing entity_id",
			args:         map[string]any{"format": "json"},
			client:       &mockAnalysisClient{},
			wantContains: "entity_id is required",
			wantError:    true,
		},
		{
			name: "invalid entity_id",
			args: map[string]any{
				"entity_id": "light.living_room",
				"format":    "json",
			},
			client:       &mockAnalysisClient{},
			wantContains: "must be an automation or script",
			wantError:    true,
		},
		{
			name: "automation not found",
			args: map[string]any{
				"entity_id": "automation.nonexistent",
				"format":    "json",
			},
			client: &mockAnalysisClient{
				GetAutomationFn: func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					return nil, errors.New("not found")
				},
			},
			wantContains: "Error getting dependencies",
			wantError:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := NewAnalysisHandlers()
			result, err := h.handleGetEntityDependencies(context.Background(), tt.client, tt.args)

			if err != nil {
				t.Errorf("handleGetEntityDependencies() returned error: %v", err)
				return
			}

			if result == nil {
				t.Fatal("handleGetEntityDependencies() returned nil result")
			}

			if result.IsError != tt.wantError {
				t.Errorf("handleGetEntityDependencies() IsError = %v, want %v", result.IsError, tt.wantError)
			}

			if len(result.Content) == 0 {
				t.Fatal("handleGetEntityDependencies() returned empty content")
			}

			text := result.Content[0].Text
			if !strings.Contains(text, tt.wantContains) {
				t.Errorf("handleGetEntityDependencies() result = %q, want to contain %q", text, tt.wantContains)
			}
		})
	}
}

// TestGetEntityDependencies_EntitiesOutsideEntityID verifies that entities given anywhere in
// a step are listed, as the reverse lookups find them, and that names shaped like an entity
// ID (actions, triggers, events) are not (#571).
func TestGetEntityDependencies_EntitiesOutsideEntityID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		step map[string]any
		want []string
	}{
		{"snapshot_entities", map[string]any{"action": "scene.create", "data": map[string]any{
			"scene_id": "before", "snapshot_entities": []any{"light.a", "light.b"},
		}}, []string{"light.a", "light.b"}},
		{"variables", map[string]any{"variables": map[string]any{
			"lamp": "light.a", "nested": map[string]any{"lamps": []any{"light.b"}}, "count": 2,
		}}, []string{"light.a", "light.b"}},
		{"scene shorthand", map[string]any{"scene": "scene.evening"}, []string{"scene.evening"}},
		{"numeric_state limit", map[string]any{
			"condition": "numeric_state", "entity_id": "sensor.a", "above": "input_number.limit",
		}, []string{"input_number.limit", "sensor.a"}},
		{"template", map[string]any{"variables": map[string]any{
			"x": "{{ states('sensor.a') }} {{ is_state(\"light.b\", 'on') }} {{ states.sensor.c.state }}",
		}}, []string{"light.b", "sensor.a", "sensor.c"}},
		{"template names that are no entities", map[string]any{"variables": map[string]any{
			"x": "{{ trigger.to_state.state }} {{ states.light | map(attribute='attributes.friendly_name') | list }} {{ s | map(attribute='context.user_id') }}",
		}}, nil},
		{"text naming an entity", map[string]any{"action": "notify.phone", "data": map[string]any{
			"message": "check 'light.a' now",
		}}, nil},
		{"comma-separated entity_id", map[string]any{"action": "light.toggle", "data": map[string]any{
			"entity_id": "light.a, light.b",
		}}, []string{"light.a", "light.b"}},
		{"comma-separated variable", map[string]any{"variables": map[string]any{
			"lamps": "light.a, light.b", "text": "light.c, please",
		}}, []string{"light.a", "light.b"}},
		{"service name", map[string]any{"service": "light.turn_on"}, nil},
		{"condition template", map[string]any{"condition": "{{ is_state('light.a', 'on') }}"}, []string{"light.a"}},
		{"action template", map[string]any{
			"action": "{{ 'light.turn_on' if is_state('sensor.a', 'on') or states.sensor.b.state else 'light.turn_off' }}",
		}, []string{"sensor.a", "sensor.b"}},
		{"event type templates", map[string]any{"wait_for_trigger": []any{
			map[string]any{"trigger": "event", "event_type": []any{"timer.started", "{{ states('sensor.a') }}"}},
		}}, []string{"sensor.a"}},
		{"variables named like name keys", map[string]any{"variables": map[string]any{
			"trigger": "binary_sensor.a", "event": []any{"light.b"},
		}}, []string{"binary_sensor.a", "light.b"}},
		{"action list inside a variable", map[string]any{"variables": map[string]any{
			"steps": []any{map[string]any{"action": "light.turn_on"}},
		}}, nil},
		{"condition template with quoted IDs", map[string]any{
			"condition": "{{ expand('light.a', 'light.b') | list | count > 0 and states['light.c'].state == 'on' }}",
		}, []string{"light.a", "light.b", "light.c"}},
		{"action template with states index", map[string]any{
			"action": "{{ 'light.turn_on' if states['sensor.a'].state == 'on' else 'light.turn_off' }}",
		}, []string{"sensor.a"}},
		{"entity_id template", map[string]any{"action": "light.turn_on", "target": map[string]any{
			"entity_id": "{{ ['light.a','light.b'] | first }}",
		}}, []string{"light.a", "light.b"}},
		{"entity_id template without IDs", map[string]any{"variables": map[string]any{
			"entity_id": "{{ trigger.entity_id }}",
		}}, nil},
		{"entity_id template with IDs outside the tags", map[string]any{"action": "light.turn_on", "target": map[string]any{
			"entity_id": "{% if is_state('sun.sun', 'below_horizon') %}light.a{# night #}{% else %}\n  light.b\n{% endif %}",
		}}, []string{"light.a", "light.b", "sun.sun"}},
		{"entity_id list with a template", map[string]any{"action": "light.turn_on", "target": map[string]any{
			"entity_id": "light.a, {{ states('input_text.extra') }}, light.{{ room }}, light.room{{ n }}, {{ d }}light.x",
		}}, []string{"input_text.extra", "light.a"}},
		{"templated action with names outside the tags", map[string]any{
			"action": "{% if is_state('sun.sun', 'below_horizon') %}light.turn_on{% else %}light.turn_off{% endif %}",
		}, []string{"sun.sun"}},
		{"IDs joined into a list", map[string]any{"action": "light.turn_on", "target": map[string]any{
			"entity_id": "{{ 'light.a' ~ ', ' ~ 'light.b' + \",\" + 'light.c' }}",
		}}, []string{"light.a", "light.b", "light.c"}},
		{"concatenated IDs", map[string]any{"variables": map[string]any{
			"x": "{{ states('sensor.battery_' ~ room) }} {{ states('sensor.room' ~ n) }} {{ states(\"sensor.x\"+n) }} {{ states('sensor.a') + 1 }}",
		}}, []string{"sensor.a"}},
		{"template import", map[string]any{"variables": map[string]any{
			"x": "{% from 'tools.jinja' import f %}{{ f('light.a') }}",
		}}, []string{"light.a"}},
		{"trigger and condition names", map[string]any{
			"if":   []any{map[string]any{"condition": "light.is_on", "target": map[string]any{"entity_id": "light.a"}}},
			"then": []any{map[string]any{"wait_for_trigger": []any{map[string]any{"trigger": "light.turned_on"}, map[string]any{"platform": "light.turned_on"}}}},
		}, []string{"light.a"}},
		{"event names", map[string]any{"wait_for_trigger": []any{
			map[string]any{"trigger": "event", "event_type": "timer.finished", "event_data": map[string]any{"entity_id": "timer.a"}},
			map[string]any{"trigger": "event", "event_type": []any{"timer.started", "timer.paused"}},
		}}, []string{"timer.a"}},
		{"fired event name", map[string]any{"event": "my.event", "event_data": map[string]any{"lamp": "light.a"}}, []string{"light.a"}},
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

// TestGetEntityDependencies_ExplicitUseWins verifies that an entity's entry describes its use
// as entity_id or target even when a plain value named it first.
func TestGetEntityDependencies_ExplicitUseWins(t *testing.T) {
	t.Parallel()

	text := scriptDependenciesText(t, &homeassistant.ScriptConfig{Sequence: []any{
		map[string]any{"variables": map[string]any{"lamp": "light.a", "other": "light.b"}},
		toggleStep("light.a"),
	}}, "json")
	var deps EntityDependencies
	if err := json.Unmarshal([]byte(text), &deps); err != nil {
		t.Fatalf("json.Unmarshal: %v\n%s", err, text)
	}
	want := []DependencyEntry{
		{EntityID: "light.a", Type: "target", Description: "Action target"},
		{EntityID: "light.b", Type: "reference", Description: "Named in a value"},
	}
	if !slices.Equal(deps.Dependencies.Actions, want) {
		t.Errorf("actions = %+v, want %+v", deps.Dependencies.Actions, want)
	}
}

// TestGetEntityDependencies_ConfigSections verifies that entities named outside the step
// lists (variables, trigger_variables, fields, blueprint input) are listed as variables.
func TestGetEntityDependencies_ConfigSections(t *testing.T) {
	t.Parallel()

	const automationJSON = `{"variables":{"lamp":"light.a"},"trigger_variables":{"m":"binary_sensor.b"},
		"use_blueprint":{"path":"x/y.yaml","input":{"trigger":"light.c"}}}`
	const scriptJSON = `{"sequence":[],"variables":{"lamp":"light.a"},"fields":{"lamp":{"default":"light.b"}},
		"use_blueprint":{"path":"x/y.yaml","input":{"lamps":["light.c"]}}}`
	tests := []struct {
		name, entityID string
		want           []string
	}{
		{"automation", "automation.evening", []string{"binary_sensor.b", "light.a", "light.c"}},
		{"script", "script.evening", []string{"light.a", "light.b", "light.c"}},
	}
	client := &mockAnalysisClient{
		GetAutomationFn: func(context.Context, string) (*homeassistant.Automation, error) {
			var cfg homeassistant.AutomationConfig
			err := json.Unmarshal([]byte(automationJSON), &cfg)
			return &homeassistant.Automation{EntityID: "automation.evening", Config: &cfg}, err
		},
		GetScriptConfigFn: func(context.Context, string) (*homeassistant.ScriptConfig, error) {
			var cfg homeassistant.ScriptConfig
			err := json.Unmarshal([]byte(scriptJSON), &cfg)
			return &cfg, err
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			call := func(format string) string {
				result, err := NewAnalysisHandlers().handleGetEntityDependencies(context.Background(), client, map[string]any{
					"entity_id": tt.entityID, "format": format,
				})
				if err != nil || result.IsError {
					t.Fatalf("handleGetEntityDependencies() = %+v, %v", result, err)
				}
				return result.Content[0].Text
			}
			var deps EntityDependencies
			if err := json.Unmarshal([]byte(call("json")), &deps); err != nil {
				t.Fatalf("json.Unmarshal: %v", err)
			}
			if !slices.Equal(deps.Dependencies.Variables, tt.want) {
				t.Errorf("variables = %v, want %v", deps.Dependencies.Variables, tt.want)
			}
			line := "- Variables: " + strings.Join(tt.want, ", ")
			if !strings.Contains(deps.Summary, line) {
				t.Errorf("summary = %q, want to contain %q", deps.Summary, line)
			}
			if text := call("natural"); !strings.Contains(text, line) {
				t.Errorf("natural output = %q, want to contain %q", text, line)
			}
		})
	}
}

func TestAnalysisHandlers_extractDependenciesRecursive(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name       string
		val        any
		wantCount  int
		wantEntity string
	}{
		{
			name:      "nil value returns empty",
			val:       nil,
			wantCount: 0,
		},
		{
			name:       "map with entity_id",
			val:        map[string]any{"entity_id": "light.living_room", "platform": "state"},
			wantCount:  1,
			wantEntity: "light.living_room",
		},
		{
			name: "map with target.entity_id",
			val: map[string]any{
				"service": "light.turn_on",
				"target":  map[string]any{"entity_id": "light.bedroom"},
			},
			wantCount:  1,
			wantEntity: "light.bedroom",
		},
		{
			name: "slice with multiple entities",
			val: []any{
				map[string]any{"entity_id": "light.living_room"},
				map[string]any{"entity_id": "light.bedroom"},
			},
			wantCount: 2,
		},
		{
			name: "nested structure with choose",
			val: map[string]any{
				"choose": []any{
					map[string]any{
						"conditions": []any{
							map[string]any{"entity_id": "sensor.motion"},
						},
						"sequence": []any{
							map[string]any{"entity_id": "light.hallway"},
						},
					},
				},
			},
			wantCount: 2,
		},
		{
			name: "entity_id as slice",
			val: map[string]any{
				"entity_id": []any{"light.one", "light.two"},
			},
			wantCount:  2,
			wantEntity: "light.two",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			seen := make(map[string]DependencyEntry)
			h.extractDependenciesRecursive(tt.val, seen)

			if len(seen) != tt.wantCount {
				t.Errorf("extractDependenciesRecursive() found %d entities, want %d", len(seen), tt.wantCount)
			}

			if tt.wantEntity != "" {
				if _, exists := seen[tt.wantEntity]; !exists {
					t.Errorf("extractDependenciesRecursive() did not find expected entity %q", tt.wantEntity)
				}
			}
		})
	}
}

func TestAnalysisHandlers_extractDirectEntityDependency(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name            string
		m               map[string]any
		preSeen         map[string]DependencyEntry
		wantCount       int
		wantEntity      string
		wantType        string
		wantEntities    []string
		wantDescription string
	}{
		{
			name:      "empty map",
			m:         map[string]any{},
			wantCount: 0,
		},
		{
			name:       "map with entity_id and platform",
			m:          map[string]any{"entity_id": "sensor.temp", "platform": "state"},
			wantCount:  1,
			wantEntity: "sensor.temp",
			wantType:   "state",
		},
		{
			name:       "map with entity_id and service",
			m:          map[string]any{"entity_id": "light.test", "service": "light.turn_on"},
			wantCount:  1,
			wantEntity: "light.test",
			wantType:   "service_call",
		},
		{
			name:       "duplicate entity not added",
			m:          map[string]any{"entity_id": "light.existing"},
			preSeen:    map[string]DependencyEntry{"light.existing": {EntityID: "light.existing", Type: "original"}},
			wantCount:  1,
			wantEntity: "light.existing",
		},
		{
			name: "list entity_id adds every entity",
			m: map[string]any{
				"platform":  "state",
				"entity_id": []any{"binary_sensor.a", "binary_sensor.b"},
				"to":        "on",
			},
			wantCount:       2,
			wantEntities:    []string{"binary_sensor.a", "binary_sensor.b"},
			wantType:        "state",
			wantDescription: "State changes to 'on'",
		},
		{
			name:         "list entity_id skips non-string and empty items",
			m:            map[string]any{"entity_id": []any{"light.a", 42, ""}},
			wantCount:    1,
			wantEntities: []string{"light.a"},
		},
		{
			name:      "empty list entity_id",
			m:         map[string]any{"entity_id": []any{}},
			wantCount: 0,
		},
		{
			name:         "list entity_id keeps earlier entry and adds the rest",
			m:            map[string]any{"entity_id": []any{"light.existing", "light.new"}},
			preSeen:      map[string]DependencyEntry{"light.existing": {EntityID: "light.existing", Type: "original"}},
			wantCount:    2,
			wantEntities: []string{"light.existing", "light.new"},
		},
		{
			name:         "comma-separated entity_id string adds every entity",
			m:            map[string]any{"entity_id": "light.a, light.b"},
			wantCount:    2,
			wantEntities: []string{"light.a", "light.b"},
		},
		{
			name:         "lenient: comma inside a list item is split too (HA rejects this config)",
			m:            map[string]any{"entity_id": []any{"light.a, light.b", "light.c"}},
			wantCount:    3,
			wantEntities: []string{"light.a", "light.b", "light.c"},
		},
		{
			name:         "trailing comma drops the empty part",
			m:            map[string]any{"entity_id": "light.a,"},
			wantCount:    1,
			wantEntities: []string{"light.a"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			seen := make(map[string]DependencyEntry)
			maps.Copy(seen, tt.preSeen)

			h.extractDirectEntityDependency(tt.m, seen)

			if len(seen) != tt.wantCount {
				t.Errorf("extractDirectEntityDependency() found %d entities, want %d", len(seen), tt.wantCount)
			}

			for id, pre := range tt.preSeen {
				if seen[id] != pre {
					t.Errorf("extractDirectEntityDependency() overwrote %q: got %+v, want %+v", id, seen[id], pre)
				}
			}

			if tt.wantEntity != "" && tt.wantType != "" {
				if entry, exists := seen[tt.wantEntity]; exists && entry.Type != tt.wantType {
					t.Errorf("extractDirectEntityDependency() type = %q, want %q", entry.Type, tt.wantType)
				}
			}

			for _, id := range tt.wantEntities {
				entry, exists := seen[id]
				if !exists {
					t.Errorf("extractDirectEntityDependency() did not find expected entity %q", id)
					continue
				}
				if _, pre := tt.preSeen[id]; pre {
					continue
				}
				if entry.Type != tt.wantType {
					t.Errorf("extractDirectEntityDependency() %q type = %q, want %q", id, entry.Type, tt.wantType)
				}
				if tt.wantDescription != "" && entry.Description != tt.wantDescription {
					t.Errorf("extractDirectEntityDependency() %q description = %q, want %q", id, entry.Description, tt.wantDescription)
				}
			}
		})
	}
}

func TestAnalysisHandlers_extractTargetEntityDependency(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name         string
		m            map[string]any
		wantCount    int
		wantEntity   string
		wantEntities []string
	}{
		{
			name:      "no target field",
			m:         map[string]any{"entity_id": "light.test"},
			wantCount: 0,
		},
		{
			name:      "target is not a map",
			m:         map[string]any{"target": "not_a_map"},
			wantCount: 0,
		},
		{
			name: "target with entity_id",
			m: map[string]any{
				"service": "light.turn_on",
				"target":  map[string]any{"entity_id": "light.target"},
			},
			wantCount:  1,
			wantEntity: "light.target",
		},
		{
			name: "target without entity_id",
			m: map[string]any{
				"target": map[string]any{"area_id": "living_room"},
			},
			wantCount: 0,
		},
		{
			name: "target with list entity_id adds every entity",
			m: map[string]any{
				"service": "light.turn_on",
				"target":  map[string]any{"entity_id": []any{"light.a", "light.b"}},
			},
			wantCount:    2,
			wantEntities: []string{"light.a", "light.b"},
		},
		{
			name: "target with comma-separated entity_id adds every entity",
			m: map[string]any{
				"service": "light.turn_on",
				"target":  map[string]any{"entity_id": "light.a,light.b"},
			},
			wantCount:    2,
			wantEntities: []string{"light.a", "light.b"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			seen := make(map[string]DependencyEntry)
			h.extractTargetEntityDependency(tt.m, seen)

			if len(seen) != tt.wantCount {
				t.Errorf("extractTargetEntityDependency() found %d entities, want %d", len(seen), tt.wantCount)
			}

			if tt.wantEntity != "" {
				if entry, exists := seen[tt.wantEntity]; !exists {
					t.Errorf("extractTargetEntityDependency() did not find expected entity %q", tt.wantEntity)
				} else if entry.Type != "target" {
					t.Errorf("extractTargetEntityDependency() type = %q, want 'target'", entry.Type)
				}
			}

			for _, id := range tt.wantEntities {
				entry, exists := seen[id]
				if !exists {
					t.Errorf("extractTargetEntityDependency() did not find expected entity %q", id)
					continue
				}
				if entry.Type != "target" || entry.Description != "Action target" {
					t.Errorf("extractTargetEntityDependency() %q = %+v, want type 'target', description 'Action target'", id, entry)
				}
			}
		})
	}
}

func TestAnalysisHandlers_dependenciesToSortedSlice(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	tests := []struct {
		name string
		seen map[string]DependencyEntry
		want []string
	}{
		{
			name: "empty map",
			seen: map[string]DependencyEntry{},
			want: []string{},
		},
		{
			name: "single entry",
			seen: map[string]DependencyEntry{
				"light.test": {EntityID: "light.test"},
			},
			want: []string{"light.test"},
		},
		{
			name: "multiple entries sorted",
			seen: map[string]DependencyEntry{
				"sensor.z": {EntityID: "sensor.z"},
				"light.a":  {EntityID: "light.a"},
				"switch.m": {EntityID: "switch.m"},
			},
			want: []string{"light.a", "sensor.z", "switch.m"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result := h.dependenciesToSortedSlice(tt.seen)

			if len(result) != len(tt.want) {
				t.Errorf("dependenciesToSortedSlice() returned %d entries, want %d", len(result), len(tt.want))
				return
			}

			for i, expected := range tt.want {
				if result[i].EntityID != expected {
					t.Errorf("dependenciesToSortedSlice()[%d] = %q, want %q", i, result[i].EntityID, expected)
				}
			}
		})
	}
}

// TestGetEntityDependencies_Script verifies that a script's dependencies come from its
// stored config: Home Assistant does not expose "sequence" as a state attribute.
func TestGetEntityDependencies_Script(t *testing.T) {
	t.Parallel()

	const scriptEntityID = "script.evening"
	state := func(_ context.Context, id string) (*homeassistant.Entity, error) {
		return &homeassistant.Entity{
			EntityID:   id,
			State:      "off",
			Attributes: map[string]any{"friendly_name": "Evening", "mode": "single", "current": 0},
		}, nil
	}
	call := func(t *testing.T, client homeassistant.Client) (text string, isError bool) {
		t.Helper()
		result, err := NewAnalysisHandlers().handleGetEntityDependencies(context.Background(), client, map[string]any{
			"entity_id": scriptEntityID,
			"format":    "json",
		})
		if err != nil {
			t.Fatalf("handleGetEntityDependencies() returned error: %v", err)
		}
		if result == nil || len(result.Content) == 0 {
			t.Fatal("handleGetEntityDependencies() returned no content")
		}
		return result.Content[0].Text, result.IsError
	}
	parse := func(t *testing.T, text string) EntityDependencies {
		t.Helper()
		var deps EntityDependencies
		if err := json.Unmarshal([]byte(text), &deps); err != nil {
			t.Fatalf("json.Unmarshal: %v\n%s", err, text)
		}
		if deps.Dependencies == nil {
			t.Fatalf("dependencies missing: %s", text)
		}
		return deps
	}

	t.Run("reads the sequence from the config", func(t *testing.T) {
		t.Parallel()
		text, isError := call(t, &mockAnalysisClient{
			GetStateFn: state,
			GetScriptConfigFn: func(_ context.Context, id string) (*homeassistant.ScriptConfig, error) {
				if id != scriptEntityID {
					return nil, fmt.Errorf("wrong entity ID: %s", id)
				}
				return &homeassistant.ScriptConfig{Sequence: []any{
					map[string]any{"action": "light.turn_on", "target": map[string]any{
						"entity_id": []any{"light.hall", "light.porch"},
						"area_id":   "kitchen",
						"device_id": "device1",
					}},
				}}, nil
			},
		})
		if isError {
			t.Fatalf("IsError = true: %s", text)
		}
		deps := parse(t, text)
		if deps.FriendlyName != "Evening" {
			t.Errorf("friendly_name = %q, want %q", deps.FriendlyName, "Evening")
		}
		var actions []string
		for _, a := range deps.Dependencies.Actions {
			actions = append(actions, a.EntityID)
		}
		for _, c := range []struct {
			name      string
			got, want []string
		}{
			{"actions", actions, []string{"light.hall", "light.porch"}},
			{"services", deps.Dependencies.Services, []string{"light.turn_on"}},
			{"areas", deps.Dependencies.Areas, []string{"kitchen"}},
			{"devices", deps.Dependencies.Devices, []string{"device1"}},
		} {
			if !slices.Equal(c.got, c.want) {
				t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
			}
		}
	})

	t.Run("reports a failed config read", func(t *testing.T) {
		t.Parallel()
		text, isError := call(t, &mockAnalysisClient{
			GetStateFn: state,
			GetScriptConfigFn: func(context.Context, string) (*homeassistant.ScriptConfig, error) {
				return nil, errors.New("boom")
			},
		})
		if !isError || !strings.Contains(text, "boom") {
			t.Errorf("got IsError = %v, text %q; want an error containing \"boom\"", isError, text)
		}
	})

	t.Run("says when there is no config", func(t *testing.T) {
		t.Parallel()
		text, isError := call(t, &mockAnalysisClient{
			GetStateFn: state,
			GetScriptConfigFn: func(context.Context, string) (*homeassistant.ScriptConfig, error) {
				return nil, nil
			},
		})
		if isError {
			t.Fatalf("IsError = true: %s", text)
		}
		if want := "Script configuration not available"; parse(t, text).Summary != want {
			t.Errorf("output = %s, want summary %q", text, want)
		}
	})
}

// TestGetEntityDependencies_AutomationNameFromAlias verifies that get_entity_dependencies
// names an automation by its config alias when GetAutomation (automation/config) leaves
// FriendlyName empty, as the real HA config endpoint does (#423). The guard row pins that a
// nil Config still neither panics nor fails.
func TestGetEntityDependencies_AutomationNameFromAlias(t *testing.T) {
	t.Parallel()

	aliasClient := &mockAnalysisClient{
		GetAutomationFn: func(_ context.Context, _ string) (*homeassistant.Automation, error) {
			return &homeassistant.Automation{
				EntityID: "automation.kitchen_lights",
				Config: &homeassistant.AutomationConfig{
					Alias: "Kitchen Lights",
					Triggers: []any{
						map[string]any{"platform": "state", "entity_id": "binary_sensor.motion_kitchen", "to": "on"},
					},
				},
			}, nil
		},
	}

	call := func(t *testing.T, client homeassistant.Client, format string) string {
		t.Helper()
		result, err := NewAnalysisHandlers().handleGetEntityDependencies(context.Background(), client, map[string]any{
			"entity_id": "automation.kitchen_lights",
			"format":    format,
		})
		if err != nil {
			t.Fatalf("handleGetEntityDependencies() returned error: %v", err)
		}
		if result == nil || len(result.Content) == 0 {
			t.Fatal("handleGetEntityDependencies() returned no content")
		}
		if result.IsError {
			t.Fatalf("handleGetEntityDependencies() IsError = true: %s", result.Content[0].Text)
		}
		return result.Content[0].Text
	}

	t.Run("natural", func(t *testing.T) {
		t.Parallel()
		text := call(t, aliasClient, "natural")
		want := "automation.kitchen_lights (Kitchen Lights) - automation"
		if !strings.Contains(text, want) {
			t.Errorf("natural output = %q, want to contain %q", text, want)
		}
	})

	t.Run("json", func(t *testing.T) {
		t.Parallel()
		text := call(t, aliasClient, "json")
		var deps EntityDependencies
		if err := json.Unmarshal([]byte(text), &deps); err != nil {
			t.Fatalf("json.Unmarshal: %v\n%s", err, text)
		}
		if deps.FriendlyName != "Kitchen Lights" {
			t.Errorf("friendly_name = %q, want %q", deps.FriendlyName, "Kitchen Lights")
		}
		if want := "'Kitchen Lights' (automation)"; !strings.Contains(deps.Summary, want) {
			t.Errorf("summary = %q, want to contain %q", deps.Summary, want)
		}
	})

	// Guard: passes today and must keep passing.
	t.Run("nil config", func(t *testing.T) {
		t.Parallel()
		nilConfigClient := &mockAnalysisClient{
			GetAutomationFn: func(_ context.Context, _ string) (*homeassistant.Automation, error) {
				return &homeassistant.Automation{EntityID: "automation.kitchen_lights"}, nil
			},
		}
		text := call(t, nilConfigClient, "json")
		if want := "Automation configuration not available"; !strings.Contains(text, want) {
			t.Errorf("json output = %q, want to contain %q", text, want)
		}
	})
}

// TestGetEntityDependencies_UnknownReferences verifies that values shaped like an entity ID
// stay listed, but are marked when no entity has that ID (#575).
func TestGetEntityDependencies_UnknownReferences(t *testing.T) {
	t.Parallel()

	const unknownLine = "- Not found as entities (deleted, or no entity ID): "
	states := func(ids ...string) func(context.Context) ([]homeassistant.Entity, error) {
		return func(context.Context) ([]homeassistant.Entity, error) {
			var entities []homeassistant.Entity
			for _, id := range ids {
				entities = append(entities, homeassistant.Entity{EntityID: id})
			}
			return entities, nil
		}
	}
	registry := func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
		return []homeassistant.EntityRegistryEntry{{EntityID: "light.disabled", DisabledBy: "user"}}, nil
	}
	failing := errors.New("connection lost")
	cfg := &homeassistant.ScriptConfig{
		Variables: map[string]any{"act": "light.turn_on", "lamp": "light.a"},
		Sequence: []any{
			map[string]any{"action": "camera.snapshot", "data": map[string]any{"filename": "snapshot.jpg"}},
			map[string]any{"variables": map[string]any{"x": "light.a", "y": "light.disabled", "z": "light.deleted"}},
			toggleStep("light.explicit"),
		},
	}
	tests := []struct {
		name       string
		cfg        *homeassistant.ScriptConfig
		statesFn   func(context.Context) ([]homeassistant.Entity, error)
		registryFn func(context.Context) ([]homeassistant.EntityRegistryEntry, error)
		want       []string
		wantErr    bool
	}{
		{"unknown values", cfg, states("light.a"), registry, []string{"light.deleted", "light.turn_on", "snapshot.jpg"}, false},
		{"all known without registry", cfg, states("light.a", "light.disabled", "light.deleted", "light.turn_on", "snapshot.jpg"),
			func(context.Context) ([]homeassistant.EntityRegistryEntry, error) { return nil, failing }, nil, false},
		{"states fail", cfg, func(context.Context) ([]homeassistant.Entity, error) { return nil, failing }, registry, nil, true},
		{"registry fails", cfg, states("light.a"),
			func(context.Context) ([]homeassistant.EntityRegistryEntry, error) { return nil, failing }, nil, true},
		{"nothing to check", &homeassistant.ScriptConfig{Sequence: []any{toggleStep("light.explicit")}},
			func(context.Context) ([]homeassistant.Entity, error) { return nil, failing }, registry, nil, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := &mockAnalysisClient{
				GetScriptConfigFn:   func(context.Context, string) (*homeassistant.ScriptConfig, error) { return tt.cfg, nil },
				GetStatesFn:         tt.statesFn,
				GetEntityRegistryFn: tt.registryFn,
			}
			call := func(format string) string {
				result, err := NewAnalysisHandlers().handleGetEntityDependencies(context.Background(), client, map[string]any{
					"entity_id": "script.evening", "format": format,
				})
				if err != nil || result.IsError {
					t.Fatalf("handleGetEntityDependencies() = %+v, %v", result, err)
				}
				return result.Content[0].Text
			}

			var deps struct {
				Unknown      []string `json:"unknown_references"`
				CheckError   string   `json:"reference_check_error"`
				Dependencies DependencyCategories
			}
			if err := json.Unmarshal([]byte(call("json")), &deps); err != nil {
				t.Fatalf("json.Unmarshal: %v", err)
			}
			if !slices.Equal(deps.Unknown, tt.want) {
				t.Errorf("unknown_references = %v, want %v", deps.Unknown, tt.want)
			}
			if got := strings.Contains(deps.CheckError, failing.Error()); got != tt.wantErr {
				t.Errorf("reference_check_error = %q, want error %v", deps.CheckError, tt.wantErr)
			}
			if tt.cfg == cfg && !slices.Contains(deps.Dependencies.Variables, "light.turn_on") {
				t.Errorf("variables = %v, must keep the unknown value", deps.Dependencies.Variables)
			}

			text := call("natural")
			if len(tt.want) > 0 && !strings.Contains(text, unknownLine+strings.Join(tt.want, ", ")) {
				t.Errorf("natural output = %q, want the unknown references", text)
			}
			if len(tt.want) == 0 && strings.Contains(text, unknownLine) {
				t.Errorf("natural output = %q, must not list unknown references", text)
			}
			if got := strings.Contains(text, failing.Error()); got != tt.wantErr {
				t.Errorf("natural output = %q, want check error %v", text, tt.wantErr)
			}
		})
	}
}
