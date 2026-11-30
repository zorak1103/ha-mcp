// Package handlers provides MCP tool handlers for Home Assistant operations.
package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/jsonpatch"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// dashboardInitDelay is the pause between creating a dashboard and saving its
// default layout, giving Home Assistant time to create the config entry.
const dashboardInitDelay = 500 * time.Millisecond

// Dashboard action constants.
const (
	dashboardActionList       = "list"
	dashboardActionGet        = "get"
	dashboardActionCreate     = "create"
	dashboardActionUpdate     = "update"
	dashboardActionDelete     = "delete"
	dashboardActionSaveConfig = "save_config"
	dashboardActionPatch      = "patch"
	dashboardActionFind       = "find"
)

// DashboardHandlers provides handlers for dashboard-related MCP tools.
type DashboardHandlers struct{}

// NewDashboardHandlers creates a new DashboardHandlers instance.
func NewDashboardHandlers() *DashboardHandlers {
	return &DashboardHandlers{}
}

// RegisterTools registers the consolidated manage_dashboard tool with the registry.
func (h *DashboardHandlers) RegisterTools(registry *mcp.Registry) {
	registry.RegisterTool(h.manageDashboardTool(), h.handleManageDashboard)
}

// =============================================================================
// Tool Definition
// =============================================================================

func (h *DashboardHandlers) manageDashboardTool() mcp.Tool {
	schema := h.buildDashboardSchema()
	return mcp.Tool{
		Name: "manage_dashboard",
		Description: `Manage Home Assistant Lovelace dashboards - list, get, create, update, delete, or save configuration.

Actions:
- list: List all dashboards
- get: Get dashboard configuration with optional view filtering (url_path or dashboard_id optional; omit both = default dashboard)
- create: Create a new dashboard with modern section-based layout (requires url_path, title, and mode)
- update: Update an existing dashboard (requires dashboard_id)
- delete: Delete a dashboard (requires dashboard_id)
- save_config: Save dashboard configuration (requires config, url_path or dashboard_id optional; omit both = default dashboard)
- patch: Apply RFC 6902 JSON Patch operations to dashboard config (requires operations, url_path or dashboard_id optional; omit both = default dashboard)
- find: Search for a string/entity_id across a dashboard's views and nested cards without fetching the whole config (requires search; url_path or dashboard_id optional, defaults to all dashboards)

Note: Newly created dashboards use the modern "sections" layout format instead of the legacy "badges/cards" format.
For large dashboards where action=get exceeds the response size limit, use action=find to locate content by entity/string, or view=<name> to fetch a single view instead of retrying get with format=natural.`,
		InputSchema: schema,
	}
}

func (h *DashboardHandlers) buildDashboardSchema() mcp.JSONSchema {
	properties := map[string]mcp.JSONSchema{
		"action": {
			Type:        "string",
			Description: "Operation to perform: list, get, create, update, delete, save_config, patch, find",
			Enum:        []string{"list", "get", "create", "update", "delete", "save_config", "patch", "find"},
		},
		"dashboard_id": {
			Type:        "string",
			Description: "HA-generated dashboard identifier, returned by list/create. Required for update/delete. Also accepted by get/patch/save_config/find as an alternative to url_path (resolved to that dashboard's url_path; conflicting with url_path is an error).",
		},
		"url_path": {
			Type:        "string",
			Description: "Dashboard URL path (e.g., 'energy', 'leak-sensors'). Use hyphens for multi-word paths. Required for create. Optional for get/save_config/patch (omit both url_path and dashboard_id = default dashboard). Optional for find (omit to search all dashboards).",
		},
		"title": {
			Type:        "string",
			Description: "Dashboard title (required for create, optional for update)",
		},
		"icon": {
			Type:        "string",
			Description: "Dashboard icon (e.g., 'mdi:view-dashboard'). Omit rather than set empty.",
		},
		"mode": {
			Type:        "string",
			Description: "Dashboard mode: 'storage' or 'yaml'. Required for create.",
			Enum:        []string{"storage", "yaml"},
		},
	}
	maps.Copy(properties, h.buildDashboardViewProperties())

	return mcp.JSONSchema{
		Type:        "object",
		Description: "Dashboard management operation",
		Properties:  properties,
		Required:    []string{"action"},
	}
}

