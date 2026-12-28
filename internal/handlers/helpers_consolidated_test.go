// Package handlers provides MCP tool handlers for Home Assistant operations.
package handlers

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// =============================================================================
// Tool Schema Tests
// =============================================================================

func TestConsolidatedHelperHandlers_ManageHelperToolSchema(t *testing.T) {
	t.Parallel()

	h := NewConsolidatedHelperHandlers()
	tool := h.manageHelperTool()

	if tool.Name != "manage_helper" {
		t.Errorf("tool.Name = %q, want %q", tool.Name, "manage_helper")
	}

	if tool.Description == "" {
		t.Error("tool.Description should not be empty")
	}

	if tool.InputSchema.Type != testSchemaTypeObject {
		t.Errorf("InputSchema.Type = %q, want %q", tool.InputSchema.Type, testSchemaTypeObject)
	}

	// Check required parameters
	requiredMap := make(map[string]bool)
	for _, req := range tool.InputSchema.Required {
		requiredMap[req] = true
	}

	if !requiredMap["action"] {
		t.Error("action should be in required parameters")
	}

	// Check properties exist
	requiredProps := []string{"action", "type", "entity_id", "id", "name"}
	for _, prop := range requiredProps {
		if _, ok := tool.InputSchema.Properties[prop]; !ok {
			t.Errorf("Property %q missing from schema.Properties", prop)
		}
	}
}

func TestConsolidatedHelperHandlers_HelperActionToolSchema(t *testing.T) {
	t.Parallel()

	h := NewConsolidatedHelperHandlers()
	tool := h.helperActionTool()

	if tool.Name != "helper_action" {
		t.Errorf("tool.Name = %q, want %q", tool.Name, "helper_action")
	}

	if tool.Description == "" {
		t.Error("tool.Description should not be empty")
	}

	if tool.InputSchema.Type != testSchemaTypeObject {
		t.Errorf("InputSchema.Type = %q, want %q", tool.InputSchema.Type, testSchemaTypeObject)
	}

	// Check required parameters
	requiredMap := make(map[string]bool)
	for _, req := range tool.InputSchema.Required {
		requiredMap[req] = true
	}

	if !requiredMap["entity_id"] {
		t.Error("entity_id should be in required parameters")
	}
	if !requiredMap["action"] {
		t.Error("action should be in required parameters")
	}
}

// =============================================================================
// manage_helper - Validation Tests
// =============================================================================

