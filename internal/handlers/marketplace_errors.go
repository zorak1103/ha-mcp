package handlers

import (
	"fmt"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// marketplaceErrorHint maps a Marketplace WebSocket error code to an actionable hint.
type marketplaceErrorHint struct {
	// marker is matched as a substring of the error text ("<code> - ").
	marker string
	hint   string
}

// marketplaceErrorHints is an ordered slice so matching is deterministic.
var marketplaceErrorHints = []marketplaceErrorHint{
	{
		"unknown_command - ",
		"The Marketplace requires Home Assistant 2026.11 or newer; on older versions use manage_hacs instead",
	},
	{
		"not_loaded - ",
		"The Marketplace integration is not loaded in Home Assistant; enable or reload it in Settings → Devices & services",
	},
	{
		"warning_not_accepted - ",
		"The Marketplace warning has not been accepted yet; the user must accept it in Settings → Marketplace before repositories can be installed",
	},
	{
		"github_not_connected - ",
		"GitHub is not connected; the user must connect GitHub in Settings → Marketplace",
	},
	{
		"github_rate_limited - ",
		"The GitHub API rate limit was reached; wait a while before retrying",
	},
	{
		"repository_busy - ",
		"The repository is busy with another operation; wait a moment and retry",
	},
	{
		"replaces_built_in - ",
		"This repository would replace a built-in integration; set confirm_replace_built_in=true only after the user has explicitly confirmed the replacement",
	},
	{
		"repository_not_found - ",
		"The repository was not found; use action=list to look up valid repository IDs",
	},
}

// marketplaceErrorResult converts a Marketplace WebSocket error into an error
// result with an actionable hint. The original error text is always preserved.
func marketplaceErrorResult(err error) *mcp.ToolsCallResult {
	errMsg := err.Error()
	for _, h := range marketplaceErrorHints {
		if strings.Contains(errMsg, h.marker) {
			return errorResult(fmt.Sprintf("%s (Home Assistant: %s)", h.hint, errMsg))
		}
	}
	return errorResult(fmt.Sprintf("Marketplace operation failed: %s", errMsg))
}
