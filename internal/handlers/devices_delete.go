package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/handlers/formatter"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// deviceRemovalBlock names the config entry that refuses device removal and
// the way forward for the caller.
type deviceRemovalBlock struct {
	EntryID string `json:"entry_id"`
	Domain  string `json:"domain"`
	Hint    string `json:"hint"`
}

// findRemovalBlock returns the first of device.ConfigEntries (in order) that is
// present in configEntryMap and has SupportsRemoveDevice == false; nil when none.
// HA removes a device one config entry at a time, so every entry must be checked
// before any is removed, or a refusal leaves the device half-deleted.
func findRemovalBlock(
	device homeassistant.DeviceRegistryEntry,
	devices []homeassistant.DeviceRegistryEntry,
	configEntryMap map[string]homeassistant.ConfigEntryFull,
) *deviceRemovalBlock {
	for _, ceID := range device.ConfigEntries {
		ce, ok := configEntryMap[ceID]
		if !ok || ce.SupportsRemoveDevice {
			continue
		}
		hint := fmt.Sprintf("other devices share config entry %s (%s); use the integration's own cleanup to remove this device",
			ceID, ce.Domain)
		if countOtherDevices(devices, device.ID, ceID) == 0 {
			hint = fmt.Sprintf("this device is the only device of config entry %s (%s); remove it with manage_config_entry(action='delete', entry_id='%s')",
				ceID, ce.Domain, ceID)
		}
		return &deviceRemovalBlock{EntryID: ceID, Domain: ce.Domain, Hint: hint}
	}
	return nil
}

// countOtherDevices counts devices other than deviceID that list entryID.
func countOtherDevices(devices []homeassistant.DeviceRegistryEntry, deviceID, entryID string) int {
	n := 0
	for _, d := range devices {
		if d.ID != deviceID && slices.Contains(d.ConfigEntries, entryID) {
			n++
		}
	}
	return n
}

// removeDeviceConfigEntries removes every config entry from a device; HA deletes
// the device once none is left. Entries missing from configEntryMap are already
// gone and skipped. Callers check removal support first (findRemovalBlock).
func removeDeviceConfigEntries(
	ctx context.Context,
	client homeassistant.Client,
	device homeassistant.DeviceRegistryEntry,
	configEntryMap map[string]homeassistant.ConfigEntryFull,
) error {
	for _, ceID := range device.ConfigEntries {
		if _, ok := configEntryMap[ceID]; !ok {
			continue
		}
		if err := client.RemoveDeviceConfigEntry(ctx, device.ID, ceID); err != nil {
			return err
		}
	}
	return nil
}

// deviceEntityRow is one entity attached to a device, as reported by delete.
type deviceEntityRow struct {
	EntityID string `json:"entity_id"`
	Platform string `json:"platform"`
	Name     string `json:"name,omitempty"`
}

// noConfigEntryReason explains why a device without an existing config entry
// cannot be deleted.
const noConfigEntryReason = "the device has no config entry that still exists; HA removes a device only through its config entries"

// deviceDeleteResult is the JSON answer of a real delete.
type deviceDeleteResult struct {
	DeviceID         string            `json:"device_id"`
	Deleted          bool              `json:"deleted"`
	OrphanedEntities []deviceEntityRow `json:"orphaned_entities,omitempty"`
}

// deviceEntities returns the entities attached to deviceID, sorted by entity ID.
func deviceEntities(deviceID string, entities []homeassistant.EntityRegistryEntry) []homeassistant.EntityRegistryEntry {
	var out []homeassistant.EntityRegistryEntry
	for _, e := range entities {
		if e.DeviceID == deviceID {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b homeassistant.EntityRegistryEntry) int { return strings.Compare(a.EntityID, b.EntityID) })
	return out
}

