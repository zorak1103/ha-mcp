// Package handlers provides MCP tool handlers for Home Assistant operations.
package handlers

import (
	"context"
	"strings"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// Device query modes.
const (
	deviceModeHealth = "health"
)

// Device health issue categories.
const (
	deviceCategoryDisabled            = "disabled"
	deviceCategoryOrphanedConfigEntry = "orphaned_config_entry"
	deviceCategoryConfigEntryError    = "config_entry_error"
	deviceCategoryNoEntities          = "no_entities"
	deviceCategoryNoConfigEntries     = "no_config_entries"
	deviceCategoryAllUnavailable      = "all_unavailable"
	deviceCategoryDiagnosticOnly      = "diagnostic_only"
	deviceCategoryDuplicateName       = "duplicate_name"
)

// entityCategoryDiagnostic is the entity registry's entity_category of diagnostic entities.
const entityCategoryDiagnostic = "diagnostic"

// deviceHealthCategories lists the selectable health categories in schema order.
var deviceHealthCategories = []string{
	deviceCategoryDisabled,
	deviceCategoryOrphanedConfigEntry,
	deviceCategoryConfigEntryError,
	deviceCategoryNoEntities,
	deviceCategoryNoConfigEntries,
	deviceCategoryAllUnavailable,
	deviceCategoryDiagnosticOnly,
	deviceCategoryDuplicateName,
}

// DeviceQueryHandlers provides handlers for device query tools.
type DeviceQueryHandlers struct {
	// loader reads automation/script configs for the in-use scan of dead devices.
	loader *ConfigLoader
	// now is the clock the health check measures "unavailable for" against (tests replace it).
	now func() time.Time
}

// NewDeviceQueryHandlers creates a DeviceQueryHandlers with its own ConfigLoader.
func NewDeviceQueryHandlers() *DeviceQueryHandlers {
	return NewDeviceQueryHandlersWithLoader(NewConfigLoader())
}

// NewDeviceQueryHandlersWithLoader creates a DeviceQueryHandlers that reads configs
// through loader, so tools given the same loader share in-flight loads.
func NewDeviceQueryHandlersWithLoader(loader *ConfigLoader) *DeviceQueryHandlers {
	return &DeviceQueryHandlers{loader: loader, now: time.Now}
}

// RegisterTools registers device query tools with the MCP registry.
func (h *DeviceQueryHandlers) RegisterTools(registry *mcp.Registry) {
	queryDevicesTool := mcp.Tool{
		Name:        "query_devices",
		Description: "Query Home Assistant devices with different modes: health check (detect problematic devices)",
		InputSchema: buildQueryDevicesSchema(),
	}

	registry.RegisterTool(queryDevicesTool, h.handleQueryDevices)
}

func buildQueryDevicesSchema() mcp.JSONSchema {
	return mcp.JSONSchema{
		Type: "object",
		Properties: map[string]mcp.JSONSchema{
			"mode": {
				Type:        "string",
				Description: "Query mode: health (device health check)",
				Enum:        []string{deviceModeHealth},
			},
			"format": formatParamSchema(""),
			"categories": {
				Type:        "array",
				Description: "Filter health check categories (empty = all): " + strings.Join(deviceHealthCategories, ", "),
				Items: &mcp.JSONSchema{
					Type: "string",
					Enum: deviceHealthCategories,
				},
			},
			"manufacturer": {
				Type:        "string",
				Description: "Filter by manufacturer name",
			},
		},
		Required: []string{"mode"},
	}
}

// handleQueryDevices routes query_devices requests to the appropriate handler.
func (h *DeviceQueryHandlers) handleQueryDevices(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	mode, ok := args["mode"].(string)
	if !ok {
		return errorResult("mode parameter is required"), nil
	}

	switch mode {
	case deviceModeHealth:
		return h.handleDeviceHealth(ctx, client, args)
	default:
		return errorResult("mode must be one of: health"), nil
	}
}

// handleDeviceHealth is implemented in devices_health.go
