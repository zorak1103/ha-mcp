package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// Marketplace action constants.
const (
	marketplaceActionInfo                = "info"
	marketplaceActionList                = "list"
	marketplaceActionGet                 = "get"
	marketplaceActionReleases            = "releases"
	marketplaceActionReleaseNotes        = "release_notes"
	marketplaceActionCritical            = "critical"
	marketplaceActionInstall             = "install"
	marketplaceActionUninstall           = "uninstall"
	marketplaceActionAddRepository       = "add_repository"
	marketplaceActionRemoveRepository    = "remove_repository"
	marketplaceActionRefresh             = "refresh"
	marketplaceActionToggleBeta          = "toggle_beta"
	marketplaceActionSetVersion          = "set_version"
	marketplaceActionIgnore              = "ignore"
	marketplaceActionAcknowledgeCritical = "acknowledge_critical"
)

// Marketplace WebSocket commands and data keys used by the read actions.
const (
	marketplaceCmdInfo         = "marketplace/info"
	marketplaceCmdList         = "marketplace/repositories/list"
	marketplaceCmdRepoInfo     = "marketplace/repository/info"
	marketplaceCmdReleases     = "marketplace/repository/releases"
	marketplaceCmdCriticalList = "marketplace/critical/list"
	marketplaceCmdReleaseNotes = "update/release_notes"

	marketplaceKeyRepositoryID = "repository_id"
	marketplaceKeyUpdateEntity = "update_entity_id"
	marketplaceKeyReleaseNotes = "release_notes"
)

// marketplaceActions lists every action in schema and error-message order.
var marketplaceActions = []string{
	marketplaceActionInfo, marketplaceActionList, marketplaceActionGet,
	marketplaceActionReleases, marketplaceActionReleaseNotes, marketplaceActionCritical,
	marketplaceActionInstall, marketplaceActionUninstall,
	marketplaceActionAddRepository, marketplaceActionRemoveRepository,
	marketplaceActionRefresh, marketplaceActionToggleBeta,
	marketplaceActionSetVersion, marketplaceActionIgnore, marketplaceActionAcknowledgeCritical,
}

// MarketplaceHandlers handles the Home Assistant Marketplace (HA 2026.11+, successor of HACS).
type MarketplaceHandlers struct{}

// NewMarketplaceHandlers creates a new MarketplaceHandlers instance.
func NewMarketplaceHandlers() *MarketplaceHandlers {
	return &MarketplaceHandlers{}
}

// RegisterTools registers the Marketplace tool with the MCP registry.
func (h *MarketplaceHandlers) RegisterTools(registry *mcp.Registry) {
	tool := buildMarketplaceSchema()
	registry.RegisterTool(*tool, h.HandleManageMarketplace)
}

//nolint:funlen // Schema properties require detailed descriptions for proper tool documentation
func buildMarketplaceSchema() *mcp.Tool {
	return &mcp.Tool{
		Name:        "manage_marketplace",
		Description: "Manage the Home Assistant Marketplace (Settings → Marketplace; built into Home Assistant 2026.11+, successor of HACS). Lists, installs, uninstalls and updates community repositories (integrations, dashboard plugins, themes, templates) and manages custom repositories. Installing and adding repositories require that the Marketplace warning was accepted in the UI; adding custom repositories also requires a GitHub connection. For Home Assistant before 2026.11 with HACS installed, use manage_hacs.",
		InputSchema: mcp.JSONSchema{
			Type: schemaTypeObject,
			Properties: map[string]mcp.JSONSchema{
				"action": {
					Type:        "string",
					Description: "Action to perform",
					Enum:        marketplaceActions,
				},
				"format": formatParamSchema(""),
				marketplaceKeyRepositoryID: {
					Type:        "string",
					Description: "Repository ID (required for get, releases, release_notes, install, uninstall, remove_repository, refresh, toggle_beta, set_version, ignore)",
				},
				"repository": {
					Type:        "string",
					Description: "Repository full name (owner/repo) for add_repository; the critical entry's repository for acknowledge_critical",
				},
				"category": {
					Type:        "string",
					Description: "Repository category (required for add_repository, filter for list)",
					Enum:        []string{"integration", "plugin", "template", "theme"},
				},
				"search": {
					Type:        "string",
					Description: "Search filter for list action - case-insensitive substring match against name, description, and full_name",
				},
				"installed_only": {
					Type:        "boolean",
					Description: "Filter to only show installed repositories (optional for list)",
				},
				"pending_update": {
					Type:        "boolean",
					Description: "Filter to only show repositories with pending updates (optional for list)",
				},
				"version": {
					Type:        "string",
					Description: "Version (tag or branch) to install (optional for install, defaults to latest) or to select (required for set_version)",
				},
				"show_beta": {
					Type:        "boolean",
					Description: "Enable/disable beta versions (required for toggle_beta)",
				},
				"confirm_replace_built_in": {
					Type:        "boolean",
					Description: "install only, default false. Set true only after the user has explicitly confirmed that the repository may replace a built-in Home Assistant integration",
				},
			},
			Required: []string{"action"},
		},
	}
}

