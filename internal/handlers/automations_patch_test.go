package handlers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

func TestManageAutomation_Patch(t *testing.T) {
	t.Parallel()

	baseConfig := &homeassistant.AutomationConfig{
		ID:       "morning_routine",
		Alias:    "Morning Routine",
		Mode:     "single",
		Triggers: []any{map[string]any{"trigger": "time", "at": "07:00"}},
		Actions:  []any{map[string]any{"action": "light.turn_on"}},
	}

	h := &AutomationHandlers{}

	tests := []handlerTestCase{
		{
			name: "patch - missing automation_id",
			args: map[string]any{
				"action":     "patch",
				"operations": []any{map[string]any{"op": "replace", "path": "/mode", "value": "queued"}},
			},
			wantError:    true,
			wantContains: []string{"automation_id is required for patch action", "Use 'list' action"},
		},
		{
			name: "patch - success via entity_id alias",
			args: map[string]any{
				"action":    "patch",
				"entity_id": "automation.morning_routine",
				"operations": []any{
					map[string]any{"op": "replace", "path": "/mode", "value": "queued"},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *baseConfig
					return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
				}
				m.UpdateAutomationFn = func(_ context.Context, _ string, _ homeassistant.AutomationConfig) error {
					return nil
				}
				m.GetEntityRegistryFn = storageManagedRegistry("automation.morning_routine")
			},
			wantContains: []string{"patched successfully"},
		},
		{
			name: "patch - missing operations",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
			},
			wantError:    true,
			wantContains: []string{"operations is required"},
		},
		{
			name: "patch - empty operations",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
				"operations":    []any{},
			},
			wantError:    true,
			wantContains: []string{"must contain at least one"},
		},
		{
			name: "patch - success replace mode",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
				"operations": []any{
					map[string]any{"op": "replace", "path": "/mode", "value": "queued"},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *baseConfig
					return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
				}
				m.UpdateAutomationFn = func(_ context.Context, _ string, _ homeassistant.AutomationConfig) error {
					return nil
				}
				m.GetEntityRegistryFn = storageManagedRegistry("automation.morning_routine")
			},
			wantError:    false,
			wantContains: []string{"patched successfully", "1 operations"},
		},
		{
			name: "patch - success add action",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
				"operations": []any{
					map[string]any{"op": "add", "path": "/actions/-", "value": map[string]any{"action": "light.turn_off"}},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *baseConfig
					return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
				}
				m.UpdateAutomationFn = func(_ context.Context, _ string, _ homeassistant.AutomationConfig) error {
					return nil
				}
				m.GetEntityRegistryFn = storageManagedRegistry("automation.morning_routine")
			},
			wantError:    false,
			wantContains: []string{"patched successfully"},
		},
		{
			name: "patch - invalid op returns error",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
				"operations": []any{
					map[string]any{"op": "invalid_op", "path": "/mode"},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *baseConfig
					return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
				}
			},
			wantError:    true,
			wantContains: []string{"invalid operation"},
		},
		{
			name: "patch - bad path returns error",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
				"operations": []any{
					map[string]any{"op": "replace", "path": "/nonexistent_field/0", "value": "x"},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *baseConfig
					return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
				}
			},
			wantError:    true,
			wantContains: []string{"error applying patch"},
		},
	}

	runHandlerTestCases(t, tests, h.handleManageAutomation)
}

