// Package handlers provides MCP tool handlers for Home Assistant operations.
package handlers

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/zorak1103/ha-mcp/internal/handlers/formatter"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/jsonorder"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// Automation action constants.
const (
	automationActionList     = "list"
	automationActionGet      = "get"
	automationActionCreate   = "create"
	automationActionUpdate   = "update"
	automationActionDelete   = "delete"
	automationActionToggle   = "toggle"
	automationActionTrigger  = "trigger"
	automationActionCoverage = "coverage"
	automationActionPatch    = "patch"
	automationActionSchema   = "schema"
)

// automationNoChangesFormat is the message of an update or patch that changes nothing, so it
// skips the write (%s: the automation as the caller named it).
const automationNoChangesFormat = "Automation '%s': no changes detected, skipping write (reload and for: timer reset avoided)"

// automationIDListHint tells a caller who passed no automation where to find one.
const automationIDListHint = "Use 'list' action to find IDs (shown in [brackets])"

// automationForTimerReloadWarning is appended to patch/update success messages when the
// automation has triggers with a "for:" duration. ha-mcp issues no reload after a save, but HA's
// own post-save reload resets the timer: Home Assistant reloads the edited automation by its id
// after every config write, which tears down its trigger runtime state (including any in-flight
// "for:" timer), and a state trigger's "for:" countdown only starts on a state transition, so it
// cannot be resumed. Other automations are not reloaded. The warning also applies when the new
// config was not live yet when the call returned (reloadPending), since that reload still comes.
// If the monitored entity is already in the target state, no new transition occurs and the timer
// never re-fires — leaving actuators stuck until the next full state cycle.
const automationForTimerReloadWarning = " (warning: saving reloads the automation in Home Assistant, " +
	"which resets any in-flight 'for:' trigger timer; if the monitored entity is already in the " +
	"target state the trigger will not re-fire until the next state transition — verify dependent " +
	"actuators after this change)"

// automationLoadFailedWarning is appended to update/patch success messages when the saved config
// became the running one but the automation entity is unavailable: Home Assistant could not load
// it (usually a validation error). The write itself succeeded.
const automationLoadFailedWarning = " (warning: saved, but Home Assistant could not load the new config - the automation is unavailable; check the Home Assistant log for the validation error)"

// automationDeleteVisibleWarning is appended to a delete success message when the entity is still
// readable after the wait: HA drops it on its own after a storage delete, no reload is issued.
const automationDeleteVisibleWarning = " (warning: automation entity may still be visible; Home Assistant removes it on its own shortly after the delete - if it persists, call automation.reload)"

// automationReloadPendingWarning is appended to update/patch success messages when the poll of
// automation/config ended (call budget or Smart Wait bound reached) before the new config was
// live. Nothing is known to have failed: Home Assistant reloads an automation after every config
// write on its own, so the new config normally becomes live a moment later.
const automationReloadPendingWarning = " (warning: saved, but Home Assistant had not finished reloading the " +
	"automation when this call returned; it reloads it after every save on its own, so a get in the " +
	"next seconds may still show the previous config)"

// automationOrderOnlyWarning is appended to update/patch success messages when the written config
// differs from the running one only in key order. Home Assistant compares configs as dicts (key
// order ignored) before it replaces an automation, both after a save and on automation.reload, so
// the previous order keeps running until Home Assistant restarts; no reload happens, so no for:
// timer is reset either.
const automationOrderOnlyWarning = " (warning: saved, but the change only reorders keys; Home Assistant " +
	"compares configs without key order, so neither its post-save reload nor automation.reload applies " +
	"it - the automation keeps running the previous order until Home Assistant restarts)"

// automationReloadNote returns the warning text for the outcome of waiting on a saved config. A
// config Home Assistant could not load carries only the load-failed warning. A pending one adds
// the for: timer warning when relevant, because Home Assistant's own reload after the save
// resets the timer too. A live config only needs the for: timer warning.
func automationReloadNote(outcome reloadOutcome, hasForTimer bool) string {
	switch outcome {
	case reloadFailed:
		return automationLoadFailedWarning
	case reloadPending:
		if hasForTimer {
			return automationReloadPendingWarning + automationForTimerReloadWarning
		}
		return automationReloadPendingWarning
	case reloadDone:
		if hasForTimer {
			return automationForTimerReloadWarning
		}
	}
	return ""
}

// manualOnlyTrigger is a placeholder trigger for manual-only automations.
var manualOnlyTrigger = []any{
	map[string]any{"trigger": "event", "event_type": "ha_mcp_manual_only_placeholder"},
}

// triggersHaveForTimer reports whether any trigger in the slice defines a non-empty "for:" duration.
// Both string form ("00:15:00") and map form ({"minutes": 15}) are accepted.
// A for: duration means that HA resets an active countdown whenever the automation reloads,
// which happens on every config write — even a no-op write.
func triggersHaveForTimer(triggers []any) bool {
	for _, t := range triggers {
		tm, ok := t.(map[string]any)
		if !ok {
			continue
		}
		switch v := tm["for"].(type) {
		case string:
			if v != "" {
				return true
			}
		case map[string]any:
			if len(v) > 0 {
				return true
			}
		}
	}
	return false
}

// resolveAutomationTriggers resolves trigger array from args, returning placeholder for empty arrays.
// Returns (triggers, autoFilled) where autoFilled indicates if placeholder was used.
func resolveAutomationTriggers(args map[string]any) ([]any, bool) {
	trigger, provided := args["trigger"].([]any)
	if !provided {
		return nil, false
	}
	if len(trigger) == 0 {
		return manualOnlyTrigger, true
	}
	return trigger, false
}

// AutomationHandlers provides MCP tool handlers for automation operations.
type AutomationHandlers struct{}

// NewAutomationHandlers creates a new AutomationHandlers instance.
func NewAutomationHandlers() *AutomationHandlers {
	return &AutomationHandlers{}
}

// RegisterTools registers the consolidated manage_automation tool with the registry.
func (h *AutomationHandlers) RegisterTools(registry *mcp.Registry) {
	registry.RegisterTool(h.manageAutomationTool(), h.handleManageAutomation)
}

// =============================================================================
// Tool Definition
// =============================================================================