// buildDashboardViewProperties holds the get/save_config/patch/find-related
// schema properties, split out of buildDashboardSchema to stay under the
// funlen threshold.
func (h *DashboardHandlers) buildDashboardViewProperties() map[string]mcp.JSONSchema {
	return map[string]mcp.JSONSchema{
		"require_admin": {
			Type:        "boolean",
			Description: "Whether dashboard requires admin access. Defaults to false for create.",
		},
		"show_in_sidebar": {
			Type:        "boolean",
			Description: "Whether to show dashboard in sidebar. Defaults to false for create.",
		},
		"config": {
			Type:        "object",
			Description: "Dashboard configuration object (for save_config action)",
		},
		"view": {
			Type:        "string",
			Description: "Filter by view path or title (for get action, case-insensitive, partial match)",
		},
		"search": {
			Type:        "string",
			Description: "Substring or entity_id to search for across views and nested cards/chips at any depth (required for find action)",
		},
		"verbose": {
			Type:        "boolean",
			Description: "If true, return full configuration including all cards (for get action). Default: false (compact overview)",
		},
		"format": {
			Type:        "string",
			Description: "Output format: 'natural' (default, human-readable) or 'json' (structured data)",
			Enum:        []string{"natural", "json"},
		},
		"operations": patchOperationsSchema(),
		"dry_run":    dryRunSchema(),
	}
}

// =============================================================================
// Main Dispatcher
// =============================================================================

func (h *DashboardHandlers) handleManageDashboard(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
) (*mcp.ToolsCallResult, error) {
	action, ok := args["action"].(string)
	if !ok {
		return errorResult("action is required and must be a string"), nil
	}

	switch action {
	case dashboardActionList:
		return h.handleList(ctx, client, args)
	case dashboardActionGet:
		return h.handleGet(ctx, client, args)
	case dashboardActionCreate:
		return h.handleCreate(ctx, client, args)
	case dashboardActionUpdate:
		return h.handleUpdate(ctx, client, args)
	case dashboardActionDelete:
		return h.handleDelete(ctx, client, args)
	case dashboardActionSaveConfig:
		return h.handleSaveConfig(ctx, client, args)
	case dashboardActionPatch:
		return h.handlePatch(ctx, client, args)
	case dashboardActionFind:
		return h.handleFind(ctx, client, args)
	default:
		return errorResult(fmt.Sprintf("invalid action: %s. Valid actions: list, get, create, update, delete, save_config, patch, find", action)), nil
	}
}

// =============================================================================
// Action Handlers
// =============================================================================

func (h *DashboardHandlers) handleList(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
) (*mcp.ToolsCallResult, error) {
	dashboards, err := client.ListDashboards(ctx)
	if err != nil {
		return errorResult(fmt.Sprintf("error listing dashboards: %v", err)), nil
	}

	formatStr, _ := args["format"].(string)
	if formatStr == formatJSON {
		return h.formatListJSON(dashboards)
	}
	return h.formatListNatural(dashboards)
}

