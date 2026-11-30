package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// entitySnapshot captures entity state before a service call for change detection.
type entitySnapshot struct {
	EntityID    string
	State       string
	LastChanged time.Time
}

// stateDiff records how an entity's state changed after a service call.
type stateDiff struct {
	EntityID string
	OldState string
	NewState string
	Changed  bool
}

// servicesWithoutTargetStateChange lists "domain.service" calls that, by design, leave the state
// of the entity they target alone, so the Smart Wait poll can only run into its timeout and
// report a spurious "state change not confirmed" warning:
//   - automation.trigger runs the automation's actions; the automation entity stays "on" (its
//     last_triggered attribute moves, its state does not).
//   - homeassistant.update_entity only refreshes the entity's data from its source.
//
// The script domain is not listed here but handled by a rule in serviceChangesTargetState: a
// script run (script.turn_on, script.toggle, or script.<object_id> called by name) goes off ->
// on -> off, so a fast script finishes between polls and the poll only times out (verified live
// against HA), and a static table cannot list script object ids. Only script.turn_off flips a
// running script's state, so it keeps the wait.
//
// automation.turn_on/turn_off/toggle are deliberately absent: they do flip the target's state.
var servicesWithoutTargetStateChange = map[string]struct{}{
	"automation.trigger":          {},
	"homeassistant.update_entity": {},
}

// serviceDomainScript is the script service domain, exempt from the Smart Wait except turn_off.
const serviceDomainScript = "script"

// serviceChangesTargetState reports whether calling domain.service is expected to change the
// state of its target entities, i.e. whether snapshotting and polling them is meaningful.
func serviceChangesTargetState(domain, service string) bool {
	if domain == serviceDomainScript {
		return service == "turn_off"
	}
	_, exempt := servicesWithoutTargetStateChange[domain+"."+service]
	return !exempt
}

// snapshotEntities captures the current state of each entity.
// Entities that don't exist (GetState error) are silently skipped.
func snapshotEntities(ctx context.Context, client homeassistant.Client, entityIDs []string) []entitySnapshot {
	var snapshots []entitySnapshot
	for _, id := range entityIDs {
		entity, err := client.GetState(ctx, id)
		if err != nil || entity == nil {
			continue
		}
		snapshots = append(snapshots, entitySnapshot{
			EntityID:    entity.EntityID,
			State:       entity.State,
			LastChanged: entity.LastChanged,
		})
	}
	return snapshots
}

// waitForStateChanges polls until all snapshotted entities have changed state or the timeout expires.
// Returns the collected diffs and whether all entities changed (true = all changed, false = timeout).
func waitForStateChanges(ctx context.Context, client homeassistant.Client, snapshots []entitySnapshot) ([]stateDiff, bool) {
	if len(snapshots) == 0 {
		return nil, true
	}

	cfg := pollerConfigFromContext(ctx)
	pollCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()

	ticker := time.NewTicker(cfg.PollInterval)
	defer ticker.Stop()

	// Build lookup maps for O(1) access
	remaining := make(map[string]entitySnapshot, len(snapshots))
	for _, s := range snapshots {
		remaining[s.EntityID] = s
	}

	diffs := make([]stateDiff, len(snapshots))
	diffIdx := make(map[string]int, len(snapshots))
	for i, s := range snapshots {
		diffs[i] = stateDiff{EntityID: s.EntityID, OldState: s.State}
		diffIdx[s.EntityID] = i
	}

	for {
		select {
		case <-pollCtx.Done():
			return diffs, false
		case <-ticker.C:
			for id, snap := range remaining {
				entity, err := client.GetState(pollCtx, id)
				if err != nil {
					continue
				}
				// Only consider the state changed when the state string actually differs.
				// Checking LastChanged alone can produce misleading "off → off" diffs.
				if entity.State != snap.State {
					i := diffIdx[id]
					diffs[i].NewState = entity.State
					diffs[i].Changed = true
					delete(remaining, id)
				}
			}
			if len(remaining) == 0 {
				return diffs, true
			}
		}
	}
}

// formatStateDiffs builds a string summary to append to service success messages.
// Returns empty string if there are no diffs to report.
func formatStateDiffs(diffs []stateDiff, timedOut bool) string {
	if len(diffs) == 0 {
		return ""
	}

	var changed []string
	var unchanged []string

	for _, d := range diffs {
		if d.Changed {
			changed = append(changed, fmt.Sprintf("%s: %s → %s", d.EntityID, d.OldState, d.NewState))
		} else {
			unchanged = append(unchanged, d.EntityID)
		}
	}

	var parts []string
	if len(changed) > 0 {
		parts = append(parts, "\nState changes: "+strings.Join(changed, ", "))
	}
	if len(unchanged) > 0 && timedOut {
		parts = append(parts, "\n(warning: state change not confirmed within timeout for: "+strings.Join(unchanged, ", ")+")")
	}
	return strings.Join(parts, "")
}

