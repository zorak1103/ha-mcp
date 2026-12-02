package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

func TestFindRemovalBlock(t *testing.T) {
	t.Parallel()

	entryMap := buildConfigEntryMap([]homeassistant.ConfigEntryFull{
		{EntryID: "ok1", Domain: "hue", SupportsRemoveDevice: true},
		{EntryID: "no1", Domain: "mobile_app", SupportsRemoveDevice: false},
		{EntryID: "no2", Domain: "fritz", SupportsRemoveDevice: false},
	})

	cases := []struct {
		name        string
		device      homeassistant.DeviceRegistryEntry
		devices     []homeassistant.DeviceRegistryEntry
		wantNil     bool
		wantEntryID string
		wantDomain  string
		wantHint    []string
		notHint     []string
	}{
		{
			name:        "only device of an unsupported entry points at manage_config_entry",
			device:      homeassistant.DeviceRegistryEntry{ID: "d1", ConfigEntries: []string{"no1"}},
			devices:     []homeassistant.DeviceRegistryEntry{{ID: "d1", ConfigEntries: []string{"no1"}}, {ID: "d2", ConfigEntries: []string{"ok1"}}},
			wantEntryID: "no1",
			wantDomain:  "mobile_app",
			wantHint:    []string{"only device of config entry no1 (mobile_app)", "manage_config_entry(action='delete', entry_id='no1')"},
		},
		{
			name:        "shared unsupported entry points at the integration's own cleanup",
			device:      homeassistant.DeviceRegistryEntry{ID: "d1", ConfigEntries: []string{"no2"}},
			devices:     []homeassistant.DeviceRegistryEntry{{ID: "d1", ConfigEntries: []string{"no2"}}, {ID: "d2", ConfigEntries: []string{"no2"}}},
			wantEntryID: "no2",
			wantDomain:  "fritz",
			wantHint:    []string{"other devices share config entry no2 (fritz)", "integration's own cleanup"},
			notHint:     []string{"manage_config_entry"},
		},
		{
			name:    "all entries supported returns nil",
			device:  homeassistant.DeviceRegistryEntry{ID: "d1", ConfigEntries: []string{"ok1"}},
			devices: []homeassistant.DeviceRegistryEntry{{ID: "d1", ConfigEntries: []string{"ok1"}}},
			wantNil: true,
		},
		{
			name:    "entry missing from the map is skipped without panic",
			device:  homeassistant.DeviceRegistryEntry{ID: "d1", ConfigEntries: []string{"gone"}},
			devices: []homeassistant.DeviceRegistryEntry{{ID: "d1", ConfigEntries: []string{"gone"}}},
			wantNil: true,
		},
		{
			name:        "second of two entries unsupported is named",
			device:      homeassistant.DeviceRegistryEntry{ID: "d1", ConfigEntries: []string{"ok1", "no1"}},
			devices:     []homeassistant.DeviceRegistryEntry{{ID: "d1", ConfigEntries: []string{"ok1", "no1"}}},
			wantEntryID: "no1",
			wantDomain:  "mobile_app",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			block := findRemovalBlock(tc.device, tc.devices, entryMap)
			if tc.wantNil {
				if block != nil {
					t.Fatalf("expected nil block, got %+v", block)
				}
				return
			}
			if block == nil {
				t.Fatal("expected a removal block, got nil")
			}
			if block.EntryID != tc.wantEntryID || block.Domain != tc.wantDomain {
				t.Errorf("block = %s/%s, want %s/%s", block.EntryID, block.Domain, tc.wantEntryID, tc.wantDomain)
			}
			for _, want := range tc.wantHint {
				if !strings.Contains(block.Hint, want) {
					t.Errorf("hint %q does not contain %q", block.Hint, want)
				}
			}
			for _, not := range tc.notHint {
				if strings.Contains(block.Hint, not) {
					t.Errorf("hint %q must not contain %q", block.Hint, not)
				}
			}
		})
	}
}

