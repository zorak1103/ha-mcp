package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

var healthNow = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

func regEntity(id, deviceID string) homeassistant.EntityRegistryEntry {
	return homeassistant.EntityRegistryEntry{EntityID: id, DeviceID: deviceID}
}

func stateAt(id, state string, changed time.Time) homeassistant.Entity {
	return homeassistant.Entity{EntityID: id, State: state, LastChanged: changed}
}

func stateMap(states ...homeassistant.Entity) map[string]homeassistant.Entity {
	m := make(map[string]homeassistant.Entity, len(states))
	for _, s := range states {
		m[s.EntityID] = s
	}
	return m
}

func TestEvaluateUnavailable(t *testing.T) {
	t.Parallel()

	t1 := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 11, 22, 8, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC)
	device := homeassistant.DeviceRegistryEntry{ID: "dev1"}
	disabled := regEntity("sensor.d", "dev1")
	disabled.DisabledBy = "integration"

	tests := []struct {
		name          string
		device        homeassistant.DeviceRegistryEntry
		entities      []homeassistant.EntityRegistryEntry
		states        map[string]homeassistant.Entity
		wantCheckable bool
		wantDead      bool
		wantEntities  []string
		wantSince     time.Time
	}{
		{
			name:          "all unavailable",
			device:        device,
			entities:      []homeassistant.EntityRegistryEntry{regEntity("sensor.b", "dev1"), regEntity("sensor.a", "dev1")},
			states:        stateMap(stateAt("sensor.a", "unavailable", t1), stateAt("sensor.b", "unavailable", t2)),
			wantCheckable: true, wantDead: true,
			wantEntities: []string{"sensor.a", "sensor.b"},
			wantSince:    t2,
		},
		{
			name:          "unavailable and unknown",
			device:        device,
			entities:      []homeassistant.EntityRegistryEntry{regEntity("sensor.a", "dev1"), regEntity("button.b", "dev1")},
			states:        stateMap(stateAt("sensor.a", "unavailable", t1), stateAt("button.b", "unknown", t1)),
			wantCheckable: true, wantDead: true,
			wantEntities: []string{"button.b", "sensor.a"},
			wantSince:    t1,
		},
		{
			name:          "only unknown",
			device:        device,
			entities:      []homeassistant.EntityRegistryEntry{regEntity("button.a", "dev1"), regEntity("event.b", "dev1")},
			states:        stateMap(stateAt("button.a", "unknown", t1), stateAt("event.b", "unknown", t1)),
			wantCheckable: true,
			wantEntities:  []string{"button.a", "event.b"},
		},
		{
			name:          "one live entity",
			device:        device,
			entities:      []homeassistant.EntityRegistryEntry{regEntity("sensor.a", "dev1"), regEntity("switch.b", "dev1")},
			states:        stateMap(stateAt("sensor.a", "unavailable", t1), stateAt("switch.b", "on", t1)),
			wantCheckable: true,
			wantEntities:  []string{"sensor.a", "switch.b"},
			wantSince:     t1,
		},
		{
			name:          "enabled entity without state is skipped",
			device:        device,
			entities:      []homeassistant.EntityRegistryEntry{regEntity("sensor.a", "dev1"), regEntity("sensor.nostate", "dev1")},
			states:        stateMap(stateAt("sensor.a", "unavailable", t1)),
			wantCheckable: true, wantDead: true,
			wantEntities: []string{"sensor.a"},
			wantSince:    t1,
		},
		{
			name:     "only disabled entities",
			device:   device,
			entities: []homeassistant.EntityRegistryEntry{disabled},
			states:   stateMap(stateAt("sensor.d", "unavailable", t1)),
		},
		{
			name:     "disabled device",
			device:   homeassistant.DeviceRegistryEntry{ID: "dev1", DisabledBy: "user"},
			entities: []homeassistant.EntityRegistryEntry{regEntity("sensor.a", "dev1")},
			states:   stateMap(stateAt("sensor.a", "unavailable", t1)),
		},
		{
			name:   "since is the latest unavailable, unknown ignored",
			device: device,
			entities: []homeassistant.EntityRegistryEntry{
				regEntity("sensor.a", "dev1"), regEntity("sensor.b", "dev1"), regEntity("button.c", "dev1"),
			},
			states: stateMap(
				stateAt("sensor.a", "unavailable", t1),
				stateAt("sensor.b", "unavailable", t2),
				stateAt("button.c", "unknown", t3),
			),
			wantCheckable: true, wantDead: true,
			wantEntities: []string{"button.c", "sensor.a", "sensor.b"},
			wantSince:    t2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			u, checkable, dead := evaluateUnavailable(tt.device, tt.entities, tt.states)
			if checkable != tt.wantCheckable || dead != tt.wantDead {
				t.Fatalf("checkable, dead = %v, %v; want %v, %v", checkable, dead, tt.wantCheckable, tt.wantDead)
			}
			if !tt.wantCheckable {
				return
			}
			if !reflect.DeepEqual(u.Entities, tt.wantEntities) {
				t.Errorf("Entities = %v, want %v", u.Entities, tt.wantEntities)
			}
			if tt.wantDead && !u.Since.Equal(tt.wantSince) {
				t.Errorf("Since = %v, want %v", u.Since, tt.wantSince)
			}
		})
	}
}

