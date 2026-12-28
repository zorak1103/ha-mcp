package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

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
		getEntityRegistryEntryFn    func(ctx context.Context, entityID string) (*homeassistant.EntityRegistryEntry, error)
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
			// The key comes from the single-entry read; only the fallback's list read fails.
			name: "not found but registry lookup fails",
			args: map[string]any{
				"action":    "delete",
				"script_id": "script.example_toggle_2",
			},
			getEntityRegistryEntryFn: registryEntryByID(homeassistant.EntityRegistryEntry{
				EntityID: "script.example_toggle_2", UniqueID: "example_toggle_2",
			}),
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
				getEntityRegistryEntryFn:    tt.getEntityRegistryEntryFn,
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
