package handlers

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/handlers/formatter"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// Sensor display options manage_entity can write. The argument names are the
// keys of Home Assistant's "sensor" entity options block.
const (
	optionUnitOfMeasurement = "unit_of_measurement"
	optionDisplayPrecision  = "display_precision"

	// maxDisplayPrecision is the highest precision the Home Assistant UI offers.
	maxDisplayPrecision = 6
)

func displayUnitSchema() mcp.JSONSchema {
	return mcp.JSONSchema{
		Type:        "string",
		Description: "Display unit (update only, sensor entities only), e.g. 'L/min'. Must be a unit the sensor's device class can convert to. Empty string clears it.",
	}
}

func displayPrecisionSchema() mcp.JSONSchema {
	return mcp.JSONSchema{
		Type:        "integer",
		Description: "Decimal places shown (update only, sensor entities only), 0 to 6. Empty string clears it.",
	}
}

// parseSensorOptionArgs reads the sensor display options from args. A nil value
// in the result means "clear this option" (requested with an empty string); an
// option that is absent or null in args is absent from the result.
func parseSensorOptionArgs(args map[string]any) (map[string]any, error) {
	changes := map[string]any{}
	if v := args[optionUnitOfMeasurement]; v != nil {
		unit, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("unit_of_measurement must be a string, got %T", v)
		}
		changes[optionUnitOfMeasurement] = unit
		if unit == "" {
			changes[optionUnitOfMeasurement] = nil
		}
	}
	if v := args[optionDisplayPrecision]; v != nil {
		if v == "" {
			changes[optionDisplayPrecision] = nil
			return changes, nil
		}
		precision, ok := toInt(v)
		if !ok || precision < 0 || precision > maxDisplayPrecision {
			return nil, fmt.Errorf("display_precision must be a whole number from 0 to %d, or an empty string to clear it", maxDisplayPrecision)
		}
		changes[optionDisplayPrecision] = precision
	}
	return changes, nil
}

// applySensorOptionArgs merges the sensor display options in args into the
// entity's stored "sensor" options and puts the result into config. Home
// Assistant replaces the whole block on write, so the stored one is read first,
// uncached. It returns the requested changes (empty when args has none).
func applySensorOptionArgs(
	ctx context.Context,
	client homeassistant.Client,
	entityID string,
	args map[string]any,
	config *homeassistant.EntityRegistryUpdateConfig,
) (map[string]any, error) {
	changes, err := parseSensorOptionArgs(args)
	if err != nil || len(changes) == 0 {
		return nil, err
	}
	if !strings.HasPrefix(entityID, platformSensorEntity+".") {
		return nil, fmt.Errorf("unit_of_measurement and display_precision only apply to sensor entities, not '%s'", entityID)
	}

	entry, err := client.GetEntityRegistryEntry(ctx, entityID)
	if err != nil {
		return nil, fmt.Errorf("failed to read the stored sensor options, nothing was changed: %w", err)
	}
	merged := map[string]any{}
	maps.Copy(merged, sensorOptions(entry))
	for key, value := range changes {
		if value == nil {
			delete(merged, key)
			continue
		}
		merged[key] = value
	}

	config.OptionsDomain = platformSensorEntity
	if len(merged) > 0 {
		config.Options = merged
	}
	return changes, nil
}

// sensorOptions returns entry's stored "sensor" options block, nil when it has none.
func sensorOptions(entry *homeassistant.EntityRegistryEntry) map[string]any {
	options, _ := entry.Options[platformSensorEntity].(map[string]any)
	return options
}

// shownEntityOptions returns the part of entry's options that may be shown to
// the client: only the "sensor" block. Other domains' options can hold secrets
// (a lock's or alarm panel's default_code).
func shownEntityOptions(entry *homeassistant.EntityRegistryEntry) map[string]any {
	options := sensorOptions(entry)
	if options == nil {
		return nil
	}
	return map[string]any{platformSensorEntity: options}
}

// displayUnitWarning waits until entry's state reports the display unit set by
// changes and returns a warning when it does not. Home Assistant accepts and
// stores any unit, but ignores one the sensor's device class cannot convert to.
func displayUnitWarning(ctx context.Context, client homeassistant.Client, entry *homeassistant.EntityRegistryEntry, changes map[string]any) string {
	unit, _ := changes[optionUnitOfMeasurement].(string)
	if unit == "" || entry.DisabledBy != "" {
		return "" // not set or cleared, or no state to check
	}

	var reported string
	hasState := false
	live := pollUntil(ctx, pollerConfigFromContext(ctx), func(pollCtx context.Context) bool {
		state, err := client.GetState(pollCtx, entry.EntityID)
		if err != nil || state == nil {
			return false // keep what an earlier read saw
		}
		hasState = !isRestoredPlaceholder(state)
		if !hasState {
			return false // a placeholder keeps the old unit until the entity is loaded
		}
		reported, _ = state.Attributes[optionUnitOfMeasurement].(string)
		return reported == unit
	})
	switch {
	case live:
		return ""
	case !hasState:
		return fmt.Sprintf("the display unit %q was stored, but could not be confirmed: '%s' has no live state (its integration may not be loaded)", unit, entry.EntityID)
	default:
		return fmt.Sprintf("the display unit %q was stored, but '%s' still reports %q. Home Assistant ignores a unit the sensor's device class cannot convert to; clear it with unit_of_measurement=\"\"",
			unit, entry.EntityID, reported)
	}
}

// formatSensorOptions renders entry's sensor options as "key=value" pairs in
// key order, or "" when it has none. A null value (the HA UI's "default") is
// not shown.
func formatSensorOptions(entry *homeassistant.EntityRegistryEntry) string {
	options := sensorOptions(entry)
	pairs := make([]string, 0, len(options))
	for _, key := range slices.Sorted(maps.Keys(options)) {
		if options[key] == nil {
			continue
		}
		pairs = append(pairs, key+"="+formatter.FormatDetailValue(options[key]))
	}
	return strings.Join(pairs, ", ")
}