func TestFormatUnavailableFor(t *testing.T) {
	t.Parallel()

	tests := map[time.Duration]string{
		244 * time.Hour:              "10d 4h",
		3*time.Hour + 12*time.Minute: "3h 12m",
		45 * time.Minute:             "45m",
		30 * time.Second:             "less than a minute",
		-5 * time.Minute:             "less than a minute",
	}
	for d, want := range tests {
		if got := formatUnavailableFor(d); got != want {
			t.Errorf("formatUnavailableFor(%v) = %q, want %q", d, got, want)
		}
	}
}

// outageFixture describes devices of config entries, each with one entity in a given state.
type outageDevice struct {
	id       string
	entries  []string
	state    string // "" = the entity has no state
	disabled bool
	via      string // parent device ID
	name     string
}

func outageInput(devs []outageDevice) ([]homeassistant.DeviceRegistryEntry, *deviceHealthInput) {
	changed := time.Date(2026, 11, 22, 8, 0, 0, 0, time.UTC)
	in := &deviceHealthInput{
		devicesByID:      map[string]homeassistant.DeviceRegistryEntry{},
		entitiesByDevice: map[string][]homeassistant.EntityRegistryEntry{},
		states:           map[string]homeassistant.Entity{},
		configEntries: map[string]homeassistant.ConfigEntryFull{
			"ce_mqtt": {EntryID: "ce_mqtt", Domain: "mqtt", Title: "MQTT broker", State: "loaded"},
		},
		now: healthNow,
	}
	var devices []homeassistant.DeviceRegistryEntry
	for _, d := range devs {
		device := homeassistant.DeviceRegistryEntry{ID: d.id, Name: d.name, ConfigEntries: d.entries, ViaDeviceID: d.via}
		if d.disabled {
			device.DisabledBy = "user"
		}
		devices = append(devices, device)
		in.devicesByID[d.id] = device
		entityID := "sensor." + d.id
		in.entitiesByDevice[d.id] = []homeassistant.EntityRegistryEntry{regEntity(entityID, d.id)}
		if d.state != "" {
			in.states[entityID] = stateAt(entityID, d.state, changed)
		}
	}
	return devices, in
}

