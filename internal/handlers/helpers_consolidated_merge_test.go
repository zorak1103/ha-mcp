package handlers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// =============================================================================
// manage_helper - Update Partial-Merge Tests
//
// wsClientImpl.UpdateHelper sends the caller's config.Config as a full
// replacement to HA's <platform>/update WS command, so updating a WebSocket
// helper's "name" alone would otherwise silently reset every other field
// (e.g. an input_number's min/max) to empty. These tests verify
// mergeCurrentHelperState fills in the caller's omitted fields from the
// entity's current state/config before the update payload is built.
// =============================================================================

// TestManageHelper_Update_PartialInputNumber verifies that updating an
// input_number with only "name" preserves its current min/max/step by
// merging them in from GetState before building the update config.
func TestManageHelper_Update_PartialInputNumber(t *testing.T) {
	t.Parallel()

	entityID := "input_number.test_number"
	var capturedConfig homeassistant.HelperConfig
	client := &UniversalMockClient{}
	client.GetHelperConfigFn = func(_ context.Context, _, _ string) (map[string]any, error) {
		return map[string]any{"min": 10.0, "max": 100.0, "step": 1.0}, nil
	}
	client.UpdateHelperFn = func(_ context.Context, _ string, cfg homeassistant.HelperConfig) error {
		capturedConfig = cfg
		return nil
	}

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{
		Timeout:      50 * time.Millisecond,
		PollInterval: 5 * time.Millisecond,
	})

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(ctx, client, map[string]any{
		"action":    "update",
		"entity_id": entityID,
		"name":      "New Name",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected error result: %s", result.Content[0].Text)
	}

	if got, ok := capturedConfig.Config["min"].(float64); !ok || got != 10.0 {
		t.Errorf("Config[\"min\"] = %v, want 10.0 (should be preserved from current state)", capturedConfig.Config["min"])
	}
	if got, ok := capturedConfig.Config["max"].(float64); !ok || got != 100.0 {
		t.Errorf("Config[\"max\"] = %v, want 100.0 (should be preserved from current state)", capturedConfig.Config["max"])
	}
}

// TestManageHelper_Update_PartialInputSelect verifies the same merge
// behavior for a slice-valued field (options).
func TestManageHelper_Update_PartialInputSelect(t *testing.T) {
	t.Parallel()

	entityID := "input_select.mode"
	var capturedConfig homeassistant.HelperConfig
	client := &UniversalMockClient{}
	client.GetHelperConfigFn = func(_ context.Context, _, _ string) (map[string]any, error) {
		return map[string]any{"options": []any{"a", "b", "c"}}, nil
	}
	client.UpdateHelperFn = func(_ context.Context, _ string, cfg homeassistant.HelperConfig) error {
		capturedConfig = cfg
		return nil
	}

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{
		Timeout:      50 * time.Millisecond,
		PollInterval: 5 * time.Millisecond,
	})

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(ctx, client, map[string]any{
		"action":    "update",
		"entity_id": entityID,
		"name":      "New Name",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected error result: %s", result.Content[0].Text)
	}

	options, ok := capturedConfig.Config["options"].([]string)
	if !ok {
		t.Fatalf("Config[\"options\"] missing or wrong type; got: %v", capturedConfig.Config["options"])
	}
	want := []string{"a", "b", "c"}
	if len(options) != len(want) {
		t.Fatalf("Config[\"options\"] = %v, want %v", options, want)
	}
	for i, v := range want {
		if options[i] != v {
			t.Errorf("Config[\"options\"][%d] = %q, want %q", i, options[i], v)
		}
	}
}