func TestManageHelper_ValidationErrors(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name:         "missing action",
			args:         map[string]any{},
			wantError:    true,
			wantContains: []string{"action", "required"},
		},
		{
			name: "invalid action",
			args: map[string]any{
				"action": "invalid_action",
			},
			wantError:    true,
			wantContains: []string{"action"},
		},
		{
			name: "create without type",
			args: map[string]any{
				"action": "create",
				"id":     "test",
				"name":   "Test",
			},
			wantError:    true,
			wantContains: []string{"type", "required"},
		},
		{
			name: "create with invalid type",
			args: map[string]any{
				"action": "create",
				"type":   "invalid_type",
				"id":     "test",
				"name":   "Test",
			},
			wantError:    true,
			wantContains: []string{"type"},
		},
		{
			name: "create without id",
			args: map[string]any{
				"action": "create",
				"type":   "counter",
				"name":   "Test Counter",
			},
			wantError:    true,
			wantContains: []string{"id", "required"},
		},
		{
			name: "create without name",
			args: map[string]any{
				"action": "create",
				"type":   "counter",
				"id":     "test",
			},
			wantError:    true,
			wantContains: []string{"name", "required"},
		},
		{
			name: "delete without entity_id",
			args: map[string]any{
				"action": "delete",
			},
			wantError:    true,
			wantContains: []string{"entity_id", "required"},
		},
		{
			name: "get_details without entity_id",
			args: map[string]any{
				"action": "get_details",
			},
			wantError:    true,
			wantContains: []string{"entity_id", "required"},
		},
		{
			name: "create input_select with missing options",
			args: map[string]any{
				"action": "create",
				"type":   "input_select",
				"id":     "test",
				"name":   "Test Select",
			},
			wantError:    true,
			wantContains: []string{"options", "required", "array"},
		},
		{
			name: "create input_select with empty options",
			args: map[string]any{
				"action":  "create",
				"type":    "input_select",
				"id":      "test",
				"name":    "Test Select",
				"options": []any{},
			},
			wantError:    true,
			wantContains: []string{"options", "non-empty"},
		},
		{
			name: "create group with missing entities",
			args: map[string]any{
				"action": "create",
				"type":   "group",
				"id":     "test",
				"name":   "Test Group",
			},
			wantError:    true,
			wantContains: []string{"entities", "required", "array"},
		},
		{
			name: "create group with empty entities",
			args: map[string]any{
				"action":   "create",
				"type":     "group",
				"id":       "test",
				"name":     "Test Group",
				"entities": []any{},
			},
			wantError:    true,
			wantContains: []string{"entities", "non-empty"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

// =============================================================================
// manage_helper - Delete Tests
// =============================================================================

func TestManageHelper_Delete(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "delete counter successfully",
			args: map[string]any{
				"action":    "delete",
				"entity_id": "counter.test_counter",
			},
			wantError:    false,
			wantContains: []string{"deleted"},
		},
		{
			name: "delete timer successfully",
			args: map[string]any{
				"action":    "delete",
				"entity_id": "timer.test_timer",
			},
			wantError:    false,
			wantContains: []string{"deleted"},
		},
		{
			name: "delete template sensor",
			args: map[string]any{
				"action":    "delete",
				"entity_id": "sensor.my_template",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetEntityRegistryFn = helperRegistryFn("sensor.my_template", platformTemplate)
			},
			wantError:    false,
			wantContains: []string{"deleted"},
		},
		{
			name: "delete with invalid entity_id format",
			args: map[string]any{
				"action":    "delete",
				"entity_id": "invalid",
			},
			wantError:    true,
			wantContains: []string{"entity_id"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

// =============================================================================
// manage_helper - List Tests
// =============================================================================

func TestManageHelper_List(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "list helpers with natural format (default)",
			args: map[string]any{
				"action": "list",
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListHelpersFn = func(_ context.Context) ([]homeassistant.Entity, error) {
					return []homeassistant.Entity{
						{EntityID: "counter.visitors", State: "42", Attributes: map[string]any{"friendly_name": "Visitor Counter"}},
						{EntityID: "input_boolean.vacation", State: "off", Attributes: map[string]any{"friendly_name": "Vacation Mode"}},
						{EntityID: "timer.pomodoro", State: "idle", Attributes: map[string]any{"friendly_name": "Pomodoro Timer"}},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"3 helpers", "Counters", "Input Booleans", "Timers"},
		},
		{
			name: "list helpers with json format",
			args: map[string]any{
				"action": "list",
				"format": "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListHelpersFn = func(_ context.Context) ([]homeassistant.Entity, error) {
					return []homeassistant.Entity{
						{EntityID: "counter.visitors", State: "42", Attributes: map[string]any{"friendly_name": "Visitor Counter"}},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"counter.visitors", "entity_id", "state"},
		},
		{
			name: "list helpers empty",
			args: map[string]any{
				"action": "list",
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListHelpersFn = func(_ context.Context) ([]homeassistant.Entity, error) {
					return []homeassistant.Entity{}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"No helpers found"},
		},
		{
			name: "list helpers with verbose",
			args: map[string]any{
				"action":  "list",
				"verbose": true,
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListHelpersFn = func(_ context.Context) ([]homeassistant.Entity, error) {
					return []homeassistant.Entity{
						{EntityID: "counter.visitors", State: "42", Attributes: map[string]any{
							"friendly_name": "Visitor Counter",
							"minimum":       float64(0),
							"maximum":       float64(100),
						}},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Counters", "Visitor Counter"},
		},
		{
			name: "list helpers error",
			args: map[string]any{
				"action": "list",
			},
			setupMock: func(m *UniversalMockClient) {
				m.ListHelpersFn = func(_ context.Context) ([]homeassistant.Entity, error) {
					return nil, fmt.Errorf("connection failed")
				}
			},
			wantError:    true,
			wantContains: []string{"Error", "listing"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

// =============================================================================
// manage_helper - API Error Handling
// =============================================================================

func TestManageHelper_APIErrors(t *testing.T) {
	t.Parallel()

	tests := []handlerTestCase{
		{
			name: "create helper error",
			args: map[string]any{
				"action": "create",
				"type":   "counter",
				"id":     "test",
				"name":   "Test",
			},
			setupMock: func(m *UniversalMockClient) {
				m.CreateHelperFn = func(_ context.Context, _ homeassistant.HelperConfig) error {
					return fmt.Errorf("helper already exists")
				}
			},
			wantError:    true,
			wantContains: []string{"error", "creating"},
		},
		{
			name: "delete helper error",
			args: map[string]any{
				"action":    "delete",
				"entity_id": "counter.test",
			},
			setupMock: func(m *UniversalMockClient) {
				m.DeleteHelperFn = func(_ context.Context, _ string) error {
					return fmt.Errorf("helper not found")
				}
			},
			wantError:    true,
			wantContains: []string{"Error", "deleting"},
		},
	}

	h := NewConsolidatedHelperHandlers()
	runHandlerTestCases(t, tests, h.handleManageHelper)
}

// TestValidateSingleField_DefaultCasePresentWrongTypedValueIsNotMisreportedAsMissing
// guards validateSingleField's default branch (used by every required field
// without a dedicated case, e.g. "filter", "min_max_type", "after_time",
// "heater_entity_id", ...): a value that IS present but isn't a string used
// to be silently coerced to "" via a failed type assertion and then
// reported as "is required" - a lie, since the caller did supply it, and a
// duplicate of the type error argReader.str already gives on the actual
// build*Config call. Presence must be checked independently of type; type
// checking is the builder's job.
func TestValidateSingleField_DefaultCasePresentWrongTypedValueIsNotMisreportedAsMissing(t *testing.T) {
	t.Parallel()

	if err := validateSingleField("filter", "filter", map[string]any{"filter": 5.0}); err != nil {
		t.Errorf(`validateSingleField("filter", present but non-string) = %v, want nil`, err)
	}

	if err := validateSingleField("filter", "filter", map[string]any{}); err == nil {
		t.Error(`validateSingleField("filter", absent) = nil, want an error for a genuinely missing required field`)
	}

	if err := validateSingleField("filter", "filter", map[string]any{"filter": ""}); err == nil {
		t.Error(`validateSingleField("filter", empty string) = nil, want an error - empty string is still "unset" for a required field`)
	}
}

// TestManageHelperTool_DescriptionListsUpdatableFields asserts the tool
// description documents per-type accepted update fields, generated from
// helperTypes, and that the summary line no longer omits "update".
// TestManageHelperTool_DescriptionListsUpdatableFields asserts structural
// properties of the generated per-type field list rather than hardcoding
// its exact contents (a hardcoded expectation would have hidden the W2
// inaccuracies this test replaces - it can't catch a field wrongly listed
// as updatable if the expectation was copy-pasted from the same wrong
// list): every helperTypes entry appears exactly once, no
// updateExcludedFields member ever leaks into a per-type line, and "icon"
// is hoisted out (documented once) rather than repeated 25 times.
func TestManageHelperTool_DescriptionListsUpdatableFields(t *testing.T) {
	t.Parallel()

	h := NewConsolidatedHelperHandlers()
	desc := h.manageHelperTool().Description

	if !strings.Contains(desc, "Manage Home Assistant helpers - list, create, update, delete, or get details.") {
		t.Error("description summary line should mention update")
	}
	if !strings.Contains(desc, "icon is accepted on every type") {
		t.Error("description should document icon once instead of per-type")
	}

	generated := updatableFieldsDescription()
	if !strings.Contains(desc, generated) {
		t.Fatal("description does not embed updatableFieldsDescription()'s current output - tool wiring drifted")
	}

	seen := make(map[string]bool, len(helperTypes))
	for _, line := range strings.Split(strings.TrimPrefix(generated, "\n"), "\n") {
		parts := strings.SplitN(line, ": ", 2)
		if len(parts) != 2 {
			t.Fatalf("malformed generated line: %q", line)
		}
		name := strings.TrimPrefix(parts[0], "  - ")
		if seen[name] {
			t.Errorf("helper type %q listed more than once", name)
		}
		seen[name] = true

		if _, known := helperTypes[name]; !known {
			t.Errorf("generated line references unknown helper type %q", name)
		}

		for _, field := range strings.Split(parts[1], ", ") {
			if field == "icon" {
				t.Errorf("%q: icon should be hoisted out of per-type lines, not repeated", name)
			}
			if isUpdateExcludedField(name, field) {
				t.Errorf("%q: excluded field %q leaked into the generated description", name, field)
			}
		}
	}

	for name := range helperTypes {
		if !seen[name] {
			t.Errorf("helper type %q missing from generated description", name)
		}
	}
}

// =============================================================================
// Registration Tests
// =============================================================================

func TestConsolidatedHelperHandlers_RegisterTools(t *testing.T) {
	t.Parallel()

	h := NewConsolidatedHelperHandlers()
	registry := mcp.NewRegistry()

	h.RegisterTools(registry)

	// Verify manage_helper is registered
	tools := registry.ListTools()
	foundManageHelper := false
	foundHelperAction := false

	for _, tool := range tools {
		if tool.Name == "manage_helper" {
			foundManageHelper = true
		}
		if tool.Name == "helper_action" {
			foundHelperAction = true
		}
	}

	if !foundManageHelper {
		t.Error("manage_helper tool not registered")
	}
	if !foundHelperAction {
		t.Error("helper_action tool not registered")
	}
}