func TestDetectOutages(t *testing.T) {
	t.Parallel()

	dead := func(id string, entries ...string) outageDevice {
		if len(entries) == 0 {
			entries = []string{"ce_mqtt"}
		}
		return outageDevice{id: id, entries: entries, state: "unavailable"}
	}

	t.Run("three dead devices", func(t *testing.T) {
		t.Parallel()
		devices, in := outageInput([]outageDevice{dead("m1"), dead("m2"), dead("m3")})
		outages, members := detectOutages(devices, in)
		if len(outages) != 1 || outages[0].DeviceCount != 3 || outages[0].ConfigEntryID != "ce_mqtt" {
			t.Fatalf("outages = %+v, want one ce_mqtt outage of 3", outages)
		}
		if outages[0].Domain != "mqtt" || outages[0].Title != "MQTT broker" || outages[0].UnavailableSince != "2026-11-22T08:00:00Z" {
			t.Errorf("outage fields = %+v", outages[0])
		}
		if len(members) != 3 {
			t.Errorf("members = %v, want 3", members)
		}
	})

	t.Run("two dead devices", func(t *testing.T) {
		t.Parallel()
		devices, in := outageInput([]outageDevice{dead("m1"), dead("m2")})
		if outages, _ := detectOutages(devices, in); len(outages) != 0 {
			t.Errorf("outages = %+v, want none", outages)
		}
	})

	t.Run("one live device", func(t *testing.T) {
		t.Parallel()
		devices, in := outageInput([]outageDevice{dead("m1"), dead("m2"), dead("m3"), {id: "m4", entries: []string{"ce_mqtt"}, state: "on"}})
		if outages, _ := detectOutages(devices, in); len(outages) != 0 {
			t.Errorf("outages = %+v, want none", outages)
		}
	})

	t.Run("disabled device does not prevent the outage", func(t *testing.T) {
		t.Parallel()
		devices, in := outageInput([]outageDevice{
			dead("m1"), dead("m2"), dead("m3"),
			{id: "m4", entries: []string{"ce_mqtt"}, state: "on", disabled: true},
		})
		outages, members := detectOutages(devices, in)
		if len(outages) != 1 || outages[0].DeviceCount != 3 {
			t.Fatalf("outages = %+v, want one outage of 3", outages)
		}
		if members["m4"] {
			t.Error("disabled device must not be an outage member")
		}
	})

	viaBridge := func(id string) outageDevice {
		return outageDevice{id: id, entries: []string{"ce_mqtt"}, state: "unavailable", via: "bridge"}
	}
	bridge := func(state string) outageDevice {
		return outageDevice{id: "bridge", name: "Zigbee2MQTT Bridge", entries: []string{"ce_mqtt"}, state: state}
	}

	t.Run("live parent: devices behind it collapse into a parent outage", func(t *testing.T) {
		t.Parallel()
		devices, in := outageInput([]outageDevice{bridge("off"), viaBridge("z1"), viaBridge("z2"), viaBridge("z3")})
		outages, members := detectOutages(devices, in)
		if len(outages) != 1 {
			t.Fatalf("outages = %+v, want one parent outage", outages)
		}
		o := outages[0]
		if o.ViaDeviceID != "bridge" || o.DeviceCount != 3 || o.Title != "Zigbee2MQTT Bridge" || o.Domain != "mqtt" || o.ConfigEntryID != "ce_mqtt" {
			t.Errorf("outage = %+v", o)
		}
		if members["bridge"] || !members["z1"] || !members["z3"] {
			t.Errorf("members = %v, want z1..z3 without the bridge", members)
		}
	})

	t.Run("two dead devices behind a parent", func(t *testing.T) {
		t.Parallel()
		devices, in := outageInput([]outageDevice{bridge("off"), viaBridge("z1"), viaBridge("z2")})
		if outages, _ := detectOutages(devices, in); len(outages) != 0 {
			t.Errorf("outages = %+v, want none", outages)
		}
	})

	t.Run("parent group inside an entry outage is not repeated", func(t *testing.T) {
		t.Parallel()
		devices, in := outageInput([]outageDevice{bridge("unavailable"), viaBridge("z1"), viaBridge("z2"), viaBridge("z3")})
		outages, members := detectOutages(devices, in)
		if len(outages) != 1 || outages[0].ViaDeviceID != "" || outages[0].DeviceCount != 4 {
			t.Errorf("outages = %+v, want only the ce_mqtt entry outage of 4", outages)
		}
		if len(members) != 4 {
			t.Errorf("members = %v, want 4", members)
		}
	})

	t.Run("device with two entries belongs to the outage", func(t *testing.T) {
		t.Parallel()
		devices, in := outageInput([]outageDevice{dead("m1"), dead("m2"), dead("m3", "ce_mqtt", "ce_other")})
		_, members := detectOutages(devices, in)
		if !members["m3"] {
			t.Errorf("members = %v, want m3 included", members)
		}
	})
}

func healthHandlerAt(now time.Time) *DeviceQueryHandlers {
	h := NewDeviceQueryHandlers()
	h.now = func() time.Time { return now }
	return h
}