// resolveDashboardTarget determines which dashboard a get/patch/save_config/find
// call addresses. It accepts url_path directly or dashboard_id (the id returned
// by list), resolved to its url_path. specified reports whether the caller named
// a dashboard at all; "" with specified=true is the explicit default dashboard.
// Malformed, unknown or conflicting targets are refused rather than defaulting,
// since falling back to the default dashboard would silently read or overwrite
// the wrong config.
func resolveDashboardTarget(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
) (urlPath string, specified bool, errResult *mcp.ToolsCallResult) {
	rawPath, hasPath := args["url_path"]
	if hasPath {
		s, ok := rawPath.(string)
		if !ok {
			return "", false, errorResult("url_path must be a string")
		}
		urlPath = s
	}

	rawID, hasID := args["dashboard_id"]
	if !hasID {
		return urlPath, hasPath, nil
	}
	dashboardID, ok := rawID.(string)
	if !ok || dashboardID == "" {
		return "", false, errorResult("dashboard_id must be a non-empty string")
	}

	dashboards, err := client.ListDashboards(ctx)
	if err != nil {
		return "", false, errorResult(fmt.Sprintf("error resolving dashboard_id %q: %v", dashboardID, err))
	}
	resolved, found := "", false
	for _, d := range dashboards {
		if d.ID == dashboardID {
			resolved, found = d.URLPath, true
			break
		}
	}
	if !found {
		return "", false, errorResult(unknownDashboardIDMessage(dashboardID, dashboards))
	}
	if hasPath && urlPath != resolved {
		return "", false, errorResult(fmt.Sprintf(
			"dashboard_id %q (url_path %q) conflicts with url_path %q; pass only one", dashboardID, resolved, urlPath))
	}
	return resolved, true, nil
}

func unknownDashboardIDMessage(dashboardID string, dashboards []homeassistant.DashboardEntry) string {
	pairs := make([]string, 0, len(dashboards))
	for _, d := range dashboards {
		pairs = append(pairs, fmt.Sprintf("%s -> %s", d.ID, d.URLPath))
	}
	return fmt.Sprintf(
		"dashboard_id %q not found. Available (id -> url_path): [%s]. Omit both dashboard_id and url_path for the default dashboard.",
		dashboardID, strings.Join(pairs, ", "))
}

func (h *DashboardHandlers) handleGet(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
) (*mcp.ToolsCallResult, error) {
	urlPath, _, errResult := resolveDashboardTarget(ctx, client, args)
	if errResult != nil {
		return errResult, nil
	}
	viewFilter, errMsg := stringArgValue("view", args["view"])
	if errMsg != "" {
		return errorResult(errMsg), nil
	}
	verbose, _ := args["verbose"].(bool)

	config, err := client.GetLovelaceConfig(ctx, urlPath)
	if err != nil {
		return errorResult(fmt.Sprintf("error getting dashboard configuration: %v", err)), nil
	}

	views, _ := config["views"].([]any)

	if viewFilter != "" {
		return h.handleFilteredViews(views, viewFilter)
	}

	if verbose {
		summary := fmt.Sprintf("Lovelace configuration with %d views", len(views))
		return formatLovelaceResponse(config, summary)
	}

	return h.handleCompactViews(views)
}

func (h *DashboardHandlers) handleCreate(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
) (*mcp.ToolsCallResult, error) {
	urlPath, ok := args["url_path"].(string)
	if !ok || urlPath == "" {
		return errorResult("url_path is required for create action"), nil
	}

	title, ok := args["title"].(string)
	if !ok || title == "" {
		return errorResult("title is required for create action"), nil
	}

	mode, ok := args["mode"].(string)
	if !ok || mode == "" {
		return errorResult("mode is required for create action (use 'storage' or 'yaml')"), nil
	}

	config := buildDashboardConfig(args)
	config.URLPath = urlPath
	config.Title = title

	// Default nil booleans to false for create
	if config.RequireAdmin == nil {
		falseVal := false
		config.RequireAdmin = &falseVal
	}
	if config.ShowInSidebar == nil {
		falseVal := false
		config.ShowInSidebar = &falseVal
	}

	dashboard, err := client.CreateDashboard(ctx, config)
	if err != nil {
		return errorResult(fmt.Sprintf("error creating dashboard: %v", err)), nil
	}

	// Initialize dashboard with modern section-based layout
	return h.initializeDashboardLayout(ctx, client, dashboard, urlPath, args)
}

func (h *DashboardHandlers) handleUpdate(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
) (*mcp.ToolsCallResult, error) {
	dashboardID, ok := args["dashboard_id"].(string)
	if !ok || dashboardID == "" {
		return errorResult("dashboard_id is required for update action"), nil
	}

	config := buildDashboardConfig(args)

	dashboard, err := client.UpdateDashboard(ctx, dashboardID, config)
	if err != nil {
		return errorResult(fmt.Sprintf("error updating dashboard: %v", err)), nil
	}

	formatStr, _ := args["format"].(string)
	if formatStr == formatJSON {
		return h.formatDashboardJSON(dashboard, "Dashboard updated successfully")
	}
	return h.formatDashboardNatural(dashboard, "Dashboard updated successfully")
}

