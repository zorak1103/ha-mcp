package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/handlers/formatter"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// Entity action constants.
const (
	entityActionGet    = "get"
	entityActionUpdate = "update"
	entityActionDelete = "delete"

	formatNatural = "natural"
	noneValue     = "none"
)

// EntityManageHandlers provides handlers for entity registry management.
type EntityManageHandlers struct{}

// NewEntityManageHandlers creates a new EntityManageHandlers instance.
func NewEntityManageHandlers() *EntityManageHandlers {
	return &EntityManageHandlers{}
}

// RegisterTools registers the manage_entity tool with the registry.
func (h *EntityManageHandlers) RegisterTools(registry *mcp.Registry) {
	registry.RegisterTool(h.manageEntityTool(), h.handleManageEntity)
}

// =============================================================================
// Tool Definition
// =============================================================================

func (h *EntityManageHandlers) manageEntityTool() mcp.Tool {
	return mcp.Tool{
		Name: "manage_entity",
		Description: `Manage Home Assistant entity registry entries - get, update, or delete.

Actions:
- get: Get entity registry details (requires entity_id)
- update: Update entity registry entry (requires entity_id and at least one field to update)
- delete: Delete entity from registry (requires entity_id)

Safe fields that can be updated:
- name: Custom display name. Precedence: registry name (this field) > automation alias > auto-generated slug.
  Empty string clears the registry override (stored as null) — HA then shows the automation alias again.
  When renaming via new_entity_id, always set name= in the same call to avoid the slug flashing as the display name.
- icon: Custom icon like 'mdi:lightbulb' (empty string removes override)
- area_id: Area assignment (empty string removes)
- disabled_by: 'user' to disable, 'none' to enable
- hidden_by: 'user' to hide, 'none' to show
- labels: Array of label strings; use label_mode to control merge behavior
- aliases: Array of alternative name strings; use alias_mode to control merge behavior
- label_mode: 'add' (default, append), 'remove' (subtract), 'replace' (full replacement)
- alias_mode: 'add' (default, append), 'remove' (subtract), 'replace' (full replacement; a stored placeholder for the entity's own name is kept)
- new_entity_id: Rename entity ID (must be valid format 'domain.object_id')
- unit_of_measurement: Display unit of a sensor (e.g. 'L/min' for a sensor measuring m³/h); Home Assistant converts the value (empty string clears)
- display_precision: Decimal places shown for a sensor, 0-6 (empty string clears)`,
		InputSchema: h.buildEntityManageSchema(),
	}
}

func (h *EntityManageHandlers) buildEntityManageSchema() mcp.JSONSchema {
	return mcp.JSONSchema{
		Type:        "object",
		Description: "Entity registry management operation",
		Properties: map[string]mcp.JSONSchema{
			"action": {
				Type:        "string",
				Description: "Operation to perform: get, update, delete",
				Enum:        []string{"get", "update", "delete"},
			},
			attrEntityID: {
				Type:        "string",
				Description: "Entity ID (e.g., 'light.living_room'). Required for all actions.",
			},
			"name": {
				Type:        "string",
				Description: "Custom display name (update only). Takes highest precedence: registry name > automation alias > auto-slug. Empty string clears the override (stored as null) — HA then shows the automation alias. Set alongside new_entity_id to avoid slug flashing as display name.",
			},
			"icon": {
				Type:        "string",
				Description: "Custom icon (update only, e.g., 'mdi:lightbulb', empty string removes override)",
			},
			"area_id": {
				Type:        "string",
				Description: "Area ID (update only, empty string removes assignment)",
			},
			"disabled_by": {
				Type:        "string",
				Description: "Disable status (update only): 'user' to disable, 'none' to enable",
				Enum:        []string{"user", "none"},
			},
			"hidden_by": {
				Type:        "string",
				Description: "Hidden status (update only): 'user' to hide, 'none' to show",
				Enum:        []string{"user", "none"},
			},
			"labels": {
				Type:        "array",
				Description: "Labels array (update only); use label_mode to control merge behavior",
				Items:       &mcp.JSONSchema{Type: "string"},
			},
			"aliases": {
				Type:        "array",
				Description: "Aliases array (update only); use alias_mode to control merge behavior",
				Items:       &mcp.JSONSchema{Type: "string"},
			},
			"label_mode": arrayModeSchema("labels"),
			"alias_mode": arrayModeSchema("aliases"),
			"new_entity_id": {
				Type:        "string",
				Description: "New entity ID for renaming (update only, must be in format 'domain.object_id')",
			},
			optionUnitOfMeasurement: displayUnitSchema(),
			optionDisplayPrecision:  displayPrecisionSchema(),
			"format":                formatParamSchema(""),
		},
		Required: []string{"action"},
	}
}

