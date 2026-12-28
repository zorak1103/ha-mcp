package handlers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// scriptConfigsByEntity returns a GetScriptConfig mock that serves the configs of scripts by
// entity_id and answers "not found" for any other id.
func scriptConfigsByEntity(scripts ...*homeassistant.Script) func(context.Context, string) (*homeassistant.ScriptConfig, error) {
	return func(_ context.Context, id string) (*homeassistant.ScriptConfig, error) {
		entityID, _ := normalizeScriptID(id)
		for _, s := range scripts {
			if s.EntityID == entityID {
				return s.Config, nil
			}
		}
		return nil, errors.New("not found")
	}
}

// countingScriptClient serves n scripts (script.s0 ..., friendly name "Friendly <i>", alias
// "Alias <i>") and counts the GetScript calls, each of which costs a full get_states. GetScript
// knows none of the ids, so every lookup goes through the alias search.
func countingScriptClient(n int, getScriptCalls *atomic.Int32) *mockScriptClient {
	entities := make([]homeassistant.Entity, n)
	scripts := make([]*homeassistant.Script, n)
	for i := range n {
		id := fmt.Sprintf("script.s%d", i)
		entities[i] = homeassistant.Entity{EntityID: id, State: "off", Attributes: map[string]any{
			"friendly_name":  fmt.Sprintf("Friendly %d", i),
			"last_triggered": fmt.Sprintf("2026-01-0%dT07:00:00", i+1),
		}}
		scripts[i] = &homeassistant.Script{EntityID: id, Config: &homeassistant.ScriptConfig{
			Alias:       fmt.Sprintf("Alias %d", i),
			Description: fmt.Sprintf("Description %d", i),
			Sequence:    []any{map[string]any{"action": "light.turn_on"}},
		}}
	}
	return &mockScriptClient{
		listScriptsFn: func(context.Context) ([]homeassistant.Entity, error) { return entities, nil },
		getScriptFn: func(_ context.Context, id string) (*homeassistant.Script, error) {
			getScriptCalls.Add(1)
			return nil, fmt.Errorf("%w: %s", homeassistant.ErrEntityNotFound, id)
		},
		getScriptConfigFn: scriptConfigsByEntity(scripts...),
	}
}

// TestManageScript_NoStateDumpPerScript pins that the number of GetScript calls does not grow
// with the number of scripts.
func TestManageScript_NoStateDumpPerScript(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		args         map[string]any
		wantCalls    int32 // the direct lookup of the literal script_id
		wantContains []string
		wantUpdateID string
	}{
		{
			name:         "list natural",
			args:         map[string]any{"action": "list"},
			wantCalls:    0,
			wantContains: []string{"Friendly 0", "Friendly 4", "[s0] - 1 step(s)", "[s4] - 1 step(s)"},
		},
		{
			name:         "get by alias of the last script",
			args:         map[string]any{"action": "get", "script_id": "alias 4", "format": "json"},
			wantCalls:    1,
			wantContains: []string{"script.s4", "Friendly 4", "2026-01-05T07:00:00", "Description 4"},
		},
		{
			name:         "update by alias",
			args:         map[string]any{"action": "update", "script_id": "alias 4", "description": "new"},
			wantCalls:    1,
			wantUpdateID: "s4",
		},
		{
			name: "patch by alias",
			args: map[string]any{"action": "patch", "script_id": "alias 4", "operations": []any{
				map[string]any{"op": "replace", "path": "/description", "value": "new"},
			}},
			wantCalls:    1,
			wantUpdateID: "s4",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var calls atomic.Int32
			client := countingScriptClient(5, &calls)
			result, err := NewScriptHandlers().handleManageScript(context.Background(), client, tt.args)
			if err != nil {
				t.Fatalf("handleManageScript() error = %v", err)
			}
			text := result.Content[0].Text
			if result.IsError {
				t.Fatalf("unexpected error result: %s", text)
			}
			if got := calls.Load(); got != tt.wantCalls {
				t.Errorf("GetScript calls = %d, want %d", got, tt.wantCalls)
			}
			for _, want := range tt.wantContains {
				if !strings.Contains(text, want) {
					t.Errorf("output lacks %q\n%s", want, text)
				}
			}
			if client.lastUpdateScriptID != tt.wantUpdateID {
				t.Errorf("updated script = %q, want %q", client.lastUpdateScriptID, tt.wantUpdateID)
			}
			if tt.wantUpdateID != "" && (client.lastUpdateConfig == nil || client.lastUpdateConfig.Alias != "Alias 4" ||
				client.lastUpdateConfig.Description != "new" || len(client.lastUpdateConfig.Sequence) != 1) {
				t.Errorf("written config = %+v, want script s4's config with the new description", client.lastUpdateConfig)
			}
		})
	}
}

// TestManageScript_ConfigFetchError pins that one unreadable config neither fails list nor ends
// an alias search.
func TestManageScript_ConfigFetchError(t *testing.T) {
	t.Parallel()

	for _, args := range []map[string]any{
		{"action": "list"},
		{"action": "get", "script_id": "alias 2"},
		{"action": "update", "script_id": "alias 2", "description": "new"},
	} {
		t.Run(args["action"].(string), func(t *testing.T) {
			t.Parallel()

			var calls atomic.Int32
			client := countingScriptClient(3, &calls)
			configs := client.getScriptConfigFn
			client.getScriptConfigFn = func(ctx context.Context, id string) (*homeassistant.ScriptConfig, error) {
				if id == "script.s0" {
					return nil, errors.New("config unreadable")
				}
				return configs(ctx, id)
			}
			result, err := NewScriptHandlers().handleManageScript(context.Background(), client, args)
			if err != nil {
				t.Fatalf("handleManageScript() error = %v", err)
			}
			if result.IsError {
				t.Fatalf("unexpected error result: %s", result.Content[0].Text)
			}
			if args["action"] != "list" {
				return
			}
			for _, want := range []string{"Friendly 0", "[s1] - 1 step(s)"} {
				if !strings.Contains(result.Content[0].Text, want) {
					t.Errorf("list lacks %q\n%s", want, result.Content[0].Text)
				}
			}
		})
	}
}
