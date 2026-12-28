package homeassistant

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/config"
	"github.com/zorak1103/ha-mcp/internal/logging"
)

func TestWSClientImpl_ListAutomations(t *testing.T) {
	t.Parallel()

	entities := []Entity{
		{EntityID: "automation.morning_lights", State: "on", Attributes: map[string]any{"friendly_name": "Morning Lights", "last_triggered": "2024-01-01T08:00:00"}},
		{EntityID: "light.living_room", State: "on"},
		{EntityID: "automation.night_mode", State: "off", Attributes: map[string]any{"friendly_name": "Night Mode"}},
		{EntityID: "sensor.temp", State: "22"},
	}

	impl := newWSClientImplWithSender(&mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			if cmdType == cmdGetStates {
				return makeWSResultMsg(entities), nil
			}
			return nil, errors.New("unexpected command")
		},
	})

	ctx := context.Background()
	automations, err := impl.ListAutomations(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(automations) != 2 {
		t.Errorf("got %d automations, want 2", len(automations))
	}
}

func TestListAutomations_ReadsConfigID(t *testing.T) {
	t.Parallel()

	entities := []Entity{
		{EntityID: "automation.a", State: "on", Attributes: map[string]any{"friendly_name": "A", "id": "cfg_a"}},
		{EntityID: "automation.b", State: "on", Attributes: map[string]any{"friendly_name": "B"}},
	}
	impl := newWSClientImplWithSender(&mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			if cmdType == cmdGetStates {
				return makeWSResultMsg(entities), nil
			}
			return nil, errors.New("unexpected command")
		},
	})

	automations, err := impl.ListAutomations(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(automations) != 2 {
		t.Fatalf("got %d automations, want 2", len(automations))
	}
	if automations[0].ConfigID != "cfg_a" {
		t.Errorf("ConfigID = %q, want cfg_a", automations[0].ConfigID)
	}
	if automations[1].ConfigID != "" {
		t.Errorf("ConfigID = %q, want empty when the attribute is absent", automations[1].ConfigID)
	}
	raw, err := json.Marshal(automations[0])
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(raw), "cfg_a") || strings.Contains(string(raw), "ConfigID") {
		t.Errorf("ConfigID must stay out of JSON output, got %s", raw)
	}
}

func TestWSClientImpl_ListScripts(t *testing.T) {
	t.Parallel()

	entities := []Entity{
		{EntityID: "script.morning_routine", State: "off"},
		{EntityID: "light.living_room", State: "on"},
		{EntityID: "script.goodnight", State: "off"},
	}

	impl := newWSClientImplWithSender(&mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			if cmdType == cmdGetStates {
				return makeWSResultMsg(entities), nil
			}
			return nil, errors.New("unexpected command")
		},
	})

	ctx := context.Background()
	scripts, err := impl.ListScripts(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(scripts) != 2 {
		t.Errorf("got %d scripts, want 2", len(scripts))
	}
}

func TestWSClientImpl_ListScenes(t *testing.T) {
	t.Parallel()

	entities := []Entity{
		{EntityID: "scene.movie_night", State: "scening"},
		{EntityID: "light.living_room", State: "on"},
		{EntityID: "scene.dinner", State: "scening"},
	}

	impl := newWSClientImplWithSender(&mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			if cmdType == cmdGetStates {
				return makeWSResultMsg(entities), nil
			}
			return nil, errors.New("unexpected command")
		},
	})

	ctx := context.Background()
	scenes, err := impl.ListScenes(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(scenes) != 2 {
		t.Errorf("got %d scenes, want 2", len(scenes))
	}
}

func TestWSClientImplWithSender_ListAutomations(t *testing.T) {
	t.Parallel()

	entities := []Entity{
		{EntityID: "automation.morning", State: "on", Attributes: map[string]any{"friendly_name": "Morning"}},
		{EntityID: "light.test", State: "off"},
		{EntityID: "automation.night", State: "off", Attributes: map[string]any{"last_triggered": "2024-01-01"}},
	}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return makeWSResultMsg(entities), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	automations, err := client.ListAutomations(context.Background())

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(automations) != 2 {
		t.Errorf("got %d automations, want 2", len(automations))
	}
	if automations[0].FriendlyName != "Morning" {
		t.Errorf("FriendlyName mismatch: %v", automations[0].FriendlyName)
	}
}