func TestCountOtherDevices(t *testing.T) {
	t.Parallel()
	devices := []homeassistant.DeviceRegistryEntry{
		{ID: "d1", ConfigEntries: []string{"e1"}},
		{ID: "d2", ConfigEntries: []string{"e1", "e2"}},
		{ID: "d3", ConfigEntries: []string{"e2"}},
	}
	if got := countOtherDevices(devices, "d1", "e1"); got != 1 {
		t.Errorf("countOtherDevices(d1, e1) = %d, want 1", got)
	}
	if got := countOtherDevices(devices, "d1", "e3"); got != 0 {
		t.Errorf("countOtherDevices(d1, e3) = %d, want 0", got)
	}
}

func TestDeviceEntities(t *testing.T) {
	t.Parallel()
	entities := []homeassistant.EntityRegistryEntry{
		{EntityID: "sensor.b", DeviceID: "d1"},
		{EntityID: "light.other", DeviceID: "d2"},
		{EntityID: "sensor.a", DeviceID: "d1"},
		{EntityID: "sensor.no_device"},
	}
	got := deviceEntities("d1", entities)
	if len(got) != 2 || got[0].EntityID != "sensor.a" || got[1].EntityID != "sensor.b" {
		t.Errorf("deviceEntities = %+v, want [sensor.a sensor.b]", got)
	}
}

func TestSurvivingEntities(t *testing.T) {
	t.Parallel()
	before := []homeassistant.EntityRegistryEntry{
		{EntityID: "sensor.own", DeviceID: "d1"},
		{EntityID: "sensor.foreign", DeviceID: "d1"},
	}
	before = append(before, homeassistant.EntityRegistryEntry{EntityID: "sensor.still_attached", DeviceID: "d1"})
	after := []homeassistant.EntityRegistryEntry{
		{EntityID: "sensor.foreign"},                        // device_id cleared by HA
		{EntityID: "sensor.still_attached", DeviceID: "d1"}, // HA kept the device
		{EntityID: "light.unrelated"},
	}
	got := survivingEntities(before, after)
	if len(got) != 1 || got[0].EntityID != "sensor.foreign" || got[0].DeviceID != "d1" {
		t.Errorf("survivingEntities = %+v, want the pre-delete sensor.foreign entry", got)
	}
	if got := survivingEntities(before, nil); len(got) != 0 {
		t.Errorf("survivingEntities with empty after = %+v, want none", got)
	}
}

func TestNewDeviceEntityRows(t *testing.T) {
	t.Parallel()
	device := &homeassistant.DeviceRegistryEntry{ID: "d1", Name: "Phone"}
	entities := []homeassistant.EntityRegistryEntry{
		{EntityID: "sensor.phone_battery_plus", Platform: "battery_notes", Name: "Battery Plus"},
	}
	rows := newDeviceEntityRows(entities, device)
	want := deviceEntityRow{EntityID: "sensor.phone_battery_plus", Platform: "battery_notes", Name: "Phone Battery Plus"}
	if len(rows) != 1 || rows[0] != want {
		t.Errorf("rows = %+v, want [%+v]", rows, want)
	}

	// No device and no entity name: the row has no name and the line falls back to the entity_id.
	bare := newDeviceEntityRows([]homeassistant.EntityRegistryEntry{{EntityID: "sensor.bare", Platform: "template"}}, nil)
	if len(bare) != 1 || bare[0].Name != "" {
		t.Errorf("bare rows = %+v, want one row without name", bare)
	}
	lines := formatDeviceEntityLines(append(rows, bare...))
	wantLines := "- Phone Battery Plus (sensor.phone_battery_plus)\n- sensor.bare"
	if lines != wantLines {
		t.Errorf("formatDeviceEntityLines = %q, want %q", lines, wantLines)
	}
}