//nolint:funlen // Tool schema definition
func (h *AutomationHandlers) manageAutomationTool() mcp.Tool {
	return mcp.Tool{
		Name: "manage_automation",
		Description: `Manage Home Assistant automations - list, get, create, update, delete, toggle, trigger, or analyze coverage.

Actions:
- list: List automations (optional filters: state, alias, entity_id; supports verbose, limit, cursor)
- get: Get details of a specific automation (requires automation_id or entity_id 'automation.<id>')
- create: Create a new automation (requires alias, trigger, automation_action; trigger=[] for manual-only)
- update: Update an existing automation (requires automation_id or entity_id 'automation.<id>'); fields not passed are kept. variables replaces the whole block ({} or null removes it). On an automation that uses a blueprint only alias, description, mode, max and the use_blueprint inputs can change (trigger, condition, action and variables are refused)
- delete: Delete an automation (requires automation_id or entity_id 'automation.<id>')
- toggle: Enable or disable an automation (requires automation_id or entity_id 'automation.<id>', enabled)
- trigger: Run an automation now and return the new run's run_id, state and outcome (requires automation_id or entity_id 'automation.<id>'; optional skip_condition, default true = conditions skipped). Use manage_trace action=get automation_id=<id> run_id=<run_id> for the full trace
- coverage: Analyze which areas/entities lack automation coverage
- patch: Apply RFC 6902 JSON Patch operations (requires automation_id or entity_id 'automation.<id>', operations). On an automation that uses a blueprint the paths address its stored entry, e.g. /alias or /use_blueprint/input/<name>, not the expanded configuration
- schema: Return reference for all valid trigger, condition, and action types with required/optional fields

Trigger shape: legacy types (state, numeric_state, ...) use flat keys (entity_id, for); purpose-specific triggers (e.g. power.crossed_threshold) use trigger/target/options. get returns the stored shape; write the shape that matches each trigger's type. See action=schema.`,
		InputSchema: mcp.JSONSchema{
			Type:        "object",
			Description: "Automation management operation",
			Properties: map[string]mcp.JSONSchema{
				"action": {
					Type:        "string",
					Description: "Operation to perform: list, get, create, update, delete, toggle, trigger, coverage, patch, schema",
					Enum:        []string{"list", "get", "create", "update", "delete", "toggle", automationActionTrigger, automationActionCoverage, "patch", "schema"},
				},
				"automation_id": {
					Type:        "string",
					Description: "Automation identifier. For create: optional config/storage ID (e.g. 'my_automation') — controls the REST API key, not the entity_id (HA always derives entity_id from the slugified alias). Useful when you need a stable config ID independent of the display name. For other actions: accepts the entity ID (automation.xyz) or config.id (UUID); get also accepts an alias/friendly_name (case-insensitive partial match); update/patch/delete also accept a friendly name equal to exactly one automation's (case-insensitive, no partial match: a fragment or a shared name is refused with candidates); toggle/trigger take an exact entity_id or config id (no alias). Required for get/update/delete/toggle/trigger/patch unless entity_id is given; if both are given they must name the same automation (matched by entity_id, slug or config id, never alias).",
				},
				"alias": {
					Type:        "string",
					Description: "Human-readable name for the automation (required for create, filter for list). This becomes the display name unless overridden by a registry custom name set via manage_entity(name=). Registry name takes precedence over alias.",
				},
				"description": {
					Type:        "string",
					Description: "Description of what the automation does",
				},
				"trigger": {
					Type:        "array",
					Description: "Triggers that start the automation (required for create; pass empty array [] for manual-only). Use action=schema to see all trigger types with required/optional fields.",
					Items:       &mcp.JSONSchema{Type: "object"},
				},
				"condition": {
					Type:        "array",
					Description: "Optional conditions that must be met before actions execute. Use action=schema to see all condition types with required/optional fields.",
					Items:       &mcp.JSONSchema{Type: "object"},
				},
				"automation_action": {
					Type:        "array",
					Description: "Actions to perform when triggered (required for create). Use action=schema to see all action types with required/optional fields.",
					Items:       &mcp.JSONSchema{Type: "object"},
				},
				"mode": {
					Type:        "string",
					Description: "Automation mode: single, restart, queued, parallel",
					Enum:        []string{"single", "restart", "queued", "parallel"},
				},
				"max": {
					Type:        "integer",
					Description: "Concurrent run limit (minimum 1, HA default 10). Only applies when mode is 'parallel' or 'queued'.",
				},
				"variables": {
					Type:        schemaTypeObject,
					Description: "Top-level automation variables, rendered by Home Assistant in key order (a later variable can reference an earlier one). On create it sets the block. On update it replaces the whole existing block; {} or null removes it; omit to keep the existing block.",
				},
				"enabled": {
					Type:        "boolean",
					Description: "Whether the automation should be enabled (for toggle action)",
				},
				"skip_condition": {
					Type:        "boolean",
					Description: "For trigger action only: whether Home Assistant skips the automation's conditions. Defaults to true (HA's own default) and is only sent when supplied; pass false to evaluate the conditions.",
				},
				"state": {
					Type:        "string",
					Description: "Filter by state: 'on' (enabled), 'off' (disabled) (for list action)",
				},
				attrEntityID: {
					Type:        "string",
					Description: "For list: filter by an entity the automation uses. For get/update/delete/toggle/trigger/patch: alias of automation_id; must be 'automation.<id>'.",
				},
				"verbose": {
					Type:        "boolean",
					Description: "If true, return full details including configuration (for list action)",
				},
				"limit": {
					Type:        "integer",
					Description: "Maximum number of automations to return (for list action, max 1000)",
				},
				"offset": paginationOffsetSchema(),
				"cursor": {
					Type:        "string",
					Description: "Pagination cursor from previous response (for list action)",
				},
				"format":     formatParamSchema("action=schema always returns JSON."),
				"operations": patchOperationsSchema(),
				"dry_run":    dryRunSchema(),
			},
			Required: []string{"action"},
		},
	}
}

// =============================================================================
// Main Handler
// =============================================================================

func (h *AutomationHandlers) handleManageAutomation(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
) (*mcp.ToolsCallResult, error) {
	action, _ := args["action"].(string)
	if action == "" {
		return errorResult("action is required"), nil
	}

	switch action {
	case automationActionList:
		return h.handleList(ctx, client, args)
	case automationActionGet:
		return h.handleGet(ctx, client, args)
	case automationActionCreate:
		return h.handleCreate(ctx, client, args)
	case automationActionUpdate:
		return h.handleUpdate(ctx, client, args)
	case automationActionDelete:
		return h.handleDelete(ctx, client, args)
	case automationActionToggle:
		return h.handleToggle(ctx, client, args)
	case automationActionTrigger:
		return h.handleTrigger(ctx, client, args)
	case automationActionCoverage:
		return h.handleCoverage(ctx, client, args)
	case automationActionPatch:
		return h.handlePatch(ctx, client, args)
	case automationActionSchema:
		return h.handleSchema()
	default:
		return errorResult(fmt.Sprintf("invalid action: %s (must be list, get, create, update, delete, toggle, trigger, coverage, patch, or schema)", action)), nil
	}
}

// =============================================================================
// Action Handlers
// =============================================================================

func (h *AutomationHandlers) handleList(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	filters, err := parseAutomationFilters(args)
	if err != nil {
		return errorResult(err.Error()), nil
	}

	automations, err := client.ListAutomations(ctx)
	if err != nil {
		return errorResult(fmt.Sprintf("Error listing automations: %v", err)), nil
	}

	verbose, _ := args["verbose"].(bool)
	format := formatter.ParseFormat(getString(args, "format"))

	filterResult := applyAutomationFilters(ctx, client, automations, filters)
	sortAutomationsByEntityID(filterResult.automations)

	filtersMap := buildAutomationFiltersMap(filters)
	paginationParams, err := ParsePaginationParams(args, filtersMap)
	if err != nil {
		return errorResult(fmt.Sprintf("error parsing pagination parameters: %v", err)), nil
	}

	paginated := ApplyPagination(filterResult.automations, paginationParams)
	// Configs cover the full requested page, so a budgeted JSON page that
	// shrinks renders from them without fetching again.
	configs := ensureAutomationConfigs(ctx, client, filterResult.configs, paginated.Items, format, verbose)

	// For JSON format with pagination, wrap in pagination response
	if format == formatter.FormatJSON && paginationParams.Limit > 0 {
		return formatJSONPaginatedAutomations(ctx, client, filterResult.automations, paginationParams, configs, verbose)
	}

	f := formatter.NewAutomationFormatter(format)
	opts := formatter.AutomationListOptions{Verbose: verbose, Limit: paginationParams.Limit}

	output, err := f.FormatList(ctx, paginated.Items, configs, opts)
	if err != nil {
		return errorResult(fmt.Sprintf("Error formatting automations: %v", err)), nil
	}

	// For natural format, include pagination info in text
	if format == formatter.FormatNatural && paginated.Pagination.HasMore {
		output += formatNaturalPaginationNote(paginated)
	}

	return successResult(output), nil
}

