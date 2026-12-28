package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// mockScriptClient implements homeassistant.Client for testing.
type mockScriptClient struct {
	homeassistant.Client
	listScriptsFn               func(ctx context.Context) ([]homeassistant.Entity, error)
	getScriptFn                 func(ctx context.Context, scriptID string) (*homeassistant.Script, error)
	getScriptConfigFn           func(ctx context.Context, entityID string) (*homeassistant.ScriptConfig, error)
	createScriptFn              func(ctx context.Context, scriptID string, config homeassistant.ScriptConfig) error
	updateScriptFn              func(ctx context.Context, scriptID string, config homeassistant.ScriptConfig) error
	deleteScriptFn              func(ctx context.Context, scriptID string) error
	callServiceFn               func(ctx context.Context, domain, service string, data map[string]any) ([]homeassistant.Entity, error)
	callServiceWithResponseFn   func(ctx context.Context, domain, service string, data map[string]any) (map[string]any, error)
	getStateFn                  func(ctx context.Context, entityID string) (*homeassistant.Entity, error)
	getEntityRegistryFn         func(ctx context.Context) ([]homeassistant.EntityRegistryEntry, error)
	removeEntityRegistryEntryFn func(ctx context.Context, entityID string) error
	getConfigFileEntryFn        func(ctx context.Context, domain, configID string) (json.RawMessage, bool, error)

	// Track IDs and configs passed to methods for verification
	lastGetScriptID    string
	lastUpdateScriptID string
	lastUpdateConfig   *homeassistant.ScriptConfig
	lastDeleteScriptID string
	lastServiceData    map[string]any

	// entityDeleted tracks whether DeleteScript was successfully called.
	// Used to make GetState return "not found" after delete (for fast waitForEntityDisappear in tests).
	entityDeleted bool
}

func (m *mockScriptClient) ListScripts(ctx context.Context) ([]homeassistant.Entity, error) {
	if m.listScriptsFn != nil {
		return m.listScriptsFn(ctx)
	}
	return []homeassistant.Entity{}, nil
}

func (m *mockScriptClient) GetScript(ctx context.Context, scriptID string) (*homeassistant.Script, error) {
	m.lastGetScriptID = scriptID
	if m.getScriptFn != nil {
		return m.getScriptFn(ctx, scriptID)
	}
	// Realistic default: wsClientImpl.GetScript always populates EntityID and a non-nil
	// Config with a non-empty Sequence - a script with none of those is not a shape the
	// real client can produce. An empty &homeassistant.Script{} default previously let
	// tests silently exercise a state that cannot occur against live HA.
	return &homeassistant.Script{
		EntityID:     "script.test_script",
		FriendlyName: "Test Script",
		Config: &homeassistant.ScriptConfig{
			Alias:    "Test Script",
			Sequence: []any{map[string]any{"service": "light.turn_on"}},
		},
	}, nil
}

// GetScriptConfig is the read of list, of the alias search and of the post-save poll. The empty
// default differs from any real config, so the poll sees the new config as live at once (mirrors
// UniversalMockClient); after an UpdateScript it is returned even when getScriptConfigFn is set.
func (m *mockScriptClient) GetScriptConfig(ctx context.Context, entityID string) (*homeassistant.ScriptConfig, error) {
	if m.getScriptConfigFn != nil && m.lastUpdateConfig == nil {
		return m.getScriptConfigFn(ctx, entityID)
	}
	return &homeassistant.ScriptConfig{}, nil
}

func (m *mockScriptClient) CreateScript(ctx context.Context, scriptID string, config homeassistant.ScriptConfig) error {
	if m.createScriptFn != nil {
		err := m.createScriptFn(ctx, scriptID, config)
		if err == nil {
			m.entityDeleted = false
		}
		return err
	}
	m.entityDeleted = false
	return nil
}

func (m *mockScriptClient) UpdateScript(ctx context.Context, scriptID string, config homeassistant.ScriptConfig) error {
	m.lastUpdateScriptID = scriptID
	configCopy := config
	m.lastUpdateConfig = &configCopy
	if m.updateScriptFn != nil {
		return m.updateScriptFn(ctx, scriptID, config)
	}
	return nil
}

func (m *mockScriptClient) DeleteScript(ctx context.Context, scriptID string) error {
	m.lastDeleteScriptID = scriptID
	if m.deleteScriptFn != nil {
		err := m.deleteScriptFn(ctx, scriptID)
		if err == nil {
			m.entityDeleted = true
		}
		return err
	}
	m.entityDeleted = true
	return nil
}

func (m *mockScriptClient) GetEntityRegistry(ctx context.Context) ([]homeassistant.EntityRegistryEntry, error) {
	if m.getEntityRegistryFn != nil {
		return m.getEntityRegistryFn(ctx)
	}
	return nil, nil
}

func (m *mockScriptClient) RemoveEntityRegistryEntry(ctx context.Context, entityID string) error {
	if m.removeEntityRegistryEntryFn != nil {
		err := m.removeEntityRegistryEntryFn(ctx, entityID)
		if err == nil {
			m.entityDeleted = true
		}
		return err
	}
	m.entityDeleted = true
	return nil
}

func (m *mockScriptClient) GetConfigFileEntry(ctx context.Context, domain, configID string) (json.RawMessage, bool, error) {
	if m.getConfigFileEntryFn != nil {
		return m.getConfigFileEntryFn(ctx, domain, configID)
	}
	return json.RawMessage("{}"), true, nil
}

// GetConfig is only consulted by the config-file write guard's refusal message (for the
// optional config-directory hint) - returning an error here is fine, since the guard treats
// a GetConfig failure as "omit the hint" rather than a hard failure.
func (m *mockScriptClient) GetConfig(context.Context) (*homeassistant.Config, error) {
	return nil, errors.New("not implemented in mockScriptClient")
}

func (m *mockScriptClient) CallService(ctx context.Context, domain, service string, data map[string]any) ([]homeassistant.Entity, error) {
	m.lastServiceData = data
	if m.callServiceFn != nil {
		return m.callServiceFn(ctx, domain, service, data)
	}
	return nil, nil
}

func (m *mockScriptClient) CallServiceWithResponse(ctx context.Context, domain, service string, data map[string]any) (map[string]any, error) {
	if m.callServiceWithResponseFn != nil {
		return m.callServiceWithResponseFn(ctx, domain, service, data)
	}
	return nil, nil
}

func (m *mockScriptClient) GetState(ctx context.Context, entityID string) (*homeassistant.Entity, error) {
	m.lastGetScriptID = entityID
	if m.getStateFn != nil {
		return m.getStateFn(ctx, entityID)
	}
	// Non-script entities (e.g., light.x in call_service data) are not tracked by this mock.
	// Returning not-found prevents snapshotEntities from capturing them for waitForStateChanges.
	if !strings.HasPrefix(entityID, "script.") {
		return nil, fmt.Errorf("%w: %s", homeassistant.ErrEntityNotFound, entityID)
	}
	if m.entityDeleted {
		return nil, fmt.Errorf("%w: %s", homeassistant.ErrEntityNotFound, entityID)
	}
	return &homeassistant.Entity{
		EntityID:   entityID,
		State:      "off",
		Attributes: map[string]any{"friendly_name": "Test Script"},
	}, nil
}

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

