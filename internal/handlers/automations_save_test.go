package handlers

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

func TestManageAutomation_Delete_SendsNoReload(t *testing.T) {
	t.Parallel()

	var calls []string
	client := &UniversalMockClient{}
	client.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
		return []homeassistant.Automation{{EntityID: "automation.test", ConfigID: "test"}}, nil
	}
	client.GetAutomationFn = func(context.Context, string) (*homeassistant.Automation, error) {
		return &homeassistant.Automation{
			EntityID: "automation.test",
			Config:   &homeassistant.AutomationConfig{ID: "test", Alias: "Test"},
		}, nil
	}
	client.DeleteAutomationFn = func(context.Context, string) error { return nil }
	client.GetStateFn = func(context.Context, string) (*homeassistant.Entity, error) {
		return nil, homeassistant.ErrEntityNotFound
	}
	client.CallServiceFn = func(_ context.Context, domain, service string, _ map[string]any) ([]homeassistant.Entity, error) {
		calls = append(calls, domain+"."+service)
		return nil, nil
	}

	h := &AutomationHandlers{}
	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})
	result, err := h.handleManageAutomation(ctx, client, map[string]any{"action": "delete", "automation_id": "test"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	if len(calls) != 0 {
		t.Errorf("delete must not call any service (no full automation.reload), got %v", calls)
	}
}

// TestManageAutomation_Update_SendsNoReload verifies that update issues no reload: Home Assistant
// reloads the automation after the write on its own, and the handler only polls automation/config.
func TestManageAutomation_Update_SendsNoReload(t *testing.T) {
	t.Parallel()

	t.Run("config goes live without a warning", func(t *testing.T) {
		t.Parallel()
		text := runAutomationSave(t, postSaveAutomationClient(t, plainAutomationJSON, true, "on"), updateAliasArgs)
		assertSaveNote(t, text, false, false)
	})

	t.Run("for: triggers keep only the for: warning", func(t *testing.T) {
		t.Parallel()
		text := runAutomationSave(t, postSaveAutomationClient(t, forAutomationJSON, true, "on"), updateAliasArgs)
		assertSaveNote(t, text, true, false)
	})

	t.Run("no-op update calls no service", func(t *testing.T) {
		t.Parallel()
		noOp := map[string]any{"action": "update", "automation_id": "test_automation", "alias": "Test Automation"}
		text := runAutomationSave(t, postSaveAutomationClient(t, plainAutomationJSON, true, "on"), noOp)
		if !strings.Contains(text, "no changes") {
			t.Errorf("expected 'no changes', got: %s", text)
		}
	})
}

// TestManageAutomation_Patch_SendsNoReload is the patch counterpart of
// TestManageAutomation_Update_SendsNoReload.
func TestManageAutomation_Patch_SendsNoReload(t *testing.T) {
	t.Parallel()

	t.Run("config goes live without a warning", func(t *testing.T) {
		t.Parallel()
		text := runAutomationSave(t, postSaveAutomationClient(t, plainAutomationJSON, true, "on"), patchModeArgs)
		assertSaveNote(t, text, false, false)
	})

	t.Run("for: triggers keep only the for: warning", func(t *testing.T) {
		t.Parallel()
		text := runAutomationSave(t, postSaveAutomationClient(t, forAutomationJSON, true, "on"), patchModeArgs)
		assertSaveNote(t, text, true, false)
	})

	t.Run("no-op patch calls no service", func(t *testing.T) {
		t.Parallel()
		noOp := map[string]any{
			"action":        "patch",
			"automation_id": "test_automation",
			"operations":    []any{map[string]any{"op": "replace", "path": "/mode", "value": "single"}},
		}
		text := runAutomationSave(t, postSaveAutomationClient(t, plainAutomationJSON, true, "on"), noOp)
		if !strings.Contains(text, "no changes") {
			t.Errorf("expected 'no changes', got: %s", text)
		}
	})
}

// TestManageAutomation_Update_ConfigNotLive_PendingWarning verifies the pending warning when the
// running config still is the old one at the end of the poll. The mock decodes the same Home
// Assistant JSON on every read, so this also pins that an unchanged config never reads as live.
func TestManageAutomation_Update_ConfigNotLive_PendingWarning(t *testing.T) {
	t.Parallel()

	t.Run("without for: triggers", func(t *testing.T) {
		t.Parallel()
		text := runAutomationSave(t, postSaveAutomationClient(t, plainAutomationJSON, false, "on"), updateAliasArgs)
		assertSaveNote(t, text, false, true)
	})

	t.Run("with for: triggers", func(t *testing.T) {
		t.Parallel()
		text := runAutomationSave(t, postSaveAutomationClient(t, forAutomationJSON, false, "on"), updateAliasArgs)
		assertSaveNote(t, text, true, true)
	})
}

// TestManageAutomation_Patch_ConfigNotLive_PendingWarning is the patch counterpart of
// TestManageAutomation_Update_ConfigNotLive_PendingWarning.
func TestManageAutomation_Patch_ConfigNotLive_PendingWarning(t *testing.T) {
	t.Parallel()

	text := runAutomationSave(t, postSaveAutomationClient(t, forAutomationJSON, false, "on"), patchModeArgs)
	assertSaveNote(t, text, true, true)
}

// TestManageAutomation_Update_UnavailableAfterSave_Warns verifies that a saved config Home
// Assistant could not load (entity unavailable) is a success with the load-failed warning.
func TestManageAutomation_Update_UnavailableAfterSave_Warns(t *testing.T) {
	t.Parallel()

	for name, args := range map[string]map[string]any{"update": updateAliasArgs, "patch": patchModeArgs} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			text := runAutomationSave(t, postSaveAutomationClient(t, forAutomationJSON, true, "unavailable"), args)
			if !strings.Contains(text, automationLoadFailedWarning) {
				t.Errorf("expected load-failed warning, got: %s", text)
			}
			if strings.Contains(text, automationReloadPendingWarning) {
				t.Errorf("a config that went live is not pending: %s", text)
			}
		})
	}
}