func allUnavailableMock() *UniversalMockClient {
	m := &UniversalMockClient{}
	m.GetDeviceRegistryFn = func(context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
		return []homeassistant.DeviceRegistryEntry{
			{ID: "dev_dead", Name: "Plug", ConfigEntries: []string{"ce_x"}},
			{ID: "dev_nc", Name: "Virtual"},
			{ID: "dev_diag", Name: "Stub", ConfigEntries: []string{"ce_x"}},
		}, nil
	}
	m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
		return []homeassistant.EntityRegistryEntry{
			{EntityID: "sensor.a", DeviceID: "dev_dead", ConfigEntryID: "ce_x"},
			{EntityID: "sensor.b", DeviceID: "dev_dead", ConfigEntryID: "ce_x"},
			{EntityID: "sensor.stub_linkquality", DeviceID: "dev_diag", ConfigEntryID: "ce_x", EntityCategory: "diagnostic"},
		}, nil
	}
	m.GetStatesFn = func(context.Context) ([]homeassistant.Entity, error) {
		return []homeassistant.Entity{
			stateAt("sensor.a", "unavailable", time.Date(2026, 11, 22, 8, 0, 0, 0, time.UTC)),
			stateAt("sensor.b", "unavailable", time.Date(2026, 11, 21, 8, 0, 0, 0, time.UTC)),
		}, nil
	}
	m.GetConfigEntriesFn = func(context.Context, string) ([]homeassistant.ConfigEntryFull, error) {
		return []homeassistant.ConfigEntryFull{{EntryID: "ce_x", Domain: "zha", State: "loaded"}}, nil
	}
	return m
}

func TestDeviceHealth_AllUnavailable(t *testing.T) {
	t.Parallel()
	h := healthHandlerAt(healthNow)

	t.Run("json", func(t *testing.T) {
		t.Parallel()
		report := deviceHealthJSON(t, h, allUnavailableMock(), nil)
		issue, ok := issuesOf(report, deviceCategoryAllUnavailable)["dev_dead"]
		if !ok {
			t.Fatalf("no all_unavailable issue for dev_dead: %+v", report.Issues)
		}
		if !reflect.DeepEqual(issue.Entities, []string{"sensor.a", "sensor.b"}) {
			t.Errorf("Entities = %v", issue.Entities)
		}
		if issue.UnavailableSince != "2026-11-22T08:00:00Z" {
			t.Errorf("UnavailableSince = %q", issue.UnavailableSince)
		}
	})

	t.Run("natural", func(t *testing.T) {
		t.Parallel()
		out := deviceHealthResult(t, h, allUnavailableMock(), map[string]any{"format": "natural"}).Content[0].Text
		noCfg := strings.Index(out, "### No Config Entries")
		full := strings.Index(out, "### Fully Unavailable Devices (1)")
		diag := strings.Index(out, "### Diagnostic-Only Devices")
		if noCfg < 0 || full < 0 || diag < 0 || noCfg > full || full > diag {
			t.Errorf("want No Config Entries < Fully Unavailable Devices (1) < Diagnostic-Only Devices\n%s", out)
		}
		if !strings.Contains(out, "2 enabled entities unavailable or unknown for 10d 4h: sensor.a, sensor.b") {
			t.Errorf("missing details\n%s", out)
		}
	})
}

func outageMock() *UniversalMockClient {
	m := &UniversalMockClient{}
	changed := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	m.GetDeviceRegistryFn = func(context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
		return []homeassistant.DeviceRegistryEntry{
			{ID: "m1", Name: "Motion 1", Manufacturer: "Xiaomi", ConfigEntries: []string{"ce_mqtt"}},
			{ID: "m2", Name: "Motion 2", Manufacturer: "Xiaomi", ConfigEntries: []string{"ce_mqtt"}},
			{ID: "m3", Name: "Motion 3", Manufacturer: "Aqara", ConfigEntries: []string{"ce_mqtt"}},
			{ID: "old", Name: "Old", Manufacturer: "Xiaomi", DisabledBy: "user"},
		}, nil
	}
	m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
		return []homeassistant.EntityRegistryEntry{
			{EntityID: "sensor.m1", DeviceID: "m1", ConfigEntryID: "ce_mqtt"},
			{EntityID: "sensor.m2", DeviceID: "m2", ConfigEntryID: "ce_mqtt"},
			{EntityID: "sensor.m3", DeviceID: "m3", ConfigEntryID: "ce_mqtt"},
		}, nil
	}
	m.GetStatesFn = func(context.Context) ([]homeassistant.Entity, error) {
		return []homeassistant.Entity{
			stateAt("sensor.m1", "unavailable", changed),
			stateAt("sensor.m2", "unavailable", changed),
			stateAt("sensor.m3", "unavailable", changed),
		}, nil
	}
	m.GetConfigEntriesFn = func(context.Context, string) ([]homeassistant.ConfigEntryFull, error) {
		return []homeassistant.ConfigEntryFull{{EntryID: "ce_mqtt", Domain: "mqtt", Title: "MQTT broker", State: "loaded"}}, nil
	}
	return m
}

