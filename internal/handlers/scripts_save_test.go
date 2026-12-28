package handlers

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// TestManageScript_Update_SendsNoReload verifies that update issues no reload: Home Assistant
// reloads the script after the write on its own, and the handler only polls script/config.
func TestManageScript_Update_SendsNoReload(t *testing.T) {
	t.Parallel()

	t.Run("config goes live without a warning", func(t *testing.T) {
		t.Parallel()
		text := runScriptSave(t, postSaveScriptClient(t, true, "off"), scriptUpdateAliasArgs)
		if !strings.Contains(text, "updated successfully") || strings.Contains(text, "warning") {
			t.Errorf("expected a plain success, got: %s", text)
		}
	})

	t.Run("no-op update writes nothing and calls no service", func(t *testing.T) {
		t.Parallel()
		client := postSaveScriptClient(t, true, "off")
		client.UpdateScriptFn = func(context.Context, string, homeassistant.ScriptConfig) error {
			t.Error("UpdateScript must NOT be called for a no-op update")
			return nil
		}
		noOp := map[string]any{"action": "update", "script_id": "morning_routine", "alias": "Morning Routine"}
		text := runScriptSave(t, client, noOp)
		if !strings.Contains(text, "no changes") {
			t.Errorf("expected 'no changes', got: %s", text)
		}
	})
}

// TestManageScript_Patch_SendsNoReload is the patch counterpart of
// TestManageScript_Update_SendsNoReload.
func TestManageScript_Patch_SendsNoReload(t *testing.T) {
	t.Parallel()

	t.Run("config goes live without a warning", func(t *testing.T) {
		t.Parallel()
		text := runScriptSave(t, postSaveScriptClient(t, true, "off"), scriptPatchModeArgs)
		if !strings.Contains(text, "patched successfully") || strings.Contains(text, "warning") {
			t.Errorf("expected a plain success, got: %s", text)
		}
	})

	t.Run("no-op patch writes nothing and calls no service", func(t *testing.T) {
		t.Parallel()
		client := postSaveScriptClient(t, true, "off")
		client.UpdateScriptFn = func(context.Context, string, homeassistant.ScriptConfig) error {
			t.Error("UpdateScript must NOT be called for a no-op patch")
			return nil
		}
		noOp := map[string]any{
			"action":     "patch",
			"script_id":  "morning_routine",
			"operations": []any{map[string]any{"op": "replace", "path": "/mode", "value": "single"}},
		}
		text := runScriptSave(t, client, noOp)
		if !strings.Contains(text, "no changes") {
			t.Errorf("expected 'no changes', got: %s", text)
		}
	})
}

// TestManageScript_Update_ConfigNotLive_PendingWarning verifies the pending warning when the
// running config still is the old one at the end of the poll. The mock decodes the same Home
// Assistant JSON on every read, so this also pins that GetScript (the pre-write encoding) and
// GetScriptConfig (the poll) encode a stored config identically: an unchanged config never reads
// as live.
func TestManageScript_Update_ConfigNotLive_PendingWarning(t *testing.T) {
	t.Parallel()

	for name, args := range map[string]map[string]any{"update": scriptUpdateAliasArgs, "patch": scriptPatchModeArgs} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			text := runScriptSave(t, postSaveScriptClient(t, false, "off"), args)
			if !strings.Contains(text, scriptReloadPendingWarning) {
				t.Errorf("expected pending warning, got: %s", text)
			}
			if strings.Contains(text, scriptLoadFailedWarning) {
				t.Errorf("unexpected load-failed warning: %s", text)
			}
		})
	}
}

// TestManageScript_Update_UnavailableAfterSave_Warns verifies that a saved config Home Assistant
// could not load (entity unavailable) is a success with the load-failed warning.
func TestManageScript_Update_UnavailableAfterSave_Warns(t *testing.T) {
	t.Parallel()

	for name, args := range map[string]map[string]any{"update": scriptUpdateAliasArgs, "patch": scriptPatchModeArgs} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			text := runScriptSave(t, postSaveScriptClient(t, true, "unavailable"), args)
			if !strings.Contains(text, scriptLoadFailedWarning) {
				t.Errorf("expected load-failed warning, got: %s", text)
			}
			if strings.Contains(text, scriptReloadPendingWarning) {
				t.Errorf("a config that went live is not pending: %s", text)
			}
		})
	}
}