// orphanTestClient builds a mock whose entity registry changes once the device's
// config entry is removed, the way HA deletes own entities and detaches the rest.
func orphanTestClient(t *testing.T, beforeErr, afterErr error) *UniversalMockClient {
	t.Helper()
	removed := false
	m := &UniversalMockClient{}
	m.GetDeviceRegistryFn = func(context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
		return []homeassistant.DeviceRegistryEntry{{ID: "abc123", Name: "Phone", ConfigEntries: []string{"entry1"}}}, nil
	}
	m.GetConfigEntriesFn = func(context.Context, string) ([]homeassistant.ConfigEntryFull, error) {
		return []homeassistant.ConfigEntryFull{{EntryID: "entry1", Domain: "mobile_app", SupportsRemoveDevice: true}}, nil
	}
	m.RemoveDeviceConfigEntryFn = func(context.Context, string, string) error {
		removed = true
		return nil
	}
	m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
		if !removed {
			if beforeErr != nil {
				return nil, beforeErr
			}
			return []homeassistant.EntityRegistryEntry{
				{EntityID: "sensor.phone_battery", Platform: "mobile_app", ConfigEntryID: "entry1", DeviceID: "abc123", OriginalName: "Battery"},
				{EntityID: "sensor.phone_battery_plus", Platform: "battery_notes", ConfigEntryID: "bn1", DeviceID: "abc123", Name: "Battery Plus"},
				{EntityID: "sensor.manual", Platform: "template", DeviceID: "abc123", Name: "Manual"},
				{EntityID: "light.other", Platform: "hue", ConfigEntryID: "hue1", DeviceID: "other"},
			}, nil
		}
		if afterErr != nil {
			return nil, afterErr
		}
		return []homeassistant.EntityRegistryEntry{
			{EntityID: "sensor.phone_battery_plus", Platform: "battery_notes", ConfigEntryID: "bn1", Name: "Battery Plus"},
			{EntityID: "sensor.manual", Platform: "template", Name: "Manual"},
			{EntityID: "light.other", Platform: "hue", ConfigEntryID: "hue1", DeviceID: "other"},
		}, nil
	}
	return m
}