func (h *DashboardHandlers) handleDelete(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
) (*mcp.ToolsCallResult, error) {
	dashboardID, ok := args["dashboard_id"].(string)
	if !ok || dashboardID == "" {
		return errorResult("dashboard_id is required for delete action"), nil
	}

	err := client.DeleteDashboard(ctx, dashboardID)
	if err != nil {
		return errorResult(fmt.Sprintf("error deleting dashboard: %v", err)), nil
	}

	return successResult(fmt.Sprintf("Dashboard deleted successfully: %s", dashboardID)), nil
}

func (h *DashboardHandlers) handleSaveConfig(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
) (*mcp.ToolsCallResult, error) {
	config, ok := args["config"].(map[string]any)
	if !ok {
		return errorResult("config is required for save_config action"), nil
	}

	urlPath, _, errResult := resolveDashboardTarget(ctx, client, args)
	if errResult != nil {
		return errResult, nil
	}

	err := client.SaveLovelaceConfig(ctx, urlPath, config)
	if err != nil {
		return errorResult(fmt.Sprintf("error saving dashboard configuration: %v", err)), nil
	}

	target := "default dashboard"
	if urlPath != "" {
		target = fmt.Sprintf("dashboard '%s'", urlPath)
	}
	return successResult(fmt.Sprintf("Dashboard configuration saved successfully for %s", target)), nil
}

//nolint:funlen // Patch handler
func (h *DashboardHandlers) handlePatch(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	urlPath, _, targetErr := resolveDashboardTarget(ctx, client, args)
	if targetErr != nil {
		return targetErr, nil
	}

	ops, errResult := parseOperations(args)
	if errResult != nil {
		return errResult, nil
	}

	config, err := client.GetLovelaceConfig(ctx, urlPath)
	if err != nil {
		return errorResult(fmt.Sprintf("error getting dashboard configuration: %v", err)), nil
	}

	patchedMap, resolvedOps, patchErr := applyPatchWithSemantics(config, ops)
	if patchErr != nil {
		return errorResult(fmt.Sprintf("error applying patch: %v", patchErr)), nil
	}

	if dryRun, _ := args["dry_run"].(bool); dryRun {
		dashboardID := urlPath
		if dashboardID == "" {
			dashboardID = "default"
		}
		return dryRunPatchResult(config, resolvedOps, "dashboard", dashboardID, len(ops))
	}

	if err := client.SaveLovelaceConfig(ctx, urlPath, patchedMap); err != nil {
		return errorResult(fmt.Sprintf("error saving patched dashboard: %v", err)), nil
	}

	corrected, warning := h.correctViewOrder(ctx, client, urlPath, patchedMap)

	target := "default dashboard"
	if urlPath != "" {
		target = fmt.Sprintf("dashboard '%s'", urlPath)
	}

	msg := fmt.Sprintf("Dashboard patched successfully for %s (%d operations applied)", target, len(ops))
	if corrected {
		msg += "\nNote: Home Assistant reordered views after save; order has been automatically restored."
	}
	if warning != "" {
		msg += "\n" + warning
	}
	return successResult(msg), nil
}