// TestManageScript_Create_SendsNoReload verifies that create issues no reload and only waits for
// the entity Home Assistant creates on its own after the write.
func TestManageScript_Create_SendsNoReload(t *testing.T) {
	t.Parallel()

	createArgs := map[string]any{
		"action":    "create",
		"script_id": "morning_routine",
		"alias":     "Morning Routine",
		"sequence":  []any{map[string]any{"action": "light.turn_on"}},
	}
	newClient := func(t *testing.T, appears bool) *UniversalMockClient {
		t.Helper()
		client := &UniversalMockClient{GetConfigFileEntryFn: freeConfigFileKey}
		client.CreateScriptFn = func(context.Context, string, homeassistant.ScriptConfig) error { return nil }
		client.CallServiceFn = func(_ context.Context, domain, service string, _ map[string]any) ([]homeassistant.Entity, error) {
			t.Errorf("create must not call any service, got %s.%s", domain, service)
			return nil, nil
		}
		client.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
			if !appears {
				return nil, errors.New("entity not found")
			}
			return &homeassistant.Entity{EntityID: entityID, State: "off"}, nil
		}
		client.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			if !appears {
				return nil, nil
			}
			return []homeassistant.EntityRegistryEntry{{EntityID: "script.morning_routine", UniqueID: "morning_routine", Platform: "script"}}, nil
		}
		return client
	}

	t.Run("entity appears without a warning", func(t *testing.T) {
		t.Parallel()
		text := runScriptSave(t, newClient(t, true), createArgs)
		if !strings.Contains(text, "created successfully") || strings.Contains(text, "warning") {
			t.Errorf("expected a plain success, got: %s", text)
		}
	})

	t.Run("entity not yet visible warns without mentioning a reload ha-mcp no longer issues", func(t *testing.T) {
		t.Parallel()
		text := runScriptSave(t, newClient(t, false), createArgs)
		if !strings.Contains(text, "Home Assistant has not loaded it yet") {
			t.Errorf("expected not-loaded warning, got: %s", text)
		}
		if strings.Contains(text, "reload") {
			t.Errorf("the warning must not mention a reload ha-mcp no longer issues: %s", text)
		}
	})
}

// orderedScriptJSON is a script as Home Assistant's script/config returns it, with a step whose
// keys are in the order "action", "target".
const orderedScriptJSON = `{"alias":"Morning Routine","mode":"single",` +
	`"sequence":[{"action":"light.turn_on","target":{"entity_id":"light.x"}}]}`