func TestHandleDeleteDevice_Orphans(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := NewDeviceManageHandlers()
	deleteArgs := func(format string) map[string]any {
		args := map[string]any{"action": "delete", "device_id": "abc123"}
		if format != "" {
			args["format"] = format
		}
		return args
	}

	t.Run("foreign and config-entry-less survivors are listed", func(t *testing.T) {
		t.Parallel()
		res, err := h.handleManageDevice(ctx, orphanTestClient(t, nil, nil), deleteArgs(""))
		if err != nil || res.IsError {
			t.Fatalf("unexpected failure: err=%v res=%+v", err, res)
		}
		text := res.Content[0].Text
		want := "Device 'abc123' deleted from registry.\n\n" +
			"Orphaned entities from other integrations (kept, now without a device):\n" +
			"- Phone Manual (sensor.manual)\n" +
			"- Phone Battery Plus (sensor.phone_battery_plus)\n" +
			"Remove them with manage_entity(action='delete') if they are not needed."
		if text != want {
			t.Errorf("natural output =\n%s\nwant\n%s", text, want)
		}
		if strings.Contains(text, "light.other") || strings.Contains(text, "sensor.phone_battery ") {
			t.Errorf("output lists an entity that is not an orphan of this device: %s", text)
		}
	})

	t.Run("json lists orphaned_entities", func(t *testing.T) {
		t.Parallel()
		res, err := h.handleManageDevice(ctx, orphanTestClient(t, nil, nil), deleteArgs(formatJSON))
		if err != nil || res.IsError {
			t.Fatalf("unexpected failure: err=%v res=%+v", err, res)
		}
		if len(res.Content) != 1 {
			t.Fatalf("expected one content block, got %d", len(res.Content))
		}
		var got struct {
			DeviceID         string            `json:"device_id"`
			Deleted          bool              `json:"deleted"`
			OrphanedEntities []deviceEntityRow `json:"orphaned_entities"`
		}
		if err := json.Unmarshal([]byte(res.Content[0].Text), &got); err != nil {
			t.Fatalf("block 1 is not JSON: %v: %s", err, res.Content[0].Text)
		}
		if got.DeviceID != "abc123" || !got.Deleted || len(got.OrphanedEntities) != 2 ||
			got.OrphanedEntities[0].EntityID != "sensor.manual" || got.OrphanedEntities[1].Platform != "battery_notes" {
			t.Errorf("json = %+v", got)
		}
	})

	t.Run("own entities removed by HA are not reported", func(t *testing.T) {
		t.Parallel()
		m := orphanTestClient(t, nil, nil)
		beforeFn := m.GetEntityRegistryFn
		calls := 0
		m.GetEntityRegistryFn = func(c context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			calls++
			if calls == 1 {
				return beforeFn(c) // the device has own and foreign entities before the delete
			}
			// HA removed every entity of the device
			return []homeassistant.EntityRegistryEntry{{EntityID: "light.other", Platform: "hue", ConfigEntryID: "hue1", DeviceID: "other"}}, nil
		}
		res, err := h.handleManageDevice(ctx, m, deleteArgs(formatJSON))
		if err != nil || res.IsError {
			t.Fatalf("unexpected failure: err=%v res=%+v", err, res)
		}
		if res.Content[0].Text != `{"device_id":"abc123","deleted":true}` {
			t.Errorf("json = %s", res.Content[0].Text)
		}
		if calls != 2 {
			t.Errorf("expected the entity registry to be read before and after the delete, got %d reads", calls)
		}
	})

	t.Run("entities still attached to the device are not orphans", func(t *testing.T) {
		t.Parallel()
		// The device also lists a config entry that no longer exists, so HA keeps
		// it after the present entry is removed; its entities stay attached.
		m := orphanTestClient(t, nil, nil)
		m.GetDeviceRegistryFn = func(context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
			return []homeassistant.DeviceRegistryEntry{{ID: "abc123", Name: "Phone", ConfigEntries: []string{"entry1", "gone"}}}, nil
		}
		beforeFn := m.GetEntityRegistryFn
		calls := 0
		m.GetEntityRegistryFn = func(c context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			calls++
			if calls == 1 {
				return beforeFn(c)
			}
			return []homeassistant.EntityRegistryEntry{
				{EntityID: "sensor.phone_battery_plus", Platform: "battery_notes", ConfigEntryID: "bn1", DeviceID: "abc123", Name: "Battery Plus"},
				{EntityID: "sensor.manual", Platform: "template", Name: "Manual"}, // detached
			}, nil
		}
		res, err := h.handleManageDevice(ctx, m, deleteArgs(""))
		if err != nil || res.IsError {
			t.Fatalf("unexpected failure: err=%v res=%+v", err, res)
		}
		if strings.Contains(res.Content[0].Text, "sensor.phone_battery_plus") {
			t.Errorf("an entity still attached to the device is listed as orphan: %s", res.Content[0].Text)
		}
		if !strings.Contains(res.Content[0].Text, "(sensor.manual)") {
			t.Errorf("the detached entity is missing: %s", res.Content[0].Text)
		}
		if len(res.Content) != 2 || !strings.Contains(res.Content[1].Text, "gone") ||
			!strings.Contains(res.Content[1].Text, "may keep the device") {
			t.Errorf("expected a WARNING naming the missing config entry, got %+v", res.Content)
		}
	})

	t.Run("no existing config entry removes nothing and is an error", func(t *testing.T) {
		t.Parallel()
		for _, entries := range [][]string{{"gone"}, nil} {
			m := orphanTestClient(t, nil, nil)
			m.GetDeviceRegistryFn = func(context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
				return []homeassistant.DeviceRegistryEntry{{ID: "abc123", ConfigEntries: entries}}, nil
			}
			m.RemoveDeviceConfigEntryFn = func(context.Context, string, string) error {
				t.Error("RemoveDeviceConfigEntry must not be called")
				return nil
			}
			res, err := h.handleManageDevice(ctx, m, deleteArgs(""))
			if err != nil || res == nil || !res.IsError || !strings.Contains(res.Content[0].Text, "nothing was removed") {
				t.Errorf("entries %v: expected an error result saying nothing was removed, got err=%v res=%+v", entries, err, res)
			}
		}
	})

	t.Run("pre-delete read failure still deletes with a warning", func(t *testing.T) {
		t.Parallel()
		res, err := h.handleManageDevice(ctx, orphanTestClient(t, errors.New("ws down"), nil), deleteArgs(formatJSON))
		if err != nil || res.IsError {
			t.Fatalf("unexpected failure: err=%v res=%+v", err, res)
		}
		var block1 map[string]any
		if err := json.Unmarshal([]byte(res.Content[0].Text), &block1); err != nil {
			t.Fatalf("block 1 is not pure JSON: %v: %s", err, res.Content[0].Text)
		}
		if len(res.Content) != 2 || !strings.HasPrefix(res.Content[1].Text, "WARNING: ") ||
			!strings.Contains(res.Content[1].Text, "orphan check could not run") || !strings.Contains(res.Content[1].Text, "ws down") {
			t.Errorf("expected a WARNING block about the orphan check, got %+v", res.Content)
		}
	})

	t.Run("post-delete read failure lists the pre-delete entities", func(t *testing.T) {
		t.Parallel()
		res, err := h.handleManageDevice(ctx, orphanTestClient(t, nil, errors.New("ws down")), deleteArgs(""))
		if err != nil || res.IsError {
			t.Fatalf("unexpected failure: err=%v res=%+v", err, res)
		}
		if res.Content[0].Text != "Device 'abc123' deleted from registry." {
			t.Errorf("block 1 = %q", res.Content[0].Text)
		}
		if len(res.Content) != 2 {
			t.Fatalf("expected a WARNING block, got %+v", res.Content)
		}
		warn := res.Content[1].Text
		for _, want := range []string{"WARNING: ", "may have been left behind (could not re-check", "sensor.phone_battery_plus", "sensor.manual", "sensor.phone_battery)"} {
			if !strings.Contains(warn, want) {
				t.Errorf("warning %q does not contain %q", warn, want)
			}
		}
		if strings.Contains(warn, "light.other") {
			t.Errorf("warning lists another device's entity: %s", warn)
		}
	})
}

