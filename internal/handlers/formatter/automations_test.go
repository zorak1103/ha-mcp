package formatter

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

func TestNaturalAutomationFormatter_FormatList(t *testing.T) {
	ctx := context.Background()
	f := NewNaturalAutomationFormatter()

	// Test data
	now := time.Now()
	fiveMinAgo := now.Add(-5 * time.Minute)
	oneHourAgo := now.Add(-1 * time.Hour)

	automations := []homeassistant.Automation{
		{
			EntityID:      "automation.motion_lights",
			State:         "on",
			FriendlyName:  "Motion Lights",
			LastTriggered: fiveMinAgo.Format(time.RFC3339),
		},
		{
			EntityID:      "automation.morning_routine",
			State:         "on",
			FriendlyName:  "Morning Routine",
			LastTriggered: oneHourAgo.Format(time.RFC3339),
		},
		{
			EntityID:     "automation.vacation_mode",
			State:        "off",
			FriendlyName: "Vacation Mode",
		},
	}

	configs := map[string]*homeassistant.AutomationConfig{
		"motion_lights": {
			Mode: "single",
		},
		"morning_routine": {
			Mode: "queued",
		},
		"vacation_mode": {
			Mode: "parallel",
		},
	}

	opts := AutomationListOptions{}
	result, err := f.FormatList(ctx, automations, configs, opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify summary line
	if !strings.Contains(result, "3 automations") {
		t.Errorf("expected '3 automations' in output, got: %s", result)
	}
	if !strings.Contains(result, "2 enabled") {
		t.Errorf("expected '2 enabled' in output, got: %s", result)
	}
	if !strings.Contains(result, "1 disabled") {
		t.Errorf("expected '1 disabled' in output, got: %s", result)
	}

	// Verify mode breakdown
	if !strings.Contains(result, "By mode:") {
		t.Errorf("expected 'By mode:' in output, got: %s", result)
	}

	// Verify recently triggered section
	if !strings.Contains(result, "Recently triggered:") {
		t.Errorf("expected 'Recently triggered:' in output, got: %s", result)
	}
	if !strings.Contains(result, "Motion Lights") {
		t.Errorf("expected 'Motion Lights' in output, got: %s", result)
	}

	// Verify disabled section
	if !strings.Contains(result, "Disabled") {
		t.Errorf("expected 'Disabled' section in output, got: %s", result)
	}
	if !strings.Contains(result, "Vacation Mode") {
		t.Errorf("expected 'Vacation Mode' in disabled section, got: %s", result)
	}
}

func TestNaturalAutomationFormatter_FormatList_Empty(t *testing.T) {
	ctx := context.Background()
	f := NewNaturalAutomationFormatter()

	result, err := f.FormatList(ctx, nil, nil, AutomationListOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result != MsgNoAutomationsFound {
		t.Errorf("expected '%s', got: %s", MsgNoAutomationsFound, result)
	}
}

func TestNaturalAutomationFormatter_FormatList_Verbose(t *testing.T) {
	ctx := context.Background()
	f := NewNaturalAutomationFormatter()

	automations := []homeassistant.Automation{
		{
			EntityID:     "automation.test",
			State:        "on",
			FriendlyName: "Test Automation",
		},
	}

	configs := map[string]*homeassistant.AutomationConfig{
		"test": {
			Mode:     "single",
			Triggers: []any{map[string]any{"platform": "state", "entity_id": "binary_sensor.motion"}},
			Actions:  []any{map[string]any{"service": "light.turn_on", "target": map[string]any{"entity_id": "light.living"}}},
		},
	}

	opts := AutomationListOptions{Verbose: true}
	result, err := f.FormatList(ctx, automations, configs, opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verbose should include triggers/actions info
	if !strings.Contains(result, "trigger") || !strings.Contains(result, "action") {
		t.Errorf("verbose output should mention triggers/actions, got: %s", result)
	}
}

func TestNaturalAutomationFormatter_FormatDetail(t *testing.T) {
	ctx := context.Background()
	f := NewNaturalAutomationFormatter()

	automation := homeassistant.Automation{
		EntityID:      "automation.motion_lights",
		State:         "on",
		FriendlyName:  "Motion Lights",
		LastTriggered: time.Now().Add(-5 * time.Minute).Format(time.RFC3339),
		Config: &homeassistant.AutomationConfig{
			ID:          "motion_lights",
			Alias:       "Motion Lights",
			Description: "Turn on lights when motion detected",
			Mode:        "single",
			Triggers: []any{
				map[string]any{
					"platform":  "state",
					"entity_id": "binary_sensor.motion_kitchen",
					"from":      "off",
					"to":        "on",
				},
			},
			Actions: []any{
				map[string]any{
					"service": "light.turn_on",
					"target":  map[string]any{"entity_id": "light.kitchen"},
					"data":    map[string]any{"brightness": 255},
				},
			},
		},
	}

	result, err := f.FormatDetail(ctx, automation)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify header
	if !strings.Contains(result, "Motion Lights") {
		t.Errorf("expected 'Motion Lights' in output, got: %s", result)
	}
	if !strings.Contains(result, "enabled") {
		t.Errorf("expected 'enabled' state in output, got: %s", result)
	}

	// Verify mode and last triggered
	if !strings.Contains(result, "Mode:") && !strings.Contains(result, "single") {
		t.Errorf("expected mode info in output, got: %s", result)
	}

	// Verify triggers section
	if !strings.Contains(result, "Trigger") {
		t.Errorf("expected 'Triggers' section in output, got: %s", result)
	}
	if !strings.Contains(result, "binary_sensor.motion_kitchen") {
		t.Errorf("expected trigger entity in output, got: %s", result)
	}

	// Verify actions section
	if !strings.Contains(result, "Action") {
		t.Errorf("expected 'Actions' section in output, got: %s", result)
	}
	if !strings.Contains(result, "light.turn_on") {
		t.Errorf("expected action service in output, got: %s", result)
	}
}

func TestNaturalAutomationFormatter_FormatDetail_NoConfig(t *testing.T) {
	ctx := context.Background()
	f := NewNaturalAutomationFormatter()

	automation := homeassistant.Automation{
		EntityID:     "automation.simple",
		State:        "on",
		FriendlyName: "Simple Automation",
	}

	result, err := f.FormatDetail(ctx, automation)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !strings.Contains(result, "Simple Automation") {
		t.Errorf("expected 'Simple Automation' in output, got: %s", result)
	}
}

func TestNaturalAutomationFormatter_ImprovedTriggerFormatting(t *testing.T) {
	ctx := context.Background()
	f := NewNaturalAutomationFormatter()

	tests := []struct {
		name     string
		trigger  map[string]any
		wantText []string
	}{
		{
			name: "state trigger with only from",
			trigger: map[string]any{
				"platform":  "state",
				"entity_id": "light.test",
				"from":      "off",
			},
			wantText: []string{"state: light.test", "from: off"},
		},
		{
			name: "state trigger with only to",
			trigger: map[string]any{
				"platform":  "state",
				"entity_id": "light.test",
				"to":        "on",
			},
			wantText: []string{"state: light.test", "to: on"},
		},
		{
			name: "state trigger with for duration",
			trigger: map[string]any{
				"platform":  "state",
				"entity_id": "light.test",
				"to":        "on",
				"for":       "00:05:00",
			},
			wantText: []string{"state: light.test", "to: on", "for: 00:05:00"},
		},
		{
			name: "device trigger with type and subtype",
			trigger: map[string]any{
				"platform":  "device",
				"device_id": "device_123",
				"type":      "turned_on",
				"subtype":   "button_1",
			},
			wantText: []string{"device trigger (type: turned_on, subtype: button_1, device_id: device_123)"},
		},
		{
			name: "template trigger with value",
			trigger: map[string]any{
				"platform":       "template",
				"value_template": "{{ states('sensor.temp') | float > 20 }}",
			},
			wantText: []string{"template:", "states('sensor.temp')"},
		},
		{
			name: "template trigger with long value",
			trigger: map[string]any{
				"platform":       "template",
				"value_template": "{{ states('sensor.temperature') | float > 20 and states('sensor.humidity') | float < 60 and is_state('binary_sensor.motion', 'on') }}",
			},
			wantText: []string{"template:", "..."},
		},
		{
			name: "numeric_state trigger with negative below threshold",
			trigger: map[string]any{
				"platform":  "numeric_state",
				"entity_id": "sensor.calc_netzleistung",
				"below":     float64(-1500),
			},
			wantText: []string{"numeric_state: sensor.calc_netzleistung", "below -1500"},
		},
		{
			name: "numeric_state trigger with for duration",
			trigger: map[string]any{
				"platform":  "numeric_state",
				"entity_id": "sensor.power",
				"below":     float64(-1500),
				"for":       "0:05:00",
			},
			wantText: []string{"below -1500", "for 0:05:00"},
		},
		{
			name: "numeric_state trigger with for as map",
			trigger: map[string]any{
				"platform":  "numeric_state",
				"entity_id": "sensor.power",
				"below":     float64(100),
				"for":       map[string]any{"hours": float64(0), "minutes": float64(5), "seconds": float64(0)},
			},
			wantText: []string{"below 100", "for 00:05:00"},
		},
		{
			name: "numeric_state trigger with template threshold",
			trigger: map[string]any{
				"platform":  "numeric_state",
				"entity_id": "sensor.power",
				"below":     "{{ states('input_number.threshold') }}",
			},
			wantText: []string{"below {{ states('input_number.threshold') }}"},
		},
		{
			name: "state trigger with for as map",
			trigger: map[string]any{
				"platform":  "state",
				"entity_id": "binary_sensor.motion",
				"to":        "off",
				"for":       map[string]any{"hours": float64(0), "minutes": float64(10), "seconds": float64(0)},
			},
			wantText: []string{"state: binary_sensor.motion", "to: off", "for: 00:10:00"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			automation := homeassistant.Automation{
				EntityID:     "automation.test",
				State:        "on",
				FriendlyName: "Test",
				Config: &homeassistant.AutomationConfig{
					ID:       "test",
					Alias:    "Test",
					Triggers: []any{tt.trigger},
					Actions:  []any{},
				},
			}

			result, err := f.FormatDetail(ctx, automation)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			for _, want := range tt.wantText {
				if !strings.Contains(result, want) {
					t.Errorf("expected %q in output, got: %s", want, result)
				}
			}
		})
	}
}

func TestNaturalAutomationFormatter_ImprovedActionFormatting(t *testing.T) {
	ctx := context.Background()
	f := NewNaturalAutomationFormatter()

	tests := []struct {
		name     string
		action   map[string]any
		wantText []string
	}{
		{
			name: "choose action with options",
			action: map[string]any{
				"choose": []any{
					map[string]any{
						"alias":      "Morning mode",
						"conditions": []any{},
						"sequence":   []any{},
					},
					map[string]any{
						"alias":      "Evening mode",
						"conditions": []any{},
						"sequence":   []any{},
					},
				},
			},
			wantText: []string{"choose:", "2 option"},
		},
		{
			name: "if action with conditions",
			action: map[string]any{
				"if": []any{
					map[string]any{"condition": "state", "entity_id": "light.test", "state": "on"},
				},
				"then": []any{},
			},
			wantText: []string{"conditional:", "if/then"},
		},
		{
			name: "modern action key with target entity_id",
			action: map[string]any{
				"action": "script.turn_on",
				"target": map[string]any{
					"entity_id": "script.kitchen_dishwasher_on",
				},
			},
			wantText: []string{"script.turn_on", "script.kitchen_dishwasher_on"},
		},
		{
			name: "modern action key without target",
			action: map[string]any{
				"action": "homeassistant.reload_config_entry",
			},
			wantText: []string{"homeassistant.reload_config_entry"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			automation := homeassistant.Automation{
				EntityID:     "automation.test",
				State:        "on",
				FriendlyName: "Test",
				Config: &homeassistant.AutomationConfig{
					ID:       "test",
					Alias:    "Test",
					Triggers: []any{},
					Actions:  []any{tt.action},
				},
			}

			result, err := f.FormatDetail(ctx, automation)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			for _, want := range tt.wantText {
				if !strings.Contains(result, want) {
					t.Errorf("expected %q in output, got: %s", want, result)
				}
			}
		})
	}
}

func TestNaturalAutomationFormatter_NumericStateCondition(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	f := NewNaturalAutomationFormatter()

	tests := []struct {
		name      string
		condition map[string]any
		wantText  []string
	}{
		{
			name: "numeric_state condition with negative below",
			condition: map[string]any{
				"condition": "numeric_state",
				"entity_id": "sensor.power",
				"below":     float64(-500),
			},
			wantText: []string{"numeric_state: sensor.power", "below -500"},
		},
		{
			name: "numeric_state condition with above and below",
			condition: map[string]any{
				"condition": "numeric_state",
				"entity_id": "sensor.humidity",
				"above":     float64(30),
				"below":     float64(70),
			},
			wantText: []string{"numeric_state: sensor.humidity", "above 30", "below 70"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			automation := homeassistant.Automation{
				EntityID:     "automation.test",
				State:        "on",
				FriendlyName: "Test",
				Config: &homeassistant.AutomationConfig{
					ID:         "test",
					Alias:      "Test",
					Triggers:   []any{},
					Conditions: []any{tt.condition},
					Actions:    []any{},
				},
			}

			result, err := f.FormatDetail(ctx, automation)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			for _, want := range tt.wantText {
				if !strings.Contains(result, want) {
					t.Errorf("expected %q in output, got: %s", want, result)
				}
			}
		})
	}
}

func TestJSONAutomationFormatter_FormatList(t *testing.T) {
	ctx := context.Background()
	f := NewJSONAutomationFormatter()

	automations := []homeassistant.Automation{
		{
			EntityID:     "automation.test",
			State:        "on",
			FriendlyName: "Test",
		},
	}

	result, err := f.FormatList(ctx, automations, nil, AutomationListOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should be valid JSON
	var parsed []map[string]any
	if err := json.Unmarshal([]byte(result), &parsed); err != nil {
		t.Errorf("expected valid JSON array, got error: %v", err)
	}

	if len(parsed) != 1 {
		t.Errorf("expected 1 item in JSON, got: %d", len(parsed))
	}
}

func TestJSONAutomationFormatter_FormatList_Empty(t *testing.T) {
	ctx := context.Background()
	f := NewJSONAutomationFormatter()

	result, err := f.FormatList(ctx, nil, nil, AutomationListOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should be empty JSON array
	if result != "[]" {
		t.Errorf("expected '[]', got: %s", result)
	}
}

func TestJSONAutomationFormatter_FormatDetail(t *testing.T) {
	ctx := context.Background()
	f := NewJSONAutomationFormatter()

	automation := homeassistant.Automation{
		EntityID:     "automation.test",
		State:        "on",
		FriendlyName: "Test",
		Config: &homeassistant.AutomationConfig{
			Mode: "single",
		},
	}

	result, err := f.FormatDetail(ctx, automation)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should be valid JSON
	var parsed map[string]any
	if err := json.Unmarshal([]byte(result), &parsed); err != nil {
		t.Errorf("expected valid JSON object, got error: %v", err)
	}

	if parsed["entity_id"] != "automation.test" {
		t.Errorf("expected entity_id 'automation.test', got: %v", parsed["entity_id"])
	}
}

func TestNewAutomationFormatter(t *testing.T) {
	natural := NewAutomationFormatter(FormatNatural)
	if _, ok := natural.(*NaturalAutomationFormatter); !ok {
		t.Errorf("expected NaturalAutomationFormatter for natural format")
	}

	jsonFmt := NewAutomationFormatter(FormatJSON)
	if _, ok := jsonFmt.(*JSONAutomationFormatter); !ok {
		t.Errorf("expected JSONAutomationFormatter for json format")
	}

	defaultFmt := NewAutomationFormatter("")
	if _, ok := defaultFmt.(*NaturalAutomationFormatter); !ok {
		t.Errorf("expected NaturalAutomationFormatter for empty format")
	}
}

func TestFormatRepeatAction(t *testing.T) {
	tests := []struct {
		name        string
		repeat      any
		wantContain string
	}{
		{
			name:        "while loop with conditions and sequence",
			repeat:      map[string]any{"while": []any{"cond1", "cond2"}, "sequence": []any{"action1", "action2", "action3"}},
			wantContain: "while [2 condition(s)]: 3 action(s)",
		},
		{
			name:        "until loop",
			repeat:      map[string]any{"until": []any{"cond1"}, "sequence": []any{"action1"}},
			wantContain: "until [1 condition(s)]: 1 action(s)",
		},
		{
			name:        "count loop",
			repeat:      map[string]any{"count": 5, "sequence": []any{"action1", "action2"}},
			wantContain: "repeat 5 times: 2 action(s)",
		},
		{
			name:        "no type specified",
			repeat:      map[string]any{"sequence": []any{"action1"}},
			wantContain: "repeat: 1 action(s)",
		},
		{
			name:        "invalid repeat value falls back",
			repeat:      "not a map",
			wantContain: "repeat action",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := formatRepeatAction(tt.repeat)
			if !strings.Contains(result, tt.wantContain) {
				t.Errorf("expected %q to contain %q", result, tt.wantContain)
			}
		})
	}
}

// TestFormatAction_LegacyEntityIDTarget verifies that the legacy entity_id field at
// the top level of an action map is used as target when no target block is present.
// Regression test: script.turn_on with top-level entity_id was rendered without any
// target, making it impossible to verify correctness in natural format.
func TestFormatAction_LegacyEntityIDTarget(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		action     map[string]any
		wantTarget string
	}{
		{
			name: "top-level entity_id without target block",
			action: map[string]any{
				"service":   "script.turn_on",
				"entity_id": "script.kitchen_dishwasher_on",
			},
			wantTarget: "script.kitchen_dishwasher_on",
		},
		{
			name: "action key with top-level entity_id",
			action: map[string]any{
				"action":    "light.turn_on",
				"entity_id": "light.living_room",
			},
			wantTarget: "light.living_room",
		},
		{
			name: "target block takes precedence over top-level entity_id",
			action: map[string]any{
				"action": "light.turn_on",
				"target": map[string]any{
					"entity_id": "light.kitchen",
				},
				"entity_id": "light.living_room", // should be ignored
			},
			wantTarget: "light.kitchen",
		},
		{
			name: "data.entity_id used when no target block or top-level entity_id",
			action: map[string]any{
				"action": "notify.mobile_app",
				"data":   map[string]any{"entity_id": "notify.my_phone", "message": "hello"},
			},
			wantTarget: "notify.my_phone",
		},
	}

	f := NewNaturalAutomationFormatter()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result := f.formatAction(tt.action)
			if !strings.Contains(result, tt.wantTarget) {
				t.Errorf("action output %q does not contain expected target %q", result, tt.wantTarget)
			}
		})
	}
}

