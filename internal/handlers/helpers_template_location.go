package handlers

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// Location arguments of template_device_tracker, identical to Home Assistant's config keys.
const (
	argInZones   = "in_zones"
	argLatitude  = "latitude"
	argLongitude = "longitude"
)

// checkDeviceTrackerLocation refuses a template_device_tracker config that Home Assistant stores
// but cannot set up: its flow accepts every combination, and only the entry setup enforces the
// rule (_validate_in_zones_or_lat_and_lon in components/template/device_tracker.py).
func checkDeviceTrackerLocation(config map[string]any) error {
	hasLatitude := config[argLatitude] != nil
	hasLongitude := config[argLongitude] != nil
	switch {
	case hasLatitude && !hasLongitude:
		return errors.New("longitude is missing: a template_device_tracker needs latitude and longitude together")
	case hasLongitude && !hasLatitude:
		return errors.New("latitude is missing: a template_device_tracker needs latitude and longitude together")
	case !hasLatitude && config[argInZones] == nil:
		return errors.New("template_device_tracker requires in_zones, or both latitude and longitude")
	default:
		return nil
	}
}

// checkDeviceTrackerUpdate applies checkDeviceTrackerLocation to the stored options merged with
// config, the fields an update is about to send. The options are read only when config changes a
// location field and does not hold both coordinates, which are valid whatever is stored.
func checkDeviceTrackerUpdate(ctx context.Context, client homeassistant.Client, entityID, entityDomain string, config map[string]any) error {
	if entityDomain != templateSubtypes[helperTypeTemplateDeviceTracker].domain {
		return nil
	}
	hasLatitude := config[argLatitude] != nil
	hasLongitude := config[argLongitude] != nil
	if hasLatitude && hasLongitude {
		return nil
	}
	if !hasLatitude && !hasLongitude && config[argInZones] == nil {
		return nil
	}

	stored, err := fetchHelperSourceConfig(ctx, client, entityID, entityDomain)
	if err != nil {
		return fmt.Errorf("cannot update %s: failed to read its stored location fields, which decide whether Home Assistant can set it up: %w", entityID, err)
	}
	if stored == nil {
		// No config entry behind the entity (YAML-defined): UpdateHelper reports that itself.
		return nil
	}
	merged := maps.Clone(stored.config)
	maps.Copy(merged, config)
	return checkDeviceTrackerLocation(merged)
}