// =============================================================================
// Handler Implementation
// =============================================================================

func (h *EntityManageHandlers) handleManageEntity(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	action, ok := args["action"].(string)
	if !ok || action == "" {
		return errorResult("action is required and must be a string (get, update, or delete)"), nil
	}

	format := formatNatural
	if f, ok := args["format"].(string); ok && f != "" {
		format = f
	}

	switch action {
	case entityActionGet:
		return h.handleGetEntity(ctx, client, args, format)
	case entityActionUpdate:
		return h.handleUpdateEntity(ctx, client, args, format)
	case entityActionDelete:
		return h.handleDeleteEntity(ctx, client, args, format)
	default:
		return errorResult(fmt.Sprintf("unsupported action '%s'. Valid actions: get, update, delete", action)), nil
	}
}

func (h *EntityManageHandlers) handleGetEntity(ctx context.Context, client homeassistant.Client, args map[string]any, format string) (*mcp.ToolsCallResult, error) {
	entityID, ok := args[attrEntityID].(string)
	if !ok || entityID == "" {
		return errorResult("entity_id is required for get action"), nil
	}

	// The registry list has no aliases, so read the single entry.
	entry, err := client.GetEntityRegistryEntry(ctx, entityID)
	if isNotFoundError(err) {
		return errorResult(entityNotRegisteredMessage(entityID)), nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get entity registry entry: %w", err)
	}

	if format == formatJSON {
		return h.formatEntityJSON(entry)
	}
	return h.formatEntityNatural(entry, registryEntryDisplayName(ctx, client, entry)), nil
}

func (h *EntityManageHandlers) handleUpdateEntity(ctx context.Context, client homeassistant.Client, args map[string]any, format string) (*mcp.ToolsCallResult, error) {
	entityID, ok := args[attrEntityID].(string)
	if !ok || entityID == "" {
		return errorResult("entity_id is required for update action"), nil
	}

	if err := validateNewEntityIDArg(args); err != nil {
		return errorResult(err.Error()), nil
	}

	oldEntityID := entityID
	config, hasFields := h.buildEntityUpdateConfig(args)

	labelMode, err := getArrayMode(args, "label_mode")
	if err != nil {
		return errorResult(err.Error()), nil
	}
	aliasMode, err := getArrayMode(args, "alias_mode")
	if err != nil {
		return errorResult(err.Error()), nil
	}
	labels, hasLabels, refusal := parseLabelsArg(args)
	if refusal != nil {
		return refusal, nil
	}
	aliases, hasAliases := getStringSlice(args, "aliases")
	aliases = namedAliases(aliases)

	res, updatedLabelsOrAliases, labelWarning := h.applyEntityLabelAndAliasUpdates(
		ctx, client, entityID, &config, labels, aliases, hasLabels, hasAliases, labelMode, aliasMode)
	if res != nil {
		return res, nil
	}
	optionChanges, err := applySensorOptionArgs(ctx, client, entityID, args, &config)
	if err != nil {
		return errorResult(err.Error()), nil
	}
	hasFields = hasFields || updatedLabelsOrAliases || len(optionChanges) > 0

	if !hasFields {
		return errorResult("at least one field must be provided for update (name, icon, area_id, disabled_by, hidden_by, labels, aliases, new_entity_id, unit_of_measurement, display_precision)"), nil
	}

	// Update entity
	updated, err := client.UpdateEntityRegistryEntry(ctx, entityID, config)
	if err != nil {
		return nil, fmt.Errorf("failed to update entity: %w", err)
	}

	result, err := h.formatUpdatedEntity(updated, oldEntityID, format)
	if err != nil {
		return nil, err
	}
	result = appendResultWarning(result, labelWarning)
	return appendResultWarning(result, displayUnitWarning(ctx, client, updated, optionChanges)), nil
}

