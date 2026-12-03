package handlers

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// shortBudgetCtx returns a ctx whose deadline is postWriteHeadroom + 50 ms away, so the helper
// waits for the call only about 50 ms.
func shortBudgetCtx(t *testing.T) (context.Context, time.Time) {
	t.Helper()
	deadline := time.Now().Add(postWriteHeadroom + 50*time.Millisecond)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	t.Cleanup(cancel)
	return ctx, deadline
}

// sentTimeout is what the WS client returns when the ctx ends after the frame was sent.
func sentTimeout(ctx context.Context) error {
	return fmt.Errorf("call_service failed: %w: %w", homeassistant.ErrOutcomeUnknown, ctx.Err())
}

func TestCallServiceWithinBudget_FastCall(t *testing.T) {
	t.Parallel()
	ctx, _ := shortBudgetCtx(t)
	client := &UniversalMockClient{
		CallServiceFn: func(context.Context, string, string, map[string]any) ([]homeassistant.Entity, error) {
			return nil, nil
		},
	}

	running, err := callServiceWithinBudget(ctx, client, "light", "turn_on", nil)
	if err != nil || running {
		t.Fatalf("callServiceWithinBudget() = (%v, %v), want (false, nil)", running, err)
	}
}

func TestCallServiceWithinBudget_DeadlineAfterSend(t *testing.T) {
	t.Parallel()
	ctx, parentDeadline := shortBudgetCtx(t)
	var callDeadline time.Time
	client := &UniversalMockClient{
		CallServiceFn: func(c context.Context, _, _ string, _ map[string]any) ([]homeassistant.Entity, error) {
			callDeadline, _ = c.Deadline()
			<-c.Done()
			return nil, sentTimeout(c)
		},
	}

	running, err := callServiceWithinBudget(ctx, client, "update", "install", nil)
	if err != nil || !running {
		t.Fatalf("callServiceWithinBudget() = (%v, %v), want (true, nil)", running, err)
	}
	if got := parentDeadline.Sub(callDeadline); got < postWriteHeadroom {
		t.Errorf("call deadline is %v before the parent's, want at least %v", got, postWriteHeadroom)
	}
	if ctx.Err() != nil {
		t.Errorf("parent ctx ended (%v); the reply still needs it", ctx.Err())
	}
}

func TestCallServiceWithinBudget_DeadlineBeforeSend(t *testing.T) {
	t.Parallel()
	ctx, _ := shortBudgetCtx(t)
	client := &UniversalMockClient{
		CallServiceFn: func(c context.Context, _, _ string, _ map[string]any) ([]homeassistant.Entity, error) {
			<-c.Done()
			return nil, c.Err() // plain: the frame was never sent
		},
	}

	running, err := callServiceWithinBudget(ctx, client, "update", "install", nil)
	if running || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("callServiceWithinBudget() = (%v, %v), want (false, DeadlineExceeded)", running, err)
	}
}

func TestCallServiceWithinBudget_ParentCanceled(t *testing.T) {
	t.Parallel()
	parent, cancel := context.WithDeadline(context.Background(), time.Now().Add(time.Minute))
	defer cancel()
	client := &UniversalMockClient{
		CallServiceFn: func(c context.Context, _, _ string, _ map[string]any) ([]homeassistant.Entity, error) {
			go func() {
				time.Sleep(20 * time.Millisecond)
				cancel()
			}()
			<-c.Done()
			return nil, sentTimeout(c)
		},
	}

	running, err := callServiceWithinBudget(parent, client, "update", "install", nil)
	if running || !errors.Is(err, context.Canceled) {
		t.Fatalf("callServiceWithinBudget() = (%v, %v), want (false, Canceled)", running, err)
	}
}

func TestCallServiceWithinBudget_ParentDeadlineAlreadyInsideHeadroom(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	client := &UniversalMockClient{
		CallServiceFn: func(c context.Context, _, _ string, _ map[string]any) ([]homeassistant.Entity, error) {
			return nil, c.Err() // the derived deadline has already passed: never sent
		},
	}

	running, err := callServiceWithinBudget(ctx, client, "update", "install", nil)
	if running || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("callServiceWithinBudget() = (%v, %v), want (false, DeadlineExceeded)", running, err)
	}
}

func TestCallServiceWithinBudget_NoDeadline(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	client := &UniversalMockClient{
		CallServiceFn: func(c context.Context, _, _ string, _ map[string]any) ([]homeassistant.Entity, error) {
			if _, ok := c.Deadline(); ok {
				t.Error("call ctx has a deadline, want none when the caller has none")
			}
			return nil, boom
		},
	}

	running, err := callServiceWithinBudget(context.Background(), client, "light", "turn_on", nil)
	if running || !errors.Is(err, boom) {
		t.Fatalf("callServiceWithinBudget() = (%v, %v), want (false, boom)", running, err)
	}
}

func TestCallServiceWithinBudget_OtherError(t *testing.T) {
	t.Parallel()
	ctx, _ := shortBudgetCtx(t)
	rejected := fmt.Errorf("call_service failed: %w: not_found", homeassistant.ErrCommandRejected)
	client := &UniversalMockClient{
		CallServiceFn: func(context.Context, string, string, map[string]any) ([]homeassistant.Entity, error) {
			return nil, rejected
		},
	}

	running, err := callServiceWithinBudget(ctx, client, "light", "turn_on", nil)
	if running || !errors.Is(err, homeassistant.ErrCommandRejected) {
		t.Fatalf("callServiceWithinBudget() = (%v, %v), want (false, ErrCommandRejected)", running, err)
	}
}
