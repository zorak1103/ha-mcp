// Package handlers provides MCP tool handlers for Home Assistant operations.
package handlers

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/handlers/formatter"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// ConsolidatedHelperHandlers provides unified MCP tool handlers for all helper types.
type ConsolidatedHelperHandlers struct{}

// NewConsolidatedHelperHandlers creates a new ConsolidatedHelperHandlers instance.
func NewConsolidatedHelperHandlers() *ConsolidatedHelperHandlers {
	return &ConsolidatedHelperHandlers{}
}

// RegisterTools registers the consolidated helper tools with the registry.
func (h *ConsolidatedHelperHandlers) RegisterTools(registry *mcp.Registry) {
	registry.RegisterTool(h.manageHelperTool(), h.handleManageHelper)
	registry.RegisterTool(h.helperActionTool(), h.handleHelperAction)
}

// =============================================================================
// Tool Definitions
// =============================================================================

//nolint:funlen // Large schema definition requires many properties
func (h *ConsolidatedHelperHandlers) manageHelperTool() mcp.Tool {
	typeNames := make([]string, 0, len(helperTypes))
	for name := range helperTypes {
		typeNames = append(typeNames, name)
	}
	// Map order is random; the enum is echoed in argument validation errors.
	slices.Sort(typeNames)

	// Build base properties
	props := map[string]mcp.JSONSchema{
		"action": {
			Type:        "string",
			Description: "Operation to perform: list, create, update, delete, or get_details",
			Enum:        []string{"list", "create", "update", "delete", "get_details"},
		},
		"format": formatParamSchema(""),
		"verbose": {
			Type:        "boolean",
			Description: "Include additional details in list output (default: false)",
		},
		"type": {
			Type:        "string",
			Description: fmt.Sprintf("Helper type (required for create) - see Enum for the full list of %d supported types", len(typeNames)),
			Enum:        typeNames,
		},
		attrEntityID: {
			Type:        "string",
			Description: "Full entity ID (required for delete/get_details). Also required as source entity for threshold create.",
		},
		"id": {
			Type:        "string",
			Description: "Unique identifier without platform prefix (required for create)",
		},
		"name": {
			Type:        "string",
			Description: "Human-readable name (required for create)",
		},
		"icon": {
			Type:        "string",
			Description: "Icon for the helper (e.g., mdi:counter)",
		},
		"initial": {
			// Type intentionally omitted: the valid shape depends on the
			// helper type being created - bool for input_boolean, number for
			// input_number, whole number for counter, string for
			// input_text/input_select/input_datetime.
			Description: "Initial value: true/false (input_boolean), a number (input_number), a whole " +
				"number (counter), or a string (input_text, input_select, input_datetime)",
		},
		"min": {
			Type:        "number",
			Description: "Minimum value (required for input_number, optional for input_text)",
		},
		"max": {
			Type:        "number",
			Description: "Maximum value (required for input_number, optional for input_text)",
		},
		"step": {
			Type:        "number",
			Description: "Step value (input_number, counter)",
		},
		"mode": {
			Type:        "string",
			Description: "Display mode (input_number: box/slider, input_text: text/password)",
		},
		"unit_of_measurement": {
			Type:        "string",
			Description: "Unit of measurement (input_number, template_sensor)",
		},
		"pattern": {
			Type:        "string",
			Description: "Regex pattern for validation (input_text)",
		},
		"options": {
			Type:        "array",
			Description: "List of options (input_select, required)",
			Items:       &mcp.JSONSchema{Type: "string"},
		},
		"has_date": {
			Type:        "boolean",
			Description: "Include date component. At least one of has_date or has_time must be true for input_datetime.",
		},
		"has_time": {
			Type:        "boolean",
			Description: "Include time component. At least one of has_date or has_time must be true for input_datetime.",
		},
		"minimum": {
			Type:        "number",
			Description: "Minimum allowed value (counter)",
		},
		"maximum": {
			Type:        "number",
			Description: "Maximum allowed value (counter)",
		},
		"duration": {
			Type:        "string",
			Description: "Default duration in HH:MM:SS format (timer)",
		},
		"restore": {
			Type:        "boolean",
			Description: "Restore state after restart (timer, counter)",
		},
		"monday": {
			Type:        "array",
			Description: "Time blocks for Monday [{from, to}] (schedule)",
			Items:       &mcp.JSONSchema{Type: "object"},
		},
		"tuesday": {
			Type:        "array",
			Description: "Time blocks for Tuesday [{from, to}] (schedule)",
			Items:       &mcp.JSONSchema{Type: "object"},
		},
		"wednesday": {
			Type:        "array",
			Description: "Time blocks for Wednesday [{from, to}] (schedule)",
			Items:       &mcp.JSONSchema{Type: "object"},
		},
		"thursday": {
			Type:        "array",
			Description: "Time blocks for Thursday [{from, to}] (schedule)",
			Items:       &mcp.JSONSchema{Type: "object"},
		},
		"friday": {
			Type:        "array",
			Description: "Time blocks for Friday [{from, to}] (schedule)",
			Items:       &mcp.JSONSchema{Type: "object"},
		},
		"saturday": {
			Type:        "array",
			Description: "Time blocks for Saturday [{from, to}] (schedule)",
			Items:       &mcp.JSONSchema{Type: "object"},
		},
		"sunday": {
			Type:        "array",
			Description: "Time blocks for Sunday [{from, to}] (schedule)",
			Items:       &mcp.JSONSchema{Type: "object"},
		},
		"entities": {
			Type:        "array",
			Description: "Entity IDs to include (group, required)",
			Items:       &mcp.JSONSchema{Type: "string"},
		},
		"all": {
			Type:        "boolean",
			Description: "Require all entities to be on for group to be on (group)",
		},
		"group_type": {
			Type:        "string",
			Description: "Explicit group type override (group, optional): sensor, binary_sensor, light, cover, switch, fan, lock, or another group type Home Assistant offers (button, calendar, event, media_player, notify, valve). If not provided, automatically inferred from member entity domains.",
			// HA's group config flow menu (GROUP_TYPES in group/config_flow.py);
			// the handler forwards the value as the flow step.
			Enum: []string{
				"sensor", "binary_sensor", "light", "cover", "switch", "fan", "lock",
				"button", "calendar", "event", "media_player", "notify", "valve",
			},
		},
		"state": {
			Type:        "string",
			Description: "Jinja2 template for state (template_sensor and most template_* subtypes - required for template_sensor and for most template_* subtypes, optional for template_binary_sensor/template_alarm_control_panel/template_switch)",
		},
		"device_class": {
			Type:        "string",
			Description: "Device class (template_sensor, template_binary_sensor, threshold; generic_hygrostat: humidifier or dehumidifier, create default humidifier)",
		},
		"state_class": {
			Type:        "string",
			Description: "State class (template_sensor: measurement, total, total_increasing)",
		},
		"delay_on": {
			Type:        "string",
			Description: "Delay before turning on (template_binary_sensor)",
		},
		"delay_off": {
			Type:        "string",
			Description: "Delay before turning off (template_binary_sensor)",
		},
		"lower": {
			Type:        "number",
			Description: "Lower threshold value (threshold)",
		},
		"upper": {
			Type:        "number",
			Description: "Upper threshold value (threshold)",
		},
		"hysteresis": {
			Type:        "number",
			Description: "Hysteresis value (threshold)",
		},
		"source": {
			Type:        "string",
			Description: "Source sensor entity ID (derivative, integral, required)",
		},
		"round": {
			Type:        "number",
			Description: "Decimal places to round (derivative, integral)",
		},
		"time_window": {
			Type:        "string",
			Description: "Time window for derivative calculation (derivative)",
		},
		"max_sub_interval": {
			Type:        "string",
			Description: "Recalculate at least this often even when the source reports nothing, as a duration like '00:01:00' (derivative, integral). 'none' removes it.",
		},
		"unit_time": {
			Type:        "string",
			Description: "Time unit: s, min, h, d (derivative, integral)",
		},
		"unit_prefix": {
			Type:        "string",
			Description: "Unit prefix: none, k, M, G, T (derivative, integral)",
		},
		"method": {
			Type:        "string",
			Description: "Integration method: trapezoidal, left, right (integral)",
		},
	}

	// Merge extended properties for new helper types
	for k, v := range buildExtendedHelperProperties() {
		props[k] = v
	}

	// Merge template subtype properties (button/cover/device_tracker/event/
	// fan/image/light/lock/number/select/switch/update/vacuum/weather/
	// alarm_control_panel) - skip any name already declared above (state,
	// min, max, step, device_class, unit_of_measurement, icon, ...) so a
	// shared field name keeps its existing single definition.
	for k, v := range templateHelperProperties() {
		if _, exists := props[k]; !exists {
			props[k] = v
		}
	}

	return mcp.Tool{
		Name: "manage_helper",
		Description: `Manage Home Assistant helpers - list, create, update, delete, or get details.

Helper Types:
- Input helpers: input_boolean, input_number, input_text, input_select, input_datetime, input_button
- Stateful helpers: counter, timer, schedule
- Entity grouping: group
- Advanced helpers: template_sensor, template_binary_sensor, threshold, derivative, integral
- Template subtypes: template_alarm_control_panel, template_button, template_cover, template_device_tracker, template_event, template_fan, template_image, template_light, template_lock, template_number, template_select, template_switch, template_update, template_vacuum, template_weather
- Utility helpers: utility_meter, min_max, statistics, trend, filter
- Random generators: random_sensor, random_binary_sensor
- Time-based: tod (Time of Day)
- Climate/Environment: generic_thermostat, generic_hygrostat
- Entity converters: switch_as_x

Actions:
- list: List all helpers (optional: format=natural|json, verbose=true|false)
- create: Create a new helper (requires type, id, name)
- update: Update an existing helper (requires entity_id; supports all helper types including Config Entry helpers via Options Flow). icon is accepted on every type. Other fields accepted per type:` + updatableFieldsDescription() + `
- delete: Delete an existing helper (requires entity_id)
- get_details: Get helper details (requires entity_id); also returns a 'configuration' block with every stored option/storage field not shown elsewhere`,
		InputSchema: mcp.JSONSchema{
			Type:        "object",
			Description: "Helper management operation",
			Properties:  props,
			Required:    []string{"action"},
		},
	}
}