// validateNewEntityIDArg checks the format of new_entity_id when it is supplied.
func validateNewEntityIDArg(args map[string]any) error {
	newEntityID, ok := args["new_entity_id"].(string)
	if !ok || newEntityID == "" {
		return nil
	}
	if err := ValidateEntityID(newEntityID); err != nil {
		return fmt.Errorf("invalid new_entity_id: %w", err)
	}
	return nil
}

// formatUpdatedEntity renders the entry an update returned in the requested format.
func (h *EntityManageHandlers) formatUpdatedEntity(updated *homeassistant.EntityRegistryEntry, oldEntityID, format string) (*mcp.ToolsCallResult, error) {
	if format == formatJSON {
		return h.formatEntityJSON(updated)
	}
	return h.formatEntityNaturalWithSuccess(updated, oldEntityID), nil
}

// applyEntityLabelAndAliasUpdates validates caller-supplied labels against the label registry
// and, if labels or aliases were supplied, fetches the entity's current registry entry to merge
// add/remove modes onto, writing the merged result into config. Returns a non-nil res to
// short-circuit the caller on validation or fetch failure; updated reports whether config.Labels
// or config.Aliases was written (equivalent to the caller's own hasFields flag); warning is
// non-empty when the label registry couldn't be (re-)verified and the write proceeded unchecked
// - the caller must surface it rather than reporting bare success.
func (h *EntityManageHandlers) applyEntityLabelAndAliasUpdates(
	ctx context.Context,
	client homeassistant.Client,
	entityID string,
	config *homeassistant.EntityRegistryUpdateConfig,
	labels, aliases []string,
	hasLabels, hasAliases bool,
	labelMode, aliasMode string,
) (res *mcp.ToolsCallResult, updated bool, warning string) {
	if !hasLabels && !hasAliases {
		return nil, false, ""
	}

	if hasLabels {
		guard := labelWriteGuardError(ctx, client, labels, labelMode)
		if guard.Refusal != nil {
			return guard.Refusal, false, ""
		}
		warning = guard.Warning
	}

	entry, fetchErr := h.fetchEntityForMerge(ctx, client, entityID, labelMode, hasLabels, hasAliases)
	if fetchErr != nil {
		return errorResult(fetchErr.Error()), false, ""
	}

	if hasLabels {
		config.Labels = applyArrayMode(entry.Labels, labels, labelMode)
	}
	if hasAliases {
		config.Aliases = mergeEntityAliases(entry.Aliases, aliases, aliasMode)
	}
	return nil, true, warning
}

func (h *EntityManageHandlers) handleDeleteEntity(ctx context.Context, client homeassistant.Client, args map[string]any, format string) (*mcp.ToolsCallResult, error) {
	entityID, ok := args[attrEntityID].(string)
	if !ok || entityID == "" {
		return errorResult("entity_id is required for delete action"), nil
	}

	if err := client.RemoveEntityRegistryEntry(ctx, entityID); err != nil {
		return nil, fmt.Errorf("failed to delete entity: %w", err)
	}

	if format == formatJSON {
		data, err := json.Marshal(map[string]any{attrEntityID: entityID, "deleted": true})
		if err != nil {
			return nil, fmt.Errorf("failed to marshal result: %w", err)
		}
		return textResult(string(data)), nil
	}
	return textResult(fmt.Sprintf("Entity '%s' deleted from registry.", entityID)), nil
}

