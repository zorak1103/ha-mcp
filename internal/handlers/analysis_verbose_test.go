package handlers

import (
	"context"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

func TestSummarizeTriggerNode_State(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		node     map[string]any
		entityID string
		want     string
	}{
		{
			name:     "string to",
			node:     map[string]any{"trigger": "state", "entity_id": "binary_sensor.a", "to": "on"},
			entityID: "binary_sensor.a",
			want:     `state binary_sensor.a → "on"`,
		},
		{
			name:     "list to",
			node:     map[string]any{"trigger": "state", "entity_id": "binary_sensor.a", "to": []any{"on", "unavailable"}},
			entityID: "binary_sensor.a",
			want:     `state binary_sensor.a → "on" or "unavailable"`,
		},
		{
			name:     "list from, string to",
			node:     map[string]any{"trigger": "state", "entity_id": "binary_sensor.a", "from": []any{"off", "unknown"}, "to": "on"},
			entityID: "binary_sensor.a",
			want:     `state binary_sensor.a from "off" or "unknown" → "on"`,
		},
		{
			name:     "single-item list to with id",
			node:     map[string]any{"trigger": "state", "entity_id": "binary_sensor.a", "to": []any{"on"}, "id": "t1"},
			entityID: "binary_sensor.a",
			want:     `state binary_sensor.a → "on" (id: "t1")`,
		},
		{
			name:     "list entity_id falls back to analyzed entity",
			node:     map[string]any{"trigger": "state", "entity_id": []any{"binary_sensor.a", "binary_sensor.b"}, "to": "on"},
			entityID: "binary_sensor.b",
			want:     `state binary_sensor.b → "on"`,
		},
		{
			name:     "empty list to reads as absent",
			node:     map[string]any{"trigger": "state", "entity_id": "binary_sensor.a", "to": []any{}},
			entityID: "binary_sensor.a",
			want:     `state binary_sensor.a`,
		},
		{
			name:     "null to means state changes only",
			node:     map[string]any{"trigger": "state", "entity_id": "binary_sensor.a", "to": nil},
			entityID: "binary_sensor.a",
			want:     `state binary_sensor.a (state changes only)`,
		},
		{
			name:     "null from with id",
			node:     map[string]any{"trigger": "state", "entity_id": "binary_sensor.a", "from": nil, "id": "t1"},
			entityID: "binary_sensor.a",
			want:     `state binary_sensor.a (state changes only) (id: "t1")`,
		},
		{
			name:     "legacy platform key with list to",
			node:     map[string]any{"platform": "state", "entity_id": "binary_sensor.a", "to": []any{"on", "off"}},
			entityID: "binary_sensor.a",
			want:     `state binary_sensor.a → "on" or "off"`,
		},
		{
			name:     "mixed list to keeps string items",
			node:     map[string]any{"trigger": "state", "entity_id": "binary_sensor.a", "to": []any{"on", 5}},
			entityID: "binary_sensor.a",
			want:     `state binary_sensor.a → "on"`,
		},
		{
			name:     "all non-string list to reads as absent",
			node:     map[string]any{"trigger": "state", "entity_id": "binary_sensor.a", "to": []any{1, 2}},
			entityID: "binary_sensor.a",
			want:     `state binary_sensor.a`,
		},
		{
			// Deliberate: an empty string counts as absent.
			name:     "empty string from reads as absent",
			node:     map[string]any{"trigger": "state", "entity_id": "binary_sensor.a", "from": "", "to": "on"},
			entityID: "binary_sensor.a",
			want:     `state binary_sensor.a → "on"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := summarizeTriggerNode(tt.node, tt.entityID); got != tt.want {
				t.Errorf("summarizeTriggerNode() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSummarizeConditionNode_State(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		node map[string]any
		want string
	}{
		{
			name: "string state",
			node: map[string]any{"condition": "state", "entity_id": "binary_sensor.b", "state": "on"},
			want: `state binary_sensor.b = "on"`,
		},
		{
			name: "list entity_id and list state",
			node: map[string]any{"condition": "state", "entity_id": []any{"binary_sensor.b", "binary_sensor.c"}, "state": []any{"on", "open"}},
			want: `state binary_sensor.b = "on" or "open"`,
		},
		{
			name: "empty list state reads as absent",
			node: map[string]any{"condition": "state", "entity_id": "binary_sensor.b", "state": []any{}},
			want: `state binary_sensor.b`,
		},
		{
			name: "single-item list state",
			node: map[string]any{"condition": "state", "entity_id": "binary_sensor.b", "state": []any{"on"}},
			want: `state binary_sensor.b = "on"`,
		},
		{
			name: "mixed list state keeps string items",
			node: map[string]any{"condition": "state", "entity_id": "binary_sensor.b", "state": []any{"on", 5}},
			want: `state binary_sensor.b = "on"`,
		},
		{
			name: "all non-string list state reads as absent",
			node: map[string]any{"condition": "state", "entity_id": "binary_sensor.b", "state": []any{1, 2}},
			want: `state binary_sensor.b`,
		},
		{
			name: "null state reads as absent",
			node: map[string]any{"condition": "state", "entity_id": "binary_sensor.b", "state": nil},
			want: `state binary_sensor.b`,
		},
		{
			// Deliberate: an empty string counts as absent, matching get_entity_dependencies.
			name: "empty string state reads as absent",
			node: map[string]any{"condition": "state", "entity_id": "binary_sensor.b", "state": ""},
			want: `state binary_sensor.b`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := summarizeConditionNode(tt.node, "binary_sensor.b"); got != tt.want {
				t.Errorf("summarizeConditionNode() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAnalysisHandlers_collectEntityExcerpts(t *testing.T) {
	t.Parallel()

	entityID := "binary_sensor.door"
	config := &homeassistant.AutomationConfig{
		Triggers: []any{
			map[string]any{
				"platform":  "state",
				"entity_id": entityID,
				"to":        "on",
				"id":        "door_open",
			},
		},
		Conditions: []any{
			map[string]any{
				"condition": "state",
				"entity_id": entityID,
				"state":     "off",
			},
		},
		Actions: []any{
			map[string]any{
				"action": "light.turn_on",
				"target": map[string]any{"entity_id": "light.hall"},
			},
			// Entity in choose branch
			map[string]any{
				"choose": []any{
					map[string]any{
						"conditions": []any{
							map[string]any{"condition": "state", "entity_id": entityID, "state": "on"},
						},
					},
				},
			},
		},
	}

	excerpts := collectEntityExcerpts(config, entityID)

	// Expect: 1 trigger + 1 condition + 1 choose action (direct action doesn't reference entity)
	if len(excerpts) != 3 {
		t.Errorf("expected 3 excerpts, got %d: %+v", len(excerpts), excerpts)
	}

	// Check sections
	sections := make(map[string]int)
	for _, ex := range excerpts {
		sections[ex.Section]++
	}
	if sections["trigger"] != 1 {
		t.Errorf("expected 1 trigger excerpt, got %d", sections["trigger"])
	}
	if sections["condition"] != 1 {
		t.Errorf("expected 1 condition excerpt, got %d", sections["condition"])
	}
	if sections["action"] != 1 {
		t.Errorf("expected 1 action excerpt, got %d", sections["action"])
	}

	// Check trigger summary contains key info
	triggerExcerpt := excerpts[0]
	if !strings.Contains(triggerExcerpt.Summary, "on") {
		t.Errorf("trigger excerpt should contain 'on', got: %q", triggerExcerpt.Summary)
	}
	if !strings.Contains(triggerExcerpt.Summary, "door_open") {
		t.Errorf("trigger excerpt should contain id 'door_open', got: %q", triggerExcerpt.Summary)
	}
}

func TestSummarizeConfigNode(t *testing.T) {
	t.Parallel()

	entityID := "sensor.temp"

	tests := []struct {
		name    string
		section string
		node    map[string]any
		want    string
	}{
		{
			name:    "state trigger with to",
			section: "trigger",
			node:    map[string]any{"platform": "state", "entity_id": entityID, "to": "on"},
			want:    "on",
		},
		{
			name:    "state trigger with from and to",
			section: "trigger",
			node:    map[string]any{"platform": "state", "entity_id": entityID, "from": "off", "to": "on"},
			want:    "from",
		},
		{
			name:    "numeric_state trigger",
			section: "trigger",
			node:    map[string]any{"platform": "numeric_state", "entity_id": entityID, "above": float64(20)},
			want:    "above",
		},
		{
			name:    "state condition",
			section: "condition",
			node:    map[string]any{"condition": "state", "entity_id": entityID, "state": "off"},
			want:    "\"off\"",
		},
		{
			name:    "service action (new style)",
			section: "action",
			node:    map[string]any{"action": "light.turn_on", "target": map[string]any{"entity_id": entityID}},
			want:    "light.turn_on",
		},
		{
			name:    "service action (legacy style)",
			section: "action",
			node:    map[string]any{"service": "light.turn_off"},
			want:    "light.turn_off",
		},
		{
			name:    "choose action",
			section: "action",
			node:    map[string]any{"choose": []any{}},
			want:    "choose",
		},
		{
			name:    "if/then action",
			section: "action",
			node:    map[string]any{"if": []any{}, "then": []any{}},
			want:    "if/then",
		},
		{
			name:    "unknown trigger platform",
			section: "trigger",
			node:    map[string]any{"platform": "event", "event_type": "custom"},
			want:    "event",
		},
		{
			name:    "trigger without platform",
			section: "trigger",
			node:    map[string]any{"entity_id": entityID},
			want:    entityID,
		},
		{
			name:    "fallback action",
			section: "action",
			node:    map[string]any{"delay": "00:01:00"},
			want:    entityID,
		},
		{
			name:    "numeric_state condition with above",
			section: "condition",
			node:    map[string]any{"condition": "numeric_state", "entity_id": entityID, "above": float64(20)},
			want:    "above",
		},
		{
			name:    "numeric_state condition with below",
			section: "condition",
			node:    map[string]any{"condition": "numeric_state", "entity_id": entityID, "below": float64(10)},
			want:    "below",
		},
		{
			name:    "unknown condition type",
			section: "condition",
			node:    map[string]any{"condition": "template", "value_template": "{{ true }}"},
			want:    "template",
		},
		{
			name:    "condition no type",
			section: "condition",
			node:    map[string]any{"entity_id": entityID},
			want:    entityID,
		},
		{
			name:    "unknown section fallback",
			section: "variables",
			node:    map[string]any{"entity_id": entityID},
			want:    entityID,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := summarizeConfigNode(tt.section, tt.node, entityID)
			if !strings.Contains(got, tt.want) {
				t.Errorf("summarizeConfigNode(%q) = %q, want to contain %q", tt.section, got, tt.want)
			}
		})
	}
}

func TestCollectSequenceExcerpts(t *testing.T) {
	t.Parallel()

	entityID := "light.kitchen"
	sequence := []any{
		// This action references the entity
		map[string]any{"action": "light.turn_on", "target": map[string]any{"entity_id": entityID}},
		// This action does NOT reference the entity
		map[string]any{"delay": "00:00:05"},
		// Choose block containing the entity
		map[string]any{
			"choose": []any{
				map[string]any{
					"conditions": []any{
						map[string]any{"condition": "state", "entity_id": entityID, "state": "on"},
					},
					"sequence": []any{
						map[string]any{"action": "notify.mobile", "data": map[string]any{"message": "kitchen on"}},
					},
				},
			},
		},
	}

	excerpts := collectSequenceExcerpts(sequence, entityID)

	if len(excerpts) != 2 {
		t.Errorf("expected 2 excerpts (service + choose), got %d: %+v", len(excerpts), excerpts)
	}
	for _, ex := range excerpts {
		if ex.Section != "action" {
			t.Errorf("all sequence excerpts should have section 'action', got %q", ex.Section)
		}
	}
	if !strings.Contains(excerpts[0].Summary, "light.turn_on") {
		t.Errorf("first excerpt should contain service name, got: %q", excerpts[0].Summary)
	}
	if !strings.Contains(excerpts[1].Summary, "choose") {
		t.Errorf("second excerpt should mention choose, got: %q", excerpts[1].Summary)
	}
}

func TestAnalysisHandlers_verbose_mode(t *testing.T) {
	t.Parallel()

	entityID := "binary_sensor.motion"
	autoEntityID := "automation.turn_on_lights"
	autoConfig := &homeassistant.AutomationConfig{
		Triggers: []any{
			map[string]any{
				"platform":  "state",
				"entity_id": entityID,
				"to":        "on",
			},
		},
	}

	h := NewAnalysisHandlers()

	client := &mockAnalysisClient{
		GetStateFn: func(_ context.Context, id string) (*homeassistant.Entity, error) {
			return &homeassistant.Entity{
				EntityID:   id,
				State:      "off",
				Attributes: map[string]any{},
			}, nil
		},
		ListAutomationsFn: func(_ context.Context) ([]homeassistant.Automation, error) {
			return []homeassistant.Automation{{EntityID: autoEntityID, FriendlyName: "Turn On Lights"}}, nil
		},
		GetAutomationFn: func(_ context.Context, _ string) (*homeassistant.Automation, error) {
			return &homeassistant.Automation{
				EntityID: autoEntityID,
				Config:   autoConfig,
			}, nil
		},
	}

	// Test verbose=true — should include excerpt
	args := map[string]any{"entity_id": entityID, "format": "natural", "verbose": true}
	result, err := h.handleAnalyzeEntity(context.Background(), client, args)
	if err != nil {
		t.Fatalf("handleAnalyzeEntity() error = %v", err)
	}
	text := result.Content[0].Text
	if !strings.Contains(text, "trigger:") {
		t.Errorf("verbose=true should include trigger excerpt, got:\n%s", text)
	}
	if !strings.Contains(text, "on") {
		t.Errorf("verbose=true should include 'on' in trigger excerpt, got:\n%s", text)
	}

	// Test verbose=false (default) — should NOT include full excerpt lines.
	// Paths are always shown (e.g. "trigger: state" appears as path context), but
	// full excerpt summaries like 'state binary_sensor.motion → "on"' are verbose-only.
	args2 := map[string]any{"entity_id": entityID, "format": "natural"}
	result2, err := h.handleAnalyzeEntity(context.Background(), client, args2)
	if err != nil {
		t.Fatalf("handleAnalyzeEntity() error = %v", err)
	}
	text2 := result2.Content[0].Text
	// The verbose excerpt contains the exact state value in quotes (e.g. → "on").
	// Path context only shows the trigger type ("trigger: state"), not state values.
	if strings.Contains(text2, `→ "on"`) {
		t.Errorf("verbose=false should not include full trigger excerpt with state value, got:\n%s", text2)
	}
}
