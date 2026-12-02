package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// injectFastWait returns a context with a fast wait config for unit tests.
// Uses a fixed 10ms poll interval; pass the desired timeout.
func injectFastWait(timeout time.Duration) context.Context {
	return mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{
		Timeout:      timeout,
		PollInterval: 10 * time.Millisecond,
	})
}

func TestSnapshotEntities_AllExist(t *testing.T) {
	baseTime := time.Now()
	client := &UniversalMockClient{
		GetStateFn: func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
			switch entityID {
			case "light.living_room":
				return &homeassistant.Entity{EntityID: entityID, State: "off", LastChanged: baseTime}, nil
			case "light.bedroom":
				return &homeassistant.Entity{EntityID: entityID, State: "on", LastChanged: baseTime}, nil
			}
			return nil, errors.New("not found")
		},
	}

	snapshots := snapshotEntities(context.Background(), client, []string{"light.living_room", "light.bedroom"})
	if len(snapshots) != 2 {
		t.Fatalf("expected 2 snapshots, got %d", len(snapshots))
	}
}

func TestSnapshotEntities_SkipsMissing(t *testing.T) {
	client := &UniversalMockClient{
		GetStateFn: func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
			if entityID == "light.living_room" {
				return &homeassistant.Entity{EntityID: entityID, State: "off"}, nil
			}
			return nil, errors.New("not found")
		},
	}

	snapshots := snapshotEntities(context.Background(), client, []string{"light.living_room", "light.nonexistent"})
	if len(snapshots) != 1 {
		t.Fatalf("expected 1 snapshot (nonexistent skipped), got %d", len(snapshots))
	}
	if snapshots[0].EntityID != "light.living_room" {
		t.Errorf("expected light.living_room, got %s", snapshots[0].EntityID)
	}
}

func TestWaitForStateChanges_EmptySnapshots(t *testing.T) {
	client := &UniversalMockClient{}
	diffs, allChanged := waitForStateChanges(context.Background(), client, nil)
	if !allChanged {
		t.Error("expected allChanged=true for empty snapshots")
	}
	if len(diffs) != 0 {
		t.Errorf("expected 0 diffs, got %d", len(diffs))
	}
}

func TestWaitForStateChanges_StateChanges(t *testing.T) {
	beforeTime := time.Now().Add(-2 * time.Second)
	afterTime := time.Now()

	var callCount int32
	client := &UniversalMockClient{
		GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
			n := atomic.AddInt32(&callCount, 1)
			if n < 3 {
				return &homeassistant.Entity{EntityID: "light.x", State: "off", LastChanged: beforeTime}, nil
			}
			return &homeassistant.Entity{EntityID: "light.x", State: "on", LastChanged: afterTime}, nil
		},
	}

	snap := entitySnapshot{EntityID: "light.x", State: "off", LastChanged: beforeTime}
	ctx := injectFastWait(500 * time.Millisecond)

	diffs, allChanged := waitForStateChanges(ctx, client, []entitySnapshot{snap})
	if !allChanged {
		t.Error("expected allChanged=true")
	}
	if len(diffs) != 1 || !diffs[0].Changed {
		t.Error("expected diff to show changed=true")
	}
	if diffs[0].NewState != "on" {
		t.Errorf("expected new state 'on', got %q", diffs[0].NewState)
	}
}

func TestWaitForStateChanges_Timeout(t *testing.T) {
	beforeTime := time.Now().Add(-2 * time.Second)

	client := &UniversalMockClient{
		GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
			// State never changes
			return &homeassistant.Entity{EntityID: "light.x", State: "off", LastChanged: beforeTime}, nil
		},
	}

	snap := entitySnapshot{EntityID: "light.x", State: "off", LastChanged: beforeTime}
	ctx := injectFastWait(50 * time.Millisecond)

	diffs, allChanged := waitForStateChanges(ctx, client, []entitySnapshot{snap})
	if allChanged {
		t.Error("expected allChanged=false on timeout")
	}
	if len(diffs) != 1 || diffs[0].Changed {
		t.Error("expected unchanged diff on timeout")
	}
}