func (h *ConsolidatedHelperHandlers) helperActionTool() mcp.Tool {
	return mcp.Tool{
		Name: "helper_action",
		Description: `Execute runtime actions on Home Assistant helpers.

Actions by helper type:
- input_boolean: toggle
- input_number/text/datetime: set (requires value)
- input_select: select (requires option), set_options (requires options)
- input_button: press
- counter: increment, decrement, reset, set (requires value)
- timer: start (optional duration), pause, cancel, finish, change (requires duration)
- schedule: reload
- group: add_entities, remove_entities, reload
- integral: reset`,
		InputSchema: mcp.JSONSchema{
			Type:        "object",
			Description: "Helper action parameters",
			Properties: map[string]mcp.JSONSchema{
				attrEntityID: {
					Type:        "string",
					Description: "Full entity ID of the helper",
				},
				"action": {
					Type:        "string",
					Description: "Action to perform",
					Enum:        allSupportedActions,
				},
				"value": {
					Type:        "string",
					Description: "Value for set actions (type depends on helper)",
				},
				"duration": {
					Type:        "string",
					Description: "Duration in HH:MM:SS format for timer start/change",
				},
				"option": {
					Type:        "string",
					Description: "Option to select for input_select",
				},
				"options": {
					Type:        "array",
					Description: "New options list for input_select set_options",
					Items:       &mcp.JSONSchema{Type: "string"},
				},
				"add_entities": {
					Type:        "array",
					Description: "Entities to add to group",
					Items:       &mcp.JSONSchema{Type: "string"},
				},
				"remove_entities": {
					Type:        "array",
					Description: "Entities to remove from group",
					Items:       &mcp.JSONSchema{Type: "string"},
				},
			},
			Required: []string{attrEntityID, "action"},
		},
	}
}

