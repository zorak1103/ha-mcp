package handlers

import (
	"context"
	"fmt"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// =============================================================================
// helper_action - Toggle Tests
// =============================================================================

func TestHelperAction_Toggle(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "toggle input_boolean successfully",
			args: map[string]any{
				"entity_id": "input_boolean.test_switch",
				"action":    "toggle",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CallServiceFn = func(_ context.Context, domain, service string, _ map[string]any) ([]homeassistant.Entity, error) {
					if domain != "input_boolean" || service != "toggle" {
						return nil, fmt.Errorf("unexpected call: %s.%s", domain, service)
					}
					return nil, nil
				}
			},
			wantError:    false,
			wantContains: []string{"toggled"},
		},
		{
			name: "toggle non-input_boolean fails",
			args: map[string]any{
				"entity_id": "counter.test",
				"action":    "toggle",
			},
			wantError:    true,
			wantContains: []string{"toggle", "input_boolean"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleHelperAction)
}

// =============================================================================
// helper_action - Set Tests
// =============================================================================

func TestHelperAction_Set(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "set input_number value",
			args: map[string]any{
				"entity_id": "input_number.temperature",
				"action":    "set",
				"value":     float64(25.5),
			},
			setupMock: func(m *UniversalMockClient) {
				m.CallServiceFn = func(_ context.Context, domain, service string, data map[string]any) ([]homeassistant.Entity, error) {
					if domain != "input_number" || service != "set_value" {
						return nil, fmt.Errorf("unexpected call: %s.%s", domain, service)
					}
					if data["value"] != float64(25.5) {
						return nil, fmt.Errorf("unexpected value: %v", data["value"])
					}
					return nil, nil
				}
			},
			wantError:    false,
			wantContains: []string{"set"},
		},
		{
			name: "set input_text value",
			args: map[string]any{
				"entity_id": "input_text.message",
				"action":    "set",
				"value":     "Hello World",
			},
			wantError:    false,
			wantContains: []string{"set"},
		},
		{
			name: "set input_datetime value",
			args: map[string]any{
				"entity_id": "input_datetime.alarm",
				"action":    "set",
				"value":     "2024-01-15 08:00:00",
			},
			wantError:    false,
			wantContains: []string{"set"},
		},
		{
			name: "set counter value",
			args: map[string]any{
				"entity_id": "counter.visitors",
				"action":    "set",
				"value":     float64(42),
			},
			wantError:    false,
			wantContains: []string{"set"},
		},
		{
			name: "set without value",
			args: map[string]any{
				"entity_id": "input_number.test",
				"action":    "set",
			},
			wantError:    true,
			wantContains: []string{"value", "required"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleHelperAction)
}

// =============================================================================
// helper_action - Counter Actions
// =============================================================================

func TestHelperAction_CounterActions(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "increment counter",
			args: map[string]any{
				"entity_id": "counter.visitors",
				"action":    "increment",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CallServiceFn = func(_ context.Context, domain, service string, _ map[string]any) ([]homeassistant.Entity, error) {
					if domain != "counter" || service != "increment" {
						return nil, fmt.Errorf("unexpected call: %s.%s", domain, service)
					}
					return nil, nil
				}
			},
			wantError:    false,
			wantContains: []string{"incremented"},
		},
		{
			name: "decrement counter",
			args: map[string]any{
				"entity_id": "counter.visitors",
				"action":    "decrement",
			},
			wantError:    false,
			wantContains: []string{"decremented"},
		},
		{
			name: "reset counter",
			args: map[string]any{
				"entity_id": "counter.visitors",
				"action":    "reset",
			},
			wantError:    false,
			wantContains: []string{"reset"},
		},
		{
			name: "increment non-counter fails",
			args: map[string]any{
				"entity_id": "input_number.test",
				"action":    "increment",
			},
			wantError:    true,
			wantContains: []string{"counter"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleHelperAction)
}

// =============================================================================
// helper_action - Timer Actions
// =============================================================================

func TestHelperAction_TimerActions(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "start timer",
			args: map[string]any{
				"entity_id": "timer.kitchen",
				"action":    "start",
			},
			wantError:    false,
			wantContains: []string{"started"},
		},
		{
			name: "start timer with duration",
			args: map[string]any{
				"entity_id": "timer.kitchen",
				"action":    "start",
				"duration":  "00:05:00",
			},
			wantError:    false,
			wantContains: []string{"started"},
		},
		{
			name: "pause timer",
			args: map[string]any{
				"entity_id": "timer.kitchen",
				"action":    "pause",
			},
			wantError:    false,
			wantContains: []string{"paused"},
		},
		{
			name: "cancel timer",
			args: map[string]any{
				"entity_id": "timer.kitchen",
				"action":    "cancel",
			},
			wantError:    false,
			wantContains: []string{"canceled"},
		},
		{
			name: "finish timer",
			args: map[string]any{
				"entity_id": "timer.kitchen",
				"action":    "finish",
			},
			wantError:    false,
			wantContains: []string{"finished"},
		},
		{
			name: "change timer duration",
			args: map[string]any{
				"entity_id": "timer.kitchen",
				"action":    "change",
				"duration":  "00:01:00",
			},
			wantError:    false,
			wantContains: []string{"changed"},
		},
		{
			name: "change timer without duration",
			args: map[string]any{
				"entity_id": "timer.kitchen",
				"action":    "change",
			},
			wantError:    true,
			wantContains: []string{"duration", "required"},
		},
		{
			name: "start non-timer fails",
			args: map[string]any{
				"entity_id": "counter.test",
				"action":    "start",
			},
			wantError:    true,
			wantContains: []string{"timer"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleHelperAction)
}

// =============================================================================
// helper_action - Input Select Actions
// =============================================================================

func TestHelperAction_InputSelectActions(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "select option",
			args: map[string]any{
				"entity_id": "input_select.mode",
				"action":    "select",
				"option":    "Option A",
			},
			wantError:    false,
			wantContains: []string{"selected"},
		},
		{
			name: "select without option",
			args: map[string]any{
				"entity_id": "input_select.mode",
				"action":    "select",
			},
			wantError:    true,
			wantContains: []string{"option", "required"},
		},
		{
			name: "set_options",
			args: map[string]any{
				"entity_id": "input_select.mode",
				"action":    "set_options",
				"options":   []any{"New A", "New B"},
			},
			wantError:    false,
			wantContains: []string{"Options", "updated"},
		},
		{
			name: "set_options without options",
			args: map[string]any{
				"entity_id": "input_select.mode",
				"action":    "set_options",
			},
			wantError:    true,
			wantContains: []string{"options", "required"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleHelperAction)
}

// =============================================================================
// helper_action - Input Button
// =============================================================================

func TestHelperAction_InputButton(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "press input_button",
			args: map[string]any{
				"entity_id": "input_button.doorbell",
				"action":    "press",
			},
			wantError:    false,
			wantContains: []string{"pressed"},
		},
		{
			name: "press non-input_button fails",
			args: map[string]any{
				"entity_id": "counter.test",
				"action":    "press",
			},
			wantError:    true,
			wantContains: []string{"input_button"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleHelperAction)
}

// =============================================================================
// helper_action - Group Actions
// =============================================================================

func TestHelperAction_GroupActions(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "add_entities to group",
			args: map[string]any{
				"entity_id":    "group.lights",
				"action":       "add_entities",
				"add_entities": []any{"light.new_one", "light.new_two"},
			},
			wantError:    false,
			wantContains: []string{"added"},
		},
		{
			name: "remove_entities from group",
			args: map[string]any{
				"entity_id":       "group.lights",
				"action":          "remove_entities",
				"remove_entities": []any{"light.old"},
			},
			wantError:    false,
			wantContains: []string{"removed"},
		},
		{
			name: "reload group",
			args: map[string]any{
				"entity_id": "group.lights",
				"action":    "reload",
			},
			wantError:    false,
			wantContains: []string{"reload"},
		},
		{
			name: "add_entities without entities list",
			args: map[string]any{
				"entity_id": "group.lights",
				"action":    "add_entities",
			},
			wantError:    true,
			wantContains: []string{"add_entities", "required"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleHelperAction)
}

// =============================================================================
// helper_action - Schedule Actions
// =============================================================================

func TestHelperAction_ScheduleActions(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "reload schedule",
			args: map[string]any{
				"entity_id": "schedule.work_hours",
				"action":    "reload",
			},
			wantError:    false,
			wantContains: []string{"reload"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleHelperAction)
}

// =============================================================================
// helper_action - Integral Reset
// =============================================================================

func TestHelperAction_IntegralReset(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "reset integral sensor",
			args: map[string]any{
				"entity_id": "sensor.energy_total",
				"action":    "reset",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CallServiceFn = func(_ context.Context, domain, service string, _ map[string]any) ([]homeassistant.Entity, error) {
					if domain != "integration" || service != "reset" {
						return nil, fmt.Errorf("unexpected call: %s.%s", domain, service)
					}
					return nil, nil
				}
			},
			wantError:    false,
			wantContains: []string{"reset"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleHelperAction)
}

// =============================================================================
// helper_action - Validation Tests
// =============================================================================

func TestHelperAction_ValidationErrors(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name:         "missing entity_id",
			args:         map[string]any{"action": "toggle"},
			wantError:    true,
			wantContains: []string{"entity_id", "required"},
		},
		{
			name:         "missing action",
			args:         map[string]any{"entity_id": "input_boolean.test"},
			wantError:    true,
			wantContains: []string{"action", "required"},
		},
		{
			name: "invalid action",
			args: map[string]any{
				"entity_id": "input_boolean.test",
				"action":    "invalid_action",
			},
			wantError:    true,
			wantContains: []string{"action"},
		},
		{
			name: "action not supported for type",
			args: map[string]any{
				"entity_id": "input_boolean.test",
				"action":    "increment",
			},
			wantError:    true,
			wantContains: []string{"increment"},
		},
		{
			name: "set_options with missing options parameter",
			args: map[string]any{
				"entity_id": "input_select.test",
				"action":    "set_options",
			},
			wantError:    true,
			wantContains: []string{"options", "required"},
		},
		{
			name: "set_options with empty options array",
			args: map[string]any{
				"entity_id": "input_select.test",
				"action":    "set_options",
				"options":   []any{},
			},
			wantError:    true,
			wantContains: []string{"at least one value"},
		},
		{
			name: "add_entities with missing parameter",
			args: map[string]any{
				"entity_id": "group.test",
				"action":    "add_entities",
			},
			wantError:    true,
			wantContains: []string{"add_entities", "required"},
		},
		{
			name: "add_entities with empty array",
			args: map[string]any{
				"entity_id":    "group.test",
				"action":       "add_entities",
				"add_entities": []any{},
			},
			wantError:    true,
			wantContains: []string{"at least one entity"},
		},
		{
			name: "remove_entities with missing parameter",
			args: map[string]any{
				"entity_id": "group.test",
				"action":    "remove_entities",
			},
			wantError:    true,
			wantContains: []string{"remove_entities", "required"},
		},
		{
			name: "remove_entities with empty array",
			args: map[string]any{
				"entity_id":       "group.test",
				"action":          "remove_entities",
				"remove_entities": []any{},
			},
			wantError:    true,
			wantContains: []string{"at least one entity"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleHelperAction)
}

// =============================================================================
// helper_action - API Error Handling
// =============================================================================

func TestHelperAction_APIErrors(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "service call error",
			args: map[string]any{
				"entity_id": "input_boolean.test",
				"action":    "toggle",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CallServiceFn = func(_ context.Context, _, _ string, _ map[string]any) ([]homeassistant.Entity, error) {
					return nil, fmt.Errorf("connection timeout")
				}
			},
			wantError:    true,
			wantContains: []string{"Error"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleHelperAction)
}
