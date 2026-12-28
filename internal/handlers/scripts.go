// Package handlers provides MCP tool handlers for Home Assistant operations.
package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/handlers/formatter"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/jsonorder"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// scriptDeleteVisibleWarning is appended to a delete success message when the entity is still
// readable after the wait: HA drops it on its own after a storage delete, no reload is issued.
const scriptDeleteVisibleWarning = " (warning: script entity may still be visible; Home Assistant removes it on its own shortly after the delete - if it persists, call script.reload)"

// Script action constants.
const (
	scriptActionList    = "list"
	scriptActionGet     = "get"
	scriptActionCreate  = "create"
	scriptActionUpdate  = "update"
	scriptActionDelete  = "delete"
	scriptActionExecute = "execute"
	scriptActionPatch   = "patch"
)

// scriptNoChangesFormat is the success message of an update or patch that changes nothing (%s: the
// target as described by describeScriptTarget).
const scriptNoChangesFormat = "Script %s: no changes detected, skipping write (reload avoided)"

// scriptReloadPendingWarning is appended to update/patch success messages when the poll of
// script/config ended (call budget or Smart Wait bound reached) before the new config was live.
// Nothing is known to have failed: Home Assistant reloads a script after every config write on
// its own, so the new config normally becomes live a moment later.
const scriptReloadPendingWarning = " (warning: saved, but Home Assistant had not finished reloading the " +
	"script when this call returned; it reloads it after every save on its own, so a get in the " +
	"next seconds may still show the previous config)"

// scriptLoadFailedWarning is appended to update/patch success messages when the saved config
// became the running one but the script entity is unavailable: Home Assistant could not load it
// (usually a validation error). The write itself succeeded.
const scriptLoadFailedWarning = " (warning: saved, but Home Assistant could not load the new config - the script is unavailable; check the Home Assistant log for the validation error)"

// scriptOrderOnlyWarning is appended to update/patch success messages when the written config
// differs from the running one only in key order. Home Assistant compares scripts as dicts (key
// order ignored) before it replaces one, so the previous order keeps running until Home
// Assistant restarts.
const scriptOrderOnlyWarning = " (warning: saved, but the change only reorders keys; Home Assistant " +
	"compares configs without key order, so its post-save reload does not apply it - the script " +
	"keeps running the previous order until Home Assistant restarts)"

// scriptReloadNote returns the warning text for the outcome of waiting on a saved script config.
func scriptReloadNote(outcome reloadOutcome) string {
	switch outcome {
	case reloadFailed:
		return scriptLoadFailedWarning
	case reloadPending:
		return scriptReloadPendingWarning
	case reloadDone:
	}
	return ""
}

// scriptConfigFetcher reads entityID's running config (script/config) and encodes it with
// json.Marshal, the same path the handlers use for the pre-write encoding. It uses
// GetScriptConfig only: GetScript also dumps every state per call. A nil config is an error.
func scriptConfigFetcher(client homeassistant.Client, entityID string) configFetcher {
	return func(ctx context.Context) ([]byte, error) {
		cfg, err := client.GetScriptConfig(ctx, entityID)
		if err != nil {
			return nil, err
		}
		if cfg == nil {
			return nil, errors.New("script has no config")
		}
		return json.Marshal(cfg)
	}
}

// ScriptHandlers provides handlers for script-related MCP tools.
type ScriptHandlers struct{}

// NewScriptHandlers creates a new ScriptHandlers instance.
func NewScriptHandlers() *ScriptHandlers {
	return &ScriptHandlers{}
}

// RegisterTools registers the consolidated manage_script tool with the registry.
func (h *ScriptHandlers) RegisterTools(registry *mcp.Registry) {
	registry.RegisterTool(h.manageScriptTool(), h.handleManageScript)
	registry.RegisterTool(h.callServiceTool(), h.handleCallService)
}

// =============================================================================
// Tool Definitions
// =============================================================================

//nolint:funlen // Tool schema definition
func (h *ScriptHandlers) manageScriptTool() mcp.Tool {
	return mcp.Tool{
		Name: "manage_script",
		Description: `Manage Home Assistant scripts - list, get, create, update, delete, or execute.

Actions:
- list: List all scripts in Home Assistant
- get: Get details of a specific script (requires script_id; accepts entity_id or alias/friendly_name)
- create: Create a new script (requires script_id, alias, sequence; refused when scripts.yaml already has that script_id as a key)
- update: Update an existing script (requires script_id; accepts entity_id or an UNAMBIGUOUS alias/friendly_name match - refuses if the identifier matches more than one script). On a script that uses a blueprint only alias, description, mode, max, icon and the use_blueprint inputs can change (sequence, fields and variables are refused)
- delete: Delete a script (requires script_id; entity_id or scripts.yaml key only, no alias/friendly_name matching; refuses a bare id that names two scripts)
- execute: Execute a script (requires script_id, optional variables; entity_id or scripts.yaml key only, no alias/friendly_name matching; refuses an unknown or unavailable script and a bare id that names two scripts)

- patch: Apply RFC 6902 JSON Patch operations (requires script_id, operations; accepts entity_id or an UNAMBIGUOUS alias/friendly_name match - refuses if the identifier matches more than one script). On a script that uses a blueprint the paths address its stored entry, e.g. /alias or /use_blueprint/input/<name>, not the expanded configuration`,
		InputSchema: mcp.JSONSchema{
			Type:        "object",
			Description: "Script management operation",
			Properties: map[string]mcp.JSONSchema{
				"action": {
					Type:        "string",
					Description: "Operation to perform: list, get, create, update, delete, execute, patch",
					Enum:        []string{"list", "get", "create", "update", "delete", "execute", "patch"},
				},
				"script_id": {
					Type:        "string",
					Description: "Script identifier. For create: use bare ID without 'script.' prefix (e.g., 'morning_routine'). For get/update/patch: accepts entity_id (script.xyz), the scripts.yaml key (the entity's unique_id, which differs from the entity_id after a rename) or an alias/friendly_name match (case-insensitive substring, but update/patch refuse an ambiguous match that hits more than one script - use the exact entity_id if so). For delete/execute: entity_id or scripts.yaml key only.",
				},
				"alias": {
					Type:        "string",
					Description: "Friendly name for the script (required for create)",
				},
				"description": {
					Type:        "string",
					Description: "Description of what the script does",
				},
				"mode": {
					Type:        "string",
					Description: "Script mode: single, restart, queued, parallel",
					Enum:        []string{"single", "restart", "queued", "parallel"},
					Default:     "single",
				},
				"max": {
					Type:        "integer",
					Description: "Concurrent run limit (minimum 1, HA default 10). Only applies when mode is 'parallel' or 'queued'.",
				},
				"icon": {
					Type:        "string",
					Description: "Icon for the script (e.g., mdi:script)",
				},
				"sequence": {
					Type:        "array",
					Description: "Array of actions to execute (required for create)",
					Items: &mcp.JSONSchema{
						Type:        "object",
						Description: "Action object",
					},
				},
				"fields": {
					Type:        "object",
					Description: "Input fields for the script",
				},
				"variables": {
					Type:        "object",
					Description: "Variables to pass when executing the script",
				},
				"format":     formatParamSchema(""),
				"operations": patchOperationsSchema(),
				"dry_run":    dryRunSchema(),
			},
			Required: []string{"action"},
		},
	}
}