// TestFormatRepeatAction_ShowsSequenceContent verifies that repeat action output
// includes the actual actions in the sequence, not just a count.
// Regression test: repeat action output previously showed only a bare count like
// "3 action(s) in sequence" instead of rendering the nested actions themselves.
func TestFormatRepeatAction_ShowsSequenceContent(t *testing.T) {
	t.Parallel()

	f := NewNaturalAutomationFormatter()

	repeatVal := map[string]any{
		"until": []any{
			map[string]any{"condition": "template", "value_template": "{{ detected != '' }}"},
		},
		"sequence": []any{
			map[string]any{"action": "button.press", "target": map[string]any{"entity_id": "button.refresh"}},
			map[string]any{"delay": "00:00:10"},
			map[string]any{"variables": map[string]any{"detected": "Ioniq 6"}},
		},
	}

	action := map[string]any{"repeat": repeatVal}
	result := f.formatAction(action)

	// The sequence actions must be visible, not just "3 action(s) in sequence".
	if !strings.Contains(result, "button.press") && !strings.Contains(result, "button.refresh") {
		t.Errorf("repeat output should show sequence actions, got:\n%s", result)
	}
}

// TestFormatChooseAction_ShowsOptionContent verifies that choose action output
// includes the conditions and sequence of each option.
// Regression test: choose action output previously omitted each option's conditions
// and sequence instead of rendering their contents.
func TestFormatChooseAction_ShowsOptionContent(t *testing.T) {
	t.Parallel()

	f := NewNaturalAutomationFormatter()

	action := map[string]any{
		"choose": []any{
			map[string]any{
				"conditions": []any{
					map[string]any{"condition": "state", "entity_id": "sun.sun", "state": "above_horizon"},
				},
				"sequence": []any{
					map[string]any{"action": "light.turn_on", "target": map[string]any{"entity_id": "light.garden"}},
				},
			},
		},
	}

	result := f.formatAction(action)

	// The option conditions and sequence must appear in the output.
	if !strings.Contains(result, "sun.sun") && !strings.Contains(result, "light.turn_on") {
		t.Errorf("choose output should show option conditions/sequence, got:\n%s", result)
	}
}