func TestFormatStateDiffs_Empty(t *testing.T) {
	result := formatStateDiffs(nil, false)
	if result != "" {
		t.Errorf("expected empty string for nil diffs, got %q", result)
	}
}

func TestFormatStateDiffs_WithChanges(t *testing.T) {
	diffs := []stateDiff{
		{EntityID: "light.x", OldState: "off", NewState: "on", Changed: true},
	}
	result := formatStateDiffs(diffs, false)
	if !strings.Contains(result, "light.x: off → on") {
		t.Errorf("expected 'light.x: off → on' in output, got %q", result)
	}
}

func TestFormatStateDiffs_WithTimeout(t *testing.T) {
	diffs := []stateDiff{
		{EntityID: "light.x", OldState: "off", NewState: "", Changed: false},
	}
	result := formatStateDiffs(diffs, true)
	if !strings.Contains(result, "warning") {
		t.Errorf("expected warning in timeout output, got %q", result)
	}
	if !strings.Contains(result, "light.x") {
		t.Errorf("expected entity ID in warning, got %q", result)
	}
}

func TestFormatStateDiffs_MixedChangedAndTimeout(t *testing.T) {
	diffs := []stateDiff{
		{EntityID: "light.x", OldState: "off", NewState: "on", Changed: true},
		{EntityID: "light.y", OldState: "on", NewState: "", Changed: false},
	}
	result := formatStateDiffs(diffs, true)
	if !strings.Contains(result, "light.x: off → on") {
		t.Errorf("expected changed entity in output, got %q", result)
	}
	if !strings.Contains(result, "warning") || !strings.Contains(result, "light.y") {
		t.Errorf("expected warning with light.y in output, got %q", result)
	}
}

func TestWaitForEntityAppear_Integration(t *testing.T) {
	var callCount int32
	client := &UniversalMockClient{
		GetStateFn: func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
			n := atomic.AddInt32(&callCount, 1)
			if n < 4 {
				return nil, errors.New("not found")
			}
			return &homeassistant.Entity{EntityID: entityID, State: "on"}, nil
		},
	}

	ctx := injectFastWait(500 * time.Millisecond)
	entity, ok := waitForEntityAppear(ctx, client, "light.x")
	if !ok {
		t.Fatal("expected entity to appear")
	}
	if entity.EntityID != "light.x" {
		t.Errorf("expected light.x, got %s", entity.EntityID)
	}
}

func TestWaitForEntityAppear_Timeout(t *testing.T) {
	client := &UniversalMockClient{
		GetStateFn: func(context.Context, string) (*homeassistant.Entity, error) {
			return nil, errors.New("not found")
		},
	}

	ctx := injectFastWait(50 * time.Millisecond)
	_, ok := waitForEntityAppear(ctx, client, "light.x")
	if ok {
		t.Error("expected timeout (false)")
	}
}

func TestWaitForEntityDisappear_Integration(t *testing.T) {
	var callCount int32
	client := &UniversalMockClient{
		GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
			n := atomic.AddInt32(&callCount, 1)
			if n < 4 {
				return &homeassistant.Entity{EntityID: "light.x"}, nil
			}
			return nil, homeassistant.ErrEntityNotFound
		},
	}

	ctx := injectFastWait(500 * time.Millisecond)
	ok := waitForEntityDisappear(ctx, client, "light.x")
	if !ok {
		t.Fatal("expected entity to disappear")
	}
}

func TestWaitForEntityDisappear_Timeout(t *testing.T) {
	client := &UniversalMockClient{
		GetStateFn: func(context.Context, string) (*homeassistant.Entity, error) {
			return &homeassistant.Entity{EntityID: "light.x"}, nil
		},
	}

	ctx := injectFastWait(50 * time.Millisecond)
	ok := waitForEntityDisappear(ctx, client, "light.x")
	if ok {
		t.Error("expected timeout (false)")
	}
}