func (h *ScriptHandlers) callServiceTool() mcp.Tool {
	return mcp.Tool{
		Name:        "call_service",
		Description: "Call any Home Assistant service. Pass the HA-standard 'target' (entity_id, device_id, area_id, floor_id, label_id) and put service parameters in 'data'. An entity_id inside 'data' also works; 'target' is merged into 'data' and wins on a clash. A service that outlasts the server's time budget is not an error: the reply says the call is still running (it is not stopped) and where to watch it (target states, logbook).",
		InputSchema: mcp.JSONSchema{
			Type: "object",
			Properties: map[string]mcp.JSONSchema{
				"domain": {
					Type:        "string",
					Description: "Service domain (e.g., light, switch, climate)",
				},
				"service": {
					Type:        "string",
					Description: "Service name (e.g., turn_on, turn_off, toggle)",
				},
				"data": {
					Type:        "object",
					Description: "Service data object. Include entity_id and parameters here (e.g., {\"entity_id\": \"light.living_room\", \"brightness\": 255})",
				},
				"target": {
					Type:        schemaTypeObject,
					Description: "HA-standard service target with entity_id, device_id, area_id, floor_id and/or label_id (e.g., {\"area_id\": \"kitchen\"}). Merged into 'data' and wins on a key clash. State-change confirmation only follows entity_id.",
				},
				"format": formatParamSchema(""),
				"return_response": {
					Type:        "boolean",
					Description: "Set true for response-type services (e.g., weather.get_forecasts or recorder.get_statistics). Returns the response payload and skips state-change polling; response-type calls may also mutate state, so no state-change confirmation is included. Default false. HA rejects true for services without responses and rejects its absence for services that require one.",
				},
			},
			Required: []string{"domain", "service"},
		},
	}
}

// =============================================================================
// Main Handler
// =============================================================================

func (h *ScriptHandlers) handleManageScript(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
) (*mcp.ToolsCallResult, error) {
	action, _ := args["action"].(string)
	if action == "" {
		return errorResult("action is required"), nil
	}

	switch action {
	case scriptActionList:
		return h.handleList(ctx, client, args)
	case scriptActionGet:
		return h.handleGet(ctx, client, args)
	case scriptActionCreate:
		return h.handleCreate(ctx, client, args)
	case scriptActionUpdate:
		return h.handleUpdate(ctx, client, args)
	case scriptActionDelete:
		return h.handleDelete(ctx, client, args)
	case scriptActionExecute:
		return h.handleExecute(ctx, client, args)
	case scriptActionPatch:
		return h.handlePatch(ctx, client, args)
	default:
		return errorResult(fmt.Sprintf("invalid action: %s (must be list, get, create, update, delete, execute, or patch)", action)), nil
	}
}

// =============================================================================
// Action Handlers
// =============================================================================

func (h *ScriptHandlers) handleList(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	scripts, err := client.ListScripts(ctx)
	if err != nil {
		return errorResult(fmt.Sprintf("Error listing scripts: %v", err)), nil
	}

	formatStr, _ := args["format"].(string)
	format := formatter.ParseFormat(formatStr)

	scriptList := scriptsFromEntities(scripts)
	if format == formatter.FormatNatural {
		// Natural output shows config details; a script whose config cannot be read is listed without them.
		_ = fetchScriptConfigs(ctx, client, scriptList)
	}

	f := formatter.NewScriptFormatter(format)
	opts := formatter.ScriptListOptions{}

	output, err := f.FormatList(ctx, scriptList, opts)
	if err != nil {
		return errorResult(fmt.Sprintf("Error formatting scripts: %v", err)), nil
	}

	return successResult(output), nil
}

func (h *ScriptHandlers) handleGet(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	scriptID, ok := args["script_id"].(string)
	if !ok || scriptID == "" {
		return errorResult("script_id is required for get action"), nil
	}

	entityID, configID := resolveScriptForGet(ctx, client, scriptID)
	script, err := client.GetScript(ctx, entityID)
	if err != nil {
		// Fallback: search by alias/friendly_name
		script, err = h.findScriptByID(ctx, client, scriptID)
		if err != nil {
			return errorResult(fmt.Sprintf("error getting script: %v", err)), nil
		}
	}

	// The alias search may have found another entity than the input named.
	if script.EntityID != "" && script.EntityID != entityID {
		_, configID = resolveScriptForGet(ctx, client, script.EntityID)
	}
	filled := *script
	filled.UseBlueprint = storedBlueprintRef(ctx, client, "script", configID)

	formatStr, _ := args["format"].(string)
	format := formatter.ParseFormat(formatStr)
	f := formatter.NewScriptFormatter(format)

	output, err := f.FormatDetail(ctx, filled)
	if err != nil {
		return errorResult(fmt.Sprintf("Error formatting script: %v", err)), nil
	}

	return successResult(output), nil
}