// sortAutomationsByEntityID sorts automations by entity_id for stable pagination.
func sortAutomationsByEntityID(automations []homeassistant.Automation) {
	slices.SortFunc(automations, func(a, b homeassistant.Automation) int {
		return cmp.Compare(a.EntityID, b.EntityID)
	})
}

// ensureAutomationConfigs loads configs if needed for formatting.
func ensureAutomationConfigs(ctx context.Context, client homeassistant.Client,
	existingConfigs map[string]*homeassistant.AutomationConfig, items []homeassistant.Automation,
	format formatter.Format, verbose bool) map[string]*homeassistant.AutomationConfig {
	if existingConfigs == nil && (format == formatter.FormatNatural || verbose) {
		return fetchAutomationConfigs(ctx, client, items)
	}
	return existingConfigs
}

// formatJSONPaginatedAutomations formats a page of automations as JSON with
// pagination, shrunk to the context's JSON byte budget. In verbose mode,
// configs must already hold the requested page's configs (non-nil), so the
// render probes never call Home Assistant.
func formatJSONPaginatedAutomations(ctx context.Context, client homeassistant.Client,
	automations []homeassistant.Automation, params PaginationParams,
	configs map[string]*homeassistant.AutomationConfig, verbose bool) (*mcp.ToolsCallResult, error) {
	render := func(page PaginatedResponse[homeassistant.Automation]) ([]byte, error) {
		var items []byte
		var err error
		if verbose {
			items, err = buildVerboseAutomationOutput(ctx, client, page.Items, configs)
		} else {
			items, err = buildCompactAutomationOutput(page.Items)
		}
		if err != nil {
			return nil, err
		}
		return buildPaginatedAutomationResponse(page, items), nil
	}
	_, out, err := ApplyBudgetedPagination(automations, params, mcp.JSONResponseBudgetFromContext(ctx), render)
	if err != nil {
		return errorResult(fmt.Sprintf("Error formatting automations: %v", err)), nil
	}
	return successResult(string(out)), nil
}

// formatNaturalPaginationNote formats pagination note for natural output.
func formatNaturalPaginationNote(paginated PaginatedResponse[homeassistant.Automation]) string {
	return fmt.Sprintf("\n\nShowing %d of %d. Use cursor '%s' to see more.",
		len(paginated.Items), paginated.Pagination.Total, safeDeref(paginated.Pagination.NextCursor))
}

func (h *AutomationHandlers) handleGet(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	automationID, errResult := resolveAutomationTarget(ctx, client, automationActionGet, automationIDListHint, args)
	if errResult != nil {
		return errResult, nil
	}

	_, configID := normalizeAutomationID(automationID)

	automation, err := client.GetAutomation(ctx, configID)
	if err != nil {
		automation, err = h.findAutomationByID(ctx, client, automationID)
		if err != nil {
			return errorResult(fmt.Sprintf("Error getting automation: %v", err)), nil
		}
	}

	filled := withAutomationRuntimeState(ctx, client, *automation)
	if automation.Config != nil {
		filled.UseBlueprint = storedBlueprintRef(ctx, client, "automation", automation.Config.ID)
	}

	format := formatter.ParseFormat(getString(args, "format"))
	f := formatter.NewAutomationFormatter(format)

	output, err := f.FormatDetail(ctx, filled)
	if err != nil {
		return errorResult(fmt.Sprintf("Error formatting automation: %v", err)), nil
	}

	return successResult(output), nil
}

func (h *AutomationHandlers) handleCreate(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	variables, _, err := parseVariablesArg(args)
	if err != nil {
		return errorResult(err.Error()), nil
	}

	alias, _ := args["alias"].(string)
	if alias == "" {
		return errorResult("alias is required for create action"), nil
	}

	trigger, autoFilled := resolveAutomationTriggers(args)
	if trigger == nil {
		return errorResult("trigger is required for create action (pass empty array [] for manual-only automations)"), nil
	}

	automationAction, actionErr := createActions(args)
	if actionErr != "" {
		return errorResult(actionErr), nil
	}

	var id string
	if explicitID, ok := args["automation_id"].(string); ok && explicitID != "" {
		_, id = normalizeAutomationID(explicitID)
		if !isValidSlugID(id) {
			return errorResult("automation_id must contain only lowercase letters (a-z), digits, and underscores"), nil
		}
	} else {
		id = generateAutomationID(alias)
	}

	config := homeassistant.AutomationConfig{
		ID:          id,
		Alias:       alias,
		Description: getString(args, "description"),
		Triggers:    trigger,
		Conditions:  getSlice(args, "condition"),
		Actions:     automationAction,
		Mode:        getString(args, "mode"),
		Max:         getInt(args, "max"),
		Variables:   variables,
	}
	config.KeyOrder = automationArgsOrder(nil, mcp.ArgumentOrderFromContext(ctx), args, autoFilled)

	if err = client.CreateAutomation(ctx, config); err != nil {
		return automationSaveFailure(automationActionCreate, id, "Error creating automation", err), nil
	}

	// Home Assistant reloads the new automation after the write on its own; wait for its entity.
	// HA derives the entity_id from the alias; the alias-based guess is reported only when the
	// entity is not listed yet.
	entityID, appeared := waitForCreatedAutomation(ctx, client, id)
	if !appeared {
		entityID = "automation." + generateAutomationID(alias)
	}
	successMsg := fmt.Sprintf("Automation '%s' created successfully (entity_id: %s, config_id: %s)", alias, entityID, id)
	if autoFilled {
		successMsg += " (manual-only: placeholder trigger inserted)"
	}
	if !appeared {
		successMsg += " (warning: automation entity not yet visible, Home Assistant has not loaded it yet)"
	}

	return successResult(successMsg), nil
}

// waitForCreatedAutomation polls ListAutomations at once and then every PollInterval (bounded by
// postWritePollerConfig and ctx) until it lists an automation whose config id is configID, and
// returns that automation's entity_id. The entity is found by config id because Home Assistant's
// slugify of the alias differs from generateAutomationID's guess for many aliases (':', '.', '/'
// become '_' there, are dropped here). List errors mean "keep polling".
func waitForCreatedAutomation(ctx context.Context, client homeassistant.Client, configID string) (string, bool) {
	var entityID string
	found := pollUntil(ctx, postWritePollerConfig(ctx), func(pollCtx context.Context) bool {
		automations, err := client.ListAutomations(pollCtx)
		if err != nil {
			return false
		}
		for _, auto := range automations {
			if auto.ConfigID == configID && auto.EntityID != "" {
				entityID = auto.EntityID
				return true
			}
		}
		return false
	})
	return entityID, found
}