func TestDeviceHealth_IntegrationOutage(t *testing.T) {
	t.Parallel()
	h := healthHandlerAt(healthNow)

	t.Run("json", func(t *testing.T) {
		t.Parallel()
		report := deviceHealthJSON(t, h, outageMock(), nil)
		if dead := issuesOf(report, deviceCategoryAllUnavailable); len(dead) != 0 {
			t.Errorf("outage devices reported singly: %+v", dead)
		}
		if len(report.Outages) != 1 || report.Outages[0].DeviceCount != 3 {
			t.Fatalf("outages = %+v, want one of 3 devices", report.Outages)
		}
		if got := report.Statistics.ByCategory[deviceReportIntegrationOutage]; got != 3 {
			t.Errorf("by_category.integration_outage = %d, want 3", got)
		}
		if report.Statistics.ProblematicDevices != 4 { // 3 outage devices + the disabled one
			t.Errorf("problematic_devices = %d, want 4", report.Statistics.ProblematicDevices)
		}
	})

	t.Run("natural", func(t *testing.T) {
		t.Parallel()
		out := deviceHealthResult(t, h, outageMock(), map[string]any{"format": "natural"}).Content[0].Text
		outages := strings.Index(out, "## Integration Outages")
		issues := strings.Index(out, "## Issues")
		if outages < 0 || issues < 0 || outages > issues {
			t.Errorf("want Integration Outages before Issues\n%s", out)
		}
		if !strings.Contains(out, "- **MQTT broker** (mqtt, `ce_mqtt`): all 3 devices unavailable for 2d 0h") {
			t.Errorf("missing outage line\n%s", out)
		}
	})

	t.Run("category filter excludes outages", func(t *testing.T) {
		t.Parallel()
		out := deviceHealthResult(t, h, outageMock(), map[string]any{"format": "natural", "categories": []any{"disabled"}}).Content[0].Text
		if strings.Contains(out, "Integration Outages") {
			t.Errorf("outage section with categories=[disabled]\n%s", out)
		}
	})

	t.Run("manufacturer filter keeps outage with one matching member", func(t *testing.T) {
		t.Parallel()
		report := deviceHealthJSON(t, h, outageMock(), map[string]any{"manufacturer": "Aqara"})
		if len(report.Outages) != 1 || report.Outages[0].DeviceCount != 3 {
			t.Errorf("outages = %+v, want the full outage of 3", report.Outages)
		}
	})

	t.Run("manufacturer filter matching no member", func(t *testing.T) {
		t.Parallel()
		report := deviceHealthJSON(t, h, outageMock(), map[string]any{"manufacturer": "Nobody"})
		if len(report.Outages) != 0 {
			t.Errorf("outages = %+v, want none", report.Outages)
		}
	})
}

func TestDeviceHealth_ParentOutage(t *testing.T) {
	t.Parallel()

	changed := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	m := &UniversalMockClient{}
	m.GetDeviceRegistryFn = func(context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
		devices := []homeassistant.DeviceRegistryEntry{{ID: "bridge", Name: "Zigbee2MQTT Bridge", ConfigEntries: []string{"ce_mqtt"}}}
		for _, id := range []string{"z1", "z2", "z3"} {
			devices = append(devices, homeassistant.DeviceRegistryEntry{ID: id, Name: "Sensor " + id, ConfigEntries: []string{"ce_mqtt"}, ViaDeviceID: "bridge"})
		}
		return devices, nil
	}
	m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
		return []homeassistant.EntityRegistryEntry{
			{EntityID: "binary_sensor.bridge_connection_state", DeviceID: "bridge", ConfigEntryID: "ce_mqtt"},
			{EntityID: "sensor.z1", DeviceID: "z1", ConfigEntryID: "ce_mqtt"},
			{EntityID: "sensor.z2", DeviceID: "z2", ConfigEntryID: "ce_mqtt"},
			{EntityID: "sensor.z3", DeviceID: "z3", ConfigEntryID: "ce_mqtt"},
		}, nil
	}
	m.GetStatesFn = func(context.Context) ([]homeassistant.Entity, error) {
		return []homeassistant.Entity{
			stateAt("binary_sensor.bridge_connection_state", "off", changed),
			stateAt("sensor.z1", "unavailable", changed),
			stateAt("sensor.z2", "unavailable", changed),
			stateAt("sensor.z3", "unavailable", changed),
		}, nil
	}
	m.GetConfigEntriesFn = func(context.Context, string) ([]homeassistant.ConfigEntryFull, error) {
		return []homeassistant.ConfigEntryFull{{EntryID: "ce_mqtt", Domain: "mqtt", Title: "MQTT broker", State: "loaded"}}, nil
	}
	h := healthHandlerAt(healthNow)

	report := deviceHealthJSON(t, h, m, nil)
	if dead := issuesOf(report, deviceCategoryAllUnavailable); len(dead) != 0 {
		t.Errorf("devices behind the dead bridge reported singly: %+v", dead)
	}
	if len(report.Outages) != 1 || report.Outages[0].ViaDeviceID != "bridge" {
		t.Fatalf("outages = %+v, want one parent outage", report.Outages)
	}
	if got := report.Statistics.ByCategory[deviceReportIntegrationOutage]; got != 3 {
		t.Errorf("by_category.integration_outage = %d, want 3", got)
	}

	out := deviceHealthResult(t, h, m, map[string]any{"format": "natural"}).Content[0].Text
	if want := "- **Zigbee2MQTT Bridge** (mqtt, devices behind `bridge`): all 3 devices unavailable for 2d 0h"; !strings.Contains(out, want) {
		t.Errorf("missing %q\n%s", want, out)
	}
}

