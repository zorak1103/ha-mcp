package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// Stored entries of the blueprint automation bp1 (see expandedMotionAutomation for its running,
// expanded config). bpStoredOverrideEntry also holds overrides of the blueprint's content.
const (
	bpStoredEntry = `{"id":"bp1","alias":"Motion light","use_blueprint":{"path":"homeassistant/motion_light.yaml","input":{"motion_entity":"binary_sensor.hall","no_motion_wait":120}}}`

	bpStoredOverrideEntry = `{"id":"bp1","alias":"Motion light","use_blueprint":{"path":"homeassistant/motion_light.yaml","input":{"motion_entity":"binary_sensor.hall","no_motion_wait":120}},"variables":{"zeta":1,"alpha":"x"},"max_exceeded":"silent"}`
)

// bpRecorder records the stored-entry reads and the writes of a blueprint automation mock.
type bpRecorder struct {
	mu         sync.Mutex
	entryCalls int
	writes     []string
	writeIDs   []string
}

func (r *bpRecorder) reads() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.entryCalls
}

func (r *bpRecorder) written() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.writes...)
}

// newStoredEntryClient serves running as the automation listed under config id configID (bp1
// when empty) and answers the stored-entry read with entry/found/err.
func newStoredEntryClient(t *testing.T, running func() (*homeassistant.Automation, error), configID string,
	entry string, found bool, readErr error,
) (*UniversalMockClient, *bpRecorder) {
	t.Helper()
	rec := &bpRecorder{}
	client := &UniversalMockClient{
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			return []homeassistant.Automation{{EntityID: "automation.motion_light", ConfigID: configID}}, nil
		},
		GetAutomationFn: func(context.Context, string) (*homeassistant.Automation, error) { return running() },
		GetConfigFileEntryFn: func(_ context.Context, domain, id string) (json.RawMessage, bool, error) {
			rec.mu.Lock()
			defer rec.mu.Unlock()
			rec.entryCalls++
			if domain != "automation" || id != configID {
				t.Errorf("GetConfigFileEntry(%q, %q), want (automation, %q)", domain, id, configID)
			}
			if readErr != nil {
				return nil, false, readErr
			}
			return json.RawMessage(entry), found, nil
		},
		UpdateAutomationFn: func(_ context.Context, id string, cfg homeassistant.AutomationConfig) error {
			enc, err := json.Marshal(cfg)
			if err != nil {
				t.Errorf("encoding the written config: %v", err)
			}
			rec.mu.Lock()
			defer rec.mu.Unlock()
			rec.writes = append(rec.writes, string(enc))
			rec.writeIDs = append(rec.writeIDs, id)
			return nil
		},
	}
	return client, rec
}

// newBlueprintAutomationClient serves the expanded blueprint automation bp1 with stored entry entry.
func newBlueprintAutomationClient(t *testing.T, entry string) (*UniversalMockClient, *bpRecorder) {
	t.Helper()
	return newStoredEntryClient(t, expandedMotionAutomation, "bp1", entry, true, nil)
}

// runAutomationCall runs args and returns the result text and whether it is an error result.
func runAutomationCall(t *testing.T, client homeassistant.Client, args map[string]any) (string, bool) {
	t.Helper()
	result, err := (&AutomationHandlers{}).handleManageAutomation(fastAutomationCtx(), client, args)
	if err != nil {
		t.Fatalf("handleManageAutomation() error = %v", err)
	}
	return resultText(t, result), result.IsError
}

// assertOneRead fails unless the stored entry was read exactly once.
func assertOneRead(t *testing.T, rec *bpRecorder) {
	t.Helper()
	if got := rec.reads(); got != 1 {
		t.Errorf("stored-entry reads = %d, want 1", got)
	}
}

// assertSingleWrite fails unless exactly one write of want (exact bytes) to bp1 happened.
func assertSingleWrite(t *testing.T, rec *bpRecorder, want string) {
	t.Helper()
	writes := rec.written()
	if len(writes) != 1 {
		t.Fatalf("writes = %d (%v), want 1", len(writes), writes)
	}
	if writes[0] != want {
		t.Errorf("written config\n got: %s\nwant: %s", writes[0], want)
	}
	if rec.writeIDs[0] != "bp1" {
		t.Errorf("written under %q, want bp1", rec.writeIDs[0])
	}
}

// assertNoBlueprintWrite fails when anything was written.
func assertNoBlueprintWrite(t *testing.T, rec *bpRecorder) {
	t.Helper()
	if writes := rec.written(); len(writes) != 0 {
		t.Errorf("UpdateAutomation must not be called, got %v", writes)
	}
}

func bpUpdate(extra map[string]any) map[string]any {
	args := map[string]any{"action": "update", "automation_id": "bp1"}
	for k, v := range extra {
		args[k] = v
	}
	return args
}