// handleFind searches for a string/entity_id across a dashboard's views and
// nested cards/chips at any depth (action=get's compact/format=natural
// fallback cannot locate content in a large dashboard). If url_path is omitted,
// every dashboard (including the default one) is searched.
func (h *DashboardHandlers) handleFind(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	search, errMsg := stringArgValue("search", args["search"])
	if errMsg != "" {
		return errorResult(errMsg), nil
	}
	if search == "" {
		return errorResult("search is required for action=find"), nil
	}
	match := func(s string) bool { return strings.Contains(s, search) }

	urlPaths, targetErr, err := h.findTargetURLPaths(ctx, client, args)
	if targetErr != nil {
		return targetErr, nil
	}
	if err != nil {
		return errorResult(fmt.Sprintf("error listing dashboards: %v", err)), nil
	}

	var hits []ConfigHit
	var outcomes []ScanOutcome
	for _, urlPath := range urlPaths {
		source := urlPath
		if source == "" {
			source = "default"
		}
		config, err := client.GetLovelaceConfig(ctx, urlPath)
		outcomes = append(outcomes, ScanOutcome{Source: source, Err: err})
		if err != nil {
			continue
		}
		hits = append(hits, scanDashboardConfig(urlPath, config, match)...)
	}

	_, failed := splitScanOutcomes(outcomes)
	failedDetails := scanFailures(outcomes)

	if len(hits) == 0 {
		if len(failed) > 0 && len(failed) == len(urlPaths) {
			return errorResult(fmt.Sprintf("Could not search any dashboard: %s", formatScanFailureWarning(failedDetails))), nil
		}
		msg := fmt.Sprintf("No matches for %q in any dashboard", search)
		if len(failedDetails) > 0 {
			msg += "\n" + formatScanFailureWarning(failedDetails)
		}
		return successResult(msg), nil
	}

	summary := fmt.Sprintf("Found %d match(es) for %q", len(hits), search)
	if len(failedDetails) > 0 {
		summary += "\n" + formatScanFailureWarning(failedDetails)
	}
	return formatLovelaceResponse(hits, summary)
}

// findTargetURLPaths returns the url_paths to search for handleFind: just the
// explicitly requested one if url_path or dashboard_id was passed (including ""
// for the default dashboard), or every dashboard plus the default one otherwise.
// A non-nil errResult means the target was malformed, unknown or conflicting.
func (h *DashboardHandlers) findTargetURLPaths(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
) (urlPaths []string, errResult *mcp.ToolsCallResult, err error) {
	urlPath, specified, errResult := resolveDashboardTarget(ctx, client, args)
	if errResult != nil {
		return nil, errResult, nil
	}
	if specified {
		return []string{urlPath}, nil, nil
	}

	urlPaths, err = allDashboardURLPaths(ctx, client)
	return urlPaths, nil, err
}

// correctViewOrder reads back the saved config from HA and, if the views array
// is in a different order than intended, applies move ops to restore it.
// Returns (corrected bool, warningMsg string).
func (h *DashboardHandlers) correctViewOrder(
	ctx context.Context,
	client homeassistant.Client,
	urlPath string,
	intended map[string]any,
) (bool, string) {
	intendedViews, ok := intended["views"].([]any)
	if !ok || len(intendedViews) == 0 {
		return false, ""
	}

	actual, err := client.GetLovelaceConfig(ctx, urlPath)
	if err != nil {
		return false, fmt.Sprintf("(could not verify view order after save: %v)", err)
	}

	actualViews, ok := actual["views"].([]any)
	if !ok || len(actualViews) != len(intendedViews) {
		return false, ""
	}

	if viewsInOrder(intendedViews, actualViews) {
		return false, ""
	}

	moveOps := buildViewMoveOps(intendedViews, actualViews)
	if len(moveOps) == 0 {
		return false, ""
	}

	restored, applyErr := jsonpatch.Apply(actual, moveOps)
	if applyErr != nil {
		return false, fmt.Sprintf("(could not build view-order correction: %v)", applyErr)
	}

	restoredMap, ok := restored.(map[string]any)
	if !ok {
		return false, ""
	}

	if saveErr := client.SaveLovelaceConfig(ctx, urlPath, restoredMap); saveErr != nil {
		return false, fmt.Sprintf("(view-order correction save failed: %v)", saveErr)
	}

	return true, ""
}

