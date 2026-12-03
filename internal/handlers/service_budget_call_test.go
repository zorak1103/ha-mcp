package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// stillRunningCallClient blocks call_service until the call ctx ends and then fails the way the
// WS client does for a frame that was already sent. GetState answers "on" and is counted.
func stillRunningCallClient(getStateCalls *atomic.Int32) *UniversalMockClient {
	return &UniversalMockClient{
		CallServiceFn: func(ctx context.Context, _, _ string, _ map[string]any) ([]homeassistant.Entity, error) {
			<-ctx.Done()
			return nil, fmt.Errorf("call_service failed: %w: %w", homeassistant.ErrOutcomeUnknown, ctx.Err())
		},
		GetStateFn: func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
			getStateCalls.Add(1)
			return &homeassistant.Entity{EntityID: entityID, State: "on"}, nil
		},
	}
}

func shortBudget(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), postWriteHeadroom+50*time.Millisecond)
	t.Cleanup(cancel)
	return ctx
}

func TestCallService_StillRunning_Text(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	result, err := NewScriptHandlers().handleCallService(shortBudget(t), stillRunningCallClient(&calls), map[string]any{
		"domain": "update", "service": "install", "data": map[string]any{"entity_id": "update.x"},
	})
	if err != nil || result == nil || result.IsError {
		t.Fatalf("want success result, got %+v, err %v", result, err)
	}
	text := resultText(t, result)
	for _, want := range []string{"still running", "update.x", "on", "get_logbook"} {
		if !strings.Contains(text, want) {
			t.Errorf("text %q does not contain %q", text, want)
		}
	}
	// One snapshot read before the call, one current-state read after: no poll loop.
	if n := calls.Load(); n != 2 {
		t.Errorf("GetState called %d times, want 2", n)
	}
}

func TestCallService_StillRunning_JSON(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	result, err := NewScriptHandlers().handleCallService(shortBudget(t), stillRunningCallClient(&calls), map[string]any{
		"domain": "update", "service": "install", "data": map[string]any{"entity_id": "update.x"}, "format": "json",
	})
	if err != nil || result == nil || result.IsError {
		t.Fatalf("want success result, got %+v, err %v", result, err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(resultText(t, result)), &doc); err != nil {
		t.Fatalf("result is not one JSON document: %v", err)
	}
	if doc["still_running"] != true {
		t.Errorf("still_running = %v, want true", doc["still_running"])
	}
	if note, _ := doc["note"].(string); note == "" {
		t.Error("note is empty")
	}
	for _, absent := range []string{"success", "state_changes"} {
		if _, ok := doc[absent]; ok {
			t.Errorf("document has %q, want it absent", absent)
		}
	}
	if doc["domain"] != "update" || doc["service"] != "install" {
		t.Errorf("domain/service = %v/%v", doc["domain"], doc["service"])
	}
	want := []any{map[string]any{"entity_id": "update.x", "state": "on"}}
	if got := fmt.Sprint(doc["current_state"]); got != fmt.Sprint(want) {
		t.Errorf("current_state = %v, want %v", got, want)
	}
}

func TestCallService_StillRunning_NoTargets(t *testing.T) {
	t.Parallel()

	for _, format := range []string{"natural", "json"} {
		t.Run(format, func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			result, err := NewScriptHandlers().handleCallService(shortBudget(t), stillRunningCallClient(&calls), map[string]any{
				"domain": "script", "service": "my_delay", "format": format,
			})
			if err != nil || result == nil || result.IsError {
				t.Fatalf("want success result, got %+v, err %v", result, err)
			}
			text := resultText(t, result)
			if n := calls.Load(); n != 0 {
				t.Errorf("GetState called %d times, want 0", n)
			}
			if format == "json" {
				var doc map[string]any
				if err := json.Unmarshal([]byte(text), &doc); err != nil {
					t.Fatalf("not one JSON document: %v", err)
				}
				if _, ok := doc["current_state"]; ok || doc["still_running"] != true {
					t.Errorf("doc = %v, want still_running without current_state", doc)
				}
				return
			}
			if !strings.Contains(text, "still running") || strings.Contains(text, "Current state") {
				t.Errorf("text = %q, want 'still running' without a state section", text)
			}
		})
	}
}

func TestCallService_Failure_StaysError(t *testing.T) {
	t.Parallel()

	client := &UniversalMockClient{
		CallServiceFn: func(context.Context, string, string, map[string]any) ([]homeassistant.Entity, error) {
			return nil, errors.New("boom")
		},
	}
	result, err := NewScriptHandlers().handleCallService(shortBudget(t), client, map[string]any{
		"domain": "light", "service": "turn_on", "data": map[string]any{"entity_id": "light.x"},
	})
	if err != nil || result == nil || !result.IsError {
		t.Fatalf("want error result, got %+v, err %v", result, err)
	}
	if text := resultText(t, result); !strings.Contains(text, "Error calling service") {
		t.Errorf("text = %q, want 'Error calling service'", text)
	}
}

func TestCallService_ParentCanceled_StaysError(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	client := &UniversalMockClient{
		CallServiceFn: func(c context.Context, _, _ string, _ map[string]any) ([]homeassistant.Entity, error) {
			go func() {
				time.Sleep(20 * time.Millisecond)
				cancel()
			}()
			<-c.Done()
			return nil, fmt.Errorf("call_service failed: %w: %w", homeassistant.ErrOutcomeUnknown, c.Err())
		},
	}
	result, err := NewScriptHandlers().handleCallService(ctx, client, map[string]any{
		"domain": "light", "service": "turn_on",
	})
	if err != nil || result == nil || !result.IsError {
		t.Fatalf("want error result, got %+v, err %v", result, err)
	}
}