func TestManageAutomation_SemanticPatch(t *testing.T) {
	t.Parallel()

	baseConfig := &homeassistant.AutomationConfig{
		ID:    "morning_routine",
		Alias: "Morning Routine",
		Mode:  "single",
		Triggers: []any{
			map[string]any{"platform": "state", "entity_id": "binary_sensor.door", "to": "on"},
			map[string]any{"platform": "time", "at": "07:00"},
		},
		Conditions: []any{
			map[string]any{"condition": "state", "entity_id": "input_boolean.vacation", "state": "off"},
		},
		Actions: []any{
			map[string]any{"action": "light.turn_on"},
		},
	}

	h := &AutomationHandlers{}

	tests := []handlerTestCase{
		{
			name: "semantic patch - add for to trigger by entity_id",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
				"operations": []any{
					map[string]any{
						"op":      "add",
						"match":   map[string]any{"entity_id": "binary_sensor.door"},
						"section": "triggers",
						"field":   "for",
						"value":   "00:05:00",
					},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *baseConfig
					return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
				}
				m.UpdateAutomationFn = func(_ context.Context, _ string, _ homeassistant.AutomationConfig) error {
					return nil
				}
				m.GetEntityRegistryFn = storageManagedRegistry("automation.morning_routine")
			},
			wantError:    false,
			wantContains: []string{"patched successfully"},
		},
		{
			name: "semantic patch - replace condition state",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
				"operations": []any{
					map[string]any{
						"op":      "replace",
						"match":   map[string]any{"entity_id": "input_boolean.vacation"},
						"section": "conditions",
						"field":   "state",
						"value":   "on",
					},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *baseConfig
					return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
				}
				m.UpdateAutomationFn = func(_ context.Context, _ string, _ homeassistant.AutomationConfig) error {
					return nil
				}
				m.GetEntityRegistryFn = storageManagedRegistry("automation.morning_routine")
			},
			wantError:    false,
			wantContains: []string{"patched successfully"},
		},
		{
			name: "semantic patch - no match returns error",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
				"operations": []any{
					map[string]any{
						"op":      "add",
						"match":   map[string]any{"entity_id": "binary_sensor.nonexistent"},
						"section": "triggers",
						"field":   "for",
						"value":   "00:05:00",
					},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *baseConfig
					return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
				}
			},
			wantError:    true,
			wantContains: []string{"error applying patch", "no elements"},
		},
		{
			name: "semantic patch - move op rejected",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
				"operations": []any{
					map[string]any{
						"op":      "move",
						"match":   map[string]any{"entity_id": "binary_sensor.door"},
						"section": "triggers",
						"field":   "for",
					},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *baseConfig
					return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
				}
			},
			wantError:    true,
			wantContains: []string{"move/copy"},
		},
		{
			name: "semantic patch - missing section rejected",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "morning_routine",
				"operations": []any{
					map[string]any{
						"op":    "replace",
						"match": map[string]any{"entity_id": "binary_sensor.door"},
						"field": "for",
						"value": "x",
					},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *baseConfig
					return &homeassistant.Automation{EntityID: "automation.morning_routine", Config: &cfg}, nil
				}
			},
			wantError:    true,
			wantContains: []string{"'section' is required"},
		},
	}

	runHandlerTestCases(t, tests, h.handleManageAutomation)
}

