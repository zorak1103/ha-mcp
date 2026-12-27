package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// Stored entry of the blueprint script notify_me. HA expands it into a running config with a
// sequence (see expandedNotifyScript); the stored entry has no sequence of its own.
const (
	bpScriptPath = "homeassistant/notify.yaml"

	bpScriptStoredEntry = `{"alias":"Notify me","use_blueprint":{"path":"homeassistant/notify.yaml","input":{"message":"hi","device":"d1"}}}`
)

// expandedNotifyScript is the blueprint script as Home Assistant returns it when the blueprint
// expanded: a sequence, no use_blueprint.
func expandedNotifyScript() (*homeassistant.Script, error) {
	var cfg homeassistant.ScriptConfig
	raw := `{"alias":"Notify me","sequence":[{"action":"notify.send_message","data":{"message":"hi"}}]}`
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, err
	}
	return &homeassistant.Script{EntityID: "script.notify_me", Config: &cfg}, nil
}

// unexpandedNotifyScript is the same script when Home Assistant could not expand the blueprint
// (bad inputs): the running config has no sequence.
func unexpandedNotifyScript() (*homeassistant.Script, error) {
	return &homeassistant.Script{EntityID: "script.notify_me", Config: &homeassistant.ScriptConfig{Alias: "Notify me"}}, nil
}