// normalizeScriptID normalizes script ID inputs to handle prefix variations.
// Returns: (entityID with "script." prefix, slug without prefix)
// The slug is the script's scripts.yaml key only until its entity is renamed: use
// resolveScriptTarget for the key.
// Examples:
//   - "script.morning_routine" -> ("script.morning_routine", "morning_routine")
//   - "morning_routine" -> ("script.morning_routine", "morning_routine")
func normalizeScriptID(scriptID string) (entityID, slug string) {
	if strings.HasPrefix(scriptID, "script.") {
		return scriptID, strings.TrimPrefix(scriptID, "script.")
	}
	return "script." + scriptID, scriptID
}

// scriptsFromEntities converts the ListScripts result to scripts with their runtime state
// (state, friendly name, last run) and no Config.
func scriptsFromEntities(entities []homeassistant.Entity) []homeassistant.Script {
	scripts := make([]homeassistant.Script, len(entities))
	for i, e := range entities {
		friendlyName, _ := e.Attributes["friendly_name"].(string)
		lastTriggered, _ := e.Attributes["last_triggered"].(string)
		scripts[i] = homeassistant.Script{
			EntityID:      e.EntityID,
			State:         e.State,
			FriendlyName:  friendlyName,
			LastTriggered: lastTriggered,
		}
	}
	return scripts
}

// fetchScriptConfigs fills the Config of every script, several at a time, and returns each
// script's fetch error. It uses GetScriptConfig only: GetScript also dumps every state per call.
// The configs belong to the caller (unlike the shared ones of ConfigLoader.Scripts), so a write
// may start from them.
func fetchScriptConfigs(ctx context.Context, client homeassistant.Client, scripts []homeassistant.Script) []error {
	return fetchAll(ctx, configFetchLimit, configSourceScript, scripts, func(fetchCtx context.Context, s *homeassistant.Script) error {
		cfg, err := client.GetScriptConfig(fetchCtx, s.EntityID)
		if err != nil {
			return err
		}
		s.Config = cfg
		return nil
	})
}

// findScriptByID searches for a script by various ID formats.
// Search order: entity_id (script.xyz), alias, friendly_name (case-insensitive partial match).
func (h *ScriptHandlers) findScriptByID(ctx context.Context, client homeassistant.Client, searchID string) (*homeassistant.Script, error) {
	scripts, err := client.ListScripts(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list scripts: %w", err)
	}

	// 1. Try as entity_id (script.xyz)
	if strings.HasPrefix(searchID, "script.") {
		for _, s := range scripts {
			if s.EntityID == searchID {
				scriptID := strings.TrimPrefix(s.EntityID, "script.")
				return client.GetScript(ctx, scriptID)
			}
		}
	}

	// 2. Search by alias/friendly_name (case-insensitive partial match)
	searchLower := strings.ToLower(searchID)
	candidates := scriptsFromEntities(scripts)
	fetchErrs := fetchScriptConfigs(ctx, client, candidates)
	for i := range candidates {
		if fetchErrs[i] != nil {
			if err := scriptSearchAborted(ctx, fetchErrs[i]); err != nil {
				return nil, err
			}
			continue
		}
		if substring, _ := scriptNameMatch(&candidates[i], searchID, searchLower); substring {
			return &candidates[i], nil
		}
	}

	return nil, fmt.Errorf("script not found: %s (tried as entity_id and alias/friendly_name)", searchID)
}

// scriptSearchAborted returns the error that ends an alias/friendly-name search after a candidate's
// config fetch failed with fetchErr, or nil when only that candidate is skipped (see
// searchAborted), so a spent budget never reads as "not found".
func scriptSearchAborted(ctx context.Context, fetchErr error) error {
	if aborted := searchAborted(ctx, fetchErr); aborted != nil {
		return fmt.Errorf("searching scripts: %w", aborted)
	}
	return nil
}

// resolveScriptForWrite fetches the current script config for a write operation (update/patch),
// falling back to findScriptForWrite (alias/friendly-name search) when a direct GetScript lookup
// using the entity_id resolveScriptTarget returned gives a not-found error. Any other error (transient WS/REST
// failure, timeout, auth) is returned as-is without triggering the fallback search - a momentary
// hiccup on an otherwise-correct script_id must not silently retarget a write via fuzzy matching.
// Returns the entity_id and config_id (the scripts.yaml key, see resolveScriptTarget) of the
// entity actually resolved, since the fallback search may match a different underlying entity
// than what the caller's input implied.
func (h *ScriptHandlers) resolveScriptForWrite(
	ctx context.Context,
	client homeassistant.Client,
	scriptID string,
) (entityID, configID string, current *homeassistant.Script, err error) {
	target, err := resolveScriptTarget(ctx, client, scriptID)
	if err != nil {
		return "", "", nil, err
	}

	script, getErr := client.GetScript(ctx, target.EntityID)
	if getErr == nil {
		return target.EntityID, target.ConfigID, script, nil
	}
	if !isNotFoundError(getErr) {
		return "", "", nil, fmt.Errorf("error getting script %q: %w", scriptID, getErr)
	}

	// The input names a registered script exactly: a name search could only find another one.
	if target.Registered {
		return "", "", nil, fmt.Errorf("%s is registered but has no state, it is probably disabled: %w", target.EntityID, getErr)
	}

	resolved, findErr := h.findScriptForWrite(ctx, client, scriptID)
	if findErr != nil {
		return "", "", nil, fmt.Errorf("%w (direct lookup also failed: %w)", findErr, getErr)
	}
	if resolved.EntityID == "" {
		return "", "", nil, fmt.Errorf("resolved script for %q has no entity_id", scriptID)
	}
	target, err = resolveScriptTarget(ctx, client, resolved.EntityID)
	if err != nil {
		return "", "", nil, err
	}
	return target.EntityID, target.ConfigID, resolved, nil
}