// fetchEntityForMerge fetches the entity registry entry for label/alias merge.
// It reads the single entry, uncached, because the registry list has no aliases.
// Skips the registry call when only labels are replaced (no current values
// needed); an alias replace needs the stored computed-name placeholder. Returns a
// not-found error when the entity is absent from the registry. Never returns a nil
// pointer when err is nil.
func (h *EntityManageHandlers) fetchEntityForMerge(
	ctx context.Context,
	client homeassistant.Client,
	entityID string,
	labelMode string,
	hasLabels, hasAliases bool,
) (*homeassistant.EntityRegistryEntry, error) {
	if !hasAliases && (!hasLabels || labelMode == arrayModeReplace) {
		return &homeassistant.EntityRegistryEntry{}, nil
	}
	entry, err := client.GetEntityRegistryEntry(ctx, entityID)
	if isNotFoundError(err) {
		return nil, errors.New(entityNotRegisteredMessage(entityID))
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read the stored entry, nothing was changed: %w", err)
	}
	return entry, nil
}

func entityNotRegisteredMessage(entityID string) string {
	return fmt.Sprintf("entity '%s' not found in registry", entityID)
}

// mergeEntityAliases applies mode to the stored aliases. A replace keeps the
// stored computed-name placeholder (""), first or last as it was: callers never
// see it, so they cannot pass it along, and without it voice assistants no longer
// match the entity's own name.
func mergeEntityAliases(current, provided []string, mode string) []string {
	if mode != arrayModeReplace || !slices.Contains(current, "") {
		return applyArrayMode(current, provided, mode)
	}
	if current[0] == "" {
		return append([]string{""}, provided...)
	}
	return append(slices.Clone(provided), "")
}

// namedAliases returns aliases without blank ones, never nil. "" stands for Home
// Assistant's computed-name placeholder (see EntityRegistryEntry.Aliases): it is
// not shown, and a "" in the caller's aliases is ignored.
func namedAliases(aliases []string) []string {
	named := make([]string, 0, len(aliases))
	for _, alias := range aliases {
		if strings.TrimSpace(alias) != "" {
			named = append(named, alias)
		}
	}
	return named
}

// =============================================================================
// Helper Functions
// =============================================================================

func (h *EntityManageHandlers) buildEntityUpdateConfig(args map[string]any) (homeassistant.EntityRegistryUpdateConfig, bool) {
	config := homeassistant.EntityRegistryUpdateConfig{}
	hasFields := false

	if name, ok := args["name"].(string); ok {
		config.Name = &name
		hasFields = true
	}

	if icon, ok := args["icon"].(string); ok {
		config.Icon = &icon
		hasFields = true
	}

	if areaID, ok := args["area_id"].(string); ok {
		config.AreaID = &areaID
		hasFields = true
	}

	if disabledBy, ok := args["disabled_by"].(string); ok {
		switch disabledBy {
		case "":
			// Explicit empty string = no change; omit so HA's enum validation
			// never sees "" (issue #264).
		case noneValue:
			// Clear sentinel: ws_client_impl sends this as JSON null, which is
			// the only value HA accepts for re-enabling ("" is rejected).
			disabledClear := ""
			config.DisabledBy = &disabledClear
			hasFields = true
		default:
			config.DisabledBy = &disabledBy
			hasFields = true
		}
	}

	if hiddenBy, ok := args["hidden_by"].(string); ok {
		switch hiddenBy {
		case "":
			// Explicit empty string = no change; omit (issue #264).
		case noneValue:
			// Clear sentinel: sent as JSON null by ws_client_impl.
			disabledClear := ""
			config.HiddenBy = &disabledClear
			hasFields = true
		default:
			config.HiddenBy = &hiddenBy
			hasFields = true
		}
	}

	if newEntityID, ok := args["new_entity_id"].(string); ok && newEntityID != "" {
		config.NewEntityID = &newEntityID
		hasFields = true
	}

	return config, hasFields
}

