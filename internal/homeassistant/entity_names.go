package homeassistant

import "strings"

// DisplayName returns the name Home Assistant shows as an entity's
// friendly_name, rebuilt from its registry entry and its device (device may be
// nil). It returns "" when there is nothing to name it by; callers fall back to
// the entity id themselves.
//
// HA's rule changed across versions (D = device name_by_user, else name):
//
//	<= 2026.3        has_entity_name sent: name; else has_entity_name ? D + original_name : original_name
//	2026.4-2026.10   has_entity_name sent, original_name has D stripped: name; else D + original_name
//	2026.11+         has_entity_name not sent: D + (name or original_name)
//
// The presence of has_entity_name selects the <= 2026.10 rule. A
// has_entity_name=false entry whose original_name already starts with D is
// taken as a pre-2026.4 full name. Known limitations:
//   - HA <= 2026.3, has_entity_name=false and an original_name that does not
//     start with D: we show "D original_name", HA shows original_name.
//   - HA 2026.11+ names migrated into compat_name: that field is not sent over
//     the API, so the computed name is shown instead.
func (e *EntityRegistryEntry) DisplayName(device *DeviceRegistryEntry) string {
	deviceName := device.DisplayName()
	if e.HasEntityName != nil {
		if e.Name != "" {
			return e.Name
		}
		if !*e.HasEntityName && hasNamePrefix(e.OriginalName, deviceName) {
			return e.OriginalName
		}
	}
	entityPart := e.Name
	if entityPart == "" {
		entityPart = e.OriginalName
	}
	switch {
	case deviceName == "":
		return entityPart
	case entityPart == "":
		return deviceName
	default:
		return deviceName + " " + entityPart
	}
}

// DisplayName is the name a device is shown by: the user-set name_by_user,
// else the integration's name. It is "" for a nil device or one with neither;
// callers pick their own placeholder.
func (d *DeviceRegistryEntry) DisplayName() string {
	if d == nil {
		return ""
	}
	if d.NameByUser != "" {
		return d.NameByUser
	}
	return d.Name
}

// hasNamePrefix reports whether name starts with prefix as a whole word,
// case-insensitively: the prefix is followed by the end of name or a space.
func hasNamePrefix(name, prefix string) bool {
	if prefix == "" {
		return false
	}
	lowerName, lowerPrefix := strings.ToLower(name), strings.ToLower(prefix)
	if !strings.HasPrefix(lowerName, lowerPrefix) {
		return false
	}
	return len(lowerName) == len(lowerPrefix) || lowerName[len(lowerPrefix)] == ' '
}