func TestReloadAndWaitForEntity(t *testing.T) {
	var callServiceCalled bool
	var callCount int32

	client := &UniversalMockClient{
		CallServiceFn: func(_ context.Context, domain, service string, _ map[string]any) ([]homeassistant.Entity, error) {
			if domain == "automation" && service == "reload" {
				callServiceCalled = true
			}
			return nil, nil
		},
		GetStateFn: func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
			n := atomic.AddInt32(&callCount, 1)
			if n < 3 {
				return nil, errors.New("not found")
			}
			return &homeassistant.Entity{EntityID: entityID, State: "on"}, nil
		},
	}

	ctx := injectFastWait(500 * time.Millisecond)
	entity, ok := reloadAndWaitForEntity(ctx, client, "automation", "automation.test")
	if !ok {
		t.Fatal("expected entity to appear after reload")
	}
	if !callServiceCalled {
		t.Error("expected reload service to be called")
	}
	if entity.EntityID != "automation.test" {
		t.Errorf("expected automation.test, got %s", entity.EntityID)
	}
}

func TestServiceChangesTargetState(t *testing.T) {
	t.Parallel()

	tests := []struct {
		domain  string
		service string
		want    bool
	}{
		{"automation", "trigger", false},
		{"homeassistant", "update_entity", false},
		{"script", "turn_on", false},
		{"script", "toggle", false},
		{"script", "morning_routine", false},
		{"script", "turn_off", true},
		{"light", "turn_off", true},
		{"automation", "turn_on", true},
		{"automation", "turn_off", true},
		{"automation", "toggle", true},
		{"light", "turn_on", true},
		{"homeassistant", "turn_off", true},
	}
	for _, tt := range tests {
		t.Run(tt.domain+"."+tt.service, func(t *testing.T) {
			t.Parallel()
			if got := serviceChangesTargetState(tt.domain, tt.service); got != tt.want {
				t.Errorf("serviceChangesTargetState(%q, %q) = %v, want %v", tt.domain, tt.service, got, tt.want)
			}
		})
	}
}

// newTraceListEntry builds a minimal trace/list entry for waitForNewTrace tests.
func newTraceListEntry(runID, start string) map[string]any {
	return map[string]any{"run_id": runID, "timestamp": map[string]any{"start": start}}
}

func TestWaitForNewTrace(t *testing.T) {
	data := map[string]any{"domain": "automation", "item_id": "cfg"}
	oldRun := newTraceListEntry("r1", "2026-10-30T08:00:00Z")
	newRun := newTraceListEntry("r2", "2026-10-30T09:00:00Z")

	t.Run("finds a run that appears after a few polls", func(t *testing.T) {
		var calls atomic.Int32
		client := &UniversalMockClient{
			SendHACSCommandFn: func(context.Context, string, map[string]any) (any, error) {
				if calls.Add(1) < 3 {
					return []any{oldRun}, nil
				}
				return []any{oldRun, newRun}, nil
			},
		}

		got, found := waitForNewTrace(injectFastWait(time.Second), client, data, "r1")
		if !found {
			t.Fatal("expected the new run to be found")
		}
		if runID := getMapString(got, "run_id", ""); runID != "r2" {
			t.Errorf("run_id = %q, want r2", runID)
		}
	})

	t.Run("empty baseline accepts any trace", func(t *testing.T) {
		client := &UniversalMockClient{
			SendHACSCommandFn: func(context.Context, string, map[string]any) (any, error) {
				return []any{oldRun}, nil
			},
		}

		got, found := waitForNewTrace(injectFastWait(time.Second), client, data, "")
		if !found || getMapString(got, "run_id", "") != "r1" {
			t.Errorf("got (%v, %v), want run r1 found", got, found)
		}
	})

	t.Run("times out when the newest run is still the baseline", func(t *testing.T) {
		client := &UniversalMockClient{
			SendHACSCommandFn: func(context.Context, string, map[string]any) (any, error) {
				return []any{oldRun}, nil
			},
		}

		got, found := waitForNewTrace(injectFastWait(60*time.Millisecond), client, data, "r1")
		if found || got != nil {
			t.Errorf("got (%v, %v), want (nil, false)", got, found)
		}
	})

	t.Run("poll errors are retried", func(t *testing.T) {
		var calls atomic.Int32
		client := &UniversalMockClient{
			SendHACSCommandFn: func(context.Context, string, map[string]any) (any, error) {
				if calls.Add(1) == 1 {
					return nil, errors.New("transient")
				}
				return []any{newRun}, nil
			},
		}

		if _, found := waitForNewTrace(injectFastWait(time.Second), client, data, "r1"); !found {
			t.Error("expected the run to be found after a failed poll")
		}
	})

	t.Run("not_triggered entries never count as a run", func(t *testing.T) {
		skipped := newTraceListEntry("r9", "2026-10-30T10:00:00Z")
		skipped["not_triggered"] = true
		client := &UniversalMockClient{
			SendHACSCommandFn: func(context.Context, string, map[string]any) (any, error) {
				return []any{oldRun, skipped}, nil
			},
		}

		if _, found := waitForNewTrace(injectFastWait(60*time.Millisecond), client, data, "r1"); found {
			t.Error("a not_triggered entry must not satisfy the wait")
		}
	})

	t.Run("canceled context returns promptly", func(t *testing.T) {
		client := &UniversalMockClient{
			SendHACSCommandFn: func(context.Context, string, map[string]any) (any, error) {
				return []any{oldRun}, nil
			},
		}
		ctx, cancel := context.WithCancel(injectFastWait(10 * time.Second))
		cancel()

		start := time.Now()
		if _, found := waitForNewTrace(ctx, client, data, "r1"); found {
			t.Error("did not expect a run")
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Errorf("took %v after cancel", elapsed)
		}
	})
}

