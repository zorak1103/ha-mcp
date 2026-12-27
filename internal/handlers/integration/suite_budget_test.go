//go:build integration

package integration

import (
	"context"
	"testing"
	"time"
)

// TestSuiteBudget pins that a suite ends early enough before go test's -timeout for its teardown
// to run: a -timeout abort panics the test binary and leaves test entities in Home Assistant.
// It needs no Home Assistant.
func TestSuiteBudget(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name        string
		hasDeadline bool
		remaining   time.Duration
		want        time.Duration
	}{
		{"no deadline (-timeout=0)", false, 0, 15 * time.Minute},
		{"deadline far away", true, time.Hour, 15 * time.Minute},
		{"deadline caps the budget", true, 10 * time.Minute, 10*time.Minute - teardownReserve},
		{"only the reserve is left", true, teardownReserve, 0},
		{"inside the reserve", true, teardownReserve / 2, -teardownReserve / 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := suiteBudget(15*time.Minute, now, now.Add(tt.remaining), tt.hasDeadline)
			if got != tt.want {
				t.Errorf("suiteBudget() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestRegisterCleanup_ContextAfterSuiteBudget pins that a cleanup gets a live context when the
// suite context has expired. TearDownSuite does not sweep everything (disabled entities, which have
// no state, and blueprints), so a cleanup that fails on an expired context can leave those behind.
// It needs no Home Assistant.
func TestRegisterCleanup_ContextAfterSuiteBudget(t *testing.T) {
	t.Parallel()

	s := &IntegrationTestSuite{}
	expired, cancel := context.WithCancel(context.Background())
	cancel()

	var first, second context.Context
	var firstErr error
	t.Run("expired suite", func(t *testing.T) { //nolint:paralleltest // its cleanups must have run when Run returns
		s.SetT(t)
		s.ctx = expired
		s.RegisterCleanup(func() { second = s.Context() })
		s.RegisterCleanup(func() { first, firstErr = s.Context(), s.Context().Err() })
	})

	if firstErr != nil {
		t.Errorf("context in a cleanup after the suite budget: %v, want a live one", firstErr)
	}
	if first != second {
		t.Error("cleanups must share one context, so that they stay within teardownReserve")
	}
	if s.Context() != expired {
		t.Error("the suite context must be restored after a cleanup, or further tests would run")
	}
}