// =============================================================================
// Handler: manage_helper
// =============================================================================

func (h *ConsolidatedHelperHandlers) handleManageHelper(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	action, _ := args["action"].(string)
	if action == "" {
		return errorResult("action is required"), nil
	}

	switch action {
	case "list":
		return h.handleList(ctx, client, args)
	case "create":
		return h.handleCreate(ctx, client, args)
	case helperActionUpdate:
		return h.handleUpdate(ctx, client, args)
	case "delete":
		return h.handleDelete(ctx, client, args)
	case "get_details":
		return h.handleGetDetails(ctx, client, args)
	default:
		return errorResult(fmt.Sprintf("invalid action: %s (must be list, create, update, delete, or get_details)", action)), nil
	}
}

func (h *ConsolidatedHelperHandlers) handleList(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	helpers, err := client.ListHelpers(ctx)
	if err != nil {
		return errorResult(fmt.Sprintf("Error listing helpers: %v", err)), nil
	}

	formatStr, _ := args["format"].(string)
	format := formatter.ParseFormat(formatStr)
	verbose, _ := args["verbose"].(bool)

	helperFormatter := formatter.NewHelperFormatter(format)
	opts := formatter.HelperListOptions{
		Verbose:     verbose,
		GroupByType: true,
	}

	output, err := helperFormatter.FormatList(ctx, helpers, opts)
	if err != nil {
		return errorResult(fmt.Sprintf("Error formatting helpers: %v", err)), nil
	}

	return successResult(output), nil
}