func dryRunFixture() (homeassistant.DeviceRegistryEntry, []homeassistant.DeviceRegistryEntry, []homeassistant.EntityRegistryEntry, map[string]homeassistant.ConfigEntryFull) {
	device := homeassistant.DeviceRegistryEntry{ID: "abc123", Name: "Phone", ConfigEntries: []string{"entry1", "gone"}}
	devices := []homeassistant.DeviceRegistryEntry{device, {ID: "tablet", ConfigEntries: []string{"entry1"}}}
	entities := []homeassistant.EntityRegistryEntry{
		{EntityID: "sensor.phone_battery", Platform: "mobile_app", ConfigEntryID: "entry1", DeviceID: "abc123", Name: "Battery"},
		{EntityID: "sensor.phone_battery_plus", Platform: "battery_notes", ConfigEntryID: "bn1", DeviceID: "abc123", Name: "Battery Plus"},
		{EntityID: "sensor.manual", Platform: "template", DeviceID: "abc123", Name: "Manual"},
		{EntityID: "light.other", Platform: "hue", ConfigEntryID: "hue1", DeviceID: "tablet"},
	}
	entryMap := buildConfigEntryMap([]homeassistant.ConfigEntryFull{
		{EntryID: "entry1", Domain: "mobile_app", SupportsRemoveDevice: true},
	})
	return device, devices, entities, entryMap
}

