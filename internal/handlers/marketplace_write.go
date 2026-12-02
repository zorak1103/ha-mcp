package handlers

import (
	"context"
	"fmt"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// Marketplace WebSocket commands and data keys used by the write actions.
// Write commands take the repository ID under "repository"; the read commands
// take it under "repository_id" (Home Assistant's schemas differ).
const (
	marketplaceCmdInstall     = "marketplace/repository/install"
	marketplaceCmdUninstall   = "marketplace/repository/uninstall"
	marketplaceCmdAddRepo     = "marketplace/repositories/add"
	marketplaceCmdRemoveRepo  = "marketplace/repositories/remove"
	marketplaceCmdRefresh     = "marketplace/repository/refresh"
	marketplaceCmdBeta        = "marketplace/repository/beta"
	marketplaceCmdSetVersion  = "marketplace/repository/version"
	marketplaceCmdIgnore      = "marketplace/repository/ignore"
	marketplaceCmdAckCritical = "marketplace/critical/acknowledge"

	marketplaceKeyRepository     = "repository"
	marketplaceKeyCategory       = "category"
	marketplaceKeyVersion        = "version"
	marketplaceKeyShowBeta       = "show_beta"
	marketplaceKeyConfirmReplace = "confirm_replace_built_in"
)

// dispatchWrite runs a write action; ok is false when action is not a write action.
//
// No write action ever sends marketplace/warning/accept or marketplace/github/connect:
// both are user decisions that belong in Settings → Marketplace.
func (h *MarketplaceHandlers) dispatchWrite(
	ctx context.Context,
	client homeassistant.Client,
	action string,
	args map[string]any,
) (result *mcp.ToolsCallResult, ok bool) {
	switch action {
	case marketplaceActionInstall:
		return h.handleInstall(ctx, client, args), true
	case marketplaceActionUninstall:
		return h.handleUninstall(ctx, client, args), true
	case marketplaceActionAddRepository:
		return h.handleAddRepository(ctx, client, args), true
	case marketplaceActionRemoveRepository:
		return h.handleRemoveRepository(ctx, client, args), true
	case marketplaceActionRefresh:
		return h.handleRefresh(ctx, client, args), true
	case marketplaceActionToggleBeta:
		return h.handleToggleBeta(ctx, client, args), true
	case marketplaceActionSetVersion:
		return h.handleSetVersion(ctx, client, args), true
	case marketplaceActionIgnore:
		return h.handleIgnore(ctx, client, args), true
	case marketplaceActionAcknowledgeCritical:
		return h.handleAcknowledgeCritical(ctx, client, args), true
	default:
		return nil, false
	}
}

// marketplaceMutate sends one write command and returns okMsg on success.
func marketplaceMutate(
	ctx context.Context,
	client homeassistant.Client,
	cmd string,
	data map[string]any,
	okMsg string,
) *mcp.ToolsCallResult {
	if _, err := client.SendHACSCommand(ctx, cmd, data); err != nil {
		return marketplaceErrorResult(err)
	}
	return successResult(okMsg)
}

// optionalMarketplaceString reads an optional string argument. A missing or null
// value is "", while a present non-string is rejected instead of being dropped
// silently, which would turn a write into a different action (e.g. install latest).
func optionalMarketplaceString(args map[string]any, key string) (string, *mcp.ToolsCallResult) {
	raw, present := args[key]
	if !present || raw == nil {
		return "", nil
	}
	val, isString := raw.(string)
	if !isString {
		return "", errorResult(fmt.Sprintf("invalid %s %T: must be a string", key, raw))
	}
	return val, nil
}

// requireMarketplaceString returns the non-empty string argument key, or an error result.
func requireMarketplaceString(args map[string]any, key string) (string, *mcp.ToolsCallResult) {
	val, errResult := optionalMarketplaceString(args, key)
	if errResult != nil {
		return "", errResult
	}
	if val == "" {
		return "", errorResult(key + " parameter is required")
	}
	return val, nil
}

// mutateByRepoID runs a write command whose only data is the repository ID.
func mutateByRepoID(
	ctx context.Context,
	client homeassistant.Client,
	cmd, okFormat string,
	args map[string]any,
) *mcp.ToolsCallResult {
	repoID, errResult := requireMarketplaceRepoID(args)
	if errResult != nil {
		return errResult
	}
	return marketplaceMutate(ctx, client, cmd, map[string]any{marketplaceKeyRepository: repoID}, fmt.Sprintf(okFormat, repoID))
}

// handleInstall installs a repository. confirm_replace_built_in is always sent with
// exactly the caller's value (default false) and is never set or retried implicitly.
func (h *MarketplaceHandlers) handleInstall(ctx context.Context, client homeassistant.Client, args map[string]any) *mcp.ToolsCallResult {
	repoID, errResult := requireMarketplaceRepoID(args)
	if errResult != nil {
		return errResult
	}
	confirm, err := parseBoolArg(args, marketplaceKeyConfirmReplace)
	if err != nil {
		return errorResult(err.Error())
	}

	version, errResult := optionalMarketplaceString(args, marketplaceKeyVersion)
	if errResult != nil {
		return errResult
	}

	data := map[string]any{marketplaceKeyRepository: repoID, marketplaceKeyConfirmReplace: confirm}
	msg := fmt.Sprintf("Repository %s installed", repoID)
	if version != "" {
		data[marketplaceKeyVersion] = version
		msg += fmt.Sprintf(" (version %s)", version)
	}
	msg += ". Integrations take effect after a Home Assistant restart."

	return marketplaceMutate(ctx, client, marketplaceCmdInstall, data, msg)
}

func (h *MarketplaceHandlers) handleUninstall(ctx context.Context, client homeassistant.Client, args map[string]any) *mcp.ToolsCallResult {
	return mutateByRepoID(ctx, client, marketplaceCmdUninstall, "Repository %s uninstalled", args)
}

func (h *MarketplaceHandlers) handleRemoveRepository(ctx context.Context, client homeassistant.Client, args map[string]any) *mcp.ToolsCallResult {
	return mutateByRepoID(ctx, client, marketplaceCmdRemoveRepo,
		"Custom repository %s removed from the list (installed files are not touched; use uninstall for that)", args)
}

func (h *MarketplaceHandlers) handleRefresh(ctx context.Context, client homeassistant.Client, args map[string]any) *mcp.ToolsCallResult {
	return mutateByRepoID(ctx, client, marketplaceCmdRefresh, "Repository %s refreshed", args)
}

func (h *MarketplaceHandlers) handleIgnore(ctx context.Context, client homeassistant.Client, args map[string]any) *mcp.ToolsCallResult {
	return mutateByRepoID(ctx, client, marketplaceCmdIgnore, "Repository %s ignored", args)
}

func (h *MarketplaceHandlers) handleAddRepository(ctx context.Context, client homeassistant.Client, args map[string]any) *mcp.ToolsCallResult {
	repo, errResult := requireMarketplaceString(args, marketplaceKeyRepository)
	if errResult != nil {
		return errResult
	}
	category, errResult := requireMarketplaceString(args, marketplaceKeyCategory)
	if errResult != nil {
		return errResult
	}

	data := map[string]any{marketplaceKeyRepository: repo, marketplaceKeyCategory: category}
	return marketplaceMutate(ctx, client, marketplaceCmdAddRepo, data,
		fmt.Sprintf("Custom repository %s added as %s", repo, category))
}

func (h *MarketplaceHandlers) handleToggleBeta(ctx context.Context, client homeassistant.Client, args map[string]any) *mcp.ToolsCallResult {
	repoID, errResult := requireMarketplaceRepoID(args)
	if errResult != nil {
		return errResult
	}
	raw, present := args[marketplaceKeyShowBeta]
	if !present || raw == nil {
		return errorResult(marketplaceKeyShowBeta + " parameter is required")
	}
	showBeta, isBool := raw.(bool)
	if !isBool {
		return errorResult(fmt.Sprintf("invalid %s %T: must be a boolean", marketplaceKeyShowBeta, raw))
	}

	state := "disabled"
	if showBeta {
		state = "enabled"
	}
	data := map[string]any{marketplaceKeyRepository: repoID, marketplaceKeyShowBeta: showBeta}
	return marketplaceMutate(ctx, client, marketplaceCmdBeta, data,
		fmt.Sprintf("Beta versions %s for repository %s", state, repoID))
}

func (h *MarketplaceHandlers) handleSetVersion(ctx context.Context, client homeassistant.Client, args map[string]any) *mcp.ToolsCallResult {
	repoID, errResult := requireMarketplaceRepoID(args)
	if errResult != nil {
		return errResult
	}
	version, errResult := requireMarketplaceString(args, marketplaceKeyVersion)
	if errResult != nil {
		return errResult
	}

	data := map[string]any{marketplaceKeyRepository: repoID, marketplaceKeyVersion: version}
	return marketplaceMutate(ctx, client, marketplaceCmdSetVersion, data,
		fmt.Sprintf("Selected version of repository %s set to %s; run action=install to apply it", repoID, version))
}

func (h *MarketplaceHandlers) handleAcknowledgeCritical(ctx context.Context, client homeassistant.Client, args map[string]any) *mcp.ToolsCallResult {
	repo, errResult := requireMarketplaceString(args, marketplaceKeyRepository)
	if errResult != nil {
		return errResult
	}
	return marketplaceMutate(ctx, client, marketplaceCmdAckCritical, map[string]any{marketplaceKeyRepository: repo},
		fmt.Sprintf("Critical notice for %s acknowledged", repo))
}