func bpPatch(dryRun bool, ops ...map[string]any) map[string]any {
	list := make([]any, len(ops))
	for i, op := range ops {
		list[i] = op
	}
	args := map[string]any{"action": "patch", "automation_id": "bp1", "operations": list}
	if dryRun {
		args["dry_run"] = true
	}
	return args
}

func TestAutomationBlueprintUpdate_AliasKeepsReference(t *testing.T) {
	t.Parallel()
	client, rec := newBlueprintAutomationClient(t, bpStoredEntry)

	text, isErr := runAutomationCall(t, client, bpUpdate(map[string]any{"alias": "Hall light"}))
	if isErr {
		t.Fatalf("unexpected error result: %s", text)
	}
	assertOneRead(t, rec)
	assertSingleWrite(t, rec, `{"id":"bp1","alias":"Hall light","use_blueprint":{"path":"homeassistant/motion_light.yaml","input":{"motion_entity":"binary_sensor.hall","no_motion_wait":120}}}`)
	assertContainsAll(t, text, []string{"Automation 'bp1' updated successfully", "(blueprint reference kept: homeassistant/motion_light.yaml)"})
}

func TestAutomationBlueprintUpdate_RefusesContentArgs(t *testing.T) {
	t.Parallel()
	client, rec := newBlueprintAutomationClient(t, bpStoredEntry)

	text, isErr := runAutomationCall(t, client, bpUpdate(map[string]any{
		"alias":     "Hall light",
		"trigger":   []any{map[string]any{"trigger": "state", "entity_id": "binary_sensor.x"}},
		"variables": map[string]any{"a": 1.0},
	}))
	if !isErr {
		t.Fatalf("expected a refusal, got: %s", text)
	}
	assertOneRead(t, rec)
	assertNoBlueprintWrite(t, rec)
	assertContainsAll(t, text, []string{"homeassistant/motion_light.yaml", "trigger, variables", "nothing was written", "/use_blueprint/input/<name>"})
}

func TestAutomationBlueprintUpdate_KeepsExistingOverride(t *testing.T) {
	t.Parallel()
	client, rec := newBlueprintAutomationClient(t, bpStoredOverrideEntry)

	text, isErr := runAutomationCall(t, client, bpUpdate(map[string]any{"alias": "Hall light"}))
	if isErr {
		t.Fatalf("unexpected error result: %s", text)
	}
	assertOneRead(t, rec)
	assertSingleWrite(t, rec, strings.Replace(bpStoredOverrideEntry, `"Motion light"`, `"Hall light"`, 1))
}

func TestAutomationBlueprintUpdate_NoOp(t *testing.T) {
	t.Parallel()
	client, rec := newBlueprintAutomationClient(t, bpStoredEntry)

	text, isErr := runAutomationCall(t, client, bpUpdate(map[string]any{"alias": "Motion light"}))
	if isErr {
		t.Fatalf("unexpected error result: %s", text)
	}
	assertOneRead(t, rec)
	assertNoBlueprintWrite(t, rec)
	if !strings.Contains(text, "no changes detected") {
		t.Errorf("expected the no-op message, got: %s", text)
	}
}

func TestAutomationBlueprintPatch_InputChange(t *testing.T) {
	t.Parallel()
	client, rec := newBlueprintAutomationClient(t, bpStoredEntry)

	text, isErr := runAutomationCall(t, client, bpPatch(false,
		map[string]any{"op": "replace", "path": "/use_blueprint/input/no_motion_wait", "value": 90.0}))
	if isErr {
		t.Fatalf("unexpected error result: %s", text)
	}
	assertOneRead(t, rec)
	assertSingleWrite(t, rec, `{"id":"bp1","alias":"Motion light","use_blueprint":{"path":"homeassistant/motion_light.yaml","input":{"motion_entity":"binary_sensor.hall","no_motion_wait":90}}}`)
	assertContainsAll(t, text, []string{"patched successfully (1 operations applied)", "(blueprint reference kept: homeassistant/motion_light.yaml)"})
}

func TestAutomationBlueprintPatch_RefusesDroppingReference(t *testing.T) {
	t.Parallel()
	for name, op := range map[string]map[string]any{
		"remove":       {"op": "remove", "path": "/use_blueprint"},
		"replace null": {"op": "replace", "path": "/use_blueprint", "value": nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client, rec := newBlueprintAutomationClient(t, bpStoredEntry)
			text, isErr := runAutomationCall(t, client, bpPatch(false, op))
			if !isErr {
				t.Fatalf("expected a refusal, got: %s", text)
			}
			assertOneRead(t, rec)
			assertNoBlueprintWrite(t, rec)
			assertContainsAll(t, text, []string{"use_blueprint", "homeassistant/motion_light.yaml", "nothing was written"})
		})
	}
}