// newStoredScriptClient serves running as the script notify_me and answers the stored-entry read
// with entry/found/err; it records the reads and writes in the returned bpRecorder.
func newStoredScriptClient(t *testing.T, running func() (*homeassistant.Script, error),
	entry string, found bool, readErr error,
) (*UniversalMockClient, *bpRecorder) {
	t.Helper()
	rec := &bpRecorder{}
	client := &UniversalMockClient{
		GetScriptFn: func(context.Context, string) (*homeassistant.Script, error) { return running() },
		GetConfigFileEntryFn: func(_ context.Context, domain, id string) (json.RawMessage, bool, error) {
			rec.mu.Lock()
			defer rec.mu.Unlock()
			rec.entryCalls++
			if domain != "script" || id != "notify_me" {
				t.Errorf("GetConfigFileEntry(%q, %q), want (script, notify_me)", domain, id)
			}
			if readErr != nil {
				return nil, false, readErr
			}
			return json.RawMessage(entry), found, nil
		},
		UpdateScriptFn: func(_ context.Context, id string, cfg homeassistant.ScriptConfig) error {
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

// runScriptCall runs args and returns the result text and whether it is an error result.
func runScriptCall(t *testing.T, client homeassistant.Client, args map[string]any) (string, bool) {
	t.Helper()
	result, err := (&ScriptHandlers{}).handleManageScript(fastAutomationCtx(), client, args)
	if err != nil {
		t.Fatalf("handleManageScript() error = %v", err)
	}
	return resultText(t, result), result.IsError
}

// assertSingleScriptWrite fails unless exactly one write of want (exact bytes) to notify_me happened.
func assertSingleScriptWrite(t *testing.T, rec *bpRecorder, want string) {
	t.Helper()
	writes := rec.written()
	if len(writes) != 1 {
		t.Fatalf("writes = %d (%v), want 1", len(writes), writes)
	}
	if writes[0] != want {
		t.Errorf("written config\n got: %s\nwant: %s", writes[0], want)
	}
	if rec.writeIDs[0] != "notify_me" {
		t.Errorf("written under %q, want notify_me", rec.writeIDs[0])
	}
}

func bpScriptUpdate(extra map[string]any) map[string]any {
	args := map[string]any{"action": "update", "script_id": "notify_me"}
	for k, v := range extra {
		args[k] = v
	}
	return args
}

func bpScriptPatch(dryRun bool, ops ...map[string]any) map[string]any {
	list := make([]any, len(ops))
	for i, op := range ops {
		list[i] = op
	}
	args := map[string]any{"action": "patch", "script_id": "notify_me", "operations": list}
	if dryRun {
		args["dry_run"] = true
	}
	return args
}

func TestScriptBlueprintUpdate_AliasKeepsReference(t *testing.T) {
	t.Parallel()
	client, rec := newStoredScriptClient(t, expandedNotifyScript, bpScriptStoredEntry, true, nil)

	text, isErr := runScriptCall(t, client, bpScriptUpdate(map[string]any{"alias": "Notify you"}))
	if isErr {
		t.Fatalf("unexpected error result: %s", text)
	}
	assertOneRead(t, rec)
	assertSingleScriptWrite(t, rec, `{"alias":"Notify you","use_blueprint":{"path":"homeassistant/notify.yaml","input":{"message":"hi","device":"d1"}}}`)
	assertContainsAll(t, text, []string{"Script 'notify_me' updated successfully", "(blueprint reference kept: " + bpScriptPath + ")"})
}

func TestScriptBlueprintUpdate_IconAllowed(t *testing.T) {
	t.Parallel()
	client, rec := newStoredScriptClient(t, expandedNotifyScript, bpScriptStoredEntry, true, nil)

	text, isErr := runScriptCall(t, client, bpScriptUpdate(map[string]any{"icon": "mdi:bell"}))
	if isErr {
		t.Fatalf("unexpected error result: %s", text)
	}
	assertOneRead(t, rec)
	assertSingleScriptWrite(t, rec, `{"alias":"Notify me","use_blueprint":{"path":"homeassistant/notify.yaml","input":{"message":"hi","device":"d1"}},"icon":"mdi:bell"}`)
}

func TestScriptBlueprintUpdate_RefusesSequenceAndFields(t *testing.T) {
	t.Parallel()
	client, rec := newStoredScriptClient(t, expandedNotifyScript, bpScriptStoredEntry, true, nil)

	text, isErr := runScriptCall(t, client, bpScriptUpdate(map[string]any{
		"alias":    "Notify you",
		"sequence": []any{map[string]any{"delay": "00:00:01"}},
		"fields":   map[string]any{"a": map[string]any{"name": "A"}},
	}))
	if !isErr {
		t.Fatalf("expected a refusal, got: %s", text)
	}
	assertOneRead(t, rec)
	assertNoBlueprintWrite(t, rec)
	assertContainsAll(t, text, []string{bpScriptPath, "sequence, fields", "nothing was written", "/use_blueprint/input/<name>"})
}

// TestScriptBlueprintUpdate_NotExpandedEntry pins that a blueprint script Home Assistant could
// not expand (no running sequence) is still updatable: the blueprint branch runs before the
// "missing sequence" check, which is how a user repairs bad inputs.
func TestScriptBlueprintUpdate_NotExpandedEntry(t *testing.T) {
	t.Parallel()
	client, rec := newStoredScriptClient(t, unexpandedNotifyScript, bpScriptStoredEntry, true, nil)

	text, isErr := runScriptCall(t, client, bpScriptUpdate(map[string]any{"alias": "Notify you"}))
	if isErr {
		t.Fatalf("unexpected error result: %s", text)
	}
	assertOneRead(t, rec)
	assertSingleScriptWrite(t, rec, `{"alias":"Notify you","use_blueprint":{"path":"homeassistant/notify.yaml","input":{"message":"hi","device":"d1"}}}`)
}

func TestScriptBlueprintUpdate_NoOp(t *testing.T) {
	t.Parallel()
	client, rec := newStoredScriptClient(t, expandedNotifyScript, bpScriptStoredEntry, true, nil)

	text, isErr := runScriptCall(t, client, bpScriptUpdate(map[string]any{"alias": "Notify me"}))
	if isErr {
		t.Fatalf("unexpected error result: %s", text)
	}
	assertOneRead(t, rec)
	assertNoBlueprintWrite(t, rec)
	if !strings.Contains(text, "no changes detected") {
		t.Errorf("expected the no-op message, got: %s", text)
	}
}

func TestScriptBlueprintUpdate_KeepsExistingOverride(t *testing.T) {
	t.Parallel()
	const stored = `{"alias":"Notify me","use_blueprint":{"path":"homeassistant/notify.yaml","input":{"message":"hi"}},"variables":{"zeta":1,"alpha":"x"},"max_exceeded":"silent"}`
	client, rec := newStoredScriptClient(t, expandedNotifyScript, stored, true, nil)

	text, isErr := runScriptCall(t, client, bpScriptUpdate(map[string]any{"alias": "Notify you"}))
	if isErr {
		t.Fatalf("unexpected error result: %s", text)
	}
	assertOneRead(t, rec)
	assertSingleScriptWrite(t, rec, strings.Replace(stored, `"Notify me"`, `"Notify you"`, 1))
}

func TestScriptBlueprintPatch_InputChange(t *testing.T) {
	t.Parallel()
	client, rec := newStoredScriptClient(t, expandedNotifyScript, bpScriptStoredEntry, true, nil)

	text, isErr := runScriptCall(t, client, bpScriptPatch(false,
		map[string]any{"op": "replace", "path": "/use_blueprint/input/message", "value": "bye"}))
	if isErr {
		t.Fatalf("unexpected error result: %s", text)
	}
	assertOneRead(t, rec)
	assertSingleScriptWrite(t, rec, `{"alias":"Notify me","use_blueprint":{"path":"homeassistant/notify.yaml","input":{"message":"bye","device":"d1"}}}`)
	assertContainsAll(t, text, []string{"patched successfully (1 operations applied)", "(blueprint reference kept: " + bpScriptPath + ")"})
}

func TestScriptBlueprintPatch_NotExpandedEntry(t *testing.T) {
	t.Parallel()
	client, rec := newStoredScriptClient(t, unexpandedNotifyScript, bpScriptStoredEntry, true, nil)

	text, isErr := runScriptCall(t, client, bpScriptPatch(false,
		map[string]any{"op": "replace", "path": "/use_blueprint/input/message", "value": "bye"}))
	if isErr {
		t.Fatalf("unexpected error result: %s", text)
	}
	assertOneRead(t, rec)
	assertSingleScriptWrite(t, rec, `{"alias":"Notify me","use_blueprint":{"path":"homeassistant/notify.yaml","input":{"message":"bye","device":"d1"}}}`)
}

func TestScriptBlueprintPatch_RefusesDroppingReference(t *testing.T) {
	t.Parallel()
	for name, op := range map[string]map[string]any{
		"remove":       {"op": "remove", "path": "/use_blueprint"},
		"replace null": {"op": "replace", "path": "/use_blueprint", "value": nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client, rec := newStoredScriptClient(t, expandedNotifyScript, bpScriptStoredEntry, true, nil)
			text, isErr := runScriptCall(t, client, bpScriptPatch(false, op))
			if !isErr {
				t.Fatalf("expected a refusal, got: %s", text)
			}
			assertOneRead(t, rec)
			assertNoBlueprintWrite(t, rec)
			assertContainsAll(t, text, []string{"use_blueprint", bpScriptPath, "nothing was written"})
		})
	}
}

func TestScriptBlueprintPatch_RefusesAddingSequence(t *testing.T) {
	t.Parallel()
	client, rec := newStoredScriptClient(t, expandedNotifyScript, bpScriptStoredEntry, true, nil)

	text, isErr := runScriptCall(t, client, bpScriptPatch(false, map[string]any{
		"op": "add", "path": "/sequence", "value": []any{map[string]any{"delay": "00:00:01"}},
	}))
	if !isErr {
		t.Fatalf("expected a refusal, got: %s", text)
	}
	assertOneRead(t, rec)
	assertNoBlueprintWrite(t, rec)
	assertContainsAll(t, text, []string{"sequence", bpScriptPath, "nothing was written"})
}

func TestScriptBlueprintPatch_DryRunReportsRefusal(t *testing.T) {
	t.Parallel()
	client, rec := newStoredScriptClient(t, expandedNotifyScript, bpScriptStoredEntry, true, nil)

	text, isErr := runScriptCall(t, client, bpScriptPatch(true, map[string]any{"op": "remove", "path": "/use_blueprint"}))
	if isErr {
		t.Fatalf("a dry run must preview, got an error: %s", text)
	}
	assertOneRead(t, rec)
	assertNoBlueprintWrite(t, rec)
	assertContainsAll(t, text, []string{"NOT saved", "remove /use_blueprint", "a real run would be refused"})
}

func TestScriptBlueprintPatch_ExpandedPathHint(t *testing.T) {
	t.Parallel()
	client, rec := newStoredScriptClient(t, expandedNotifyScript, bpScriptStoredEntry, true, nil)

	text, isErr := runScriptCall(t, client, bpScriptPatch(false,
		map[string]any{"op": "replace", "path": "/sequence/0/action", "value": "notify.other"}))
	if !isErr {
		t.Fatalf("expected a patch error, got: %s", text)
	}
	assertOneRead(t, rec)
	assertNoBlueprintWrite(t, rec)
	assertContainsAll(t, text, []string{"error applying patch", blueprintPatchPathHint})
}

// TestScriptBlueprint_UndecodableStoredEntry pins that a stored blueprint entry whose keys have the
// wrong type is reported and never written back.
func TestScriptBlueprint_UndecodableStoredEntry(t *testing.T) {
	t.Parallel()
	const stored = `{"alias":5,"use_blueprint":{"path":"homeassistant/notify.yaml"}}`
	for name, args := range map[string]map[string]any{
		"update": bpScriptUpdate(map[string]any{"alias": "Notify you"}),
		"patch":  bpScriptPatch(false, map[string]any{"op": "replace", "path": "/alias", "value": "Notify you"}),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client, rec := newStoredScriptClient(t, expandedNotifyScript, stored, true, nil)
			text, isErr := runScriptCall(t, client, args)
			if !isErr {
				t.Fatalf("expected a decode error, got: %s", text)
			}
			assertOneRead(t, rec)
			assertNoBlueprintWrite(t, rec)
			assertContainsAll(t, text, []string{"error decoding the stored script config"})
		})
	}
}