// buildViewMoveOps produces RFC 6902 move ops that restore actualViews to
// the order specified by intendedViews. Works left-to-right using a selection-sort
// approach, simulating each move on a working copy to keep indices accurate.
func buildViewMoveOps(intendedViews, actualViews []any) []jsonpatch.Operation {
	working := make([]any, len(actualViews))
	copy(working, actualViews)

	var ops []jsonpatch.Operation
	for i, want := range intendedViews {
		cur := findViewIndex(working, want, i)
		if cur == i || cur < 0 {
			continue
		}
		ops = append(ops, jsonpatch.Operation{
			Op:   "move",
			From: fmt.Sprintf("/views/%d", cur),
			Path: fmt.Sprintf("/views/%d", i),
		})
		// Simulate the move so subsequent index lookups stay correct.
		elem := working[cur]
		working = append(working[:cur], working[cur+1:]...)
		newSlice := make([]any, len(working)+1)
		copy(newSlice[:i], working[:i])
		copy(newSlice[i+1:], working[i:])
		newSlice[i] = elem
		working = newSlice
	}
	return ops
}

// viewsInOrder returns true when actual contains the same view identities in
// the same positions as intended.
func viewsInOrder(intended, actual []any) bool {
	for i, want := range intended {
		if !viewIdentityMatch(want, actual[i]) {
			return false
		}
	}
	return true
}

// findViewIndex returns the index in working where the view matching want is found,
// starting the search from startFrom. Returns -1 if not found.
func findViewIndex(working []any, want any, startFrom int) int {
	// Prefer exact identity match; fall back to path-or-title match.
	for i := startFrom; i < len(working); i++ {
		if viewIdentityMatch(want, working[i]) {
			return i
		}
	}
	return -1
}

// viewIdentityMatch returns true when two view objects refer to the same view.
// Identity is determined by "path" field first (most stable), then "title".
// If neither is present, falls back to deep JSON equality.
func viewIdentityMatch(a, b any) bool {
	am, aOk := a.(map[string]any)
	bm, bOk := b.(map[string]any)
	if !aOk || !bOk {
		return jsonValEqual(a, b)
	}

	if ap, ok := am["path"].(string); ok && ap != "" {
		bp, _ := bm["path"].(string)
		return ap == bp
	}

	if at, ok := am["title"].(string); ok && at != "" {
		bt, _ := bm["title"].(string)
		return at == bt
	}

	return jsonValEqual(a, b)
}

// =============================================================================
// Helper Methods
// =============================================================================

// initializeDashboardLayout initializes a newly created dashboard with modern section-based layout.
func (h *DashboardHandlers) initializeDashboardLayout(
	ctx context.Context,
	client homeassistant.Client,
	dashboard *homeassistant.DashboardEntry,
	urlPath string,
	args map[string]any,
) (*mcp.ToolsCallResult, error) {
	// Build modern section-based layout config
	defaultConfig := map[string]any{
		"views": []any{
			map[string]any{
				"title": "Home",
				"type":  "sections", // Modern section-based layout
				"sections": []any{
					map[string]any{
						"type":  "grid",
						"cards": []any{}, // Empty cards array - user can add cards later
					},
				},
			},
		},
	}

	// Wait briefly for dashboard to be fully initialized
	// This gives Home Assistant time to create the config entry
	// A ctx that ends first skips the wait: the save below then fails, which is
	// already the non-fatal note path.
	select {
	case <-ctx.Done():
	case <-time.After(dashboardInitDelay):
	}

	// Save the default configuration with modern section layout
	// Non-fatal if this fails - dashboard was created successfully
	if err := client.SaveLovelaceConfig(ctx, urlPath, defaultConfig); err != nil {
		// Dashboard exists, but layout initialization failed
		// Return success with a note about manual configuration
		formatStr, _ := args["format"].(string)
		successMsg := fmt.Sprintf("Dashboard created successfully. Note: Could not initialize default layout (%v). Please configure views manually.", err)
		if formatStr == formatJSON {
			return h.formatDashboardJSON(dashboard, successMsg)
		}
		return h.formatDashboardNatural(dashboard, successMsg)
	}

	formatStr, _ := args["format"].(string)
	if formatStr == formatJSON {
		return h.formatDashboardJSON(dashboard, "Dashboard created successfully with modern section layout")
	}
	return h.formatDashboardNatural(dashboard, "Dashboard created successfully with modern section layout")
}

