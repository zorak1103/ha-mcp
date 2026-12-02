package handlers

import (
	"fmt"
	"slices"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// naturalIDListLimit caps how many IDs a natural-output list names before "and N more".
const naturalIDListLimit = 5

// formatIDList joins ids with ", ", naming at most naturalIDListLimit of them and
// summing up the rest as "and N more".
func formatIDList(ids []string) string {
	if len(ids) <= naturalIDListLimit {
		return strings.Join(ids, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(ids[:naturalIDListLimit], ", "), len(ids)-naturalIDListLimit)
}

// findDuplicateNames maps each device ID to the sorted IDs of the other devices
// with the same display name. Names are compared trimmed and lower-cased, since HA
// slugifies them into entity IDs; unnamed devices are skipped, disabled ones count.
func findDuplicateNames(devices []homeassistant.DeviceRegistryEntry) map[string][]string {
	groups := make(map[string][]string)
	for i := range devices {
		key := strings.ToLower(strings.TrimSpace(devices[i].DisplayName()))
		if key == "" {
			continue
		}
		groups[key] = append(groups[key], devices[i].ID)
	}

	out := make(map[string][]string)
	for _, ids := range groups {
		if len(ids) < 2 {
			continue
		}
		slices.Sort(ids)
		for _, id := range ids {
			out[id] = slices.DeleteFunc(slices.Clone(ids), func(other string) bool { return other == id })
		}
	}
	return out
}

// ownEntities returns the device entities that belong to one of the device's own
// config entries; entities other integrations attach to the device are left out.
func ownEntities(device homeassistant.DeviceRegistryEntry, entities []homeassistant.EntityRegistryEntry) []homeassistant.EntityRegistryEntry {
	var own []homeassistant.EntityRegistryEntry
	for _, entity := range entities {
		if slices.Contains(device.ConfigEntries, entity.ConfigEntryID) {
			own = append(own, entity)
		}
	}
	return own
}

// detectDiagnosticOnly flags a device whose own entities (disabled ones included)
// are all diagnostic: a half-removed device or one that lost its interview.
func detectDiagnosticOnly(device homeassistant.DeviceRegistryEntry, in *deviceHealthInput, filter map[string]bool) []DeviceHealthIssue {
	if !shouldDetect(deviceCategoryDiagnosticOnly, filter) {
		return nil
	}
	own := ownEntities(device, in.entitiesByDevice[device.ID])
	if len(own) == 0 {
		return nil
	}
	ids := make([]string, 0, len(own))
	for _, entity := range own {
		if entity.EntityCategory != entityCategoryDiagnostic {
			return nil
		}
		ids = append(ids, entity.EntityID)
	}
	slices.Sort(ids)
	return []DeviceHealthIssue{{
		DeviceID:     device.ID,
		Name:         device.DisplayName(),
		Category:     deviceCategoryDiagnosticOnly,
		Details:      "only diagnostic entities left: " + formatIDList(ids),
		Manufacturer: device.Manufacturer,
		Entities:     ids,
	}}
}

func detectDuplicateName(device homeassistant.DeviceRegistryEntry, in *deviceHealthInput, filter map[string]bool) []DeviceHealthIssue {
	others := in.duplicates[device.ID]
	if !shouldDetect(deviceCategoryDuplicateName, filter) || len(others) == 0 {
		return nil
	}
	parts := make([]string, 0, len(others))
	for _, id := range others {
		parts = append(parts, "same name as "+id+describeDuplicateTwin(in, id))
	}
	return []DeviceHealthIssue{{
		DeviceID:     device.ID,
		Name:         device.DisplayName(),
		Category:     deviceCategoryDuplicateName,
		Details:      strings.Join(parts, "; "),
		Manufacturer: device.Manufacturer,
		Duplicates:   others,
	}}
}

// describeDuplicateTwin returns " (<manufacturer> <model>, <domain>)" for a device,
// leaving out empty parts, or "" when all of them are empty.
func describeDuplicateTwin(in *deviceHealthInput, id string) string {
	twin := in.devicesByID[id]
	var parts []string
	if makeModel := strings.TrimSpace(twin.Manufacturer + " " + string(twin.Model)); makeModel != "" {
		parts = append(parts, makeModel)
	}
	for _, ceID := range twin.ConfigEntries {
		if ce, ok := in.configEntries[ceID]; ok && ce.Domain != "" {
			parts = append(parts, ce.Domain)
			break
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, ", ") + ")"
}