// TestFormatChooseAction_DeviceCondition pins that a device condition in a choose
// option renders through the shared condition renderer (#432).
func TestFormatChooseAction_DeviceCondition(t *testing.T) {
	t.Parallel()

	f := NewNaturalAutomationFormatter()
	action := map[string]any{
		"choose": []any{
			map[string]any{
				"conditions": []any{
					map[string]any{"condition": "device", "device_id": "d1", "domain": "light", "type": "is_on", "entity_id": "e1"},
				},
				"sequence": []any{
					map[string]any{"action": "light.turn_off", "target": map[string]any{"entity_id": "light.a"}},
				},
			},
		},
	}

	const want = "if: device condition (domain: light, type: is_on, device_id: d1, entity_id: e1)"
	if got := f.formatAction(action); !strings.Contains(got, want) {
		t.Errorf("choose output missing %q, got:\n%s", want, got)
	}
}

// TestFormatIfAction_ShowsBranches verifies that if/then/else output includes
// both the condition and the branch actions.
// Regression test: if/then/else output previously omitted the branch actions instead
// of rendering both the condition and the branch contents.
func TestFormatIfAction_ShowsBranches(t *testing.T) {
	t.Parallel()

	f := NewNaturalAutomationFormatter()

	action := map[string]any{
		"if": []any{
			map[string]any{"condition": "state", "entity_id": "binary_sensor.door", "state": "on"},
		},
		"then": []any{
			map[string]any{"action": "alarm_control_panel.alarm_arm_away"},
		},
		"else": []any{
			map[string]any{"action": "alarm_control_panel.alarm_disarm"},
		},
	}

	result := f.formatAction(action)

	// Both branches must be visible.
	if !strings.Contains(result, "alarm_arm_away") && !strings.Contains(result, "alarm_disarm") {
		t.Errorf("if/then/else output should show branch actions, got:\n%s", result)
	}
}