// TestManageHelper_Update_PartialSchedule verifies the merge for the
// schedule helper type.
// TestManageHelper_Update_PartialSchedule verifies that updating a schedule
// while omitting both "name" and every day but the one being changed
// preserves the existing day blocks AND the current name - regression test
// for the W1 gap where the schedule branch of mergeCurrentHelperState never
// populated currentName, so an update omitting "name" deleted it from the
// payload and HA's schedule/update (which requires "name") rejected the
// call outright.
func TestManageHelper_Update_PartialSchedule(t *testing.T) {
	t.Parallel()

	entityID := "schedule.work_hours"
	var capturedConfig homeassistant.HelperConfig
	client := &UniversalMockClient{}
	client.GetHelperConfigFn = func(_ context.Context, _, _ string) (map[string]any, error) {
		return map[string]any{
			"name": "Work Hours",
			"monday": []any{
				map[string]any{"from": "08:00:00", "to": "09:00:00"},
			},
		}, nil
	}
	client.UpdateHelperFn = func(_ context.Context, _ string, cfg homeassistant.HelperConfig) error {
		capturedConfig = cfg
		return nil
	}

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{
		Timeout:      50 * time.Millisecond,
		PollInterval: 5 * time.Millisecond,
	})

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(ctx, client, map[string]any{
		"action":    "update",
		"entity_id": entityID,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected error result: %s", result.Content[0].Text)
	}

	if capturedConfig.Config["name"] != "Work Hours" {
		t.Errorf("Config[\"name\"] = %v, want the current name to survive an update that omits it", capturedConfig.Config["name"])
	}

	monday, ok := capturedConfig.Config["monday"].([]any)
	if !ok || len(monday) != 1 {
		t.Fatalf("Config[\"monday\"] = %v, want the day-block from GetHelperConfig to survive", capturedConfig.Config["monday"])
	}
	block, ok := monday[0].(map[string]any)
	if !ok || block["from"] != "08:00:00" || block["to"] != "09:00:00" {
		t.Errorf("Config[\"monday\"][0] = %v, want {from: 08:00:00, to: 09:00:00}", monday[0])
	}
}

// TestManageHelper_Update_ExplicitNullDoesNotOverwriteMergedValue guards
// against a caller-supplied JSON null defeating the partial-update merge: this API has
// no "clear this field" spelling, so a stray {"tuesday": null} must not
// overwrite the day block mergeCurrentHelperState already recovered from the
// entity's current stored config. Before this fix, mergeCurrentHelperState's
// final maps.Copy(merged, args) copied args unconditionally, so an explicit
// null in args always won over the merged value - and since a nil value then
// fails buildScheduleConfig's args[day].([]any) type assertion, the field
// silently vanished from the outgoing payload and HA's schedule/update reset
// that day to its default ([]).
func TestManageHelper_Update_ExplicitNullDoesNotOverwriteMergedValue(t *testing.T) {
	t.Parallel()

	entityID := "schedule.work_hours"
	tuesdayBlock := []any{map[string]any{"from": "10:00:00", "to": "11:00:00"}}
	var capturedConfig homeassistant.HelperConfig
	client := &UniversalMockClient{}
	client.GetHelperConfigFn = func(_ context.Context, _, _ string) (map[string]any, error) {
		return map[string]any{"name": "Work Hours", "tuesday": tuesdayBlock}, nil
	}
	client.UpdateHelperFn = func(_ context.Context, _ string, cfg homeassistant.HelperConfig) error {
		capturedConfig = cfg
		return nil
	}

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{
		Timeout:      50 * time.Millisecond,
		PollInterval: 5 * time.Millisecond,
	})

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(ctx, client, map[string]any{
		"action":    "update",
		"entity_id": entityID,
		"tuesday":   nil,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected error result: %s", result.Content[0].Text)
	}

	tuesday, ok := capturedConfig.Config["tuesday"].([]any)
	if !ok || len(tuesday) != 1 {
		t.Fatalf("Config[\"tuesday\"] = %v, want the merged day-block to survive an explicit null in args", capturedConfig.Config["tuesday"])
	}
}

// TestManageHelper_Update_PreservesName verifies that when the caller omits
// "name", the merge falls back to the entity's current friendly_name instead
// of stripping the name field from the update payload.
func TestManageHelper_Update_PreservesName(t *testing.T) {
	t.Parallel()

	entityID := "input_number.test_number"
	var capturedConfig homeassistant.HelperConfig
	client := &UniversalMockClient{}
	client.GetHelperConfigFn = func(_ context.Context, _, _ string) (map[string]any, error) {
		return map[string]any{"name": "Old Display Name"}, nil
	}
	client.UpdateHelperFn = func(_ context.Context, _ string, cfg homeassistant.HelperConfig) error {
		capturedConfig = cfg
		return nil
	}

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{
		Timeout:      50 * time.Millisecond,
		PollInterval: 5 * time.Millisecond,
	})

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(ctx, client, map[string]any{
		"action":    "update",
		"entity_id": entityID,
		"min":       10.0,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected error result: %s", result.Content[0].Text)
	}

	if got, ok := capturedConfig.Config["name"].(string); !ok || got != "Old Display Name" {
		t.Errorf("Config[\"name\"] = %v, want \"Old Display Name\" (should fall back to current friendly_name)", capturedConfig.Config["name"])
	}
}

