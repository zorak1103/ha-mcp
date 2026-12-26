package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// Action constants for manage_update tool.
const (
	updateActionList         = "list"
	updateActionReleaseNotes = "release_notes"
	updateActionInstall      = "install"
	updateActionSkip         = "skip"
)

const updateDomain = "update"

// UpdateHandlers provides handlers for update management operations.
type UpdateHandlers struct{}

// NewUpdateHandlers creates a new update handlers instance.
func NewUpdateHandlers() *UpdateHandlers {
	return &UpdateHandlers{}
}

// RegisterUpdateTools registers update-related tools with the MCP registry.
func RegisterUpdateTools(registry *mcp.Registry) {
	handler := NewUpdateHandlers()

	registry.RegisterTool(mcp.Tool{
		Name:        "manage_update",
		Description: "Manage Home Assistant updates. Supports list (view available updates), release_notes (view release details), install (apply updates; if the install outlasts the server's time budget the reply says it is still running, with the update entity's progress, instead of an error), and skip (skip version).",
		InputSchema: mcp.JSONSchema{
			Type: "object",
			Properties: map[string]mcp.JSONSchema{
				"action": {
					Type:        "string",
					Description: "Action to perform: 'list', 'release_notes', 'install', or 'skip'.",
					Enum:        []string{updateActionList, updateActionReleaseNotes, updateActionInstall, updateActionSkip},
				},
				attrEntityID: {
					Type:        "string",
					Description: "Update entity ID (required for release_notes, install, skip actions, e.g., 'update.hass_os').",
				},
				"pending_only": {
					Type:        "boolean",
					Description: "Filter to show only pending updates (for 'list' action).",
					Default:     false,
				},
				"version": {
					Type:        "string",
					Description: "Specific version to install (optional for 'install' action).",
				},
				"backup": {
					Type:        "boolean",
					Description: "Create backup before installing (default: true).",
					Default:     true,
				},
				"format": formatParamSchema(""),
			},
			Required: []string{"action"},
		},
	}, handler.HandleManageUpdate)
}

// HandleManageUpdate handles the manage_update tool invocation.
func (h *UpdateHandlers) HandleManageUpdate(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	// Extract action
	action, _ := args["action"].(string)
	if action == "" {
		return errorResult("action parameter is required and must be 'list', 'release_notes', 'install', or 'skip'"), nil
	}

	// Extract format (default: natural)
	format, _ := args["format"].(string)
	if format == "" {
		format = formatNatural
	}

	// Route to action handler
	switch action {
	case updateActionList:
		return h.handleListUpdates(ctx, client, args, format)
	case updateActionReleaseNotes:
		return h.handleReleaseNotes(ctx, client, args, format)
	case updateActionInstall:
		return h.handleInstallUpdate(ctx, client, args, format)
	case updateActionSkip:
		return h.handleSkipUpdate(ctx, client, args, format)
	default:
		return errorResult(fmt.Sprintf("invalid action %q, must be one of: list, release_notes, install, skip", action)), nil
	}
}

// handleListUpdates lists all updates or only pending updates.
func (h *UpdateHandlers) handleListUpdates(ctx context.Context, client homeassistant.Client, args map[string]any, format string) (*mcp.ToolsCallResult, error) {
	// Get all states
	states, err := client.GetStates(ctx)
	if err != nil {
		return errorResult(fmt.Sprintf("failed to get states: %v", err)), nil
	}

	// Filter for update domain
	var updates []homeassistant.Entity
	for _, state := range states {
		if strings.HasPrefix(state.EntityID, updateDomain+".") {
			updates = append(updates, state)
		}
	}

	// Apply pending_only filter if requested
	pendingOnly, _ := args["pending_only"].(bool)
	notKnown := 0 // entities pending_only leaves out although they may have a pending update
	if pendingOnly {
		var pending []homeassistant.Entity
		for _, update := range updates {
			switch update.State {
			case "on":
				pending = append(pending, update)
			case stateUnavailable, stateUnknown:
				notKnown++
			}
		}
		updates = pending
	}

	// Format output
	if format == formatJSON {
		jsonData, err := json.Marshal(updates)
		if err != nil {
			return errorResult(fmt.Sprintf("failed to marshal updates: %v", err)), nil
		}
		return successResult(string(jsonData)), nil
	}

	// Natural format
	text := h.formatUpdatesNatural(updates)
	if notKnown > 0 {
		text += fmt.Sprintf("\n\nNot shown: %d with state unavailable or unknown, so a pending update could be missing here.", notKnown)
	}
	return successResult(text), nil
}