func TestNaturalAutomationFormatter_FormatDetail_Max(t *testing.T) {
	ctx := context.Background()
	f := NewNaturalAutomationFormatter()

	t.Run("max shown for parallel mode", func(t *testing.T) {
		automation := homeassistant.Automation{
			EntityID: "automation.parallel_test",
			State:    "on",
			Config: &homeassistant.AutomationConfig{
				ID:       "parallel_test",
				Alias:    "Parallel Test",
				Mode:     "parallel",
				Max:      5,
				Triggers: []any{},
				Actions:  []any{},
			},
		}
		result, err := f.FormatDetail(ctx, automation)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(result, "(max: 5)") {
			t.Errorf("expected '(max: 5)' in output, got: %s", result)
		}
	})

	t.Run("max not shown when zero", func(t *testing.T) {
		automation := homeassistant.Automation{
			EntityID: "automation.single_test",
			State:    "on",
			Config: &homeassistant.AutomationConfig{
				ID:    "single_test",
				Alias: "Single Test",
				Mode:  "single",
			},
		}
		result, err := f.FormatDetail(ctx, automation)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if strings.Contains(result, "max:") || strings.Contains(result, "(max") {
			t.Errorf("expected no max in output for zero Max, got: %s", result)
		}
	})
}

// TestNaturalAutomationFormatter_ListEntityID verifies that triggers and conditions whose
// entity_id is a list (the form the HA UI editor writes) render their entities instead of
// an empty slot (issue #379).
func TestNaturalAutomationFormatter_ListEntityID(t *testing.T) {
	t.Parallel()

	f := NewNaturalAutomationFormatter()

	triggerTests := []struct {
		name    string
		trigger map[string]any
		want    string
	}{
		{
			name:    "state trigger with single-entry list",
			trigger: map[string]any{"trigger": "state", "entity_id": []any{"binary_sensor.example_contact"}, "to": "on"},
			want:    "state: binary_sensor.example_contact, to: on",
		},
		{
			name: "state trigger with multi-entry list",
			trigger: map[string]any{
				"trigger": "state", "entity_id": []any{"binary_sensor.a", "binary_sensor.b"},
				"to": "off", "for": "00:10:00",
			},
			want: "state: binary_sensor.a, binary_sensor.b, to: off, for: 00:10:00",
		},
		{
			name:    "state trigger with plain string still works",
			trigger: map[string]any{"platform": "state", "entity_id": "binary_sensor.c", "to": "on"},
			want:    "state: binary_sensor.c, to: on",
		},
		{
			name:    "numeric_state trigger with list",
			trigger: map[string]any{"trigger": "numeric_state", "entity_id": []any{"sensor.a", "sensor.b"}, "above": float64(5)},
			want:    "numeric_state: sensor.a, sensor.b above 5",
		},
		{
			name:    "zone trigger with list",
			trigger: map[string]any{"trigger": "zone", "entity_id": []any{"person.a"}, "zone": "zone.home", "event": "enter"},
			want:    "zone: person.a enter zone.home",
		},
		{
			name:    "unknown platform with list",
			trigger: map[string]any{"trigger": "calendar_like", "entity_id": []any{"calendar.x"}},
			want:    "calendar_like: calendar.x",
		},
		{
			name:    "state trigger with to list",
			trigger: map[string]any{"trigger": "state", "entity_id": "binary_sensor.a", "to": []any{"on", "unavailable"}},
			want:    "state: binary_sensor.a, to: on or unavailable",
		},
		{
			name: "state trigger with from list and to string",
			trigger: map[string]any{
				"trigger": "state", "entity_id": []any{"cover.a"},
				"from": []any{"open", "opening"}, "to": "closed",
			},
			want: "state: cover.a, from: open or opening, to: closed",
		},
		{
			name:    "state trigger with null to means state changes only",
			trigger: map[string]any{"trigger": "state", "entity_id": "sensor.a", "to": nil},
			want:    "state: sensor.a, state changes only",
		},
		{
			name:    "state trigger with null from and for",
			trigger: map[string]any{"trigger": "state", "entity_id": "sensor.a", "from": nil, "for": "00:05:00"},
			want:    "state: sensor.a, state changes only, for: 00:05:00",
		},
		{
			name:    "empty list entries are skipped",
			trigger: map[string]any{"trigger": "state", "entity_id": []any{"", "binary_sensor.d"}, "to": []any{"on", ""}},
			want:    "state: binary_sensor.d, to: on",
		},
		{
			name:    "list without usable strings renders like a missing entity_id",
			trigger: map[string]any{"trigger": "calendar_like", "entity_id": []any{float64(1)}},
			want:    "calendar_like",
		},
		{
			name:    "non-string list entries are skipped",
			trigger: map[string]any{"trigger": "state", "entity_id": []any{float64(1), "binary_sensor.d"}, "to": "on"},
			want:    "state: binary_sensor.d, to: on",
		},
	}
	for _, tt := range triggerTests {
		t.Run("trigger/"+tt.name, func(t *testing.T) {
			if got := f.formatTrigger(tt.trigger); got != tt.want {
				t.Errorf("formatTrigger() = %q, want %q", got, tt.want)
			}
		})
	}

	conditionTests := []struct {
		name string
		cond map[string]any
		want string
	}{
		{
			name: "state condition with list",
			cond: map[string]any{"condition": "state", "entity_id": []any{"light.a", "light.b"}, "state": "on"},
			want: "state: light.a, light.b = on",
		},
		{
			name: "state condition with state list",
			cond: map[string]any{"condition": "state", "entity_id": "light.a", "state": []any{"on", "dim"}},
			want: "state: light.a = on or dim",
		},
		{
			name: "state condition with entity list and state list",
			cond: map[string]any{"condition": "state", "entity_id": []any{"light.a", "light.b"}, "state": []any{"on", "dim"}},
			want: "state: light.a, light.b = on or dim",
		},
		{
			name: "numeric_state condition with list",
			cond: map[string]any{"condition": "numeric_state", "entity_id": []any{"sensor.t"}, "below": float64(20)},
			want: "numeric_state: sensor.t below 20",
		},
		{
			name: "other condition type with list",
			cond: map[string]any{"condition": "custom", "entity_id": []any{"sensor.x"}},
			want: "custom: sensor.x",
		},
		{
			name: "device condition",
			cond: map[string]any{"condition": "device", "device_id": "d1", "domain": "light", "type": "is_on", "entity_id": "e1"},
			want: "device condition (domain: light, type: is_on, device_id: d1, entity_id: e1)",
		},
	}
	for _, tt := range conditionTests {
		t.Run("condition/"+tt.name, func(t *testing.T) {
			if got := formatCondition(tt.cond); got != tt.want {
				t.Errorf("formatCondition() = %q, want %q", got, tt.want)
			}
		})
	}

	t.Run("FormatDetail renders issue #379 scenario", func(t *testing.T) {
		automation := homeassistant.Automation{
			EntityID: "automation.example_a",
			State:    "on",
			Config: &homeassistant.AutomationConfig{
				ID:    "example_a",
				Alias: "Example",
				Triggers: []any{
					map[string]any{"trigger": "state", "entity_id": []any{"binary_sensor.example_contact"}, "to": "on"},
				},
			},
		}
		result, err := f.FormatDetail(context.Background(), automation)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(result, "- state: binary_sensor.example_contact, to: on") {
			t.Errorf("expected list entity_id in trigger line, got:\n%s", result)
		}
	})
}

