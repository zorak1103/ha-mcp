package handlers

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

func TestNewScriptHandlers(t *testing.T) {
	t.Parallel()

	h := NewScriptHandlers()
	if h == nil {
		t.Error("NewScriptHandlers() returned nil")
	}
}

func TestScriptHandlers_RegisterTools(t *testing.T) {
	t.Parallel()

	h := NewScriptHandlers()
	registry := mcp.NewRegistry()

	h.RegisterTools(registry)

	tools := registry.ListTools()
	const expectedToolCount = 2 // manage_script + call_service
	if len(tools) != expectedToolCount {
		t.Errorf("RegisterTools() registered %d tools, want %d", len(tools), expectedToolCount)
	}

	expectedTools := map[string]bool{
		"manage_script": false,
		"call_service":  false,
	}

	for _, tool := range tools {
		if _, ok := expectedTools[tool.Name]; ok {
			expectedTools[tool.Name] = true
		}
	}

	for name, found := range expectedTools {
		if !found {
			t.Errorf("Tool %q not registered", name)
		}
	}
}

func TestScriptHandlers_ManageScript_List(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		args           map[string]any
		listScriptsErr error
		listScripts    []homeassistant.Entity
		wantError      bool
		wantContains   string
	}{
		{
			name:        "success empty",
			args:        map[string]any{"action": "list"},
			listScripts: []homeassistant.Entity{},
			wantError:   false,
		},
		{
			name: "success with scripts (json)",
			args: map[string]any{"action": "list", "format": "json"},
			listScripts: []homeassistant.Entity{
				{
					EntityID: "script.morning_routine",
					State:    "off",
					Attributes: map[string]any{
						"friendly_name":  "Morning Routine",
						"last_triggered": "2024-01-15T07:00:00",
					},
				},
				{
					EntityID:   "script.night_mode",
					State:      "off",
					Attributes: map[string]any{"friendly_name": "Night Mode"},
				},
			},
			wantError:    false,
			wantContains: "morning_routine",
		},
		{
			name: "success with scripts (natural)",
			args: map[string]any{"action": "list"},
			listScripts: []homeassistant.Entity{
				{
					EntityID: "script.morning_routine",
					State:    "off",
					Attributes: map[string]any{
						"friendly_name":  "Morning Routine",
						"last_triggered": "2024-01-15T07:00:00",
					},
				},
			},
			wantError:    false,
			wantContains: "Morning Routine",
		},
		{
			name:           "client error",
			args:           map[string]any{"action": "list"},
			listScriptsErr: errors.New("connection failed"),
			wantError:      true,
			wantContains:   "Error listing scripts",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &mockScriptClient{
				listScriptsFn: func(_ context.Context) ([]homeassistant.Entity, error) {
					if tt.listScriptsErr != nil {
						return nil, tt.listScriptsErr
					}
					return tt.listScripts, nil
				},
			}

			h := NewScriptHandlers()
			result, err := h.handleManageScript(context.Background(), client, tt.args)

			if err != nil {
				t.Errorf("handleManageScript() returned error: %v", err)
				return
			}

			if result.IsError != tt.wantError {
				t.Errorf("IsError = %v, want %v", result.IsError, tt.wantError)
			}

			if len(result.Content) == 0 {
				t.Error("Content is empty")
				return
			}

			content := result.Content[0].Text
			if tt.wantContains != "" && !strings.Contains(content, tt.wantContains) {
				t.Errorf("Content = %q, want to contain %q", content, tt.wantContains)
			}
		})
	}
}