func TestScriptBlueprintPatch_NoOp(t *testing.T) {
	t.Parallel()
	client, rec := newStoredScriptClient(t, expandedNotifyScript, bpScriptStoredEntry, true, nil)

	text, isErr := runScriptCall(t, client, bpScriptPatch(false,
		map[string]any{"op": "replace", "path": "/alias", "value": "Notify me"}))
	if isErr {
		t.Fatalf("unexpected error result: %s", text)
	}
	assertOneRead(t, rec)
	assertNoBlueprintWrite(t, rec)
	assertContainsAll(t, text, []string{"no changes detected"})
}

// TestScriptBlueprintPatch_WrongValueType patches a key the entry may change (max) to a value of
// the wrong type: the patch applies, but the result is no valid script config.
func TestScriptBlueprintPatch_WrongValueType(t *testing.T) {
	t.Parallel()
	client, rec := newStoredScriptClient(t, expandedNotifyScript, bpScriptStoredEntry, true, nil)

	text, isErr := runScriptCall(t, client, bpScriptPatch(false,
		map[string]any{"op": "add", "path": "/max", "value": "many"}))
	if !isErr {
		t.Fatalf("expected a parse error, got: %s", text)
	}
	assertOneRead(t, rec)
	assertNoBlueprintWrite(t, rec)
	assertContainsAll(t, text, []string{"error parsing patched config"})
}

