package homeassistant

import (
	"encoding/json"
	"testing"
)

func TestEntityRegistryEntry_DisplayName(t *testing.T) {
	hen := func(b bool) *bool { return &b }
	dev := &DeviceRegistryEntry{ID: "d1", Name: "Kitchen Sensor"}
	hue := &DeviceRegistryEntry{Name: "Hue Bulb"}
	livingRoom := &DeviceRegistryEntry{Name: "Living Room"}

	tests := []struct {
		name   string
		entry  EntityRegistryEntry
		device *DeviceRegistryEntry
		want   string
	}{
		{"2026.11 no device", EntityRegistryEntry{OriginalName: "Temperature"}, nil, "Temperature"},
		{"2026.11 device + original", EntityRegistryEntry{OriginalName: "Temperature"}, dev, "Kitchen Sensor Temperature"},
		{"2026.11 name_by_user wins", EntityRegistryEntry{OriginalName: "Temperature"}, &DeviceRegistryEntry{Name: "Kitchen Sensor", NameByUser: "Fridge"}, "Fridge Temperature"},
		{"2026.11 user name is entity part", EntityRegistryEntry{Name: "Temp", OriginalName: "Temperature"}, dev, "Kitchen Sensor Temp"},
		{"2026.11 device only", EntityRegistryEntry{}, dev, "Kitchen Sensor"},
		{"2026.11 nothing", EntityRegistryEntry{}, nil, ""},
		{"legacy user name is full name", EntityRegistryEntry{HasEntityName: hen(true), Name: "My Lamp", OriginalName: "Brightness"}, hue, "My Lamp"},
		{"legacy has_entity_name", EntityRegistryEntry{HasEntityName: hen(true), OriginalName: "Brightness"}, hue, "Hue Bulb Brightness"},
		{"legacy has_entity_name, main feature", EntityRegistryEntry{HasEntityName: hen(true)}, hue, "Hue Bulb"},
		{"legacy prefixed original", EntityRegistryEntry{HasEntityName: hen(false), OriginalName: "Living Room Lamp"}, livingRoom, "Living Room Lamp"},
		{"legacy prefix case-insensitive", EntityRegistryEntry{HasEntityName: hen(false), OriginalName: "living room lamp"}, livingRoom, "living room lamp"},
		{"legacy stripped original (2026.4-10)", EntityRegistryEntry{HasEntityName: hen(false), OriginalName: "Lamp"}, livingRoom, "Living Room Lamp"},
		{"legacy prefix without boundary", EntityRegistryEntry{HasEntityName: hen(false), OriginalName: "Living Roomba"}, livingRoom, "Living Room Living Roomba"},
		{"legacy original equals device", EntityRegistryEntry{HasEntityName: hen(false), OriginalName: "Hue"}, &DeviceRegistryEntry{Name: "Hue"}, "Hue"},
		{"legacy unicode fold", EntityRegistryEntry{HasEntityName: hen(false), OriginalName: "KÜCHE Licht"}, &DeviceRegistryEntry{Name: "Küche"}, "KÜCHE Licht"},
		{"legacy no device", EntityRegistryEntry{HasEntityName: hen(false), OriginalName: "Lamp"}, nil, "Lamp"},
		{"device with empty names", EntityRegistryEntry{HasEntityName: hen(false), OriginalName: "Lamp"}, &DeviceRegistryEntry{ID: "d1"}, "Lamp"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.entry.DisplayName(tt.device); got != tt.want {
				t.Errorf("DisplayName() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestEntityRegistryEntry_HasEntityNamePresence(t *testing.T) {
	var absent EntityRegistryEntry
	if err := json.Unmarshal([]byte(`{"entity_id":"a.b","original_name":"X"}`), &absent); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if absent.HasEntityName != nil {
		t.Errorf("HasEntityName = %v, want nil when the field is absent", *absent.HasEntityName)
	}
	if absent.OriginalName != "X" {
		t.Errorf("OriginalName = %q, want %q", absent.OriginalName, "X")
	}

	var present EntityRegistryEntry
	if err := json.Unmarshal([]byte(`{"entity_id":"a.b","has_entity_name":false}`), &present); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if present.HasEntityName == nil || *present.HasEntityName {
		t.Errorf("HasEntityName = %v, want non-nil false", present.HasEntityName)
	}
}

func TestDeviceRegistryEntry_DisplayName(t *testing.T) {
	tests := []struct {
		name   string
		device *DeviceRegistryEntry
		want   string
	}{
		{"nil device", nil, ""},
		{"name_by_user wins", &DeviceRegistryEntry{Name: "TS0201", NameByUser: "Kitchen Sensor"}, "Kitchen Sensor"},
		{"integration name", &DeviceRegistryEntry{Name: "TS0201"}, "TS0201"},
		{"unnamed", &DeviceRegistryEntry{}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.device.DisplayName(); got != tt.want {
				t.Errorf("DisplayName() = %q, want %q", got, tt.want)
			}
		})
	}
}