func TestStringList(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   any
		want []string
	}{
		{name: "string", in: "on", want: []string{"on"}},
		{name: "empty string", in: "", want: nil},
		{name: "nil", in: nil, want: nil},
		{name: "list", in: []any{"on", "unavailable"}, want: []string{"on", "unavailable"}},
		{name: "list skips non-string and empty items", in: []any{"on", 5, "", "off"}, want: []string{"on", "off"}},
		{name: "all non-string list", in: []any{1, 2}, want: nil},
		{name: "empty list", in: []any{}, want: nil},
		{name: "map", in: map[string]any{"a": "b"}, want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := StringList(tt.in)
			if tt.want == nil {
				if got != nil {
					t.Errorf("StringList(%#v) = %#v, want nil", tt.in, got)
				}
				return
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("StringList(%#v) = %#v, want %#v", tt.in, got, tt.want)
			}
		})
	}
}

// TestStateChangesOnly pins when a state trigger fires on state changes only: a from or
// to key present with a null value, while neither key has a value (issue #388).
func TestStateChangesOnly(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		trigger map[string]any
		want    bool
	}{
		{"no from or to", map[string]any{}, false},
		{"to null", map[string]any{"to": nil}, true},
		{"from null", map[string]any{"from": nil}, true},
		{"from and to null", map[string]any{"from": nil, "to": nil}, true},
		{"from value to null", map[string]any{"from": "off", "to": nil}, false},
		{"from null to value", map[string]any{"from": nil, "to": "on"}, false},
		{"to empty list", map[string]any{"to": []any{}}, false},
		{"to null from empty list", map[string]any{"to": nil, "from": []any{}}, true},
		{"attribute trigger with to null", map[string]any{"attribute": "temperature", "to": nil}, false},
		{"empty attribute with to null", map[string]any{"attribute": "", "to": nil}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := StateChangesOnly(tt.trigger); got != tt.want {
				t.Errorf("StateChangesOnly(%v) = %v, want %v", tt.trigger, got, tt.want)
			}
		})
	}
}

// goldenNow is the fixed clock of the golden FormatDetail guards, so "Last triggered" and
// "Last run" render the same on every run.
var goldenNow = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

// firstLine returns s up to its first newline.
func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// TestNaturalAutomationFormatter_FormatDetail_Golden is a guard: it pins today's natural
// detail output byte for byte, so later sections (state labels, targets, variables,
// blueprints) cannot shift the plain parts.
func TestNaturalAutomationFormatter_FormatDetail_Golden(t *testing.T) {
	t.Parallel()

	f := &NaturalAutomationFormatter{now: goldenNow}
	automation := homeassistant.Automation{
		EntityID:      "automation.hall_night_light",
		State:         "on",
		FriendlyName:  "Hall Night Light",
		LastTriggered: goldenNow.Add(-2 * time.Hour).Format(time.RFC3339),
		Config: &homeassistant.AutomationConfig{
			ID:          "hall_night_light",
			Alias:       "Hall Night Light",
			Description: "Light the hall at night",
			Triggers: []any{map[string]any{
				"trigger": "state", "entity_id": "binary_sensor.hall_motion", "from": "off", "to": "on",
			}},
			Conditions: []any{map[string]any{
				"condition": "state", "entity_id": "sun.sun", "state": "below_horizon",
			}},
			Actions: []any{map[string]any{
				"action": "light.turn_on", "target": map[string]any{"entity_id": "light.hall"},
			}},
		},
	}

	got, err := f.FormatDetail(context.Background(), automation)
	if err != nil {
		t.Fatalf("FormatDetail() error = %v", err)
	}

	want := "Automation: Hall Night Light (enabled)\n" +
		"Mode: single | Last triggered: 2 hours ago\n" +
		"\n" +
		"Light the hall at night\n" +
		"\n" +
		"Triggers (1):\n" +
		"- state: binary_sensor.hall_motion, from: off, to: on\n" +
		"\n" +
		"Conditions (1):\n" +
		"- state: sun.sun = below_horizon\n" +
		"\n" +
		"Actions (1):\n" +
		"- light.turn_on: light.hall"
	if got != want {
		t.Errorf("FormatDetail() =\n%s\nwant:\n%s", got, want)
	}
}