// survivingEntities returns the before entries that HA kept but detached: their
// entity ID is still in after with a different device_id (HA clears it on the
// entities it keeps). An entity still on its device is not left behind: HA kept
// the device too. The before entry is returned so rows can name the device.
func survivingEntities(before, after []homeassistant.EntityRegistryEntry) []homeassistant.EntityRegistryEntry {
	deviceOf := make(map[string]string, len(after))
	for _, e := range after {
		deviceOf[e.EntityID] = e.DeviceID
	}
	var out []homeassistant.EntityRegistryEntry
	for _, e := range before {
		if deviceID, ok := deviceOf[e.EntityID]; ok && deviceID != e.DeviceID {
			out = append(out, e)
		}
	}
	return out
}

// splitConfigEntries splits device.ConfigEntries into those present in
// configEntryMap and those that no longer exist.
func splitConfigEntries(
	device homeassistant.DeviceRegistryEntry,
	configEntryMap map[string]homeassistant.ConfigEntryFull,
) (present, missing []string) {
	for _, ceID := range device.ConfigEntries {
		if _, ok := configEntryMap[ceID]; ok {
			present = append(present, ceID)
		} else {
			missing = append(missing, ceID)
		}
	}
	return present, missing
}

// newDeviceEntityRows builds report rows, naming each entity the way HA does for
// the given (pre-delete) device.
func newDeviceEntityRows(entities []homeassistant.EntityRegistryEntry, device *homeassistant.DeviceRegistryEntry) []deviceEntityRow {
	rows := make([]deviceEntityRow, 0, len(entities))
	for i := range entities {
		rows = append(rows, deviceEntityRow{
			EntityID: entities[i].EntityID,
			Platform: entities[i].Platform,
			Name:     formatter.SanitizeDisplayName(entities[i].DisplayName(device)),
		})
	}
	return rows
}

// formatDeviceEntityLines renders rows as "- <name> (<entity_id>)" lines, or
// "- <entity_id>" when a row has no name.
func formatDeviceEntityLines(rows []deviceEntityRow) string {
	lines := make([]string, 0, len(rows))
	for _, r := range rows {
		if r.Name == "" {
			lines = append(lines, "- "+r.EntityID)
			continue
		}
		lines = append(lines, fmt.Sprintf("- %s (%s)", r.Name, r.EntityID))
	}
	return strings.Join(lines, "\n")
}

// reportDeviceOrphans re-reads the entity registry after a successful delete and
// returns the device's pre-delete entities that still exist. HA's keep/delete
// rule is subentry-aware, so the report observes the outcome instead of
// predicting it. A failed read degrades to a warning; the delete already happened.
func reportDeviceOrphans(
	ctx context.Context,
	client homeassistant.Client,
	device *homeassistant.DeviceRegistryEntry,
	before []homeassistant.EntityRegistryEntry,
	beforeErr error,
) ([]deviceEntityRow, string) {
	if beforeErr != nil {
		return nil, fmt.Sprintf("the orphan check could not run (entity registry read failed: %v); "+
			"entities of other integrations may have been left behind without a device", beforeErr)
	}
	if len(before) == 0 {
		return nil, ""
	}
	after, err := client.GetEntityRegistry(ctx)
	if err != nil {
		return nil, fmt.Sprintf("these entities were attached to the device and may have been left behind (could not re-check: %v):\n%s",
			err, formatDeviceEntityLines(newDeviceEntityRows(before, device)))
	}
	return newDeviceEntityRows(survivingEntities(before, after), device), ""
}

// formatDeviceDeleteResult renders a successful delete with its orphan report.
func formatDeviceDeleteResult(deviceID string, orphans []deviceEntityRow, format string) (*mcp.ToolsCallResult, error) {
	if format == formatJSON {
		data, err := json.Marshal(deviceDeleteResult{DeviceID: deviceID, Deleted: true, OrphanedEntities: orphans})
		if err != nil {
			return nil, fmt.Errorf("failed to marshal result: %w", err)
		}
		return textResult(string(data)), nil
	}
	text := fmt.Sprintf("Device '%s' deleted from registry.", deviceID)
	if len(orphans) > 0 {
		text += "\n\nOrphaned entities from other integrations (kept, now without a device):\n" +
			formatDeviceEntityLines(orphans) +
			"\nRemove them with manage_entity(action='delete') if they are not needed."
	}
	return textResult(text), nil
}