// findScriptForWrite resolves a script for a write operation (update/patch) by alias/
// friendly-name search, refusing an ambiguous match rather than silently picking the first
// candidate HA happens to list, since a write must never guess between two scripts. Search
// order mirrors findScriptByID's: exact entity_id first (inherently
// unambiguous), then case-insensitive alias/friendly_name substring match - but here a
// substring match is only accepted automatically when it is the sole substring match, or when
// exactly one of several substring matches is also an EXACT (not just substring) case-
// insensitive match.
func (h *ScriptHandlers) findScriptForWrite(ctx context.Context, client homeassistant.Client, searchID string) (*homeassistant.Script, error) {
	scripts, err := client.ListScripts(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list scripts: %w", err)
	}

	if strings.HasPrefix(searchID, "script.") {
		for _, s := range scripts {
			if s.EntityID == searchID {
				return client.GetScript(ctx, s.EntityID)
			}
		}
	}

	searchLower := strings.ToLower(searchID)
	var substringMatches, exactMatches []*homeassistant.Script
	candidates := scriptsFromEntities(scripts)
	fetchErrs := fetchScriptConfigs(ctx, client, candidates)
	for i := range candidates {
		if fetchErrs[i] != nil {
			if err := scriptSearchAborted(ctx, fetchErrs[i]); err != nil {
				return nil, err
			}
			continue
		}

		full := &candidates[i]
		substring, exact := scriptNameMatch(full, searchID, searchLower)
		if substring {
			substringMatches = append(substringMatches, full)
		}
		if exact {
			exactMatches = append(exactMatches, full)
		}
	}

	switch {
	case len(exactMatches) == 1:
		return exactMatches[0], nil
	case len(substringMatches) == 1:
		return substringMatches[0], nil
	case len(substringMatches) > 1:
		return nil, fmt.Errorf("script identifier %q is ambiguous, matches %d scripts: %s - use the exact entity_id",
			searchID, len(substringMatches), joinScriptCandidates(substringMatches))
	default:
		return nil, fmt.Errorf("script not found: %s (tried as entity_id and alias/friendly_name)", searchID)
	}
}

// scriptNameMatch reports whether script's alias or friendly name contains searchLower (the
// lowercased searchID) and whether one of them equals searchID case-insensitively; an exact match
// is always a substring match too.
func scriptNameMatch(script *homeassistant.Script, searchID, searchLower string) (substring, exact bool) {
	alias := ""
	if script.Config != nil {
		alias = script.Config.Alias
	}
	friendly := script.FriendlyName
	if !strings.Contains(strings.ToLower(alias), searchLower) &&
		!strings.Contains(strings.ToLower(friendly), searchLower) {
		return false, false
	}
	return true, strings.EqualFold(alias, searchID) || strings.EqualFold(friendly, searchID)
}

// joinScriptCandidates renders a comma-separated "Name (entity_id)" list for the ambiguous-match
// error in findScriptForWrite, so the caller can see exactly which scripts matched and pick the
// exact entity_id instead of retrying the same ambiguous alias.
func joinScriptCandidates(scripts []*homeassistant.Script) string {
	names := make([]string, 0, len(scripts))
	for _, s := range scripts {
		name := s.FriendlyName
		if s.Config != nil && s.Config.Alias != "" {
			name = s.Config.Alias
		}
		names = append(names, fmt.Sprintf("%s (%s)", name, s.EntityID))
	}
	return strings.Join(names, ", ")
}

// describeScriptTarget renders the caller-facing target description for a script write result.
// When write-path resolution (resolveScriptForWrite) matched the entity the caller's literal
// input already implied, only the caller's own identifier is shown. When resolution took the
// alias/friendly-name fallback and landed on a different entity, the resolved entity_id is
// appended so the response is auditable (the write may not be the entity the caller named).
func describeScriptTarget(scriptID, entityID string) string {
	guessedEntityID, _ := normalizeScriptID(scriptID)
	if guessedEntityID == entityID {
		return fmt.Sprintf("'%s'", scriptID)
	}
	return fmt.Sprintf("'%s' (%s)", scriptID, entityID)
}

// scriptSaveFailure builds the error result of a failed create, update or patch write: the
// unknown-outcome message when the write may have been applied, otherwise "<prefix>: <err>"
// with the usual enrichment. Mirrors automationSaveFailure.
func scriptSaveFailure(action, scriptID, prefix string, err error) *mcp.ToolsCallResult {
	if res, ok := writeOutcomeUnknownResult(scriptWriteKind, action, scriptID, err); ok {
		return res
	}
	return errorResult(enrichConfigError(fmt.Sprintf("%s: %v", prefix, err), err, scriptErrorHints))
}

func (h *ScriptHandlers) handleCreate(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	scriptID, ok := args["script_id"].(string)
	if !ok || scriptID == "" {
		return errorResult("script_id is required for create action"), nil
	}

	alias, ok := args["alias"].(string)
	if !ok || alias == "" {
		return errorResult("alias is required for create action"), nil
	}

	sequence, ok := args["sequence"].([]any)
	if !ok {
		return errorResult("sequence is required for create action and must be an array"), nil
	}
	if len(sequence) == 0 {
		return errorResult("sequence must contain at least one action"), nil
	}
	if refusal := existingScriptKeyError(ctx, client, scriptID); refusal != nil {
		return refusal, nil
	}

	config := homeassistant.ScriptConfig{
		Alias:    alias,
		Sequence: sequence,
	}

	if description, ok := args["description"].(string); ok {
		config.Description = description
	}
	if mode, ok := args["mode"].(string); ok {
		config.Mode = mode
	}
	if maxVal, ok := args["max"].(float64); ok {
		config.Max = int(maxVal)
	}
	if icon, ok := args["icon"].(string); ok {
		config.Icon = icon
	}
	if fields, ok := args["fields"].(map[string]any); ok {
		config.Fields = fields
	}
	config.KeyOrder = scriptArgsOrder(nil, mcp.ArgumentOrderFromContext(ctx), args)

	if err := client.CreateScript(ctx, scriptID, config); err != nil {
		return scriptSaveFailure(scriptActionCreate, scriptID, "Error creating script", err), nil
	}

	entityID, _ := normalizeScriptID(scriptID)
	successMsg := fmt.Sprintf("Script '%s' created successfully", scriptID)
	// Home Assistant reloads the new script after the write on its own; wait for its entity.
	if _, appeared := homeassistant.WaitForEntityAppear(ctx, client.GetState, entityID, postWritePollerConfig(ctx)); !appeared {
		successMsg += " (warning: script entity not yet visible, Home Assistant has not loaded it yet)"
	}

	return successResult(successMsg), nil
}

