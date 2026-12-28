package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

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