// deviceDeleteConfigEntry is one config entry of a device in a dry-run plan.
type deviceDeleteConfigEntry struct {
	EntryID              string `json:"entry_id"`
	Domain               string `json:"domain"`
	SupportsRemoveDevice bool   `json:"supports_remove_device"`
	OtherDevices         int    `json:"other_devices"`
}

// deviceDeletePlan is the dry-run answer of manage_device delete. HA never removes
// the config entry itself, so OtherDevices is a plain count, not a claim about it.
type deviceDeletePlan struct {
	DryRun        bool                      `json:"dry_run"`
	DeviceID      string                    `json:"device_id"`
	Name          string                    `json:"name,omitempty"`
	Removable     bool                      `json:"removable"`
	BlockedBy     *deviceRemovalBlock       `json:"blocked_by,omitempty"`
	ConfigEntries []deviceDeleteConfigEntry `json:"config_entries"`
	// OwnEntities have a config_entry_id among the device's config entries: HA
	// removes them with the device (prediction; HA also compares subentries).
	OwnEntities []deviceEntityRow `json:"own_entities"`
	// OrphanedEntities are all others, including those without a config entry:
	// HA keeps them without a device.
	OrphanedEntities []deviceEntityRow `json:"orphaned_entities"`
}

// buildDeviceDeletePlan predicts what a delete would remove and keep. Config
// entries missing from configEntryMap are skipped, as the real delete does.
func buildDeviceDeletePlan(
	device homeassistant.DeviceRegistryEntry,
	devices []homeassistant.DeviceRegistryEntry,
	entities []homeassistant.EntityRegistryEntry,
	configEntryMap map[string]homeassistant.ConfigEntryFull,
) deviceDeletePlan {
	plan := deviceDeletePlan{
		DryRun:        true,
		DeviceID:      device.ID,
		Name:          formatter.SanitizeDisplayName(device.DisplayName()),
		BlockedBy:     findRemovalBlock(device, devices, configEntryMap),
		ConfigEntries: []deviceDeleteConfigEntry{},
	}
	for _, ceID := range device.ConfigEntries {
		ce, ok := configEntryMap[ceID]
		if !ok {
			continue
		}
		plan.ConfigEntries = append(plan.ConfigEntries, deviceDeleteConfigEntry{
			EntryID:              ceID,
			Domain:               ce.Domain,
			SupportsRemoveDevice: ce.SupportsRemoveDevice,
			OtherDevices:         countOtherDevices(devices, device.ID, ceID),
		})
	}
	// HA removes a device only through its config entries: with none left, a
	// delete changes nothing.
	plan.Removable = plan.BlockedBy == nil && len(plan.ConfigEntries) > 0
	var own, orphaned []homeassistant.EntityRegistryEntry
	for _, e := range deviceEntities(device.ID, entities) {
		if e.ConfigEntryID != "" && slices.Contains(device.ConfigEntries, e.ConfigEntryID) {
			own = append(own, e)
		} else {
			orphaned = append(orphaned, e)
		}
	}
	plan.OwnEntities = newDeviceEntityRows(own, &device)
	plan.OrphanedEntities = newDeviceEntityRows(orphaned, &device)
	return plan
}