// scriptArgsOrder composes the key order of a script config after fields or
// sequence were replaced from args (see automationArgsOrder): a replaced
// subtree takes the caller's order or none, never HA's previous order. The
// script "variables" argument is execute-only service data and is not part of
// the config. base is never modified.
func scriptArgsOrder(base, argOrder *jsonorder.Order, args map[string]any) *jsonorder.Order {
	order := base
	if _, ok := args["sequence"].([]any); ok {
		order = withFieldOrder(order, "sequence", argOrder.Field("sequence"))
	}
	if _, ok := args["fields"].(map[string]any); ok {
		order = withFieldOrder(order, "fields", argOrder.Field("fields"))
	}
	return order
}

// applyScriptUpdateOrdered applies args to config, composes its key order
// copy-on-write (config may share KeyOrder with the fetched script) and
// reports whether the ordered JSON encoding changed.
func applyScriptUpdateOrdered(ctx context.Context, config *homeassistant.ScriptConfig, args map[string]any) bool {
	before, errBefore := json.Marshal(*config)
	applyScriptConfigUpdates(config, args)
	config.KeyOrder = scriptArgsOrder(config.KeyOrder, mcp.ArgumentOrderFromContext(ctx), args)
	after, errAfter := json.Marshal(*config)
	return errBefore != nil || errAfter != nil || !bytes.Equal(before, after)
}

// applyScriptConfigUpdates overrides config fields with any values present in args, leaving
// fields absent from args untouched so existing values are preserved. Extracted from
// handleUpdate as a pure function (no ctx/client) to keep the handler's cyclomatic complexity
// down; mirrors applyAutomationConfigUpdates in automations.go.
func applyScriptConfigUpdates(config *homeassistant.ScriptConfig, args map[string]any) {
	if alias, ok := args["alias"].(string); ok {
		config.Alias = alias
	}
	if description, ok := args["description"].(string); ok {
		config.Description = description
	}
	if mode, ok := args["mode"].(string); ok {
		config.Mode = mode
	}
	if maxVal, ok := args["max"].(float64); ok {
		config.Max = int(maxVal)
	}
	if icon, ok := args["icon"].(string); ok {
		config.Icon = icon
	}
	if sequence, ok := args["sequence"].([]any); ok {
		config.Sequence = sequence
	}
	if fields, ok := args["fields"].(map[string]any); ok {
		config.Fields = fields
	}
}

func (h *ScriptHandlers) handleUpdate(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	scriptID, ok := args["script_id"].(string)
	if !ok || scriptID == "" {
		return errorResult("script_id is required for update action"), nil
	}

	entityID, configID, current, err := h.resolveScriptForWrite(ctx, client, scriptID)
	if err != nil {
		return errorResult(fmt.Sprintf("Error getting current script: %v", err)), nil
	}
	// current.EntityID reflects the entity actually resolved above (findScriptForWrite may have
	// matched a different entity than a bare entityID guess).
	checkEntityID := resolveWriteCheckEntityID(entityID, current.EntityID)
	target := describeScriptTarget(scriptID, entityID)

	// The stored entry, read once: a blueprint entry is written from it (the running config is
	// the expansion, without use_blueprint, and may be empty when Home Assistant could not expand
	// the blueprint); for any other entry it is the write guard below.
	entry := fetchStoredEntry(ctx, client, scriptDomain, configID)
	if _, ok := entry.blueprintRef(); ok {
		return handleBlueprintScriptUpdate(ctx, client, scriptID, checkEntityID, configID, current, entry, args)
	}

	if current.Config == nil || len(current.Config.Sequence) == 0 {
		return errorResult(fmt.Sprintf("script %s has no configuration to update (missing sequence)", target)), nil
	}
	config := *current.Config
	// The running config's encoding, taken before applyScriptUpdateOrdered changes it: the
	// post-save poll compares script/config against it.
	before, err := json.Marshal(config)
	if err != nil {
		return errorResult(fmt.Sprintf("Error encoding current script: %v", err)), nil
	}
	prev := preWriteConfig{enc: before, source: current.Config.SourceJSON()}

	// Detect no-op updates on the ordered encoding: no-op writes cause a
	// needless reload.
	if !applyScriptUpdateOrdered(ctx, &config, args) {
		return successResult(fmt.Sprintf(scriptNoChangesFormat, target)), nil
	}

	// Refuse to write a script whose id is not present in scripts.yaml (the config API silently
	// creates a duplicate orphan entity instead of updating it), or whose stored entry could not
	// be read.
	if guardErr := storedEntryGuardError(ctx, client, entry, scriptDomain, scriptActionUpdate, scriptID, checkEntityID, configID); guardErr != nil {
		return guardErr, nil
	}

	if err = client.UpdateScript(ctx, configID, config); err != nil {
		return scriptSaveFailure(scriptActionUpdate, scriptID, "Error updating script", err), nil
	}

	note, err := scriptWriteNote(ctx, client, checkEntityID, prev, config)
	if err != nil {
		return errorResult(fmt.Sprintf("Script %s updated, but %v", target, err)), nil
	}
	return successResult(fmt.Sprintf("Script %s updated successfully", target) +
		keptKeysNote(config, scriptOwnedKeys) + note), nil
}