// TestManageHelper_Update_StateFetchFails_DegradesGracefully verifies that a
// failed current-state fetch degrades to args-only behavior (today's
// behavior) rather than failing the update.
// TestManageHelper_Update_StateFetchFails_ReturnsError verifies that a failed
// current-state fetch fails the update instead of silently proceeding with a
// partial config. WS "<platform>/update" commands replace the entire config,
// so writing a partial payload on a degraded read would reset every omitted
// field to its schema default (the same failure mode the partial-update merge
// exists to prevent, reintroduced on the error path). UpdateHelper must never be called in this case.
func TestManageHelper_Update_StateFetchFails_ReturnsError(t *testing.T) {
	t.Parallel()

	entityID := "input_number.test_number"
	updateHelperCalled := false
	client := &UniversalMockClient{}
	client.GetHelperConfigFn = func(_ context.Context, _, _ string) (map[string]any, error) {
		return nil, errors.New("boom")
	}
	client.UpdateHelperFn = func(_ context.Context, _ string, _ homeassistant.HelperConfig) error {
		updateHelperCalled = true
		return nil
	}

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{
		Timeout:      50 * time.Millisecond,
		PollInterval: 5 * time.Millisecond,
	})

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(ctx, client, map[string]any{
		"action":    "update",
		"entity_id": entityID,
		"min":       10.0,
		"max":       100.0,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsError {
		t.Fatal("expected update to fail when the current-state fetch fails, got success")
	}
	if updateHelperCalled {
		t.Error("UpdateHelper must not be called when the current-state fetch fails")
	}
}

// TestManageHelper_Update_NotFoundInStorage_HintsYAMLDefined verifies that
// when GetHelperConfig fails specifically because the entity isn't in the
// platform's storage list (the exact error wsClientImpl.GetHelperConfig
// returns for an entity that exists only via YAML configuration), the
// resulting error names YAML-definition as the likely cause instead of the
// generic "verify the entity exists" - a YAML-defined input_number does
// exist, so that generic phrasing would send the caller looking in the
// wrong place.
func TestManageHelper_Update_NotFoundInStorage_HintsYAMLDefinedOrRenamed(t *testing.T) {
	t.Parallel()

	entityID := "input_number.yaml_defined"
	client := &UniversalMockClient{}
	client.GetHelperConfigFn = func(_ context.Context, _, _ string) (map[string]any, error) {
		return nil, fmt.Errorf("input_number not found: %s: %w", entityID, homeassistant.ErrHelperNotFoundInStorage)
	}

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{
		Timeout:      50 * time.Millisecond,
		PollInterval: 5 * time.Millisecond,
	})

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(ctx, client, map[string]any{
		"action":    "update",
		"entity_id": entityID,
		"min":       10.0,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsError {
		t.Fatal("expected update to fail when the entity isn't in the storage list, got success")
	}
	if !strings.Contains(result.Content[0].Text, "configuration.yaml") {
		t.Errorf("error message = %q, want it to mention configuration.yaml as one likely cause", result.Content[0].Text)
	}
	if !strings.Contains(result.Content[0].Text, "renamed") {
		t.Errorf("error message = %q, want it to mention a post-creation rename as the other likely cause", result.Content[0].Text)
	}
}

// TestManageHelper_Update_ScheduleConfigFetchFails_DoesNotWipe is the
// regression guard for the most severe form of the merge-fetch-failure bug:
// a schedule's weekday fields (vol.Optional(day, default=[])) are erased if
// an update payload omits them. If GetHelperConfig fails and the merge
// proceeded anyway, an update passing only "name" would silently wipe every
// weekday's schedule. UpdateHelper must never be called in this case.
func TestManageHelper_Update_ScheduleConfigFetchFails_DoesNotWipe(t *testing.T) {
	t.Parallel()

	entityID := "schedule.work_hours"
	updateHelperCalled := false
	client := &UniversalMockClient{}
	client.GetHelperConfigFn = func(_ context.Context, _, _ string) (map[string]any, error) {
		return nil, errors.New("boom")
	}
	client.UpdateHelperFn = func(_ context.Context, _ string, _ homeassistant.HelperConfig) error {
		updateHelperCalled = true
		return nil
	}

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{
		Timeout:      50 * time.Millisecond,
		PollInterval: 5 * time.Millisecond,
	})

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(ctx, client, map[string]any{
		"action":    "update",
		"entity_id": entityID,
		"name":      "New",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsError {
		t.Fatal("expected update to fail when GetHelperConfig fails, got success")
	}
	if updateHelperCalled {
		t.Error("UpdateHelper must not be called when GetHelperConfig fails - it would wipe every weekday's schedule")
	}
}

// TestManageHelper_Update_GroupNotMerged is a regression guard for the
// branch-label bug: "group" is a key in helperTypes (so the naive `if ok`
// check would treat it as a WebSocket helper), but group is actually a
// Config Entry Flow platform (homeassistant.RequiresConfigEntryFlow("group")
// == true) and must NOT go through mergeCurrentHelperState. If it did, a
// GetState-sourced "entities" value would leak into the update config even
// though the caller never supplied "entities".
func TestManageHelper_Update_GroupNotMerged(t *testing.T) {
	t.Parallel()

	entityID := "group.lights"
	var capturedConfig homeassistant.HelperConfig
	client := &UniversalMockClient{}
	client.GetStateFn = func(_ context.Context, _ string) (*homeassistant.Entity, error) {
		return &homeassistant.Entity{
			EntityID:   entityID,
			Attributes: map[string]any{"entities": []any{"light.leaked_from_merge"}},
		}, nil
	}
	client.UpdateHelperFn = func(_ context.Context, _ string, cfg homeassistant.HelperConfig) error {
		capturedConfig = cfg
		return nil
	}

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{
		Timeout:      50 * time.Millisecond,
		PollInterval: 5 * time.Millisecond,
	})

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(ctx, client, map[string]any{
		"action":    "update",
		"entity_id": entityID,
		"name":      "New Group Name",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected error result: %s", result.Content[0].Text)
	}

	if entities, present := capturedConfig.Config["entities"]; present {
		t.Errorf("group update must not go through mergeCurrentHelperState (it's a Config Entry platform) - entities leaked into config: %v", entities)
	}
}

// realHelperStorageConfig models the stored-config keys real Home Assistant
// returns from a WebSocket helper platform's "<platform>/list" command (what
// mergeCurrentHelperState now reads via GetHelperConfig, for every genuine WS
// helper type - not just schedule, which is why this fixture no longer
// special-cases it) - verified against each component's STORAGE_FIELDS
// vol.Schema in Home Assistant core
// (homeassistant/components/<platform>/__init__.py). Unlike entity state
// attributes (GetState), which are a runtime, sometimes-conditional
// projection of config, "<platform>/list" echoes back the raw stored
// config verbatim: every field the helper was created or updated with is
// present, whether or not the entity's current state happens to surface it.
// "icon" is added by the caller for every type (STORAGE_FIELDS declares it
// uniformly as vol.Optional(CONF_ICON) with no default, so it is only
// present when actually set - the caller sets it to model that case).
//
// This fixture models "the helper was created with every optional field
// explicitly set" - the case that matters for merge recoverability, since a
// field genuinely never configured has nothing to preserve.
//
// This is deliberately the true STORAGE_FIELDS set for each platform, NOT a
// copy of updatableFieldNames() - a fixture that mirrored updatableFieldNames
// could never disagree with it, making
// TestMergeCurrentHelperState_OnlyAdvertisesRecoverableFields a tautology
// instead of a genuine regression guard. Both directions are checked against
// this one independent model: every updatableFieldNames() entry must appear
// here (a field advertised as updatable that real HA never stores would be
// silently unrecoverable), and every key here must appear in
// updatableFieldNames() or perTypeUpdateExcludedFields (a real stored field
// missing from updatableFieldNames() is exactly how counter's "restore" went
// unnoticed - HA stores and returns it, but it was absent from counter's
// optionalFields, so mergeCurrentHelperState silently dropped it on every
// update).
func realHelperStorageConfig(typeName string) map[string]any {
	switch typeName {
	case "input_boolean":
		return map[string]any{"initial": true}
	case "input_button":
		// input_button has no "initial" STORAGE_FIELD - a momentary press has
		// no value to restore, only icon (added by the caller below).
		return map[string]any{}
	case "input_number":
		return map[string]any{
			"initial": 5.0, "min": 0.0, "max": 100.0,
			"step": 1.0, "mode": "slider", "unit_of_measurement": "%",
		}
	case "input_text":
		return map[string]any{
			"min": 0.0, "max": 100.0, "mode": "text", "pattern": "^[a-z]+$", "initial": "hello",
		}
	case "input_select":
		return map[string]any{"options": []any{"a", "b"}, "initial": "a"}
	case "input_datetime":
		return map[string]any{"has_date": true, "has_time": true, "initial": "2024-01-01"}
	case "counter":
		return map[string]any{
			"initial": 0.0, "step": 1.0, "minimum": 0.0, "maximum": 100.0, "restore": true,
		}
	case "timer":
		return map[string]any{"duration": "0:05:00", "restore": true}
	case "schedule":
		block := []any{map[string]any{"from": "08:00:00", "to": "09:00:00"}}
		return map[string]any{
			"monday": block, "tuesday": block, "wednesday": block, "thursday": block,
			"friday": block, "saturday": block, "sunday": block,
		}
	default:
		return map[string]any{}
	}
}

// TestMergeCurrentHelperState_OnlyAdvertisesRecoverableFields is the mirror
// of TestUpdatableFields_AreActuallyReadByUpdatePath: that test proves every
// updatableFieldNames() entry is READ by the update builder given the field;
// this test proves every entry can actually be RECOVERED by
// mergeCurrentHelperState from what real Home Assistant's "<platform>/list"
// stored config exposes, given a helper that was created with every optional
// field explicitly set. Without this, updatableFieldNames() can advertise a
// field the merge can never fill in.
//
// The reverse direction also matters and is checked here too: every key
// realHelperStorageConfig models for a type must be reachable via either
// updatableFieldNames() or perTypeUpdateExcludedFields - otherwise a field
// real Home Assistant stores and returns (and would happily preserve across
// an update) is invisible to helperTypes entirely, so mergeCurrentHelperState
// filters it out and every update to that helper silently resets it to HA's
// default. This is precisely how counter's "restore" field went unnoticed:
// storage config always returns it, but it was absent from
// counter.optionalFields, so no assertion in either direction previously
// caught the gap.
func TestMergeCurrentHelperState_OnlyAdvertisesRecoverableFields(t *testing.T) {
	t.Parallel()

	for name, meta := range helperTypes {
		if homeassistant.RequiresConfigEntryFlow(meta.platform) {
			continue // not reached via mergeCurrentHelperState - see buildKnownTypeUpdateConfig
		}

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			entityID := meta.entityPrefix + ".test_entity"
			client := &UniversalMockClient{}
			config := realHelperStorageConfig(name)
			config["icon"] = "mdi:test"
			config["name"] = "Current Name"
			client.GetHelperConfigFn = func(context.Context, string, string) (map[string]any, error) {
				return config, nil
			}

			merged, _, err := mergeCurrentHelperState(context.Background(), client, entityID, name, meta, map[string]any{})
			if err != nil {
				t.Fatalf("mergeCurrentHelperState returned err: %v", err)
			}

			for _, field := range updatableFieldNames(name) {
				if _, present := merged[field]; !present {
					t.Errorf("field %q is advertised as updatable for %q but real Home Assistant's stored config does not expose it, so an omitted value can never be recovered - add it to perTypeUpdateExcludedFields", field, name)
				}
			}

			updatable := make(map[string]bool, len(updatableFieldNames(name)))
			for _, field := range updatableFieldNames(name) {
				updatable[field] = true
			}
			for field := range realHelperStorageConfig(name) {
				if updatable[field] || perTypeUpdateExcludedFields[name][field] {
					continue
				}
				t.Errorf("field %q is a real stored-config field for %q (per realHelperStorageConfig) but is not in updatableFieldNames() or perTypeUpdateExcludedFields - "+
					"it will be silently dropped by mergeCurrentHelperState and reset to Home Assistant's default on every update; add it to optionalFields (or requiredFields) for this type", field, name)
			}
		})
	}
}

// TestMergeCurrentHelperState_TimerRestoreFalseSurvivesMerge guards a
// specific way the merge could silently regress: timer's "restore" field
// has an explicit default in Home Assistant's STORAGE_FIELDS
// (vol.Optional(CONF_RESTORE, default=DEFAULT_RESTORE)), so "<platform>/list"
// always returns it - including the common case where it's false. The merge
// filters on `v != nil`, not `v != false`/`v != ""`/etc., specifically so a
// zero-value config field still round-trips; this test pins that down for
// the boolean case, where "reset to zero value" and "field absent" are easy
// to conflate.
func TestMergeCurrentHelperState_TimerRestoreFalseSurvivesMerge(t *testing.T) {
	t.Parallel()

	entityID := "timer.test_entity"
	client := &UniversalMockClient{
		GetHelperConfigFn: func(context.Context, string, string) (map[string]any, error) {
			return map[string]any{"duration": "0:05:00", "restore": false, "icon": "mdi:test"}, nil
		},
	}

	merged, _, err := mergeCurrentHelperState(context.Background(), client, entityID, "timer", helperTypes["timer"], map[string]any{})
	if err != nil {
		t.Fatalf("mergeCurrentHelperState returned err: %v", err)
	}

	if restore, present := merged["restore"]; !present || restore != false {
		t.Errorf(`merged["restore"] = %v (present=%v), want false (present=true) to survive the merge`, restore, present)
	}
	if merged["duration"] != "0:05:00" {
		t.Errorf(`merged["duration"] = %v, want "0:05:00"`, merged["duration"])
	}
}

// TestMergeCurrentHelperState_CounterRestoreFalseSurvivesMerge is counter's
// analog of TestMergeCurrentHelperState_TimerRestoreFalseSurvivesMerge:
// counter's STORAGE_FIELDS also declares
// vol.Optional(CONF_RESTORE, default=DEFAULT_RESTORE), so a counter created
// with restore=false must keep it on an update that doesn't mention restore
// at all, rather than having it silently reset to the default.
func TestMergeCurrentHelperState_CounterRestoreFalseSurvivesMerge(t *testing.T) {
	t.Parallel()

	entityID := "counter.test_entity"
	client := &UniversalMockClient{
		GetHelperConfigFn: func(context.Context, string, string) (map[string]any, error) {
			return map[string]any{"step": 1.0, "restore": false, "icon": "mdi:test"}, nil
		},
	}

	merged, _, err := mergeCurrentHelperState(context.Background(), client, entityID, "counter", helperTypes["counter"], map[string]any{"step": 2.0})
	if err != nil {
		t.Fatalf("mergeCurrentHelperState returned err: %v", err)
	}

	if restore, present := merged["restore"]; !present || restore != false {
		t.Errorf(`merged["restore"] = %v (present=%v), want false (present=true) to survive the merge`, restore, present)
	}
}

// TestMergeCurrentHelperState_CallerCannotBypassPerTypeExclusion guards
// against perTypeUpdateExcludedFields only blocking a value from being
// silently re-added from stored config, while leaving the door open for the
// caller to push the same field through by naming it directly in args. That
// would defeat the exclusion table's entire purpose the moment a real
// WS-helper type gets an entry - not exploitable via "filter" today (it's a
// Config Entry Flow type routed around this function entirely), so a
// synthetic exclusion is added here to exercise the general mechanism
// itself. Deliberately not t.Parallel(): it mutates the package-level
// perTypeUpdateExcludedFields map and restores it before returning, and
// Go's testing package only runs parallel siblings after every serial
// top-level test (this one included) has finished.
func TestMergeCurrentHelperState_CallerCannotBypassPerTypeExclusion(t *testing.T) {
	original, hadEntry := perTypeUpdateExcludedFields["counter"]
	perTypeUpdateExcludedFields["counter"] = map[string]bool{"step": true}
	t.Cleanup(func() {
		if hadEntry {
			perTypeUpdateExcludedFields["counter"] = original
		} else {
			delete(perTypeUpdateExcludedFields, "counter")
		}
	})

	entityID := "counter.test_entity"
	client := &UniversalMockClient{
		GetHelperConfigFn: func(context.Context, string, string) (map[string]any, error) {
			return map[string]any{"step": 1.0, "icon": "mdi:test"}, nil
		},
	}

	merged, _, err := mergeCurrentHelperState(context.Background(), client, entityID, "counter", helperTypes["counter"],
		map[string]any{"step": 5.0})
	if err != nil {
		t.Fatalf("mergeCurrentHelperState returned err: %v", err)
	}

	if v, present := merged["step"]; present {
		t.Errorf(`merged["step"] = %v, want absent - a caller supplying an update-excluded field directly must not bypass the exclusion`, v)
	}
}

// TestMergeCurrentHelperState_EmptyStringArgDoesNotOverridePreservedField
// guards against the merge loop treating a caller-sent empty string as a
// real overriding value. argReader's own contract (helpers_arg_reader.go)
// declares empty string a universal "leave unset" spelling, same as an
// absent key or an explicit null - so a client following that contract to
// mean "don't touch unit_of_measurement" must not have it silently cleared
// just because the merge loop's override check only excluded nil.
func TestMergeCurrentHelperState_EmptyStringArgDoesNotOverridePreservedField(t *testing.T) {
	t.Parallel()

	entityID := "input_number.test_entity"
	client := &UniversalMockClient{
		GetHelperConfigFn: func(context.Context, string, string) (map[string]any, error) {
			return map[string]any{"min": 0.0, "max": 100.0, "unit_of_measurement": "%", "icon": "mdi:test"}, nil
		},
	}

	merged, _, err := mergeCurrentHelperState(context.Background(), client, entityID, "input_number", helperTypes["input_number"],
		map[string]any{"min": 0.0, "max": 100.0, "unit_of_measurement": ""})
	if err != nil {
		t.Fatalf("mergeCurrentHelperState returned err: %v", err)
	}

	if got := merged["unit_of_measurement"]; got != "%" {
		t.Errorf(`merged["unit_of_measurement"] = %q, want "%%" (empty-string arg must not override the preserved value)`, got)
	}
}

// TestManageHelper_Update_CounterPreservesRestore is the end-to-end
// regression test for the counter.restore data-loss bug found in review:
// updating a counter without mentioning "restore" must not reset it to
// Home Assistant's default (true) for a counter that was configured with
// restore=false.
func TestManageHelper_Update_CounterPreservesRestore(t *testing.T) {
	t.Parallel()

	entityID := "counter.test_entity"
	var capturedConfig homeassistant.HelperConfig
	client := &UniversalMockClient{}
	client.GetHelperConfigFn = func(_ context.Context, _, _ string) (map[string]any, error) {
		return map[string]any{"name": "Test Counter", "step": 1.0, "restore": false}, nil
	}
	client.UpdateHelperFn = func(_ context.Context, _ string, cfg homeassistant.HelperConfig) error {
		capturedConfig = cfg
		return nil
	}

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{
		Timeout:      50 * time.Millisecond,
		PollInterval: 5 * time.Millisecond,
	})

	h := NewConsolidatedHelperHandlers()
	result, err := h.handleManageHelper(ctx, client, map[string]any{
		"action":    "update",
		"entity_id": entityID,
		"step":      2.0,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected error result: %s", result.Content[0].Text)
	}

	if restore, ok := capturedConfig.Config["restore"].(bool); !ok || restore != false {
		t.Errorf("Config[\"restore\"] = %v (ok=%v), want false - update must not reset restore to HA's default", capturedConfig.Config["restore"], ok)
	}
}