// TestManageScript_OrderOnlySave_NeedsRestart verifies that a write which only reorders keys skips
// the post-save poll and says a restart is needed: Home Assistant compares scripts as dicts (key
// order ignored, script_matches_config), so script/config keeps returning the old order and the
// poll would burn the whole call budget on a reload that never comes.
func TestManageScript_OrderOnlySave_NeedsRestart(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		raw  string
	}{
		{
			name: "patch reorders a step",
			raw: `{"action":"patch","script_id":"morning_routine","operations":[` +
				`{"op":"replace","path":"/sequence/0","value":{"target":{"entity_id":"light.x"},"action":"light.turn_on"}}]}`,
		},
		{
			name: "update resends the sequence in another key order",
			raw: `{"action":"update","script_id":"morning_routine",` +
				`"sequence":[{"target":{"entity_id":"light.x"},"action":"light.turn_on"}]}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := postSaveScriptClientJSON(t, orderedScriptJSON, false, "off")
			written, readsAfterWrite := false, 0
			getConfig, updateScript := client.GetScriptConfigFn, client.UpdateScriptFn
			client.GetScriptConfigFn = func(ctx context.Context, id string) (*homeassistant.ScriptConfig, error) {
				if written {
					readsAfterWrite++
				}
				return getConfig(ctx, id)
			}
			client.UpdateScriptFn = func(ctx context.Context, id string, cfg homeassistant.ScriptConfig) error {
				written = true
				return updateScript(ctx, id, cfg)
			}

			// A deadline makes the post-save poll use the call budget (here 8 s), as in production.
			ctx, cancel := context.WithTimeout(fastAutomationCtx(), 10*time.Second)
			defer cancel()
			ctx, args := ctxWithRawArgs(t, ctx, tt.raw)
			start := time.Now()
			result, err := NewScriptHandlers().handleManageScript(ctx, client, args)
			elapsed := time.Since(start)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			text := result.Content[0].Text
			if result.IsError {
				t.Fatalf("expected success, got error: %s", text)
			}
			if !written {
				t.Fatalf("a reorder-only change must still be written: %s", text)
			}
			if !strings.Contains(text, scriptOrderOnlyWarning) {
				t.Errorf("expected the order-only warning, got: %s", text)
			}
			for _, unwanted := range []string{scriptReloadPendingWarning, scriptLoadFailedWarning} {
				if strings.Contains(text, unwanted) {
					t.Errorf("unexpected warning %q in: %s", unwanted, text)
				}
			}
			if readsAfterWrite != 0 {
				t.Errorf("post-save poll ran (%d script/config reads after the write), want none", readsAfterWrite)
			}
			if elapsed > 2*time.Second {
				t.Errorf("call took %v; a reorder-only save must not wait for a reload that never comes", elapsed)
			}
		})
	}
}

func TestScriptReloadNote(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		outcome reloadOutcome
		want    string
	}{
		{"done", reloadDone, ""},
		{"pending", reloadPending, scriptReloadPendingWarning},
		{"failed", reloadFailed, scriptLoadFailedWarning},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := scriptReloadNote(tt.outcome); got != tt.want {
				t.Errorf("note = %q, want %q", got, tt.want)
			}
		})
	}
}

// lossyOrderedScriptJSON is orderedScriptJSON as a UI-created script stores it, with keys ha-mcp's
// encoding drops (description "", fields {}): a reorder-only save posts a body that differs from
// the running raw config as a dict, so Home Assistant reloads the script.
const lossyOrderedScriptJSON = `{"alias":"Morning Routine","description":"","mode":"single","fields":{},` +
	`"sequence":[{"action":"light.turn_on","target":{"entity_id":"light.x"}}]}`

// TestManageScript_LossyReorderSave_PollsReload verifies that a reorder-only change is not reported
// as order-only when the posted body differs from the running raw config as a dict: Home Assistant
// reloads the script then, so the handler must poll for the new config.
func TestManageScript_LossyReorderSave_PollsReload(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		raw  string
	}{
		{
			name: "patch reorders a step",
			raw: `{"action":"patch","script_id":"morning_routine","operations":[` +
				`{"op":"replace","path":"/sequence/0","value":{"target":{"entity_id":"light.x"},"action":"light.turn_on"}}]}`,
		},
		{
			name: "update resends the sequence in another key order",
			raw: `{"action":"update","script_id":"morning_routine",` +
				`"sequence":[{"target":{"entity_id":"light.x"},"action":"light.turn_on"}]}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := postSaveScriptClientJSON(t, lossyOrderedScriptJSON, true, "off")
			var written atomic.Bool
			var readsAfterWrite atomic.Int32
			getConfig, updateScript := client.GetScriptConfigFn, client.UpdateScriptFn
			client.GetScriptConfigFn = func(ctx context.Context, id string) (*homeassistant.ScriptConfig, error) {
				if written.Load() {
					readsAfterWrite.Add(1)
				}
				return getConfig(ctx, id)
			}
			client.UpdateScriptFn = func(ctx context.Context, id string, cfg homeassistant.ScriptConfig) error {
				written.Store(true)
				return updateScript(ctx, id, cfg)
			}

			ctx, cancel := context.WithTimeout(fastAutomationCtx(), 10*time.Second)
			defer cancel()
			ctx, args := ctxWithRawArgs(t, ctx, tt.raw)
			result, err := NewScriptHandlers().handleManageScript(ctx, client, args)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			text := result.Content[0].Text
			if result.IsError {
				t.Fatalf("expected success, got error: %s", text)
			}
			if !written.Load() {
				t.Fatalf("the change must be written: %s", text)
			}
			for _, unwanted := range []string{scriptOrderOnlyWarning, scriptReloadPendingWarning, scriptLoadFailedWarning} {
				if strings.Contains(text, unwanted) {
					t.Errorf("unexpected warning %q in: %s", unwanted, text)
				}
			}
			if readsAfterWrite.Load() == 0 {
				t.Errorf("post-save poll did not run")
			}
		})
	}
}
