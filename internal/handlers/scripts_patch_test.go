package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

func TestManageScript_Patch(t *testing.T) {
	t.Parallel()

	baseConfig := &homeassistant.ScriptConfig{
		Alias:    "Morning Routine",
		Mode:     "single",
		Sequence: []any{map[string]any{"action": "light.turn_on"}},
	}

	h := &ScriptHandlers{}

	tests := []handlerTestCase{
		{
			name: "patch - missing script_id",
			args: map[string]any{
				"action":     "patch",
				"operations": []any{map[string]any{"op": "replace", "path": "/mode", "value": "queued"}},
			},
			wantError:    true,
			wantContains: []string{"script_id is required"},
		},
		{
			name: "patch - missing operations",
			args: map[string]any{
				"action":    "patch",
				"script_id": "morning_routine",
			},
			wantError:    true,
			wantContains: []string{"operations is required"},
		},
		{
			name: "patch - success replace mode",
			args: map[string]any{
				"action":    "patch",
				"script_id": "morning_routine",
				"operations": []any{
					map[string]any{"op": "replace", "path": "/mode", "value": "queued"},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetScriptFn = func(_ context.Context, _ string) (*homeassistant.Script, error) {
					cfg := *baseConfig
					return &homeassistant.Script{EntityID: "script.morning_routine", Config: &cfg}, nil
				}
				m.UpdateScriptFn = func(_ context.Context, _ string, _ homeassistant.ScriptConfig) error {
					return nil
				}
				m.GetEntityRegistryFn = storageManagedRegistry("script.morning_routine")
			},
			wantError:    false,
			wantContains: []string{"patched successfully", "1 operations"},
		},
		{
			name: "patch - success add sequence step",
			args: map[string]any{
				"action":    "patch",
				"script_id": "morning_routine",
				"operations": []any{
					map[string]any{"op": "add", "path": "/sequence/-", "value": map[string]any{"action": "light.turn_off"}},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetScriptFn = func(_ context.Context, _ string) (*homeassistant.Script, error) {
					cfg := *baseConfig
					return &homeassistant.Script{EntityID: "script.morning_routine", Config: &cfg}, nil
				}
				m.UpdateScriptFn = func(_ context.Context, _ string, _ homeassistant.ScriptConfig) error {
					return nil
				}
				m.GetEntityRegistryFn = storageManagedRegistry("script.morning_routine")
			},
			wantError:    false,
			wantContains: []string{"patched successfully"},
		},
		{
			name: "patch - nil config returns error",
			args: map[string]any{
				"action":    "patch",
				"script_id": "morning_routine",
				"operations": []any{
					map[string]any{"op": "replace", "path": "/mode", "value": "queued"},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetScriptFn = func(_ context.Context, _ string) (*homeassistant.Script, error) {
					return &homeassistant.Script{EntityID: "script.morning_routine", Config: nil}, nil
				}
			},
			wantError:    true,
			wantContains: []string{"no configuration to patch"},
		},
	}

	runHandlerTestCases(t, tests, h.handleManageScript)
}

func TestManageScript_SemanticPatch(t *testing.T) {
	t.Parallel()

	baseConfig := &homeassistant.ScriptConfig{
		Alias: "Morning Routine",
		Mode:  "single",
		Sequence: []any{
			map[string]any{"action": "light.turn_on", "target": map[string]any{"entity_id": "light.kitchen"}},
			map[string]any{"delay": map[string]any{"seconds": float64(5)}},
			map[string]any{"action": "light.turn_off", "target": map[string]any{"entity_id": "light.kitchen"}},
		},
	}

	h := &ScriptHandlers{}

	tests := []handlerTestCase{
		{
			name: "semantic patch - replace action target",
			args: map[string]any{
				"action":    "patch",
				"script_id": "morning_routine",
				"operations": []any{
					map[string]any{
						"op":      "replace",
						"match":   map[string]any{"action": "light.turn_on"},
						"section": "sequence",
						"field":   "action",
						"value":   "light.toggle",
					},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetScriptFn = func(_ context.Context, _ string) (*homeassistant.Script, error) {
					cfg := *baseConfig
					return &homeassistant.Script{EntityID: "script.morning_routine", Config: &cfg}, nil
				}
				m.UpdateScriptFn = func(_ context.Context, _ string, _ homeassistant.ScriptConfig) error {
					return nil
				}
				m.GetEntityRegistryFn = storageManagedRegistry("script.morning_routine")
			},
			wantError:    false,
			wantContains: []string{"patched successfully"},
		},
		{
			name: "semantic patch - no match in sequence",
			args: map[string]any{
				"action":    "patch",
				"script_id": "morning_routine",
				"operations": []any{
					map[string]any{
						"op":      "replace",
						"match":   map[string]any{"action": "nonexistent.action"},
						"section": "sequence",
						"field":   "action",
						"value":   "x",
					},
				},
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetScriptFn = func(_ context.Context, _ string) (*homeassistant.Script, error) {
					cfg := *baseConfig
					return &homeassistant.Script{EntityID: "script.morning_routine", Config: &cfg}, nil
				}
			},
			wantError:    true,
			wantContains: []string{"error applying patch", "no elements"},
		},
	}

	runHandlerTestCases(t, tests, h.handleManageScript)
}

func TestScriptHandlers_Patch_ReDerivesWriteTargetFromFallback(t *testing.T) {
	t.Parallel()

	resolvedScript := &homeassistant.Script{
		EntityID: "script.actual_slug",
		Config: &homeassistant.ScriptConfig{
			Alias:    "My Script Alias",
			Sequence: []any{map[string]any{"service": "light.turn_on"}},
		},
	}

	var capturedConfigID string
	client := &mockScriptClient{
		getScriptFn: func(_ context.Context, entityID string) (*homeassistant.Script, error) {
			// See TestScriptHandlers_Update_FallbackSearch for why both forms are accepted.
			if entityID == "script.actual_slug" || entityID == "actual_slug" {
				return resolvedScript, nil
			}
			return nil, errors.New("not found")
		},
		getScriptConfigFn: scriptConfigsByEntity(resolvedScript),
		listScriptsFn: func(context.Context) ([]homeassistant.Entity, error) {
			return []homeassistant.Entity{{EntityID: "script.actual_slug", Attributes: map[string]any{"friendly_name": "My Script Alias"}}}, nil
		},
		updateScriptFn: func(_ context.Context, configID string, _ homeassistant.ScriptConfig) error {
			capturedConfigID = configID
			return nil
		},
		getEntityRegistryFn: storageManagedRegistry("script.actual_slug"),
	}

	h := &ScriptHandlers{}
	args := map[string]any{
		"action":    "patch",
		"script_id": "My Script Alias",
		"operations": []any{
			map[string]any{"op": "replace", "path": "/alias", "value": "Renamed"},
		},
	}

	result, err := h.handleManageScript(context.Background(), client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	if capturedConfigID != "actual_slug" {
		t.Errorf("UpdateScript called with config_id %q, want %q (re-derived from resolved entity)", capturedConfigID, "actual_slug")
	}
}

// =============================================================================
// Issue #311: patch preserves key order (scripts)
// =============================================================================

// issue311ScriptJSON is a script as HA returns it. "fields" (and each field's
// own keys) and the sequence's variables action are deliberately not sorted:
// HA's script editor shows fields in this order, and variables render
// sequentially ("alpha" references "zeta").
const issue311ScriptJSON = `{
	"alias": "Heat",
	"description": "old",
	"mode": "single",
	"fields": {
		"zone": {"selector": {"text": {}}, "name": "Zone"},
		"temp": {"required": true, "name": "Temp"}
	},
	"sequence": [
		{"variables": {"zeta": "1", "alpha": "{{ zeta }}"}},
		{"action": "light.turn_on", "target": {"entity_id": "light.a"}},
		{"action": "light.turn_on", "target": {"entity_id": "light.b"}}
	]
}`

// orderedScriptPatch mirrors orderedAutomationPatch for manage_script.
func orderedScriptPatch(t *testing.T, cfgJSON, rawArgs string, withOrder bool) (*mcp.ToolsCallResult, []string) {
	t.Helper()
	var writes []string
	client := &UniversalMockClient{}
	client.GetScriptFn = func(context.Context, string) (*homeassistant.Script, error) {
		var cfg homeassistant.ScriptConfig
		if err := json.Unmarshal([]byte(cfgJSON), &cfg); err != nil {
			return nil, err
		}
		return &homeassistant.Script{EntityID: "script.heat", Config: &cfg}, nil
	}
	client.UpdateScriptFn = func(_ context.Context, _ string, cfg homeassistant.ScriptConfig) error {
		b, err := json.Marshal(cfg)
		if err != nil {
			t.Errorf("marshaling written config: %v", err)
		}
		writes = append(writes, string(b))
		return nil
	}
	client.GetEntityRegistryFn = storageManagedRegistry("script.heat")

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})
	orderedCtx, args := ctxWithRawArgs(t, ctx, rawArgs)
	if withOrder {
		ctx = orderedCtx
	}
	result, err := (&ScriptHandlers{}).handleManageScript(ctx, client, args)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got error: %s", result.Content[0].Text)
	}
	return result, writes
}

// TestScriptPatch_Issue311_KeepsFieldsAndVariablesOrder pins Review Focus trap
// 1 for scripts: KeyOrder is reassigned after mapToStruct.
func TestScriptPatch_Issue311_KeepsFieldsAndVariablesOrder(t *testing.T) {
	t.Parallel()

	raw := `{"action":"patch","script_id":"heat","operations":[{"op":"replace","path":"/description","value":"new"}]}`
	for _, withOrder := range []bool{true, false} {
		_, writes := orderedScriptPatch(t, issue311ScriptJSON, raw, withOrder)
		got := singleWrite(t, writes)
		want := compactJSON(t, strings.Replace(issue311ScriptJSON, `"old"`, `"new"`, 1))
		if got != want {
			t.Errorf("withOrder=%v: written config lost HA's key order\n got: %s\nwant: %s", withOrder, got, want)
		}
	}
}

// TestScriptPatch_CallerOrderOnAddVariables: a variables action appended by
// the caller keeps the caller's key order.
func TestScriptPatch_CallerOrderOnAddVariables(t *testing.T) {
	t.Parallel()

	raw := `{"action":"patch","script_id":"heat","operations":[` +
		`{"op":"add","path":"/sequence/1","value":{"variables":{"zz":"1","mm":"{{ zz }}","aa":"{{ mm }}"}}}]}`
	_, writes := orderedScriptPatch(t, issue311ScriptJSON, raw, true)
	got := singleWrite(t, writes)
	want := `"sequence":[{"variables":{"zeta":"1","alpha":"{{ zeta }}"}},` +
		`{"variables":{"zz":"1","mm":"{{ zz }}","aa":"{{ mm }}"}},` +
		`{"action":"light.turn_on","target":{"entity_id":"light.a"}},` +
		`{"action":"light.turn_on","target":{"entity_id":"light.b"}}]`
	if !strings.Contains(got, want) {
		t.Errorf("sequence order after insert is wrong\n got: %s\nwant substring: %s", got, want)
	}
}

// TestScriptPatch_SemanticReplaceSharesCallerOrder: one semantic op matching
// two sequence steps writes the caller's value order into both.
func TestScriptPatch_SemanticReplaceSharesCallerOrder(t *testing.T) {
	t.Parallel()

	raw := `{"action":"patch","script_id":"heat","operations":[` +
		`{"op":"replace","match":{"action":"light.turn_on"},"section":"sequence","field":"target",` +
		`"value":{"entity_id":"light.c","area_id":"kitchen"}}]}`
	_, writes := orderedScriptPatch(t, issue311ScriptJSON, raw, true)
	got := singleWrite(t, writes)
	if n := strings.Count(got, `"target":{"entity_id":"light.c","area_id":"kitchen"}`); n != 2 {
		t.Errorf("expected both matched steps in caller order, found %d\n got: %s", n, got)
	}
}

// TestScriptPatch_ReorderOnlyReplaceWrites pins Review Focus trap 2 for
// scripts: a replace that only restores the order of fields must write.
func TestScriptPatch_ReorderOnlyReplaceWrites(t *testing.T) {
	t.Parallel()

	sorted := strings.Replace(issue311ScriptJSON,
		`"zone": {"selector": {"text": {}}, "name": "Zone"},
		"temp": {"required": true, "name": "Temp"}`,
		`"temp": {"name": "Temp", "required": true},
		"zone": {"name": "Zone", "selector": {"text": {}}}`, 1)
	if sorted == issue311ScriptJSON {
		t.Fatal("test setup: fields replacement did not apply")
	}
	raw := `{"action":"patch","script_id":"heat","operations":[` +
		`{"op":"replace","path":"/fields","value":{"zone":{"selector":{"text":{}},"name":"Zone"},"temp":{"required":true,"name":"Temp"}}}]}`
	result, writes := orderedScriptPatch(t, sorted, raw, true)
	got := singleWrite(t, writes)
	if want := `"fields":{"zone":{"selector":{"text":{}},"name":"Zone"},"temp":{"required":true,"name":"Temp"}}`; !strings.Contains(got, want) {
		t.Errorf("reorder-only replace did not write the caller's order\n got: %s\nwant substring: %s", got, want)
	}
	if !strings.Contains(result.Content[0].Text, "patched successfully") {
		t.Errorf("expected success message, got: %s", result.Content[0].Text)
	}
}

// TestScriptPatch_IdenticalPatchSkipsWrite: content and order unchanged -> no
// write and no reload.
func TestScriptPatch_IdenticalPatchSkipsWrite(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		raw       string
		withOrder bool
	}{
		{
			name: "replace fields with same content and same caller order",
			raw: `{"action":"patch","script_id":"heat","operations":[` +
				`{"op":"replace","path":"/fields","value":{"zone":{"selector":{"text":{}},"name":"Zone"},"temp":{"required":true,"name":"Temp"}}}]}`,
			withOrder: true,
		},
		{
			name:      "replace scalar with same value, no argument order",
			raw:       `{"action":"patch","script_id":"heat","operations":[{"op":"replace","path":"/description","value":"old"}]}`,
			withOrder: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result, writes := orderedScriptPatch(t, issue311ScriptJSON, tt.raw, tt.withOrder)
			if len(writes) != 0 {
				t.Errorf("identical patch must not write, got %d writes: %v", len(writes), writes)
			}
			if !strings.Contains(result.Content[0].Text, "no changes") {
				t.Errorf("expected 'no changes', got: %s", result.Content[0].Text)
			}
		})
	}
}

