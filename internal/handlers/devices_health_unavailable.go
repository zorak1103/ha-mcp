package handlers

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

const (
	// deviceReportIntegrationOutage is the by_category key counting outage devices;
	// it is a report label, not a selectable category.
	deviceReportIntegrationOutage = "integration_outage"
	// minOutageDevices is how many checkable devices a config entry needs, all dead,
	// before they collapse into one outage line.
	minOutageDevices = 3
)

// DeviceHealthOutage is a config entry whose checkable devices are all unavailable,
// such as an offline Zigbee2MQTT bridge or MQTT broker (the entry stays "loaded").
type DeviceHealthOutage struct {
	// ViaDeviceID is set for a parent outage: the devices behind this parent device
	// (a Zigbee2MQTT bridge, a coordinator) are all down while the parent is not.
	ViaDeviceID      string `json:"via_device_id,omitempty"`
	ConfigEntryID    string `json:"config_entry_id"`
	Domain           string `json:"domain"`
	Title            string `json:"title"`
	DeviceCount      int    `json:"device_count"`
	UnavailableSince string `json:"unavailable_since"`
	deviceIDs        []string
	since            time.Time
	unavailableFor   string // natural-output duration, measured against the handler's clock
}

// deviceUnavailability is what evaluateUnavailable found for one device.
type deviceUnavailability struct {
	Entities []string  // the looked-at entity IDs (enabled, with a state), sorted
	Since    time.Time // latest last_changed among the unavailable ones
}

// evaluateUnavailable looks at the device's enabled entities that have a state.
// checkable: the device is enabled and has at least one such entity. dead: checkable,
// at least one is unavailable and every one is unavailable or unknown, since buttons
// and event entities stay unknown until first used and must not flag a live device.
func evaluateUnavailable(
	device homeassistant.DeviceRegistryEntry,
	entities []homeassistant.EntityRegistryEntry,
	states map[string]homeassistant.Entity,
) (u deviceUnavailability, checkable, dead bool) {
	if device.DisabledBy != "" {
		return u, false, false
	}
	sawUnavailable, allDown := false, true
	for _, entity := range entities {
		state, ok := states[entity.EntityID]
		if entity.DisabledBy != "" || !ok {
			continue
		}
		u.Entities = append(u.Entities, entity.EntityID)
		switch state.State {
		case stateUnavailable:
			sawUnavailable = true
			if state.LastChanged.After(u.Since) {
				u.Since = state.LastChanged
			}
		case stateUnknown:
		default:
			allDown = false
		}
	}
	if len(u.Entities) == 0 {
		return u, false, false
	}
	slices.Sort(u.Entities)
	return u, true, sawUnavailable && allDown
}

// stateEntities returns the device entities whose state can tell whether the device
// is alive: entities another integration attached under its own config entry
// (Battery Notes' battery_type sensor and similar) stay available when the device
// dies, so they are left out. Entities without a config entry are kept.
func stateEntities(device homeassistant.DeviceRegistryEntry, entities []homeassistant.EntityRegistryEntry) []homeassistant.EntityRegistryEntry {
	return slices.DeleteFunc(slices.Clone(entities), func(entity homeassistant.EntityRegistryEntry) bool {
		return entity.ConfigEntryID != "" && !slices.Contains(device.ConfigEntries, entity.ConfigEntryID)
	})
}

// outageCandidate collects the checkable devices of one config entry or one parent device.
type outageCandidate struct {
	members []string
	allDead bool
	since   time.Time
}

func addOutageMember(groups map[string]*outageCandidate, key, deviceID string, dead bool, since time.Time) {
	c := groups[key]
	if c == nil {
		c = &outageCandidate{allDead: true}
		groups[key] = c
	}
	c.members = append(c.members, deviceID)
	c.allDead = c.allDead && dead
	if since.After(c.since) {
		c.since = since
	}
}

// qualifies reports whether the group is an outage: enough checkable devices, all dead.
func (c *outageCandidate) qualifies() bool {
	return len(c.members) >= minOutageDevices && c.allDead
}

// detectOutages finds groups of at least minOutageDevices checkable devices that
// are all dead: per config entry, and per parent device (via_device_id), because
// a Zigbee2MQTT bridge's connection sensor reads "off", not "unavailable", and so
// keeps the MQTT entry alive while every device behind the bridge is down. A
// parent group whose devices all belong to an entry outage is not repeated.
// Entry outages come first (by entry ID), then parent outages (by parent ID); the
// map holds every member device ID.
func detectOutages(devices []homeassistant.DeviceRegistryEntry, in *deviceHealthInput) ([]DeviceHealthOutage, map[string]bool) {
	byEntry := make(map[string]*outageCandidate)
	byParent := make(map[string]*outageCandidate)
	for _, device := range devices {
		u, checkable, dead := evaluateUnavailable(device, stateEntities(device, in.entitiesByDevice[device.ID]), in.states)
		if !checkable {
			continue
		}
		for _, ceID := range device.ConfigEntries {
			addOutageMember(byEntry, ceID, device.ID, dead, u.Since)
		}
		if device.ViaDeviceID != "" {
			addOutageMember(byParent, device.ViaDeviceID, device.ID, dead, u.Since)
		}
	}

	members := make(map[string]bool)
	outages := qualifyingOutages(byEntry, members, func(ceID string) DeviceHealthOutage {
		entry := in.configEntries[ceID]
		return DeviceHealthOutage{ConfigEntryID: ceID, Domain: entry.Domain, Title: entry.Title}
	})
	for _, c := range byParent {
		if !slices.ContainsFunc(c.members, func(id string) bool { return !members[id] }) {
			c.allDead = false // already shown inside an entry outage
		}
	}
	outages = append(outages, qualifyingOutages(byParent, members, func(parentID string) DeviceHealthOutage {
		return parentOutage(parentID, in)
	})...)
	for i := range outages {
		outages[i].unavailableFor = formatUnavailableFor(in.now.Sub(outages[i].since))
	}
	return outages, members
}