// formatDeviceDeletePlanNatural renders a dry-run plan for LLM clients.
func formatDeviceDeletePlanNatural(plan deviceDeletePlan) string {
	var b strings.Builder
	b.WriteString("Dry run: nothing was changed.\n")
	name := plan.Name
	if name == "" {
		name = plan.DeviceID
	}
	fmt.Fprintf(&b, "Device: %s (%s)\n", name, plan.DeviceID)
	switch {
	case plan.BlockedBy != nil:
		fmt.Fprintf(&b, "Removable: no - integration %s does not support device removal; %s\n",
			plan.BlockedBy.Domain, plan.BlockedBy.Hint)
	case !plan.Removable:
		b.WriteString("Removable: no - " + noConfigEntryReason + "\n")
	default:
		b.WriteString("Removable: yes\n")
	}
	b.WriteString("Config entries:\n")
	if len(plan.ConfigEntries) == 0 {
		b.WriteString("- (none)\n")
	}
	for _, ce := range plan.ConfigEntries {
		supported := "no"
		if ce.SupportsRemoveDevice {
			supported = "yes"
		}
		fmt.Fprintf(&b, "- %s (%s): supports device removal: %s; other devices: %d\n",
			ce.EntryID, ce.Domain, supported, ce.OtherDevices)
	}
	writeDeviceEntitySection(&b, "Entities HA would remove with the device", plan.OwnEntities)
	writeDeviceEntitySection(&b, "Entities HA would keep without a device (orphans)", plan.OrphanedEntities)
	b.WriteString("The remove/keep split is predicted from config entries; HA also compares config subentries, " +
		"so a real delete reports the entities actually left behind.")
	return b.String()
}

func writeDeviceEntitySection(b *strings.Builder, heading string, rows []deviceEntityRow) {
	fmt.Fprintf(b, "%s (%d):\n", heading, len(rows))
	if len(rows) > 0 {
		b.WriteString(formatDeviceEntityLines(rows))
		b.WriteString("\n")
	}
}

// deviceDeleteContext holds the registry reads a delete and its dry run share.
// entitiesErr is kept, not returned: a real delete degrades it to a warning,
// a dry run turns it into an error.
type deviceDeleteContext struct {
	device        homeassistant.DeviceRegistryEntry
	devices       []homeassistant.DeviceRegistryEntry
	configEntries map[string]homeassistant.ConfigEntryFull
	entities      []homeassistant.EntityRegistryEntry
	entitiesErr   error
}

// loadDeviceDeleteContext reads the device, device registry, config entries and
// entity registry. It returns an error result when the device does not exist.
func loadDeviceDeleteContext(
	ctx context.Context,
	client homeassistant.Client,
	deviceID string,
) (*deviceDeleteContext, *mcp.ToolsCallResult, error) {
	devices, err := client.GetDeviceRegistry(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get device registry: %w", err)
	}
	idx := slices.IndexFunc(devices, func(d homeassistant.DeviceRegistryEntry) bool { return d.ID == deviceID })
	if idx < 0 {
		return nil, errorResult(fmt.Sprintf("device '%s' not found in registry", deviceID)), nil
	}
	configEntries, err := client.GetConfigEntries(ctx, "")
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get config entries: %w", err)
	}
	entities, entitiesErr := client.GetEntityRegistry(ctx)
	return &deviceDeleteContext{
		device:        devices[idx],
		devices:       devices,
		configEntries: buildConfigEntryMap(configEntries),
		entities:      entities,
		entitiesErr:   entitiesErr,
	}, nil, nil
}

// deviceDeleteDryRun answers a dry run from the loaded context without changing anything.
func deviceDeleteDryRun(dc *deviceDeleteContext, format string) (*mcp.ToolsCallResult, error) {
	if dc.entitiesErr != nil {
		return errorResult(fmt.Sprintf("dry run could not read the entity registry: %v", dc.entitiesErr)), nil //nolint:nilerr // a preview without entity facts would mislead; reported as a tool error result
	}
	plan := buildDeviceDeletePlan(dc.device, dc.devices, dc.entities, dc.configEntries)
	if format == formatJSON {
		data, err := json.Marshal(plan)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal dry run: %w", err)
		}
		return textResult(string(data)), nil
	}
	return textResult(formatDeviceDeletePlanNatural(plan)), nil
}
