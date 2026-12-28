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

func TestSearchAborted(t *testing.T) {
	t.Parallel()

	plain := errors.New("not found")
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	tests := []struct {
		name string
		ctx  context.Context
		err  error
		want error
	}{
		{"live ctx, plain error is skipped", context.Background(), plain, nil},
		{"live ctx, nil error is skipped", context.Background(), nil, nil},
		{"live ctx, wrapped deadline aborts", context.Background(), fmt.Errorf("fetch: %w", context.DeadlineExceeded), context.DeadlineExceeded},
		{"live ctx, wrapped cancel aborts", context.Background(), fmt.Errorf("fetch: %w", context.Canceled), context.Canceled},
		{"canceled ctx, plain error aborts", canceled, plain, context.Canceled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := searchAborted(tt.ctx, tt.err)
			if !errors.Is(got, tt.want) || (tt.want == nil) != (got == nil) {
				t.Errorf("searchAborted() = %v, want %v", got, tt.want)
			}
		})
	}
}

// lookupAutomationClient overrides GetAutomation so lookup tests can count and steer fetches.
type lookupAutomationClient struct {
	*mockAutomationClient
	getFn   func(ctx context.Context, id string) (*homeassistant.Automation, error)
	fetched []string
}

func (c *lookupAutomationClient) GetAutomation(ctx context.Context, id string) (*homeassistant.Automation, error) {
	c.fetched = append(c.fetched, id)
	return c.getFn(ctx, id)
}

func TestFindAutomationByID_ConfigIDFromList_SingleFetch(t *testing.T) {
	t.Parallel()

	var list []homeassistant.Automation
	for i := range 50 {
		list = append(list, homeassistant.Automation{
			EntityID: fmt.Sprintf("automation.auto_%d", i),
			ConfigID: fmt.Sprintf("cfg_%d", i),
		})
	}
	c := &lookupAutomationClient{
		mockAutomationClient: &mockAutomationClient{automations: list},
		getFn: func(_ context.Context, id string) (*homeassistant.Automation, error) {
			return &homeassistant.Automation{
				EntityID: "automation." + id,
				Config:   &homeassistant.AutomationConfig{ID: "cfg_" + id[len("auto_"):]},
			}, nil
		},
	}

	auto, err := (&AutomationHandlers{}).findAutomationByID(context.Background(), c, "cfg_42")
	if err != nil {
		t.Fatalf("findAutomationByID() error = %v", err)
	}
	if auto.EntityID != "automation.auto_42" {
		t.Errorf("EntityID = %q, want automation.auto_42", auto.EntityID)
	}
	if len(c.fetched) != 1 || c.fetched[0] != "auto_42" {
		t.Errorf("fetched = %v, want exactly [auto_42]", c.fetched)
	}
}

func TestFindAutomationByID_FetchesOnlyEntriesWithoutConfigID(t *testing.T) {
	t.Parallel()

	c := &lookupAutomationClient{
		mockAutomationClient: &mockAutomationClient{automations: []homeassistant.Automation{
			{EntityID: "automation.a", ConfigID: "cfg_a"},
			{EntityID: "automation.legacy_one"},
			{EntityID: "automation.b", ConfigID: "cfg_b"},
		}},
		getFn: func(_ context.Context, id string) (*homeassistant.Automation, error) {
			return &homeassistant.Automation{
				EntityID: "automation." + id,
				Config:   &homeassistant.AutomationConfig{ID: "legacy"},
			}, nil
		},
	}

	auto, err := (&AutomationHandlers{}).findAutomationByID(context.Background(), c, "legacy")
	if err != nil {
		t.Fatalf("findAutomationByID() error = %v", err)
	}
	if auto.EntityID != "automation.legacy_one" {
		t.Errorf("EntityID = %q, want automation.legacy_one", auto.EntityID)
	}
	if len(c.fetched) != 1 || c.fetched[0] != "legacy_one" {
		t.Errorf("fetched = %v, want exactly [legacy_one]", c.fetched)
	}
}

func TestFindAutomationByID_StopsOnContextError(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	c := &lookupAutomationClient{
		mockAutomationClient: &mockAutomationClient{automations: []homeassistant.Automation{
			{EntityID: "automation.a"}, {EntityID: "automation.b"}, {EntityID: "automation.c"},
		}},
		getFn: func(fctx context.Context, _ string) (*homeassistant.Automation, error) {
			cancel()
			return nil, fctx.Err()
		},
	}

	_, err := (&AutomationHandlers{}).findAutomationByID(ctx, c, "whatever")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if got := err.Error(); strings.Contains(got, "automation not found") {
		t.Errorf("error %q must not claim the automation was not found", got)
	}
	if len(c.fetched) != 1 {
		t.Errorf("fetched %d automations, want 1: %v", len(c.fetched), c.fetched)
	}
}

func TestFindScriptByID_StopsOnContextError(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var fetches atomic.Int32
	c := &mockScriptClient{
		listScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			return make([]homeassistant.Entity, 10*configFetchLimit), nil
		},
		getScriptConfigFn: func(fctx context.Context, _ string) (*homeassistant.ScriptConfig, error) {
			fetches.Add(1)
			cancel()
			return nil, fctx.Err()
		},
	}

	_, err := (&ScriptHandlers{}).findScriptByID(ctx, c, "whatever")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if got := err.Error(); strings.Contains(got, "script not found") {
		t.Errorf("error %q must not claim the script was not found", got)
	}
	// Fetches run in parallel: those already in flight may finish, no new ones may start.
	if got := fetches.Load(); got < 1 || got > configFetchLimit {
		t.Errorf("fetched %d scripts, want 1 to %d", got, configFetchLimit)
	}
}

func TestFindScriptForWrite_StopsOnContextError(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var fetches atomic.Int32
	c := &mockScriptClient{
		listScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			return make([]homeassistant.Entity, 10*configFetchLimit), nil
		},
		getScriptConfigFn: func(fctx context.Context, _ string) (*homeassistant.ScriptConfig, error) {
			fetches.Add(1)
			cancel()
			return nil, fctx.Err()
		},
	}

	_, err := (&ScriptHandlers{}).findScriptForWrite(ctx, c, "whatever")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if got := err.Error(); strings.Contains(got, "script not found") {
		t.Errorf("error %q must not claim the script was not found", got)
	}
	// Fetches run in parallel: those already in flight may finish, no new ones may start.
	if got := fetches.Load(); got < 1 || got > configFetchLimit {
		t.Errorf("fetched %d scripts, want 1 to %d", got, configFetchLimit)
	}
}