func TestDeviceHealth_AllUnavailableIgnoresForeignEntities(t *testing.T) {
	t.Parallel()

	// Battery Notes attaches a text sensor to the device under its own config entry;
	// it stays available when the device dies and must not count as proof of life.
	withForeign := func(m *UniversalMockClient, deviceID string, own []homeassistant.EntityRegistryEntry) {
		m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return append(slices.Clone(own), homeassistant.EntityRegistryEntry{
				EntityID: "sensor." + deviceID + "_battery_type", DeviceID: deviceID, ConfigEntryID: "ce_bn",
			}), nil
		}
		inner := m.GetStatesFn
		m.GetStatesFn = func(ctx context.Context) ([]homeassistant.Entity, error) {
			states, err := inner(ctx)
			return append(states, stateAt("sensor."+deviceID+"_battery_type", "CR2032", healthNow)), err
		}
	}

	t.Run("dead device still flagged", func(t *testing.T) {
		t.Parallel()
		m := allUnavailableMock()
		own, _ := m.GetEntityRegistryFn(context.Background())
		withForeign(m, "dev_dead", own)
		report := deviceHealthJSON(t, healthHandlerAt(healthNow), m, nil)
		issue, ok := issuesOf(report, deviceCategoryAllUnavailable)["dev_dead"]
		if !ok || !reflect.DeepEqual(issue.Entities, []string{"sensor.a", "sensor.b"}) {
			t.Errorf("all_unavailable issue for dev_dead = %+v (found %v), want entities [sensor.a sensor.b]", issue, ok)
		}
	})

	t.Run("outage not blocked", func(t *testing.T) {
		t.Parallel()
		m := outageMock()
		own, _ := m.GetEntityRegistryFn(context.Background())
		withForeign(m, "m1", own)
		report := deviceHealthJSON(t, healthHandlerAt(healthNow), m, nil)
		if len(report.Outages) != 1 || report.Outages[0].DeviceCount != 3 {
			t.Errorf("outages = %+v, want one of 3 devices", report.Outages)
		}
	})
}

func TestDeviceHealth_AllUnavailableWithoutStates(t *testing.T) {
	t.Parallel()

	m := allUnavailableMock()
	m.GetStatesFn = func(context.Context) ([]homeassistant.Entity, error) { return nil, errors.New("ws closed") }
	res := deviceHealthResult(t, healthHandlerAt(healthNow), m, map[string]any{"format": "json"})

	var report DeviceHealthReport
	if err := json.Unmarshal([]byte(res.Content[0].Text), &report); err != nil {
		t.Fatalf("block 1 is not JSON: %v", err)
	}
	if dead := issuesOf(report, deviceCategoryAllUnavailable); len(dead) != 0 {
		t.Errorf("all_unavailable issues without states: %+v", dead)
	}
	last := res.Content[len(res.Content)-1].Text
	if want := "WARNING: entity states could not be read; all_unavailable was not checked"; last != want {
		t.Errorf("last block = %q, want %q", last, want)
	}
}