// TestManageAutomation_Create_SendsNoReload verifies that create issues no reload and only waits
// for the entity Home Assistant creates on its own after the write (listed with the written id).
func TestManageAutomation_Create_SendsNoReload(t *testing.T) {
	t.Parallel()

	createArgs := map[string]any{
		"action":            "create",
		"alias":             "Morning Routine",
		"trigger":           []any{map[string]any{"trigger": "time", "at": "07:00"}},
		"automation_action": []any{map[string]any{"action": "light.turn_on"}},
	}
	newClient := func(t *testing.T, appears bool) *UniversalMockClient {
		t.Helper()
		client := &UniversalMockClient{}
		client.CreateAutomationFn = func(context.Context, homeassistant.AutomationConfig) error { return nil }
		client.CallServiceFn = func(_ context.Context, domain, service string, _ map[string]any) ([]homeassistant.Entity, error) {
			t.Errorf("create must not call any service, got %s.%s", domain, service)
			return nil, nil
		}
		client.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
			if !appears {
				return []homeassistant.Automation{}, nil
			}
			return []homeassistant.Automation{{EntityID: "automation.morning_routine", ConfigID: "morning_routine"}}, nil
		}
		return client
	}

	t.Run("entity appears without a warning", func(t *testing.T) {
		t.Parallel()
		text := runAutomationSave(t, newClient(t, true), createArgs)
		if strings.Contains(text, "warning") {
			t.Errorf("expected no warning, got: %s", text)
		}
	})

	t.Run("entity not yet visible warns that Home Assistant has not loaded it", func(t *testing.T) {
		t.Parallel()
		text := runAutomationSave(t, newClient(t, false), createArgs)
		if !strings.Contains(text, "Home Assistant has not loaded it yet") {
			t.Errorf("expected not-loaded warning, got: %s", text)
		}
		if strings.Contains(text, "reload") {
			t.Errorf("the warning must not mention a reload ha-mcp no longer issues: %s", text)
		}
	})
}