func TestPostWritePollerConfig(t *testing.T) {
	t.Parallel()

	wc := mcp.WaitConfig{Timeout: 3 * time.Second, PollInterval: 7 * time.Millisecond}
	tests := []struct {
		name     string
		deadline time.Duration // 0: no deadline
		minWant  time.Duration
		maxWant  time.Duration
	}{
		{"no deadline uses the Smart Wait timeout", 0, wc.Timeout, wc.Timeout},
		{"deadline in 10s leaves the headroom", 10 * time.Second, 7900 * time.Millisecond, 8 * time.Second},
		{"deadline inside the headroom floors at 0", 1 * time.Second, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := mcp.WithWaitConfig(context.Background(), wc)
			if tt.deadline > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, tt.deadline)
				defer cancel()
			}
			got := postWritePollerConfig(ctx)
			if got.Timeout < tt.minWant || got.Timeout > tt.maxWant {
				t.Errorf("Timeout = %v, want within [%v, %v]", got.Timeout, tt.minWant, tt.maxWant)
			}
			if got.PollInterval != wc.PollInterval {
				t.Errorf("PollInterval = %v, want %v", got.PollInterval, wc.PollInterval)
			}
		})
	}
}

// fetchStep is one scripted answer of a configFetcher.
type fetchStep struct {
	body string
	err  error
}

// scriptedFetcher answers with steps in order and repeats the last one forever, counting calls.
func scriptedFetcher(steps []fetchStep, calls *atomic.Int32) configFetcher {
	return func(context.Context) ([]byte, error) {
		i := int(calls.Add(1)) - 1
		if i >= len(steps) {
			i = len(steps) - 1
		}
		if steps[i].err != nil {
			return nil, steps[i].err
		}
		return []byte(steps[i].body), nil
	}
}

