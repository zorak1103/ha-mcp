package handlers

import (
	"context"
	"fmt"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// =============================================================================
// Handler: helper_action
// =============================================================================

func (h *ConsolidatedHelperHandlers) handleHelperAction(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	entityID, _ := args[attrEntityID].(string)
	if entityID == "" {
		return errorResult("entity_id is required"), nil
	}

	action, _ := args["action"].(string)
	if action == "" {
		return errorResult("action is required"), nil
	}

	// Validate action is in supported list
	if !isValidAction(action) {
		return errorResult(fmt.Sprintf("invalid action: %s (valid actions: %s)", action, strings.Join(allSupportedActions, ", "))), nil
	}

	// Get entity domain
	domain, _ := ParseHelperEntityID(entityID)
	if domain == "" {
		return errorResult(fmt.Sprintf("invalid entity_id format: %s (expected format: 'domain.object_id')", entityID)), nil
	}

	// Route to appropriate handler based on action
	return h.routeAction(ctx, client, entityID, domain, action, args)
}

func (h *ConsolidatedHelperHandlers) routeAction(ctx context.Context, client homeassistant.Client, entityID, domain, action string, args map[string]any) (*mcp.ToolsCallResult, error) {
	// Simple actions (no additional args needed)
	if result, handled := h.routeSimpleAction(ctx, client, entityID, domain, action); handled {
		return result, nil
	}
	// Actions that require args
	return h.routeArgsAction(ctx, client, entityID, domain, action, args)
}

func (h *ConsolidatedHelperHandlers) routeSimpleAction(ctx context.Context, client homeassistant.Client, entityID, domain, action string) (*mcp.ToolsCallResult, bool) {
	switch action {
	case "toggle":
		result, _ := h.handleToggle(ctx, client, entityID, domain)
		return result, true
	case "increment":
		result, _ := h.handleCounterAction(ctx, client, entityID, domain, "increment")
		return result, true
	case "decrement":
		result, _ := h.handleCounterAction(ctx, client, entityID, domain, "decrement")
		return result, true
	case "reset":
		result, _ := h.handleReset(ctx, client, entityID, domain)
		return result, true
	case "pause":
		result, _ := h.handleTimerAction(ctx, client, entityID, domain, "pause", "paused")
		return result, true
	case "cancel":
		result, _ := h.handleTimerAction(ctx, client, entityID, domain, "cancel", "canceled")
		return result, true
	case "finish":
		result, _ := h.handleTimerAction(ctx, client, entityID, domain, "finish", "finished")
		return result, true
	case "press":
		result, _ := h.handlePress(ctx, client, entityID, domain)
		return result, true
	case "reload":
		result, _ := h.handleReload(ctx, client, entityID, domain)
		return result, true
	}
	return nil, false
}

func (h *ConsolidatedHelperHandlers) routeArgsAction(ctx context.Context, client homeassistant.Client, entityID, domain, action string, args map[string]any) (*mcp.ToolsCallResult, error) {
	switch action {
	case "set":
		return h.handleSet(ctx, client, entityID, domain, args)
	case "start":
		return h.handleTimerStart(ctx, client, entityID, domain, args)
	case "change":
		return h.handleTimerChange(ctx, client, entityID, domain, args)
	case "select":
		return h.handleSelect(ctx, client, entityID, domain, args)
	case "set_options":
		return h.handleSetOptions(ctx, client, entityID, domain, args)
	case "add_entities":
		return h.handleGroupEntities(ctx, client, entityID, domain, args, true)
	case "remove_entities":
		return h.handleGroupEntities(ctx, client, entityID, domain, args, false)
	default:
		return errorResult(fmt.Sprintf("unsupported action: %s", action)), nil
	}
}

// =============================================================================
// Action Handlers
// =============================================================================

//nolint:unparam // Error return follows handler interface pattern; errors wrapped in result
func (h *ConsolidatedHelperHandlers) handleToggle(ctx context.Context, client homeassistant.Client, entityID, domain string) (*mcp.ToolsCallResult, error) {
	if domain != platformInputBoolean {
		return errorResult("toggle action is only supported for input_boolean helpers"), nil
	}

	serviceData := map[string]any{attrEntityID: entityID}
	if _, err := client.CallService(ctx, domain, "toggle", serviceData); err != nil {
		return errorResult(fmt.Sprintf("Error toggling %s: %v", entityID, err)), nil
	}

	return successResult(fmt.Sprintf("'%s' toggled successfully", entityID)), nil
}

func (h *ConsolidatedHelperHandlers) handleSet(ctx context.Context, client homeassistant.Client, entityID, domain string, args map[string]any) (*mcp.ToolsCallResult, error) {
	value, hasValue := args["value"]
	if !hasValue {
		return errorResult("value is required for set action"), nil
	}

	var serviceDomain, serviceName string
	serviceData := map[string]any{attrEntityID: entityID}

	switch domain {
	case platformInputNumber:
		serviceDomain = platformInputNumber
		serviceName = serviceSetValue
		serviceData["value"] = value
	case platformInputText:
		serviceDomain = platformInputText
		serviceName = serviceSetValue
		serviceData["value"] = value
	case platformInputDatetime:
		serviceDomain = platformInputDatetime
		serviceName = "set_datetime"
		serviceData["datetime"] = value
	case platformCounter:
		serviceDomain = platformCounter
		serviceName = serviceSetValue
		if v, ok := value.(float64); ok {
			serviceData["value"] = int(v)
		} else {
			serviceData["value"] = value
		}
	default:
		return errorResult(fmt.Sprintf("set action is not supported for %s helpers", domain)), nil
	}

	if _, err := client.CallService(ctx, serviceDomain, serviceName, serviceData); err != nil {
		return errorResult(fmt.Sprintf("Error setting value: %v", err)), nil
	}

	return successResult(fmt.Sprintf("'%s' value set successfully", entityID)), nil
}

//nolint:unparam // Error return follows handler interface pattern; errors wrapped in result
func (h *ConsolidatedHelperHandlers) handleCounterAction(ctx context.Context, client homeassistant.Client, entityID, domain, action string) (*mcp.ToolsCallResult, error) {
	if domain != platformCounter {
		return errorResult(fmt.Sprintf("%s action is only supported for counter helpers", action)), nil
	}

	serviceData := map[string]any{attrEntityID: entityID}
	if _, err := client.CallService(ctx, platformCounter, action, serviceData); err != nil {
		return errorResult(fmt.Sprintf("Error %sing counter: %v", action, err)), nil
	}

	return successResult(fmt.Sprintf("'%s' %sed successfully", entityID, action)), nil
}

//nolint:unparam // Error return follows handler interface pattern; errors wrapped in result
func (h *ConsolidatedHelperHandlers) handleReset(ctx context.Context, client homeassistant.Client, entityID, domain string) (*mcp.ToolsCallResult, error) {
	serviceData := map[string]any{attrEntityID: entityID}

	switch domain {
	case platformCounter:
		if _, err := client.CallService(ctx, platformCounter, "reset", serviceData); err != nil {
			return errorResult(fmt.Sprintf("Error resetting counter: %v", err)), nil
		}
	case platformSensorEntity:
		// Integral sensors use the "integration" service domain
		if _, err := client.CallService(ctx, platformIntegration, "reset", serviceData); err != nil {
			return errorResult(fmt.Sprintf("Error resetting integral: %v", err)), nil
		}
	default:
		return errorResult(fmt.Sprintf("reset action is not supported for %s helpers", domain)), nil
	}

	return successResult(fmt.Sprintf("'%s' reset successfully", entityID)), nil
}

func (h *ConsolidatedHelperHandlers) handleTimerStart(ctx context.Context, client homeassistant.Client, entityID, domain string, args map[string]any) (*mcp.ToolsCallResult, error) {
	if domain != platformTimer {
		return errorResult("start action is only supported for timer helpers"), nil
	}

	serviceData := map[string]any{attrEntityID: entityID}
	if duration, ok := args["duration"].(string); ok && duration != "" {
		serviceData["duration"] = duration
	}

	if _, err := client.CallService(ctx, platformTimer, "start", serviceData); err != nil {
		return errorResult(fmt.Sprintf("Error starting timer: %v", err)), nil
	}

	return successResult(fmt.Sprintf("Timer '%s' started successfully", entityID)), nil
}

//nolint:unparam // Error return follows handler interface pattern; errors wrapped in result
func (h *ConsolidatedHelperHandlers) handleTimerAction(ctx context.Context, client homeassistant.Client, entityID, domain, action, pastTense string) (*mcp.ToolsCallResult, error) {
	if domain != platformTimer {
		return errorResult(fmt.Sprintf("%s action is only supported for timer helpers", action)), nil
	}

	serviceData := map[string]any{attrEntityID: entityID}
	if _, err := client.CallService(ctx, platformTimer, action, serviceData); err != nil {
		return errorResult(fmt.Sprintf("Error %sing timer: %v", action[:len(action)-1], err)), nil
	}

	return successResult(fmt.Sprintf("Timer '%s' %s successfully", entityID, pastTense)), nil
}

func (h *ConsolidatedHelperHandlers) handleTimerChange(ctx context.Context, client homeassistant.Client, entityID, domain string, args map[string]any) (*mcp.ToolsCallResult, error) {
	if domain != platformTimer {
		return errorResult("change action is only supported for timer helpers"), nil
	}

	duration, ok := args["duration"].(string)
	if !ok || duration == "" {
		return errorResult("duration is required for change action"), nil
	}

	serviceData := map[string]any{
		attrEntityID: entityID,
		"duration":   duration,
	}

	if _, err := client.CallService(ctx, platformTimer, "change", serviceData); err != nil {
		return errorResult(fmt.Sprintf("Error changing timer: %v", err)), nil
	}

	return successResult(fmt.Sprintf("Timer '%s' duration changed successfully", entityID)), nil
}

//nolint:unparam // Error return follows handler interface pattern; errors wrapped in result
func (h *ConsolidatedHelperHandlers) handlePress(ctx context.Context, client homeassistant.Client, entityID, domain string) (*mcp.ToolsCallResult, error) {
	if domain != platformInputButton {
		return errorResult("press action is only supported for input_button helpers"), nil
	}

	serviceData := map[string]any{attrEntityID: entityID}
	if _, err := client.CallService(ctx, platformInputButton, "press", serviceData); err != nil {
		return errorResult(fmt.Sprintf("Error pressing button: %v", err)), nil
	}

	return successResult(fmt.Sprintf("Button '%s' pressed successfully", entityID)), nil
}

func (h *ConsolidatedHelperHandlers) handleSelect(ctx context.Context, client homeassistant.Client, entityID, domain string, args map[string]any) (*mcp.ToolsCallResult, error) {
	if domain != platformInputSelect {
		return errorResult("select action is only supported for input_select helpers"), nil
	}

	option, ok := args["option"].(string)
	if !ok || option == "" {
		return errorResult("option is required for select action"), nil
	}

	serviceData := map[string]any{
		attrEntityID: entityID,
		"option":     option,
	}

	if _, err := client.CallService(ctx, platformInputSelect, "select_option", serviceData); err != nil {
		return errorResult(fmt.Sprintf("Error selecting option: %v", err)), nil
	}

	return successResult(fmt.Sprintf("Option '%s' selected successfully for '%s'", option, entityID)), nil
}

func (h *ConsolidatedHelperHandlers) handleSetOptions(ctx context.Context, client homeassistant.Client, entityID, domain string, args map[string]any) (*mcp.ToolsCallResult, error) {
	if domain != platformInputSelect {
		return errorResult("set_options action is only supported for input_select helpers"), nil
	}

	options, ok := args["options"].([]any)
	if !ok {
		return errorResult("options parameter is required for set_options action"), nil
	}
	if len(options) == 0 {
		return errorResult("options must contain at least one value"), nil
	}

	strOptions := convertToStringSlice(options)
	if len(strOptions) == 0 {
		return errorResult("options must contain at least one string value"), nil
	}

	serviceData := map[string]any{
		attrEntityID: entityID,
		"options":    strOptions,
	}

	if _, err := client.CallService(ctx, platformInputSelect, "set_options", serviceData); err != nil {
		return errorResult(fmt.Sprintf("Error setting options: %v", err)), nil
	}

	return successResult(fmt.Sprintf("Options updated successfully for '%s'", entityID)), nil
}

//nolint:unparam // Error return follows handler interface pattern; errors wrapped in result
func (h *ConsolidatedHelperHandlers) handleReload(ctx context.Context, client homeassistant.Client, _, domain string) (*mcp.ToolsCallResult, error) {
	var serviceDomain string
	switch domain {
	case platformSchedule:
		serviceDomain = platformSchedule
	case platformGroup:
		serviceDomain = "group"
	default:
		return errorResult(fmt.Sprintf("reload action is not supported for %s helpers", domain)), nil
	}

	serviceData := map[string]any{}
	if _, err := client.CallService(ctx, serviceDomain, "reload", serviceData); err != nil {
		return errorResult(fmt.Sprintf("Error reloading: %v", err)), nil
	}

	return successResult(fmt.Sprintf("%s reloaded successfully", capitalizeFirst(domain))), nil
}

func (h *ConsolidatedHelperHandlers) handleGroupEntities(ctx context.Context, client homeassistant.Client, entityID, domain string, args map[string]any, isAdd bool) (*mcp.ToolsCallResult, error) {
	if domain != platformGroup {
		return errorResult("add_entities/remove_entities actions are only supported for group helpers"), nil
	}

	var entities []any
	var key, verb string
	var ok bool
	if isAdd {
		key = "add_entities"
		verb = "added to"
		entities, ok = args["add_entities"].([]any)
	} else {
		key = "remove_entities"
		verb = "removed from"
		entities, ok = args["remove_entities"].([]any)
	}

	if !ok {
		return errorResult(fmt.Sprintf("%s parameter is required", key)), nil
	}
	if len(entities) == 0 {
		return errorResult(fmt.Sprintf("%s must contain at least one entity", key)), nil
	}

	serviceData := map[string]any{
		attrEntityID: entityID,
		key:          entities,
	}

	if _, err := client.CallService(ctx, platformGroup, "set", serviceData); err != nil {
		return errorResult(fmt.Sprintf("Error modifying group: %v", err)), nil
	}

	return successResult(fmt.Sprintf("Entities %s '%s' successfully", verb, entityID)), nil
}

func isValidAction(action string) bool {
	for _, a := range allSupportedActions {
		if a == action {
			return true
		}
	}
	return false
}