func TestScriptBlueprint_SaveError(t *testing.T) {
	t.Parallel()
	for name, args := range map[string]map[string]any{
		"update": bpScriptUpdate(map[string]any{"alias": "Notify you"}),
		"patch":  bpScriptPatch(false, map[string]any{"op": "replace", "path": "/alias", "value": "Notify you"}),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client, rec := newStoredScriptClient(t, expandedNotifyScript, bpScriptStoredEntry, true, nil)
			client.UpdateScriptFn = func(context.Context, string, homeassistant.ScriptConfig) error {
				return errors.New("rest status 500")
			}
			text, isErr := runScriptCall(t, client, args)
			if !isErr {
				t.Fatalf("expected a save error, got: %s", text)
			}
			assertOneRead(t, rec)
			assertContainsAll(t, text, []string{"error saving blueprint script", "rest status 500"})
			if strings.Contains(text, "successfully") {
				t.Errorf("a failed save must not report success, got: %s", text)
			}
		})
	}
}

// plainRunningScript is a plain (non-blueprint) script as script/config returns it.
func plainRunningScript() (*homeassistant.Script, error) {
	var cfg homeassistant.ScriptConfig
	raw := `{"alias":"Notify me","mode":"single","sequence":[{"action":"notify.send_message"}]}`
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, err
	}
	return &homeassistant.Script{EntityID: "script.notify_me", Config: &cfg}, nil
}

