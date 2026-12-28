package handlers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// =============================================================================
// Issue #411: script writes cut mid-request report "outcome unknown"
// =============================================================================

// scriptOutcomeUnknownErr is a write failure that may already have been applied; its cause text
// contains "not found" on purpose so the registry fallback cannot be reached by a text match.
func scriptOutcomeUnknownErr() error {
	return fmt.Errorf("%w: %w", homeassistant.ErrOutcomeUnknown, errors.New("unexpected status 502: page not found"))
}

// scriptWriteCounters counts the calls a script write must not make.
type scriptWriteCounters struct {
	serviceCalls  atomic.Int32
	registryCalls atomic.Int32
}

// newScriptWriteMock builds a mock whose script write methods all fail with writeErr.
func newScriptWriteMock(writeErr error) (*UniversalMockClient, *scriptWriteCounters) {
	counters := &scriptWriteCounters{}
	m := &UniversalMockClient{}
	m.GetScriptFn = func(context.Context, string) (*homeassistant.Script, error) {
		return &homeassistant.Script{
			EntityID: "script.morning",
			Config: &homeassistant.ScriptConfig{
				Alias:    "Morning",
				Sequence: []any{map[string]any{"action": "light.turn_on"}},
			},
		}, nil
	}
	m.CreateScriptFn = func(context.Context, string, homeassistant.ScriptConfig) error { return writeErr }
	m.UpdateScriptFn = func(context.Context, string, homeassistant.ScriptConfig) error { return writeErr }
	m.DeleteScriptFn = func(context.Context, string) error { return writeErr }
	m.CallServiceFn = func(context.Context, string, string, map[string]any) ([]homeassistant.Entity, error) {
		counters.serviceCalls.Add(1)
		return nil, nil
	}
	m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
		return []homeassistant.EntityRegistryEntry{{EntityID: "script.morning"}}, nil
	}
	m.RemoveEntityRegistryEntryFn = func(context.Context, string) error {
		counters.registryCalls.Add(1)
		return nil
	}
	return m, counters
}

func scriptOutcomeArgs(action string) map[string]any {
	switch action {
	case "create":
		return map[string]any{
			"action":    "create",
			"script_id": "morning",
			"alias":     "Morning",
			"sequence":  []any{map[string]any{"action": "light.turn_on"}},
		}
	case "update":
		return map[string]any{"action": "update", "script_id": "morning", "alias": "Changed"}
	case "patch":
		return map[string]any{
			"action":     "patch",
			"script_id":  "morning",
			"operations": []any{map[string]any{"op": "replace", "path": "/alias", "value": "Changed"}},
		}
	default:
		return map[string]any{"action": action, "script_id": "morning"}
	}
}

func fastScriptWaitCtx() context.Context {
	return mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{
		Timeout:      50 * time.Millisecond,
		PollInterval: 5 * time.Millisecond,
	})
}

func TestScriptWrites_OutcomeUnknown(t *testing.T) {
	t.Parallel()

	for _, action := range []string{"create", "update", "patch", "delete"} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()

			client, counters := newScriptWriteMock(scriptOutcomeUnknownErr())
			if action == "create" {
				client.GetConfigFileEntryFn = freeConfigFileKey
			}
			result, err := NewScriptHandlers().handleManageScript(fastScriptWaitCtx(), client, scriptOutcomeArgs(action))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !result.IsError {
				t.Errorf("IsError = false, want true")
			}
			text := resultText(t, result)
			for _, want := range []string{
				"Script 'morning': " + action + " outcome unknown",
				"manage_script action=get",
				"did not confirm the write",
				"unexpected status 502",
			} {
				if !strings.Contains(text, want) {
					t.Errorf("result %q does not contain %q", text, want)
				}
			}
			if strings.Contains(text, homeassistant.ErrOutcomeUnknown.Error()) {
				t.Errorf("result %q must not contain the ErrOutcomeUnknown sentence", text)
			}
			if got := counters.serviceCalls.Load(); got != 0 {
				t.Errorf("CallService called %d times, want 0 (no reload after an unknown outcome)", got)
			}
			if got := counters.registryCalls.Load(); got != 0 {
				t.Errorf("RemoveEntityRegistryEntry called %d times, want 0", got)
			}
		})
	}
}

// TestScriptWrites_OtherErrorsUnchanged pins that definite errors keep their existing text and
// are not reported as an unknown outcome.
func TestScriptWrites_OtherErrorsUnchanged(t *testing.T) {
	t.Parallel()

	tests := []struct {
		action string
		want   string
	}{
		{"create", "Error creating script: invalid config"},
		{"update", "Error updating script: invalid config"},
		{"patch", "error saving patched script: invalid config"},
		{"delete", "Error deleting script: invalid config"},
	}
	for _, tt := range tests {
		t.Run(tt.action, func(t *testing.T) {
			t.Parallel()

			client, _ := newScriptWriteMock(errors.New("invalid config"))
			if tt.action == "create" {
				client.GetConfigFileEntryFn = freeConfigFileKey
			}
			result, err := NewScriptHandlers().handleManageScript(fastScriptWaitCtx(), client, scriptOutcomeArgs(tt.action))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !result.IsError {
				t.Errorf("IsError = false, want true")
			}
			text := resultText(t, result)
			if !strings.Contains(text, tt.want) {
				t.Errorf("result %q does not contain %q", text, tt.want)
			}
			if strings.Contains(text, "outcome unknown") {
				t.Errorf("result %q must not report an unknown outcome", text)
			}
		})
	}
}

func TestScriptDelete_SendsNoReload(t *testing.T) {
	t.Parallel()

	t.Run("storage delete with a still-visible entity", func(t *testing.T) {
		t.Parallel()

		client, counters := newScriptWriteMock(nil)
		client.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
			return &homeassistant.Entity{EntityID: entityID, State: "off"}, nil
		}
		result, err := NewScriptHandlers().handleManageScript(fastScriptWaitCtx(), client, scriptOutcomeArgs("delete"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %s", resultText(t, result))
		}
		text := resultText(t, result)
		if !strings.Contains(text, scriptDeleteVisibleWarning) {
			t.Errorf("result %q does not contain the visible warning", text)
		}
		if got := counters.serviceCalls.Load(); got != 0 {
			t.Errorf("CallService called %d times, want 0", got)
		}
	})

	t.Run("registry fallback", func(t *testing.T) {
		t.Parallel()

		client, counters := newScriptWriteMock(errors.New("script not found: morning"))
		client.GetStateFn = func(context.Context, string) (*homeassistant.Entity, error) {
			return nil, homeassistant.ErrEntityNotFound
		}
		result, err := NewScriptHandlers().handleManageScript(fastScriptWaitCtx(), client, scriptOutcomeArgs("delete"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %s", resultText(t, result))
		}
		if text := resultText(t, result); !strings.Contains(text, "removed via entity registry") {
			t.Errorf("result %q does not say removed via entity registry", text)
		}
		if got := counters.registryCalls.Load(); got != 1 {
			t.Errorf("RemoveEntityRegistryEntry called %d times, want 1", got)
		}
		if got := counters.serviceCalls.Load(); got != 0 {
			t.Errorf("CallService called %d times, want 0", got)
		}
	})
}