func TestManageAutomation_PatchDryRun(t *testing.T) {
	h := &AutomationHandlers{}

	automation := &homeassistant.Automation{
		EntityID: "automation.test",
		State:    "on",
		Config: &homeassistant.AutomationConfig{
			ID:    "test",
			Alias: "Test Automation",
			Mode:  "single",
			Triggers: []any{
				map[string]any{"trigger": "state", "entity_id": "binary_sensor.motion"},
			},
			Actions: []any{
				map[string]any{"action": "light.turn_on"},
			},
		},
	}

	client := &mockAutomationClient{
		automations: []homeassistant.Automation{{EntityID: "automation.test", ConfigID: "test"}},
		automationMap: map[string]*homeassistant.Automation{
			"test": automation,
		},
	}

	result, err := h.handleManageAutomation(context.Background(), client, map[string]any{
		"action":        "patch",
		"automation_id": "test",
		"dry_run":       true,
		"operations": []any{
			map[string]any{"op": "replace", "path": "/mode", "value": "queued"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	text := result.Content[0].Text
	if !strings.Contains(text, "NOT saved") {
		t.Errorf("dry-run result should indicate NOT saved, got: %s", text)
	}
	if !strings.Contains(text, "queued") {
		t.Errorf("dry-run result should show patched value 'queued', got: %s", text)
	}
	// Must NOT have called UpdateAutomation
	if client.updateCalled {
		t.Error("UpdateAutomation should NOT be called during dry-run")
	}
}

// TestManageAutomation_PatchForTimerWarning verifies the for: reload warning is included
// when a patch is applied to an automation that uses for: trigger timers.
func TestManageAutomation_PatchForTimerWarning(t *testing.T) {
	t.Parallel()

	withForTrigger := &homeassistant.AutomationConfig{
		ID:    "motion_lights",
		Alias: "Motion Lights",
		Mode:  "single",
		Triggers: []any{
			map[string]any{"trigger": "state", "entity_id": "binary_sensor.motion", "to": "off", "for": "00:15:00"},
		},
		Actions: []any{map[string]any{"action": "light.turn_off"}},
	}

	withoutForTrigger := &homeassistant.AutomationConfig{
		ID:    "simple",
		Alias: "Simple",
		Mode:  "single",
		Triggers: []any{
			map[string]any{"trigger": "state", "entity_id": "input_boolean.flag", "to": "on"},
		},
		Actions: []any{map[string]any{"action": "light.turn_on"}},
	}

	h := &AutomationHandlers{}

	tests := []handlerTestCase{
		{
			name: "patch with for: trigger includes reload warning",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "automation.motion_lights",
				"operations": []any{
					map[string]any{"op": "replace", "path": "/mode", "value": "restart"},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.motion_lights", ConfigID: "motion_lights"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *withForTrigger
					return &homeassistant.Automation{EntityID: "automation.motion_lights", Config: &cfg}, nil
				}
				m.UpdateAutomationFn = func(_ context.Context, _ string, _ homeassistant.AutomationConfig) error { return nil }
				m.GetEntityRegistryFn = storageManagedRegistry("automation.motion_lights")
			},
			wantError:    false,
			wantContains: []string{"patched successfully", "timer"},
		},
		{
			name: "patch without for: trigger omits timer warning",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "automation.simple",
				"operations": []any{
					map[string]any{"op": "replace", "path": "/mode", "value": "restart"},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.simple", ConfigID: "simple"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *withoutForTrigger
					return &homeassistant.Automation{EntityID: "automation.simple", Config: &cfg}, nil
				}
				m.UpdateAutomationFn = func(_ context.Context, _ string, _ homeassistant.AutomationConfig) error { return nil }
				m.GetEntityRegistryFn = storageManagedRegistry("automation.simple")
			},
			wantError:       false,
			wantContains:    []string{"patched successfully"},
			wantNotContains: []string{"timer"},
		},
		{
			name: "patch removing the only for: trigger still warns (timer may have been active at save time)",
			args: map[string]any{
				"action":        "patch",
				"automation_id": "automation.motion_lights",
				"operations": []any{
					map[string]any{"op": "remove", "path": "/triggers/0"},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{{EntityID: "automation.motion_lights", ConfigID: "motion_lights"}}, nil
				}
				m.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
					cfg := *withForTrigger
					return &homeassistant.Automation{EntityID: "automation.motion_lights", Config: &cfg}, nil
				}
				m.UpdateAutomationFn = func(_ context.Context, _ string, _ homeassistant.AutomationConfig) error { return nil }
				m.GetEntityRegistryFn = storageManagedRegistry("automation.motion_lights")
			},
			wantError:    false,
			wantContains: []string{"patched successfully", "timer"},
		},
	}

	runHandlerTestCases(t, tests, h.handleManageAutomation)
}

// TestManageAutomation_PatchNoOp verifies that a patch producing no config change
// does not call UpdateAutomation, preventing a needless reload and for: timer reset.
func TestManageAutomation_PatchNoOp(t *testing.T) {
	t.Parallel()

	baseConfig := &homeassistant.AutomationConfig{
		ID:    "motion_lights",
		Alias: "Motion Lights",
		Mode:  "single",
		Triggers: []any{
			map[string]any{"trigger": "state", "entity_id": "binary_sensor.motion", "to": "off", "for": "00:15:00"},
		},
		Actions: []any{map[string]any{"action": "light.turn_off"}},
	}

	updateCalled := false
	client := &UniversalMockClient{}
	client.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
		return []homeassistant.Automation{{EntityID: "automation.motion_lights", ConfigID: "motion_lights"}}, nil
	}
	client.GetAutomationFn = func(_ context.Context, _ string) (*homeassistant.Automation, error) {
		cfg := *baseConfig
		return &homeassistant.Automation{EntityID: "automation.motion_lights", Config: &cfg}, nil
	}
	client.UpdateAutomationFn = func(_ context.Context, _ string, _ homeassistant.AutomationConfig) error {
		updateCalled = true
		return nil
	}

	h := &AutomationHandlers{}
	args := map[string]any{
		"action":        "patch",
		"automation_id": "automation.motion_lights",
		// replace mode with the same value it already has — net-zero change
		"operations": []any{
			map[string]any{"op": "replace", "path": "/mode", "value": "single"},
		},
	}

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})
	result, err := h.handleManageAutomation(ctx, client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	if updateCalled {
		t.Error("UpdateAutomation must NOT be called for a no-op patch (would cause a needless reload and for: timer reset)")
	}
	if !strings.Contains(result.Content[0].Text, "no changes") {
		t.Errorf("expected 'no changes' in response, got: %s", result.Content[0].Text)
	}
}

// =============================================================================
// Issue #311: patch preserves key order
// =============================================================================