// automationSaveFailure builds the error result of a failed create, update or
// patch write: the unknown-outcome message when the write may have been
// applied, otherwise "<prefix>: <err>" with the usual enrichment.
func automationSaveFailure(action, automationID, prefix string, err error) *mcp.ToolsCallResult {
	if res, ok := writeOutcomeUnknownResult(automationWriteKind, action, automationID, err); ok {
		return res
	}
	return errorResult(enrichAutomationError(fmt.Sprintf("%s: %v", prefix, err), err))
}

// createActions reads the actions of a create call, supporting both
// "automation_action" and the legacy "action" for backwards compatibility. It
// returns a non-empty error message when they are missing or empty.
func createActions(args map[string]any) ([]any, string) {
	automationAction, ok := args["automation_action"].([]any)
	if !ok {
		automationAction, ok = args["action"].([]any)
	}
	if !ok {
		return nil, "automation_action is required for create action"
	}
	if len(automationAction) == 0 {
		return nil, "automation_action must contain at least one action"
	}
	return automationAction, ""
}

func (h *AutomationHandlers) handleUpdate(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	if _, _, err := parseVariablesArg(args); err != nil {
		return errorResult(err.Error()), nil
	}

	automationID, errResult := resolveAutomationTarget(ctx, client, automationActionUpdate, automationIDListHint, args)
	if errResult != nil {
		return errResult, nil
	}

	entityID, _ := normalizeAutomationID(automationID)

	// A write resolves its target exactly (issue #438): never through findAutomationByID's substring match.
	current, err := resolveAutomationForWrite(ctx, client, automationID)
	if err != nil {
		return errorResult(fmt.Sprintf("Error getting current automation: %v", err)), nil
	}
	// The REST id comes from the resolved automation only, never from the typed input.
	actualConfigID, err := automationWriteConfigID(current)
	if err != nil {
		return errorResult(fmt.Sprintf("Error getting current automation: %v", err)), nil
	}

	// current.EntityID reflects the entity actually resolved above (an exact friendly name or
	// config id names a different entity than a bare entityID guess).
	checkEntityID := resolveWriteCheckEntityID(entityID, current.EntityID)

	// The stored entry, read once: a blueprint entry is written from it (the running config is
	// the expansion, without use_blueprint); for any other entry it is the write guard below.
	entry := fetchStoredEntry(ctx, client, automationDomain, actualConfigID)
	if _, ok := entry.blueprintRef(); ok {
		return handleBlueprintAutomationUpdate(ctx, client, automationID, checkEntityID, actualConfigID, current, entry, args)
	}

	if current.Config == nil {
		current.Config = &homeassistant.AutomationConfig{ID: actualConfigID}
	}
	// The running config's encoding, taken before applyAutomationUpdateOrdered mutates it: the
	// post-save poll compares automation/config against it.
	before, err := json.Marshal(current.Config)
	if err != nil {
		return errorResult(fmt.Sprintf("Error encoding current automation: %v", err)), nil
	}
	prev := preWriteConfig{enc: before, source: current.Config.SourceJSON()}

	// Detect no-op updates on the ordered encoding: no-op writes cause a needless
	// HA reload that resets in-flight "for:" trigger timers.
	if !applyAutomationUpdateOrdered(ctx, current.Config, args) {
		return successResult(fmt.Sprintf(automationNoChangesFormat, automationID)), nil
	}

	// Refuse to write an automation whose id is not present in automations.yaml (the config API
	// silently creates a duplicate orphan entity instead of updating the existing one), or whose
	// stored entry could not be read.
	if guardErr := storedEntryGuardError(ctx, client, entry, automationDomain, automationActionUpdate, automationID, checkEntityID, actualConfigID); guardErr != nil {
		return guardErr, nil
	}

	if err = client.UpdateAutomation(ctx, actualConfigID, *current.Config); err != nil {
		return automationSaveFailure(automationActionUpdate, automationID, "Error updating automation", err), nil
	}

	note, err := automationWriteNote(ctx, client, checkEntityID, actualConfigID, prev, current.Config, triggersHaveForTimer(current.Config.Triggers))
	if err != nil {
		return errorResult(fmt.Sprintf("Automation '%s' updated, but %v", automationID, err)), nil
	}
	return successResult(fmt.Sprintf("Automation '%s' updated successfully", automationID) +
		keptKeysNote(current.Config, automationOwnedKeys, variablesReplaced(args)...) + note), nil
}

// automationWriteNote waits until Home Assistant's own post-save reload made cfg (saved under
// configID) the running config of entityID (see waitForSavedConfig) and returns the warning text
// for the outcome. prev describes the config that ran before the write. A write whose stored
// config equals the running raw config as a dict skips the wait and returns
// automationOrderOnlyWarning: Home Assistant does not replace the automation then, so the new key
// order never goes live without a restart. Only encoding cfg can fail.
func automationWriteNote(
	ctx context.Context,
	client homeassistant.Client,
	entityID, configID string,
	prev preWriteConfig,
	cfg *homeassistant.AutomationConfig,
	hasForTimer bool,
) (string, error) {
	written, err := automationStoredJSON(*cfg, configID)
	if err != nil {
		return "", fmt.Errorf("encoding the saved config for the post-save check failed: %w", err)
	}
	if savedOrderOnly(prev.source, written) {
		return automationOrderOnlyWarning, nil
	}
	outcome := waitForSavedConfig(ctx, client, entityID, automationConfigFetcher(client, entityID), prev.enc, written)
	return automationReloadNote(outcome, hasForTimer), nil
}

// automationStoredJSON encodes the config Home Assistant stores for a save of cfg under configID:
// the client posts cfg with its id defaulted to configID, and Home Assistant stores the body as is.
func automationStoredJSON(cfg homeassistant.AutomationConfig, configID string) ([]byte, error) {
	if cfg.ID == "" {
		cfg.ID = configID
	}
	return json.Marshal(cfg)
}

func (h *AutomationHandlers) handleDelete(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	automationID, errResult := resolveAutomationTarget(ctx, client, automationActionDelete, automationIDListHint, args)
	if errResult != nil {
		return errResult, nil
	}

	// Resolve the target exactly (issue #438) and take its REST id from the resolved automation only.
	current, err := resolveAutomationForWrite(ctx, client, automationID)
	if err != nil {
		return errorResult(fmt.Sprintf("Error getting automation for deletion: %v", err)), nil
	}
	deleteID, err := automationWriteConfigID(current)
	if err != nil {
		return errorResult(fmt.Sprintf("Error getting automation for deletion: %v", err)), nil
	}

	if err := client.DeleteAutomation(ctx, deleteID); err != nil {
		if res, ok := writeOutcomeUnknownResult(automationWriteKind, automationActionDelete, automationID, err); ok {
			return res, nil
		}
		return errorResult(fmt.Sprintf("Error deleting automation: %v", err)), nil
	}

	// current.EntityID is set by resolveAutomationForWrite; the typed input
	// (alias, UUID) only normalizes to a usable entity ID when it already is one.
	entityID := current.EntityID
	if entityID == "" {
		entityID, _ = normalizeAutomationID(automationID)
	}
	successMsg := fmt.Sprintf("Automation '%s' deleted successfully", automationID)
	if !waitForEntityDisappear(ctx, client, entityID) {
		successMsg += automationDeleteVisibleWarning
	}

	return successResult(successMsg), nil
}