// qualifyingOutages turns the qualifying groups into outages sorted by key and adds
// their devices to members.
func qualifyingOutages(groups map[string]*outageCandidate, members map[string]bool, describe func(key string) DeviceHealthOutage) []DeviceHealthOutage {
	var outages []DeviceHealthOutage
	for _, key := range slices.Sorted(maps.Keys(groups)) {
		c := groups[key]
		if !c.qualifies() {
			continue
		}
		slices.Sort(c.members)
		o := describe(key)
		o.DeviceCount = len(c.members)
		o.UnavailableSince = formatHealthTime(c.since)
		o.deviceIDs = c.members
		o.since = c.since
		outages = append(outages, o)
		for _, id := range c.members {
			members[id] = true
		}
	}
	return outages
}

// parentOutage describes a parent device outage by the parent's name and its first
// known config entry.
func parentOutage(parentID string, in *deviceHealthInput) DeviceHealthOutage {
	parent := in.devicesByID[parentID]
	o := DeviceHealthOutage{ViaDeviceID: parentID, Title: parent.DisplayName()}
	for _, ceID := range parent.ConfigEntries {
		if entry, ok := in.configEntries[ceID]; ok {
			o.ConfigEntryID, o.Domain = ceID, entry.Domain
			break
		}
	}
	return o
}

// filterOutagesByManufacturer keeps the outages with at least one member device
// of the manufacturer; the device count stays the full count.
func filterOutagesByManufacturer(outages []DeviceHealthOutage, in *deviceHealthInput, manufacturer string) []DeviceHealthOutage {
	if manufacturer == "" {
		return outages
	}
	return slices.DeleteFunc(outages, func(o DeviceHealthOutage) bool {
		return !slices.ContainsFunc(o.deviceIDs, func(id string) bool {
			return in.devicesByID[id].Manufacturer == manufacturer
		})
	})
}

func detectAllUnavailable(device homeassistant.DeviceRegistryEntry, in *deviceHealthInput, filter map[string]bool) []DeviceHealthIssue {
	if !shouldDetect(deviceCategoryAllUnavailable, filter) || in.outageDevices[device.ID] {
		return nil
	}
	u, _, dead := evaluateUnavailable(device, stateEntities(device, in.entitiesByDevice[device.ID]), in.states)
	if !dead {
		return nil
	}
	noun := "entities"
	if len(u.Entities) == 1 {
		noun = "entity"
	}
	details := fmt.Sprintf("%d enabled %s unavailable or unknown", len(u.Entities), noun)
	if !u.Since.IsZero() {
		details += " for " + formatUnavailableFor(in.now.Sub(u.Since))
	}
	return []DeviceHealthIssue{{
		DeviceID:         device.ID,
		Name:             device.DisplayName(),
		Category:         deviceCategoryAllUnavailable,
		Details:          details + ": " + formatIDList(u.Entities),
		Manufacturer:     device.Manufacturer,
		Entities:         u.Entities,
		UnavailableSince: formatHealthTime(u.Since),
	}}
}

// formatHealthTime renders t as RFC 3339 in UTC, or "" for the zero time.
func formatHealthTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// formatUnavailableFor renders how long a device has been down: "10d 4h", "3h 12m",
// "45m", or "less than a minute" (also for a negative duration from clock skew).
func formatUnavailableFor(d time.Duration) string {
	const day = 24 * time.Hour
	switch {
	case d >= day:
		return fmt.Sprintf("%dd %dh", d/day, (d%day)/time.Hour)
	case d >= time.Hour:
		return fmt.Sprintf("%dh %dm", d/time.Hour, (d%time.Hour)/time.Minute)
	case d >= time.Minute:
		return fmt.Sprintf("%dm", d/time.Minute)
	default:
		return "less than a minute"
	}
}

// writeDeviceHealthOutages writes the Integration Outages section, if any.
func writeDeviceHealthOutages(sb *strings.Builder, outages []DeviceHealthOutage) {
	if len(outages) == 0 {
		return
	}
	sb.WriteString("## Integration Outages\n")
	for _, o := range outages {
		title := strings.Join(strings.Fields(o.Title), " ")
		where := fmt.Sprintf("%#q", o.ConfigEntryID)
		if o.ViaDeviceID != "" {
			where = fmt.Sprintf("devices behind %#q", o.ViaDeviceID)
		}
		if title == "" {
			title = cmp.Or(o.ViaDeviceID, o.ConfigEntryID)
		}
		if o.Domain != "" {
			where = o.Domain + ", " + where
		}
		fmt.Fprintf(sb, "- **%s** (%s): all %d devices unavailable", title, where, o.DeviceCount)
		if o.UnavailableSince != "" {
			fmt.Fprintf(sb, " for %s", o.unavailableFor)
		}
		sb.WriteString("\n")
	}
	sb.WriteString("\n")
}