func TestWSClientImplWithSender_GetAutomation(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "automation/config" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			if params["entity_id"] != "automation.test" {
				t.Errorf("entity_id mismatch: %v", params["entity_id"])
			}
			return makeWSResultMsg(map[string]any{
				"config": map[string]any{
					"alias":       "Test Automation",
					"description": "A test",
				},
			}), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	automation, err := client.GetAutomation(context.Background(), "test")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if automation.EntityID != "automation.test" {
		t.Errorf("EntityID mismatch: %v", automation.EntityID)
	}
}

func TestWSClientImplWithSender_GetAutomation_WithPrefix(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, params map[string]any) (*WSResultMessage, error) {
			if params["entity_id"] != "automation.test" {
				t.Errorf("entity_id should remain unchanged: %v", params["entity_id"])
			}
			return makeWSResultMsg(map[string]any{"config": map[string]any{}}), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetAutomation(context.Background(), "automation.test")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// TestWSClientImplWithSender_GetAutomation_SendsOnlyConfigCommand is a guard: GetAutomation
// sends only automation/config (never get_states) and leaves the runtime fields empty; the
// handler fills them with one GetState (#423).
func TestWSClientImplWithSender_GetAutomation_SendsOnlyConfigCommand(t *testing.T) {
	t.Parallel()

	var commands []string
	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			commands = append(commands, cmdType)
			return makeWSResultMsg(map[string]any{
				"config": map[string]any{"id": "kitchen_night", "alias": "Kitchen Night"},
			}), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	automation, err := client.GetAutomation(context.Background(), "kitchen_night")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(commands) != 1 || commands[0] != "automation/config" {
		t.Errorf("commands = %v, want exactly [automation/config]", commands)
	}
	if automation.State != "" || automation.FriendlyName != "" || automation.LastTriggered != "" {
		t.Errorf("runtime fields set: State=%q FriendlyName=%q LastTriggered=%q, want all empty",
			automation.State, automation.FriendlyName, automation.LastTriggered)
	}
}

func TestWSClientImplWithSender_ToggleAutomation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		enabled bool
		service string
	}{
		{"enable", true, "turn_on"},
		{"disable", false, "turn_off"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mock := &mockWSClientSender{
				sendCommandFunc: func(_ context.Context, _ string, params map[string]any) (*WSResultMessage, error) {
					if params["service"] != tt.service {
						t.Errorf("service mismatch: got %v, want %v", params["service"], tt.service)
					}
					return makeWSResultMsg(map[string]any{}), nil
				},
			}

			client := newWSClientImplWithSender(mock)
			err := client.ToggleAutomation(context.Background(), "automation.test", tt.enabled)

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestWSClientImplWithSender_ListScripts(t *testing.T) {
	t.Parallel()

	entities := []Entity{
		{EntityID: "script.morning", State: "off"},
		{EntityID: "light.test", State: "on"},
		{EntityID: "script.night", State: "off"},
	}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return makeWSResultMsg(entities), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	scripts, err := client.ListScripts(context.Background())

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(scripts) != 2 {
		t.Errorf("got %d scripts, want 2", len(scripts))
	}
}

func TestWSClientImplWithSender_GetScript(t *testing.T) {
	t.Parallel()

	entities := []Entity{
		{EntityID: "script.test", State: "off", Attributes: map[string]any{"friendly_name": "Test Script"}},
	}

	callCount := 0
	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			callCount++
			if cmdType == cmdGetStates {
				return makeWSResultMsg(entities), nil
			}
			if cmdType == "script/config" {
				if params["entity_id"] != "script.test" {
					t.Errorf("entity_id mismatch: %v", params["entity_id"])
				}
				return makeWSResultMsg(map[string]any{
					"config": map[string]any{
						"alias": "Test Script",
						"mode":  "single",
					},
				}), nil
			}
			return nil, errors.New("unexpected command")
		},
	}

	client := newWSClientImplWithSender(mock)
	script, err := client.GetScript(context.Background(), "test")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if script.EntityID != "script.test" {
		t.Errorf("EntityID mismatch: %v", script.EntityID)
	}
	if script.FriendlyName != "Test Script" {
		t.Errorf("FriendlyName mismatch: %v", script.FriendlyName)
	}
}