func (h *AutomationHandlers) handleToggle(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	automationID, errResult := resolveAutomationTarget(ctx, client, automationActionToggle, automationIDListHint, args)
	if errResult != nil {
		return errResult, nil
	}

	enabled, ok := args["enabled"].(bool)
	if !ok {
		return errorResult("enabled is required for " + automationActionToggle + " action"), nil
	}

	// HA ignores automation.turn_on/turn_off for an unknown entity_id, so building
	// "automation.<input>" would report success for a config id whose slug differs.
	entityID, err := resolveAutomationEntityID(ctx, client, automationID)
	if err != nil {
		return errorResult(fmt.Sprintf("Cannot toggle automation: %v. Use 'list' action to find IDs", err)), nil
	}

	if err := client.ToggleAutomation(ctx, entityID, enabled); err != nil {
		return errorResult(fmt.Sprintf("Error toggling automation: %v", err)), nil
	}

	state := "enabled"
	if !enabled {
		state = "disabled"
	}

	return successResult(fmt.Sprintf("Automation '%s' %s successfully", entityID, state)), nil
}

//nolint:funlen // Patch handler
func (h *AutomationHandlers) handlePatch(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	automationID, errResult := resolveAutomationTarget(ctx, client, automationActionPatch, automationIDListHint, args)
	if errResult != nil {
		return errResult, nil
	}

	ops, errResult := parseOperations(args)
	if errResult != nil {
		return errResult, nil
	}
	attachValueOrders(ops, mcp.ArgumentOrderFromContext(ctx).Field("operations"))

	entityID, _ := normalizeAutomationID(automationID)

	current, err := resolveAutomationForWrite(ctx, client, automationID)
	if err != nil {
		return errorResult(fmt.Sprintf("error getting automation: %v", err)), nil
	}
	dryRun, _ := args["dry_run"].(bool)
	// current.EntityID reflects the entity actually resolved above (an exact friendly name or
	// config id names a different entity than a bare entityID guess).
	checkEntityID := resolveWriteCheckEntityID(entityID, current.EntityID)

	// The stored entry, read once when there is a config id to read it by: a blueprint entry is
	// patched on it; for any other entry it is the write guard of applyPatchedAutomationWrite.
	actualConfigID, idErr := automationWriteConfigID(current)
	var entry storedEntry
	if idErr == nil {
		entry = fetchStoredEntry(ctx, client, automationDomain, actualConfigID)
		if _, ok := entry.blueprintRef(); ok {
			return handleBlueprintAutomationPatch(ctx, client, automationID, checkEntityID, actualConfigID, current, entry, ops, dryRun)
		}
	}

	if current.Config == nil {
		current.Config = &homeassistant.AutomationConfig{ID: current.ConfigID}
	}
	// The running config for the post-save check (see automationWriteNote).
	before, err := json.Marshal(current.Config)
	if err != nil {
		return errorResult(fmt.Sprintf("error encoding automation config: %v", err)), nil
	}
	prev := preWriteConfig{enc: before, source: current.Config.SourceJSON()}

	configMap, err := configToMap(current.Config)
	if err != nil {
		return errorResult(fmt.Sprintf("error processing automation config: %v", err)), nil
	}

	configOrder := current.Config.KeyOrder
	patchedMap, patchedOrder, resolvedOps, patchErr := applyPatchWithSemanticsOrdered(configMap, configOrder, ops)
	if patchErr != nil {
		return errorResult(fmt.Sprintf("error applying patch: %v", patchErr)), nil
	}

	if dryRun {
		return dryRunPatchResult(configMap, resolvedOps, "automation", automationID, len(ops))
	}

	// Checked after the dry run on purpose: a dry run writes nothing, so it still serves a YAML
	// automation without an id (to get the patched config to paste into its source file).
	if idErr != nil {
		return errorResult(fmt.Sprintf("error getting automation: %v", idErr)), nil
	}

	return applyPatchedAutomationWrite(ctx, client, automationID, checkEntityID, actualConfigID,
		configMap, patchedMap, configOrder, patchedOrder, current.Config.Triggers, prev, entry, len(ops))
}

// applyPatchedAutomationWrite writes the patched config to HA and returns the success result.
// It skips the write entirely when configMap and patchedMap encode to the same bytes in their
// key orders (configOrder, patchedOrder): every write to /api/config/automation/config/{id}
// causes HA to reload the automation, discarding any in-flight "for:" trigger timers — so a
// no-op write must never reach the REST API. A pure key reorder is NOT a no-op (it is how a
// config whose variables order was destroyed gets repaired, issue #311).
// When the write does happen, it waits for the new config to be live (prev describes the config
// that ran before the patch) and the success message carries the outcome's warnings, including a
// for: timer warning when relevant.
func applyPatchedAutomationWrite(
	ctx context.Context,
	client homeassistant.Client,
	automationID, entityID, actualConfigID string,
	configMap, patchedMap map[string]any,
	configOrder, patchedOrder *jsonorder.Order,
	oldTriggers []any,
	prev preWriteConfig,
	entry storedEntry,
	numOps int,
) (*mcp.ToolsCallResult, error) {
	if orderedConfigEqual(configMap, configOrder, patchedMap, patchedOrder) {
		return successResult(fmt.Sprintf(automationNoChangesFormat, automationID)), nil
	}

	// Refuse to write an automation whose id is not present in automations.yaml (the config API
	// silently creates a duplicate orphan entity instead of updating it), or whose stored entry
	// (entry, read by handlePatch) could not be read.
	if guardErr := storedEntryGuardError(ctx, client, entry, automationDomain, automationActionPatch, automationID, entityID, actualConfigID); guardErr != nil {
		return guardErr, nil
	}

	var newConfig homeassistant.AutomationConfig
	if err := mapToStruct(patchedMap, &newConfig); err != nil {
		return errorResult(fmt.Sprintf("error parsing patched config: %v", err)), nil
	}
	// mapToStruct round-trips through json.Marshal(map), so UnmarshalJSON captured
	// the SORTED key order; restore the patched document order before writing.
	newConfig.KeyOrder = patchedOrder

	if err := client.UpdateAutomation(ctx, actualConfigID, newConfig); err != nil {
		return automationSaveFailure(automationActionPatch, automationID, "error saving patched automation", err), nil
	}

	// Warn when either the old or the new config uses "for:" triggers — HA's post-save reload
	// resets any countdown that was already running at the moment of the write.
	hasForTimer := triggersHaveForTimer(newConfig.Triggers) || triggersHaveForTimer(oldTriggers)
	note, err := automationWriteNote(ctx, client, entityID, actualConfigID, prev, &newConfig, hasForTimer)
	if err != nil {
		return errorResult(fmt.Sprintf("Automation '%s' patched, but %v", automationID, err)), nil
	}
	return successResult(fmt.Sprintf("Automation '%s' patched successfully (%d operations applied)", automationID, numOps) + note), nil
}