// scriptWriteNote waits until Home Assistant's own post-save reload made cfg the running config
// of entityID (see waitForSavedConfig) and returns the warning text for the outcome. prev
// describes the config that ran before the write. A write whose body (Home Assistant stores it as
// is) equals the running raw config as a dict skips the wait and returns scriptOrderOnlyWarning:
// Home Assistant does not replace the script then, so the new key order never goes live without a
// restart. Only encoding cfg can fail.
func scriptWriteNote(ctx context.Context, client homeassistant.Client, entityID string, prev preWriteConfig, cfg homeassistant.ScriptConfig) (string, error) {
	written, err := json.Marshal(cfg)
	if err != nil {
		return "", fmt.Errorf("encoding the saved config for the post-save check failed: %w", err)
	}
	if savedOrderOnly(prev.source, written) {
		return scriptOrderOnlyWarning, nil
	}
	return scriptReloadNote(waitForSavedConfig(ctx, client, entityID, scriptConfigFetcher(client, entityID), prev.enc, written)), nil
}

func (h *ScriptHandlers) handleDelete(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	scriptID, ok := args["script_id"].(string)
	if !ok || scriptID == "" {
		return errorResult("script_id is required for delete action"), nil
	}

	target, err := resolveScriptTarget(ctx, client, scriptID)
	if err != nil {
		return errorResult(fmt.Sprintf("Error deleting script: %v - nothing was deleted", err)), nil
	}
	entityID, configID := target.EntityID, target.ConfigID

	viaRegistry, failure := deleteScriptWithRegistryFallback(ctx, client, scriptID, configID, entityID)
	if failure != nil {
		return failure, nil
	}

	successMsg := fmt.Sprintf("Script %s deleted successfully", describeScriptTarget(scriptID, entityID))
	if viaRegistry {
		successMsg += " (removed via entity registry; script was not storage-managed)"
	}
	if !waitForEntityDisappear(ctx, client, entityID) {
		successMsg += scriptDeleteVisibleWarning
	}

	return successResult(successMsg), nil
}

// deleteScriptWithRegistryFallback deletes a script via the storage-config API, falling back to
// entity-registry removal when the config API reports the resource as not found. The storage-
// config API only knows storage-managed scripts; YAML-defined or orphan-duplicate scripts
// (entity object_id differs from the storage key) 404/400 here even though the entity exists
// and is readable via get/list. Returns viaRegistry=true if the fallback path was used,
// or a non-nil failure result. An unknown outcome is reported before the not-found check: the
// delete may have been applied, and its cause text can mention "not found" (a proxy error page).
func deleteScriptWithRegistryFallback(ctx context.Context, client homeassistant.Client, scriptID, configID, entityID string) (viaRegistry bool, failure *mcp.ToolsCallResult) {
	err := client.DeleteScript(ctx, configID)
	if err == nil {
		return false, nil
	}
	if res, ok := writeOutcomeUnknownResult(scriptWriteKind, scriptActionDelete, scriptID, err); ok {
		return false, res
	}
	if !isNotFoundError(err) {
		return false, errorResult(fmt.Sprintf("Error deleting script: %v", err))
	}
	if regErr := deleteScriptViaRegistry(ctx, client, entityID); regErr != nil {
		return false, errorResult(fmt.Sprintf("Error deleting script: %v (registry fallback also failed: %v)", err, regErr))
	}
	return true, nil
}

// isNotFoundError reports whether err indicates the target resource does not exist. Covers
// both HA's 404 form ("script not found: X") and the observed 400 body
// ("unexpected status 400: {\"message\":\"Resource not found\"}") for YAML-defined/orphan
// scripts whose storage-config delete 400s instead of 404ing.
// isNotFoundError reports whether err represents a "not found" condition. Prefers the real HTTP
// status code when available (REST-origin errors carry *homeassistant.APIError) so a reverse-proxy
// 502 whose body happens to mention "not found" doesn't get misrouted into a not-found fallback
// path; falls back to the substring match for WebSocket-origin errors, which carry no status code.
// isNotFoundError reports whether err represents a "not found" condition. A clean HTTP 404
// (*homeassistant.APIError with StatusCode 404) is always treated as not-found. Otherwise falls
// back to a case-insensitive substring match on the error text - this is deliberately not
// narrowed to "status 404 only": Home Assistant's own config API returns a 400 (not 404) with
// body {"message":"Resource not found"} for YAML-defined/orphan scripts (see DeleteScript's
// registry fallback below), so a 400 whose message says "not found" must still classify as
// not-found or that fallback never fires. The trade-off is a false positive is still possible for
// a reverse-proxy error page whose body happens to mention "not found" - accepted, since narrowing
// this would silently break the YAML-defined/orphan-script registry-delete fallback described
// above instead.
func isNotFoundError(err error) bool {
	if err == nil {
		return false
	}
	var apiErr *homeassistant.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "not found")
}

// deleteScriptViaRegistry removes a script by its entity-registry entry. This is the fallback
// for scripts the storage-config DELETE API can't find (YAML-defined or orphan-duplicate
// entities whose object_id differs from the storage key). Mirrors the registry-based deletion
// path used by manage_entity delete and HybridClient.DeleteHelper.
func deleteScriptViaRegistry(ctx context.Context, client homeassistant.Client, entityID string) error {
	entries, err := client.GetEntityRegistry(ctx)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.EntityID == entityID {
			return client.RemoveEntityRegistryEntry(ctx, entityID)
		}
	}
	return fmt.Errorf("script %q not found in entity registry", entityID)
}

func (h *ScriptHandlers) handleExecute(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	scriptID, ok := args["script_id"].(string)
	if !ok || scriptID == "" {
		return errorResult("script_id is required for execute action"), nil
	}

	entityID, err := resolveScriptForExecute(ctx, client, scriptID)
	if err != nil {
		return errorResult(fmt.Sprintf("Error executing script: %v - nothing was executed", err)), nil
	}

	data := map[string]any{
		attrEntityID: entityID,
	}

	// script.turn_on reads script variables only from its "variables" key.
	if variables, ok := args["variables"].(map[string]any); ok && len(variables) > 0 {
		data["variables"] = variables
	}

	if _, err := client.CallService(ctx, "script", "turn_on", data); err != nil {
		return errorResult(fmt.Sprintf("Error executing script: %v", err)), nil
	}

	return successResult(fmt.Sprintf("Script %s executed successfully", describeScriptTarget(scriptID, entityID))), nil
}