// issue311AutomationJSON is an automation as HA returns it. Both variables
// blocks are deliberately NOT in alphabetical order: "desired" references
// "heizzeit", and the action-level "alpha" references "zeta". HA renders
// variables sequentially, so sorting them breaks the automation at runtime.
const issue311AutomationJSON = `{
	"id": "heating",
	"alias": "Heating",
	"description": "old",
	"mode": "single",
	"variables": {"heizzeit": "{{ 5 }}", "desired": "{{ heizzeit * 2 }}"},
	"triggers": [
		{"trigger": "state", "entity_id": "sensor.a", "for": {"seconds": 1}},
		{"trigger": "state", "entity_id": "sensor.b", "for": {"seconds": 1}}
	],
	"actions": [
		{"variables": {"zeta": "1", "alpha": "{{ zeta }}"}},
		{"action": "light.turn_on"}
	]
}`

// orderedAutomationPatch runs a manage_automation patch against a mock whose
// GetAutomation decodes cfgJSON (so the config carries a real KeyOrder) and
// returns the result plus every config written, as json.Marshal(cfg) text.
// rawArgs are the tool-call arguments; withOrder controls whether their key
// order reaches the handler (as the MCP server provides it) or not (an
// internal caller passing a Go map).
func orderedAutomationPatch(t *testing.T, cfgJSON, rawArgs string, withOrder bool) (*mcp.ToolsCallResult, []string) {
	t.Helper()
	var writes []string
	client := &UniversalMockClient{}
	client.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
		return []homeassistant.Automation{{EntityID: "automation.heating", ConfigID: "heating", FriendlyName: "Heating"}}, nil
	}
	client.GetAutomationFn = func(context.Context, string) (*homeassistant.Automation, error) {
		var cfg homeassistant.AutomationConfig
		if err := json.Unmarshal([]byte(cfgJSON), &cfg); err != nil {
			return nil, err
		}
		return &homeassistant.Automation{EntityID: "automation.heating", Config: &cfg}, nil
	}
	client.UpdateAutomationFn = func(_ context.Context, _ string, cfg homeassistant.AutomationConfig) error {
		b, err := json.Marshal(cfg)
		if err != nil {
			t.Errorf("marshaling written config: %v", err)
		}
		writes = append(writes, string(b))
		return nil
	}
	client.GetEntityRegistryFn = storageManagedRegistry("automation.heating")

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})
	orderedCtx, args := ctxWithRawArgs(t, ctx, rawArgs)
	if withOrder {
		ctx = orderedCtx
	}
	result, err := (&AutomationHandlers{}).handleManageAutomation(ctx, client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	return result, writes
}

// TestAutomationPatch_Issue311_KeepsVariablesOrder pins Review Focus trap 1:
// patching an unrelated field must write the whole config in HA's order. The
// struct round-trip in mapToStruct captures a sorted order, so the handler
// must reassign KeyOrder afterwards.
func TestAutomationPatch_Issue311_KeepsVariablesOrder(t *testing.T) {
	t.Parallel()

	raw := `{"action":"patch","automation_id":"heating","operations":[{"op":"replace","path":"/description","value":"new"}]}`
	for _, withOrder := range []bool{true, false} {
		_, writes := orderedAutomationPatch(t, issue311AutomationJSON, raw, withOrder)
		got := singleWrite(t, writes)
		want := compactJSON(t, strings.Replace(issue311AutomationJSON, `"old"`, `"new"`, 1))
		if got != want {
			t.Errorf("withOrder=%v: written config lost HA's key order\n got: %s\nwant: %s", withOrder, got, want)
		}
	}
}

// TestAutomationPatch_CallerOrderOnAddVariables: a value supplied by the caller
// is written in the order the caller sent it.
func TestAutomationPatch_CallerOrderOnAddVariables(t *testing.T) {
	t.Parallel()

	raw := `{"action":"patch","automation_id":"heating","operations":[` +
		`{"op":"add","path":"/variables","value":{"zz":"1","mm":"{{ zz }}","aa":"{{ mm }}"}}]}`
	_, writes := orderedAutomationPatch(t, issue311AutomationJSON, raw, true)
	got := singleWrite(t, writes)
	if want := `"variables":{"zz":"1","mm":"{{ zz }}","aa":"{{ mm }}"}`; !strings.Contains(got, want) {
		t.Errorf("caller order of added variables lost\n got: %s\nwant substring: %s", got, want)
	}
	// The rest of the document keeps HA's order.
	if want := `{"variables":{"zeta":"1","alpha":"{{ zeta }}"}}`; !strings.Contains(got, want) {
		t.Errorf("action-level variables reordered\n got: %s\nwant substring: %s", got, want)
	}
}