// =============================================================================
// Formatting Methods
// =============================================================================

func (h *DashboardHandlers) formatListJSON(dashboards []homeassistant.DashboardEntry) (*mcp.ToolsCallResult, error) {
	result := map[string]any{
		"count":      len(dashboards),
		"dashboards": dashboards,
	}

	output, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return errorResult(fmt.Sprintf("error formatting dashboards: %v", err)), nil
	}

	summary := fmt.Sprintf("Found %d dashboards", len(dashboards))
	return successResult(summary + "\n\n" + string(output)), nil
}

func (h *DashboardHandlers) formatListNatural(dashboards []homeassistant.DashboardEntry) (*mcp.ToolsCallResult, error) {
	if len(dashboards) == 0 {
		return successResult("No dashboards found"), nil
	}

	var parts []string
	parts = append(parts, fmt.Sprintf("Found %d dashboard(s):\n", len(dashboards)))

	for i, d := range dashboards {
		var attrs []string
		if d.Icon != "" {
			attrs = append(attrs, fmt.Sprintf("icon: %s", d.Icon))
		}
		if d.RequireAdmin {
			attrs = append(attrs, "admin required")
		}
		if d.ShowInSidebar {
			attrs = append(attrs, "in sidebar")
		}

		attrStr := ""
		if len(attrs) > 0 {
			attrStr = fmt.Sprintf(" [%s]", strings.Join(attrs, ", "))
		}

		parts = append(parts, fmt.Sprintf("%d. %s (/%s) - ID: %s, Mode: %s%s",
			i+1, d.Title, d.URLPath, d.ID, d.Mode, attrStr))
	}

	return successResult(strings.Join(parts, "\n")), nil
}

func (h *DashboardHandlers) formatDashboardJSON(dashboard *homeassistant.DashboardEntry, message string) (*mcp.ToolsCallResult, error) {
	output, err := json.MarshalIndent(dashboard, "", "  ")
	if err != nil {
		return errorResult(fmt.Sprintf("error formatting dashboard: %v", err)), nil
	}

	return successResult(message + "\n\n" + string(output)), nil
}

func (h *DashboardHandlers) formatDashboardNatural(dashboard *homeassistant.DashboardEntry, message string) (*mcp.ToolsCallResult, error) {
	var parts []string
	parts = append(parts,
		message,
		"",
		fmt.Sprintf("Dashboard: %s", dashboard.Title),
		fmt.Sprintf("URL Path: /%s", dashboard.URLPath),
		fmt.Sprintf("ID: %s", dashboard.ID),
		fmt.Sprintf("Mode: %s", dashboard.Mode),
	)

	if dashboard.Icon != "" {
		parts = append(parts, fmt.Sprintf("Icon: %s", dashboard.Icon))
	}
	parts = append(parts,
		fmt.Sprintf("Require Admin: %t", dashboard.RequireAdmin),
		fmt.Sprintf("Show in Sidebar: %t", dashboard.ShowInSidebar),
	)

	return successResult(strings.Join(parts, "\n")), nil
}

// =============================================================================
// Helper Functions (preserved from original implementation)
// =============================================================================

// compactViewEntry represents a minimal view entry for compact output.
type compactViewEntry struct {
	Title      string `json:"title,omitempty"`
	Path       string `json:"path,omitempty"`
	Icon       string `json:"icon,omitempty"`
	CardCount  int    `json:"card_count"`
	BadgeCount int    `json:"badge_count,omitempty"`
	Subview    bool   `json:"subview,omitempty"`
}

// filterViewsByQuery filters views by title or path (case-insensitive, partial match).
func filterViewsByQuery(views []any, query string) []any {
	queryLower := strings.ToLower(query)
	filtered := make([]any, 0)

	for _, v := range views {
		viewMap, ok := v.(map[string]any)
		if !ok {
			continue
		}

		title, _ := viewMap["title"].(string)
		path, _ := viewMap["path"].(string)

		if strings.Contains(strings.ToLower(title), queryLower) ||
			strings.Contains(strings.ToLower(path), queryLower) {
			filtered = append(filtered, viewMap)
		}
	}

	return filtered
}