func TestScriptUpdate_StoredReadError_Refuses(t *testing.T) {
	t.Parallel()
	client, rec := newStoredScriptClient(t, plainRunningScript, "", false, errors.New("rest status 500"))

	text, isErr := runScriptCall(t, client, bpScriptUpdate(map[string]any{"alias": "Updated"}))
	if !isErr {
		t.Fatalf("expected a refusal, got: %s", text)
	}
	assertOneRead(t, rec)
	assertNoBlueprintWrite(t, rec)
	assertContainsAll(t, text, []string{"could not read the stored script config", "rest status 500", "nothing was written"})
}

func TestScriptPatch_StoredReadError_Refuses(t *testing.T) {
	t.Parallel()
	client, rec := newStoredScriptClient(t, plainRunningScript, "", false, errors.New("rest status 500"))

	text, isErr := runScriptCall(t, client, bpScriptPatch(false, map[string]any{"op": "replace", "path": "/mode", "value": "queued"}))
	if !isErr {
		t.Fatalf("expected a refusal, got: %s", text)
	}
	assertOneRead(t, rec)
	assertNoBlueprintWrite(t, rec)
	assertContainsAll(t, text, []string{"could not read the stored script config", "rest status 500", "nothing was written"})
}

func TestScriptPatch_DryRun_StoredReadError_StillPreviews(t *testing.T) {
	t.Parallel()
	client, rec := newStoredScriptClient(t, plainRunningScript, "", false, errors.New("rest status 500"))

	text, isErr := runScriptCall(t, client, bpScriptPatch(true, map[string]any{"op": "replace", "path": "/mode", "value": "queued"}))
	if isErr {
		t.Fatalf("a dry run must still preview, got: %s", text)
	}
	assertOneRead(t, rec)
	assertNoBlueprintWrite(t, rec)
	assertContainsAll(t, text, []string{"Dry-run result", "replace /mode"})
}

func TestScriptBlueprintContentArgs(t *testing.T) {
	t.Parallel()
	got := presentArgs(scriptBlueprintRefusedArgs, map[string]any{"alias": "x", "fields": map[string]any{}, "sequence": []any{}})
	if strings.Join(got, ",") != "sequence,fields" {
		t.Errorf("refused script args = %v, want [sequence fields]", got)
	}
}

// TestScriptBlueprintUpdate_RunningConfigChanges_NoPendingWarning pins the post-save note of a
// blueprint write: the poll compares against the running (expanded) config, so once HA's reload
// replaces it the result carries no warning, even though the written stored entry never equals it.
func TestScriptBlueprintUpdate_RunningConfigChanges_NoPendingWarning(t *testing.T) {
	t.Parallel()
	var saved atomic.Bool
	running := func() (*homeassistant.Script, error) {
		script, err := expandedNotifyScript()
		if err == nil && saved.Load() {
			script.Config.Alias = "Notify you"
		}
		return script, err
	}
	client, rec := newStoredScriptClient(t, running, bpScriptStoredEntry, true, nil)
	write := client.UpdateScriptFn
	client.UpdateScriptFn = func(ctx context.Context, id string, cfg homeassistant.ScriptConfig) error {
		defer saved.Store(true)
		return write(ctx, id, cfg)
	}

	text, isErr := runScriptCall(t, client, bpScriptUpdate(map[string]any{"alias": "Notify you"}))
	if isErr {
		t.Fatalf("unexpected error result: %s", text)
	}
	assertOneRead(t, rec)
	if len(rec.written()) != 1 {
		t.Fatalf("writes = %v, want 1", rec.written())
	}
	assertContainsAll(t, text, []string{"Script 'notify_me' updated successfully", "(blueprint reference kept: " + bpScriptPath + ")"})
	if strings.Contains(text, "warning") {
		t.Errorf("a live running config must not produce a warning, got: %s", text)
	}
}
