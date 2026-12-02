package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// Device action constants.
const (
	deviceActionGet    = "get"
	deviceActionUpdate = "update"
	deviceActionDelete = "delete"
)

// DeviceManageHandlers provides handlers for device registry management.
type DeviceManageHandlers struct{}

// NewDeviceManageHandlers creates a new DeviceManageHandlers instance.
func NewDeviceManageHandlers() *DeviceManageHandlers {
	return &DeviceManageHandlers{}
}

// RegisterTools registers the manage_device tool with the registry.
func (h *DeviceManageHandlers) RegisterTools(registry *mcp.Registry) {
	registry.RegisterTool(h.manageDeviceTool(), h.handleManageDevice)
}

// =============================================================================
// Tool Definition
// =============================================================================

func (h *DeviceManageHandlers) manageDeviceTool() mcp.Tool {
	return mcp.Tool{
		Name: "manage_device",
		Description: `Manage Home Assistant device registry entries - get, update, or delete.

Actions:
- get: Get device registry details (requires device_id)
- update: Update device registry entry (requires device_id and at least one field to update)
- delete: Delete device from registry (requires device_id; the integration must support device removal).
  Every config entry is checked before anything is removed; a refusal names a way forward
  (manage_config_entry delete when the device is the only one of its config entry).
  The result lists entities of other integrations that HA kept without a device (orphans).
  dry_run=true previews removability, config entries and the entities that would be removed or kept; nothing is changed.

Safe fields that can be updated:
- name_by_user: Custom display name (empty string removes override)
- area_id: Area assignment (empty string removes)
- disabled_by: 'user' to disable, 'none' to enable
- labels: Array of label strings; use label_mode to control merge behavior
- label_mode: 'add' (default, append), 'remove' (subtract), 'replace' (full replacement)`,
		InputSchema: mcp.JSONSchema{
			Type:        "object",
			Description: "Device registry management operation",
			Properties: map[string]mcp.JSONSchema{
				"action": {
					Type:        "string",
					Description: "Operation to perform: get, update, delete",
					Enum:        []string{"get", "update", "delete"},
				},
				"device_id": {
					Type:        "string",
					Description: "Device ID. Required for all actions.",
				},
				"name_by_user": {
					Type:        "string",
					Description: "Custom display name (update only, empty string removes override)",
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
				"labels": {
					Type:        "array",
					Description: "Labels array (update only); use label_mode to control merge behavior",
					Items:       &mcp.JSONSchema{Type: "string"},
				},
				"label_mode": arrayModeSchema("labels"),
				"dry_run": {
					Type:        "boolean",
					Description: "delete only: preview what would be removed and kept; nothing is changed",
				},
				"format": formatParamSchema(""),
			},
			Required: []string{"action"},
		},
	}
}

// =============================================================================
// Handler Implementation
// =============================================================================

func (h *DeviceManageHandlers) handleManageDevice(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	action, ok := args["action"].(string)
	if !ok || action == "" {
		return errorResult("action is required and must be a string (get, update, or delete)"), nil
	}

	format := formatNatural
	if f, ok := args["format"].(string); ok && f != "" {
		format = f
	}

	dryRun, err := parseBoolArg(args, "dry_run")
	if err != nil {
		return errorResult(err.Error()), nil
	}
	// The tool otherwise ignores inapplicable args; dry_run must not be ignored,
	// or an update the caller meant as a preview would really be written.
	if dryRun && (action == deviceActionGet || action == deviceActionUpdate) {
		return errorResult("dry_run applies to action=delete only"), nil
	}

	switch action {
	case deviceActionGet:
		return h.handleGetDevice(ctx, client, args, format)
	case deviceActionUpdate:
		return h.handleUpdateDevice(ctx, client, args, format)
	case deviceActionDelete:
		return h.handleDeleteDevice(ctx, client, args, format, dryRun)
	default:
		return errorResult(fmt.Sprintf("unsupported action '%s'. Valid actions: get, update, delete", action)), nil
	}
}

func (h *DeviceManageHandlers) handleGetDevice(ctx context.Context, client homeassistant.Client, args map[string]any, format string) (*mcp.ToolsCallResult, error) {
	deviceID, ok := args["device_id"].(string)
	if !ok || deviceID == "" {
		return errorResult("device_id is required for get action"), nil
	}

	// Get device registry
	registry, err := client.GetDeviceRegistry(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get device registry: %w", err)
	}

	// Find device
	for _, entry := range registry {
		if entry.ID == deviceID {
			if format == formatJSON {
				return h.formatDeviceJSON(&entry)
			}
			return h.formatDeviceNatural(&entry), nil
		}
	}

	return errorResult(fmt.Sprintf("device '%s' not found in registry", deviceID)), nil
}

func (h *DeviceManageHandlers) handleUpdateDevice(ctx context.Context, client homeassistant.Client, args map[string]any, format string) (*mcp.ToolsCallResult, error) {
	deviceID, ok := args["device_id"].(string)
	if !ok || deviceID == "" {
		return errorResult("device_id is required for update action"), nil
	}

	config, hasFields := h.buildDeviceUpdateConfig(args)

	labelMode, err := getArrayMode(args, "label_mode")
	if err != nil {
		return errorResult(err.Error()), nil
	}
	labels, hasLabels, refusal := parseLabelsArg(args)
	if refusal != nil {
		return refusal, nil
	}

	var labelWarning string
	if hasLabels {
		guard := labelWriteGuardError(ctx, client, labels, labelMode)
		if guard.Refusal != nil {
			return guard.Refusal, nil
		}
		labelWarning = guard.Warning
		entry, fetchErr := h.fetchDeviceForMerge(ctx, client, deviceID, labelMode)
		if fetchErr != nil {
			return errorResult(fetchErr.Error()), nil
		}
		config.Labels = applyArrayMode(entry.Labels, labels, labelMode)
		hasFields = true
	}

	if !hasFields {
		return errorResult("at least one field must be provided for update (name_by_user, area_id, disabled_by, labels)"), nil
	}

	// Update device
	updated, err := client.UpdateDeviceRegistryEntry(ctx, deviceID, config)
	if err != nil {
		return nil, fmt.Errorf("failed to update device: %w", err)
	}

	if format == formatJSON {
		res, jsonErr := h.formatDeviceJSON(updated)
		return appendResultWarning(res, labelWarning), jsonErr
	}
	return appendResultWarning(h.formatDeviceNaturalWithSuccess(updated), labelWarning), nil
}

func (h *DeviceManageHandlers) handleDeleteDevice(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
	format string,
	dryRun bool,
) (*mcp.ToolsCallResult, error) {
	deviceID, ok := args["device_id"].(string)
	if !ok || deviceID == "" {
		return errorResult("device_id is required for delete action"), nil
	}

	dc, notFound, err := loadDeviceDeleteContext(ctx, client, deviceID)
	if notFound != nil || err != nil {
		return notFound, err
	}
	if dryRun {
		return deviceDeleteDryRun(dc, format)
	}

	if block := findRemovalBlock(dc.device, dc.devices, dc.configEntries); block != nil {
		return errorResult(fmt.Sprintf("failed to delete device '%s': integration %s does not support device removal; %s",
			deviceID, block.Domain, block.Hint)), nil
	}

	present, missing := splitConfigEntries(dc.device, dc.configEntries)
	if len(present) == 0 {
		return errorResult(fmt.Sprintf("failed to delete device '%s': nothing was removed: %s", deviceID, noConfigEntryReason)), nil
	}

	// Snapshot the device's entities before the delete; a failed read only
	// costs the orphan report, never the delete.
	before := deviceEntities(deviceID, dc.entities)
	if removeErr := removeDeviceConfigEntries(ctx, client, dc.device, dc.configEntries); removeErr != nil {
		return errorResult(fmt.Sprintf("failed to delete device '%s': %s", deviceID, removeErr.Error())), nil
	}

	orphans, warning := reportDeviceOrphans(ctx, client, &dc.device, before, dc.entitiesErr)
	res, err := formatDeviceDeleteResult(deviceID, orphans, format)
	if len(missing) > 0 {
		res = appendResultWarning(res, fmt.Sprintf("the device also lists config entries that no longer exist (%s); "+
			"HA may keep the device - check with manage_device(action='get')", strings.Join(missing, ", ")))
	}
	return appendResultWarning(res, warning), err
}

// fetchDeviceForMerge fetches the device registry entry for label merge.
// Skips the registry call when label mode is replace. Returns a not-found error
// for add/remove mode when the device is absent. Never returns a nil pointer when
// err is nil.
func (h *DeviceManageHandlers) fetchDeviceForMerge(
	ctx context.Context,
	client homeassistant.Client,
	deviceID string,
	labelMode string,
) (*homeassistant.DeviceRegistryEntry, error) {
	if labelMode == arrayModeReplace {
		return &homeassistant.DeviceRegistryEntry{}, nil
	}
	registry, err := client.GetDeviceRegistry(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get device registry: %w", err)
	}
	for i := range registry {
		if registry[i].ID == deviceID {
			return &registry[i], nil
		}
	}
	return nil, fmt.Errorf("device '%s' not found in registry", deviceID)
}

// =============================================================================
// Helper Functions
// =============================================================================

func (h *DeviceManageHandlers) buildDeviceUpdateConfig(args map[string]any) (homeassistant.DeviceRegistryUpdateConfig, bool) {
	config := homeassistant.DeviceRegistryUpdateConfig{}
	hasFields := false

	if nameByUser, ok := args["name_by_user"].(string); ok {
		config.NameByUser = &nameByUser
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
		case "none":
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

	return config, hasFields
}

// =============================================================================
// Formatters
// =============================================================================

func (h *DeviceManageHandlers) formatDeviceNatural(entry *homeassistant.DeviceRegistryEntry) *mcp.ToolsCallResult {
	var parts []string
	parts = append(parts, fmt.Sprintf("Device ID: %s", entry.ID))

	if entry.Name != "" {
		parts = append(parts, fmt.Sprintf("Name: %s", entry.Name))
	}

	if entry.NameByUser != "" {
		parts = append(parts, fmt.Sprintf("Name by user: %s", entry.NameByUser))
	}

	if entry.Manufacturer != "" {
		parts = append(parts, fmt.Sprintf("Manufacturer: %s", entry.Manufacturer))
	}

	if string(entry.Model) != "" {
		parts = append(parts, fmt.Sprintf("Model: %s", string(entry.Model)))
	}

	if entry.AreaID != "" {
		parts = append(parts, fmt.Sprintf("Area ID: %s", entry.AreaID))
	}

	if entry.DisabledBy != "" {
		parts = append(parts, fmt.Sprintf("Disabled by: %s", entry.DisabledBy))
	}

	if len(entry.Labels) > 0 {
		parts = append(parts, fmt.Sprintf("Labels: %s", strings.Join(entry.Labels, ", ")))
	}

	if string(entry.SWVersion) != "" {
		parts = append(parts, fmt.Sprintf("SW Version: %s", string(entry.SWVersion)))
	}

	if string(entry.HWVersion) != "" {
		parts = append(parts, fmt.Sprintf("HW Version: %s", string(entry.HWVersion)))
	}

	if len(entry.ConfigEntries) > 0 {
		parts = append(parts, fmt.Sprintf("Config Entries: %d", len(entry.ConfigEntries)))
	}

	return textResult(strings.Join(parts, "\n"))
}

func (h *DeviceManageHandlers) formatDeviceNaturalWithSuccess(entry *homeassistant.DeviceRegistryEntry) *mcp.ToolsCallResult {
	details := h.formatDeviceNatural(entry).Content[0].Text
	return textResult(fmt.Sprintf("Device '%s' updated successfully.\n\n%s", entry.ID, details))
}

func (h *DeviceManageHandlers) formatDeviceJSON(entry *homeassistant.DeviceRegistryEntry) (*mcp.ToolsCallResult, error) {
	data, err := json.Marshal(entry)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal device: %w", err)
	}
	return textResult(string(data)), nil
}
