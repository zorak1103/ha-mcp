package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/jsonpatch"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// automationDomain is the config domain of automations (stored-entry reads, write guards).
const automationDomain = "automation"

// handleBlueprintAutomationUpdate is update on a blueprint automation: it applies the metadata
// arguments to the stored entry (entry, which carries use_blueprint) instead of the expanded
// running config, so the reference is kept. Arguments that would replace blueprint content are
// refused before anything is written. current is the running automation (for the post-save
// check), entityID and configID as resolved by handleUpdate.
func handleBlueprintAutomationUpdate(
	ctx context.Context,
	client homeassistant.Client,
	automationID, entityID, configID string,
	current *homeassistant.Automation,
	entry storedEntry,
	args map[string]any,
) (*mcp.ToolsCallResult, error) {
	ref, _ := entry.blueprintRef()
	path := blueprintPath(ref)
	if refused := automationBlueprintContentArgs(args); len(refused) > 0 {
		return blueprintRefusal(automationDomain, automationID, path, refused), nil
	}

	cfg, before, err := decodeStoredAutomation(entry)
	if err != nil {
		return errorResult(err.Error()), nil
	}
	if !applyAutomationUpdateOrdered(ctx, &cfg, args) {
		return successResult(fmt.Sprintf(automationNoChangesFormat, automationID)), nil
	}
	after, err := configToMap(cfg)
	if err != nil {
		return errorResult(fmt.Sprintf("error processing automation config: %v", err)), nil
	}
	if violations := blueprintWriteViolations(automationBlueprintKeys, before, after); len(violations) > 0 {
		return blueprintRefusal(automationDomain, automationID, path, violations), nil
	}

	note, errResult := writeBlueprintAutomation(ctx, client, automationActionUpdate, automationID, entityID, configID, current, entry, &cfg)
	if errResult != nil {
		return errResult, nil
	}
	return successResult(fmt.Sprintf("Automation '%s' updated successfully", automationID) + blueprintKeptNote(path) + note), nil
}

// handleBlueprintAutomationPatch is patch on a blueprint automation: ops apply to the stored
// entry (its paths and key order), and a result that changes keys the blueprint provides (see
// blueprintWriteViolations) is refused before anything is written. A dry run previews the patch
// on the stored entry and names the refusal a real run would hit.
func handleBlueprintAutomationPatch(
	ctx context.Context,
	client homeassistant.Client,
	automationID, entityID, configID string,
	current *homeassistant.Automation,
	entry storedEntry,
	ops []SemanticOperation,
	dryRun bool,
) (*mcp.ToolsCallResult, error) {
	ref, _ := entry.blueprintRef()
	path := blueprintPath(ref)

	cfg, configMap, err := decodeStoredAutomation(entry)
	if err != nil {
		return errorResult(err.Error()), nil
	}
	patchedMap, patchedOrder, resolvedOps, patchErr := applyPatchWithSemanticsOrdered(configMap, cfg.KeyOrder, ops)
	if patchErr != nil {
		return errorResult(fmt.Sprintf("error applying patch: %v", patchErr) + blueprintPatchPathHint), nil
	}
	violations := blueprintWriteViolations(automationBlueprintKeys, configMap, patchedMap)

	if dryRun {
		return blueprintDryRunResult(configMap, resolvedOps, automationDomain, automationID, len(ops), violations)
	}
	if len(violations) > 0 {
		return blueprintRefusal(automationDomain, automationID, path, violations), nil
	}
	if orderedConfigEqual(configMap, cfg.KeyOrder, patchedMap, patchedOrder) {
		return successResult(fmt.Sprintf(automationNoChangesFormat, automationID)), nil
	}

	var newConfig homeassistant.AutomationConfig
	if err := mapToStruct(patchedMap, &newConfig); err != nil {
		return errorResult(fmt.Sprintf("error parsing patched config: %v", err)), nil
	}
	// mapToStruct captured the sorted key order; restore the patched document order.
	newConfig.KeyOrder = patchedOrder

	note, errResult := writeBlueprintAutomation(ctx, client, automationActionPatch, automationID, entityID, configID, current, entry, &newConfig)
	if errResult != nil {
		return errResult, nil
	}
	return successResult(fmt.Sprintf("Automation '%s' patched successfully (%d operations applied)", automationID, len(ops)) +
		blueprintKeptNote(path) + note), nil
}

// automationBlueprintContentArgs returns the update arguments in args that a blueprint entry
// refuses. "action" counts only as a list: the key is also the tool's own action argument (see
// applyAutomationConfigUpdates).
func automationBlueprintContentArgs(args map[string]any) []string {
	refused := presentArgs(automationBlueprintRefusedArgs, args)
	if _, isList := args["action"].([]any); !isList {
		refused = slices.DeleteFunc(refused, func(name string) bool { return name == "action" })
	}
	return refused
}

// decodeStoredAutomation decodes a stored automation entry, keeping its key order and the keys
// AutomationConfig does not model (use_blueprint, overrides such as max_exceeded), and returns
// it with its generic map form.
func decodeStoredAutomation(entry storedEntry) (homeassistant.AutomationConfig, map[string]any, error) {
	var cfg homeassistant.AutomationConfig
	if err := json.Unmarshal(entry.Raw, &cfg); err != nil {
		return cfg, nil, fmt.Errorf("error decoding the stored automation config: %w", err)
	}
	m, err := configToMap(cfg)
	if err != nil {
		return cfg, nil, fmt.Errorf("error processing the stored automation config: %w", err)
	}
	return cfg, m, nil
}

// writeBlueprintAutomation saves cfg (the edited stored entry) under configID and returns the
// post-save note of automationWriteNote, whose pre-write state is the running config (what the
// poll compares against) with the stored entry as its source (what an order-only save leaves in
// place). A failure returns the error result instead.
func writeBlueprintAutomation(
	ctx context.Context,
	client homeassistant.Client,
	action, automationID, entityID, configID string,
	current *homeassistant.Automation,
	entry storedEntry,
	cfg *homeassistant.AutomationConfig,
) (string, *mcp.ToolsCallResult) {
	before, err := json.Marshal(current.Config)
	if err != nil {
		return "", errorResult(fmt.Sprintf("error encoding current automation: %v", err))
	}
	prev := preWriteConfig{enc: before, source: entry.Raw}

	if err = client.UpdateAutomation(ctx, configID, *cfg); err != nil {
		return "", automationSaveFailure(action, automationID, "error saving blueprint automation", err)
	}

	var runningTriggers []any
	if current.Config != nil {
		runningTriggers = current.Config.Triggers
	}
	note, err := automationWriteNote(ctx, client, entityID, configID, prev, cfg, triggersHaveForTimer(runningTriggers))
	if err != nil {
		return "", errorResult(fmt.Sprintf("Automation '%s' saved, but %v", automationID, err))
	}
	return note, nil
}

// blueprintDryRunResult is dryRunPatchResult on the stored entry of a blueprint entry, plus a
// line naming the refusal a real run would hit when violations is non-empty.
func blueprintDryRunResult(
	stored map[string]any,
	resolved []jsonpatch.Operation,
	kind, displayID string,
	opCount int,
	violations []string,
) (*mcp.ToolsCallResult, error) {
	result, err := dryRunPatchResult(stored, resolved, kind, displayID, opCount)
	if err != nil || result.IsError || len(violations) == 0 {
		return result, err
	}
	result.Content[0].Text += fmt.Sprintf(
		"Note: a real run would be refused: it changes %s, which the blueprint provides (patch paths address the stored blueprint entry)\n",
		strings.Join(violations, ", "))
	return result, nil
}