//nolint:funlen // Patch handler
func (h *ScriptHandlers) handlePatch(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	scriptID, ok := args["script_id"].(string)
	if !ok || scriptID == "" {
		return errorResult("script_id is required for patch action"), nil
	}

	ops, errResult := parseOperations(args)
	if errResult != nil {
		return errResult, nil
	}
	attachValueOrders(ops, mcp.ArgumentOrderFromContext(ctx).Field("operations"))

	entityID, configID, current, err := h.resolveScriptForWrite(ctx, client, scriptID)
	if err != nil {
		return errorResult(fmt.Sprintf("error getting script: %v", err)), nil
	}

	dryRun, _ := args["dry_run"].(bool)
	// current.EntityID reflects the entity actually resolved above (findScriptForWrite may have
	// matched a different entity than a bare entityID guess).
	checkEntityID := resolveWriteCheckEntityID(entityID, current.EntityID)

	// The stored entry, read once: a blueprint entry is patched on it (it may have no running
	// sequence when Home Assistant could not expand the blueprint); for any other entry it is the
	// write guard of applyPatchedScriptWrite.
	entry := fetchStoredEntry(ctx, client, scriptDomain, configID)
	if _, ok := entry.blueprintRef(); ok {
		return handleBlueprintScriptPatch(ctx, client, scriptID, checkEntityID, configID, current, entry, ops, dryRun)
	}

	if current.Config == nil || len(current.Config.Sequence) == 0 {
		return errorResult(fmt.Sprintf("script %s has no configuration to patch (missing sequence)",
			describeScriptTarget(scriptID, entityID))), nil
	}

	// The running config for the post-save check (see scriptWriteNote).
	before, err := json.Marshal(current.Config)
	if err != nil {
		return errorResult(fmt.Sprintf("error encoding script config: %v", err)), nil
	}
	prev := preWriteConfig{enc: before, source: current.Config.SourceJSON()}

	configMap, err := configToMap(current.Config)
	if err != nil {
		return errorResult(fmt.Sprintf("error processing script config: %v", err)), nil
	}

	configOrder := current.Config.KeyOrder
	patchedMap, patchedOrder, resolvedOps, patchErr := applyPatchWithSemanticsOrdered(configMap, configOrder, ops)
	if patchErr != nil {
		return errorResult(fmt.Sprintf("error applying patch: %v", patchErr)), nil
	}

	if dryRun {
		preview, previewErr := dryRunPatchResult(configMap, resolvedOps, scriptDomain, scriptID, len(ops))
		if previewErr == nil && !orderedConfigEqual(configMap, configOrder, patchedMap, patchedOrder) {
			appendDryRunRefusal(preview, entry, checkEntityID, configID)
		}
		return preview, previewErr
	}

	return applyPatchedScriptWrite(ctx, client, scriptID, checkEntityID, configID,
		configMap, patchedMap, configOrder, patchedOrder, prev, entry, len(ops))
}

// applyPatchedScriptWrite writes the patched config to HA and returns the success result. It
// skips the write entirely when configMap and patchedMap encode to the same bytes in their key
// orders (configOrder, patchedOrder) — otherwise every no-op patch would trigger a needless
// reload; a pure key reorder is a real change (issue #311) — and refuses to write a
// script whose id is absent from scripts.yaml, which the config API would otherwise silently
// duplicate into an orphan entity. After the write it waits for the new config to be live
// (prev describes the config that ran before the patch). Mirrors
// applyPatchedAutomationWrite in automations.go.
func applyPatchedScriptWrite(
	ctx context.Context,
	client homeassistant.Client,
	scriptID, entityID, configID string,
	configMap, patchedMap map[string]any,
	configOrder, patchedOrder *jsonorder.Order,
	prev preWriteConfig,
	entry storedEntry,
	numOps int,
) (*mcp.ToolsCallResult, error) {
	target := describeScriptTarget(scriptID, entityID)
	if orderedConfigEqual(configMap, configOrder, patchedMap, patchedOrder) {
		return successResult(fmt.Sprintf(scriptNoChangesFormat, target)), nil
	}

	// Refuse to write a script whose id is absent from scripts.yaml, or whose stored entry
	// (entry, read by handlePatch) could not be read.
	if guardErr := storedEntryGuardError(ctx, client, entry, scriptDomain, scriptActionPatch, scriptID, entityID, configID); guardErr != nil {
		return guardErr, nil
	}

	var newConfig homeassistant.ScriptConfig
	if err := mapToStruct(patchedMap, &newConfig); err != nil {
		return errorResult(fmt.Sprintf("error parsing patched config: %v", err)), nil
	}
	// mapToStruct round-trips through json.Marshal(map), so UnmarshalJSON captured
	// the SORTED key order; restore the patched document order before writing.
	newConfig.KeyOrder = patchedOrder

	if err := client.UpdateScript(ctx, configID, newConfig); err != nil {
		return scriptSaveFailure(scriptActionPatch, scriptID, "error saving patched script", err), nil
	}

	note, err := scriptWriteNote(ctx, client, entityID, prev, newConfig)
	if err != nil {
		return errorResult(fmt.Sprintf("Script %s patched, but %v", target, err)), nil
	}
	return successResult(fmt.Sprintf("Script %s patched successfully (%d operations applied)", target, numOps) + note), nil
}

// =============================================================================
// call_service Handler (separate tool)
// =============================================================================

// callServiceReturningResponse invokes a response-type service and renders its payload.
// Smart Wait is skipped because the response path is intended for read-shaped calls,
// but HA also permits mutating services to return a response, so callers receive no
// post-mutation state confirmation on this path.
func callServiceReturningResponse(ctx context.Context, client homeassistant.Client, domain, service string, data map[string]any, format formatter.Format) (*mcp.ToolsCallResult, error) {
	targets := extractEntityTargets(data)
	response, err := client.CallServiceWithResponse(ctx, domain, service, data)
	if err != nil {
		return errorResult(fmt.Sprintf("Error calling service: %v", err)), nil
	}

	f := formatter.New(format)
	output, err := f.FormatServiceResponse(ctx, domain, service, targets, response)
	if err != nil {
		return errorResult(fmt.Sprintf("Error formatting result: %v", err)), nil
	}
	return successResult(output), nil
}