func TestWaitForConfigLive(t *testing.T) {
	t.Parallel()

	const (
		before  = `{"id":"a","mode":"single"}`
		written = `{"id":"a","mode":"queued"}`
		newCfg  = `{"mode":"queued","id":"a"}` // HA's own key order: differs from both
	)
	errFetch := errors.New("fetch failed")
	tests := []struct {
		name     string
		steps    []fetchStep
		canceled bool
		want     reloadOutcome
		minCalls int32
		maxCalls int32 // 0: no upper bound
		maxTime  time.Duration
	}{
		{"old twice then new", []fetchStep{{body: before}, {body: before}, {body: newCfg}}, false, reloadDone, 3, 3, 0},
		{"written on the first poll", []fetchStep{{body: written}}, false, reloadDone, 1, 1, 0},
		{"errors keep polling", []fetchStep{{err: errFetch}, {err: errFetch}, {body: newCfg}}, false, reloadDone, 3, 3, 0},
		{"old forever is pending", []fetchStep{{body: before}}, false, reloadPending, 2, 0, 300 * time.Millisecond},
		{"canceled ctx is pending", []fetchStep{{body: newCfg}}, true, reloadPending, 0, 1, 50 * time.Millisecond},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 200 * time.Millisecond, PollInterval: 5 * time.Millisecond})
			if tt.canceled {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			var calls atomic.Int32
			start := time.Now()
			got := waitForConfigLive(ctx, scriptedFetcher(tt.steps, &calls), []byte(before), []byte(written))
			elapsed := time.Since(start)
			if got != tt.want {
				t.Errorf("outcome = %v, want %v", got, tt.want)
			}
			n := calls.Load()
			if n < tt.minCalls || (tt.maxCalls > 0 && n > tt.maxCalls) {
				t.Errorf("fetch calls = %d, want within [%d, %d]", n, tt.minCalls, tt.maxCalls)
			}
			if tt.maxTime > 0 && elapsed > tt.maxTime {
				t.Errorf("returned after %v, want within %v", elapsed, tt.maxTime)
			}
		})
	}
}

func TestWaitForSavedConfig_UnavailableIsFailed(t *testing.T) {
	t.Parallel()

	const (
		before  = `{"id":"a","mode":"single"}`
		written = `{"id":"a","mode":"queued"}`
	)
	tests := []struct {
		name     string
		live     bool
		state    string
		stateErr error
		want     reloadOutcome
		attrs    map[string]any
	}{
		{"live and unavailable is failed", true, "unavailable", nil, reloadFailed, nil},
		{"live and unavailable, restored false, is failed", true, "unavailable", nil, reloadFailed, map[string]any{"restored": false}},
		// HA's placeholder for an entity removed while its registry entry remains (mid-reload).
		{"live and restored-unavailable placeholder is done", true, "unavailable", nil, reloadDone, map[string]any{"restored": true}},
		{"live and on is done", true, "on", nil, reloadDone, nil},
		{"live and GetState error stays done", true, "", errors.New("state read failed"), reloadDone, nil},
		{"not live is pending without a state read", false, "unavailable", nil, reloadPending, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})
			body := before
			if tt.live {
				body = written
			}
			var calls atomic.Int32
			var stateReads atomic.Int32
			client := &UniversalMockClient{
				GetStateFn: func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
					stateReads.Add(1)
					if entityID != "automation.a" {
						t.Errorf("GetState(%q), want automation.a", entityID)
					}
					if tt.stateErr != nil {
						return nil, tt.stateErr
					}
					return &homeassistant.Entity{EntityID: entityID, State: tt.state, Attributes: tt.attrs}, nil
				},
			}
			got := waitForSavedConfig(ctx, client, "automation.a", scriptedFetcher([]fetchStep{{body: body}}, &calls), []byte(before), []byte(written))
			if got != tt.want {
				t.Errorf("outcome = %v, want %v", got, tt.want)
			}
			if !tt.live && stateReads.Load() != 0 {
				t.Errorf("state read %d times for a config that never went live", stateReads.Load())
			}
		})
	}
}

// haAutomationConfigJSON is an automation as Home Assistant's automation/config command returns
// it: singular list keys, keys out of alphabetical order (also nested) and unmodeled keys.
const haAutomationConfigJSON = `{
	"id": "kitchen",
	"alias": "Kitchen",
	"trigger": [{"platform": "state", "to": "on", "entity_id": "binary_sensor.door", "for": {"minutes": 2}}],
	"mode": "single",
	"variables": {"zeta": "1", "alpha": "{{ zeta }}"},
	"action": [{"service": "light.turn_on", "target": {"entity_id": "light.kitchen"}}],
	"initial_state": true,
	"trace": {"stored_traces": 10}
}`