func (h *ConsolidatedHelperHandlers) handleDelete(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	entityID, _ := args[attrEntityID].(string)
	if entityID == "" {
		return errorResult("entity_id is required for delete action"), nil
	}

	if err := ValidateEntityID(entityID); err != nil {
		return errorResult(err.Error()), nil
	}

	// Reject a same-domain entity that isn't actually a helper before doing
	// anything else - same gap checkHelperOnlyDomain closed for update
	// (issue #206 review, W4): without this, DeleteHelper routes any entity
	// carrying a config_entry_id to DeleteConfigEntry, which for a real
	// integration entity (light.hue_office, a Zigbee switch.*, ...) deletes
	// the whole integration, not just that entity.
	entityDomain, _ := ParseHelperEntityID(entityID)
	if err := checkHelperOnlyDomain(ctx, client, entityID, entityDomain); err != nil {
		return errorResult(err.Error()), nil
	}

	if err := client.DeleteHelper(ctx, entityID); err != nil {
		return errorResult(fmt.Sprintf("Error deleting helper: %v", err)), nil
	}

	successMsg := fmt.Sprintf("Helper '%s' deleted successfully", entityID)
	if !waitForEntityDisappear(ctx, client, entityID) {
		successMsg += " (warning: helper entity may still be visible briefly)"
	}

	return successResult(successMsg), nil
}

// =============================================================================
// Utility Functions
// =============================================================================

func errorResult(msg string) *mcp.ToolsCallResult {
	return &mcp.ToolsCallResult{
		Content: []mcp.ContentBlock{mcp.NewTextContent(msg)},
		IsError: true,
	}
}

func successResult(msg string) *mcp.ToolsCallResult {
	return &mcp.ToolsCallResult{
		Content: []mcp.ContentBlock{mcp.NewTextContent(msg)},
	}
}

func formatHelperType(helperType string) string {
	switch helperType {
	case "template_sensor":
		return "Template sensor"
	case "template_binary_sensor":
		return "Template binary sensor"
	default:
		return strings.ReplaceAll(helperType, "_", " ")
	}
}

func convertToStringSlice(arr []any) []string {
	result := make([]string, 0, len(arr))
	for _, v := range arr {
		if s, ok := v.(string); ok {
			result = append(result, s)
		}
	}
	return result
}

func capitalizeFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