// buildServiceData merges args["data"] with the HA-standard args["target"] into a fresh map
// (the caller's maps are never modified). On a key clash target wins, matching HA core's
// service_data.update(target). It returns nil when neither is supplied, and an error when
// data or target is present but not an object. A null data counts as absent (clients often
// send null for an unset optional argument); a null target is still an error.
func buildServiceData(args map[string]any) (map[string]any, error) {
	var data map[string]any
	if rawData := args["data"]; rawData != nil {
		var ok bool
		if data, ok = rawData.(map[string]any); !ok {
			return nil, errors.New(`data must be an object (e.g. {"entity_id": "light.kitchen", "brightness": 255})`)
		}
	}

	rawTarget, hasTarget := args["target"]
	if !hasTarget {
		return maps.Clone(data), nil // nil stays nil
	}

	target, ok := rawTarget.(map[string]any)
	if !ok {
		return nil, errors.New(`target must be an object (e.g. {"entity_id": "light.kitchen"})`)
	}

	merged := make(map[string]any, len(data)+len(target))
	maps.Copy(merged, data)
	maps.Copy(merged, target)
	return merged, nil
}

func (h *ScriptHandlers) handleCallService(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	domain, ok := args["domain"].(string)
	if !ok || domain == "" {
		return errorResult("domain is required"), nil
	}

	service, ok := args["service"].(string)
	if !ok || service == "" {
		return errorResult("service is required"), nil
	}

	data, err := buildServiceData(args)
	if err != nil {
		return errorResult(err.Error()), nil
	}

	returnResponse, err := parseBoolArg(args, "return_response")
	if err != nil {
		return errorResult(err.Error()), nil
	}

	format := formatter.ParseFormat(getStringArg(args, "format"))
	if returnResponse {
		return callServiceReturningResponse(ctx, client, domain, service, data, format)
	}

	// Extract targets (always, the output names them) and snapshot state before calling the
	// service, unless the service cannot change it (a poll would only time out).
	targets := extractEntityTargets(data)
	var snapshots []entitySnapshot
	if serviceChangesTargetState(domain, service) {
		snapshots = snapshotEntities(ctx, client, targets)
	}

	stillRunning, err := callServiceWithinBudget(ctx, client, domain, service, data)
	if err != nil {
		return errorResult(fmt.Sprintf("Error calling service: %v", err)), nil
	}
	if stillRunning {
		// The budget leaves no time to poll for state changes.
		return serviceStillRunningResult(ctx, client, format, domain, service, targets, data)
	}

	// Wait for state changes and build diff summary
	diffs, allChanged := waitForStateChanges(ctx, client, snapshots)

	f := formatter.New(format)
	output, err := f.FormatServiceSuccess(ctx, domain, service, targets, data)
	if err != nil {
		return errorResult(fmt.Sprintf("Error formatting result: %v", err)), nil
	}

	if format == formatter.FormatJSON {
		res, err := serviceSuccessJSON(output, diffs, !allChanged)
		if err != nil {
			return errorResult(fmt.Sprintf("Error formatting result: %v", err)), nil
		}
		return res, nil
	}
	return successResult(output + formatStateDiffs(diffs, !allChanged)), nil
}

// stateChangeJSON is one confirmed state change in call_service's json output.
type stateChangeJSON struct {
	EntityID string `json:"entity_id"`
	OldState string `json:"old_state"`
	NewState string `json:"new_state"`
}

// serviceSuccessJSON keeps call_service's json result one JSON document: confirmed state
// changes become its state_changes field, unconfirmed ones a separate WARNING block.
func serviceSuccessJSON(output string, diffs []stateDiff, timedOut bool) (*mcp.ToolsCallResult, error) {
	var changes []stateChangeJSON
	var unconfirmed []string
	for _, d := range diffs {
		if d.Changed {
			changes = append(changes, stateChangeJSON{EntityID: d.EntityID, OldState: d.OldState, NewState: d.NewState})
		} else {
			unconfirmed = append(unconfirmed, d.EntityID)
		}
	}

	if len(changes) > 0 {
		dec := json.NewDecoder(strings.NewReader(output))
		dec.UseNumber() // keep large integers in the service data exact
		var doc map[string]any
		if err := dec.Decode(&doc); err != nil {
			return nil, fmt.Errorf("decoding service result: %w", err)
		}
		doc["state_changes"] = changes
		body, err := json.Marshal(doc)
		if err != nil {
			return nil, fmt.Errorf("encoding service result: %w", err)
		}
		output = string(body)
	}

	var warning string
	if timedOut && len(unconfirmed) > 0 {
		warning = "state change not confirmed within timeout for: " + strings.Join(unconfirmed, ", ")
	}
	return appendResultWarning(successResult(output), warning), nil
}

// extractEntityTargets extracts entity IDs from the data map.
// Handles: string, []any, []string formats for data["entity_id"].
func extractEntityTargets(data map[string]any) []string {
	if data == nil {
		return []string{}
	}

	entityIDVal, ok := data[attrEntityID]
	if !ok {
		return []string{}
	}

	// Handle string
	if entityID, ok := entityIDVal.(string); ok {
		if entityID != "" {
			return []string{entityID}
		}
		return []string{}
	}

	// Handle []string
	if entityIDs, ok := entityIDVal.([]string); ok {
		result := make([]string, 0, len(entityIDs))
		for _, id := range entityIDs {
			if id != "" {
				result = append(result, id)
			}
		}
		return result
	}

	// Handle []any
	if entityIDs, ok := entityIDVal.([]any); ok {
		result := make([]string, 0, len(entityIDs))
		for _, id := range entityIDs {
			if strID, ok := id.(string); ok && strID != "" {
				result = append(result, strID)
			}
		}
		return result
	}

	return []string{}
}

//nolint:funlen // Patch handler