// losslessOrderAutomationJSON is an automation as Home Assistant's automation/config returns it,
// with a for: trigger and its variables in an order that breaks rendering ("desired" before the
// "heizzeit" it references). It uses only keys ha-mcp's encoding writes back unchanged (plural
// list keys, no empty values), so a reorder-only save posts a body equal to it as a dict.
const losslessOrderAutomationJSON = `{"id":"test_automation","alias":"Test Automation","mode":"single",` +
	`"variables":{"desired":"{{ heizzeit * 2 }}","heizzeit":"{{ 5 }}"},` +
	`"triggers":[{"trigger":"state","entity_id":"binary_sensor.door","to":"on","for":"00:05:00"}],` +
	`"actions":[{"action":"light.turn_on"}]}`

// brokenOrderAutomationJSON is losslessOrderAutomationJSON as an automation stored before the
// plural list keys: ha-mcp's encoding renames "trigger"/"action" to "triggers"/"actions", so any
// save of it differs from the running raw config as a dict and Home Assistant reloads it.
const brokenOrderAutomationJSON = `{"id":"test_automation","alias":"Test Automation","mode":"single",` +
	`"variables":{"desired":"{{ heizzeit * 2 }}","heizzeit":"{{ 5 }}"},` +
	`"trigger":[{"platform":"state","entity_id":"binary_sensor.door","to":"on","for":"00:05:00"}],` +
	`"action":[{"service":"light.turn_on"}]}`

