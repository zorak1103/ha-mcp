package handlers

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// scriptDomain is the config domain of scripts (stored-entry reads, write guards).
const scriptDomain = "script"

// handleBlueprintScriptUpdate is update on a blueprint script: it applies the metadata arguments
// to the stored entry (entry, which carries use_blueprint and no sequence) instead of the
// expanded running config, so the reference is kept. Arguments that would replace blueprint
// content are refused before anything is written. current is the running script (for the
// post-save check), entityID and configID as resolved by handleUpdate. It runs before the
// "missing sequence" check: a script Home Assistant could not expand (bad inputs) has no running
// sequence and must stay repairable.
func handleBlueprintScriptUpdate(
	ctx context.Context,
	client homeassistant.Client,
	scriptID, entityID, configID string,
	current *homeassistant.Script,
	entry storedEntry,
	args map[string]any,
) (*mcp.ToolsCallResult, error) {
	ref, _ := entry.blueprintRef()
	path := blueprintPath(ref)
	if refused := presentArgs(scriptBlueprintRefusedArgs, args); len(refused) > 0 {
		return blueprintRefusal(scriptDomain, scriptID, path, refused), nil
	}

	cfg, before, err := decodeStoredScript(entry)
	if err != nil {
		return errorResult(err.Error()), nil
	}
	target := describeScriptTarget(scriptID, entityID)
	if !applyScriptUpdateOrdered(ctx, &cfg, args) {
		return successResult(fmt.Sprintf(scriptNoChangesFormat, target)), nil
	}
	after, err := configToMap(cfg)
	if err != nil {
		return errorResult(fmt.Sprintf("error processing script config: %v", err)), nil
	}
	if violations := blueprintWriteViolations(scriptBlueprintKeys, before, after); len(violations) > 0 {
		return blueprintRefusal(scriptDomain, scriptID, path, violations), nil
	}

	note, errResult := writeBlueprintScript(ctx, client, scriptActionUpdate, scriptID, entityID, configID, current, entry, cfg)
	if errResult != nil {
		return errResult, nil
	}
	return successResult(fmt.Sprintf("Script %s updated successfully", target) + blueprintKeptNote(path) + note), nil
}

// handleBlueprintScriptPatch is patch on a blueprint script: ops apply to the stored entry (its
// paths and key order), and a result that changes keys the blueprint provides (see
// blueprintWriteViolations) is refused before anything is written. A dry run previews the patch
// on the stored entry and names the refusal a real run would hit.
func handleBlueprintScriptPatch(
	ctx context.Context,
	client homeassistant.Client,
	scriptID, entityID, configID string,
	current *homeassistant.Script,
	entry storedEntry,
	ops []SemanticOperation,
	dryRun bool,
) (*mcp.ToolsCallResult, error) {
	ref, _ := entry.blueprintRef()
	path := blueprintPath(ref)

	cfg, configMap, err := decodeStoredScript(entry)
	if err != nil {
		return errorResult(err.Error()), nil
	}
	patchedMap, patchedOrder, resolvedOps, patchErr := applyPatchWithSemanticsOrdered(configMap, cfg.KeyOrder, ops)
	if patchErr != nil {
		return errorResult(fmt.Sprintf("error applying patch: %v", patchErr) + blueprintPatchPathHint), nil
	}
	violations := blueprintWriteViolations(scriptBlueprintKeys, configMap, patchedMap)

	if dryRun {
		return blueprintDryRunResult(configMap, resolvedOps, scriptDomain, scriptID, len(ops), violations)
	}
	if len(violations) > 0 {
		return blueprintRefusal(scriptDomain, scriptID, path, violations), nil
	}
	target := describeScriptTarget(scriptID, entityID)
	if orderedConfigEqual(configMap, cfg.KeyOrder, patchedMap, patchedOrder) {
		return successResult(fmt.Sprintf(scriptNoChangesFormat, target)), nil
	}

	var newConfig homeassistant.ScriptConfig
	if err := mapToStruct(patchedMap, &newConfig); err != nil {
		return errorResult(fmt.Sprintf("error parsing patched config: %v", err)), nil
	}
	// mapToStruct captured the sorted key order; restore the patched document order.
	newConfig.KeyOrder = patchedOrder

	note, errResult := writeBlueprintScript(ctx, client, scriptActionPatch, scriptID, entityID, configID, current, entry, newConfig)
	if errResult != nil {
		return errResult, nil
	}
	return successResult(fmt.Sprintf("Script %s patched successfully (%d operations applied)", target, len(ops)) +
		blueprintKeptNote(path) + note), nil
}

// decodeStoredScript decodes a stored script entry, keeping its key order and the keys
// ScriptConfig does not model (use_blueprint, overrides such as max_exceeded), and returns it
// with its generic map form.
func decodeStoredScript(entry storedEntry) (homeassistant.ScriptConfig, map[string]any, error) {
	var cfg homeassistant.ScriptConfig
	if err := json.Unmarshal(entry.Raw, &cfg); err != nil {
		return cfg, nil, fmt.Errorf("error decoding the stored script config: %w", err)
	}
	m, err := configToMap(cfg)
	if err != nil {
		return cfg, nil, fmt.Errorf("error processing the stored script config: %w", err)
	}
	return cfg, m, nil
}

// writeBlueprintScript saves cfg (the edited stored entry) under configID and returns the
// post-save note of scriptWriteNote, whose pre-write state is the running config (what the poll
// compares against) with the stored entry as its source (what an order-only save leaves in
// place). A failure returns the error result instead.
func writeBlueprintScript(
	ctx context.Context,
	client homeassistant.Client,
	action, scriptID, entityID, configID string,
	current *homeassistant.Script,
	entry storedEntry,
	cfg homeassistant.ScriptConfig,
) (string, *mcp.ToolsCallResult) {
	before, err := json.Marshal(current.Config)
	if err != nil {
		return "", errorResult(fmt.Sprintf("error encoding current script: %v", err))
	}
	prev := preWriteConfig{enc: before, source: entry.Raw}

	if err = client.UpdateScript(ctx, configID, cfg); err != nil {
		return "", scriptSaveFailure(action, scriptID, "error saving blueprint script", err)
	}

	note, err := scriptWriteNote(ctx, client, entityID, prev, cfg)
	if err != nil {
		return "", errorResult(fmt.Sprintf("Script %s saved, but %v", describeScriptTarget(scriptID, entityID), err))
	}
	return note, nil
}