func TestScriptHandlers_ManageScript_Get(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		args         map[string]any
		getScriptErr error
		script       *homeassistant.Script
		wantError    bool
		wantContains string
	}{
		{
			name: "success",
			args: map[string]any{
				"action":    "get",
				"script_id": "morning_routine",
			},
			script: &homeassistant.Script{
				EntityID: "script.morning_routine",
				State:    "off",
				Config: &homeassistant.ScriptConfig{
					Alias:       "Morning Routine",
					Description: "Runs in the morning",
					Mode:        "single",
					Sequence:    []any{map[string]any{"service": "light.turn_on"}},
				},
			},
			wantError: false,
		},
		{
			name: "missing script_id",
			args: map[string]any{
				"action": "get",
			},
			wantError:    true,
			wantContains: "script_id is required",
		},
		{
			name: "empty script_id",
			args: map[string]any{
				"action":    "get",
				"script_id": "",
			},
			wantError:    true,
			wantContains: "script_id is required",
		},
		{
			name: "client error",
			args: map[string]any{
				"action":    "get",
				"script_id": "morning_routine",
			},
			getScriptErr: errors.New("not found"),
			wantError:    true,
			wantContains: "error getting script",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &mockScriptClient{
				getScriptFn: func(_ context.Context, _ string) (*homeassistant.Script, error) {
					if tt.getScriptErr != nil {
						return nil, tt.getScriptErr
					}
					return tt.script, nil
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

func TestScriptHandlers_ManageScript_Create(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		args            map[string]any
		createScriptErr error
		wantError       bool
		wantContains    string
	}{
		{
			name: "success",
			args: map[string]any{
				"action":    "create",
				"script_id": "morning_routine",
				"alias":     "Morning Routine",
				"sequence":  []any{map[string]any{"service": "light.turn_on"}},
			},
			wantError:    false,
			wantContains: "created successfully",
		},
		{
			name: "success with all options",
			args: map[string]any{
				"action":      "create",
				"script_id":   "morning_routine",
				"alias":       "Morning Routine",
				"description": "Runs in the morning",
				"mode":        "restart",
				"icon":        "mdi:weather-sunny",
				"sequence":    []any{map[string]any{"service": "light.turn_on"}},
				"fields": map[string]any{
					"brightness": map[string]any{"description": "Light brightness"},
				},
			},
			wantError:    false,
			wantContains: "created successfully",
		},
		{
			name: "missing script_id",
			args: map[string]any{
				"action":   "create",
				"alias":    "Morning Routine",
				"sequence": []any{map[string]any{"service": "light.turn_on"}},
			},
			wantError:    true,
			wantContains: "script_id is required",
		},
		{
			name: "empty script_id",
			args: map[string]any{
				"action":    "create",
				"script_id": "",
				"alias":     "Morning Routine",
				"sequence":  []any{map[string]any{"service": "light.turn_on"}},
			},
			wantError:    true,
			wantContains: "script_id is required",
		},
		{
			name: "missing alias",
			args: map[string]any{
				"action":    "create",
				"script_id": "morning_routine",
				"sequence":  []any{map[string]any{"service": "light.turn_on"}},
			},
			wantError:    true,
			wantContains: "alias is required",
		},
		{
			name: "empty alias",
			args: map[string]any{
				"action":    "create",
				"script_id": "morning_routine",
				"alias":     "",
				"sequence":  []any{map[string]any{"service": "light.turn_on"}},
			},
			wantError:    true,
			wantContains: "alias is required",
		},
		{
			name: "missing sequence",
			args: map[string]any{
				"action":    "create",
				"script_id": "morning_routine",
				"alias":     "Morning Routine",
			},
			wantError:    true,
			wantContains: "sequence is required",
		},
		{
			name: "empty sequence",
			args: map[string]any{
				"action":    "create",
				"script_id": "morning_routine",
				"alias":     "Morning Routine",
				"sequence":  []any{},
			},
			wantError:    true,
			wantContains: "at least one action",
		},
		{
			name: "client error",
			args: map[string]any{
				"action":    "create",
				"script_id": "morning_routine",
				"alias":     "Morning Routine",
				"sequence":  []any{map[string]any{"service": "light.turn_on"}},
			},
			createScriptErr: errors.New("creation failed"),
			wantError:       true,
			wantContains:    "Error creating script",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &mockScriptClient{
				createScriptFn: func(_ context.Context, _ string, _ homeassistant.ScriptConfig) error {
					return tt.createScriptErr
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

func TestScriptHandlers_ManageScript_Update(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		args            map[string]any
		getScriptErr    error
		updateScriptErr error
		wantError       bool
		wantContains    string
	}{
		{
			name: "success",
			args: map[string]any{
				"action":    "update",
				"script_id": "morning_routine",
				"alias":     "Updated Morning Routine",
			},
			wantError:    false,
			wantContains: "updated successfully",
		},
		{
			name: "success with all options",
			args: map[string]any{
				"action":      "update",
				"script_id":   "morning_routine",
				"alias":       "Updated Morning Routine",
				"description": "Updated description",
				"mode":        "queued",
				"icon":        "mdi:script",
				"sequence":    []any{map[string]any{"service": "light.turn_off"}},
				"fields":      map[string]any{"test": "value"},
			},
			wantError:    false,
			wantContains: "updated successfully",
		},
		{
			name: "missing script_id",
			args: map[string]any{
				"action": "update",
			},
			wantError:    true,
			wantContains: "script_id is required",
		},
		{
			name: "empty script_id",
			args: map[string]any{
				"action":    "update",
				"script_id": "",
			},
			wantError:    true,
			wantContains: "script_id is required",
		},
		{
			name: "get script error",
			args: map[string]any{
				"action":    "update",
				"script_id": "morning_routine",
			},
			getScriptErr: errors.New("not found"),
			wantError:    true,
			wantContains: "Error getting current script",
		},
		{
			name: "update error",
			args: map[string]any{
				"action":    "update",
				"script_id": "morning_routine",
				"alias":     "Updated",
			},
			updateScriptErr: errors.New("update failed"),
			wantError:       true,
			wantContains:    "Error updating script",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &mockScriptClient{
				getScriptFn: func(context.Context, string) (*homeassistant.Script, error) {
					if tt.getScriptErr != nil {
						return nil, tt.getScriptErr
					}
					return &homeassistant.Script{
						EntityID:     "script.morning_routine",
						State:        "off",
						FriendlyName: "Morning Routine",
						Config: &homeassistant.ScriptConfig{
							Alias:    "Morning Routine",
							Sequence: []any{map[string]any{"service": "light.turn_on"}},
						},
					}, nil
				},
				// Vestigial: GetEntityRegistry is no longer consulted by the update/patch write
				// guard (which now reads GetConfigFileEntry, defaulting to "present" when unset).
				getEntityRegistryFn: storageManagedRegistry("script.morning_routine"),
				updateScriptFn: func(_ context.Context, _ string, _ homeassistant.ScriptConfig) error {
					return tt.updateScriptErr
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

func TestScriptHandlers_ManageScript_Delete(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name                        string
		args                        map[string]any
		deleteScriptErr             error
		getEntityRegistryFn         func(ctx context.Context) ([]homeassistant.EntityRegistryEntry, error)
		removeEntityRegistryEntryFn func(ctx context.Context, entityID string) error
		wantError                   bool
		wantContains                string
	}{
		{
			name: "success",
			args: map[string]any{
				"action":    "delete",
				"script_id": "morning_routine",
			},
			wantError:    false,
			wantContains: "deleted successfully",
		},
		{
			name: "missing script_id",
			args: map[string]any{
				"action": "delete",
			},
			wantError:    true,
			wantContains: "script_id is required",
		},
		{
			name: "empty script_id",
			args: map[string]any{
				"action":    "delete",
				"script_id": "",
			},
			wantError:    true,
			wantContains: "script_id is required",
		},
		{
			name: "client error (not a not-found error, no registry fallback)",
			args: map[string]any{
				"action":    "delete",
				"script_id": "morning_routine",
			},
			deleteScriptErr: errors.New("deletion failed"),
			wantError:       true,
			wantContains:    "Error deleting script",
		},
		{
			// HA's storage-config API 400s with a "Resource not found" body for
			// YAML-defined/orphan-duplicate scripts. Delete should fall back to the
			// entity registry, same path as manage_entity delete.
			name: "not found (400 form) falls back to registry",
			args: map[string]any{
				"action":    "delete",
				"script_id": "example_toggle_2",
			},
			deleteScriptErr: &homeassistant.APIError{
				StatusCode: 400,
				Message:    `unexpected status 400: {"message":"Resource not found"}`,
			},
			getEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
				return []homeassistant.EntityRegistryEntry{
					{EntityID: "script.example_toggle_2"},
				}, nil
			},
			wantError:    false,
			wantContains: "removed via entity registry",
		},
		{
			name: "not found (404 form) falls back to registry",
			args: map[string]any{
				"action":    "delete",
				"script_id": "script.example_toggle_2",
			},
			deleteScriptErr: &homeassistant.APIError{
				StatusCode: 404,
				Message:    "script not found: example_toggle_2",
			},
			getEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
				return []homeassistant.EntityRegistryEntry{
					{EntityID: "script.example_toggle_2"},
				}, nil
			},
			wantError:    false,
			wantContains: "removed via entity registry",
		},
		{
			name: "not found but entity absent from registry",
			args: map[string]any{
				"action":    "delete",
				"script_id": "example_toggle_2",
			},
			deleteScriptErr: &homeassistant.APIError{
				StatusCode: 404,
				Message:    "script not found: example_toggle_2",
			},
			getEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
				return []homeassistant.EntityRegistryEntry{}, nil
			},
			wantError:    true,
			wantContains: "registry fallback also failed: script \"script.example_toggle_2\" not found in entity registry",
		},
		{
			name: "not found but registry removal fails",
			args: map[string]any{
				"action":    "delete",
				"script_id": "example_toggle_2",
			},
			deleteScriptErr: &homeassistant.APIError{
				StatusCode: 404,
				Message:    "script not found: example_toggle_2",
			},
			getEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
				return []homeassistant.EntityRegistryEntry{
					{EntityID: "script.example_toggle_2"},
				}, nil
			},
			removeEntityRegistryEntryFn: func(context.Context, string) error {
				return errors.New("registry removal failed")
			},
			wantError:    true,
			wantContains: "registry fallback also failed: registry removal failed",
		},
		{
			name: "not found but registry lookup fails",
			args: map[string]any{
				"action":    "delete",
				"script_id": "example_toggle_2",
			},
			deleteScriptErr: &homeassistant.APIError{
				StatusCode: 404,
				Message:    "script not found: example_toggle_2",
			},
			getEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
				return nil, errors.New("registry unavailable")
			},
			wantError:    true,
			wantContains: "registry fallback also failed: registry unavailable",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &mockScriptClient{
				deleteScriptFn: func(_ context.Context, _ string) error {
					return tt.deleteScriptErr
				},
				getEntityRegistryFn:         tt.getEntityRegistryFn,
				removeEntityRegistryEntryFn: tt.removeEntityRegistryEntryFn,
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
		wantError      bool
		wantContains   string
	}{
		{
			name: "success",
			args: map[string]any{
				"action":    "execute",
				"script_id": "morning_routine",
			},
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
			wantError:      true,
			wantContains:   "Error executing script",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &mockScriptClient{
				callServiceFn: func(_ context.Context, domain, service string, _ map[string]any) ([]homeassistant.Entity, error) {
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

func TestManageScript_Patch(t *testing.T) {
	t.Parallel()

	baseConfig := &homeassistant.ScriptConfig{
		Alias:    "Morning Routine",
		Mode:     "single",
		Sequence: []any{map[string]any{"action": "light.turn_on"}},
	}

	h := &ScriptHandlers{}

	tests := []handlerTestCase{
		{
			name: "patch - missing script_id",
			args: map[string]any{
				"action":     "patch",
				"operations": []any{map[string]any{"op": "replace", "path": "/mode", "value": "queued"}},
			},
			wantError:    true,
			wantContains: []string{"script_id is required"},
		},
		{
			name: "patch - missing operations",
			args: map[string]any{
				"action":    "patch",
				"script_id": "morning_routine",
			},
			wantError:    true,
			wantContains: []string{"operations is required"},
		},
		{
			name: "patch - success replace mode",
			args: map[string]any{
				"action":    "patch",
				"script_id": "morning_routine",
				"operations": []any{
					map[string]any{"op": "replace", "path": "/mode", "value": "queued"},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetScriptFn = func(_ context.Context, _ string) (*homeassistant.Script, error) {
					cfg := *baseConfig
					return &homeassistant.Script{EntityID: "script.morning_routine", Config: &cfg}, nil
				}
				m.UpdateScriptFn = func(_ context.Context, _ string, _ homeassistant.ScriptConfig) error {
					return nil
				}
				m.GetEntityRegistryFn = storageManagedRegistry("script.morning_routine")
			},
			wantError:    false,
			wantContains: []string{"patched successfully", "1 operations"},
		},
		{
			name: "patch - success add sequence step",
			args: map[string]any{
				"action":    "patch",
				"script_id": "morning_routine",
				"operations": []any{
					map[string]any{"op": "add", "path": "/sequence/-", "value": map[string]any{"action": "light.turn_off"}},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetScriptFn = func(_ context.Context, _ string) (*homeassistant.Script, error) {
					cfg := *baseConfig
					return &homeassistant.Script{EntityID: "script.morning_routine", Config: &cfg}, nil
				}
				m.UpdateScriptFn = func(_ context.Context, _ string, _ homeassistant.ScriptConfig) error {
					return nil
				}
				m.GetEntityRegistryFn = storageManagedRegistry("script.morning_routine")
			},
			wantError:    false,
			wantContains: []string{"patched successfully"},
		},
		{
			name: "patch - nil config returns error",
			args: map[string]any{
				"action":    "patch",
				"script_id": "morning_routine",
				"operations": []any{
					map[string]any{"op": "replace", "path": "/mode", "value": "queued"},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetScriptFn = func(_ context.Context, _ string) (*homeassistant.Script, error) {
					return &homeassistant.Script{EntityID: "script.morning_routine", Config: nil}, nil
				}
			},
			wantError:    true,
			wantContains: []string{"no configuration to patch"},
		},
	}

	runHandlerTestCases(t, tests, h.handleManageScript)
}

func TestManageScript_SemanticPatch(t *testing.T) {
	t.Parallel()

	baseConfig := &homeassistant.ScriptConfig{
		Alias: "Morning Routine",
		Mode:  "single",
		Sequence: []any{
			map[string]any{"action": "light.turn_on", "target": map[string]any{"entity_id": "light.kitchen"}},
			map[string]any{"delay": map[string]any{"seconds": float64(5)}},
			map[string]any{"action": "light.turn_off", "target": map[string]any{"entity_id": "light.kitchen"}},
		},
	}

	h := &ScriptHandlers{}

	tests := []handlerTestCase{
		{
			name: "semantic patch - replace action target",
			args: map[string]any{
				"action":    "patch",
				"script_id": "morning_routine",
				"operations": []any{
					map[string]any{
						"op":      "replace",
						"match":   map[string]any{"action": "light.turn_on"},
						"section": "sequence",
						"field":   "action",
						"value":   "light.toggle",
					},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetScriptFn = func(_ context.Context, _ string) (*homeassistant.Script, error) {
					cfg := *baseConfig
					return &homeassistant.Script{EntityID: "script.morning_routine", Config: &cfg}, nil
				}
				m.UpdateScriptFn = func(_ context.Context, _ string, _ homeassistant.ScriptConfig) error {
					return nil
				}
				m.GetEntityRegistryFn = storageManagedRegistry("script.morning_routine")
			},
			wantError:    false,
			wantContains: []string{"patched successfully"},
		},
		{
			name: "semantic patch - no match in sequence",
			args: map[string]any{
				"action":    "patch",
				"script_id": "morning_routine",
				"operations": []any{
					map[string]any{
						"op":      "replace",
						"match":   map[string]any{"action": "nonexistent.action"},
						"section": "sequence",
						"field":   "action",
						"value":   "x",
					},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetScriptFn = func(_ context.Context, _ string) (*homeassistant.Script, error) {
					cfg := *baseConfig
					return &homeassistant.Script{EntityID: "script.morning_routine", Config: &cfg}, nil
				}
			},
			wantError:    true,
			wantContains: []string{"error applying patch", "no elements"},
		},
	}

	runHandlerTestCases(t, tests, h.handleManageScript)
}

// baseScriptJSON is a script as Home Assistant's script/config command returns it.
const baseScriptJSON = `{"alias":"Morning Routine","mode":"single","sequence":[{"action":"light.turn_on"}]}`

// postSaveScriptClient mocks the storage script script.morning_routine. Its running config
// (GetScript and GetScriptConfig) decodes baseScriptJSON on every read until UpdateScript is
// called; when goesLive is set it then returns the written config, re-decoded as Home Assistant
// would serve it. state is the entity state GetState reports. Any service call fails the test: a
// save must not issue a reload.
func postSaveScriptClient(t *testing.T, goesLive bool, state string) *UniversalMockClient {
	t.Helper()
	return postSaveScriptClientJSON(t, baseScriptJSON, goesLive, state)
}

// postSaveScriptClientJSON is postSaveScriptClient with a caller-chosen running config.
func postSaveScriptClientJSON(t *testing.T, baseJSON string, goesLive bool, state string) *UniversalMockClient {
	t.Helper()
	var live atomic.Pointer[[]byte]
	decode := func() (*homeassistant.ScriptConfig, error) {
		raw := []byte(baseJSON)
		if p := live.Load(); p != nil {
			raw = *p
		}
		var cfg homeassistant.ScriptConfig
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return nil, err
		}
		return &cfg, nil
	}
	client := &UniversalMockClient{}
	client.GetScriptFn = func(context.Context, string) (*homeassistant.Script, error) {
		cfg, err := decode()
		if err != nil {
			return nil, err
		}
		return &homeassistant.Script{EntityID: "script.morning_routine", Config: cfg}, nil
	}
	client.GetScriptConfigFn = func(context.Context, string) (*homeassistant.ScriptConfig, error) { return decode() }
	client.UpdateScriptFn = func(_ context.Context, _ string, cfg homeassistant.ScriptConfig) error {
		if goesLive {
			b, err := json.Marshal(cfg)
			if err != nil {
				t.Errorf("marshaling written config: %v", err)
			}
			live.Store(&b)
		}
		return nil
	}
	client.CallServiceFn = func(_ context.Context, domain, service string, _ map[string]any) ([]homeassistant.Entity, error) {
		t.Errorf("a save must not call any service, got %s.%s", domain, service)
		return nil, nil
	}
	client.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
		return &homeassistant.Entity{EntityID: entityID, State: state}, nil
	}
	client.GetEntityRegistryFn = storageManagedRegistry("script.morning_routine")
	return client
}

var (
	scriptUpdateAliasArgs = map[string]any{"action": "update", "script_id": "morning_routine", "alias": "Updated"}
	scriptPatchModeArgs   = map[string]any{
		"action":    "patch",
		"script_id": "morning_routine",
		"operations": []any{
			map[string]any{"op": "replace", "path": "/mode", "value": "queued"},
		},
	}
)

// runScriptSave runs args against client under a short Smart Wait and fails the test on a handler
// error or error result.
func runScriptSave(t *testing.T, client homeassistant.Client, args map[string]any) string {
	t.Helper()
	result, err := NewScriptHandlers().handleManageScript(fastAutomationCtx(), client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	return result.Content[0].Text
}

// TestManageScript_Update_SendsNoReload verifies that update issues no reload: Home Assistant
// reloads the script after the write on its own, and the handler only polls script/config.
func TestManageScript_Update_SendsNoReload(t *testing.T) {
	t.Parallel()

	t.Run("config goes live without a warning", func(t *testing.T) {
		t.Parallel()
		text := runScriptSave(t, postSaveScriptClient(t, true, "off"), scriptUpdateAliasArgs)
		if !strings.Contains(text, "updated successfully") || strings.Contains(text, "warning") {
			t.Errorf("expected a plain success, got: %s", text)
		}
	})

	t.Run("no-op update writes nothing and calls no service", func(t *testing.T) {
		t.Parallel()
		client := postSaveScriptClient(t, true, "off")
		client.UpdateScriptFn = func(context.Context, string, homeassistant.ScriptConfig) error {
			t.Error("UpdateScript must NOT be called for a no-op update")
			return nil
		}
		noOp := map[string]any{"action": "update", "script_id": "morning_routine", "alias": "Morning Routine"}
		text := runScriptSave(t, client, noOp)
		if !strings.Contains(text, "no changes") {
			t.Errorf("expected 'no changes', got: %s", text)
		}
	})
}

// TestManageScript_Patch_SendsNoReload is the patch counterpart of
// TestManageScript_Update_SendsNoReload.
func TestManageScript_Patch_SendsNoReload(t *testing.T) {
	t.Parallel()

	t.Run("config goes live without a warning", func(t *testing.T) {
		t.Parallel()
		text := runScriptSave(t, postSaveScriptClient(t, true, "off"), scriptPatchModeArgs)
		if !strings.Contains(text, "patched successfully") || strings.Contains(text, "warning") {
			t.Errorf("expected a plain success, got: %s", text)
		}
	})

	t.Run("no-op patch writes nothing and calls no service", func(t *testing.T) {
		t.Parallel()
		client := postSaveScriptClient(t, true, "off")
		client.UpdateScriptFn = func(context.Context, string, homeassistant.ScriptConfig) error {
			t.Error("UpdateScript must NOT be called for a no-op patch")
			return nil
		}
		noOp := map[string]any{
			"action":     "patch",
			"script_id":  "morning_routine",
			"operations": []any{map[string]any{"op": "replace", "path": "/mode", "value": "single"}},
		}
		text := runScriptSave(t, client, noOp)
		if !strings.Contains(text, "no changes") {
			t.Errorf("expected 'no changes', got: %s", text)
		}
	})
}

// TestManageScript_Update_ConfigNotLive_PendingWarning verifies the pending warning when the
// running config still is the old one at the end of the poll. The mock decodes the same Home
// Assistant JSON on every read, so this also pins that GetScript (the pre-write encoding) and
// GetScriptConfig (the poll) encode a stored config identically: an unchanged config never reads
// as live.
func TestManageScript_Update_ConfigNotLive_PendingWarning(t *testing.T) {
	t.Parallel()

	for name, args := range map[string]map[string]any{"update": scriptUpdateAliasArgs, "patch": scriptPatchModeArgs} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			text := runScriptSave(t, postSaveScriptClient(t, false, "off"), args)
			if !strings.Contains(text, scriptReloadPendingWarning) {
				t.Errorf("expected pending warning, got: %s", text)
			}
			if strings.Contains(text, scriptLoadFailedWarning) {
				t.Errorf("unexpected load-failed warning: %s", text)
			}
		})
	}
}

// TestManageScript_Update_UnavailableAfterSave_Warns verifies that a saved config Home Assistant
// could not load (entity unavailable) is a success with the load-failed warning.
func TestManageScript_Update_UnavailableAfterSave_Warns(t *testing.T) {
	t.Parallel()

	for name, args := range map[string]map[string]any{"update": scriptUpdateAliasArgs, "patch": scriptPatchModeArgs} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			text := runScriptSave(t, postSaveScriptClient(t, true, "unavailable"), args)
			if !strings.Contains(text, scriptLoadFailedWarning) {
				t.Errorf("expected load-failed warning, got: %s", text)
			}
			if strings.Contains(text, scriptReloadPendingWarning) {
				t.Errorf("a config that went live is not pending: %s", text)
			}
		})
	}
}

// TestManageScript_Create_SendsNoReload verifies that create issues no reload and only waits for
// the entity Home Assistant creates on its own after the write.
func TestManageScript_Create_SendsNoReload(t *testing.T) {
	t.Parallel()

	createArgs := map[string]any{
		"action":    "create",
		"script_id": "morning_routine",
		"alias":     "Morning Routine",
		"sequence":  []any{map[string]any{"action": "light.turn_on"}},
	}
	newClient := func(t *testing.T, appears bool) *UniversalMockClient {
		t.Helper()
		client := &UniversalMockClient{}
		client.CreateScriptFn = func(context.Context, string, homeassistant.ScriptConfig) error { return nil }
		client.CallServiceFn = func(_ context.Context, domain, service string, _ map[string]any) ([]homeassistant.Entity, error) {
			t.Errorf("create must not call any service, got %s.%s", domain, service)
			return nil, nil
		}
		client.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
			if !appears {
				return nil, errors.New("entity not found")
			}
			return &homeassistant.Entity{EntityID: entityID, State: "off"}, nil
		}
		return client
	}

	t.Run("entity appears without a warning", func(t *testing.T) {
		t.Parallel()
		text := runScriptSave(t, newClient(t, true), createArgs)
		if !strings.Contains(text, "created successfully") || strings.Contains(text, "warning") {
			t.Errorf("expected a plain success, got: %s", text)
		}
	})

	t.Run("entity not yet visible warns without mentioning a reload ha-mcp no longer issues", func(t *testing.T) {
		t.Parallel()
		text := runScriptSave(t, newClient(t, false), createArgs)
		if !strings.Contains(text, "Home Assistant has not loaded it yet") {
			t.Errorf("expected not-loaded warning, got: %s", text)
		}
		if strings.Contains(text, "reload") {
			t.Errorf("the warning must not mention a reload ha-mcp no longer issues: %s", text)
		}
	})
}

// orderedScriptJSON is a script as Home Assistant's script/config returns it, with a step whose
// keys are in the order "action", "target".
const orderedScriptJSON = `{"alias":"Morning Routine","mode":"single",` +
	`"sequence":[{"action":"light.turn_on","target":{"entity_id":"light.x"}}]}`

// TestManageScript_OrderOnlySave_NeedsRestart verifies that a write which only reorders keys skips
// the post-save poll and says a restart is needed: Home Assistant compares scripts as dicts (key
// order ignored, script_matches_config), so script/config keeps returning the old order and the
// poll would burn the whole call budget on a reload that never comes.
func TestManageScript_OrderOnlySave_NeedsRestart(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		raw  string
	}{
		{
			name: "patch reorders a step",
			raw: `{"action":"patch","script_id":"morning_routine","operations":[` +
				`{"op":"replace","path":"/sequence/0","value":{"target":{"entity_id":"light.x"},"action":"light.turn_on"}}]}`,
		},
		{
			name: "update resends the sequence in another key order",
			raw: `{"action":"update","script_id":"morning_routine",` +
				`"sequence":[{"target":{"entity_id":"light.x"},"action":"light.turn_on"}]}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := postSaveScriptClientJSON(t, orderedScriptJSON, false, "off")
			written, readsAfterWrite := false, 0
			getConfig, updateScript := client.GetScriptConfigFn, client.UpdateScriptFn
			client.GetScriptConfigFn = func(ctx context.Context, id string) (*homeassistant.ScriptConfig, error) {
				if written {
					readsAfterWrite++
				}
				return getConfig(ctx, id)
			}
			client.UpdateScriptFn = func(ctx context.Context, id string, cfg homeassistant.ScriptConfig) error {
				written = true
				return updateScript(ctx, id, cfg)
			}

			// A deadline makes the post-save poll use the call budget (here 8 s), as in production.
			ctx, cancel := context.WithTimeout(fastAutomationCtx(), 10*time.Second)
			defer cancel()
			ctx, args := ctxWithRawArgs(t, ctx, tt.raw)
			start := time.Now()
			result, err := NewScriptHandlers().handleManageScript(ctx, client, args)
			elapsed := time.Since(start)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			text := result.Content[0].Text
			if result.IsError {
				t.Fatalf("expected success, got error: %s", text)
			}
			if !written {
				t.Fatalf("a reorder-only change must still be written: %s", text)
			}
			if !strings.Contains(text, scriptOrderOnlyWarning) {
				t.Errorf("expected the order-only warning, got: %s", text)
			}
			for _, unwanted := range []string{scriptReloadPendingWarning, scriptLoadFailedWarning} {
				if strings.Contains(text, unwanted) {
					t.Errorf("unexpected warning %q in: %s", unwanted, text)
				}
			}
			if readsAfterWrite != 0 {
				t.Errorf("post-save poll ran (%d script/config reads after the write), want none", readsAfterWrite)
			}
			if elapsed > 2*time.Second {
				t.Errorf("call took %v; a reorder-only save must not wait for a reload that never comes", elapsed)
			}
		})
	}
}

func TestScriptReloadNote(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		outcome reloadOutcome
		want    string
	}{
		{"done", reloadDone, ""},
		{"pending", reloadPending, scriptReloadPendingWarning},
		{"failed", reloadFailed, scriptLoadFailedWarning},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := scriptReloadNote(tt.outcome); got != tt.want {
				t.Errorf("note = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestScriptConfigFetcher(t *testing.T) {
	t.Parallel()

	t.Run("encodes GetScriptConfig and never calls GetScript", func(t *testing.T) {
		t.Parallel()
		var gotID string
		client := &UniversalMockClient{}
		client.GetScriptFn = func(context.Context, string) (*homeassistant.Script, error) {
			t.Error("the poll must not call GetScript (full get_states per call)")
			return nil, errors.New("unexpected")
		}
		client.GetScriptConfigFn = func(_ context.Context, id string) (*homeassistant.ScriptConfig, error) {
			gotID = id
			return &homeassistant.ScriptConfig{Alias: "A", Sequence: []any{}}, nil
		}
		got, err := scriptConfigFetcher(client, "script.a")(context.Background())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want, _ := json.Marshal(homeassistant.ScriptConfig{Alias: "A", Sequence: []any{}})
		if string(got) != string(want) || gotID != "script.a" {
			t.Errorf("got %s for %q, want %s for script.a", got, gotID, want)
		}
	})

	t.Run("a nil config and a client error are errors", func(t *testing.T) {
		t.Parallel()
		client := &UniversalMockClient{}
		client.GetScriptConfigFn = func(context.Context, string) (*homeassistant.ScriptConfig, error) { return nil, nil }
		if _, err := scriptConfigFetcher(client, "script.a")(context.Background()); err == nil {
			t.Error("expected an error for a nil config")
		}
		client.GetScriptConfigFn = func(context.Context, string) (*homeassistant.ScriptConfig, error) {
			return nil, errors.New("ws down")
		}
		if _, err := scriptConfigFetcher(client, "script.a")(context.Background()); err == nil {
			t.Error("expected the client error")
		}
	})
}

func TestScriptHandlers_CallService(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		args           map[string]any
		callServiceErr error
		callServiceRes []homeassistant.Entity
		wantError      bool
		wantContains   string
	}{
		{
			name: "success json format",
			args: map[string]any{
				"domain":  "light",
				"service": "turn_on",
				"format":  "json",
			},
			wantError:    false,
			wantContains: "success",
		},
		{
			name: "success with data json format",
			args: map[string]any{
				"domain":  "light",
				"service": "turn_on",
				"format":  "json",
				"data": map[string]any{
					"entity_id":  "light.living_room",
					"brightness": 255,
				},
			},
			callServiceRes: []homeassistant.Entity{
				{EntityID: "light.living_room", State: "on"},
			},
			wantError:    false,
			wantContains: "success",
		},
		{
			name: "success natural format default",
			args: map[string]any{
				"domain":  "light",
				"service": "turn_on",
			},
			wantError:    false,
			wantContains: "OK Turned on",
		},
		{
			name: "success natural format explicit",
			args: map[string]any{
				"domain":  "light",
				"service": "turn_on",
				"format":  "natural",
			},
			wantError:    false,
			wantContains: "OK Turned on",
		},
		{
			name: "success natural with single entity",
			args: map[string]any{
				"domain":  "light",
				"service": "turn_off",
				"format":  "natural",
				"data": map[string]any{
					"entity_id": "light.bedroom",
				},
			},
			callServiceRes: []homeassistant.Entity{
				{EntityID: "light.bedroom", State: "off"},
			},
			wantError:    false,
			wantContains: "OK Turned off light.bedroom",
		},
		{
			name: "success natural with multiple entities",
			args: map[string]any{
				"domain":  "light",
				"service": "toggle",
				"format":  "natural",
				"data": map[string]any{
					"entity_id": []any{"light.bedroom", "light.kitchen"},
				},
			},
			callServiceRes: []homeassistant.Entity{
				{EntityID: "light.bedroom", State: "off"},
				{EntityID: "light.kitchen", State: "on"},
			},
			wantError:    false,
			wantContains: "OK Toggled 2 entities",
		},
		{
			name: "missing domain",
			args: map[string]any{
				"service": "turn_on",
				"format":  "json",
			},
			wantError:    true,
			wantContains: "domain is required",
		},
		{
			name: "empty domain",
			args: map[string]any{
				"domain":  "",
				"service": "turn_on",
				"format":  "json",
			},
			wantError:    true,
			wantContains: "domain is required",
		},
		{
			name: "missing service",
			args: map[string]any{
				"domain": "light",
				"format": "json",
			},
			wantError:    true,
			wantContains: "service is required",
		},
		{
			name: "empty service",
			args: map[string]any{
				"domain":  "light",
				"service": "",
				"format":  "json",
			},
			wantError:    true,
			wantContains: "service is required",
		},
		{
			name: "client error",
			args: map[string]any{
				"domain":  "light",
				"service": "turn_on",
				"format":  "json",
			},
			callServiceErr: errors.New("service call failed"),
			wantError:      true,
			wantContains:   "Error calling service",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &mockScriptClient{
				callServiceFn: func(_ context.Context, domain, service string, _ map[string]any) ([]homeassistant.Entity, error) {
					if wantDomain, _ := tt.args["domain"].(string); domain != wantDomain {
						t.Errorf("domain = %q, want %q", domain, wantDomain)
					}
					if wantService, _ := tt.args["service"].(string); service != wantService {
						t.Errorf("service = %q, want %q", service, wantService)
					}
					if tt.callServiceErr != nil {
						return nil, tt.callServiceErr
					}
					return tt.callServiceRes, nil
				},
			}

			h := NewScriptHandlers()
			result, err := h.handleCallService(context.Background(), client, tt.args)

			if err != nil {
				t.Errorf("handleCallService() returned error: %v", err)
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

func TestScriptHandlers_CallService_ReturnResponse(t *testing.T) {
	t.Parallel()

	completeValue := strings.Repeat("x", 401)
	tests := []struct {
		name                 string
		args                 map[string]any
		response             map[string]any
		responseErr          error
		wantContains         string
		wantHeaderContains   string
		wantResponseCall     bool
		wantRegularCall      bool
		wantError            bool
		wantJSONResponseKey  bool
		wantNoStateSnapshots bool
	}{
		{
			name: "natural formats complete response",
			args: map[string]any{
				"domain":          "weather",
				"service":         "get_forecasts",
				"format":          "natural",
				"return_response": true,
				"data":            map[string]any{"entity_id": "weather.home"},
			},
			response: map[string]any{
				"weather.home": map[string]any{"forecast": completeValue},
			},
			wantContains:         completeValue,
			wantHeaderContains:   "weather.home",
			wantResponseCall:     true,
			wantNoStateSnapshots: true,
		},
		{
			name: "json contains complete response",
			args: map[string]any{
				"domain":          "recorder",
				"service":         "get_statistics",
				"format":          "json",
				"return_response": true,
			},
			response:            map[string]any{"sensor.temperature": map[string]any{"mean": 21.5}},
			wantResponseCall:    true,
			wantJSONResponseKey: true,
		},
		{
			name: "empty response is successful",
			args: map[string]any{
				"domain":          "recorder",
				"service":         "get_statistics",
				"return_response": true,
			},
			wantContains:     "service returned no response data",
			wantResponseCall: true,
		},
		{
			name: "response client error",
			args: map[string]any{
				"domain":          "weather",
				"service":         "get_forecasts",
				"return_response": true,
			},
			responseErr:      errors.New("response call failed"),
			wantContains:     "Error calling service",
			wantResponseCall: true,
			wantError:        true,
		},
		{
			name: "invalid response flag",
			args: map[string]any{
				"domain":          "weather",
				"service":         "get_forecasts",
				"return_response": "true",
			},
			wantContains: "must be a boolean",
			wantError:    true,
		},
		{
			name: "false uses regular service call",
			args: map[string]any{
				"domain":          "light",
				"service":         "turn_on",
				"return_response": false,
			},
			wantContains:     "OK Turned on",
			wantResponseCall: false,
			wantRegularCall:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var regularCalls int
			var responseCalls int
			client := &mockScriptClient{
				callServiceFn: func(_ context.Context, domain, service string, data map[string]any) ([]homeassistant.Entity, error) {
					if domain != tt.args["domain"] || service != tt.args["service"] {
						t.Errorf("CallService() received %s.%s, want %v.%v", domain, service, tt.args["domain"], tt.args["service"])
					}
					wantData, _ := tt.args["data"].(map[string]any)
					if !reflect.DeepEqual(data, wantData) {
						t.Errorf("CallService() data = %#v, want %#v", data, wantData)
					}
					regularCalls++
					return nil, nil
				},
				callServiceWithResponseFn: func(_ context.Context, domain, service string, data map[string]any) (map[string]any, error) {
					if domain != tt.args["domain"] || service != tt.args["service"] {
						t.Errorf("CallServiceWithResponse() received %s.%s, want %v.%v", domain, service, tt.args["domain"], tt.args["service"])
					}
					wantData, _ := tt.args["data"].(map[string]any)
					if !reflect.DeepEqual(data, wantData) {
						t.Errorf("CallServiceWithResponse() data = %#v, want %#v", data, wantData)
					}
					responseCalls++
					return tt.response, tt.responseErr
				},
			}
			if tt.wantNoStateSnapshots {
				client.getStateFn = func(context.Context, string) (*homeassistant.Entity, error) {
					t.Errorf("GetState called for response-type service")
					return nil, errors.New("unexpected state snapshot")
				}
			}

			result, err := NewScriptHandlers().handleCallService(context.Background(), client, tt.args)
			if err != nil {
				t.Fatalf("handleCallService() returned error: %v", err)
			}
			if result.IsError != tt.wantError {
				t.Errorf("IsError = %v, want %v", result.IsError, tt.wantError)
			}
			if len(result.Content) == 0 {
				t.Fatal("Content is empty")
			}
			content := result.Content[0].Text
			if !strings.Contains(content, tt.wantContains) {
				t.Errorf("Content = %q, want to contain %q", content, tt.wantContains)
			}
			if tt.wantHeaderContains != "" && !strings.Contains(content, tt.wantHeaderContains) {
				t.Errorf("Content = %q, want header to contain %q", content, tt.wantHeaderContains)
			}
			if got := responseCalls > 0; got != tt.wantResponseCall {
				t.Errorf("CallServiceWithResponse called = %v, want %v", got, tt.wantResponseCall)
			}
			if got := regularCalls > 0; got != tt.wantRegularCall {
				t.Errorf("CallService called = %v, want %v", got, tt.wantRegularCall)
			}
			if tt.wantJSONResponseKey {
				var parsed map[string]any
				if err := json.Unmarshal([]byte(content), &parsed); err != nil {
					t.Fatalf("response output is invalid JSON: %v", err)
				}
				if _, ok := parsed["response"]; !ok {
					t.Error("response output has no response key")
				}
			}
		})
	}
}

func TestBuildServiceData(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		args    map[string]any
		want    map[string]any
		wantErr string
	}{
		{name: "both absent", args: map[string]any{}, want: nil},
		{
			name: "data only",
			args: map[string]any{"data": map[string]any{"brightness": 255}},
			want: map[string]any{"brightness": 255},
		},
		{
			name: "target only",
			args: map[string]any{"target": map[string]any{"entity_id": "light.kitchen"}},
			want: map[string]any{"entity_id": "light.kitchen"},
		},
		{
			name: "disjoint keys",
			args: map[string]any{
				"data":   map[string]any{"brightness": 255},
				"target": map[string]any{"entity_id": "light.kitchen"},
			},
			want: map[string]any{"brightness": 255, "entity_id": "light.kitchen"},
		},
		{
			name: "entity_id in both: target wins",
			args: map[string]any{
				"data":   map[string]any{"entity_id": "light.from_data", "brightness": 255},
				"target": map[string]any{"entity_id": "light.from_target"},
			},
			want: map[string]any{"entity_id": "light.from_target", "brightness": 255},
		},
		{
			name: "empty target with data",
			args: map[string]any{
				"data":   map[string]any{"brightness": 255},
				"target": map[string]any{},
			},
			want: map[string]any{"brightness": 255},
		},
		{name: "target string", args: map[string]any{"target": "light.x"}, wantErr: "target must be an object"},
		{name: "target array", args: map[string]any{"target": []any{}}, wantErr: "target must be an object"},
		{name: "target nil", args: map[string]any{"target": nil}, wantErr: "target must be an object"},
		{name: "data string", args: map[string]any{"data": "light.x"}, wantErr: "data must be an object"},
		{name: "data array", args: map[string]any{"data": []any{}}, wantErr: "data must be an object"},
		{name: "data number", args: map[string]any{"data": 5.0}, wantErr: "data must be an object"},
		{name: "data nil is absent", args: map[string]any{"data": nil}, want: nil},
		{
			name: "data nil with target",
			args: map[string]any{"data": nil, "target": map[string]any{"entity_id": "light.kitchen"}},
			want: map[string]any{"entity_id": "light.kitchen"},
		},
		{name: "data empty object", args: map[string]any{"data": map[string]any{}}, want: map[string]any{}},
		{
			name:    "bad data with valid target",
			args:    map[string]any{"data": "x", "target": map[string]any{"entity_id": "light.kitchen"}},
			wantErr: "data must be an object",
		},
		{
			name:    "bad data and bad target reports data",
			args:    map[string]any{"data": "x", "target": "y"},
			wantErr: "data must be an object",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dataBefore, _ := tt.args["data"].(map[string]any)
			dataSnapshot := maps.Clone(dataBefore)
			targetBefore, _ := tt.args["target"].(map[string]any)
			targetSnapshot := maps.Clone(targetBefore)

			got, err := buildServiceData(tt.args)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("buildServiceData() error = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("buildServiceData() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("buildServiceData() mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(dataSnapshot, dataBefore); diff != "" {
				t.Errorf("caller's data map was mutated (-before +after):\n%s", diff)
			}
			if diff := cmp.Diff(targetSnapshot, targetBefore); diff != "" {
				t.Errorf("caller's target map was mutated (-before +after):\n%s", diff)
			}
		})
	}
}

func TestScriptHandlers_CallService_Target(t *testing.T) {
	t.Parallel()

	newClient := func(captured *map[string]any, calls *int, stateIDs *[]string) *mockScriptClient {
		return &mockScriptClient{
			callServiceFn: func(_ context.Context, _, _ string, data map[string]any) ([]homeassistant.Entity, error) {
				*calls++
				*captured = data
				return nil, nil
			},
			getStateFn: func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
				*stateIDs = append(*stateIDs, entityID)
				return nil, fmt.Errorf("%w: %s", homeassistant.ErrEntityNotFound, entityID)
			},
		}
	}

	t.Run("target entity_id reaches client and snapshotting", func(t *testing.T) {
		t.Parallel()

		var captured map[string]any
		var calls int
		var stateIDs []string
		client := newClient(&captured, &calls, &stateIDs)

		result, err := NewScriptHandlers().handleCallService(context.Background(), client, map[string]any{
			"domain":  "light",
			"service": "turn_on",
			"target":  map[string]any{"entity_id": "light.kitchen"},
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %s", result.Content[0].Text)
		}
		if diff := cmp.Diff(map[string]any{"entity_id": "light.kitchen"}, captured); diff != "" {
			t.Errorf("service data mismatch (-want +got):\n%s", diff)
		}
		if !slices.Contains(stateIDs, "light.kitchen") {
			t.Errorf("GetState requested %v, want light.kitchen among them", stateIDs)
		}
		if !strings.Contains(result.Content[0].Text, "light.kitchen") {
			t.Errorf("result %q does not mention light.kitchen", result.Content[0].Text)
		}
	})

	t.Run("data and target are merged", func(t *testing.T) {
		t.Parallel()

		var captured map[string]any
		var calls int
		var stateIDs []string
		client := newClient(&captured, &calls, &stateIDs)

		result, err := NewScriptHandlers().handleCallService(context.Background(), client, map[string]any{
			"domain":  "light",
			"service": "turn_on",
			"data":    map[string]any{"brightness": 255},
			"target":  map[string]any{"entity_id": "light.kitchen"},
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %s", result.Content[0].Text)
		}
		want := map[string]any{"brightness": 255, "entity_id": "light.kitchen"}
		if diff := cmp.Diff(want, captured); diff != "" {
			t.Errorf("service data mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("non-object target is refused before the call", func(t *testing.T) {
		t.Parallel()

		var captured map[string]any
		var calls int
		var stateIDs []string
		client := newClient(&captured, &calls, &stateIDs)

		result, err := NewScriptHandlers().handleCallService(context.Background(), client, map[string]any{
			"domain":  "light",
			"service": "turn_on",
			"target":  "light.kitchen",
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		if !result.IsError {
			t.Error("IsError = false, want true")
		}
		if !strings.Contains(result.Content[0].Text, "target must be an object") {
			t.Errorf("result %q does not contain %q", result.Content[0].Text, "target must be an object")
		}
		if calls != 0 {
			t.Errorf("CallService invoked %d times, want 0", calls)
		}
	})
}

func TestScriptHandlers_CallService_DataType(t *testing.T) {
	t.Parallel()

	newClient := func(captured *map[string]any, calls, responseCalls *int) *mockScriptClient {
		return &mockScriptClient{
			callServiceFn: func(_ context.Context, _, _ string, data map[string]any) ([]homeassistant.Entity, error) {
				*calls++
				*captured = data
				return nil, nil
			},
			callServiceWithResponseFn: func(context.Context, string, string, map[string]any) (map[string]any, error) {
				*responseCalls++
				return nil, nil
			},
			getStateFn: func(context.Context, string) (*homeassistant.Entity, error) {
				return nil, homeassistant.ErrEntityNotFound
			},
		}
	}

	refused := []struct {
		name string
		args map[string]any
	}{
		{
			name: "string data is refused before the call",
			args: map[string]any{"domain": "light", "service": "turn_on", "data": "light.kitchen"},
		},
		{
			name: "string data with a valid target is refused before the call",
			args: map[string]any{
				"domain": "light", "service": "turn_on",
				"data":   "light.kitchen",
				"target": map[string]any{"entity_id": "light.kitchen"},
			},
		},
		{
			name: "array data with return_response is refused before the call",
			args: map[string]any{"domain": "weather", "service": "get_forecasts", "data": []any{}, "return_response": true},
		},
	}
	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var captured map[string]any
			var calls, responseCalls int
			client := newClient(&captured, &calls, &responseCalls)

			result, err := NewScriptHandlers().handleCallService(context.Background(), client, tt.args)
			if err != nil {
				t.Fatalf("handleCallService() returned error: %v", err)
			}
			if !result.IsError {
				t.Error("IsError = false, want true")
			}
			if !strings.Contains(result.Content[0].Text, "data must be an object") {
				t.Errorf("result %q does not contain %q", result.Content[0].Text, "data must be an object")
			}
			if calls != 0 || responseCalls != 0 {
				t.Errorf("service invoked (CallService %d, CallServiceWithResponse %d), want 0 and 0", calls, responseCalls)
			}
		})
	}

	t.Run("data null calls the service with no data", func(t *testing.T) {
		t.Parallel()

		var captured map[string]any
		var calls, responseCalls int
		client := newClient(&captured, &calls, &responseCalls)

		result, err := NewScriptHandlers().handleCallService(context.Background(), client, map[string]any{
			"domain":  "light",
			"service": "turn_on",
			"data":    nil,
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %s", result.Content[0].Text)
		}
		if calls != 1 {
			t.Errorf("CallService invoked %d times, want 1", calls)
		}
		if captured != nil {
			t.Errorf("service data = %v, want nil", captured)
		}
	})
}

func TestScriptHandlers_CallService_NoWaitForTrigger(t *testing.T) {
	t.Parallel()

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})

	alwaysOn := func(getStateCalls *atomic.Int32) *mockScriptClient {
		return &mockScriptClient{
			callServiceFn: func(context.Context, string, string, map[string]any) ([]homeassistant.Entity, error) {
				return nil, nil
			},
			getStateFn: func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
				getStateCalls.Add(1)
				return &homeassistant.Entity{EntityID: entityID, State: "on"}, nil
			},
		}
	}

	assertQuiet := func(t *testing.T, result *mcp.ToolsCallResult, getStateCalls *atomic.Int32) string {
		t.Helper()
		if result.IsError {
			t.Fatalf("unexpected error result: %s", result.Content[0].Text)
		}
		text := result.Content[0].Text
		for _, unwanted := range []string{"warning", "State changes", "not confirmed"} {
			if strings.Contains(text, unwanted) {
				t.Errorf("result %q must not contain %q", text, unwanted)
			}
		}
		if n := getStateCalls.Load(); n != 0 {
			t.Errorf("GetState called %d times, want 0", n)
		}
		return text
	}

	t.Run("automation.trigger with data does not poll", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int32
		result, err := NewScriptHandlers().handleCallService(ctx, alwaysOn(&calls), map[string]any{
			"domain":  "automation",
			"service": "trigger",
			"data":    map[string]any{"entity_id": "automation.x"},
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		assertQuiet(t, result, &calls)
	})

	t.Run("automation.trigger with target does not poll and still names the entity", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int32
		result, err := NewScriptHandlers().handleCallService(ctx, alwaysOn(&calls), map[string]any{
			"domain":  "automation",
			"service": "trigger",
			"target":  map[string]any{"entity_id": "automation.x"},
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		text := assertQuiet(t, result, &calls)
		if !strings.Contains(text, "automation.x") {
			t.Errorf("result %q does not mention automation.x", text)
		}
	})

	t.Run("script.toggle with target does not poll and still names the entity", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int32
		result, err := NewScriptHandlers().handleCallService(ctx, alwaysOn(&calls), map[string]any{
			"domain":  "script",
			"service": "toggle",
			"target":  map[string]any{"entity_id": "script.morning_routine"},
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		text := assertQuiet(t, result, &calls)
		if !strings.Contains(text, "script.morning_routine") {
			t.Errorf("result %q does not mention script.morning_routine", text)
		}
	})

	t.Run("script called by object id does not poll", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int32
		result, err := NewScriptHandlers().handleCallService(ctx, alwaysOn(&calls), map[string]any{
			"domain":  "script",
			"service": "morning_routine",
			"data":    map[string]any{"entity_id": "script.morning_routine"},
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		assertQuiet(t, result, &calls)
	})

	t.Run("script.turn_on still does not poll", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int32
		result, err := NewScriptHandlers().handleCallService(ctx, alwaysOn(&calls), map[string]any{
			"domain":  "script",
			"service": "turn_on",
			"target":  map[string]any{"entity_id": "script.morning_routine"},
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		assertQuiet(t, result, &calls)
	})

	t.Run("script.turn_off still waits and reports an unconfirmed change", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int32
		result, err := NewScriptHandlers().handleCallService(ctx, alwaysOn(&calls), map[string]any{
			"domain":  "script",
			"service": "turn_off",
			"target":  map[string]any{"entity_id": "script.morning_routine"},
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %s", result.Content[0].Text)
		}
		if !strings.Contains(result.Content[0].Text, "state change not confirmed") {
			t.Errorf("result %q does not contain %q", result.Content[0].Text, "state change not confirmed")
		}
	})

	t.Run("automation.turn_on still waits and reports an unconfirmed change", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int32
		result, err := NewScriptHandlers().handleCallService(ctx, alwaysOn(&calls), map[string]any{
			"domain":  "automation",
			"service": "turn_on",
			"data":    map[string]any{"entity_id": "automation.x"},
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %s", result.Content[0].Text)
		}
		if !strings.Contains(result.Content[0].Text, "state change not confirmed") {
			t.Errorf("result %q does not contain %q", result.Content[0].Text, "state change not confirmed")
		}
	})

	t.Run("automation.turn_on reports the state flip", func(t *testing.T) {
		t.Parallel()

		var called atomic.Bool
		client := &mockScriptClient{
			callServiceFn: func(context.Context, string, string, map[string]any) ([]homeassistant.Entity, error) {
				called.Store(true)
				return nil, nil
			},
			getStateFn: func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
				state := "off"
				if called.Load() {
					state = "on"
				}
				return &homeassistant.Entity{EntityID: entityID, State: state}, nil
			},
		}

		result, err := NewScriptHandlers().handleCallService(ctx, client, map[string]any{
			"domain":  "automation",
			"service": "turn_on",
			"data":    map[string]any{"entity_id": "automation.x"},
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %s", result.Content[0].Text)
		}
		if !strings.Contains(result.Content[0].Text, "State changes: automation.x: off → on") {
			t.Errorf("result %q does not contain the off → on state change", result.Content[0].Text)
		}
	})
}

func TestScriptHandlers_CallService_ReturnResponseTarget(t *testing.T) {
	t.Parallel()

	var captured map[string]any
	client := &mockScriptClient{
		callServiceWithResponseFn: func(_ context.Context, _, _ string, data map[string]any) (map[string]any, error) {
			captured = data
			return map[string]any{"weather.home": map[string]any{"forecast": "sunny"}}, nil
		},
	}

	result, err := NewScriptHandlers().handleCallService(context.Background(), client, map[string]any{
		"domain":          "weather",
		"service":         "get_forecasts",
		"return_response": true,
		"target":          map[string]any{"entity_id": "weather.home"},
	})
	if err != nil {
		t.Fatalf("handleCallService() returned error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected error result: %s", result.Content[0].Text)
	}
	if got := captured["entity_id"]; got != "weather.home" {
		t.Errorf("response call data entity_id = %v, want weather.home (data %#v)", got, captured)
	}
}

func TestCallServiceTool_Schema(t *testing.T) {
	tool := NewScriptHandlers().callServiceTool()

	if len(tool.InputSchema.Properties) != 6 {
		t.Fatalf("property count = %d, want 6", len(tool.InputSchema.Properties))
	}
	targetSchema, ok := tool.InputSchema.Properties["target"]
	if !ok {
		t.Fatal("target property is missing")
	}
	if targetSchema.Type != "object" {
		t.Errorf("target type = %q, want object", targetSchema.Type)
	}
	responseSchema, ok := tool.InputSchema.Properties["return_response"]
	if !ok {
		t.Fatal("return_response property is missing")
	}
	if responseSchema.Type != "boolean" {
		t.Errorf("return_response type = %q, want boolean", responseSchema.Type)
	}
	if len(tool.InputSchema.Required) != 2 || tool.InputSchema.Required[0] != "domain" || tool.InputSchema.Required[1] != "service" {
		t.Errorf("required = %#v, want [domain service]", tool.InputSchema.Required)
	}
}

func TestFindScriptByID(t *testing.T) {
	t.Parallel()

	scriptWithAlias := &homeassistant.Script{
		EntityID:     "script.morning_routine",
		State:        "off",
		FriendlyName: "Morning Routine Script",
		Config: &homeassistant.ScriptConfig{
			Alias: "Morning Routine Script",
		},
	}

	tests := []struct {
		name         string
		searchID     string
		scripts      []homeassistant.Entity
		scriptMap    map[string]*homeassistant.Script
		wantFound    bool
		wantEntityID string
	}{
		{
			name:     "find by entity_id",
			searchID: "script.morning_routine",
			scripts: []homeassistant.Entity{
				{EntityID: "script.morning_routine", State: "off", Attributes: map[string]any{"friendly_name": "Morning Routine Script"}},
			},
			scriptMap: map[string]*homeassistant.Script{
				"morning_routine": scriptWithAlias,
			},
			wantFound:    true,
			wantEntityID: "script.morning_routine",
		},
		{
			name:     "find by alias - partial match",
			searchID: "morning routine",
			scripts: []homeassistant.Entity{
				{EntityID: "script.morning_routine", State: "off", Attributes: map[string]any{"friendly_name": "Morning Routine Script"}},
			},
			scriptMap: map[string]*homeassistant.Script{
				"morning_routine": scriptWithAlias,
			},
			wantFound:    true,
			wantEntityID: "script.morning_routine",
		},
		{
			name:     "find by alias - case insensitive",
			searchID: "MORNING ROUTINE",
			scripts: []homeassistant.Entity{
				{EntityID: "script.morning_routine", State: "off", Attributes: map[string]any{"friendly_name": "Morning Routine Script"}},
			},
			scriptMap: map[string]*homeassistant.Script{
				"morning_routine": scriptWithAlias,
			},
			wantFound:    true,
			wantEntityID: "script.morning_routine",
		},
		{
			name:     "find by friendly_name - partial match",
			searchID: "Script",
			scripts: []homeassistant.Entity{
				{EntityID: "script.morning_routine", State: "off", Attributes: map[string]any{"friendly_name": "Morning Routine Script"}},
			},
			scriptMap: map[string]*homeassistant.Script{
				"morning_routine": scriptWithAlias,
			},
			wantFound:    true,
			wantEntityID: "script.morning_routine",
		},
		{
			name:     "not found - no matching alias or friendly_name",
			searchID: "nonexistent",
			scripts: []homeassistant.Entity{
				{EntityID: "script.morning_routine", State: "off", Attributes: map[string]any{"friendly_name": "Morning Routine Script"}},
			},
			scriptMap: map[string]*homeassistant.Script{
				"morning_routine": scriptWithAlias,
			},
			wantFound: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &mockScriptClient{
				listScriptsFn: func(_ context.Context) ([]homeassistant.Entity, error) {
					return tt.scripts, nil
				},
				getScriptFn: func(_ context.Context, scriptID string) (*homeassistant.Script, error) {
					if s, ok := tt.scriptMap[scriptID]; ok {
						return s, nil
					}
					return nil, errors.New("not found")
				},
				getScriptConfigFn: scriptConfigsByEntity(scriptWithAlias),
			}

			h := &ScriptHandlers{}
			result, err := h.findScriptByID(context.Background(), client, tt.searchID)

			if tt.wantFound {
				if err != nil {
					t.Errorf("findScriptByID() unexpected error = %v", err)
					return
				}
				if result == nil {
					t.Error("findScriptByID() returned nil, want script")
					return
				}
				if result.EntityID != tt.wantEntityID {
					t.Errorf("findScriptByID() EntityID = %q, want %q", result.EntityID, tt.wantEntityID)
				}
			} else {
				if err == nil {
					t.Error("findScriptByID() expected error, got nil")
				}
			}
		})
	}
}

func TestManageScript_GetByFriendlyName(t *testing.T) {
	t.Parallel()

	scriptWithAlias := &homeassistant.Script{
		EntityID:     "script.morning_routine",
		State:        "off",
		FriendlyName: "Morning Routine Script",
		Config: &homeassistant.ScriptConfig{
			Alias:    "Morning Routine Script",
			Sequence: []any{map[string]any{"service": "light.turn_on"}},
		},
	}

	tests := []struct {
		name         string
		args         map[string]any
		setupClient  func() *mockScriptClient
		wantError    bool
		wantContains string
	}{
		{
			name: "get by alias - partial match",
			args: map[string]any{"action": "get", "script_id": "morning routine"},
			setupClient: func() *mockScriptClient {
				return &mockScriptClient{
					getScriptFn: func(_ context.Context, scriptID string) (*homeassistant.Script, error) {
						if scriptID == "morning routine" {
							return nil, errors.New("not found")
						}
						if scriptID == "morning_routine" {
							return scriptWithAlias, nil
						}
						return nil, errors.New("not found")
					},
					getScriptConfigFn: scriptConfigsByEntity(scriptWithAlias),
					listScriptsFn: func(_ context.Context) ([]homeassistant.Entity, error) {
						return []homeassistant.Entity{
							{EntityID: "script.morning_routine", State: "off", Attributes: map[string]any{"friendly_name": "Morning Routine Script"}},
						}, nil
					},
				}
			},
			wantContains: "Morning Routine Script",
		},
		{
			name: "get by friendly_name - case insensitive",
			args: map[string]any{"action": "get", "script_id": "MORNING"},
			setupClient: func() *mockScriptClient {
				return &mockScriptClient{
					getScriptFn: func(_ context.Context, scriptID string) (*homeassistant.Script, error) {
						if scriptID == "MORNING" {
							return nil, errors.New("not found")
						}
						if scriptID == "morning_routine" {
							return scriptWithAlias, nil
						}
						return nil, errors.New("not found")
					},
					getScriptConfigFn: scriptConfigsByEntity(scriptWithAlias),
					listScriptsFn: func(_ context.Context) ([]homeassistant.Entity, error) {
						return []homeassistant.Entity{
							{EntityID: "script.morning_routine", State: "off", Attributes: map[string]any{"friendly_name": "Morning Routine Script"}},
						}, nil
					},
				}
			},
			wantContains: "Morning Routine Script",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := NewScriptHandlers()
			result, err := h.handleManageScript(context.Background(), tt.setupClient(), tt.args)
			if err != nil {
				t.Fatalf("handleManageScript() unexpected error = %v", err)
			}

			if result.IsError != tt.wantError {
				t.Errorf("IsError = %v, want %v", result.IsError, tt.wantError)
			}

			content := result.Content[0].Text
			if tt.wantContains != "" && !strings.Contains(content, tt.wantContains) {
				t.Errorf("Expected content to contain %q, got: %s", tt.wantContains, content)
			}
		})
	}
}

func TestExtractEntityTargets(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		data     map[string]any
		expected []string
	}{
		{
			name:     "nil data",
			data:     nil,
			expected: []string{},
		},
		{
			name:     "no entity_id",
			data:     map[string]any{"brightness": 255},
			expected: []string{},
		},
		{
			name:     "single string entity_id",
			data:     map[string]any{"entity_id": "light.bedroom"},
			expected: []string{"light.bedroom"},
		},
		{
			name: "[]any slice entity_id",
			data: map[string]any{
				"entity_id": []any{"light.bedroom", "light.kitchen"},
			},
			expected: []string{"light.bedroom", "light.kitchen"},
		},
		{
			name: "[]string slice entity_id",
			data: map[string]any{
				"entity_id": []string{"light.bedroom", "light.kitchen"},
			},
			expected: []string{"light.bedroom", "light.kitchen"},
		},
		{
			name:     "empty string entity_id",
			data:     map[string]any{"entity_id": ""},
			expected: []string{},
		},
		{
			name: "empty []any slice",
			data: map[string]any{
				"entity_id": []any{},
			},
			expected: []string{},
		},
		{
			name: "mixed valid and invalid in []any",
			data: map[string]any{
				"entity_id": []any{"light.bedroom", 123, "light.kitchen"},
			},
			expected: []string{"light.bedroom", "light.kitchen"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := extractEntityTargets(tt.data)
			if len(got) != len(tt.expected) {
				t.Errorf("extractEntityTargets() length = %d, want %d", len(got), len(tt.expected))
				return
			}
			for i, exp := range tt.expected {
				if got[i] != exp {
					t.Errorf("extractEntityTargets()[%d] = %q, want %q", i, got[i], exp)
				}
			}
		})
	}
}

// TestScriptHandlers_IDNormalization tests that script_id inputs are properly normalized
// to avoid double-prefix bugs (e.g., script.script.morning_routine).
func TestScriptHandlers_IDNormalization(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name                string
		action              string
		inputID             string
		wantGetScriptID     string // For update action (now uses GetScript)
		wantUpdateScriptID  string
		wantDeleteScriptID  string
		wantServiceEntityID string // For execute action
		additionalArgs      map[string]any
	}{
		{
			name:               "update - with script. prefix",
			action:             "update",
			inputID:            "script.morning_routine",
			wantGetScriptID:    "script.morning_routine", // Should NOT be script.script.morning_routine
			wantUpdateScriptID: "morning_routine",        // Should strip prefix for REST API
			additionalArgs: map[string]any{
				"alias": "Updated Morning Routine",
			},
		},
		{
			name:               "update - without prefix",
			action:             "update",
			inputID:            "morning_routine",
			wantGetScriptID:    "script.morning_routine", // Should add prefix for GetScript
			wantUpdateScriptID: "morning_routine",
			additionalArgs: map[string]any{
				"alias": "Updated Morning Routine",
			},
		},
		{
			name:               "delete - with script. prefix",
			action:             "delete",
			inputID:            "script.morning_routine",
			wantDeleteScriptID: "morning_routine", // Should strip prefix for REST API
		},
		{
			name:               "delete - without prefix",
			action:             "delete",
			inputID:            "morning_routine",
			wantDeleteScriptID: "morning_routine",
		},
		{
			name:                "execute - with script. prefix",
			action:              "execute",
			inputID:             "script.morning_routine",
			wantServiceEntityID: "script.morning_routine", // Should NOT be script.script.morning_routine
		},
		{
			name:                "execute - without prefix",
			action:              "execute",
			inputID:             "morning_routine",
			wantServiceEntityID: "script.morning_routine", // Should add prefix
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &mockScriptClient{
				// Vestigial: GetEntityRegistry is no longer consulted by the update/patch write
				// guard (which now reads GetConfigFileEntry, defaulting to "present" when unset).
				getEntityRegistryFn: storageManagedRegistry("script.morning_routine"),
				// Non-nil Config so the update action's "no configuration to update" guard doesn't
				// refuse the write - this test only cares about ID normalization.
				getScriptFn: func(context.Context, string) (*homeassistant.Script, error) {
					return &homeassistant.Script{
						EntityID: "script.morning_routine",
						Config: &homeassistant.ScriptConfig{
							Alias:    "Morning Routine",
							Sequence: []any{map[string]any{"service": "light.turn_on"}},
						},
					}, nil
				},
			}
			h := &ScriptHandlers{}

			args := map[string]any{
				"action":    tt.action,
				"script_id": tt.inputID,
			}
			for k, v := range tt.additionalArgs {
				args[k] = v
			}

			_, err := h.handleManageScript(context.Background(), client, args)
			if err != nil {
				t.Fatalf("handleManageScript() unexpected error = %v", err)
			}

			// Verify correct IDs were used
			if tt.wantGetScriptID != "" && client.lastGetScriptID != tt.wantGetScriptID {
				t.Errorf("GetScript called with ID %q, want %q", client.lastGetScriptID, tt.wantGetScriptID)
			}
			if tt.wantUpdateScriptID != "" && client.lastUpdateScriptID != tt.wantUpdateScriptID {
				t.Errorf("UpdateScript called with ID %q, want %q", client.lastUpdateScriptID, tt.wantUpdateScriptID)
			}
			if tt.wantDeleteScriptID != "" && client.lastDeleteScriptID != tt.wantDeleteScriptID {
				t.Errorf("DeleteScript called with ID %q, want %q", client.lastDeleteScriptID, tt.wantDeleteScriptID)
			}
			if tt.wantServiceEntityID != "" {
				if entityID, ok := client.lastServiceData["entity_id"].(string); ok {
					if entityID != tt.wantServiceEntityID {
						t.Errorf("CallService entity_id %q, want %q", entityID, tt.wantServiceEntityID)
					}
				} else {
					t.Error("CallService data missing entity_id")
				}
			}
		})
	}
}

// TestScriptHandlers_UpdateDataPreservation tests that update preserves existing script data
// when using GetScript instead of GetState.
func TestScriptHandlers_UpdateDataPreservation(t *testing.T) {
	t.Parallel()

	// Full script configuration that should be preserved
	existingScript := &homeassistant.Script{
		EntityID:     "script.test_script",
		State:        "off",
		FriendlyName: "Original Name",
		Config: &homeassistant.ScriptConfig{
			Alias:       "Original Name",
			Description: "Original description",
			Mode:        "single",
			Icon:        "mdi:script-text",
			Sequence: []any{
				map[string]any{"service": "light.turn_on"},
				map[string]any{"delay": "00:00:05"},
			},
			Fields: map[string]any{
				"brightness": map[string]any{"description": "Brightness level"},
			},
		},
	}

	client := &mockScriptClient{
		getScriptFn: func(context.Context, string) (*homeassistant.Script, error) {
			return existingScript, nil
		},
		getEntityRegistryFn: storageManagedRegistry("script.test_script"),
	}

	h := &ScriptHandlers{}
	args := map[string]any{
		"action":    "update",
		"script_id": "test_script",
		"alias":     "Updated Name", // Only update the alias
	}

	_, err := h.handleManageScript(context.Background(), client, args)
	if err != nil {
		t.Fatalf("handleManageScript() unexpected error = %v", err)
	}

	// Verify that existing data was preserved
	if client.lastUpdateConfig == nil {
		t.Fatal("UpdateScript was not called with a config")
	}

	// Check that existing fields were preserved
	if client.lastUpdateConfig.Description != "Original description" {
		t.Errorf("Description not preserved: got %q, want %q", client.lastUpdateConfig.Description, "Original description")
	}
	if client.lastUpdateConfig.Mode != "single" {
		t.Errorf("Mode not preserved: got %q, want %q", client.lastUpdateConfig.Mode, "single")
	}
	if client.lastUpdateConfig.Icon != "mdi:script-text" {
		t.Errorf("Icon not preserved: got %q, want %q", client.lastUpdateConfig.Icon, "mdi:script-text")
	}
	if len(client.lastUpdateConfig.Sequence) != 2 {
		t.Errorf("Sequence not preserved: got %d items, want 2", len(client.lastUpdateConfig.Sequence))
	}
	if client.lastUpdateConfig.Fields == nil {
		t.Error("Fields not preserved: got nil")
	}

	// Check that the alias was updated
	if client.lastUpdateConfig.Alias != "Updated Name" {
		t.Errorf("Alias not updated: got %q, want %q", client.lastUpdateConfig.Alias, "Updated Name")
	}
}

func TestScriptHandlers_Update_FallbackSearch(t *testing.T) {
	t.Parallel()

	// normalizeScriptID("My Script Alias") guesses entity_id "script.My Script Alias",
	// which won't match anything — GetScript must fail, forcing the alias-search fallback.
	resolvedScript := &homeassistant.Script{
		EntityID:     "script.actual_slug",
		FriendlyName: "My Script Alias",
		Config: &homeassistant.ScriptConfig{
			Alias:    "My Script Alias",
			Sequence: []any{map[string]any{"service": "light.turn_on"}},
		},
	}

	client := &mockScriptClient{
		getScriptFn: func(_ context.Context, entityID string) (*homeassistant.Script, error) {
			// Accept both ID forms, mirroring how the real client normalizes either internally.
			if entityID == "script.actual_slug" || entityID == "actual_slug" {
				return resolvedScript, nil
			}
			return nil, errors.New("not found")
		},
		getScriptConfigFn: scriptConfigsByEntity(resolvedScript),
		listScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			return []homeassistant.Entity{{EntityID: "script.actual_slug", Attributes: map[string]any{"friendly_name": "My Script Alias"}}}, nil
		},
		getEntityRegistryFn: storageManagedRegistry("script.actual_slug"),
	}

	h := &ScriptHandlers{}
	args := map[string]any{
		"action":    "update",
		"script_id": "My Script Alias",
		"alias":     "Renamed",
	}

	result, err := h.handleManageScript(context.Background(), client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success via fallback search, got error: %s", result.Content[0].Text)
	}
	if client.lastUpdateScriptID != "actual_slug" {
		t.Errorf("UpdateScript called with config_id %q, want %q (re-derived from resolved entity, not the raw guess)", client.lastUpdateScriptID, "actual_slug")
	}
	if client.lastUpdateConfig == nil || len(client.lastUpdateConfig.Sequence) != 1 {
		t.Error("expected the resolved script's full Config (including Sequence) to be the update base, not a degraded empty config")
	}
}

func TestScriptHandlers_Update_RefusesWhenConfigNil(t *testing.T) {
	t.Parallel()

	client := &mockScriptClient{
		getScriptFn: func(context.Context, string) (*homeassistant.Script, error) {
			// GetScript succeeded but returned no Config - the exact case the old code
			// silently degraded on (`config.Alias = current.FriendlyName`).
			return &homeassistant.Script{EntityID: "script.test_script", FriendlyName: "Test Script", Config: nil}, nil
		},
	}

	h := &ScriptHandlers{}
	args := map[string]any{
		"action":    "update",
		"script_id": "test_script",
		"alias":     "New Name",
	}

	result, err := h.handleManageScript(context.Background(), client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsError {
		t.Fatalf("expected refusal when Config is nil, got success: %s", result.Content[0].Text)
	}
	if !strings.Contains(result.Content[0].Text, "no configuration") {
		t.Errorf("expected a 'no configuration to update' style refusal, got: %s", result.Content[0].Text)
	}
	if client.lastUpdateConfig != nil {
		t.Error("UpdateScript must NOT be called when Config is nil")
	}
}

func TestScriptHandlers_Patch_ReDerivesWriteTargetFromFallback(t *testing.T) {
	t.Parallel()

	resolvedScript := &homeassistant.Script{
		EntityID: "script.actual_slug",
		Config: &homeassistant.ScriptConfig{
			Alias:    "My Script Alias",
			Sequence: []any{map[string]any{"service": "light.turn_on"}},
		},
	}

	var capturedConfigID string
	client := &mockScriptClient{
		getScriptFn: func(_ context.Context, entityID string) (*homeassistant.Script, error) {
			// See TestScriptHandlers_Update_FallbackSearch for why both forms are accepted.
			if entityID == "script.actual_slug" || entityID == "actual_slug" {
				return resolvedScript, nil
			}
			return nil, errors.New("not found")
		},
		getScriptConfigFn: scriptConfigsByEntity(resolvedScript),
		listScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			return []homeassistant.Entity{{EntityID: "script.actual_slug", Attributes: map[string]any{"friendly_name": "My Script Alias"}}}, nil
		},
		updateScriptFn: func(_ context.Context, configID string, _ homeassistant.ScriptConfig) error {
			capturedConfigID = configID
			return nil
		},
		getEntityRegistryFn: storageManagedRegistry("script.actual_slug"),
	}

	h := &ScriptHandlers{}
	args := map[string]any{
		"action":    "patch",
		"script_id": "My Script Alias",
		"operations": []any{
			map[string]any{"op": "replace", "path": "/alias", "value": "Renamed"},
		},
	}

	result, err := h.handleManageScript(context.Background(), client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	if capturedConfigID != "actual_slug" {
		t.Errorf("UpdateScript called with config_id %q, want %q (re-derived from resolved entity)", capturedConfigID, "actual_slug")
	}
}

func TestScriptHandlers_Update_AmbiguousMatchRefused(t *testing.T) {
	t.Parallel()

	// Neither alias equals the search term "Light" exactly, so both are substring-only
	// matches - the ambiguous case findScriptForWrite must refuse rather than silently
	// picking whichever ListScripts happened to return first.
	kitchenLight := &homeassistant.Script{
		EntityID: "script.kitchen_light",
		Config:   &homeassistant.ScriptConfig{Alias: "Kitchen Light", Sequence: []any{map[string]any{"service": "light.turn_on"}}},
	}
	livingRoomLight := &homeassistant.Script{
		EntityID: "script.living_room_light",
		Config:   &homeassistant.ScriptConfig{Alias: "Living Room Light", Sequence: []any{map[string]any{"service": "light.turn_on"}}},
	}

	client := &mockScriptClient{
		getScriptFn: func(_ context.Context, entityID string) (*homeassistant.Script, error) {
			switch entityID {
			case "script.kitchen_light", "kitchen_light":
				return kitchenLight, nil
			case "script.living_room_light", "living_room_light":
				return livingRoomLight, nil
			default:
				return nil, errors.New("not found")
			}
		},
		getScriptConfigFn: scriptConfigsByEntity(kitchenLight, livingRoomLight),
		listScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			return []homeassistant.Entity{
				{EntityID: "script.kitchen_light"},
				{EntityID: "script.living_room_light"},
			}, nil
		},
	}

	h := &ScriptHandlers{}
	args := map[string]any{
		"action":    "update",
		"script_id": "Light",
		"mode":      "restart",
	}

	result, err := h.handleManageScript(context.Background(), client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsError {
		t.Fatalf("expected refusal for an ambiguous alias match, got success: %s", result.Content[0].Text)
	}
	if !strings.Contains(result.Content[0].Text, "ambiguous") {
		t.Errorf("expected an 'ambiguous' refusal, got: %s", result.Content[0].Text)
	}
	if client.lastUpdateConfig != nil {
		t.Error("UpdateScript must NOT be called when the identifier matches more than one script")
	}
}

func TestScriptHandlers_Update_NonNotFoundError_NoFallback(t *testing.T) {
	t.Parallel()

	listScriptsCalled := false
	client := &mockScriptClient{
		getScriptFn: func(context.Context, string) (*homeassistant.Script, error) {
			// A transient failure (WS disconnect, timeout, 500) - NOT "not found" - must
			// propagate as-is and must never trigger the alias-search fallback, which would
			// otherwise silently retarget the write via fuzzy matching.
			return nil, errors.New("connection timeout")
		},
		listScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			listScriptsCalled = true
			return []homeassistant.Entity{{EntityID: "script.kitchen_light"}}, nil
		},
	}

	h := &ScriptHandlers{}
	args := map[string]any{
		"action":    "update",
		"script_id": "kitchen_light",
		"mode":      "restart",
	}

	result, err := h.handleManageScript(context.Background(), client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsError {
		t.Fatalf("expected an error for a transient GetScript failure, got success: %s", result.Content[0].Text)
	}
	if !strings.Contains(result.Content[0].Text, "connection timeout") {
		t.Errorf("expected the original transient error to propagate, got: %s", result.Content[0].Text)
	}
	if strings.Contains(result.Content[0].Text, "tried as entity_id and alias/friendly_name") {
		t.Errorf("transient error must not degrade into the fallback's not-found message, got: %s", result.Content[0].Text)
	}
	if listScriptsCalled {
		t.Error("ListScripts (the alias-search fallback) must not be called for a non-not-found GetScript error")
	}
	if client.lastUpdateConfig != nil {
		t.Error("UpdateScript must NOT be called when the initial lookup fails transiently")
	}
}

func TestScriptHandlers_Update_FallbackResolvesToYAMLDefinedScript_Refuses(t *testing.T) {
	t.Parallel()

	resolvedScript := &homeassistant.Script{
		EntityID: "script.actual_slug",
		Config: &homeassistant.ScriptConfig{
			Alias:    "My Script Alias",
			Sequence: []any{map[string]any{"service": "light.turn_on"}},
		},
	}

	client := &mockScriptClient{
		getScriptFn: func(_ context.Context, entityID string) (*homeassistant.Script, error) {
			if entityID == "script.actual_slug" || entityID == "actual_slug" {
				return resolvedScript, nil
			}
			return nil, errors.New("not found")
		},
		getScriptConfigFn: scriptConfigsByEntity(resolvedScript),
		listScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			return []homeassistant.Entity{{EntityID: "script.actual_slug", Attributes: map[string]any{"friendly_name": "My Script Alias"}}}, nil
		},
		// The resolved script's id is absent from scripts.yaml, as if it were only ever
		// defined in YAML and never imported into storage.
		getConfigFileEntryFn: func(context.Context, string, string) (json.RawMessage, bool, error) {
			return nil, false, nil
		},
	}

	h := &ScriptHandlers{}
	args := map[string]any{
		"action":    "update",
		"script_id": "My Script Alias",
		"alias":     "Renamed",
	}

	result, err := h.handleManageScript(context.Background(), client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsError {
		t.Fatalf("expected the guard to refuse a write resolved via the fallback search, got success: %s", result.Content[0].Text)
	}
	if !strings.Contains(result.Content[0].Text, "scripts.yaml") {
		t.Errorf("expected a scripts.yaml refusal, got: %s", result.Content[0].Text)
	}
	if !strings.Contains(result.Content[0].Text, "script.actual_slug") {
		t.Errorf("expected the refusal to name the entity actually resolved via fallback, not just the caller's alias input, got: %s", result.Content[0].Text)
	}
	if client.lastUpdateConfig != nil {
		t.Error("UpdateScript must NOT be called when the fallback-resolved entity's id is absent from the file")
	}
}

// TestManageScript_YAMLDefinedGuard verifies that update/patch refuse to write a script whose
// id is not present in scripts.yaml instead of silently creating a duplicate orphan entity,
// and that a failed stored-entry read refuses the write (fail closed).
func TestManageScript_YAMLDefinedGuard(t *testing.T) {
	t.Parallel()

	baseConfig := &homeassistant.ScriptConfig{
		Alias:    "Example Toggle",
		Mode:     "single",
		Sequence: []any{map[string]any{"action": "script.old_name"}},
	}
	updateArgs := map[string]any{
		"action":    "update",
		"script_id": "example_toggle",
		"alias":     "Updated Example Toggle",
	}
	patchArgs := map[string]any{
		"action":    "patch",
		"script_id": "example_toggle",
		"operations": []any{
			map[string]any{"op": "replace", "path": "/sequence/0/action", "value": "script.new_name"},
		},
	}

	h := &ScriptHandlers{}

	t.Run("update refuses when the id is absent from scripts.yaml", func(t *testing.T) {
		t.Parallel()
		updateCalled := false
		client := &UniversalMockClient{}
		client.GetScriptFn = func(context.Context, string) (*homeassistant.Script, error) {
			cfg := *baseConfig
			return &homeassistant.Script{EntityID: "script.example_toggle", Config: &cfg}, nil
		}
		client.UpdateScriptFn = func(context.Context, string, homeassistant.ScriptConfig) error {
			updateCalled = true
			return nil
		}
		client.GetConfigFileEntryFn = func(context.Context, string, string) (json.RawMessage, bool, error) {
			return nil, false, nil
		}

		result, err := h.handleManageScript(context.Background(), client, updateArgs)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !result.IsError {
			t.Fatalf("expected refusal, got success: %s", result.Content[0].Text)
		}
		if !strings.Contains(result.Content[0].Text, "scripts.yaml") {
			t.Errorf("expected refusal to name scripts.yaml, got: %s", result.Content[0].Text)
		}
		if updateCalled {
			t.Error("UpdateScript must NOT be called when the id is confirmed absent from the file")
		}
	})

	t.Run("patch refuses when the id is absent from scripts.yaml", func(t *testing.T) {
		t.Parallel()
		updateCalled := false
		client := &UniversalMockClient{}
		client.GetScriptFn = func(context.Context, string) (*homeassistant.Script, error) {
			cfg := *baseConfig
			return &homeassistant.Script{EntityID: "script.example_toggle", Config: &cfg}, nil
		}
		client.UpdateScriptFn = func(context.Context, string, homeassistant.ScriptConfig) error {
			updateCalled = true
			return nil
		}
		client.GetConfigFileEntryFn = func(context.Context, string, string) (json.RawMessage, bool, error) {
			return nil, false, nil
		}

		result, err := h.handleManageScript(context.Background(), client, patchArgs)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !result.IsError {
			t.Fatalf("expected refusal, got success: %s", result.Content[0].Text)
		}
		if !strings.Contains(result.Content[0].Text, "scripts.yaml") {
			t.Errorf("expected refusal to name scripts.yaml, got: %s", result.Content[0].Text)
		}
		if updateCalled {
			t.Error("UpdateScript must NOT be called when the id is confirmed absent from the file")
		}
	})

	t.Run("update is refused when the stored entry cannot be read (fail closed)", func(t *testing.T) {
		t.Parallel()
		updateCalled := false
		client := &UniversalMockClient{}
		client.GetScriptFn = func(context.Context, string) (*homeassistant.Script, error) {
			cfg := *baseConfig
			return &homeassistant.Script{EntityID: "script.example_toggle", Config: &cfg}, nil
		}
		client.UpdateScriptFn = func(context.Context, string, homeassistant.ScriptConfig) error {
			updateCalled = true
			return nil
		}
		client.GetConfigFileEntryFn = func(context.Context, string, string) (json.RawMessage, bool, error) {
			return nil, false, errors.New("probe unavailable")
		}

		result, err := h.handleManageScript(context.Background(), client, updateArgs)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !result.IsError {
			t.Fatalf("expected a refusal (the unread entry could hide a blueprint reference), got: %s", result.Content[0].Text)
		}
		assertContainsAll(t, result.Content[0].Text, []string{"could not read the stored script config", "probe unavailable", "nothing was written"})
		if updateCalled {
			t.Error("UpdateScript must NOT be called when the stored entry could not be read")
		}
	})

	t.Run("update proceeds when the id is present in scripts.yaml", func(t *testing.T) {
		t.Parallel()
		client := &UniversalMockClient{}
		client.GetScriptFn = func(context.Context, string) (*homeassistant.Script, error) {
			cfg := *baseConfig
			return &homeassistant.Script{EntityID: "script.example_toggle", Config: &cfg}, nil
		}
		client.UpdateScriptFn = func(context.Context, string, homeassistant.ScriptConfig) error { return nil }
		client.GetConfigFileEntryFn = func(context.Context, string, string) (json.RawMessage, bool, error) {
			return json.RawMessage("{}"), true, nil
		}

		result, err := h.handleManageScript(context.Background(), client, updateArgs)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.IsError {
			t.Fatalf("expected success, got error: %s", result.Content[0].Text)
		}
	})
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

func TestManageScript_Create_MaxField(t *testing.T) {
	t.Parallel()

	var capturedConfig *homeassistant.ScriptConfig
	client := &mockScriptClient{
		createScriptFn: func(_ context.Context, _ string, config homeassistant.ScriptConfig) error {
			configCopy := config
			capturedConfig = &configCopy
			return nil
		},
	}
	h := &ScriptHandlers{}
	args := map[string]any{
		"action":    "create",
		"script_id": "parallel_script",
		"alias":     "Parallel Script",
		"mode":      "parallel",
		"max":       float64(4),
		"sequence":  []any{map[string]any{"service": "light.turn_on"}},
	}
	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})

	result, err := h.handleManageScript(ctx, client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got: %s", result.Content[0].Text)
	}
	if capturedConfig == nil {
		t.Fatal("expected CreateScript to be called")
	}
	if capturedConfig.Max != 4 {
		t.Errorf("Max = %d, want 4", capturedConfig.Max)
	}
}

func TestManageScript_Update_MaxPreservation(t *testing.T) {
	t.Parallel()

	// Script update starts from *current.Config, so Max is preserved automatically
	// once the struct field exists. This test confirms the contract holds.
	client := &mockScriptClient{
		getScriptFn: func(_ context.Context, _ string) (*homeassistant.Script, error) {
			return &homeassistant.Script{
				EntityID: "script.test_script",
				Config: &homeassistant.ScriptConfig{
					Alias:    "Test Script",
					Mode:     "parallel",
					Max:      8,
					Sequence: []any{map[string]any{"service": "light.turn_on"}},
				},
			}, nil
		},
		getEntityRegistryFn: storageManagedRegistry("script.test_script"),
	}
	h := &ScriptHandlers{}
	args := map[string]any{
		"action":    "update",
		"script_id": "test_script",
		"alias":     "Updated Script",
		// deliberately no "max" arg
	}
	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})

	result, err := h.handleManageScript(ctx, client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got: %s", result.Content[0].Text)
	}
	if client.lastUpdateConfig == nil {
		t.Fatal("expected UpdateScript to be called")
	}
	if client.lastUpdateConfig.Max != 8 {
		t.Errorf("Max = %d, want 8 (must be preserved when not in args)", client.lastUpdateConfig.Max)
	}
}

// TestIsNotFoundError covers N3's status-code fast path plus the substring fallback it
// deliberately keeps: HA's config API returns 400 (not 404) with body {"message":"Resource not
// found"} for YAML-defined/orphan scripts (DeleteScript's registry fallback relies on this
// classifying as not-found), so a non-404 APIError must still fall through to the message check.
func TestIsNotFoundError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil error", nil, false},
		{"APIError 404", &homeassistant.APIError{StatusCode: 404, Message: "scene not found: x"}, true},
		{"APIError 400 with not-found message", &homeassistant.APIError{StatusCode: 400, Message: "Resource not found"}, true},
		{"APIError 502 without not-found text", &homeassistant.APIError{StatusCode: 502, Message: "Bad Gateway"}, false},
		{"plain not-found error", errors.New("scene not found: x"), true},
		{"plain unrelated error", errors.New("connection timeout"), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := isNotFoundError(tt.err); got != tt.want {
				t.Errorf("isNotFoundError(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

// =============================================================================
// Issue #311: patch preserves key order (scripts)
// =============================================================================

// issue311ScriptJSON is a script as HA returns it. "fields" (and each field's
// own keys) and the sequence's variables action are deliberately not sorted:
// HA's script editor shows fields in this order, and variables render
// sequentially ("alpha" references "zeta").
const issue311ScriptJSON = `{
	"alias": "Heat",
	"description": "old",
	"mode": "single",
	"fields": {
		"zone": {"selector": {"text": {}}, "name": "Zone"},
		"temp": {"required": true, "name": "Temp"}
	},
	"sequence": [
		{"variables": {"zeta": "1", "alpha": "{{ zeta }}"}},
		{"action": "light.turn_on", "target": {"entity_id": "light.a"}},
		{"action": "light.turn_on", "target": {"entity_id": "light.b"}}
	]
}`

// orderedScriptPatch mirrors orderedAutomationPatch for manage_script.
func orderedScriptPatch(t *testing.T, cfgJSON, rawArgs string, withOrder bool) (*mcp.ToolsCallResult, []string) {
	t.Helper()
	var writes []string
	client := &UniversalMockClient{}
	client.GetScriptFn = func(context.Context, string) (*homeassistant.Script, error) {
		var cfg homeassistant.ScriptConfig
		if err := json.Unmarshal([]byte(cfgJSON), &cfg); err != nil {
			return nil, err
		}
		return &homeassistant.Script{EntityID: "script.heat", Config: &cfg}, nil
	}
	client.UpdateScriptFn = func(_ context.Context, _ string, cfg homeassistant.ScriptConfig) error {
		b, err := json.Marshal(cfg)
		if err != nil {
			t.Errorf("marshaling written config: %v", err)
		}
		writes = append(writes, string(b))
		return nil
	}
	client.GetEntityRegistryFn = storageManagedRegistry("script.heat")

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})
	orderedCtx, args := ctxWithRawArgs(t, ctx, rawArgs)
	if withOrder {
		ctx = orderedCtx
	}
	result, err := (&ScriptHandlers{}).handleManageScript(ctx, client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	return result, writes
}

// TestScriptPatch_Issue311_KeepsFieldsAndVariablesOrder pins Review Focus trap
// 1 for scripts: KeyOrder is reassigned after mapToStruct.
func TestScriptPatch_Issue311_KeepsFieldsAndVariablesOrder(t *testing.T) {
	t.Parallel()

	raw := `{"action":"patch","script_id":"heat","operations":[{"op":"replace","path":"/description","value":"new"}]}`
	for _, withOrder := range []bool{true, false} {
		_, writes := orderedScriptPatch(t, issue311ScriptJSON, raw, withOrder)
		got := singleWrite(t, writes)
		want := compactJSON(t, strings.Replace(issue311ScriptJSON, `"old"`, `"new"`, 1))
		if got != want {
			t.Errorf("withOrder=%v: written config lost HA's key order\n got: %s\nwant: %s", withOrder, got, want)
		}
	}
}

// TestScriptPatch_CallerOrderOnAddVariables: a variables action appended by
// the caller keeps the caller's key order.
func TestScriptPatch_CallerOrderOnAddVariables(t *testing.T) {
	t.Parallel()

	raw := `{"action":"patch","script_id":"heat","operations":[` +
		`{"op":"add","path":"/sequence/1","value":{"variables":{"zz":"1","mm":"{{ zz }}","aa":"{{ mm }}"}}}]}`
	_, writes := orderedScriptPatch(t, issue311ScriptJSON, raw, true)
	got := singleWrite(t, writes)
	want := `"sequence":[{"variables":{"zeta":"1","alpha":"{{ zeta }}"}},` +
		`{"variables":{"zz":"1","mm":"{{ zz }}","aa":"{{ mm }}"}},` +
		`{"action":"light.turn_on","target":{"entity_id":"light.a"}},` +
		`{"action":"light.turn_on","target":{"entity_id":"light.b"}}]`
	if !strings.Contains(got, want) {
		t.Errorf("sequence order after insert is wrong\n got: %s\nwant substring: %s", got, want)
	}
}

// TestScriptPatch_SemanticReplaceSharesCallerOrder: one semantic op matching
// two sequence steps writes the caller's value order into both.
func TestScriptPatch_SemanticReplaceSharesCallerOrder(t *testing.T) {
	t.Parallel()

	raw := `{"action":"patch","script_id":"heat","operations":[` +
		`{"op":"replace","match":{"action":"light.turn_on"},"section":"sequence","field":"target",` +
		`"value":{"entity_id":"light.c","area_id":"kitchen"}}]}`
	_, writes := orderedScriptPatch(t, issue311ScriptJSON, raw, true)
	got := singleWrite(t, writes)
	if n := strings.Count(got, `"target":{"entity_id":"light.c","area_id":"kitchen"}`); n != 2 {
		t.Errorf("expected both matched steps in caller order, found %d\n got: %s", n, got)
	}
}

// TestScriptPatch_ReorderOnlyReplaceWrites pins Review Focus trap 2 for
// scripts: a replace that only restores the order of fields must write.
func TestScriptPatch_ReorderOnlyReplaceWrites(t *testing.T) {
	t.Parallel()

	sorted := strings.Replace(issue311ScriptJSON,
		`"zone": {"selector": {"text": {}}, "name": "Zone"},
		"temp": {"required": true, "name": "Temp"}`,
		`"temp": {"name": "Temp", "required": true},
		"zone": {"name": "Zone", "selector": {"text": {}}}`, 1)
	if sorted == issue311ScriptJSON {
		t.Fatal("test setup: fields replacement did not apply")
	}
	raw := `{"action":"patch","script_id":"heat","operations":[` +
		`{"op":"replace","path":"/fields","value":{"zone":{"selector":{"text":{}},"name":"Zone"},"temp":{"required":true,"name":"Temp"}}}]}`
	result, writes := orderedScriptPatch(t, sorted, raw, true)
	got := singleWrite(t, writes)
	if want := `"fields":{"zone":{"selector":{"text":{}},"name":"Zone"},"temp":{"required":true,"name":"Temp"}}`; !strings.Contains(got, want) {
		t.Errorf("reorder-only replace did not write the caller's order\n got: %s\nwant substring: %s", got, want)
	}
	if !strings.Contains(result.Content[0].Text, "patched successfully") {
		t.Errorf("expected success message, got: %s", result.Content[0].Text)
	}
}

// TestScriptPatch_IdenticalPatchSkipsWrite: content and order unchanged -> no
// write and no reload.
func TestScriptPatch_IdenticalPatchSkipsWrite(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		raw       string
		withOrder bool
	}{
		{
			name: "replace fields with same content and same caller order",
			raw: `{"action":"patch","script_id":"heat","operations":[` +
				`{"op":"replace","path":"/fields","value":{"zone":{"selector":{"text":{}},"name":"Zone"},"temp":{"required":true,"name":"Temp"}}}]}`,
			withOrder: true,
		},
		{
			name:      "replace scalar with same value, no argument order",
			raw:       `{"action":"patch","script_id":"heat","operations":[{"op":"replace","path":"/description","value":"old"}]}`,
			withOrder: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result, writes := orderedScriptPatch(t, issue311ScriptJSON, tt.raw, tt.withOrder)
			if len(writes) != 0 {
				t.Errorf("identical patch must not write, got %d writes: %v", len(writes), writes)
			}
			if !strings.Contains(result.Content[0].Text, "no changes") {
				t.Errorf("expected 'no changes', got: %s", result.Content[0].Text)
			}
		})
	}
}

// TestScriptPatch_DryRunOutputUnchangedByOrder: dry-run renders the same
// compact diff with or without argument order, and never writes.
func TestScriptPatch_DryRunOutputUnchangedByOrder(t *testing.T) {
	t.Parallel()

	raw := `{"action":"patch","script_id":"heat","dry_run":true,"operations":[` +
		`{"op":"replace","path":"/sequence/0/variables","value":{"zz":"1","aa":"2"}}]}`
	want := "Dry-run result for script 'heat' (1 operations, NOT saved):\n" +
		"1. replace /sequence/0/variables\n" +
		"   before: {\"alpha\":\"{{ zeta }}\",\"zeta\":\"1\"}\n" +
		"   after:  {\"aa\":\"2\",\"zz\":\"1\"}\n"
	for _, withOrder := range []bool{true, false} {
		result, writes := orderedScriptPatch(t, issue311ScriptJSON, raw, withOrder)
		if len(writes) != 0 {
			t.Errorf("withOrder=%v: dry-run must not write, got %v", withOrder, writes)
		}
		if got := result.Content[0].Text; got != want {
			t.Errorf("withOrder=%v: dry-run output changed\n got: %q\nwant: %q", withOrder, got, want)
		}
	}
}

// lossyOrderedScriptJSON is orderedScriptJSON as a UI-created script stores it, with keys ha-mcp's
// encoding drops (description "", fields {}): a reorder-only save posts a body that differs from
// the running raw config as a dict, so Home Assistant reloads the script.
const lossyOrderedScriptJSON = `{"alias":"Morning Routine","description":"","mode":"single","fields":{},` +
	`"sequence":[{"action":"light.turn_on","target":{"entity_id":"light.x"}}]}`

// TestManageScript_LossyReorderSave_PollsReload verifies that a reorder-only change is not reported
// as order-only when the posted body differs from the running raw config as a dict: Home Assistant
// reloads the script then, so the handler must poll for the new config.
func TestManageScript_LossyReorderSave_PollsReload(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		raw  string
	}{
		{
			name: "patch reorders a step",
			raw: `{"action":"patch","script_id":"morning_routine","operations":[` +
				`{"op":"replace","path":"/sequence/0","value":{"target":{"entity_id":"light.x"},"action":"light.turn_on"}}]}`,
		},
		{
			name: "update resends the sequence in another key order",
			raw: `{"action":"update","script_id":"morning_routine",` +
				`"sequence":[{"target":{"entity_id":"light.x"},"action":"light.turn_on"}]}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := postSaveScriptClientJSON(t, lossyOrderedScriptJSON, true, "off")
			var written atomic.Bool
			var readsAfterWrite atomic.Int32
			getConfig, updateScript := client.GetScriptConfigFn, client.UpdateScriptFn
			client.GetScriptConfigFn = func(ctx context.Context, id string) (*homeassistant.ScriptConfig, error) {
				if written.Load() {
					readsAfterWrite.Add(1)
				}
				return getConfig(ctx, id)
			}
			client.UpdateScriptFn = func(ctx context.Context, id string, cfg homeassistant.ScriptConfig) error {
				written.Store(true)
				return updateScript(ctx, id, cfg)
			}

			ctx, cancel := context.WithTimeout(fastAutomationCtx(), 10*time.Second)
			defer cancel()
			ctx, args := ctxWithRawArgs(t, ctx, tt.raw)
			result, err := NewScriptHandlers().handleManageScript(ctx, client, args)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			text := result.Content[0].Text
			if result.IsError {
				t.Fatalf("expected success, got error: %s", text)
			}
			if !written.Load() {
				t.Fatalf("the change must be written: %s", text)
			}
			for _, unwanted := range []string{scriptOrderOnlyWarning, scriptReloadPendingWarning, scriptLoadFailedWarning} {
				if strings.Contains(text, unwanted) {
					t.Errorf("unexpected warning %q in: %s", unwanted, text)
				}
			}
			if readsAfterWrite.Load() == 0 {
				t.Errorf("post-save poll did not run")
			}
		})
	}
}

func TestCallService_JSONIsPure(t *testing.T) {
	t.Parallel()

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})
	args := map[string]any{"domain": "light", "service": "turn_on", "data": map[string]any{"entity_id": "light.a"}, "format": "json"}
	client := func(flips bool) *mockScriptClient {
		var called atomic.Bool
		return &mockScriptClient{
			callServiceFn: func(context.Context, string, string, map[string]any) ([]homeassistant.Entity, error) {
				called.Store(true)
				return nil, nil
			},
			getStateFn: func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
				state := "off"
				if flips && called.Load() {
					state = "on"
				}
				return &homeassistant.Entity{EntityID: entityID, State: state}, nil
			},
		}
	}

	t.Run("confirmed change is a field", func(t *testing.T) {
		t.Parallel()

		result, err := NewScriptHandlers().handleCallService(ctx, client(true), args)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		fields := jsonObjectFields(t, pureJSONText(t, result))
		want := compactJSON(t, `[{"entity_id":"light.a","old_state":"off","new_state":"on"}]`)
		if fields["state_changes"] != want {
			t.Errorf("state_changes = %s, want %s", fields["state_changes"], want)
		}
		if len(result.Content) != 1 {
			t.Errorf("len(Content) = %d, want 1", len(result.Content))
		}
	})

	t.Run("unconfirmed change is a WARNING block", func(t *testing.T) {
		t.Parallel()

		result, err := NewScriptHandlers().handleCallService(ctx, client(false), args)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, has := jsonObjectFields(t, pureJSONText(t, result))["state_changes"]; has {
			t.Error("no confirmed change, so no state_changes field")
		}
		if len(result.Content) != 2 {
			t.Fatalf("len(Content) = %d, want 2 (JSON + WARNING)", len(result.Content))
		}
		if got, want := result.Content[1].Text, "WARNING: state change not confirmed within timeout for: light.a"; got != want {
			t.Errorf("warning = %q, want %q", got, want)
		}
	})
}

// TestManageScript_Get_StoredBlueprint pins #427 for scripts: get reads the stored entry
// (domain script, config id = object id) and shows its blueprint reference.
func TestManageScript_Get_StoredBlueprint(t *testing.T) {
	t.Parallel()

	var gotDomain, gotID string
	client := &UniversalMockClient{
		GetScriptFn: func(context.Context, string) (*homeassistant.Script, error) {
			return &homeassistant.Script{
				EntityID: "script.notify_me",
				State:    "off",
				Config: &homeassistant.ScriptConfig{
					Alias:    "Notify me",
					Sequence: []any{map[string]any{"action": "notify.send_message"}},
				},
			}, nil
		},
		GetConfigFileEntryFn: func(_ context.Context, domain, configID string) (json.RawMessage, bool, error) {
			gotDomain, gotID = domain, configID
			return json.RawMessage(`{"alias":"Notify me","use_blueprint":{"path":"homeassistant/confirmable_notification.yaml","input":{"notify_device":"d1"}}}`), true, nil
		},
	}
	result, err := (&ScriptHandlers{}).handleManageScript(context.Background(), client,
		map[string]any{"action": "get", "script_id": "script.notify_me"})
	if err != nil {
		t.Fatalf("handleManageScript() error = %v", err)
	}
	text := result.Content[0].Text
	if result.IsError {
		t.Fatalf("unexpected error result: %s", text)
	}
	if gotDomain != "script" || gotID != "notify_me" {
		t.Errorf("GetConfigFileEntry called with (%q, %q), want (script, notify_me)", gotDomain, gotID)
	}
	if !strings.Contains(text, "Blueprint: homeassistant/confirmable_notification.yaml\n") || !strings.Contains(text, "Sequence (") {
		t.Errorf("output lacks the stored blueprint or the Sequence section\n%s", text)
	}
}

// TestManageScript_Get_StoredReadErrorIgnored pins that a failing stored-entry read never
// fails get.
func TestManageScript_Get_StoredReadErrorIgnored(t *testing.T) {
	t.Parallel()

	get := func(entryFn func(context.Context, string, string) (json.RawMessage, bool, error)) string {
		client := &UniversalMockClient{
			GetScriptFn: func(context.Context, string) (*homeassistant.Script, error) {
				return &homeassistant.Script{
					EntityID: "script.notify_me",
					Config:   &homeassistant.ScriptConfig{Alias: "Notify me", Sequence: []any{map[string]any{"action": "notify.send_message"}}},
				}, nil
			},
			GetConfigFileEntryFn: entryFn,
		}
		result, err := (&ScriptHandlers{}).handleManageScript(context.Background(), client,
			map[string]any{"action": "get", "script_id": "notify_me"})
		if err != nil {
			t.Fatalf("handleManageScript() error = %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %s", result.Content[0].Text)
		}
		return result.Content[0].Text
	}

	want := get(func(context.Context, string, string) (json.RawMessage, bool, error) { return nil, false, nil })
	got := get(func(context.Context, string, string) (json.RawMessage, bool, error) {
		return nil, false, errors.New("boom")
	})
	if got != want {
		t.Errorf("output differs from the no-read output\n got: %s\nwant: %s", got, want)
	}
}

// TestManageScript_Get_ByAlias_ReadsStoredEntryOfResolvedScript pins that get by alias reads the
// stored entry under the resolved script's own object id, not under the alias the caller typed.
func TestManageScript_Get_ByAlias_ReadsStoredEntryOfResolvedScript(t *testing.T) {
	t.Parallel()

	const alias = "Notify Me Please"
	var gotDomain, gotID string
	client := &UniversalMockClient{
		GetScriptFn: func(context.Context, string) (*homeassistant.Script, error) {
			return nil, errors.New("not found")
		},
		GetScriptConfigFn: scriptConfigsByEntity(&homeassistant.Script{
			EntityID: "script.notify_me",
			Config: &homeassistant.ScriptConfig{
				Alias:    alias,
				Sequence: []any{map[string]any{"action": "notify.send_message"}},
			},
		}),
		ListScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			return []homeassistant.Entity{{EntityID: "script.notify_me", State: "off"}}, nil
		},
		GetConfigFileEntryFn: func(_ context.Context, domain, configID string) (json.RawMessage, bool, error) {
			gotDomain, gotID = domain, configID
			return json.RawMessage(`{"alias":"Notify Me Please","use_blueprint":{"path":"homeassistant/notify.yaml"}}`), true, nil
		},
	}

	result, err := (&ScriptHandlers{}).handleManageScript(context.Background(), client,
		map[string]any{"action": "get", "script_id": "notify me please"})
	if err != nil {
		t.Fatalf("handleManageScript() error = %v", err)
	}
	text := result.Content[0].Text
	if result.IsError {
		t.Fatalf("unexpected error result: %s", text)
	}
	if gotDomain != "script" || gotID != "notify_me" {
		t.Errorf("GetConfigFileEntry called with (%q, %q), want (script, notify_me)", gotDomain, gotID)
	}
	if !strings.Contains(text, "Blueprint: homeassistant/notify.yaml\n") {
		t.Errorf("output lacks the stored blueprint\n%s", text)
	}
}

// TestManageScript_Patch_PlainRemoveSequence_SendsNoSequenceKey pins the encoding of a plain
// (non-blueprint) script whose patch removes /sequence: the written body has no "sequence" key
// (Home Assistant answers it with a validation error) instead of "sequence":null.
func TestManageScript_Patch_PlainRemoveSequence_SendsNoSequenceKey(t *testing.T) {
	t.Parallel()

	var written []byte
	updateCalled := false
	client := &UniversalMockClient{
		GetScriptFn: func(context.Context, string) (*homeassistant.Script, error) {
			return &homeassistant.Script{
				EntityID: "script.example_toggle",
				Config: &homeassistant.ScriptConfig{
					Alias:    "Example Toggle",
					Mode:     "single",
					Sequence: []any{map[string]any{"action": "script.old_name"}},
				},
			}, nil
		},
		GetConfigFileEntryFn: func(context.Context, string, string) (json.RawMessage, bool, error) {
			return json.RawMessage(`{"alias":"Example Toggle","mode":"single","sequence":[{"action":"script.old_name"}]}`), true, nil
		},
		UpdateScriptFn: func(_ context.Context, _ string, cfg homeassistant.ScriptConfig) error {
			updateCalled = true
			enc, err := json.Marshal(cfg)
			if err != nil {
				t.Errorf("encoding the written config: %v", err)
			}
			written = enc
			return nil
		},
	}

	_, err := (&ScriptHandlers{}).handleManageScript(fastAutomationCtx(), client, map[string]any{
		"action":     "patch",
		"script_id":  "example_toggle",
		"operations": []any{map[string]any{"op": "remove", "path": "/sequence"}},
	})
	if err != nil {
		t.Fatalf("handleManageScript() error = %v", err)
	}
	if !updateCalled {
		t.Fatal("UpdateScript was not called")
	}
	var body map[string]any
	if err := json.Unmarshal(written, &body); err != nil {
		t.Fatalf("decoding the written config %s: %v", written, err)
	}
	if _, has := body["sequence"]; has {
		t.Errorf("written config must not carry a sequence key, got: %s", written)
	}
	if body["alias"] != "Example Toggle" {
		t.Errorf("the other keys must be kept, got: %s", written)
	}
}