// HandleManageMarketplace handles Marketplace operations.
func (h *MarketplaceHandlers) HandleManageMarketplace(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
) (*mcp.ToolsCallResult, error) {
	action, ok := args["action"].(string)
	if !ok || action == "" {
		return errorResult("action parameter is required"), nil
	}

	format := getStringArg(args, "format")
	if format == "" {
		format = formatNatural
	}

	return h.dispatch(ctx, client, action, args, format), nil
}

// dispatch routes the action to its handler.
func (h *MarketplaceHandlers) dispatch(
	ctx context.Context,
	client homeassistant.Client,
	action string,
	args map[string]any,
	format string,
) *mcp.ToolsCallResult {
	if result, ok := h.dispatchRead(ctx, client, action, args, format); ok {
		return result
	}
	if result, ok := h.dispatchWrite(ctx, client, action, args); ok {
		return result
	}
	return errorResult(fmt.Sprintf("invalid action: %s (valid: %s)", action, strings.Join(marketplaceActions, ", ")))
}

// dispatchRead runs a read action; ok is false when action is not a read action.
func (h *MarketplaceHandlers) dispatchRead(
	ctx context.Context,
	client homeassistant.Client,
	action string,
	args map[string]any,
	format string,
) (result *mcp.ToolsCallResult, ok bool) {
	switch action {
	case marketplaceActionInfo:
		return marketplaceQuery(ctx, client, marketplaceCmdInfo, nil, format, formatMarketplaceInfo), true
	case marketplaceActionList:
		return h.handleList(ctx, client, args, format), true
	case marketplaceActionGet:
		return h.handleGet(ctx, client, args, format), true
	case marketplaceActionReleases:
		return h.handleReleases(ctx, client, args, format), true
	case marketplaceActionReleaseNotes:
		return h.handleReleaseNotes(ctx, client, args, format), true
	case marketplaceActionCritical:
		return marketplaceQuery(ctx, client, marketplaceCmdCriticalList, nil, format, formatMarketplaceCritical), true
	default:
		return nil, false
	}
}

// =============================================================================
// Read Actions
// =============================================================================

// marketplaceQuery sends one command and renders its result in the requested format.
func marketplaceQuery(
	ctx context.Context,
	client homeassistant.Client,
	cmd string,
	data map[string]any,
	format string,
	render func(any) string,
) *mcp.ToolsCallResult {
	result, err := client.SendHACSCommand(ctx, cmd, data)
	if err != nil {
		return marketplaceErrorResult(err)
	}
	return marketplaceRender(result, format, render)
}

// marketplaceRender returns result as JSON or through the natural-language formatter.
func marketplaceRender(result any, format string, render func(any) string) *mcp.ToolsCallResult {
	if format == formatJSON {
		b, err := json.Marshal(result)
		if err != nil {
			return errorResult(fmt.Sprintf("failed to marshal result: %v", err))
		}
		return successResult(string(b))
	}
	return successResult(render(result))
}