// handleReleaseNotes retrieves release notes for an update.
func (h *UpdateHandlers) handleReleaseNotes(ctx context.Context, client homeassistant.Client, args map[string]any, format string) (*mcp.ToolsCallResult, error) {
	// Validate entity_id
	entityID, _ := args[attrEntityID].(string)
	if entityID == "" {
		return errorResult("entity_id is required for release_notes action"), nil
	}

	// Build command data
	data := map[string]any{
		attrEntityID: entityID,
	}

	// Call update/release_notes WebSocket command
	response, err := client.SendHACSCommand(ctx, "update/release_notes", data)
	if err != nil {
		return errorResult(fmt.Sprintf("failed to get release notes: %v", err)), nil
	}

	// Format output
	if format == formatJSON {
		jsonData, err := json.Marshal(response)
		if err != nil {
			return errorResult(fmt.Sprintf("failed to marshal release notes: %v", err)), nil
		}
		return successResult(string(jsonData)), nil
	}

	// Natural format - extract release_notes field if present
	if respMap, ok := response.(map[string]any); ok {
		if notes := getMapString(respMap, "release_notes", ""); notes != "" {
			return successResult(fmt.Sprintf("Release Notes for %s:\n\n%s", entityID, notes)), nil
		}
	}

	return successResult(fmt.Sprintf("Release notes: %v", response)), nil
}

// handleInstallUpdate installs an update.
func (h *UpdateHandlers) handleInstallUpdate(ctx context.Context, client homeassistant.Client, args map[string]any, _ string) (*mcp.ToolsCallResult, error) {
	// Validate entity_id
	entityID, _ := args[attrEntityID].(string)
	if entityID == "" {
		return errorResult("entity_id is required for install action"), nil
	}

	// Build service data
	data := map[string]any{
		attrEntityID: entityID,
	}

	// Add optional parameters
	if version, ok := args["version"].(string); ok && version != "" {
		data["version"] = version
	}

	// Handle backup parameter (default: true)
	backup := true
	if b, ok := args["backup"].(bool); ok {
		backup = b
	}
	data["backup"] = backup

	// Call update.install service. It blocks until Home Assistant has finished the install, which
	// can outlast the tool-call budget: then the reply says so instead of failing.
	stillRunning, err := callServiceWithinBudget(ctx, client, updateDomain, "install", data)
	if err != nil {
		return errorResult(fmt.Sprintf("failed to install update: %v", err)), nil
	}
	if stillRunning {
		return successResult(updateStillRunningText(ctx, client, entityID)), nil
	}

	return successResult(fmt.Sprintf("Update installation finished for %s", entityID)), nil
}

// updateStillRunningText words the reply for an install that is still running in Home Assistant,
// with the update entity's progress when it can be read.
func updateStillRunningText(ctx context.Context, client homeassistant.Client, entityID string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Update installation of %s is still running. %s", entityID, stillRunningSentence)
	if entity, err := client.GetState(ctx, entityID); err == nil && entity != nil {
		fmt.Fprintf(&sb, "\nProgress: state: %s", entity.State)
		if v, ok := entity.Attributes["in_progress"]; ok {
			fmt.Fprintf(&sb, ", in_progress: %v", v)
		}
		if v, ok := entity.Attributes["update_percentage"]; ok && v != nil {
			fmt.Fprintf(&sb, ", update_percentage: %v", v)
		}
	}
	fmt.Fprintf(&sb, "\nWatch it with get_state or query_entities on %s.", entityID)
	return sb.String()
}

// handleSkipUpdate skips an update version.
func (h *UpdateHandlers) handleSkipUpdate(ctx context.Context, client homeassistant.Client, args map[string]any, _ string) (*mcp.ToolsCallResult, error) {
	// Validate entity_id
	entityID, _ := args[attrEntityID].(string)
	if entityID == "" {
		return errorResult("entity_id is required for skip action"), nil
	}

	// Build service data
	data := map[string]any{
		attrEntityID: entityID,
	}

	// Call update.skip service
	_, err := client.CallService(ctx, updateDomain, "skip", data)
	if err != nil {
		return errorResult(fmt.Sprintf("failed to skip update: %v", err)), nil
	}

	return successResult(fmt.Sprintf("Update skipped for %s", entityID)), nil
}

// updateStatusLabel words the state of an update entity. Every state other than on and off
// (unavailable, unknown) is shown as it is: Home Assistant does not know the update state then.
func updateStatusLabel(state string) string {
	switch state {
	case "on":
		return "Update available"
	case "off":
		return "Up to date"
	default:
		return state
	}
}

// formatUpdatesNatural formats updates in natural language.
func (h *UpdateHandlers) formatUpdatesNatural(updates []homeassistant.Entity) string {
	if len(updates) == 0 {
		return "No updates found."
	}

	var parts []string
	parts = append(parts, fmt.Sprintf("Found %d update(s):", len(updates)))

	for i, update := range updates {
		name := getMapString(update.Attributes, "friendly_name", update.EntityID)
		installedVer := getMapString(update.Attributes, "installed_version", "unknown")
		latestVer := getMapString(update.Attributes, "latest_version", "unknown")

		parts = append(parts,
			fmt.Sprintf("\n%d. %s", i+1, name),
			fmt.Sprintf("   Current: %s", installedVer),
			fmt.Sprintf("   Latest: %s", latestVer),
			"   Status: "+updateStatusLabel(update.State),
		)

		if summary := getMapString(update.Attributes, "release_summary", ""); summary != "" {
			parts = append(parts, fmt.Sprintf("   Summary: %s", summary))
		}
	}

	return strings.Join(parts, "\n")
}