// countCardsInView counts all cards in a view, including cards in sections.
func countCardsInView(viewMap map[string]any) int {
	count := 0

	if cards, ok := viewMap["cards"].([]any); ok {
		count = len(cards)
	}

	if sections, ok := viewMap["sections"].([]any); ok {
		for _, section := range sections {
			if sectionMap, ok := section.(map[string]any); ok {
				if sectionCards, ok := sectionMap["cards"].([]any); ok {
					count += len(sectionCards)
				}
			}
		}
	}

	return count
}

// buildCompactViewEntry creates a compact view entry from a view map.
func buildCompactViewEntry(viewMap map[string]any) compactViewEntry {
	entry := compactViewEntry{}
	entry.Title, _ = viewMap["title"].(string)
	entry.Path, _ = viewMap["path"].(string)
	entry.Icon, _ = viewMap["icon"].(string)
	entry.Subview, _ = viewMap["subview"].(bool)
	entry.CardCount = countCardsInView(viewMap)

	if badges, ok := viewMap["badges"].([]any); ok {
		entry.BadgeCount = len(badges)
	}

	return entry
}

// buildCompactViews converts views to compact format.
func buildCompactViews(views []any) []compactViewEntry {
	compact := make([]compactViewEntry, 0, len(views))

	for _, v := range views {
		viewMap, ok := v.(map[string]any)
		if !ok {
			continue
		}
		compact = append(compact, buildCompactViewEntry(viewMap))
	}

	return compact
}

// formatLovelaceResponse creates a ToolsCallResult with JSON-formatted data.
func formatLovelaceResponse(data any, summary string) (*mcp.ToolsCallResult, error) {
	output, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return &mcp.ToolsCallResult{
			Content: []mcp.ContentBlock{
				mcp.NewTextContent(fmt.Sprintf("Error formatting response: %v", err)),
			},
			IsError: true,
		}, nil
	}

	return &mcp.ToolsCallResult{
		Content: []mcp.ContentBlock{
			mcp.NewTextContent(summary + "\n\n" + string(output)),
		},
	}, nil
}

// handleFilteredViews handles requests with a view filter.
func (h *DashboardHandlers) handleFilteredViews(views []any, filter string) (*mcp.ToolsCallResult, error) {
	filteredViews := filterViewsByQuery(views, filter)

	if len(filteredViews) == 0 {
		return &mcp.ToolsCallResult{
			Content: []mcp.ContentBlock{
				mcp.NewTextContent(fmt.Sprintf("No views found matching '%s'", filter)),
			},
		}, nil
	}

	summary := fmt.Sprintf("Found %d view(s) matching '%s'", len(filteredViews), filter)
	return formatLovelaceResponse(filteredViews, summary)
}

// handleCompactViews handles requests for compact view output.
func (h *DashboardHandlers) handleCompactViews(views []any) (*mcp.ToolsCallResult, error) {
	compact := buildCompactViews(views)
	summary := fmt.Sprintf("Found %d views", len(compact)) + VerboseHint
	return formatLovelaceResponse(compact, summary)
}

// buildDashboardConfig builds a DashboardConfig from args map.
func buildDashboardConfig(args map[string]any) homeassistant.DashboardConfig {
	config := homeassistant.DashboardConfig{}

	if title, ok := args["title"].(string); ok {
		config.Title = title
	}
	if icon, ok := args["icon"].(string); ok {
		config.Icon = icon
	}
	if mode, ok := args["mode"].(string); ok {
		config.Mode = mode
	}
	if requireAdmin, ok := args["require_admin"].(bool); ok {
		config.RequireAdmin = &requireAdmin
	}
	if showInSidebar, ok := args["show_in_sidebar"].(bool); ok {
		config.ShowInSidebar = &showInSidebar
	}

	return config
}