// =============================================================================
// Helper Types
// =============================================================================

// compactAutomationEntry represents a minimal automation entry for compact output.
type compactAutomationEntry struct {
	EntityID      string `json:"entity_id"`
	State         string `json:"state"`
	Alias         string `json:"alias,omitempty"`
	LastTriggered string `json:"last_triggered,omitempty"`
}

// verboseAutomationEntry represents a full automation entry including configuration.
type verboseAutomationEntry struct {
	EntityID      string                          `json:"entity_id"`
	State         string                          `json:"state"`
	FriendlyName  string                          `json:"friendly_name,omitempty"`
	LastTriggered string                          `json:"last_triggered,omitempty"`
	Config        *homeassistant.AutomationConfig `json:"config,omitempty"`
}

// automationFilters holds all filter parameters for listing automations.
type automationFilters struct {
	state    string
	alias    string
	entityID string
}

// automationListResult holds processed automation list data.
type automationListResult struct {
	automations []homeassistant.Automation
	configs     map[string]*homeassistant.AutomationConfig
}

// paginatedAutomationResponse wraps automation output with pagination metadata.
type paginatedAutomationResponse struct {
	Items      json.RawMessage    `json:"items"`
	Pagination PaginationMetadata `json:"pagination"`
}

// =============================================================================
// Helper Functions
// =============================================================================

// withAutomationRuntimeState returns a copy of auto with State, FriendlyName and
// LastTriggered filled from one GetState call. GetAutomation (automation/config) carries no
// runtime state; it is filled here, never inside GetAutomation, because GetAutomation runs per
// poll tick and per automation in scans and each GetState is a full get_states. On a GetState
// error or a nil entity auto is returned unchanged; FriendlyName and LastTriggered are
// overwritten only by non-empty string attributes.
func withAutomationRuntimeState(ctx context.Context, client homeassistant.Client, auto homeassistant.Automation) homeassistant.Automation {
	entity, err := client.GetState(ctx, auto.EntityID)
	if err != nil || entity == nil {
		return auto
	}

	auto.State = entity.State
	if name, ok := entity.Attributes["friendly_name"].(string); ok && name != "" {
		auto.FriendlyName = name
	}
	if lastTriggered, ok := entity.Attributes["last_triggered"].(string); ok && lastTriggered != "" {
		auto.LastTriggered = lastTriggered
	}
	return auto
}

// findAutomationByID searches for an automation by various ID formats.
// Search order: entity_id, config.id (UUID), alias, friendly_name (case-insensitive partial match).
// It serves the read-only get action only and must never back a write: its substring match would
// retarget an update, patch or delete onto an automation the caller did not name (issue #438);
// writes use resolveAutomationForWrite.
func (h *AutomationHandlers) findAutomationByID(ctx context.Context, client homeassistant.Client, searchID string) (*homeassistant.Automation, error) {
	automations, err := client.ListAutomations(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list automations: %w", err)
	}

	// 1. Try as entity_id (automation.xyz)
	if strings.HasPrefix(searchID, "automation.") {
		entityID := searchID
		for _, auto := range automations {
			if auto.EntityID == entityID {
				autoID := strings.TrimPrefix(auto.EntityID, "automation.")
				return client.GetAutomation(ctx, autoID)
			}
		}
	}

	// 2. Try as config.id (UUID)
	if found, err := findAutomationByConfigID(ctx, client, automations, searchID); found != nil || err != nil {
		return found, err
	}

	// 3. Search by alias/friendly_name (case-insensitive partial match)
	searchLower := strings.ToLower(searchID)
	for _, auto := range automations {
		autoID := strings.TrimPrefix(auto.EntityID, "automation.")
		fullAuto, getErr := fetchAutomationCandidate(ctx, client, autoID)
		if getErr != nil {
			return nil, getErr
		}
		if fullAuto == nil {
			continue
		}

		// Check Config.Alias
		if fullAuto.Config != nil &&
			strings.Contains(strings.ToLower(fullAuto.Config.Alias), searchLower) {
			return fullAuto, nil
		}

		// Check FriendlyName
		if strings.Contains(strings.ToLower(fullAuto.FriendlyName), searchLower) {
			return fullAuto, nil
		}
	}

	return nil, fmt.Errorf("automation not found: %s (tried as automation_id, entity_id, config.id, and alias/friendly_name)", searchID)
}

// fetchAutomationCandidate fetches one automation during an ID search. A nil automation with a nil
// error means the candidate is skipped; a non-nil error aborts the search (context done or failed).
func fetchAutomationCandidate(ctx context.Context, client homeassistant.Client, autoID string) (*homeassistant.Automation, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("searching automations: %w", err)
	}
	fullAuto, err := client.GetAutomation(ctx, autoID)
	if err != nil {
		if aborted := searchAborted(ctx, err); aborted != nil {
			return nil, fmt.Errorf("searching automations: %w", aborted)
		}
		return nil, nil //nolint:nilnil // nil, nil marks a skipped candidate
	}
	return fullAuto, nil
}

// findAutomationByConfigID matches searchID against config ids. Entries carrying ConfigID from
// the list are compared in memory and fetched only on a match; entries without one are fetched
// and compared on Config.ID. It returns nil, nil when nothing matches.
func findAutomationByConfigID(ctx context.Context, client homeassistant.Client, automations []homeassistant.Automation, searchID string) (*homeassistant.Automation, error) {
	for _, auto := range automations {
		if auto.ConfigID != "" && auto.ConfigID != searchID {
			continue
		}
		fullAuto, err := fetchAutomationCandidate(ctx, client, strings.TrimPrefix(auto.EntityID, "automation."))
		if err != nil {
			return nil, err
		}
		if fullAuto == nil {
			continue
		}
		if auto.ConfigID != "" || (fullAuto.Config != nil && fullAuto.Config.ID == searchID) {
			return fullAuto, nil
		}
	}
	return nil, nil //nolint:nilnil // nil, nil means no match
}

// parseAutomationFilters extracts filter parameters from args. A present
// non-string filter is an error (reported for the first one in read order),
// never "no filter".
func parseAutomationFilters(args map[string]any) (automationFilters, error) {
	var filters automationFilters
	if err := readStringFilters(args, []stringFilterField{
		{"state", &filters.state},
		{"alias", &filters.alias},
		{attrEntityID, &filters.entityID},
	}); err != nil {
		return automationFilters{}, err
	}
	return filters, nil
}

// matchesStateFilter checks if automation matches state filter.
func matchesStateFilter(auto homeassistant.Automation, stateFilter string) bool {
	return stateFilter == "" || auto.State == stateFilter
}

// matchesAliasFilter checks if automation matches alias filter (case-insensitive, partial match).
func matchesAliasFilter(auto homeassistant.Automation, aliasFilter string) bool {
	if aliasFilter == "" {
		return true
	}
	return strings.Contains(strings.ToLower(auto.FriendlyName), strings.ToLower(aliasFilter))
}

