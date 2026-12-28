// Package handlers provides MCP tool handlers for Home Assistant operations.
package handlers

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

func TestNewAutomationHandlers(t *testing.T) {
	t.Parallel()

	h := NewAutomationHandlers()
	if h == nil {
		t.Fatal("NewAutomationHandlers() returned nil")
	}
}

func TestAutomationHandlersRegisterTools(t *testing.T) {
	t.Parallel()

	h := NewAutomationHandlers()
	registry := mcp.NewRegistry()

	h.RegisterTools(registry)

	tools := registry.ListTools()
	const expectedToolCount = 1 // manage_automation only
	if len(tools) != expectedToolCount {
		t.Errorf("RegisterTools() registered %d tools, want %d", len(tools), expectedToolCount)
	}

	if tools[0].Name != "manage_automation" {
		t.Errorf("Expected tool name 'manage_automation', got %q", tools[0].Name)
	}
}

func TestManageAutomationTool_Schema(t *testing.T) {
	t.Parallel()

	h := &AutomationHandlers{}
	tool := h.manageAutomationTool()

	if tool.Name != "manage_automation" {
		t.Errorf("Expected tool name 'manage_automation', got %q", tool.Name)
	}
	if tool.Description == "" {
		t.Error("Expected non-empty description")
	}
	if tool.InputSchema.Type != testSchemaTypeObject {
		t.Errorf("Expected input schema type %q, got %q", testSchemaTypeObject, tool.InputSchema.Type)
	}

	// Check expected properties exist
	expectedProps := []string{"action", "automation_id", "alias", "trigger", "condition", "automation_action", "mode", "max", "variables", "enabled", "state", "verbose", "limit", "cursor", "format"}
	for _, prop := range expectedProps {
		if _, ok := tool.InputSchema.Properties[prop]; !ok {
			t.Errorf("Expected property %q in input schema", prop)
		}
	}

	// action is required
	if len(tool.InputSchema.Required) != 1 || tool.InputSchema.Required[0] != "action" {
		t.Error("Expected 'action' to be the only required field")
	}
}

