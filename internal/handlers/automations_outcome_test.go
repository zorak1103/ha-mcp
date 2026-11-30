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
// Issue #380: automation writes cut mid-request report "outcome unknown"
// =============================================================================

// outcomeUnknownErr is what the REST client returns for a write that may have
// reached Home Assistant but got no definite answer.
func outcomeUnknownErr() error {
	return fmt.Errorf("executing update request: %w", fmt.Errorf("%w: %w", homeassistant.ErrOutcomeUnknown, context.DeadlineExceeded))
}

// newAutomationWriteMock builds a mock whose single write method (create via
// CreateAutomation; update, patch and delete via UpdateAutomation /
// DeleteAutomation) fails with writeErr. It returns the mock and a counter of
// CallService calls (reload or any other service call).
func newAutomationWriteMock(writeErr error) (*UniversalMockClient, *atomic.Int32) {
	var serviceCalls atomic.Int32
	m := &UniversalMockClient{}
	m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
		return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine", FriendlyName: "Morning routine"}}, nil
	}
	m.GetAutomationFn = func(context.Context, string) (*homeassistant.Automation, error) {
		return &homeassistant.Automation{
			EntityID: "automation.morning_routine",
			Config: &homeassistant.AutomationConfig{
				ID:       "morning_routine",
				Alias:    "Morning routine",
				Triggers: []any{map[string]any{"trigger": "state", "entity_id": "binary_sensor.door"}},
				Actions:  []any{map[string]any{"action": "light.turn_on"}},
			},
		}, nil
	}
	m.CreateAutomationFn = func(context.Context, homeassistant.AutomationConfig) error { return writeErr }
	m.UpdateAutomationFn = func(context.Context, string, homeassistant.AutomationConfig) error { return writeErr }
	m.DeleteAutomationFn = func(context.Context, string) error { return writeErr }
	m.CallServiceFn = func(context.Context, string, string, map[string]any) ([]homeassistant.Entity, error) {
		serviceCalls.Add(1)
		return nil, nil
	}
	return m, &serviceCalls
}

func automationOutcomeArgs(action string) map[string]any {
	switch action {
	case "create":
		return map[string]any{
			"action":            "create",
			"alias":             "Morning routine",
			"trigger":           []any{map[string]any{"trigger": "state", "entity_id": "binary_sensor.door"}},
			"automation_action": []any{map[string]any{"action": "light.turn_on"}},
		}
	case "update":
		return map[string]any{"action": "update", "automation_id": "morning_routine", "alias": "Changed"}
	case "patch":
		return map[string]any{
			"action":        "patch",
			"automation_id": "morning_routine",
			"operations":    []any{map[string]any{"op": "replace", "path": "/alias", "value": "Changed"}},
		}
	default:
		return map[string]any{"action": action, "automation_id": "morning_routine"}
	}
}

func TestAutomationWrites_OutcomeUnknown(t *testing.T) {
	t.Parallel()

	for _, action := range []string{"create", "update", "patch", "delete"} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()

			client, serviceCalls := newAutomationWriteMock(outcomeUnknownErr())
			ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{
				Timeout:      50 * time.Millisecond,
				PollInterval: 5 * time.Millisecond,
			})

			result, err := NewAutomationHandlers().handleManageAutomation(ctx, client, automationOutcomeArgs(action))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !result.IsError {
				t.Errorf("IsError = false, want true")
			}
			text := resultText(t, result)
			for _, want := range []string{
				"outcome unknown", "may already be applied", "action=get", "morning_routine",
				"did not confirm the write", context.DeadlineExceeded.Error(), "reloaded",
			} {
				if !strings.Contains(text, want) {
					t.Errorf("result %q does not contain %q", text, want)
				}
			}
			for _, unwanted := range []string{homeassistant.ErrOutcomeUnknown.Error(), "no answer came back"} {
				if strings.Contains(text, unwanted) {
					t.Errorf("result %q must not contain %q", text, unwanted)
				}
			}
			if got := serviceCalls.Load(); got != 0 {
				t.Errorf("CallService called %d times, want 0 (no reload after an unknown outcome)", got)
			}
		})
	}
}

func TestOutcomeUnknownCause(t *testing.T) {
	t.Parallel()

	sentinel := homeassistant.ErrOutcomeUnknown
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"wrapped REST cause", outcomeUnknownErr(), "executing update request: " + context.DeadlineExceeded.Error()},
		{"WS cause", fmt.Errorf("%w: %w", sentinel, errors.New("connection lost")), "connection lost"},
		{"bare sentinel", sentinel, ""},
		{"prefixed bare sentinel", fmt.Errorf("saving: %w", sentinel), "saving"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := outcomeUnknownCause(tt.err); got != tt.want {
				t.Errorf("outcomeUnknownCause() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestAutomationWrites_OtherErrorsUnchanged pins that definite errors keep
// their existing text and are not reported as an unknown outcome.
func TestAutomationWrites_OtherErrorsUnchanged(t *testing.T) {
	t.Parallel()

	tests := []struct {
		action string
		want   string
	}{
		{"create", "Error creating automation: invalid config"},
		{"update", "Error updating automation: invalid config"},
		{"patch", "error saving patched automation: invalid config"},
		{"delete", "Error deleting automation: invalid config"},
	}
	for _, tt := range tests {
		t.Run(tt.action, func(t *testing.T) {
			t.Parallel()

			client, _ := newAutomationWriteMock(errors.New("invalid config"))
			ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{
				Timeout:      50 * time.Millisecond,
				PollInterval: 5 * time.Millisecond,
			})

			result, err := NewAutomationHandlers().handleManageAutomation(ctx, client, automationOutcomeArgs(tt.action))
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