// =============================================================================
// Formatters
// =============================================================================

// registryEntryDisplayName returns the HA display name of entry, looking up its
// device (a failed device registry fetch degrades to the name without it).
func registryEntryDisplayName(ctx context.Context, client homeassistant.Client, entry *homeassistant.EntityRegistryEntry) string {
	var device *homeassistant.DeviceRegistryEntry
	if entry.DeviceID != "" {
		if d, ok := deviceRegistryByID(ctx, client)[entry.DeviceID]; ok {
			device = &d
		}
	}
	return entry.DisplayName(device)
}

// formatEntityNatural renders a registry entry. displayName, when non-empty, is
// shown as a "Display name:" line after the user-set "Name:" field.
func (h *EntityManageHandlers) formatEntityNatural(entry *homeassistant.EntityRegistryEntry, displayName string) *mcp.ToolsCallResult {
	var parts []string
	parts = append(parts, fmt.Sprintf("Entity ID: %s", entry.EntityID))

	if entry.Name != "" {
		parts = append(parts, fmt.Sprintf("Name: %s", entry.Name))
	}

	if displayName != "" {
		parts = append(parts, fmt.Sprintf("Display name: %s", formatter.SanitizeDisplayName(displayName)))
	}

	if entry.Platform != "" {
		parts = append(parts, fmt.Sprintf("Platform: %s", entry.Platform))
	}

	if entry.AreaID != "" {
		parts = append(parts, fmt.Sprintf("Area ID: %s", entry.AreaID))
	}

	if entry.Icon != "" {
		parts = append(parts, fmt.Sprintf("Icon: %s", entry.Icon))
	}

	if entry.DisabledBy != "" {
		parts = append(parts, fmt.Sprintf("Disabled by: %s", entry.DisabledBy))
	}

	if entry.HiddenBy != "" {
		parts = append(parts, fmt.Sprintf("Hidden by: %s", entry.HiddenBy))
	}

	if len(entry.Labels) > 0 {
		parts = append(parts, fmt.Sprintf("Labels: %s", strings.Join(entry.Labels, ", ")))
	}

	if aliases := namedAliases(entry.Aliases); len(aliases) > 0 {
		parts = append(parts, fmt.Sprintf("Aliases: %s", strings.Join(aliases, ", ")))
	}

	if options := formatSensorOptions(entry); options != "" {
		parts = append(parts, "Sensor options: "+options)
	}

	if entry.DeviceID != "" {
		parts = append(parts, fmt.Sprintf("Device ID: %s", entry.DeviceID))
	}

	if entry.ConfigEntryID != "" {
		parts = append(parts, fmt.Sprintf("Config Entry ID: %s", entry.ConfigEntryID))
	}

	return textResult(strings.Join(parts, "\n"))
}

func (h *EntityManageHandlers) formatEntityNaturalWithSuccess(entry *homeassistant.EntityRegistryEntry, oldEntityID string) *mcp.ToolsCallResult {
	details := h.formatEntityNatural(entry, "").Content[0].Text

	// Show rename info if entity ID changed
	if oldEntityID != entry.EntityID {
		return textResult(fmt.Sprintf("Entity renamed from %s to %s.\n\n%s", oldEntityID, entry.EntityID, details))
	}

	return textResult(fmt.Sprintf("Entity '%s' updated successfully.\n\n%s", entry.EntityID, details))
}

func (h *EntityManageHandlers) formatEntityJSON(entry *homeassistant.EntityRegistryEntry) (*mcp.ToolsCallResult, error) {
	shown := *entry
	shown.Options = shownEntityOptions(entry)
	shown.Aliases = namedAliases(entry.Aliases)
	data, err := json.Marshal(shown)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal entity: %w", err)
	}
	return textResult(string(data)), nil
}