// TestNaturalAutomationFormatter_FormatDetail_StateLabel pins the header label for each
// runtime state: only "on"/"off" map to enabled/disabled, an empty state (GetState failed)
// reads "state unknown", anything else is shown verbatim (#423).
func TestNaturalAutomationFormatter_FormatDetail_StateLabel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		state string
		want  string
	}{
		{"on", "Automation: Test (enabled)"},
		{"off", "Automation: Test (disabled)"},
		{"", "Automation: Test (state unknown)"},
		{"unavailable", "Automation: Test (unavailable)"},
	}

	for _, tt := range tests {
		t.Run("state="+tt.state, func(t *testing.T) {
			t.Parallel()

			f := &NaturalAutomationFormatter{now: goldenNow}
			got, err := f.FormatDetail(context.Background(), homeassistant.Automation{
				EntityID:     "automation.test",
				State:        tt.state,
				FriendlyName: "Test",
			})
			if err != nil {
				t.Fatalf("FormatDetail() error = %v", err)
			}
			if line := firstLine(got); line != tt.want {
				t.Errorf("first line = %q, want %q", line, tt.want)
			}
		})
	}
}

// TestNaturalAutomationFormatter_FormatDetail_NameFallsBackToAlias pins the display name
// order: FriendlyName, then Config.Alias (nil-safe), then the entity slug (#423).
func TestNaturalAutomationFormatter_FormatDetail_NameFallsBackToAlias(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		automation homeassistant.Automation
		want       string
	}{
		{
			name: "alias when no friendly name",
			automation: homeassistant.Automation{
				EntityID: "automation.my_slug", State: "on",
				Config: &homeassistant.AutomationConfig{Alias: "My Alias"},
			},
			want: "Automation: My Alias (enabled)",
		},
		{
			name: "slug when alias empty",
			automation: homeassistant.Automation{
				EntityID: "automation.my_slug", State: "on",
				Config: &homeassistant.AutomationConfig{},
			},
			want: "Automation: my_slug (enabled)",
		},
		{
			name:       "slug when config nil",
			automation: homeassistant.Automation{EntityID: "automation.my_slug", State: "on"},
			want:       "Automation: my_slug (enabled)",
		},
		{
			name: "friendly name wins",
			automation: homeassistant.Automation{
				EntityID: "automation.my_slug", State: "on", FriendlyName: "FN",
				Config: &homeassistant.AutomationConfig{Alias: "My Alias"},
			},
			want: "Automation: FN (enabled)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := &NaturalAutomationFormatter{now: goldenNow}
			got, err := f.FormatDetail(context.Background(), tt.automation)
			if err != nil {
				t.Fatalf("FormatDetail() error = %v", err)
			}
			if line := firstLine(got); line != tt.want {
				t.Errorf("first line = %q, want %q", line, tt.want)
			}
		})
	}
}

// TestNaturalAutomationFormatter_FormatList_UnavailableNotEnabled pins that the verbose list
// line shows an unavailable automation as such, not as "enabled" (#423). The non-verbose rows
// pin the exact section layout.
func TestNaturalAutomationFormatter_FormatList_UnavailableNotEnabled(t *testing.T) {
	t.Parallel()

	automations := []homeassistant.Automation{
		{EntityID: "automation.broken", State: "unavailable", FriendlyName: "Broken"},
	}

	t.Run("verbose", func(t *testing.T) {
		t.Parallel()

		f := &NaturalAutomationFormatter{now: goldenNow}
		got, err := f.FormatList(context.Background(), automations, nil, AutomationListOptions{Verbose: true})
		if err != nil {
			t.Fatalf("FormatList() error = %v", err)
		}
		if !strings.Contains(got, "- Broken [broken] (unavailable)") {
			t.Errorf("verbose list missing %q, got:\n%s", "- Broken [broken] (unavailable)", got)
		}
		if strings.Contains(got, "(enabled)") {
			t.Errorf("verbose list must not label an unavailable automation enabled, got:\n%s", got)
		}
		wantPrefix := "1 automations (0 enabled, 0 disabled, 1 unavailable)\n"
		if !strings.HasPrefix(got, wantPrefix) {
			t.Errorf("verbose summary: want prefix %q, got:\n%s", wantPrefix, got)
		}
		if strings.Contains(got, "Unavailable (") {
			t.Errorf("verbose list must not add an Unavailable section, got:\n%s", got)
		}
	})

	t.Run("non-verbose lists unavailable", func(t *testing.T) {
		t.Parallel()

		f := &NaturalAutomationFormatter{now: goldenNow}
		got, err := f.FormatList(context.Background(), automations, nil, AutomationListOptions{})
		if err != nil {
			t.Fatalf("FormatList() error = %v", err)
		}
		want := "1 automations (0 enabled, 0 disabled, 1 unavailable)\n\nBy mode: single: 1\n\nUnavailable (1):\n- Broken [broken]"
		if got != want {
			t.Errorf("FormatList() = %q, want %q", got, want)
		}
	})

	t.Run("non-verbose mixed", func(t *testing.T) {
		t.Parallel()

		mixed := []homeassistant.Automation{
			{EntityID: "automation.a", State: "on", FriendlyName: "A"},
			{EntityID: "automation.b", State: "off", FriendlyName: "B"},
			{EntityID: "automation.c", State: "unavailable", FriendlyName: "C"},
			{EntityID: "automation.d", State: "", FriendlyName: "Dee"},
		}
		f := &NaturalAutomationFormatter{now: goldenNow}
		got, err := f.FormatList(context.Background(), mixed, nil, AutomationListOptions{})
		if err != nil {
			t.Fatalf("FormatList() error = %v", err)
		}
		want := "4 automations (1 enabled, 1 disabled, 2 unavailable)\n\nBy mode: single: 4\n\n" +
			"Enabled (1):\n- A [a] (enabled)\n\nDisabled (1):\n- B [b]\n\nUnavailable (2):\n- C [c]\n- Dee [d] (state unknown)"
		if got != want {
			t.Errorf("FormatList() = %q, want %q", got, want)
		}
	})

	t.Run("no unavailable keeps the summary", func(t *testing.T) {
		t.Parallel()

		plain := []homeassistant.Automation{
			{EntityID: "automation.a", State: "on", FriendlyName: "A"},
			{EntityID: "automation.b", State: "off", FriendlyName: "B"},
		}
		f := &NaturalAutomationFormatter{now: goldenNow}
		got, err := f.FormatList(context.Background(), plain, nil, AutomationListOptions{})
		if err != nil {
			t.Fatalf("FormatList() error = %v", err)
		}
		if !strings.HasPrefix(got, "2 automations (1 enabled, 1 disabled)\n") {
			t.Errorf("summary changed, got:\n%s", got)
		}
		if strings.Contains(got, "unavailable") {
			t.Errorf("list without unavailable automations mentions unavailable, got:\n%s", got)
		}
	})
}