func TestParseVariablesArg(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		args        map[string]any
		wantVars    map[string]any
		wantPresent bool
		wantErr     bool
	}{
		{name: "absent", args: map[string]any{}},
		{name: "nil removes", args: map[string]any{"variables": nil}, wantPresent: true},
		{name: "empty object removes", args: map[string]any{"variables": map[string]any{}}, wantPresent: true},
		{
			name:        "non-empty object",
			args:        map[string]any{"variables": map[string]any{"a": "1"}},
			wantVars:    map[string]any{"a": "1"},
			wantPresent: true,
		},
		{name: "string is an error", args: map[string]any{"variables": "x"}, wantErr: true},
		{name: "array is an error", args: map[string]any{"variables": []any{}}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			vars, present, err := parseVariablesArg(tt.args)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseVariablesArg() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil {
				if err.Error() != "variables must be an object (use {} or null to remove the block)" {
					t.Errorf("unexpected error text %q", err.Error())
				}
				return
			}
			if present != tt.wantPresent {
				t.Errorf("present = %v, want %v", present, tt.wantPresent)
			}
			if diff := cmp.Diff(tt.wantVars, vars); diff != "" {
				t.Errorf("vars mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestManageAutomation_Toggle(t *testing.T) {
	t.Parallel()

	known := func() []homeassistant.Automation {
		return []homeassistant.Automation{{EntityID: "automation.test", ConfigID: "test"}}
	}

	tests := []struct {
		name         string
		args         map[string]any
		client       *mockAutomationClient
		wantError    bool
		wantContains []string
		wantToggleID string // "" = ToggleAutomation must not be called
	}{
		{
			name:         "success - enable",
			args:         map[string]any{"action": "toggle", "automation_id": "test", "enabled": true},
			client:       &mockAutomationClient{automations: known()},
			wantContains: []string{"enabled successfully"},
			wantToggleID: "automation.test",
		},
		{
			name:         "success - enable via entity_id alias",
			args:         map[string]any{"action": "toggle", "entity_id": "automation.test", "enabled": true},
			client:       &mockAutomationClient{automations: known()},
			wantContains: []string{"enabled successfully"},
			wantToggleID: "automation.test",
		},
		{
			name:         "success - disable",
			args:         map[string]any{"action": "toggle", "automation_id": "test", "enabled": false},
			client:       &mockAutomationClient{automations: known()},
			wantContains: []string{"disabled successfully"},
			wantToggleID: "automation.test",
		},
		{
			name: "success - config id with differing slug",
			args: map[string]any{"action": "toggle", "automation_id": "x_wake_0630", "enabled": false},
			client: &mockAutomationClient{automations: []homeassistant.Automation{
				{EntityID: "automation.x_wake_06_30", ConfigID: "x_wake_0630"},
			}},
			wantContains: []string{"automation.x_wake_06_30", "disabled successfully"},
			wantToggleID: "automation.x_wake_06_30",
		},
		{
			name:         "error - unknown automation",
			args:         map[string]any{"action": "toggle", "automation_id": "nope", "enabled": true},
			client:       &mockAutomationClient{automations: known()},
			wantError:    true,
			wantContains: []string{"automation not found"},
		},
		{
			name: "error - alias only gives hint",
			args: map[string]any{"action": "toggle", "automation_id": "X wake 06:30", "enabled": true},
			client: &mockAutomationClient{automations: []homeassistant.Automation{
				{EntityID: "automation.x_wake_06_30", FriendlyName: "X wake 06:30"},
			}},
			wantError:    true,
			wantContains: []string{"did you mean automation.x_wake_06_30"},
		},
		{
			name:         "error - list failure",
			args:         map[string]any{"action": "toggle", "automation_id": "test", "enabled": true},
			client:       &mockAutomationClient{automationsErr: errors.New("ws down")},
			wantError:    true,
			wantContains: []string{"ws down"},
		},
		{
			name:         "error - missing automation_id",
			args:         map[string]any{"action": "toggle", "enabled": true},
			client:       &mockAutomationClient{},
			wantError:    true,
			wantContains: []string{"automation_id is required"},
		},
		{
			// Argument errors come before any Home Assistant call: the failing list proves none is made.
			name:         "error - missing enabled",
			args:         map[string]any{"action": "toggle", "automation_id": "test"},
			client:       &mockAutomationClient{automationsErr: errors.New("list must not be called")},
			wantError:    true,
			wantContains: []string{"enabled is required"},
		},
		{
			name:         "error - client error",
			args:         map[string]any{"action": "toggle", "automation_id": "test", "enabled": true},
			client:       &mockAutomationClient{automations: known(), toggleErr: errors.New("failed")},
			wantError:    true,
			wantContains: []string{"Error toggling automation"},
			wantToggleID: "automation.test",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := &AutomationHandlers{}
			result, err := h.handleManageAutomation(context.Background(), tt.client, tt.args)
			if err != nil {
				t.Fatalf("handleManageAutomation() unexpected error = %v", err)
			}

			if result.IsError != tt.wantError {
				t.Errorf("IsError = %v, want %v", result.IsError, tt.wantError)
			}

			content := result.Content[0].Text
			for _, want := range tt.wantContains {
				if !strings.Contains(content, want) {
					t.Errorf("Expected content to contain %q, got %q", want, content)
				}
			}
			if tt.client.lastToggleID != tt.wantToggleID {
				t.Errorf("ToggleAutomation called with %q, want %q", tt.client.lastToggleID, tt.wantToggleID)
			}
		})
	}
}

func TestManageAutomation_InvalidAction(t *testing.T) {
	t.Parallel()

	h := &AutomationHandlers{}
	client := &mockAutomationClient{}

	// Test missing action
	result, err := h.handleManageAutomation(context.Background(), client, map[string]any{})
	if err != nil {
		t.Fatalf("handleManageAutomation() returned error: %v", err)
	}
	if !result.IsError {
		t.Error("Expected error for missing action")
	}
	if !strings.Contains(result.Content[0].Text, "action is required") {
		t.Errorf("Expected 'action is required' error, got: %s", result.Content[0].Text)
	}

	// Test invalid action
	result, err = h.handleManageAutomation(context.Background(), client, map[string]any{"action": "invalid"})
	if err != nil {
		t.Fatalf("handleManageAutomation() returned error: %v", err)
	}
	if !result.IsError {
		t.Error("Expected error for invalid action")
	}
	if !strings.Contains(result.Content[0].Text, "invalid action") {
		t.Errorf("Expected 'invalid action' error, got: %s", result.Content[0].Text)
	}
}

// Test helper functions

func TestGetString(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, key, expected string
		args                map[string]any
	}{
		{"existing string key", "key", "value", map[string]any{"key": "value"}},
		{"non-existing key", "key", "", map[string]any{"other": "value"}},
		{"non-string value", "key", "", map[string]any{"key": 123}},
		{"nil map", "key", "", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := getString(tt.args, tt.key); got != tt.expected {
				t.Errorf("getString() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestGetSlice(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		args      map[string]any
		key       string
		expectNil bool
		expectLen int
	}{
		{"existing slice", map[string]any{"key": []any{"a", "b"}}, "key", false, 2},
		{"non-existing key", map[string]any{"other": []any{"a"}}, "key", true, 0},
		{"non-slice value", map[string]any{"key": "string"}, "key", true, 0},
		{"nil map", nil, "key", true, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result := getSlice(tt.args, tt.key)
			if tt.expectNil && result != nil {
				t.Errorf("getSlice() = %v, want nil", result)
			}
			if !tt.expectNil && (result == nil || len(result) != tt.expectLen) {
				t.Errorf("getSlice() len = %d, want %d", len(result), tt.expectLen)
			}
		})
	}
}

// TestSafeDeref tests the safeDeref helper function.
func TestSafeDeref(t *testing.T) {
	t.Parallel()

	t.Run("nil pointer returns empty string", func(t *testing.T) {
		t.Parallel()
		if got := safeDeref(nil); got != "" {
			t.Errorf("safeDeref(nil) = %q, want %q", got, "")
		}
	})

	t.Run("non-nil pointer returns value", func(t *testing.T) {
		t.Parallel()
		s := "hello"
		if got := safeDeref(&s); got != "hello" {
			t.Errorf("safeDeref(&s) = %q, want %q", got, "hello")
		}
	})
}

func TestEnrichAutomationError(t *testing.T) {
	tests := []struct {
		name           string
		msg            string
		err            error
		wantContain    string
		wantNotContain string
		wantExact      string
	}{
		{
			name:      "non-API error unchanged",
			msg:       "Error creating automation: connection refused",
			err:       errors.New("connection refused"),
			wantExact: "Error creating automation: connection refused",
		},
		{
			name:      "API error with non-400 status unchanged",
			msg:       "Error creating automation: server error",
			err:       &homeassistant.APIError{StatusCode: 500, Message: "internal server error"},
			wantExact: "Error creating automation: server error",
		},
		{
			// data['which'] now matches the specific rule (before the generic "extra keys" rule).
			name: "extra keys not allowed triggers hint",
			msg:  "error saving patched automation: Home Assistant API error (status 400): invalid automation config: {\"message\":\"Message malformed: extra keys not allowed @ data['which']\"}",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid automation config: {\"message\":\"Message malformed: extra keys not allowed @ data['which']\"}",
			},
			wantContain: "'which' is not a valid key for the sun condition",
		},
		{
			name: "required key not provided triggers hint",
			msg:  "Error creating automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid automation config: {\"message\":\"required key not provided @ data['trigger']\"}",
			},
			wantContain: "required field is missing",
		},
		{
			name: "expected a list triggers hint",
			msg:  "Error creating automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid automation config: {\"message\":\"expected a list for trigger\"}",
			},
			wantContain: "must be an array",
		},
		{
			name: "unable to find action triggers hint",
			msg:  "Error creating automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid automation config: {\"message\":\"Unable to find action light.trun_on\"}",
			},
			wantContain: "domain.service",
		},
		{
			// Real-world HA error message: TemplateSyntaxError must match the specific
			// rule (before the generic "invalid template" rule), even though the body contains
			// both substrings.
			name: "template syntax error triggers specific split-expression hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid automation config: {\"message\":\"Message malformed: invalid template (TemplateSyntaxError: unexpected '}') for dictionary value @ data['conditions'][1]['value_template']\"}",
			},
			wantContain: "{% set %}",
		},
		{
			name: "invalid template triggers generic hint",
			msg:  "Error updating automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid automation config: {\"message\":\"invalid template\"}",
			},
			wantContain:    "Jinja2",
			wantNotContain: "{% set %}",
		},
		{
			// Must win over the generic "extra keys not allowed" hint even if a message carries both.
			name: "not a valid option at options triggers trigger-shape hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid automation config: {\"message\":\"Message malformed: not a valid option at 'options'\"}",
			},
			wantContain:    "flat keys",
			wantNotContain: "unrecognized key",
		},
		{
			name: "not a valid option at target triggers trigger-shape hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid automation config: {\"message\":\"Message malformed: not a valid option at 'target'\"}",
			},
			wantContain:    "flat keys",
			wantNotContain: "unrecognized key",
		},
		{
			name: "options hint wins when the body also says extra keys not allowed",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid automation config: {\"message\":\"Message malformed: extra keys not allowed @ data['triggers'][0]; not a valid option at 'options'\"}",
			},
			wantContain:    "flat keys",
			wantNotContain: "unrecognized key",
		},
		{
			name: "HA 2026.12 options path triggers trigger-shape hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: not a valid option at 'triggers[1].options'","errors":[{"message":"not a valid option","path":["triggers",1,"options"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "flat keys",
			wantNotContain: "unrecognized key",
		},
		{
			name: "HA 2026.12 target path wins over the secondary required key error",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: not a valid option at 'triggers[1].target'","errors":[{"message":"not a valid option","path":["triggers",1,"target"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}},{"message":"required key not provided","path":["triggers",1,"entity_id"],"code":"required","translation_key":"required","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "flat keys",
			wantNotContain: "required field is missing",
		},
		{
			name: "HA 2026.12 singular trigger key triggers trigger-shape hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: not a valid option at 'trigger[0].options'","errors":[{"message":"not a valid option","path":["trigger",0,"options"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "flat keys",
			wantNotContain: "unrecognized key",
		},
		{
			name: "HA 2026.12 did-you-mean suffix keeps trigger-shape hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: not a valid option, did you mean 'option'? at 'triggers[0].options'"}`,
			},
			wantContain:    "flat keys",
			wantNotContain: "unrecognized key",
		},
		{
			name: "HA 2026.12 invalid target in an action gets the generic hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: not a valid option at 'actions[0].target'","errors":[{"message":"not a valid option","path":["actions",0,"target"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "unrecognized key",
			wantNotContain: "flat keys",
		},
		{
			name: "HA 2026.12 options nested deeper in a trigger gets the generic hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: not a valid option at 'triggers[0].for.options'","errors":[{"message":"not a valid option","path":["triggers",0,"for","options"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "unrecognized key",
			wantNotContain: "flat keys",
		},
		{
			name: "HA 2026.12 which key triggers sun condition hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: not a valid option at 'conditions[0].which'","errors":[{"message":"not a valid option","path":["conditions",0,"which"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "'which' is not a valid key for the sun condition",
			wantNotContain: "unrecognized key",
		},
		{
			name: "HA 2026.12 secondary unknown key does not override the primary error",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: required key not provided at 'triggers[0].entity_id'","errors":[{"message":"required key not provided","path":["triggers",0,"entity_id"],"code":"required","translation_key":"required","translation_domain":null,"translation_placeholders":{}},{"message":"not a valid option","path":["triggers",0,"foo"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "required field is missing",
			wantNotContain: "unrecognized key",
		},
		{
			name: "HA 2026.12 template primary error wins over a secondary required key error",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: invalid template (TemplateSyntaxError: unexpected '}') at 'conditions[0].value_template'","errors":[{"message":"invalid template (TemplateSyntaxError: unexpected '}')","path":["conditions",0,"value_template"],"code":null},{"message":"required key not provided","path":["triggers",0,"entity_id"],"code":"required","translation_key":"required","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "{% set %}",
			wantNotContain: "required field is missing",
		},
		{
			name: "HA 2026.12 expected a list primary error wins over a secondary required key error",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: expected a list at 'actions'","errors":[{"message":"expected a list","path":["actions"],"code":null},{"message":"required key not provided","path":["triggers",0,"entity_id"],"code":"required","translation_key":"required","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "must be an array",
			wantNotContain: "required field is missing",
		},
		{
			name: "truncated JSON body falls back to the whole text",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: required key not provided at 'triggers[0].entity_id'","errors":[{"mess`,
			},
			wantContain:    "required field is missing",
			wantNotContain: "unrecognized key",
		},
		{
			name: "HA 2026.12 options in wait_for_trigger triggers trigger-shape hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: not a valid option at 'actions[0].wait_for_trigger[0].options'","errors":[{"message":"not a valid option","path":["actions",0,"wait_for_trigger",0,"options"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "flat keys",
			wantNotContain: "unrecognized key",
		},
		{
			name: "HA 2026.12 target in a nested wait_for_trigger without index triggers trigger-shape hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: not a valid option at 'actions[0].then[1].wait_for_trigger.target'","errors":[{"message":"not a valid option","path":["actions",0,"then",1,"wait_for_trigger","target"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "flat keys",
			wantNotContain: "unrecognized key",
		},
		{
			name: "HA 2026.12 options nested deeper in wait_for_trigger gets the generic hint",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `invalid automation config: {"message":"Message malformed: not a valid option at 'actions[0].wait_for_trigger[0].for.options'","errors":[{"message":"not a valid option","path":["actions",0,"wait_for_trigger",0,"for","options"],"code":"extra_keys_not_allowed","translation_key":"not_a_valid_option","translation_domain":null,"translation_placeholders":{}}]}`,
			},
			wantContain:    "unrecognized key",
			wantNotContain: "flat keys",
		},
		{
			name: "non-400 with the same text unchanged",
			msg:  "error saving patched automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 500,
				Message:    "invalid automation config: {\"message\":\"Message malformed: not a valid option at 'options'\"}",
			},
			wantExact: "error saving patched automation: HA error",
		},
		{
			name: "unrecognized 400 error unchanged",
			msg:  "Error creating automation: HA error",
			err: &homeassistant.APIError{
				StatusCode: 400,
				Message:    "invalid automation config: {\"message\":\"some unknown error\"}",
			},
			wantExact: "Error creating automation: HA error",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := enrichAutomationError(tt.msg, tt.err)

			if tt.wantExact != "" {
				if result != tt.wantExact {
					t.Errorf("expected exact %q, got %q", tt.wantExact, result)
				}
			}
			if tt.wantContain != "" {
				if !strings.Contains(result, tt.wantContain) {
					t.Errorf("expected result to contain %q, got %q", tt.wantContain, result)
				}
			}
			if tt.wantNotContain != "" {
				if strings.Contains(result, tt.wantNotContain) {
					t.Errorf("expected result to NOT contain %q, got %q", tt.wantNotContain, result)
				}
			}
		})
	}
}

func TestManageAutomation_Schema(t *testing.T) {
	h := &AutomationHandlers{}
	result, err := h.handleManageAutomation(context.Background(), nil, map[string]any{"action": "schema"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	text := result.Content[0].Text
	for _, want := range []string{"triggers", "conditions", "actions", "notes", "state", "numeric_state", "time", "sun", "template"} {
		if !strings.Contains(text, want) {
			t.Errorf("schema missing expected field/type %q", want)
		}
	}
	for _, want := range []string{"Legacy trigger types", "Purpose-specific triggers", "power.crossed_threshold", "NOT accept target or options"} {
		if !strings.Contains(text, want) {
			t.Errorf("schema missing trigger-shape guidance %q", want)
		}
	}
}

func TestManageAutomationTool_DescriptionDocumentsTriggerShapes(t *testing.T) {
	t.Parallel()

	h := &AutomationHandlers{}
	tool := h.manageAutomationTool()

	for _, want := range []string{"Trigger shape:", "power.crossed_threshold", "target/options"} {
		if !strings.Contains(tool.Description, want) {
			t.Errorf("tool description missing %q", want)
		}
	}
}