// matchesEntityIDFilter checks if automation uses the specified entity ID.
func matchesEntityIDFilter(config *homeassistant.AutomationConfig, entityIDFilter string) bool {
	if entityIDFilter == "" {
		return true
	}
	if config == nil {
		return false
	}
	return searchEntityInAutomationConfig(config, entityIDFilter)
}

// needsConfigForFiltering determines if we need to fetch configs for filtering.
func (f automationFilters) needsConfigForFiltering() bool {
	return f.entityID != ""
}

// fetchAutomationConfigs fetches all automation configs in batch.
func fetchAutomationConfigs(
	ctx context.Context,
	client homeassistant.Client,
	automations []homeassistant.Automation,
) map[string]*homeassistant.AutomationConfig {
	configs := make(map[string]*homeassistant.AutomationConfig, len(automations))

	for _, auto := range automations {
		autoID := strings.TrimPrefix(auto.EntityID, "automation.")
		if autoID == auto.EntityID {
			continue
		}

		fullAuto, err := client.GetAutomation(ctx, autoID)
		if err == nil && fullAuto != nil && fullAuto.Config != nil {
			configs[autoID] = fullAuto.Config
		}
	}

	return configs
}

// applyAutomationFilters filters automations based on the provided filters.
func applyAutomationFilters(
	ctx context.Context,
	client homeassistant.Client,
	automations []homeassistant.Automation,
	filters automationFilters,
) automationListResult {
	var configs map[string]*homeassistant.AutomationConfig

	if filters.needsConfigForFiltering() {
		configs = fetchAutomationConfigs(ctx, client, automations)
	}

	filtered := make([]homeassistant.Automation, 0, len(automations))
	for _, auto := range automations {
		if !matchesStateFilter(auto, filters.state) {
			continue
		}
		if !matchesAliasFilter(auto, filters.alias) {
			continue
		}
		if filters.entityID != "" {
			autoID := strings.TrimPrefix(auto.EntityID, "automation.")
			if !matchesEntityIDFilter(configs[autoID], filters.entityID) {
				continue
			}
		}
		filtered = append(filtered, auto)
	}

	return automationListResult{
		automations: filtered,
		configs:     configs,
	}
}

// buildCompactAutomationOutput formats automations as compact JSON.
func buildCompactAutomationOutput(automations []homeassistant.Automation) ([]byte, error) {
	compact := make([]compactAutomationEntry, 0, len(automations))
	for _, auto := range automations {
		compact = append(compact, compactAutomationEntry{
			EntityID:      auto.EntityID,
			State:         auto.State,
			Alias:         auto.FriendlyName,
			LastTriggered: auto.LastTriggered,
		})
	}
	return json.Marshal(compact)
}

// buildVerboseAutomationOutput formats automations with full config as JSON.
func buildVerboseAutomationOutput(
	ctx context.Context,
	client homeassistant.Client,
	automations []homeassistant.Automation,
	existingConfigs map[string]*homeassistant.AutomationConfig,
) ([]byte, error) {
	configs := existingConfigs
	if configs == nil {
		configs = fetchAutomationConfigs(ctx, client, automations)
	}

	verboseList := make([]verboseAutomationEntry, 0, len(automations))
	for _, auto := range automations {
		autoID := strings.TrimPrefix(auto.EntityID, "automation.")
		entry := verboseAutomationEntry{
			EntityID:      auto.EntityID,
			State:         auto.State,
			FriendlyName:  auto.FriendlyName,
			LastTriggered: auto.LastTriggered,
			Config:        configs[autoID],
		}
		verboseList = append(verboseList, entry)
	}

	return json.Marshal(verboseList)
}

// buildAutomationFiltersMap creates a map of filter values for pagination hash.
func buildAutomationFiltersMap(filters automationFilters) map[string]any {
	filtersMap := make(map[string]any)
	if filters.state != "" {
		filtersMap["state"] = filters.state
	}
	if filters.alias != "" {
		filtersMap["alias"] = filters.alias
	}
	if filters.entityID != "" {
		filtersMap[attrEntityID] = filters.entityID
	}
	return filtersMap
}

// buildPaginatedAutomationResponse creates the final response JSON.
func buildPaginatedAutomationResponse(paginated PaginatedResponse[homeassistant.Automation], itemsOutput []byte) []byte {
	if paginated.Pagination.Limit == 0 {
		return itemsOutput
	}

	response := paginatedAutomationResponse{
		Items:      itemsOutput,
		Pagination: paginated.Pagination,
	}
	result, _ := json.Marshal(response)
	return result
}

// automationArgsOrder composes the key order of a config after
// applyAutomationConfigUpdates (or create) replaced subtrees from args. base is
// the config's current order (nil on create), argOrder the tool-call
// arguments' order (nil for a Go-map caller). Each subtree replaced from args
// takes the caller's order for that argument, or none: HA's previous order
// must never be applied by index to elements the caller supplied. Callers
// without argument order (internal Go-map callers) therefore get a nil
// sub-order, i.e. the replaced subtree is written sorted rather than with HA's
// stale order applied by index. The arg precedence mirrors
// applyAutomationConfigUpdates. base is never modified.
func automationArgsOrder(base, argOrder *jsonorder.Order, args map[string]any, autoFilledTrigger bool) *jsonorder.Order {
	order := base
	if trigger, ok := args["trigger"].([]any); ok {
		var sub *jsonorder.Order
		if len(trigger) > 0 && !autoFilledTrigger {
			sub = argOrder.Field("trigger")
		}
		order = withFieldOrder(order, "triggers", sub)
	}
	if _, ok := args["condition"].([]any); ok {
		order = withFieldOrder(order, "conditions", argOrder.Field("condition"))
	}
	if _, ok := args["automation_action"].([]any); ok {
		order = withFieldOrder(order, "actions", argOrder.Field("automation_action"))
	} else if _, ok := args["action"].([]any); ok {
		order = withFieldOrder(order, "actions", argOrder.Field("action"))
	}
	if vars, ok := args["variables"].(map[string]any); ok && len(vars) > 0 {
		order = withFieldOrder(order, "variables", argOrder.Field("variables"))
	}
	return order
}

// parseVariablesArg reads the top-level variables argument. present reports
// whether the key exists in args; nil and an empty object both mean "no
// variables" (vars == nil, i.e. remove the block on update); a non-empty object
// is returned as is. Anything else is an error: the server validates argument
// names, not types, so a string would otherwise be dropped silently.
func parseVariablesArg(args map[string]any) (vars map[string]any, present bool, err error) {
	raw, present := args["variables"]
	if !present || raw == nil {
		return nil, present, nil
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, present, errors.New("variables must be an object (use {} or null to remove the block)")
	}
	if len(obj) == 0 {
		return nil, present, nil
	}
	return obj, present, nil
}

// variablesReplaced names the variables key for keptKeysNote when the caller
// supplied the argument (replaced or removed), so it is not reported as kept.
func variablesReplaced(args map[string]any) []string {
	if _, ok := args["variables"]; ok {
		return []string{"variables"}
	}
	return nil
}

// withFieldOrder sets the order of member key copy-on-write (sub is cloned so
// the result never aliases the caller's argument order). A nil order with a
// nil sub stays nil, so a config built without any recorded order keeps
// marshaling exactly like the plain struct.
func withFieldOrder(order *jsonorder.Order, key string, sub *jsonorder.Order) *jsonorder.Order {
	if order == nil && sub == nil {
		return nil
	}
	return order.WithField(key, sub.Clone())
}