func TestAutomationBlueprintPatch_RefusesAddingTriggers(t *testing.T) {
	t.Parallel()
	client, rec := newBlueprintAutomationClient(t, bpStoredEntry)

	text, isErr := runAutomationCall(t, client, bpPatch(false, map[string]any{
		"op": "add", "path": "/triggers", "value": []any{map[string]any{"trigger": "state", "entity_id": "binary_sensor.x"}},
	}))
	if !isErr {
		t.Fatalf("expected a refusal, got: %s", text)
	}
	assertOneRead(t, rec)
	assertNoBlueprintWrite(t, rec)
	assertContainsAll(t, text, []string{"triggers", "homeassistant/motion_light.yaml", "nothing was written"})
}

func TestAutomationBlueprintPatch_KeepsExistingOverride(t *testing.T) {
	t.Parallel()
	client, rec := newBlueprintAutomationClient(t, bpStoredOverrideEntry)

	text, isErr := runAutomationCall(t, client, bpPatch(false,
		map[string]any{"op": "replace", "path": "/use_blueprint/input/no_motion_wait", "value": 90.0}))
	if isErr {
		t.Fatalf("unexpected error result: %s", text)
	}
	assertOneRead(t, rec)
	assertSingleWrite(t, rec, strings.Replace(bpStoredOverrideEntry, `"no_motion_wait":120`, `"no_motion_wait":90`, 1))
}

func TestAutomationBlueprintPatch_DryRunReportsRefusal(t *testing.T) {
	t.Parallel()
	client, rec := newBlueprintAutomationClient(t, bpStoredEntry)

	text, isErr := runAutomationCall(t, client, bpPatch(true, map[string]any{"op": "remove", "path": "/use_blueprint"}))
	if isErr {
		t.Fatalf("a dry run must preview, got an error: %s", text)
	}
	assertOneRead(t, rec)
	assertNoBlueprintWrite(t, rec)
	assertContainsAll(t, text, []string{"NOT saved", "remove /use_blueprint", "a real run would be refused", "use_blueprint"})
}

func TestAutomationBlueprintPatch_DryRunPreviewsStoredEntry(t *testing.T) {
	t.Parallel()
	client, rec := newBlueprintAutomationClient(t, bpStoredEntry)

	text, isErr := runAutomationCall(t, client, bpPatch(true,
		map[string]any{"op": "replace", "path": "/use_blueprint/input/no_motion_wait", "value": 90.0}))
	if isErr {
		t.Fatalf("unexpected error result: %s", text)
	}
	assertOneRead(t, rec)
	assertNoBlueprintWrite(t, rec)
	assertContainsAll(t, text, []string{"NOT saved", "before: 120", "after:  90"})
	if strings.Contains(text, "refused") {
		t.Errorf("an allowed change must not report a refusal: %s", text)
	}
}

func TestAutomationBlueprintPatch_ExpandedPathHint(t *testing.T) {
	t.Parallel()
	client, rec := newBlueprintAutomationClient(t, bpStoredEntry)

	text, isErr := runAutomationCall(t, client, bpPatch(false,
		map[string]any{"op": "replace", "path": "/triggers/0/to", "value": "off"}))
	if !isErr {
		t.Fatalf("expected a patch error, got: %s", text)
	}
	assertOneRead(t, rec)
	assertNoBlueprintWrite(t, rec)
	assertContainsAll(t, text, []string{"error applying patch", blueprintPatchPathHint})
}

// plainRunningAutomation is a plain (non-blueprint) automation as automation/config returns it.
func plainRunningAutomation() (*homeassistant.Automation, error) {
	var cfg homeassistant.AutomationConfig
	if err := json.Unmarshal([]byte(plainAutomationJSON), &cfg); err != nil {
		return nil, err
	}
	return &homeassistant.Automation{EntityID: "automation.motion_light", Config: &cfg}, nil
}

func TestAutomationUpdate_StoredReadError_Refuses(t *testing.T) {
	t.Parallel()
	client, rec := newStoredEntryClient(t, plainRunningAutomation, "test_automation", "", false, errors.New("rest status 500"))

	text, isErr := runAutomationCall(t, client, map[string]any{"action": "update", "automation_id": "test_automation", "alias": "Updated"})
	if !isErr {
		t.Fatalf("expected a refusal, got: %s", text)
	}
	assertOneRead(t, rec)
	assertNoBlueprintWrite(t, rec)
	assertContainsAll(t, text, []string{"could not read the stored automation config", "rest status 500", "nothing was written"})
}