func TestBuildDeviceDeletePlan(t *testing.T) {
	t.Parallel()

	t.Run("removable device splits own and orphaned entities", func(t *testing.T) {
		t.Parallel()
		device, devices, entities, entryMap := dryRunFixture()
		plan := buildDeviceDeletePlan(device, devices, entities, entryMap)
		if !plan.DryRun || plan.DeviceID != "abc123" || plan.Name != "Phone" || !plan.Removable || plan.BlockedBy != nil {
			t.Errorf("plan header = %+v", plan)
		}
		wantEntries := []deviceDeleteConfigEntry{{EntryID: "entry1", Domain: "mobile_app", SupportsRemoveDevice: true, OtherDevices: 1}}
		if !reflect.DeepEqual(plan.ConfigEntries, wantEntries) {
			t.Errorf("config entries = %+v, want %+v (missing entries skipped)", plan.ConfigEntries, wantEntries)
		}
		if len(plan.OwnEntities) != 1 || plan.OwnEntities[0].EntityID != "sensor.phone_battery" {
			t.Errorf("own entities = %+v", plan.OwnEntities)
		}
		if len(plan.OrphanedEntities) != 2 || plan.OrphanedEntities[0].EntityID != "sensor.manual" ||
			plan.OrphanedEntities[1].EntityID != "sensor.phone_battery_plus" {
			t.Errorf("orphaned entities = %+v, want [sensor.manual sensor.phone_battery_plus]", plan.OrphanedEntities)
		}
	})

	t.Run("blocked device is not removable and names the entry", func(t *testing.T) {
		t.Parallel()
		device := homeassistant.DeviceRegistryEntry{ID: "abc123", ConfigEntries: []string{"ok", "no"}}
		entryMap := buildConfigEntryMap([]homeassistant.ConfigEntryFull{
			{EntryID: "ok", Domain: "hue", SupportsRemoveDevice: true},
			{EntryID: "no", Domain: "mobile_app", SupportsRemoveDevice: false},
		})
		plan := buildDeviceDeletePlan(device, []homeassistant.DeviceRegistryEntry{device}, nil, entryMap)
		if plan.Removable || plan.BlockedBy == nil || plan.BlockedBy.EntryID != "no" {
			t.Errorf("plan = %+v, want removable=false blocked by 'no'", plan)
		}
		if len(plan.ConfigEntries) != 2 || plan.ConfigEntries[1].SupportsRemoveDevice {
			t.Errorf("config entries = %+v", plan.ConfigEntries)
		}
	})

	t.Run("device without an existing config entry is not removable", func(t *testing.T) {
		t.Parallel()
		device := homeassistant.DeviceRegistryEntry{ID: "abc123", ConfigEntries: []string{"gone"}}
		plan := buildDeviceDeletePlan(device, []homeassistant.DeviceRegistryEntry{device}, nil, nil)
		if plan.Removable {
			t.Errorf("plan = %+v, want removable=false", plan)
		}
		text := formatDeviceDeletePlanNatural(plan)
		if !strings.Contains(text, "Removable: no - the device has no config entry that still exists") {
			t.Errorf("natural plan does not explain why: %s", text)
		}
	})

	t.Run("empty lists marshal as arrays", func(t *testing.T) {
		t.Parallel()
		device := homeassistant.DeviceRegistryEntry{ID: "abc123"}
		data, err := json.Marshal(buildDeviceDeletePlan(device, nil, nil, nil))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{`"config_entries":[]`, `"own_entities":[]`, `"orphaned_entities":[]`} {
			if !strings.Contains(string(data), want) {
				t.Errorf("json %s does not contain %s", data, want)
			}
		}
	})
}

func TestFormatDeviceDeletePlanNatural(t *testing.T) {
	t.Parallel()
	device, devices, entities, entryMap := dryRunFixture()
	text := formatDeviceDeletePlanNatural(buildDeviceDeletePlan(device, devices, entities, entryMap))
	if !strings.HasPrefix(text, "Dry run: nothing was changed.") {
		t.Errorf("text must start with the dry-run line: %s", text)
	}
	for _, want := range []string{
		"Removable: yes",
		"- entry1 (mobile_app): supports device removal: yes; other devices: 1",
		"- Phone Battery (sensor.phone_battery)",
		"- Phone Battery Plus (sensor.phone_battery_plus)",
		"predicted from config entries",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text does not contain %q:\n%s", want, text)
		}
	}

	blocked := homeassistant.DeviceRegistryEntry{ID: "abc123", ConfigEntries: []string{"no"}}
	blockedMap := buildConfigEntryMap([]homeassistant.ConfigEntryFull{{EntryID: "no", Domain: "mobile_app"}})
	text = formatDeviceDeletePlanNatural(buildDeviceDeletePlan(blocked, []homeassistant.DeviceRegistryEntry{blocked}, nil, blockedMap))
	for _, want := range []string{"Removable: no", "integration mobile_app does not support device removal", "manage_config_entry(action='delete', entry_id='no')"} {
		if !strings.Contains(text, want) {
			t.Errorf("blocked text does not contain %q:\n%s", want, text)
		}
	}
}