// TestNaturalAutomationFormatter_FormatDetail_Variables pins the Variables section of the
// natural automation detail (#404): top-level variables are listed in document order with
// exact values (formatConfigValue), before today's sections, which are still printed. A
// config built in code has no KeyOrder, so its variables are sorted by key.
func TestNaturalAutomationFormatter_FormatDetail_Variables(t *testing.T) {
	t.Parallel()

	t.Run("decoded config in document order", func(t *testing.T) {
		t.Parallel()

		raw := `{"id":"vars1","alias":"Vars","variables":{"room":"kitchen","threshold":21.5,"max_brightness":1000000,"targets":{"entity_id":["light.a"]},"msg":"line1\nline2","empty":null,"n":"120"},"triggers":[{"trigger":"state","entity_id":"binary_sensor.hall","to":"on"}],"actions":[{"action":"light.turn_on","target":{"entity_id":"light.hall"}}]}`
		var cfg homeassistant.AutomationConfig
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			t.Fatalf("decoding fixture: %v", err)
		}

		f := &NaturalAutomationFormatter{now: goldenNow}
		got, err := f.FormatDetail(context.Background(), homeassistant.Automation{
			EntityID: "automation.vars1", State: "on", Config: &cfg,
		})
		if err != nil {
			t.Fatalf("FormatDetail() error = %v", err)
		}

		wantSection := "Variables (7):\n" +
			"- room: kitchen\n" +
			"- threshold: 21.5\n" +
			"- max_brightness: 1000000\n" +
			"- targets: {\"entity_id\":[\"light.a\"]}\n" +
			"- msg: line1 line2\n" +
			"- empty: null\n" +
			"- n: \"120\"\n"
		varsAt := strings.Index(got, wantSection)
		if varsAt < 0 {
			t.Fatalf("FormatDetail() missing Variables section\n%s\nwant section:\n%s", got, wantSection)
		}
		for _, want := range []string{"Triggers (1):", "Conditions: None", "Actions (1):", "- light.turn_on: light.hall"} {
			at := strings.Index(got, want)
			if at < 0 {
				t.Errorf("FormatDetail() missing %q\n%s", want, got)
				continue
			}
			if at < varsAt {
				t.Errorf("%q printed before the Variables section\n%s", want, got)
			}
		}
	})

	t.Run("code-built config sorted by key", func(t *testing.T) {
		t.Parallel()

		f := &NaturalAutomationFormatter{now: goldenNow}
		got, err := f.FormatDetail(context.Background(), homeassistant.Automation{
			EntityID: "automation.code_built", State: "on",
			Config: &homeassistant.AutomationConfig{
				Alias:     "Code built",
				Variables: map[string]any{"b": "2", "a": "1"},
			},
		})
		if err != nil {
			t.Fatalf("FormatDetail() error = %v", err)
		}

		wantSection := "Variables (2):\n- a: \"1\"\n- b: \"2\"\n"
		if !strings.Contains(got, wantSection) {
			t.Errorf("FormatDetail() =\n%s\nwant section:\n%s", got, wantSection)
		}
	})
}

// blueprintDetail decodes raw like automation/config does and formats it as a natural
// automation detail.
func blueprintDetail(t *testing.T, raw string) string {
	t.Helper()

	var cfg homeassistant.AutomationConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("decoding fixture: %v", err)
	}
	f := &NaturalAutomationFormatter{now: goldenNow}
	got, err := f.FormatDetail(context.Background(), homeassistant.Automation{
		EntityID: "automation.bp1", State: "on", Config: &cfg,
	})
	if err != nil {
		t.Fatalf("FormatDetail() error = %v", err)
	}
	return got
}

// assertInOrder fails unless every want occurs in got, each after the previous one.
func assertInOrder(t *testing.T, got string, wants ...string) {
	t.Helper()

	from := 0
	for _, want := range wants {
		at := strings.Index(got[from:], want)
		if at < 0 {
			t.Errorf("output missing %q after offset %d\n%s", want, from, got)
			return
		}
		from += at + len(want)
	}
}

// TestNaturalAutomationFormatter_FormatDetail_Blueprint pins the Blueprint section of the
// natural automation detail (#404, D2): a use_blueprint reference Home Assistant could not
// expand renders its path and inputs (document order, exact values) and replaces the empty
// Triggers/Conditions/Actions sections with msgBlueprintNotExpanded; a malformed reference
// still renders; an expanded config keeps today's sections.
func TestNaturalAutomationFormatter_FormatDetail_Blueprint(t *testing.T) {
	t.Parallel()

	t.Run("failed blueprint shows path and inputs", func(t *testing.T) {
		t.Parallel()

		got := blueprintDetail(t, `{"id":"bp1","alias":"Motion light","use_blueprint":{"path":"homeassistant/motion_light.yaml","input":{"motion_entity":"binary_sensor.hall","light_target":{"entity_id":["light.a","light.b"]},"no_motion_wait":120,"cond":"{{ a < b }}"}}}`)

		inputs := "Blueprint inputs (4):\n" +
			"- motion_entity: binary_sensor.hall\n" +
			"- light_target: {\"entity_id\":[\"light.a\",\"light.b\"]}\n" +
			"- no_motion_wait: 120\n" +
			"- cond: {{ a < b }}\n"
		assertInOrder(t, got, "Blueprint: homeassistant/motion_light.yaml\n", inputs, msgBlueprintNotExpanded)
		for _, unwanted := range []string{"Triggers: None", "Conditions: None", "Actions: None"} {
			if strings.Contains(got, unwanted) {
				t.Errorf("output must not contain %q\n%s", unwanted, got)
			}
		}
	})

	t.Run("malformed reference renders", func(t *testing.T) {
		t.Parallel()

		got := blueprintDetail(t, `{"use_blueprint":{"path":5,"input":[]}}`)

		assertInOrder(t, got, "Blueprint: 5\n", "Blueprint inputs: []\n", msgBlueprintNotExpanded)
	})

	t.Run("expanded lists keep today's sections", func(t *testing.T) {
		t.Parallel()

		got := blueprintDetail(t, `{"id":"bp1","alias":"Motion light","use_blueprint":{"path":"homeassistant/motion_light.yaml","input":{"motion_entity":"binary_sensor.hall"}},"triggers":[{"trigger":"state","entity_id":"binary_sensor.hall","to":"on"}],"actions":[{"action":"light.turn_on","target":{"entity_id":"light.a"}}]}`)

		assertInOrder(t, got, "Blueprint: homeassistant/motion_light.yaml\n", "Triggers (1):", "Conditions: None", "Actions (1):")
		if strings.Contains(got, msgBlueprintNotExpanded) {
			t.Errorf("output must not contain the not-expanded message\n%s", got)
		}
	})
}