func TestAutomationPatch_StoredReadError_Refuses(t *testing.T) {
	t.Parallel()
	client, rec := newStoredEntryClient(t, plainRunningAutomation, "test_automation", "", false, errors.New("rest status 500"))

	text, isErr := runAutomationCall(t, client, map[string]any{
		"action": "patch", "automation_id": "test_automation",
		"operations": []any{map[string]any{"op": "replace", "path": "/mode", "value": "queued"}},
	})
	if !isErr {
		t.Fatalf("expected a refusal, got: %s", text)
	}
	assertOneRead(t, rec)
	assertNoBlueprintWrite(t, rec)
	assertContainsAll(t, text, []string{"could not read the stored automation config", "rest status 500", "nothing was written"})
}

func TestAutomationPatch_DryRun_StoredReadError_StillPreviews(t *testing.T) {
	t.Parallel()
	client, rec := newStoredEntryClient(t, plainRunningAutomation, "test_automation", "", false, errors.New("rest status 500"))

	text, isErr := runAutomationCall(t, client, map[string]any{
		"action": "patch", "automation_id": "test_automation", "dry_run": true,
		"operations": []any{map[string]any{"op": "replace", "path": "/mode", "value": "queued"}},
	})
	if isErr {
		t.Fatalf("a dry run must still preview, got: %s", text)
	}
	assertOneRead(t, rec)
	assertNoBlueprintWrite(t, rec)
	assertContainsAll(t, text, []string{"Dry-run result", "replace /mode"})
}

func TestAutomationPatch_DryRun_NoConfigID_NoStoredRead(t *testing.T) {
	t.Parallel()
	running := func() (*homeassistant.Automation, error) {
		cfg := homeassistant.AutomationConfig{Alias: "YAML", Mode: "single", Triggers: []any{map[string]any{"trigger": "time", "at": "07:00"}}}
		return &homeassistant.Automation{EntityID: "automation.motion_light", Config: &cfg}, nil
	}
	client, rec := newStoredEntryClient(t, running, "", "", false, nil)

	text, isErr := runAutomationCall(t, client, map[string]any{
		"action": "patch", "automation_id": "automation.motion_light", "dry_run": true,
		"operations": []any{map[string]any{"op": "replace", "path": "/mode", "value": "queued"}},
	})
	if isErr {
		t.Fatalf("a dry run without a config id must still preview, got: %s", text)
	}
	if got := rec.reads(); got != 0 {
		t.Errorf("stored-entry reads = %d, want 0 (no config id to read)", got)
	}
	assertContainsAll(t, text, []string{"Dry-run result", "replace /mode"})
}

func TestAutomationBlueprintContentArgs_ActionOnlyAsList(t *testing.T) {
	t.Parallel()
	if got := automationBlueprintContentArgs(map[string]any{"action": "update", "alias": "x"}); len(got) != 0 {
		t.Errorf("the tool's action argument must not count as content: %v", got)
	}
	got := automationBlueprintContentArgs(map[string]any{"action": []any{map[string]any{"delay": 1.0}}, "condition": []any{}})
	if strings.Join(got, ",") != "condition,action" {
		t.Errorf("automationBlueprintContentArgs() = %v, want [condition action]", got)
	}
}

// TestAutomationBlueprintUpdate_RunningConfigChanges_NoPendingWarning pins the post-save note of a
// blueprint write: the poll compares against the running (expanded) config, so once HA's reload
// replaces it the result carries no warning, even though the written stored entry never equals it.
func TestAutomationBlueprintUpdate_RunningConfigChanges_NoPendingWarning(t *testing.T) {
	t.Parallel()
	var saved atomic.Bool
	running := func() (*homeassistant.Automation, error) {
		auto, err := expandedMotionAutomation()
		if err == nil && saved.Load() {
			auto.Config.Alias = "Hall light"
		}
		return auto, err
	}
	client, rec := newStoredEntryClient(t, running, "bp1", bpStoredEntry, true, nil)
	write := client.UpdateAutomationFn
	client.UpdateAutomationFn = func(ctx context.Context, id string, cfg homeassistant.AutomationConfig) error {
		defer saved.Store(true)
		return write(ctx, id, cfg)
	}

	text, isErr := runAutomationCall(t, client, bpUpdate(map[string]any{"alias": "Hall light"}))
	if isErr {
		t.Fatalf("unexpected error result: %s", text)
	}
	assertOneRead(t, rec)
	if len(rec.written()) != 1 {
		t.Fatalf("writes = %v, want 1", rec.written())
	}
	assertContainsAll(t, text, []string{"Automation 'bp1' updated successfully", "(blueprint reference kept: homeassistant/motion_light.yaml)"})
	if strings.Contains(text, "warning") {
		t.Errorf("a live running config must not produce a warning, got: %s", text)
	}
}