// TestAutomationPatch_SemanticReplaceSharesCallerOrder: one semantic op that
// matches two triggers writes the caller's value order into both.
func TestAutomationPatch_SemanticReplaceSharesCallerOrder(t *testing.T) {
	t.Parallel()

	raw := `{"action":"patch","automation_id":"heating","operations":[` +
		`{"op":"replace","match":{"trigger":"state"},"section":"triggers","field":"for","value":{"minutes":5,"hours":1}}]}`
	_, writes := orderedAutomationPatch(t, issue311AutomationJSON, raw, true)
	got := singleWrite(t, writes)
	if n := strings.Count(got, `"for":{"minutes":5,"hours":1}`); n != 2 {
		t.Errorf("expected both matched triggers in caller order, found %d\n got: %s", n, got)
	}
}

// TestAutomationPatch_ReorderOnlyReplaceWrites pins Review Focus trap 2: a
// replace that changes only key order (the repair for a config already broken
// by #311) must reach HA, so the no-op check compares ordered bytes.
func TestAutomationPatch_ReorderOnlyReplaceWrites(t *testing.T) {
	t.Parallel()

	broken := strings.Replace(issue311AutomationJSON,
		`{"heizzeit": "{{ 5 }}", "desired": "{{ heizzeit * 2 }}"}`,
		`{"desired": "{{ heizzeit * 2 }}", "heizzeit": "{{ 5 }}"}`, 1)
	raw := `{"action":"patch","automation_id":"heating","operations":[` +
		`{"op":"replace","path":"/variables","value":{"heizzeit":"{{ 5 }}","desired":"{{ heizzeit * 2 }}"}}]}`
	result, writes := orderedAutomationPatch(t, broken, raw, true)
	got := singleWrite(t, writes)
	if want := `"variables":{"heizzeit":"{{ 5 }}","desired":"{{ heizzeit * 2 }}"}`; !strings.Contains(got, want) {
		t.Errorf("reorder-only replace did not write the caller's order\n got: %s\nwant substring: %s", got, want)
	}
	if !strings.Contains(result.Content[0].Text, "patched successfully") {
		t.Errorf("expected success message, got: %s", result.Content[0].Text)
	}
}

// TestAutomationPatch_IdenticalPatchSkipsWrite: content and order unchanged ->
// still no write (no reload, no for: timer reset).
func TestAutomationPatch_IdenticalPatchSkipsWrite(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		raw       string
		withOrder bool
	}{
		{
			name: "replace variables with same content and same caller order",
			raw: `{"action":"patch","automation_id":"heating","operations":[` +
				`{"op":"replace","path":"/variables","value":{"heizzeit":"{{ 5 }}","desired":"{{ heizzeit * 2 }}"}}]}`,
			withOrder: true,
		},
		{
			name:      "replace scalar with same value, no argument order",
			raw:       `{"action":"patch","automation_id":"heating","operations":[{"op":"replace","path":"/description","value":"old"}]}`,
			withOrder: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result, writes := orderedAutomationPatch(t, issue311AutomationJSON, tt.raw, tt.withOrder)
			if len(writes) != 0 {
				t.Errorf("identical patch must not write, got %d writes: %v", len(writes), writes)
			}
			if !strings.Contains(result.Content[0].Text, "no changes") {
				t.Errorf("expected 'no changes', got: %s", result.Content[0].Text)
			}
		})
	}
}

// TestAutomationPatch_DryRunOutputUnchangedByOrder: dry-run renders the same
// compact diff with or without argument order, and never writes.
func TestAutomationPatch_DryRunOutputUnchangedByOrder(t *testing.T) {
	t.Parallel()

	raw := `{"action":"patch","automation_id":"heating","dry_run":true,"operations":[` +
		`{"op":"replace","path":"/variables","value":{"zz":"1","aa":"2"}}]}`
	want := "Dry-run result for automation 'heating' (1 operations, NOT saved):\n" +
		"1. replace /variables\n" +
		"   before: {\"desired\":\"{{ heizzeit * 2 }}\",\"heizzeit\":\"{{ 5 }}\"}\n" +
		"   after:  {\"aa\":\"2\",\"zz\":\"1\"}\n"
	for _, withOrder := range []bool{true, false} {
		result, writes := orderedAutomationPatch(t, issue311AutomationJSON, raw, withOrder)
		if len(writes) != 0 {
			t.Errorf("withOrder=%v: dry-run must not write, got %v", withOrder, writes)
		}
		if got := result.Content[0].Text; got != want {
			t.Errorf("withOrder=%v: dry-run output changed\n got: %q\nwant: %q", withOrder, got, want)
		}
	}
}