func TestHandleDeleteDevice_DryRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := NewDeviceManageHandlers()

	newClient := func(t *testing.T) *UniversalMockClient {
		t.Helper()
		_, devices, entities, _ := dryRunFixture()
		m := &UniversalMockClient{}
		m.GetDeviceRegistryFn = func(context.Context) ([]homeassistant.DeviceRegistryEntry, error) { return devices, nil }
		m.GetConfigEntriesFn = func(context.Context, string) ([]homeassistant.ConfigEntryFull, error) {
			return []homeassistant.ConfigEntryFull{{EntryID: "entry1", Domain: "mobile_app", SupportsRemoveDevice: false}}, nil
		}
		m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) { return entities, nil }
		m.RemoveDeviceConfigEntryFn = func(context.Context, string, string) error {
			t.Error("dry_run must not call RemoveDeviceConfigEntry")
			return nil
		}
		m.UpdateDeviceRegistryEntryFn = func(context.Context, string, homeassistant.DeviceRegistryUpdateConfig) (*homeassistant.DeviceRegistryEntry, error) {
			t.Error("dry_run must not call UpdateDeviceRegistryEntry")
			return &homeassistant.DeviceRegistryEntry{}, nil
		}
		return m
	}

	t.Run("json plan, blocked device is not an error", func(t *testing.T) {
		t.Parallel()
		res, err := h.handleManageDevice(ctx, newClient(t), map[string]any{
			"action": "delete", "device_id": "abc123", "dry_run": true, "format": formatJSON,
		})
		if err != nil || res.IsError {
			t.Fatalf("unexpected failure: err=%v res=%+v", err, res)
		}
		var plan deviceDeletePlan
		if err := json.Unmarshal([]byte(res.Content[0].Text), &plan); err != nil {
			t.Fatalf("not a deviceDeletePlan: %v: %s", err, res.Content[0].Text)
		}
		if !plan.DryRun || plan.Removable || plan.BlockedBy == nil || len(plan.OrphanedEntities) != 2 {
			t.Errorf("plan = %+v", plan)
		}
	})

	t.Run("natural plan", func(t *testing.T) {
		t.Parallel()
		res, err := h.handleManageDevice(ctx, newClient(t), map[string]any{"action": "delete", "device_id": "abc123", "dry_run": true})
		if err != nil || res.IsError || !strings.HasPrefix(res.Content[0].Text, "Dry run: nothing was changed.") {
			t.Fatalf("unexpected result: err=%v res=%+v", err, res)
		}
	})

	t.Run("entity registry failure is an error", func(t *testing.T) {
		t.Parallel()
		m := newClient(t)
		m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) { return nil, errors.New("ws down") }
		res, err := h.handleManageDevice(ctx, m, map[string]any{"action": "delete", "device_id": "abc123", "dry_run": true})
		if err != nil || res == nil || !res.IsError || !strings.Contains(res.Content[0].Text, "ws down") {
			t.Errorf("expected an error result naming the read failure, got err=%v res=%+v", err, res)
		}
	})

	t.Run("unknown device", func(t *testing.T) {
		t.Parallel()
		res, err := h.handleManageDevice(ctx, newClient(t), map[string]any{"action": "delete", "device_id": "nope", "dry_run": true})
		if err != nil || !res.IsError || !strings.Contains(res.Content[0].Text, "not found") {
			t.Errorf("expected not found, got err=%v res=%+v", err, res)
		}
	})

	for _, action := range []string{"get", "update"} {
		t.Run(action+" refuses dry_run true", func(t *testing.T) {
			t.Parallel()
			res, err := h.handleManageDevice(ctx, newClient(t), map[string]any{
				"action": action, "device_id": "abc123", "dry_run": true, "name_by_user": "X",
			})
			if err != nil || !res.IsError || !strings.Contains(res.Content[0].Text, "dry_run applies to action=delete only") {
				t.Errorf("expected refusal, got err=%v res=%+v", err, res)
			}
		})
	}

	t.Run("update accepts dry_run false", func(t *testing.T) {
		t.Parallel()
		m := newClient(t)
		m.UpdateDeviceRegistryEntryFn = func(_ context.Context, id string, _ homeassistant.DeviceRegistryUpdateConfig) (*homeassistant.DeviceRegistryEntry, error) {
			return &homeassistant.DeviceRegistryEntry{ID: id}, nil
		}
		res, err := h.handleManageDevice(ctx, m, map[string]any{
			"action": "update", "device_id": "abc123", "dry_run": false, "name_by_user": "X",
		})
		if err != nil || res.IsError {
			t.Errorf("unexpected failure: err=%v res=%+v", err, res)
		}
	})

	t.Run("string dry_run is rejected", func(t *testing.T) {
		t.Parallel()
		res, err := h.handleManageDevice(ctx, newClient(t), map[string]any{"action": "delete", "device_id": "abc123", "dry_run": "true"})
		if err != nil || !res.IsError || !strings.Contains(res.Content[0].Text, "must be a boolean") {
			t.Errorf("expected strict-bool error, got err=%v res=%+v", err, res)
		}
	})
}