func TestScriptHandlers_ManageScript_Execute(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		args           map[string]any
		callServiceErr error
		wantData       map[string]any // service data; nil = CallService must not be reached
		wantError      bool
		wantContains   string
	}{
		{
			name: "success",
			args: map[string]any{
				"action":    "execute",
				"script_id": "morning_routine",
			},
			wantData:     map[string]any{"entity_id": "script.morning_routine"},
			wantError:    false,
			wantContains: "executed successfully",
		},
		{
			name: "success with variables",
			args: map[string]any{
				"action":    "execute",
				"script_id": "morning_routine",
				"variables": map[string]any{
					"brightness": 100,
					"color":      "warm",
				},
			},
			wantData: map[string]any{
				"entity_id": "script.morning_routine",
				"variables": map[string]any{"brightness": 100, "color": "warm"},
			},
			wantError:    false,
			wantContains: "executed successfully",
		},
		{
			name: "variable named entity_id does not replace the target script",
			args: map[string]any{
				"action":    "execute",
				"script_id": "morning_routine",
				"variables": map[string]any{"entity_id": "light.kitchen"},
			},
			wantData: map[string]any{
				"entity_id": "script.morning_routine",
				"variables": map[string]any{"entity_id": "light.kitchen"},
			},
			wantError:    false,
			wantContains: "executed successfully",
		},
		{
			name: "empty variables are left out",
			args: map[string]any{
				"action":    "execute",
				"script_id": "morning_routine",
				"variables": map[string]any{},
			},
			wantData:     map[string]any{"entity_id": "script.morning_routine"},
			wantError:    false,
			wantContains: "executed successfully",
		},
		{
			name: "missing script_id",
			args: map[string]any{
				"action": "execute",
			},
			wantError:    true,
			wantContains: "script_id is required",
		},
		{
			name: "empty script_id",
			args: map[string]any{
				"action":    "execute",
				"script_id": "",
			},
			wantError:    true,
			wantContains: "script_id is required",
		},
		{
			name: "client error",
			args: map[string]any{
				"action":    "execute",
				"script_id": "morning_routine",
			},
			callServiceErr: errors.New("execution failed"),
			wantData:       map[string]any{"entity_id": "script.morning_routine"},
			wantError:      true,
			wantContains:   "Error executing script",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var gotData map[string]any
			client := &mockScriptClient{
				callServiceFn: func(_ context.Context, domain, service string, data map[string]any) ([]homeassistant.Entity, error) {
					gotData = data
					if domain != "script" {
						t.Errorf("wrong domain: %s", domain)
					}
					if service != "turn_on" {
						t.Errorf("wrong service: %s", service)
					}
					return nil, tt.callServiceErr
				},
			}

			h := NewScriptHandlers()
			result, err := h.handleManageScript(context.Background(), client, tt.args)

			if err != nil {
				t.Errorf("handleManageScript() returned error: %v", err)
				return
			}

			if !reflect.DeepEqual(gotData, tt.wantData) {
				t.Errorf("CallService data = %v, want %v", gotData, tt.wantData)
			}

			if result.IsError != tt.wantError {
				t.Errorf("IsError = %v, want %v", result.IsError, tt.wantError)
			}

			if len(result.Content) == 0 {
				t.Error("Content is empty")
				return
			}

			content := result.Content[0].Text
			if tt.wantContains != "" && !strings.Contains(content, tt.wantContains) {
				t.Errorf("Content = %q, want to contain %q", content, tt.wantContains)
			}
		})
	}
}

func TestScriptHandlers_ManageScript_InvalidAction(t *testing.T) {
	t.Parallel()

	h := NewScriptHandlers()
	client := &mockScriptClient{}

	// Test missing action
	result, err := h.handleManageScript(context.Background(), client, map[string]any{})
	if err != nil {
		t.Errorf("handleManageScript() returned error: %v", err)
		return
	}
	if !result.IsError {
		t.Error("Expected error for missing action")
	}
	if !strings.Contains(result.Content[0].Text, "action is required") {
		t.Errorf("Expected 'action is required' error, got: %s", result.Content[0].Text)
	}

	// Test invalid action
	result, err = h.handleManageScript(context.Background(), client, map[string]any{"action": "invalid"})
	if err != nil {
		t.Errorf("handleManageScript() returned error: %v", err)
		return
	}
	if !result.IsError {
		t.Error("Expected error for invalid action")
	}
	if !strings.Contains(result.Content[0].Text, "invalid action") {
		t.Errorf("Expected 'invalid action' error, got: %s", result.Content[0].Text)
	}
}

func TestManageScript_Schema(t *testing.T) {
	t.Parallel()
	h := NewScriptHandlers()
	tool := h.manageScriptTool()
	expectedProps := []string{"action", "script_id", "alias", "description", "mode", "max", "icon", "sequence", "fields", "variables", "format"}
	for _, prop := range expectedProps {
		if _, ok := tool.InputSchema.Properties[prop]; !ok {
			t.Errorf("expected property %q in script tool schema", prop)
		}
	}
}