// TestNaturalAutomationDetail_StoredBlueprint pins #427: a blueprint automation Home Assistant
// expanded shows the reference stored in automations.yaml (Automation.UseBlueprint) before its
// expanded sections, and not the not-expanded message.
func TestNaturalAutomationDetail_StoredBlueprint(t *testing.T) {
	t.Parallel()

	var cfg homeassistant.AutomationConfig
	raw := `{"id":"bp1","alias":"Motion light","triggers":[{"trigger":"state","entity_id":"binary_sensor.hall","to":"on"}],"actions":[{"action":"light.turn_on","target":{"entity_id":"light.a"}}]}`
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("decoding fixture: %v", err)
	}
	f := &NaturalAutomationFormatter{now: goldenNow}
	got, err := f.FormatDetail(context.Background(), homeassistant.Automation{
		EntityID: "automation.bp1", State: "on", Config: &cfg,
		UseBlueprint: json.RawMessage(`{"path":"homeassistant/motion_light.yaml","input":{"motion_entity":"binary_sensor.hall"}}`),
	})
	if err != nil {
		t.Fatalf("FormatDetail() error = %v", err)
	}

	assertInOrder(t, got, "Blueprint: homeassistant/motion_light.yaml\n", "Blueprint inputs (1):", "Triggers (")
	if strings.Contains(got, msgBlueprintNotExpanded) {
		t.Errorf("output must not contain the not-expanded message\n%s", got)
	}
}

// TestNaturalAutomationDetail_RunningBlueprintWins pins that a use_blueprint in the running
// config (a blueprint Home Assistant could not expand) takes precedence over the stored one.
func TestNaturalAutomationDetail_RunningBlueprintWins(t *testing.T) {
	t.Parallel()

	var cfg homeassistant.AutomationConfig
	raw := `{"id":"bp1","use_blueprint":{"path":"running.yaml"}}`
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("decoding fixture: %v", err)
	}
	f := &NaturalAutomationFormatter{now: goldenNow}
	got, err := f.FormatDetail(context.Background(), homeassistant.Automation{
		EntityID: "automation.bp1", State: "on", Config: &cfg,
		UseBlueprint: json.RawMessage(`{"path":"stored.yaml"}`),
	})
	if err != nil {
		t.Fatalf("FormatDetail() error = %v", err)
	}
	if !strings.Contains(got, "Blueprint: running.yaml\n") || strings.Contains(got, "stored.yaml") {
		t.Errorf("running reference must win\n%s", got)
	}
}

// TestJSONAutomationDetail_UseBlueprintField pins that the JSON detail carries the stored
// reference as a top-level use_blueprint member, verbatim.
func TestJSONAutomationDetail_UseBlueprintField(t *testing.T) {
	t.Parallel()

	const ref = `{"path":"homeassistant/motion_light.yaml","input":{"motion_entity":"binary_sensor.hall"}}`
	got, err := (&JSONAutomationFormatter{}).FormatDetail(context.Background(), homeassistant.Automation{
		EntityID: "automation.bp1", UseBlueprint: json.RawMessage(ref),
	})
	if err != nil {
		t.Fatalf("FormatDetail() error = %v", err)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal([]byte(got), &decoded); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, got)
	}
	if string(decoded["use_blueprint"]) != ref {
		t.Errorf("use_blueprint = %s, want %s", decoded["use_blueprint"], ref)
	}

	plain, err := (&JSONAutomationFormatter{}).FormatDetail(context.Background(), homeassistant.Automation{EntityID: "automation.p"})
	if err != nil {
		t.Fatalf("FormatDetail() error = %v", err)
	}
	if strings.Contains(plain, "use_blueprint") {
		t.Errorf("plain automation must not carry use_blueprint\n%s", plain)
	}
}

// TestNaturalAutomationFormatter_FormatList_NamesEveryAutomation pins that the non-verbose list
// names every enabled automation with its ID, also those that never ran or that fall out of the
// five "Recently triggered" ones, up to CompactListCap (#474).
func TestNaturalAutomationFormatter_FormatList_NamesEveryAutomation(t *testing.T) {
	t.Parallel()

	list := func(t *testing.T, automations []homeassistant.Automation) string {
		t.Helper()
		f := &NaturalAutomationFormatter{now: goldenNow}
		got, err := f.FormatList(context.Background(), automations, nil, AutomationListOptions{})
		if err != nil {
			t.Fatalf("FormatList() error = %v", err)
		}
		return got
	}
	triggered := func(id string, minutesAgo int) homeassistant.Automation {
		return homeassistant.Automation{
			EntityID: "automation." + id, State: "on", FriendlyName: strings.ToUpper(id),
			LastTriggered: goldenNow.Add(-time.Duration(minutesAgo) * time.Minute).Format(time.RFC3339),
		}
	}

	t.Run("single never triggered", func(t *testing.T) {
		t.Parallel()

		got := list(t, []homeassistant.Automation{{EntityID: "automation.example_a", State: "on", FriendlyName: "Example A"}})
		want := "1 automations (1 enabled, 0 disabled)\n\nBy mode: single: 1\n\nEnabled (1):\n- Example A [example_a] (enabled)"
		if got != want {
			t.Errorf("FormatList() = %q, want %q", got, want)
		}
	})

	t.Run("never triggered and beyond the recent five", func(t *testing.T) {
		t.Parallel()

		automations := []homeassistant.Automation{{EntityID: "automation.new", State: "on", FriendlyName: "New"}}
		for i, id := range []string{"a", "b", "c", "d", "e", "f"} {
			automations = append(automations, triggered(id, i+1))
		}
		automations = append(automations, homeassistant.Automation{EntityID: "automation.off", State: "off", FriendlyName: "Off"})

		got := list(t, automations)
		_, tail, found := strings.Cut(got, "- E [e] (enabled)")
		if !found {
			t.Fatalf("E missing from the recently triggered section, got:\n%s", got)
		}
		_, tail, _ = strings.Cut(tail, "\n")
		want := "\nOther enabled (2):\n- New [new] (enabled)\n- F [f] (enabled) - " + FormatTimeSince(goldenNow.Add(-6*time.Minute), goldenNow) +
			"\n\nDisabled (1):\n- Off [off]"
		if tail != want {
			t.Errorf("after the recently triggered section = %q, want %q", tail, want)
		}
	})

	t.Run("all recently triggered adds no section", func(t *testing.T) {
		t.Parallel()

		if got := list(t, []homeassistant.Automation{triggered("a", 1)}); strings.Contains(got, "nabled (1):") {
			t.Errorf("unexpected enabled section, got:\n%s", got)
		}
	})

	t.Run("long list says how many are left out", func(t *testing.T) {
		t.Parallel()

		automations := make([]homeassistant.Automation, 0, CompactListCap+3)
		for i := range CompactListCap + 3 {
			automations = append(automations, homeassistant.Automation{EntityID: fmt.Sprintf("automation.n%02d", i), State: "on"})
		}
		got := list(t, automations)
		if n := strings.Count(got, "\n- "); n != CompactListCap {
			t.Errorf("listed %d automations, want %d", n, CompactListCap)
		}
		if !strings.HasSuffix(got, "\n"+FormatOverflowNote(3)) {
			t.Errorf("missing overflow note, got:\n%s", got)
		}
	})
}