// TestManageAutomation_OrderOnlySave_NeedsRestart verifies that a write whose body equals the
// running raw config as a dict skips the post-save poll and says a restart is needed: Home
// Assistant compares the saved config with the running one as dicts (key order ignored), so
// neither its post-save reload nor automation.reload replaces the running automation. Without the
// skip the poll would wait for the whole call budget and then report a reload that never comes.
// No reload happens, so there is no for: timer warning.
func TestManageAutomation_OrderOnlySave_NeedsRestart(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		raw  string
	}{
		{
			name: "patch reorders variables",
			raw: `{"action":"patch","automation_id":"test_automation","operations":[` +
				`{"op":"replace","path":"/variables","value":{"heizzeit":"{{ 5 }}","desired":"{{ heizzeit * 2 }}"}}]}`,
		},
		{
			name: "patch moves a top-level key",
			raw: `{"action":"patch","automation_id":"test_automation","operations":[` +
				`{"op":"remove","path":"/mode"},{"op":"add","path":"/mode","value":"single"}]}`,
		},
		{
			name: "update reorders variables",
			raw: `{"action":"update","automation_id":"test_automation",` +
				`"variables":{"heizzeit":"{{ 5 }}","desired":"{{ heizzeit * 2 }}"}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := postSaveAutomationClient(t, losslessOrderAutomationJSON, false, "on")
			written, readsAfterWrite := false, 0
			getAutomation, updateAutomation := client.GetAutomationFn, client.UpdateAutomationFn
			client.GetAutomationFn = func(ctx context.Context, id string) (*homeassistant.Automation, error) {
				if written {
					readsAfterWrite++
				}
				return getAutomation(ctx, id)
			}
			client.UpdateAutomationFn = func(ctx context.Context, id string, cfg homeassistant.AutomationConfig) error {
				written = true
				return updateAutomation(ctx, id, cfg)
			}

			// A deadline makes the post-save poll use the call budget (here 8 s), as in production.
			ctx, cancel := context.WithTimeout(fastAutomationCtx(), 10*time.Second)
			defer cancel()
			ctx, args := ctxWithRawArgs(t, ctx, tt.raw)
			start := time.Now()
			result, err := (&AutomationHandlers{}).handleManageAutomation(ctx, client, args)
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
			if !strings.Contains(text, automationOrderOnlyWarning) {
				t.Errorf("expected the order-only warning, got: %s", text)
			}
			for _, unwanted := range []string{automationReloadPendingWarning, automationForTimerReloadWarning, automationLoadFailedWarning} {
				if strings.Contains(text, unwanted) {
					t.Errorf("unexpected warning %q in: %s", unwanted, text)
				}
			}
			if readsAfterWrite != 0 {
				t.Errorf("post-save poll ran (%d automation/config reads after the write), want none", readsAfterWrite)
			}
			if elapsed > 2*time.Second {
				t.Errorf("call took %v; a reorder-only save must not wait for a reload that never comes", elapsed)
			}
		})
	}
}

// lossyOrderAutomationJSON is a UI-created automation as automation/config returns it, with keys
// ha-mcp's encoding drops (description "", conditions []): a reorder-only save posts a body that
// differs from it as a dict, so Home Assistant reloads the automation.
const lossyOrderAutomationJSON = `{"id":"test_automation","alias":"Test Automation","description":"",` +
	`"triggers":[{"trigger":"state","entity_id":"binary_sensor.door","to":"on","for":"00:05:00"}],` +
	`"conditions":[],"actions":[{"action":"light.turn_on"}],"mode":"single",` +
	`"variables":{"desired":"{{ heizzeit * 2 }}","heizzeit":"{{ 5 }}"}}`

// TestManageAutomation_LossyReorderSave_PollsReload verifies that a reorder-only change is not
// reported as order-only when the posted body differs from the running raw config as a dict
// (singular list keys renamed, empty description/conditions dropped): Home Assistant reloads the
// automation then, so the handler must poll and keep the for: timer warning. The same holds when
// the raw config is unknown (a config built in code).
func TestManageAutomation_LossyReorderSave_PollsReload(t *testing.T) {
	t.Parallel()

	const (
		updateRaw = `{"action":"update","automation_id":"test_automation",` +
			`"variables":{"heizzeit":"{{ 5 }}","desired":"{{ heizzeit * 2 }}"}}`
		patchRaw = `{"action":"patch","automation_id":"test_automation","operations":[` +
			`{"op":"replace","path":"/variables","value":{"heizzeit":"{{ 5 }}","desired":"{{ heizzeit * 2 }}"}}]}`
	)
	builtInCode := &homeassistant.AutomationConfig{
		ID:        "test_automation",
		Alias:     "Test Automation",
		Mode:      "single",
		Triggers:  []any{map[string]any{"trigger": "state", "entity_id": "binary_sensor.door", "to": "on", "for": "00:05:00"}},
		Actions:   []any{map[string]any{"action": "light.turn_on"}},
		Variables: map[string]any{"desired": "{{ heizzeit * 2 }}", "heizzeit": "{{ 5 }}"},
	}
	tests := []struct {
		name    string
		fixture string
		code    *homeassistant.AutomationConfig // running config built in code (no raw JSON) when set
		raw     string
	}{
		{"update, singular list keys", brokenOrderAutomationJSON, nil, updateRaw},
		{"patch, singular list keys", brokenOrderAutomationJSON, nil, patchRaw},
		{"update, empty description and conditions", lossyOrderAutomationJSON, nil, updateRaw},
		{"patch, empty description and conditions", lossyOrderAutomationJSON, nil, patchRaw},
		{"update, raw config unknown", losslessOrderAutomationJSON, builtInCode, updateRaw},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := postSaveAutomationClient(t, tt.fixture, true, "on")
			written, readsAfterWrite := false, 0
			getAutomation, updateAutomation := client.GetAutomationFn, client.UpdateAutomationFn
			client.GetAutomationFn = func(ctx context.Context, id string) (*homeassistant.Automation, error) {
				if written {
					readsAfterWrite++
				} else if tt.code != nil {
					cfg := *tt.code
					return &homeassistant.Automation{EntityID: "automation.test_automation", Config: &cfg}, nil
				}
				return getAutomation(ctx, id)
			}
			client.UpdateAutomationFn = func(ctx context.Context, id string, cfg homeassistant.AutomationConfig) error {
				written = true
				return updateAutomation(ctx, id, cfg)
			}

			ctx, cancel := context.WithTimeout(fastAutomationCtx(), 10*time.Second)
			defer cancel()
			ctx, args := ctxWithRawArgs(t, ctx, tt.raw)
			result, err := (&AutomationHandlers{}).handleManageAutomation(ctx, client, args)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			text := result.Content[0].Text
			if result.IsError {
				t.Fatalf("expected success, got error: %s", text)
			}
			if !written {
				t.Fatalf("the change must be written: %s", text)
			}
			if strings.Contains(text, automationOrderOnlyWarning) {
				t.Errorf("Home Assistant reloads this save; it must not be reported as order-only: %s", text)
			}
			if !strings.Contains(text, automationForTimerReloadWarning) {
				t.Errorf("expected the for: timer warning (the reload resets the timer), got: %s", text)
			}
			if strings.Contains(text, automationReloadPendingWarning) {
				t.Errorf("the new config went live; it is not pending: %s", text)
			}
			if readsAfterWrite == 0 {
				t.Errorf("post-save poll did not run")
			}
		})
	}
}

// TestManageAutomation_Create_FindsEntityByConfigID verifies that create finds the new entity by
// the config id it wrote, not by the alias-derived guess: Home Assistant's slugify turns ':' into
// '_' (automation.wake_up_06_30) while generateAutomationID drops it (wake_up_0630), so a wait on
// the guess runs until the call budget and reports a wrong entity_id.
func TestManageAutomation_Create_FindsEntityByConfigID(t *testing.T) {
	t.Parallel()

	var writtenID string
	lists := 0
	client := &UniversalMockClient{}
	client.CreateAutomationFn = func(_ context.Context, cfg homeassistant.AutomationConfig) error {
		writtenID = cfg.ID
		return nil
	}
	client.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
		lists++
		other := homeassistant.Automation{EntityID: "automation.other", ConfigID: "other"}
		if lists == 1 {
			return []homeassistant.Automation{other}, nil
		}
		return []homeassistant.Automation{other, {EntityID: "automation.wake_up_06_30", ConfigID: writtenID}}, nil
	}
	client.GetStateFn = func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
		if entityID == "automation.wake_up_06_30" {
			return &homeassistant.Entity{EntityID: entityID, State: "on"}, nil
		}
		return nil, fmt.Errorf("%w: %s", homeassistant.ErrEntityNotFound, entityID)
	}
	client.CallServiceFn = func(_ context.Context, domain, service string, _ map[string]any) ([]homeassistant.Entity, error) {
		t.Errorf("create must not call any service, got %s.%s", domain, service)
		return nil, nil
	}

	// A deadline makes the post-write wait use the call budget (here 8 s), as in production.
	ctx, cancel := context.WithTimeout(fastAutomationCtx(), 10*time.Second)
	defer cancel()
	args := map[string]any{
		"action":            "create",
		"alias":             "Wake up 06:30",
		"trigger":           []any{map[string]any{"trigger": "time", "at": "06:30"}},
		"automation_action": []any{map[string]any{"action": "light.turn_on"}},
	}
	start := time.Now()
	result, err := (&AutomationHandlers{}).handleManageAutomation(ctx, client, args)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	text := result.Content[0].Text
	if result.IsError {
		t.Fatalf("expected success, got error: %s", text)
	}
	if want := "entity_id: automation.wake_up_06_30, config_id: " + writtenID; !strings.Contains(text, want) {
		t.Errorf("expected %q in: %s", want, text)
	}
	if strings.Contains(text, "warning") {
		t.Errorf("expected no warning, got: %s", text)
	}
	if lists < 2 {
		t.Errorf("ListAutomations called %d times, want the poll to retry until the entry appears", lists)
	}
	if elapsed > 2*time.Second {
		t.Errorf("create took %v; it must return once the entity is listed, not wait for the budget", elapsed)
	}
}
