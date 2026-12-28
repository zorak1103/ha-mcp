package handlers

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// =============================================================================
// manage_helper - Create Tests
// =============================================================================

func TestManageHelper_CreateInputBoolean(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "create input_boolean successfully",
			args: map[string]any{
				"action": "create",
				"type":   "input_boolean",
				"id":     "test_switch",
				"name":   "Test Switch",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperFn = func(_ context.Context, helper homeassistant.HelperConfig) error {
					if helper.Platform != "input_boolean" {
						return fmt.Errorf("unexpected platform: %s", helper.Platform)
					}
					return nil
				}
			},
			wantError:    false,
			wantContains: []string{"input_boolean.test_switch", "created"},
		},
		{
			name: "create input_boolean with optional fields",
			args: map[string]any{
				"action":  "create",
				"type":    "input_boolean",
				"id":      "test_switch",
				"name":    "Test Switch",
				"icon":    "mdi:toggle-switch",
				"initial": true,
			},
			wantError:    false,
			wantContains: []string{"created"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

func TestManageHelper_CreateInputNumber(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "create input_number without min/max",
			args: map[string]any{
				"action": "create",
				"type":   "input_number",
				"id":     "test_number",
				"name":   "Test Number",
			},
			wantError:    true,
			wantContains: []string{"min must be a number"},
		},
		{
			name: "create input_number with min/max",
			args: map[string]any{
				"action": "create",
				"type":   "input_number",
				"id":     "test_number",
				"name":   "Test Number",
				"min":    float64(0),
				"max":    float64(100),
			},
			wantError:    false,
			wantContains: []string{"input_number.test_number", "created"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

func TestManageHelper_CreateCounter(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "create counter successfully",
			args: map[string]any{
				"action": "create",
				"type":   "counter",
				"id":     "test_counter",
				"name":   "Test Counter",
			},
			wantError:    false,
			wantContains: []string{"counter.test_counter", "created"},
		},
		{
			name: "create counter with min/max",
			args: map[string]any{
				"action":  "create",
				"type":    "counter",
				"id":      "bounded_counter",
				"name":    "Bounded Counter",
				"minimum": float64(0),
				"maximum": float64(100),
				"step":    float64(5),
			},
			wantError:    false,
			wantContains: []string{"created"},
		},
		{
			name: "create counter with invalid min/max",
			args: map[string]any{
				"action":  "create",
				"type":    "counter",
				"id":      "invalid_counter",
				"name":    "Invalid Counter",
				"minimum": float64(100),
				"maximum": float64(10),
			},
			wantError:    true,
			wantContains: []string{"min", "max"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

func TestManageHelper_CreateTimer(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "create timer successfully",
			args: map[string]any{
				"action": "create",
				"type":   "timer",
				"id":     "test_timer",
				"name":   "Test Timer",
			},
			wantError:    false,
			wantContains: []string{"timer.test_timer", "created"},
		},
		{
			name: "create timer with duration",
			args: map[string]any{
				"action":   "create",
				"type":     "timer",
				"id":       "kitchen_timer",
				"name":     "Kitchen Timer",
				"duration": "00:05:00",
				"restore":  true,
			},
			wantError:    false,
			wantContains: []string{"created"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

func TestManageHelper_CreateInputSelect(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "create input_select successfully",
			args: map[string]any{
				"action":  "create",
				"type":    "input_select",
				"id":      "test_dropdown",
				"name":    "Test Dropdown",
				"options": []any{"Option A", "Option B", "Option C"},
			},
			wantError:    false,
			wantContains: []string{"input_select.test_dropdown", "created"},
		},
		{
			name: "create input_select without options",
			args: map[string]any{
				"action": "create",
				"type":   "input_select",
				"id":     "no_options",
				"name":   "No Options",
			},
			wantError:    true,
			wantContains: []string{"options", "required"},
		},
		{
			name: "create input_select with empty options",
			args: map[string]any{
				"action":  "create",
				"type":    "input_select",
				"id":      "empty_options",
				"name":    "Empty Options",
				"options": []any{},
			},
			wantError:    true,
			wantContains: []string{"options"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

func TestManageHelper_CreateGroup(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "create light group successfully",
			args: map[string]any{
				"action":   "create",
				"type":     "group",
				"id":       "test_group",
				"name":     "Test Group",
				"entities": []any{"light.one", "light.two"},
			},
			wantError:    false,
			wantContains: []string{"light.test_group", "created"},
		},
		{
			name: "create sensor group successfully",
			args: map[string]any{
				"action":   "create",
				"type":     "group",
				"id":       "sensor_group",
				"name":     "Sensor Group",
				"entities": []any{"sensor.temp1", "sensor.temp2"},
			},
			wantError:    false,
			wantContains: []string{"sensor.sensor_group", "created"},
		},
		{
			name: "create binary_sensor group successfully",
			args: map[string]any{
				"action":   "create",
				"type":     "group",
				"id":       "motion_group",
				"name":     "Motion Group",
				"entities": []any{"binary_sensor.motion1", "binary_sensor.motion2"},
			},
			wantError:    false,
			wantContains: []string{"binary_sensor.motion_group", "created"},
		},
		{
			name: "create group with explicit group_type override",
			args: map[string]any{
				"action":     "create",
				"type":       "group",
				"id":         "override_group",
				"name":       "Override Group",
				"entities":   []any{"light.one"},
				"group_type": "sensor",
			},
			wantError:    false,
			wantContains: []string{"created"},
		},
		{
			name: "create group without entities",
			args: map[string]any{
				"action": "create",
				"type":   "group",
				"id":     "no_entities",
				"name":   "No Entities",
			},
			wantError:    true,
			wantContains: []string{"entities", "required"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

func TestManageHelper_CreateSchedule(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "create schedule successfully",
			args: map[string]any{
				"action": "create",
				"type":   "schedule",
				"id":     "work_hours",
				"name":   "Work Hours",
				"monday": []any{
					map[string]any{"from": "09:00:00", "to": "17:00:00"},
				},
			},
			wantError:    false,
			wantContains: []string{"schedule.work_hours", "created"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

func TestManageHelper_CreateTemplateSensor(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "create template_sensor successfully",
			args: map[string]any{
				"action": "create",
				"type":   "template_sensor",
				"id":     "avg_temp",
				"name":   "Average Temperature",
				"state":  "{{ (states('sensor.temp1') | float + states('sensor.temp2') | float) / 2 }}",
			},
			wantError:    false,
			wantContains: []string{"sensor.average_temperature", "created"},
		},
		{
			name: "create template_sensor without state",
			args: map[string]any{
				"action": "create",
				"type":   "template_sensor",
				"id":     "no_state",
				"name":   "No State",
			},
			wantError:    true,
			wantContains: []string{"state", "required"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

func TestManageHelper_CreateTemplateBinarySensor(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "create template_binary_sensor successfully",
			args: map[string]any{
				"action": "create",
				"type":   "template_binary_sensor",
				"id":     "is_home",
				"name":   "Is Home",
				"state":  "{{ is_state('person.john', 'home') }}",
			},
			wantError:    false,
			wantContains: []string{"binary_sensor.is_home", "created"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

func TestManageHelper_CreateThreshold(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "create threshold successfully",
			args: map[string]any{
				"action":    "create",
				"type":      "threshold",
				"id":        "temp_high",
				"name":      "Temperature High",
				"entity_id": "sensor.temperature",
				"upper":     float64(25),
			},
			wantError:    false,
			wantContains: []string{"binary_sensor.temperature_high", "created"},
		},
		{
			name: "create threshold without entity_id",
			args: map[string]any{
				"action": "create",
				"type":   "threshold",
				"id":     "no_source",
				"name":   "No Source",
				"upper":  float64(25),
			},
			wantError:    true,
			wantContains: []string{"entity_id", "required"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

func TestManageHelper_CreateDerivative(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "create derivative successfully",
			args: map[string]any{
				"action": "create",
				"type":   "derivative",
				"id":     "power_rate",
				"name":   "Power Rate",
				"source": "sensor.power",
			},
			wantError:    false,
			wantContains: []string{"sensor.power_rate", "created"},
		},
		{
			name: "create derivative without source",
			args: map[string]any{
				"action": "create",
				"type":   "derivative",
				"id":     "no_source",
				"name":   "No Source",
			},
			wantError:    true,
			wantContains: []string{"source", "required"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

func TestManageHelper_CreateIntegral(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "create integral successfully",
			args: map[string]any{
				"action": "create",
				"type":   "integral",
				"id":     "energy_total",
				"name":   "Energy Total",
				"source": "sensor.power",
			},
			wantError:    false,
			wantContains: []string{"sensor.energy_total", "created"},
		},
		{
			name: "create integral with method",
			args: map[string]any{
				"action": "create",
				"type":   "integral",
				"id":     "energy_trap",
				"name":   "Energy Trapezoidal",
				"source": "sensor.power",
				"method": "trapezoidal",
			},
			wantError:    false,
			wantContains: []string{"created"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

// =============================================================================
// manage_helper - ID vs Name Entity Slug Tests
// =============================================================================

func TestHelperCreate_IDControlsEntitySlug(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		args             map[string]any
		setupMock        func(m *UniversalMockClient)
		wantEntityID     string
		wantUpdateCalled bool
		wantUpdateName   string
		wantError        bool
		wantContains     []string
	}{
		{
			name: "WebSocket helper - different id and name - uses id for entity, updates name",
			args: map[string]any{
				"action": "create",
				"type":   "input_boolean",
				"id":     "mcp_test_bug1",
				"name":   "MCP Test Bug 1 Check",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperFn = func(_ context.Context, helper homeassistant.HelperConfig) error {
					// Verify create uses id as name (to control slug)
					if name, ok := helper.Config["name"].(string); !ok || name != "mcp_test_bug1" {
						return fmt.Errorf("expected name=mcp_test_bug1, got %v", helper.Config["name"])
					}
					return nil
				}
				m.UpdateHelperFn = func(_ context.Context, helperID string, config homeassistant.HelperConfig) error {
					// Verify update sets the friendly name
					if helperID != "mcp_test_bug1" {
						return fmt.Errorf("expected helperID=mcp_test_bug1, got %s", helperID)
					}
					if name, ok := config.Config["name"].(string); !ok || name != "MCP Test Bug 1 Check" {
						return fmt.Errorf("expected name=MCP Test Bug 1 Check, got %v", config.Config["name"])
					}
					return nil
				}
			},
			wantEntityID:     "input_boolean.mcp_test_bug1",
			wantUpdateCalled: true,
			wantUpdateName:   "MCP Test Bug 1 Check",
			wantError:        false,
			wantContains:     []string{"input_boolean.mcp_test_bug1", "created"},
		},
		{
			name: "WebSocket helper - id matches slugified name - no update needed",
			args: map[string]any{
				"action": "create",
				"type":   "counter",
				"id":     "test_counter",
				"name":   "Test Counter",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperFn = func(_ context.Context, helper homeassistant.HelperConfig) error {
					// Since slugify(id) == slugify(name), name should be used directly
					if name, ok := helper.Config["name"].(string); !ok || name != "Test Counter" {
						return fmt.Errorf("expected name=Test Counter, got %v", helper.Config["name"])
					}
					return nil
				}
				m.UpdateHelperFn = func(_ context.Context, _ string, _ homeassistant.HelperConfig) error {
					return fmt.Errorf("UpdateHelper should not be called when id matches slugified name")
				}
			},
			wantEntityID:     "counter.test_counter",
			wantUpdateCalled: false,
			wantError:        false,
			wantContains:     []string{"counter.test_counter", "created"},
		},
		{
			name: "Config Entry helper (threshold) - always uses name for entity ID",
			args: map[string]any{
				"action":    "create",
				"type":      "threshold",
				"id":        "temp_high",
				"name":      "Temperature High",
				"entity_id": "sensor.temperature",
				"upper":     float64(25),
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperFn = func(_ context.Context, helper homeassistant.HelperConfig) error {
					// Config Entry helpers use name, not id
					if name, ok := helper.Config["name"].(string); !ok || name != "Temperature High" {
						return fmt.Errorf("expected name=Temperature High, got %v", helper.Config["name"])
					}
					return nil
				}
				m.UpdateHelperFn = func(_ context.Context, _ string, _ homeassistant.HelperConfig) error {
					return fmt.Errorf("UpdateHelper should not be called for config entry helpers")
				}
			},
			wantEntityID:     "binary_sensor.temperature_high",
			wantUpdateCalled: false,
			wantError:        false,
			wantContains:     []string{"binary_sensor.temperature_high", "created"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// Setup mock client
			mockClient := &UniversalMockClient{}
			if tt.setupMock != nil {
				tt.setupMock(mockClient)
			}

			// Execute handler
			h := NewConsolidatedHelperHandlers()
			result, err := h.handleManageHelper(context.Background(), mockClient, tt.args)

			// Check error
			if tt.wantError {
				if err == nil {
					t.Errorf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Errorf("unexpected error: %v", err)
				return
			}

			// Check result contains expected strings
			if result != nil && len(result.Content) > 0 {
				text := result.Content[0].Text
				assertContainsAll(t, text, tt.wantContains)
			}
		})
	}
}

// TestManageHelper_Create_PartialApplyRendersSuccessWithWarning guards a
// *homeassistant.PartialApplyError from CreateHelper: it means the config
// entry already exists on Home Assistant's side. The result must be a
// SUCCESS carrying a WARNING naming the rejected field(s) - not an error
// result, which would read as "nothing happened" and risk a caller
// retrying create and duplicating the helper.
func TestManageHelper_Create_PartialApplyRendersSuccessWithWarning(t *testing.T) {
	t.Parallel()

	client := &UniversalMockClient{
		GetStateFn: func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
			return &homeassistant.Entity{EntityID: entityID, Attributes: map[string]any{"device_class": "temperature"}}, nil
		},
	}
	client.CreateHelperFn = func(context.Context, homeassistant.HelperConfig) error {
		return &homeassistant.PartialApplyError{
			Op:       homeassistant.PartialApplyCreate,
			Platform: "generic_thermostat",
			Fields:   []string{"away_temp"},
		}
	}

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(context.Background(), client, map[string]any{
		"action":                  "create",
		"type":                    "generic_thermostat",
		"id":                      "my_thermostat",
		"name":                    "My Thermostat",
		"heater_entity_id":        "switch.heater",
		"target_sensor_entity_id": "sensor.temp",
		"away_temp":               float64(16),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected a success result carrying a warning, got an error result: %s", result.Content[0].Text)
	}

	text := result.Content[0].Text
	if !strings.Contains(text, "created successfully") {
		t.Errorf("success message = %q, want it to still say the helper was created", text)
	}
	if !strings.Contains(text, "WARNING") {
		t.Errorf("success message = %q, want a WARNING block", text)
	}
	if !strings.Contains(text, "away_temp") {
		t.Errorf("success message = %q, want it to name the unaccepted field away_temp", text)
	}
	if !strings.Contains(text, "do not retry create") {
		t.Errorf("success message = %q, want it to warn against retrying create", text)
	}
}

// TestRenderPartialApplyWarning_CreateNamesConfigFlowAndPlatform pins the
// Op-based wording branch in renderPartialApplyWarning: PartialApplyCreate
// must produce the "config flow"/platform-naming wording, never the
// update-side "options flow" wording (which would silently drop the
// platform name a create-side warning needs).
func TestRenderPartialApplyWarning_CreateNamesConfigFlowAndPlatform(t *testing.T) {
	t.Parallel()

	partial := &homeassistant.PartialApplyError{
		Op:       homeassistant.PartialApplyCreate,
		Platform: "generic_thermostat",
		Fields:   []string{"away_temp"},
	}
	msg := renderPartialApplyWarning(partial)

	if !strings.Contains(msg, "generic_thermostat config flow") {
		t.Errorf("renderPartialApplyWarning(create) = %q, want it to name the config flow and platform", msg)
	}
	if strings.Contains(msg, "options flow") {
		t.Errorf("renderPartialApplyWarning(create) = %q, must not use the update-side wording", msg)
	}
}

// =============================================================================
// Helper ID Slugification Tests
// =============================================================================

func TestSlugifyName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "simple lowercase",
			input:    "test",
			expected: "test",
		},
		{
			name:     "uppercase to lowercase",
			input:    "TEST",
			expected: "test",
		},
		{
			name:     "spaces to underscores",
			input:    "MCP Test Boolean",
			expected: "mcp_test_boolean",
		},
		{
			name:     "special characters removed",
			input:    "Test! @Helper# $%",
			expected: "test_helper",
		},
		{
			name:     "multiple spaces collapsed",
			input:    "test   spaces",
			expected: "test_spaces",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := slugifyName(tt.input)
			if got != tt.expected {
				t.Errorf("slugifyName(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestHelperCreate_SuccessMessageUsesSlugifiedName(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "counter with name that needs slugification - entity ID from id",
			args: map[string]any{
				"action": "create",
				"type":   "counter",
				"id":     "mcp_test_bool",
				"name":   "MCP Test Boolean",
			},
			wantContains: []string{"counter.mcp_test_bool"},
		},
		{
			name: "boolean with special characters in name - entity ID from id",
			args: map[string]any{
				"action": "create",
				"type":   "input_boolean",
				"id":     "test_bool",
				"name":   "Test! Boolean@",
			},
			wantContains: []string{"input_boolean.test_bool"},
		},
		{
			name: "text with spaces in name - entity ID from id",
			args: map[string]any{
				"action": "create",
				"type":   "input_text",
				"id":     "text_id",
				"name":   "My   Test   Text",
			},
			wantContains: []string{"input_text.text_id"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

// TestHelperCreate_FullConfigOnRename verifies that when a WebSocket helper's id
// differs from the slugified name (triggering the create-then-update path), the
// internal update call forwards ALL type-specific required fields — not just the
// display name. Regression test covering input_number and input_datetime.
func TestHelperCreate_FullConfigOnRename(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		args          map[string]any
		requiredField string // field that MUST appear in the UpdateHelper payload
	}{
		{
			name: "input_number rename forwards min and max",
			args: map[string]any{
				"action": "create",
				"type":   "input_number",
				"id":     "num_ev_start",
				"name":   "EV Session Energy Start",
				"min":    float64(0),
				"max":    float64(9999),
				"step":   float64(0.001),
			},
			requiredField: "min",
		},
		{
			name: "input_datetime rename forwards has_date and has_time",
			args: map[string]any{
				"action":   "create",
				"type":     "input_datetime",
				"id":       "dt_ev_start",
				"name":     "EV Session Start Datetime",
				"has_date": true,
				"has_time": true,
			},
			requiredField: "has_date",
		},
		{
			name: "input_select rename forwards options",
			args: map[string]any{
				"action":  "create",
				"type":    "input_select",
				"id":      "sel_ev_vehicle",
				"name":    "EV Session Vehicle Type",
				"options": []any{"Ioniq 6", "Twingo", "Unbekannt"},
			},
			requiredField: "options",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var updatePayload map[string]any
			m := &UniversalMockClient{}
			m.CreateHelperFn = func(_ context.Context, _ homeassistant.HelperConfig) error {
				return nil
			}
			m.UpdateHelperFn = func(_ context.Context, _ string, config homeassistant.HelperConfig) error {
				updatePayload = config.Config
				return nil
			}

			h := NewConsolidatedHelperHandlers()
			result, err := h.handleManageHelper(context.Background(), m, tt.args)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if result != nil && result.IsError {
				text := ""
				if len(result.Content) > 0 {
					text = result.Content[0].Text
				}
				t.Fatalf("handler returned error result: %s", text)
			}

			if updatePayload == nil {
				t.Fatal("UpdateHelper was not called; expected create-then-update path to fire (id != slugified name)")
			}
			if _, ok := updatePayload[tt.requiredField]; !ok {
				t.Errorf("UpdateHelper payload missing required field %q; got keys: %v", tt.requiredField, helperPayloadKeys(updatePayload))
			}
			if name, ok := updatePayload["name"].(string); !ok || name != tt.args["name"].(string) {
				t.Errorf("UpdateHelper payload has wrong name: want %q, got %v", tt.args["name"], updatePayload["name"])
			}
		})
	}
}

// helperPayloadKeys returns the keys of a config map for diagnostic messages.
func helperPayloadKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