// TestScriptPatch_DryRunOutputUnchangedByOrder: dry-run renders the same
// compact diff with or without argument order, and never writes.
func TestScriptPatch_DryRunOutputUnchangedByOrder(t *testing.T) {
	t.Parallel()

	raw := `{"action":"patch","script_id":"heat","dry_run":true,"operations":[` +
		`{"op":"replace","path":"/sequence/0/variables","value":{"zz":"1","aa":"2"}}]}`
	want := "Dry-run result for script 'heat' (1 operations, NOT saved):\n" +
		"1. replace /sequence/0/variables\n" +
		"   before: {\"alpha\":\"{{ zeta }}\",\"zeta\":\"1\"}\n" +
		"   after:  {\"aa\":\"2\",\"zz\":\"1\"}\n"
	for _, withOrder := range []bool{true, false} {
		result, writes := orderedScriptPatch(t, issue311ScriptJSON, raw, withOrder)
		if len(writes) != 0 {
			t.Errorf("withOrder=%v: dry-run must not write, got %v", withOrder, writes)
		}
		if got := result.Content[0].Text; got != want {
			t.Errorf("withOrder=%v: dry-run output changed\n got: %q\nwant: %q", withOrder, got, want)
		}
	}
}

// TestManageScript_Patch_PlainRemoveSequence_SendsNoSequenceKey pins the encoding of a plain
// (non-blueprint) script whose patch removes /sequence: the written body has no "sequence" key
// (Home Assistant answers it with a validation error) instead of "sequence":null.
func TestManageScript_Patch_PlainRemoveSequence_SendsNoSequenceKey(t *testing.T) {
	t.Parallel()

	var written []byte
	updateCalled := false
	client := &UniversalMockClient{
		GetScriptFn: func(context.Context, string) (*homeassistant.Script, error) {
			return &homeassistant.Script{
				EntityID: "script.example_toggle",
				Config: &homeassistant.ScriptConfig{
					Alias:    "Example Toggle",
					Mode:     "single",
					Sequence: []any{map[string]any{"action": "script.old_name"}},
				},
			}, nil
		},
		GetConfigFileEntryFn: func(context.Context, string, string) (json.RawMessage, bool, error) {
			return json.RawMessage(`{"alias":"Example Toggle","mode":"single","sequence":[{"action":"script.old_name"}]}`), true, nil
		},
		UpdateScriptFn: func(_ context.Context, _ string, cfg homeassistant.ScriptConfig) error {
			updateCalled = true
			enc, err := json.Marshal(cfg)
			if err != nil {
				t.Errorf("encoding the written config: %v", err)
			}
			written = enc
			return nil
		},
	}

	_, err := (&ScriptHandlers{}).handleManageScript(fastAutomationCtx(), client, map[string]any{
		"action":     "patch",
		"script_id":  "example_toggle",
		"operations": []any{map[string]any{"op": "remove", "path": "/sequence"}},
	})
	if err != nil {
		t.Fatalf("handleManageScript() error = %v", err)
	}
	if !updateCalled {
		t.Fatal("UpdateScript was not called")
	}
	var body map[string]any
	if err := json.Unmarshal(written, &body); err != nil {
		t.Fatalf("decoding the written config %s: %v", written, err)
	}
	if _, has := body["sequence"]; has {
		t.Errorf("written config must not carry a sequence key, got: %s", written)
	}
	if body["alias"] != "Example Toggle" {
		t.Errorf("the other keys must be kept, got: %s", written)
	}
}