// TestAutomationConfigFetcher_MatchesHandlerEncoding pins that the poll's before bytes (encoded
// by the handlers from the config GetAutomation returned) and the fetcher's bytes for the same,
// unchanged config are identical, so an unchanged running config never counts as live.
func TestAutomationConfigFetcher_MatchesHandlerEncoding(t *testing.T) {
	t.Parallel()

	var requested []string
	client := &UniversalMockClient{}
	client.GetAutomationFn = func(_ context.Context, id string) (*homeassistant.Automation, error) {
		requested = append(requested, id)
		var cfg homeassistant.AutomationConfig
		if err := json.Unmarshal([]byte(haAutomationConfigJSON), &cfg); err != nil {
			return nil, err
		}
		return &homeassistant.Automation{EntityID: "automation.kitchen", Config: &cfg}, nil
	}

	current, err := client.GetAutomation(context.Background(), "kitchen")
	if err != nil {
		t.Fatalf("GetAutomation: %v", err)
	}
	before, err := json.Marshal(current.Config)
	if err != nil {
		t.Fatalf("marshal before: %v", err)
	}

	fetch := automationConfigFetcher(client, "automation.kitchen")
	got, err := fetch(context.Background())
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if string(got) != string(before) {
		t.Fatalf("fetched encoding differs from the handler's before encoding:\nfetch:  %s\nbefore: %s", got, before)
	}
	if requested[len(requested)-1] != "automation.kitchen" {
		t.Errorf("fetcher asked for %q, want automation.kitchen", requested[len(requested)-1])
	}

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 30 * time.Millisecond, PollInterval: 5 * time.Millisecond})
	if outcome := waitForConfigLive(ctx, fetch, before, []byte(`{"id":"kitchen"}`)); outcome != reloadPending {
		t.Errorf("unchanged running config reported as %v, want reloadPending", outcome)
	}
}

func TestAutomationConfigFetcher_NilConfigIsError(t *testing.T) {
	t.Parallel()

	client := &UniversalMockClient{}
	client.GetAutomationFn = func(context.Context, string) (*homeassistant.Automation, error) {
		return &homeassistant.Automation{EntityID: "automation.kitchen"}, nil
	}
	if _, err := automationConfigFetcher(client, "automation.kitchen")(context.Background()); err == nil {
		t.Error("expected an error for a nil config")
	}
}

func TestAutomationReloadNote(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		outcome     reloadOutcome
		hasForTimer bool
		want        string
	}{
		{"done without for", reloadDone, false, ""},
		{"done with for", reloadDone, true, automationForTimerReloadWarning},
		{"pending without for", reloadPending, false, automationReloadPendingWarning},
		{"pending with for", reloadPending, true, automationReloadPendingWarning + automationForTimerReloadWarning},
		{"failed without for", reloadFailed, false, automationLoadFailedWarning},
		{"failed with for", reloadFailed, true, automationLoadFailedWarning},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := automationReloadNote(tt.outcome, tt.hasForTimer); got != tt.want {
				t.Errorf("note = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSameJSONIgnoringKeyOrder(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		a, b string
		want bool
	}{
		{"identical", `{"a":1,"b":2}`, `{"a":1,"b":2}`, true},
		{"top-level reorder", `{"a":1,"b":2}`, `{"b":2,"a":1}`, true},
		{"nested reorder", `{"v":{"x":"1","y":"{{ x }}"}}`, `{"v":{"y":"{{ x }}","x":"1"}}`, true},
		{"array order matters", `{"l":[1,2]}`, `{"l":[2,1]}`, false},
		{"value change", `{"a":1}`, `{"a":2}`, false},
		{"added key", `{"a":1}`, `{"a":1,"b":2}`, false},
		{"invalid json", `{"a":1}`, `{"a":`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := sameJSONIgnoringKeyOrder([]byte(tt.a), []byte(tt.b)); got != tt.want {
				t.Errorf("sameJSONIgnoringKeyOrder(%s, %s) = %v, want %v", tt.a, tt.b, got, tt.want)
			}
		})
	}
}