// waitForEntityAppear polls until the entity appears in Home Assistant state.
// Returns (entity, true) on success, (nil, false) on timeout.
func waitForEntityAppear(ctx context.Context, client homeassistant.Client, entityID string) (*homeassistant.Entity, bool) {
	cfg := pollerConfigFromContext(ctx)
	return homeassistant.WaitForEntityAppear(ctx, client.GetState, entityID, cfg)
}

// waitForEntityDisappear polls until the entity disappears from Home Assistant state.
// Returns true when gone, false on timeout.
func waitForEntityDisappear(ctx context.Context, client homeassistant.Client, entityID string) bool {
	cfg := pollerConfigFromContext(ctx)
	return homeassistant.WaitForEntityDisappear(ctx, client.GetState, entityID, cfg)
}

// reloadAndWaitForEntity triggers a domain reload then waits for the entity to appear.
// Reload errors are silently ignored — the entity may still appear even if reload has issues.
// Returns (entity, true) on success, (nil, false) on timeout.
func reloadAndWaitForEntity(ctx context.Context, client homeassistant.Client, domain, entityID string) (*homeassistant.Entity, bool) {
	_, _ = client.CallService(ctx, domain, "reload", nil)
	return waitForEntityAppear(ctx, client, entityID)
}

// reloadOutcome classifies how the wait for a saved config ended, so callers can tell a config
// Home Assistant could not load from one whose reload is simply not finished yet.
type reloadOutcome int

const (
	// reloadDone: the new config is live.
	reloadDone reloadOutcome = iota
	// reloadPending: the new config was not seen live before the wait ended (bound reached,
	// context done). Home Assistant reloads the automation after every config write on its own,
	// so it normally becomes live a moment later.
	reloadPending
	// reloadFailed: the new config is live but Home Assistant could not load it (the entity is
	// unavailable).
	reloadFailed
)

// postWriteHeadroom is the time left for building the reply after the post-write poll.
const postWriteHeadroom = 2 * time.Second

// postWritePollerConfig returns the Smart Wait poll interval and, as the timeout, the time until
// ctx's deadline minus postWriteHeadroom (floored at 0), or the Smart Wait timeout when ctx has
// no deadline. Home Assistant's own post-save reload can outlast the Smart Wait, so the wait for
// it may use the rest of the call budget.
func postWritePollerConfig(ctx context.Context) homeassistant.EntityPollerConfig {
	cfg := pollerConfigFromContext(ctx)
	if deadline, ok := ctx.Deadline(); ok {
		cfg.Timeout = max(time.Until(deadline)-postWriteHeadroom, 0)
	}
	return cfg
}

// configFetcher returns the ordered JSON encoding of an entity's running config.
type configFetcher func(ctx context.Context) ([]byte, error)

// pollUntil calls done at once and then every cfg.PollInterval until done reports true (pollUntil
// returns true) or cfg.Timeout or ctx ends (false). done gets the bounded poll context.
func pollUntil(ctx context.Context, cfg homeassistant.EntityPollerConfig, done func(context.Context) bool) bool {
	pollCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()

	ticker := time.NewTicker(cfg.PollInterval)
	defer ticker.Stop()

	for {
		if pollCtx.Err() != nil {
			return false
		}
		if done(pollCtx) {
			return true
		}
		select {
		case <-pollCtx.Done():
			return false
		case <-ticker.C:
		}
	}
}

// waitForConfigLive polls fetch at once and then every PollInterval (bounded by
// postWritePollerConfig and ctx) until the encoding differs from before or equals written.
// Fetch errors mean "keep polling". Returns reloadDone or reloadPending. before must be encoded
// the way fetch encodes (same type, same json.Marshal path), or an unchanged config reads as live.
func waitForConfigLive(ctx context.Context, fetch configFetcher, before, written []byte) reloadOutcome {
	live := pollUntil(ctx, postWritePollerConfig(ctx), func(pollCtx context.Context) bool {
		got, err := fetch(pollCtx)
		return err == nil && (bytes.Equal(got, written) || !bytes.Equal(got, before))
	})
	if live {
		return reloadDone
	}
	return reloadPending
}

// preWriteConfig is what the post-save check needs from the config that ran before a write.
type preWriteConfig struct {
	// enc is its json.Marshal encoding, the form the poll compares config reads against.
	enc []byte
	// source is the raw config Home Assistant returned for it (SourceJSON), nil when unknown.
	source []byte
}

// savedOrderOnly reports whether saving stored (the config Home Assistant stores for the write)
// leaves the running config in place: Home Assistant replaces an automation or script only when
// the stored config differs from the running raw config as a dict (key order ignored). An unknown
// raw config is never order-only, so the caller polls instead.
func savedOrderOnly(source, stored []byte) bool {
	return source != nil && sameJSONIgnoringKeyOrder(source, stored)
}