func (h *MarketplaceHandlers) handleGet(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
	format string,
) *mcp.ToolsCallResult {
	repoID, errResult := requireMarketplaceRepoID(args)
	if errResult != nil {
		return errResult
	}
	data := map[string]any{marketplaceKeyRepositoryID: repoID}
	return marketplaceQuery(ctx, client, marketplaceCmdRepoInfo, data, format, formatMarketplaceRepository)
}

func (h *MarketplaceHandlers) handleReleases(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
	format string,
) *mcp.ToolsCallResult {
	repoID, errResult := requireMarketplaceRepoID(args)
	if errResult != nil {
		return errResult
	}
	data := map[string]any{marketplaceKeyRepositoryID: repoID}
	return marketplaceQuery(ctx, client, marketplaceCmdReleases, data, format, formatMarketplaceReleases)
}

func (h *MarketplaceHandlers) handleList(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
	format string,
) *mcp.ToolsCallResult {
	var search, category string
	if err := readStringFilters(args, []stringFilterField{
		{name: "search", dst: &search},
		{name: "category", dst: &category},
	}); err != nil {
		return errorResult(err.Error())
	}

	var data map[string]any
	if category != "" {
		data = map[string]any{"categories": []string{category}}
	}

	result, err := client.SendHACSCommand(ctx, marketplaceCmdList, data)
	if err != nil {
		return marketplaceErrorResult(err)
	}

	if repos, ok := result.([]any); ok {
		result = filterHACSRepos(repos, category, search, getBoolArg(args, "installed_only"), getBoolArg(args, "pending_update"))
	}
	return marketplaceRender(result, format, formatMarketplaceList)
}

// handleReleaseNotes resolves the repository's update entity, then reads its release notes.
func (h *MarketplaceHandlers) handleReleaseNotes(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
	format string,
) *mcp.ToolsCallResult {
	repoID, errResult := requireMarketplaceRepoID(args)
	if errResult != nil {
		return errResult
	}

	info, err := client.SendHACSCommand(ctx, marketplaceCmdRepoInfo, map[string]any{marketplaceKeyRepositoryID: repoID})
	if err != nil {
		return marketplaceErrorResult(err)
	}

	infoMap, _ := info.(map[string]any)
	entityID, _ := infoMap[marketplaceKeyUpdateEntity].(string)
	if entityID == "" {
		return errorResult(fmt.Sprintf("repository %s has no update entity; release notes are only available for installed repositories", repoID))
	}

	notes, err := client.SendHACSCommand(ctx, marketplaceCmdReleaseNotes, map[string]any{attrEntityID: entityID})
	if err != nil {
		return marketplaceErrorResult(err)
	}

	combined := map[string]any{
		marketplaceKeyRepositoryID: repoID,
		marketplaceKeyUpdateEntity: entityID,
		marketplaceKeyReleaseNotes: notes,
	}
	return marketplaceRender(combined, format, formatMarketplaceReleaseNotes)
}

// =============================================================================
// Argument Helpers
// =============================================================================

// marketplaceRepoID reads repository_id. LLM clients sometimes send the numeric
// GitHub ID as a JSON number, so a whole float64 is accepted as its decimal string.
func marketplaceRepoID(args map[string]any) (string, bool) {
	switch v := args[marketplaceKeyRepositoryID].(type) {
	case string:
		return v, v != ""
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) {
			return "", false
		}
		return strconv.FormatFloat(v, 'f', -1, 64), true
	default:
		return "", false
	}
}

// requireMarketplaceRepoID returns the repository ID, or an error result when it is missing or invalid.
func requireMarketplaceRepoID(args map[string]any) (string, *mcp.ToolsCallResult) {
	id, ok := marketplaceRepoID(args)
	if !ok {
		return "", errorResult("repository_id parameter is required")
	}
	return id, nil
}