func TestWSClientImplWithSender_GetScriptConfig(t *testing.T) {
	t.Parallel()

	t.Run("sends only script/config and returns unwrapped config", func(t *testing.T) {
		t.Parallel()

		mock := &mockWSClientSender{
			sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
				if cmdType != "script/config" {
					t.Errorf("unexpected command %q, want only script/config", cmdType)
					return nil, errors.New("unexpected command")
				}
				if params["entity_id"] != "script.test" {
					t.Errorf("entity_id mismatch: %v", params["entity_id"])
				}
				return makeWSResultMsg(map[string]any{
					"config": map[string]any{
						"alias": "Test Script",
						"mode":  "single",
					},
				}), nil
			},
		}

		client := newWSClientImplWithSender(mock)
		cfg, err := client.GetScriptConfig(context.Background(), "test")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg == nil {
			t.Fatal("expected config, got nil")
		}
		if cfg.Alias != "Test Script" {
			t.Errorf("Alias mismatch: %q", cfg.Alias)
		}
		if cfg.Mode != "single" {
			t.Errorf("Mode mismatch: %q", cfg.Mode)
		}
	})

	t.Run("prefixed entity id is not double-prefixed", func(t *testing.T) {
		t.Parallel()

		mock := &mockWSClientSender{
			sendCommandFunc: func(_ context.Context, _ string, params map[string]any) (*WSResultMessage, error) {
				if params["entity_id"] != "script.test" {
					t.Errorf("entity_id mismatch: %v", params["entity_id"])
				}
				return makeWSResultMsg(map[string]any{"config": map[string]any{"alias": "x"}}), nil
			},
		}

		client := newWSClientImplWithSender(mock)
		if _, err := client.GetScriptConfig(context.Background(), "script.test"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("sender error is wrapped", func(t *testing.T) {
		t.Parallel()

		sendErr := errors.New("boom")
		mock := &mockWSClientSender{
			sendCommandFunc: func(context.Context, string, map[string]any) (*WSResultMessage, error) {
				return nil, sendErr
			},
		}

		client := newWSClientImplWithSender(mock)
		_, err := client.GetScriptConfig(context.Background(), "test")
		if err == nil {
			t.Fatal("expected error")
		}
		if !errors.Is(err, sendErr) {
			t.Errorf("error does not wrap sender error: %v", err)
		}
		if !strings.Contains(err.Error(), "get script config failed") {
			t.Errorf("error missing prefix: %v", err)
		}
	})

	t.Run("invalid response is an unmarshal error", func(t *testing.T) {
		t.Parallel()

		mock := &mockWSClientSender{
			sendCommandFunc: func(context.Context, string, map[string]any) (*WSResultMessage, error) {
				return makeWSResultMsg("not an object"), nil
			},
		}

		client := newWSClientImplWithSender(mock)
		_, err := client.GetScriptConfig(context.Background(), "test")
		if err == nil || !strings.Contains(err.Error(), "failed to unmarshal script config") {
			t.Errorf("expected unmarshal error, got %v", err)
		}
	})
}

func TestWSClientImplWithSender_ListScenes(t *testing.T) {
	t.Parallel()

	entities := []Entity{
		{EntityID: "scene.movie", State: "scening"},
		{EntityID: "light.test", State: "on"},
		{EntityID: "scene.dinner", State: "scening"},
	}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return makeWSResultMsg(entities), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	scenes, err := client.ListScenes(context.Background())

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(scenes) != 2 {
		t.Errorf("got %d scenes, want 2", len(scenes))
	}
}

func TestWSClientImplWithSender_ListAutomations_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("get states error")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.ListAutomations(context.Background())

	if err == nil {
		t.Error("expected error, got nil")
	}
}

// TestConfigReadsKeepRejectionCode pins that HA's error code for a config read is
// still readable with errors.As through the client layers.
func TestConfigReadsKeepRejectionCode(t *testing.T) {
	t.Parallel()

	sender := &mockWSClientSender{
		sendCommandFunc: func(context.Context, string, map[string]any) (*WSResultMessage, error) {
			return nil, &CommandRejectedError{Code: "not_found", Message: "Entity not found"}
		},
	}
	hybrid := NewHybridClientWithInterfaces(newWSClientImplWithSender(sender), nil)
	clients := map[string]Client{
		"hybrid": hybrid,
		"cached": NewCachedClient(hybrid, config.CacheConfig{Enabled: true}, logging.New(logging.LevelError)),
	}
	for name, client := range clients {
		_, automationErr := client.GetAutomation(context.Background(), "x")
		_, scriptErr := client.GetScriptConfig(context.Background(), "script.x")
		for read, err := range map[string]error{"GetAutomation": automationErr, "GetScriptConfig": scriptErr} {
			var rejected *CommandRejectedError
			if !errors.As(err, &rejected) || rejected.Code != "not_found" {
				t.Errorf("%s %s error = %v, want a CommandRejectedError with code not_found", name, read, err)
			}
		}
	}
}

func TestWSClientImplWithSender_GetAutomation_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("automation error")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetAutomation(context.Background(), "test")

	if err == nil || !strings.Contains(err.Error(), "get automation failed") {
		t.Errorf("expected get automation failed error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetAutomation_UnmarshalError(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return &WSResultMessage{Success: true, Result: []byte("invalid")}, nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetAutomation(context.Background(), "test")

	if err == nil || !strings.Contains(err.Error(), "failed to unmarshal") {
		t.Errorf("expected unmarshal error, got: %v", err)
	}
}

func TestWSClientImplWithSender_ListScripts_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("get states error")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.ListScripts(context.Background())

	if err == nil {
		t.Error("expected error, got nil")
	}
}

func TestWSClientImplWithSender_GetScript_StateError(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			if cmdType == cmdGetStates {
				return nil, errors.New("get states error")
			}
			return nil, errors.New("unexpected call")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetScript(context.Background(), "test")

	if err == nil || !strings.Contains(err.Error(), "get script state failed") {
		t.Errorf("expected get script state failed error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetScript_ConfigError(t *testing.T) {
	t.Parallel()

	entities := []Entity{{EntityID: "script.test", State: "off"}}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			if cmdType == cmdGetStates {
				return makeWSResultMsg(entities), nil
			}
			if cmdType == "script/config" {
				return nil, errors.New("config error")
			}
			return nil, errors.New("unexpected call")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetScript(context.Background(), "test")

	if err == nil || !strings.Contains(err.Error(), "get script config failed") {
		t.Errorf("expected get script config failed error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetScript_UnmarshalError(t *testing.T) {
	t.Parallel()

	entities := []Entity{{EntityID: "script.test", State: "off"}}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			if cmdType == cmdGetStates {
				return makeWSResultMsg(entities), nil
			}
			if cmdType == "script/config" {
				return &WSResultMessage{Success: true, Result: []byte("invalid")}, nil
			}
			return nil, errors.New("unexpected call")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetScript(context.Background(), "script.test")

	if err == nil || !strings.Contains(err.Error(), "failed to unmarshal") {
		t.Errorf("expected unmarshal error, got: %v", err)
	}
}

func TestWSClientImplWithSender_ListScenes_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("get states error")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.ListScenes(context.Background())

	if err == nil {
		t.Error("expected error, got nil")
	}
}