// sameJSONIgnoringKeyOrder reports whether a and b decode to equal JSON values when object key
// order is ignored at every level (array order still counts), the way Home Assistant compares a
// saved config with the running one (Python dict equality). Invalid JSON is never equal.
func sameJSONIgnoringKeyOrder(a, b []byte) bool {
	var av, bv any
	if json.Unmarshal(a, &av) != nil || json.Unmarshal(b, &bv) != nil {
		return false
	}
	return reflect.DeepEqual(av, bv)
}

// waitForSavedConfig runs waitForConfigLive and, on reloadDone, reads entityID's state once:
// "unavailable" means Home Assistant could not load the saved config (reloadFailed), unless it is
// the restored placeholder (see isRestoredPlaceholder). A GetState error keeps reloadDone.
func waitForSavedConfig(ctx context.Context, client homeassistant.Client, entityID string, fetch configFetcher, before, written []byte) reloadOutcome {
	outcome := waitForConfigLive(ctx, fetch, before, written)
	if outcome != reloadDone {
		return outcome
	}
	entity, err := client.GetState(ctx, entityID)
	if err == nil && entity != nil && entity.State == stateUnavailable && !isRestoredPlaceholder(entity) {
		return reloadFailed
	}
	return reloadDone
}

// isRestoredPlaceholder reports whether entity is the "unavailable" state Home Assistant writes,
// with attribute restored: true, for an entity whose registry entry remains while the entity
// itself is gone (as while a reload replaces it); it says nothing about whether the config loaded.
func isRestoredPlaceholder(entity *homeassistant.Entity) bool {
	restored, _ := entity.Attributes["restored"].(bool)
	return restored
}

// automationConfigFetcher reads entityID's running config (automation/config) and encodes it
// with json.Marshal, the same path the handlers use for the pre-write encoding. A nil config is
// an error.
func automationConfigFetcher(client homeassistant.Client, entityID string) configFetcher {
	return func(ctx context.Context) ([]byte, error) {
		auto, err := client.GetAutomation(ctx, entityID)
		if err != nil {
			return nil, err
		}
		if auto == nil || auto.Config == nil {
			return nil, errors.New("automation has no config")
		}
		return json.Marshal(auto.Config)
	}
}

// waitForTraces polls trace/list until at least one trace is returned or the timeout expires.
// Returns the trace list and whether any were found before the timeout.
// Used when wait=true on manage_trace:list to handle async trace recording.
func waitForTraces(ctx context.Context, client homeassistant.Client, data map[string]any) ([]any, bool) {
	cfg := pollerConfigFromContext(ctx)
	pollCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()

	ticker := time.NewTicker(cfg.PollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-pollCtx.Done():
			return nil, false
		case <-ticker.C:
			response, err := client.SendHACSCommand(pollCtx, "trace/list", data)
			if err != nil {
				continue
			}
			switch v := response.(type) {
			case []any:
				if len(v) > 0 {
					return v, true
				}
			case []map[string]any:
				if len(v) > 0 {
					traces := make([]any, len(v))
					for i, item := range v {
						traces[i] = item
					}
					return traces, true
				}
			}
		}
	}
}

// waitForNewTrace polls trace/list until the newest run differs from baselineRunID (empty when the
// automation had no run yet, so any run counts) or the timeout expires. Unlike waitForTraces it
// compares against a baseline, so an older run in a non-empty list cannot satisfy it. The first
// poll happens immediately: HA stores a run's trace when the run starts, so it is usually there
// within milliseconds. Returns the new trace and whether it was found; canceling ctx ends the
// wait early.
func waitForNewTrace(ctx context.Context, client homeassistant.Client, data map[string]any, baselineRunID string) (map[string]any, bool) {
	cfg := pollerConfigFromContext(ctx)
	pollCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()

	ticker := time.NewTicker(cfg.PollInterval)
	defer ticker.Stop()

	for {
		if pollCtx.Err() != nil {
			return nil, false
		}
		if response, err := client.SendHACSCommand(pollCtx, "trace/list", data); err == nil {
			latest := latestTraceEntry(parseTraceListResponse(response))
			if latest != nil && getMapString(latest, "run_id", "") != baselineRunID {
				return latest, true
			}
		}
		select {
		case <-pollCtx.Done():
			return nil, false
		case <-ticker.C:
		}
	}
}

// pollerConfigFromContext converts the MCP WaitConfig from the context into an EntityPollerConfig.
func pollerConfigFromContext(ctx context.Context) homeassistant.EntityPollerConfig {
	wc := mcp.WaitConfigFromContext(ctx)
	return homeassistant.EntityPollerConfig{
		Timeout:      wc.Timeout,
		PollInterval: wc.PollInterval,
	}
}