// applyAutomationUpdateOrdered applies args to config, composes its key order
// and reports whether the ordered JSON encoding changed. Comparing ordered
// bytes (not maps) means a reorder-only update counts as a change, so it can
// repair a config whose key order was broken.
func applyAutomationUpdateOrdered(ctx context.Context, config *homeassistant.AutomationConfig, args map[string]any) bool {
	before, errBefore := json.Marshal(*config)
	applyAutomationConfigUpdates(config, args)
	_, autoFilled := resolveAutomationTriggers(args)
	config.KeyOrder = automationArgsOrder(config.KeyOrder, mcp.ArgumentOrderFromContext(ctx), args, autoFilled)
	after, errAfter := json.Marshal(*config)
	return errBefore != nil || errAfter != nil || !bytes.Equal(before, after)
}

// applyAutomationConfigUpdates applies provided fields from args to the automation config.
func applyAutomationConfigUpdates(config *homeassistant.AutomationConfig, args map[string]any) {
	if alias, ok := args["alias"].(string); ok && alias != "" {
		config.Alias = alias
	}
	if desc, ok := args["description"].(string); ok {
		config.Description = desc
	}
	if trigger, ok := args["trigger"].([]any); ok {
		if len(trigger) == 0 {
			config.Triggers = manualOnlyTrigger
		} else {
			config.Triggers = trigger
		}
	}
	if condition, ok := args["condition"].([]any); ok {
		config.Conditions = condition
	}
	// Support both "automation_action" and legacy "action"
	if automationAction, ok := args["automation_action"].([]any); ok {
		config.Actions = automationAction
	} else if action, ok := args["action"].([]any); ok {
		config.Actions = action
	}
	if mode, ok := args["mode"].(string); ok && mode != "" {
		config.Mode = mode
	}
	if maxVal, ok := args["max"].(float64); ok {
		config.Max = int(maxVal)
	}
	// The handlers reject an invalid variables argument before getting here, so
	// the error (and this function's lack of an error return) is moot.
	if vars, present, _ := parseVariablesArg(args); present {
		config.Variables = vars
	}
}

// getString safely extracts a string value from a map of arguments.
func getString(args map[string]any, key string) string {
	if v, ok := args[key].(string); ok {
		return v
	}
	return ""
}

// getInt safely extracts an integer value from a map of arguments.
// MCP JSON-RPC decodes all numbers as float64.
func getInt(args map[string]any, key string) int {
	if v, ok := args[key].(float64); ok {
		return int(v)
	}
	return 0
}

// getSlice safely extracts a slice value from a map of arguments.
func getSlice(args map[string]any, key string) []any {
	if v, ok := args[key].([]any); ok {
		return v
	}
	return nil
}

// safeDeref safely dereferences a string pointer, returning empty string if nil.
func safeDeref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// searchEntityInAutomationConfig searches for an entity ID in automation triggers, conditions, and actions.
func searchEntityInAutomationConfig(config *homeassistant.AutomationConfig, entityID string) bool {
	if config == nil {
		return false
	}
	return searchInConfigSlice(config.Triggers, entityID) ||
		searchInConfigSlice(config.Conditions, entityID) ||
		searchInConfigSlice(config.Actions, entityID)
}

// searchInConfigSlice recursively searches for an entity ID in a config slice.
func searchInConfigSlice(items []any, entityID string) bool {
	for _, item := range items {
		if searchInConfigValue(item, entityID) {
			return true
		}
	}
	return false
}

// searchInConfigValue recursively searches for an entity ID in any config value.
func searchInConfigValue(val any, entityID string) bool {
	if val == nil {
		return false
	}

	switch v := val.(type) {
	case string:
		return v == entityID
	case []any:
		return searchInConfigSliceValue(v, entityID)
	case map[string]any:
		return searchInConfigMapValue(v, entityID)
	}

	return false
}

// searchInConfigSliceValue searches for entity ID in a slice value.
func searchInConfigSliceValue(items []any, entityID string) bool {
	for _, item := range items {
		if searchInConfigValue(item, entityID) {
			return true
		}
	}
	return false
}

// searchInConfigMapValue searches for entity ID in a map value.
func searchInConfigMapValue(m map[string]any, entityID string) bool {
	for key, subval := range m {
		if searchInConfigMapEntry(key, subval, entityID) {
			return true
		}
	}
	return false
}

// searchInConfigMapEntry checks a single map entry for entity ID.
func searchInConfigMapEntry(key string, subval any, entityID string) bool {
	if key == configKeyEntityID {
		return searchInConfigValue(subval, entityID)
	}

	if key == "target" {
		if found := searchTargetEntityID(subval, entityID); found {
			return true
		}
	}

	return searchInConfigValue(subval, entityID)
}

// searchTargetEntityID searches for entity ID in a target map.
func searchTargetEntityID(val any, entityID string) bool {
	targetMap, ok := val.(map[string]any)
	if !ok {
		return false
	}
	return searchInConfigValue(targetMap[configKeyEntityID], entityID)
}

// normalizeAutomationID handles both "automation.xyz" and "xyz" formats.
// Returns (entityID, configID) where entityID includes the "automation." prefix
// and configID is the bare ID used for REST API calls.
func normalizeAutomationID(automationID string) (entityID, configID string) {
	if strings.HasPrefix(automationID, "automation.") {
		return automationID, strings.TrimPrefix(automationID, "automation.")
	}
	return "automation." + automationID, automationID
}

// generateAutomationID converts an alias to a valid automation ID that matches
// the entity_id Home Assistant will derive from the alias. HA slugifies the alias
// using python-slugify with text-unidecode, which transliterates accented chars to
// their ASCII base (e.g. u->u, o->o). We replicate this with NFD decomposition:
// decompose accented runes into base letter + combining mark, then drop combining marks.
func generateAutomationID(alias string) string {
	// NFD decomposes e.g. u (U+00FC) into u (U+0075) + combining umlaut (U+0308)
	normalized := norm.NFD.String(alias)
	var result strings.Builder
	prevUnderscore := false

	for _, r := range normalized {
		if unicode.Is(unicode.Mn, r) {
			continue // skip combining marks (accents, umlauts, etc.)
		}
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			result.WriteRune(unicode.ToLower(r))
			prevUnderscore = false
		} else if unicode.IsSpace(r) || r == '-' || r == '_' {
			if !prevUnderscore && result.Len() > 0 {
				result.WriteRune('_')
				prevUnderscore = true
			}
		}
	}

	s := result.String()
	return strings.TrimSuffix(s, "_")
}

// isValidSlugID reports whether id consists only of lowercase ASCII letters,
// digits, and underscores — the characters HA accepts in a bare automation ID.
func isValidSlugID(id string) bool {
	if id == "" {
		return false
	}
	for _, r := range id {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' {
			return false
		}
	}
	return true
}

// enrichAutomationError appends actionable hints when HA returns a 400 validation
// error for automation create/update/patch operations. Delegates to enrichConfigError.
func enrichAutomationError(msg string, err error) string {
	return enrichConfigError(msg, err, automationErrorHints)
}
