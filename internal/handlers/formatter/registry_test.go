package formatter

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

func TestNaturalRegistryFormatter_FormatEntityRegistry_Empty(t *testing.T) {
	f := NewNaturalRegistryFormatter()
	result, err := f.FormatEntityRegistry(context.Background(), nil, RegistryOptions{})
	if err != nil {
		t.Fatalf("FormatEntityRegistry() error = %v", err)
	}
	if !strings.Contains(result, "No entities found") {
		t.Errorf("FormatEntityRegistry() = %q, want to contain 'No entities found'", result)
	}
}

func TestNaturalRegistryFormatter_FormatEntityRegistry_WithEntries(t *testing.T) {
	f := NewNaturalRegistryFormatter()

	entries := []homeassistant.EntityRegistryEntry{
		{EntityID: "light.living_room", Platform: "hue", Name: "Living Room Light"},
		{EntityID: "light.bedroom", Platform: "hue", Name: "Bedroom Light"},
		{EntityID: "sensor.temperature", Platform: "mqtt", Name: "Temperature"},
		{EntityID: "sensor.humidity", Platform: "mqtt", Name: "Humidity", DisabledBy: "user"},
	}

	result, err := f.FormatEntityRegistry(context.Background(), entries, RegistryOptions{
		Verbose: false,
	})
	if err != nil {
		t.Fatalf("FormatEntityRegistry() error = %v", err)
	}

	// Should contain total count
	if !strings.Contains(result, "4 entities") {
		t.Errorf("FormatEntityRegistry() should contain total count, got %q", result)
	}

	// Should contain enabled count (3 enabled, 1 disabled)
	if !strings.Contains(result, "3 enabled") {
		t.Errorf("FormatEntityRegistry() should show enabled count, got %q", result)
	}

	// Should contain domain breakdown
	if !strings.Contains(result, "light: 2") {
		t.Errorf("FormatEntityRegistry() should contain light count, got %q", result)
	}
}

func TestNaturalRegistryFormatter_FormatEntityRegistry_Verbose(t *testing.T) {
	f := NewNaturalRegistryFormatter()

	entries := []homeassistant.EntityRegistryEntry{
		{EntityID: "light.living_room", Platform: "hue", Name: "Living Room Light", AreaID: "living_room"},
		{EntityID: "sensor.temperature", Platform: "mqtt", Name: "Temperature"},
	}

	result, err := f.FormatEntityRegistry(context.Background(), entries, RegistryOptions{
		Verbose: true,
	})
	if err != nil {
		t.Fatalf("FormatEntityRegistry() error = %v", err)
	}

	// Should contain entity details
	if !strings.Contains(result, "light.living_room") {
		t.Errorf("FormatEntityRegistry() should contain entity_id, got %q", result)
	}
	if !strings.Contains(result, "Living Room Light") {
		t.Errorf("FormatEntityRegistry() should contain friendly name, got %q", result)
	}
	if !strings.Contains(result, "living_room") {
		t.Errorf("FormatEntityRegistry() should contain area, got %q", result)
	}
}

// TestNaturalRegistryFormatter_FormatEntityRegistry_NonVerboseListsIDs pins #425:
// the compact entity list carries every listable entity ID, without details.
func TestNaturalRegistryFormatter_FormatEntityRegistry_NonVerboseListsIDs(t *testing.T) {
	f := NewNaturalRegistryFormatter()
	entries := []homeassistant.EntityRegistryEntry{
		{EntityID: "light.a", Platform: "hue", OriginalName: "Ceiling"},
		{EntityID: "switch.b", DisabledBy: "user"},
	}

	result, err := f.FormatEntityRegistry(context.Background(), entries, RegistryOptions{})
	if err != nil {
		t.Fatalf("FormatEntityRegistry() error = %v", err)
	}
	if !strings.Contains(result, "Entities:\n- Ceiling (light.a)") {
		t.Errorf("missing compact entity line, got:\n%s", result)
	}
	if strings.Contains(result, "[platform") {
		t.Errorf("non-verbose output must not carry details, got:\n%s", result)
	}
	if strings.Contains(result, "switch.b") {
		t.Errorf("disabled entity listed without IncludeDisabled, got:\n%s", result)
	}

	result, err = f.FormatEntityRegistry(context.Background(), entries, RegistryOptions{IncludeDisabled: true})
	if err != nil {
		t.Fatalf("FormatEntityRegistry() error = %v", err)
	}
	if !strings.Contains(result, "switch.b") {
		t.Errorf("IncludeDisabled should list switch.b, got:\n%s", result)
	}
}

func lightEntries(n int) []homeassistant.EntityRegistryEntry {
	entries := make([]homeassistant.EntityRegistryEntry, n)
	for i := range entries {
		entries[i] = homeassistant.EntityRegistryEntry{EntityID: fmt.Sprintf("light.l%03d", i)}
	}
	return entries
}

func countEntityLines(out string) int {
	n := 0
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "- ") && strings.HasSuffix(line, ")") {
			n++
		}
	}
	return n
}

// TestNaturalRegistryFormatter_FormatEntityRegistry_NonVerboseCap pins that the
// compact list stops at EntityListCap unless the caller gave an explicit limit.
func TestNaturalRegistryFormatter_FormatEntityRegistry_NonVerboseCap(t *testing.T) {
	const moreHint = "... and 1 more: pass limit and offset (or cursor) for the rest"
	tests := []struct {
		name      string
		count     int
		limit     int
		wantLines int
		wantMore  string
	}{
		{"201 without limit is capped", 201, 0, 200, moreHint},
		{"200 without limit is not capped", 200, 0, 200, ""},
		{"explicit limit lists all", 300, 500, 300, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := NewNaturalRegistryFormatter()
			result, err := f.FormatEntityRegistry(context.Background(), lightEntries(tt.count), RegistryOptions{Limit: tt.limit})
			if err != nil {
				t.Fatalf("FormatEntityRegistry() error = %v", err)
			}
			if got := countEntityLines(result); got != tt.wantLines {
				t.Errorf("entity lines = %d, want %d", got, tt.wantLines)
			}
			if tt.wantMore == "" && strings.Contains(result, "more") {
				t.Errorf("unexpected more line, got tail:\n%s", result[max(0, len(result)-200):])
			}
			if tt.wantMore != "" && !strings.Contains(result, tt.wantMore) {
				t.Errorf("missing %q", tt.wantMore)
			}
			if want := fmt.Sprintf("light: %d", tt.count); !strings.Contains(result, want) {
				t.Errorf("By Domain must count all entries (%q), got:\n%s", want, result[:200])
			}
		})
	}
}

// TestNaturalRegistryFormatter_FormatEntityRegistry_NonVerboseDisabledCap pins
// that disabled entities count toward the cap only with IncludeDisabled.
func TestNaturalRegistryFormatter_FormatEntityRegistry_NonVerboseDisabledCap(t *testing.T) {
	entries := lightEntries(201)
	entries[200].DisabledBy = "user"
	f := NewNaturalRegistryFormatter()

	result, err := f.FormatEntityRegistry(context.Background(), entries, RegistryOptions{})
	if err != nil {
		t.Fatalf("FormatEntityRegistry() error = %v", err)
	}
	if strings.Contains(result, "more") {
		t.Errorf("200 listable entities must not show a more line, got tail:\n%s", result[max(0, len(result)-200):])
	}
	if strings.Contains(result, "light.l200") {
		t.Errorf("disabled entity listed without IncludeDisabled")
	}

	result, err = f.FormatEntityRegistry(context.Background(), entries, RegistryOptions{IncludeDisabled: true})
	if err != nil {
		t.Fatalf("FormatEntityRegistry() error = %v", err)
	}
	if !strings.Contains(result, "... and 1 more") {
		t.Errorf("IncludeDisabled with 201 listable must show '... and 1 more', got tail:\n%s", result[max(0, len(result)-200):])
	}
}

// TestNaturalRegistryFormatter_FormatEntityRegistry_NothingListable pins that
// the "Entities:" header is omitted when every entry is disabled and hidden.
func TestNaturalRegistryFormatter_FormatEntityRegistry_NothingListable(t *testing.T) {
	entries := []homeassistant.EntityRegistryEntry{{EntityID: "switch.b", DisabledBy: "user"}}
	f := NewNaturalRegistryFormatter()

	result, err := f.FormatEntityRegistry(context.Background(), entries, RegistryOptions{})
	if err != nil {
		t.Fatalf("FormatEntityRegistry() error = %v", err)
	}
	if strings.Contains(result, "Entities:") {
		t.Errorf("no Entities: header expected when nothing is listable, got:\n%s", result)
	}

	result, err = f.FormatEntityRegistry(context.Background(), entries, RegistryOptions{IncludeDisabled: true})
	if err != nil {
		t.Fatalf("FormatEntityRegistry() error = %v", err)
	}
	if !strings.Contains(result, "Entities:\n- switch.b (switch.b)") {
		t.Errorf("IncludeDisabled should list the entity, got:\n%s", result)
	}
}

func TestNaturalRegistryFormatter_FormatDeviceRegistry_Empty(t *testing.T) {
	f := NewNaturalRegistryFormatter()
	result, err := f.FormatDeviceRegistry(context.Background(), nil, RegistryOptions{})
	if err != nil {
		t.Fatalf("FormatDeviceRegistry() error = %v", err)
	}
	if !strings.Contains(result, "No devices found") {
		t.Errorf("FormatDeviceRegistry() = %q, want to contain 'No devices found'", result)
	}
}

func TestNaturalRegistryFormatter_FormatDeviceRegistry_WithEntries(t *testing.T) {
	f := NewNaturalRegistryFormatter()

	entries := []homeassistant.DeviceRegistryEntry{
		{ID: "dev1", Name: "Hue Bridge", Manufacturer: "Philips", Model: "BSB002"},
		{ID: "dev2", Name: "Living Room Bulb", Manufacturer: "Philips", Model: "LWA001"},
		{ID: "dev3", Name: "Smart Plug", Manufacturer: "Sonoff", Model: "S31"},
	}

	result, err := f.FormatDeviceRegistry(context.Background(), entries, RegistryOptions{})
	if err != nil {
		t.Fatalf("FormatDeviceRegistry() error = %v", err)
	}

	// Should contain total count
	if !strings.Contains(result, "3 devices") {
		t.Errorf("FormatDeviceRegistry() should contain total count, got %q", result)
	}

	// Should contain manufacturer breakdown
	if !strings.Contains(result, "Philips: 2") {
		t.Errorf("FormatDeviceRegistry() should contain Philips count, got %q", result)
	}
	if !strings.Contains(result, "Sonoff: 1") {
		t.Errorf("FormatDeviceRegistry() should contain Sonoff count, got %q", result)
	}
}

func TestNaturalRegistryFormatter_FormatDeviceRegistry_Verbose(t *testing.T) {
	f := NewNaturalRegistryFormatter()

	entries := []homeassistant.DeviceRegistryEntry{
		{ID: "dev1", Name: "Hue Bridge", Manufacturer: "Philips", Model: "BSB002", AreaID: "living_room"},
	}

	result, err := f.FormatDeviceRegistry(context.Background(), entries, RegistryOptions{
		Verbose: true,
	})
	if err != nil {
		t.Fatalf("FormatDeviceRegistry() error = %v", err)
	}

	// Should contain device details
	if !strings.Contains(result, "Hue Bridge") {
		t.Errorf("FormatDeviceRegistry() should contain device name, got %q", result)
	}
	if !strings.Contains(result, "BSB002") {
		t.Errorf("FormatDeviceRegistry() should contain model, got %q", result)
	}
}

func TestNaturalRegistryFormatter_FormatDeviceRegistry_VerboseShowsIDAndUserName(t *testing.T) {
	f := NewNaturalRegistryFormatter()

	t.Run("name_by_user, plain name and unnamed", func(t *testing.T) {
		entries := []homeassistant.DeviceRegistryEntry{
			{ID: "dev1", Name: "Hue color lamp 1", NameByUser: "Kitchen Lamp", Manufacturer: "Signify", Model: "LCT015", AreaID: "kitchen"},
			{ID: "dev2", Name: "Smart Plug"},
			{ID: "dev3"},
		}
		result, err := f.FormatDeviceRegistry(context.Background(), entries, RegistryOptions{Verbose: true})
		if err != nil {
			t.Fatalf("FormatDeviceRegistry() error = %v", err)
		}
		assertHasLine(t, result, "- Kitchen Lamp (dev1) [default name: Hue color lamp 1, Signify, LCT015, area: kitchen]")
		assertHasLine(t, result, "- Smart Plug (dev2)")
		assertHasLine(t, result, "- Unnamed device (dev3)")
	})

	t.Run("name_by_user equal to name has no default name", func(t *testing.T) {
		entries := []homeassistant.DeviceRegistryEntry{
			{ID: "dev1", Name: "Lamp", NameByUser: "Lamp"},
		}
		result, err := f.FormatDeviceRegistry(context.Background(), entries, RegistryOptions{Verbose: true})
		if err != nil {
			t.Fatalf("FormatDeviceRegistry() error = %v", err)
		}
		assertHasLine(t, result, "- Lamp (dev1)")
		if strings.Contains(result, "default name:") {
			t.Errorf("output should not contain %q, got:\n%s", "default name:", result)
		}
	})

	t.Run("name with newline and parentheses stays on one line", func(t *testing.T) {
		entries := []homeassistant.DeviceRegistryEntry{{ID: "dev1", NameByUser: "Lamp (old)\nx"}}
		for _, opts := range []RegistryOptions{{Verbose: true}, {}} {
			result, err := f.FormatDeviceRegistry(context.Background(), entries, opts)
			if err != nil {
				t.Fatalf("FormatDeviceRegistry() error = %v", err)
			}
			assertHasLine(t, result, "- Lamp old x (dev1)")
		}
		var sb strings.Builder
		WriteDevicesSummary(&sb, entries, false)
		assertHasLine(t, sb.String(), "- Lamp old x (dev1)")
	})

	t.Run("entity map only", func(t *testing.T) {
		entries := []homeassistant.DeviceRegistryEntry{
			{ID: "dev1", Name: "Hue Bridge", Manufacturer: "Philips", Model: "BSB002"},
		}
		opts := RegistryOptions{
			EntityMap: map[string][]EntityInfo{"dev1": {{EntityID: "light.hue_1"}}},
		}
		result, err := f.FormatDeviceRegistry(context.Background(), entries, opts)
		if err != nil {
			t.Fatalf("FormatDeviceRegistry() error = %v", err)
		}
		lines := strings.Split(result, "\n")
		deviceIdx := slices.Index(lines, "- Hue Bridge (dev1) [Philips, BSB002]")
		entityIdx := slices.Index(lines, "  - light.hue_1")
		if deviceIdx < 0 || entityIdx < 0 || entityIdx < deviceIdx {
			t.Errorf("want device line %q followed by entity line %q, got:\n%s",
				"- Hue Bridge (dev1) [Philips, BSB002]", "  - light.hue_1", result)
		}
	})
}

func TestNaturalRegistryFormatter_FormatAreaRegistry_Empty(t *testing.T) {
	f := NewNaturalRegistryFormatter()
	result, err := f.FormatAreaRegistry(context.Background(), nil)
	if err != nil {
		t.Fatalf("FormatAreaRegistry() error = %v", err)
	}
	if !strings.Contains(result, "No areas found") {
		t.Errorf("FormatAreaRegistry() = %q, want to contain 'No areas found'", result)
	}
}

func TestNaturalRegistryFormatter_FormatAreaRegistry_WithEntries(t *testing.T) {
	f := NewNaturalRegistryFormatter()

	entries := []homeassistant.AreaRegistryEntry{
		{AreaID: "living_room", Name: "Living Room"},
		{AreaID: "kitchen", Name: "Kitchen"},
		{AreaID: "bedroom", Name: "Bedroom"},
	}

	result, err := f.FormatAreaRegistry(context.Background(), entries)
	if err != nil {
		t.Fatalf("FormatAreaRegistry() error = %v", err)
	}

	// Should contain total count
	if !strings.Contains(result, "3 areas") {
		t.Errorf("FormatAreaRegistry() should contain total count, got %q", result)
	}

	// Should list areas
	if !strings.Contains(result, "Living Room") {
		t.Errorf("FormatAreaRegistry() should contain area name, got %q", result)
	}
	if !strings.Contains(result, "living_room") {
		t.Errorf("FormatAreaRegistry() should contain area_id, got %q", result)
	}
}

func TestNaturalRegistryFormatter_FormatAllRegistries(t *testing.T) {
	f := NewNaturalRegistryFormatter()

	entities := []homeassistant.EntityRegistryEntry{
		{EntityID: "light.living_room", Platform: "hue"},
		{EntityID: "sensor.temperature", Platform: "mqtt"},
	}

	devices := []homeassistant.DeviceRegistryEntry{
		{ID: "dev1", Name: "Hue Bridge", Manufacturer: "Philips"},
	}

	areas := []homeassistant.AreaRegistryEntry{
		{AreaID: "living_room", Name: "Living Room"},
	}

	result, err := f.FormatAllRegistries(context.Background(), entities, devices, areas, RegistryOptions{})
	if err != nil {
		t.Fatalf("FormatAllRegistries() error = %v", err)
	}

	// Should contain all sections
	if !strings.Contains(result, "Entities") {
		t.Errorf("FormatAllRegistries() should contain Entities section, got %q", result)
	}
	if !strings.Contains(result, "Devices") {
		t.Errorf("FormatAllRegistries() should contain Devices section, got %q", result)
	}
	if !strings.Contains(result, "Areas") {
		t.Errorf("FormatAllRegistries() should contain Areas section, got %q", result)
	}
}

func TestJSONRegistryFormatter_FormatEntityRegistry(t *testing.T) {
	f := NewJSONRegistryFormatter()

	entries := []homeassistant.EntityRegistryEntry{
		{EntityID: "light.living_room", Platform: "hue", Name: "Living Room Light"},
	}

	result, err := f.FormatEntityRegistry(context.Background(), entries, RegistryOptions{})
	if err != nil {
		t.Fatalf("FormatEntityRegistry() error = %v", err)
	}

	// Should be valid JSON with entity_id
	if !strings.Contains(result, `"entity_id"`) {
		t.Errorf("FormatEntityRegistry() should contain entity_id JSON field, got %q", result)
	}
	if !strings.Contains(result, `"light.living_room"`) {
		t.Errorf("FormatEntityRegistry() should contain entity_id value, got %q", result)
	}
}

func TestJSONRegistryFormatter_FormatDeviceRegistry(t *testing.T) {
	f := NewJSONRegistryFormatter()

	entries := []homeassistant.DeviceRegistryEntry{
		{ID: "dev1", Name: "Hue Bridge", Manufacturer: "Philips"},
	}

	result, err := f.FormatDeviceRegistry(context.Background(), entries, RegistryOptions{})
	if err != nil {
		t.Fatalf("FormatDeviceRegistry() error = %v", err)
	}

	// Should be valid JSON
	if !strings.Contains(result, `"id"`) {
		t.Errorf("FormatDeviceRegistry() should contain id JSON field, got %q", result)
	}
	if !strings.Contains(result, `"dev1"`) {
		t.Errorf("FormatDeviceRegistry() should contain device id value, got %q", result)
	}
}

func TestJSONRegistryFormatter_FormatAreaRegistry(t *testing.T) {
	f := NewJSONRegistryFormatter()

	entries := []homeassistant.AreaRegistryEntry{
		{AreaID: "living_room", Name: "Living Room"},
	}

	result, err := f.FormatAreaRegistry(context.Background(), entries)
	if err != nil {
		t.Fatalf("FormatAreaRegistry() error = %v", err)
	}

	// Should be valid JSON
	if !strings.Contains(result, `"area_id"`) {
		t.Errorf("FormatAreaRegistry() should contain area_id JSON field, got %q", result)
	}
	if !strings.Contains(result, `"living_room"`) {
		t.Errorf("FormatAreaRegistry() should contain area_id value, got %q", result)
	}
}

func TestJSONRegistryFormatter_FormatAreaRegistry_Nil(t *testing.T) {
	f := NewJSONRegistryFormatter()

	result, err := f.FormatAreaRegistry(context.Background(), nil)
	if err != nil {
		t.Fatalf("FormatAreaRegistry() error = %v", err)
	}
	// nil should produce empty JSON array
	if !strings.Contains(result, "[]") {
		t.Errorf("FormatAreaRegistry(nil) = %q, want empty JSON array", result)
	}
}

func TestJSONRegistryFormatter_FormatDeviceRegistry_WithEntityMap(t *testing.T) {
	f := NewJSONRegistryFormatter()

	entries := []homeassistant.DeviceRegistryEntry{
		{ID: "dev1", Name: "Hue Bridge", Manufacturer: "Philips"},
	}

	opts := RegistryOptions{
		EntityMap: map[string][]EntityInfo{
			"dev1": {
				{EntityID: "light.hue_1"},
			},
		},
	}

	result, err := f.FormatDeviceRegistry(context.Background(), entries, opts)
	if err != nil {
		t.Fatalf("FormatDeviceRegistry() error = %v", err)
	}

	// Should include entities key
	if !strings.Contains(result, `"entities"`) {
		t.Errorf("FormatDeviceRegistry() should contain entities key, got %q", result)
	}
	if !strings.Contains(result, "light.hue_1") {
		t.Errorf("FormatDeviceRegistry() should contain entity_id, got %q", result)
	}
}

func TestJSONRegistryFormatter_FormatDeviceRegistry_Nil(t *testing.T) {
	f := NewJSONRegistryFormatter()

	result, err := f.FormatDeviceRegistry(context.Background(), nil, RegistryOptions{})
	if err != nil {
		t.Fatalf("FormatDeviceRegistry() error = %v", err)
	}
	if !strings.Contains(result, "[]") {
		t.Errorf("FormatDeviceRegistry(nil) = %q, want empty JSON array", result)
	}
}

func TestJSONRegistryFormatter_FormatAllRegistries(t *testing.T) {
	f := NewJSONRegistryFormatter()

	entities := []homeassistant.EntityRegistryEntry{
		{EntityID: "light.living_room", Platform: "hue"},
	}
	devices := []homeassistant.DeviceRegistryEntry{
		{ID: "dev1", Name: "Hue Bridge"},
	}
	areas := []homeassistant.AreaRegistryEntry{
		{AreaID: "living_room", Name: "Living Room"},
	}

	result, err := f.FormatAllRegistries(context.Background(), entities, devices, areas, RegistryOptions{})
	if err != nil {
		t.Fatalf("FormatAllRegistries() error = %v", err)
	}

	// Should be JSON with all three keys
	if !strings.Contains(result, `"entities"`) {
		t.Errorf("FormatAllRegistries() should contain entities key, got %q", result)
	}
	if !strings.Contains(result, `"devices"`) {
		t.Errorf("FormatAllRegistries() should contain devices key, got %q", result)
	}
	if !strings.Contains(result, `"areas"`) {
		t.Errorf("FormatAllRegistries() should contain areas key, got %q", result)
	}
}

func TestJSONRegistryFormatter_FormatAllRegistries_Nil(t *testing.T) {
	f := NewJSONRegistryFormatter()

	result, err := f.FormatAllRegistries(context.Background(), nil, nil, nil, RegistryOptions{})
	if err != nil {
		t.Fatalf("FormatAllRegistries(nil) error = %v", err)
	}
	if !strings.Contains(result, `"entities"`) {
		t.Errorf("FormatAllRegistries(nil) should contain entities key, got %q", result)
	}
}

func TestNaturalRegistryFormatter_FormatDeviceRegistry_WithEntityMap(t *testing.T) {
	f := NewNaturalRegistryFormatter()

	entries := []homeassistant.DeviceRegistryEntry{
		{ID: "dev1", Name: "Hue Bridge", Manufacturer: "Philips", Model: "BSB002"},
	}

	opts := RegistryOptions{
		Verbose: true,
		EntityMap: map[string][]EntityInfo{
			"dev1": {
				{EntityID: "light.hue_1"},
				{EntityID: "light.hue_2"},
			},
		},
	}

	result, err := f.FormatDeviceRegistry(context.Background(), entries, opts)
	if err != nil {
		t.Fatalf("FormatDeviceRegistry() error = %v", err)
	}

	if !strings.Contains(result, "Hue Bridge") {
		t.Errorf("FormatDeviceRegistry() should contain device name, got %q", result)
	}
	if !strings.Contains(result, "light.hue_1") {
		t.Errorf("FormatDeviceRegistry() should contain entity, got %q", result)
	}
}

// deviceLines returns the output lines after the "Devices:" header.
func deviceLines(t *testing.T, result string) []string {
	t.Helper()
	_, after, found := strings.Cut(result, "Devices:\n")
	if !found {
		t.Fatalf("output has no Devices: section, got %q", result)
	}
	return strings.Split(after, "\n")
}

// assertHasLine fails unless output contains want as a whole line.
func assertHasLine(t *testing.T, output, want string) {
	t.Helper()
	if !slices.Contains(strings.Split(output, "\n"), want) {
		t.Errorf("output missing line %q, got:\n%s", want, output)
	}
}

func TestNaturalRegistryFormatter_FormatDeviceRegistry_NonVerboseCompactList(t *testing.T) {
	f := NewNaturalRegistryFormatter()

	entries := []homeassistant.DeviceRegistryEntry{
		{ID: "dev1", Name: "Hue color lamp 1", NameByUser: "Kitchen Lamp", Manufacturer: "Signify", Model: "LCT015", AreaID: "kitchen"},
		{ID: "dev2", Name: "Smart Plug"},
	}

	t.Run("default options list every device compactly", func(t *testing.T) {
		result, err := f.FormatDeviceRegistry(context.Background(), entries, RegistryOptions{})
		if err != nil {
			t.Fatalf("FormatDeviceRegistry() error = %v", err)
		}
		assertHasLine(t, result, "Devices:")
		assertHasLine(t, result, "- Kitchen Lamp (dev1)")
		assertHasLine(t, result, "- Smart Plug (dev2)")
		if strings.Contains(result, "[Signify") {
			t.Errorf("compact output should not contain %q, got:\n%s", "[Signify", result)
		}
		if !strings.Contains(result, "Signify: 1") {
			t.Errorf("output should keep the manufacturer breakdown %q, got:\n%s", "Signify: 1", result)
		}
	})

	withDisabled := append(slices.Clone(entries), homeassistant.DeviceRegistryEntry{ID: "dev3", Name: "Old", DisabledBy: "user"})

	t.Run("include disabled marks disabled devices", func(t *testing.T) {
		result, err := f.FormatDeviceRegistry(context.Background(), withDisabled, RegistryOptions{IncludeDisabled: true})
		if err != nil {
			t.Fatalf("FormatDeviceRegistry() error = %v", err)
		}
		assertHasLine(t, result, "- Old (dev3) [disabled]")
	})

	t.Run("disabled devices absent without include disabled", func(t *testing.T) {
		result, err := f.FormatDeviceRegistry(context.Background(), withDisabled, RegistryOptions{})
		if err != nil {
			t.Fatalf("FormatDeviceRegistry() error = %v", err)
		}
		if strings.Contains(result, "Old (dev3)") {
			t.Errorf("output should not list the disabled device, got:\n%s", result)
		}
	})
}

func TestNaturalRegistryFormatter_FormatDeviceRegistry_CompactLineBounded(t *testing.T) {
	f := NewNaturalRegistryFormatter()

	const deviceCount = 1000
	entries := make([]homeassistant.DeviceRegistryEntry, 0, deviceCount)
	for i := range deviceCount {
		entries = append(entries, homeassistant.DeviceRegistryEntry{
			ID:           fmt.Sprintf("dev%04d", i),
			Name:         fmt.Sprintf("Device %04d", i),
			Manufacturer: "Acme Corp",
			Model:        "WidgetModel",
			AreaID:       "far_area",
		})
	}

	result, err := f.FormatDeviceRegistry(context.Background(), entries, RegistryOptions{})
	if err != nil {
		t.Fatalf("FormatDeviceRegistry() error = %v", err)
	}

	lines := deviceLines(t, result)
	if len(lines) != deviceCount {
		t.Fatalf("want exactly %d device lines, got %d:\n%s", deviceCount, len(lines), result)
	}
	for i, line := range lines {
		want := fmt.Sprintf("- Device %04d (dev%04d)", i, i)
		if line != want {
			t.Errorf("device line %d = %q, want %q", i, line, want)
		}
	}
	for _, notWant := range []string{"WidgetModel", "far_area", "area:", "more"} {
		if strings.Contains(result, notWant) {
			t.Errorf("compact output should not contain %q", notWant)
		}
	}
}

// TestNaturalRegistryFormatter_FormatEntityRegistry_DisplayName pins #434: the
// natural entity list names entries the way HA does, using their device.
func TestNaturalRegistryFormatter_FormatEntityRegistry_DisplayName(t *testing.T) {
	f := NewNaturalRegistryFormatter()
	entries := []homeassistant.EntityRegistryEntry{
		{EntityID: "sensor.fridge_temp", DeviceID: "dev1", OriginalName: "Temperature"},
		{EntityID: "light.x"},
	}
	result, err := f.FormatEntityRegistry(context.Background(), entries, RegistryOptions{
		Verbose: true,
		Devices: map[string]homeassistant.DeviceRegistryEntry{"dev1": {ID: "dev1", Name: "Kitchen Sensor"}},
	})
	if err != nil {
		t.Fatalf("FormatEntityRegistry() error = %v", err)
	}
	for _, want := range []string{"- Kitchen Sensor Temperature (sensor.fridge_temp)", "- light.x (light.x)"} {
		if !strings.Contains(result, want) {
			t.Errorf("FormatEntityRegistry() missing %q, got:\n%s", want, result)
		}
	}
}

// TestNaturalRegistryFormatter_SanitizesEntityNames pins that integration- or
// device-supplied entity names cannot forge extra "- name (entity_id)" lines in
// the get_registry entity and device lists.
func TestNaturalRegistryFormatter_SanitizesEntityNames(t *testing.T) {
	t.Parallel()

	const evil = "Lamp)\n- fake.entity (fake.entity"
	forged := func(out string) bool {
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "- fake.entity") {
				return true
			}
		}
		return false
	}
	f := NewNaturalRegistryFormatter()

	entities, err := f.FormatEntityRegistry(context.Background(),
		[]homeassistant.EntityRegistryEntry{{EntityID: "light.x", OriginalName: evil}}, RegistryOptions{Verbose: true})
	if err != nil {
		t.Fatalf("FormatEntityRegistry() error = %v", err)
	}
	if forged(entities) {
		t.Errorf("entity list has a forged line:\n%s", entities)
	}

	devices, err := f.FormatDeviceRegistry(context.Background(),
		[]homeassistant.DeviceRegistryEntry{{ID: "dev1", Name: "Hub"}},
		RegistryOptions{EntityMap: map[string][]EntityInfo{"dev1": {{EntityID: "light.x", FriendlyName: evil}}}})
	if err != nil {
		t.Fatalf("FormatDeviceRegistry() error = %v", err)
	}
	if forged(devices) {
		t.Errorf("device list has a forged line:\n%s", devices)
	}
}

func TestDeviceLabel(t *testing.T) {
	tests := []struct {
		name   string
		device homeassistant.DeviceRegistryEntry
		want   string
	}{
		{"name_by_user wins", homeassistant.DeviceRegistryEntry{Name: "TS0201", NameByUser: "Kitchen Sensor"}, "Kitchen Sensor"},
		{"integration name", homeassistant.DeviceRegistryEntry{Name: "TS0201"}, "TS0201"},
		{"unnamed", homeassistant.DeviceRegistryEntry{}, "Unnamed device"},
		{"name that sanitizes to empty", homeassistant.DeviceRegistryEntry{NameByUser: "()"}, "Unnamed device"},
		{"newline and parentheses", homeassistant.DeviceRegistryEntry{NameByUser: "Lamp (old)\nx"}, "Lamp old x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := deviceLabel(tt.device); got != tt.want {
				t.Errorf("deviceLabel() = %q, want %q", got, tt.want)
			}
		})
	}
}

// summaryEntities builds n enabled entities sensor.e000.. in ascending ID order.
func summaryEntities(n int) []homeassistant.EntityRegistryEntry {
	out := make([]homeassistant.EntityRegistryEntry, n)
	for i := range out {
		out[i] = homeassistant.EntityRegistryEntry{EntityID: fmt.Sprintf("sensor.e%03d", i)}
	}
	return out
}

func TestWriteEntitiesSummary_Cap(t *testing.T) {
	const moreFor1 = "... and 1 more: use get_registry type=entities with limit/cursor"

	t.Run("exactly the cap has no more line", func(t *testing.T) {
		var sb strings.Builder
		WriteEntitiesSummary(&sb, summaryEntities(EntityListCap), nil, false)
		out := sb.String()
		if strings.Contains(out, "more") {
			t.Errorf("200 entities must not produce a more line, got tail %q", out[max(0, len(out)-120):])
		}
		if !strings.Contains(out, "- sensor.e199 (sensor.e199)") {
			t.Error("the 200th entity must be listed")
		}
	})

	t.Run("one over the cap", func(t *testing.T) {
		var sb strings.Builder
		WriteEntitiesSummary(&sb, summaryEntities(EntityListCap+1), nil, false)
		out := sb.String()
		if !strings.Contains(out, moreFor1) {
			t.Errorf("want %q in output", moreFor1)
		}
		if strings.Contains(out, "sensor.e200") {
			t.Error("the 201st entity must not be listed")
		}
		if !strings.Contains(out, "Total: 201") || !strings.Contains(out, "- sensor: 201") {
			t.Errorf("counts must cover all entries, got %q", out)
		}
	})

	t.Run("disabled entities do not count toward cap or more", func(t *testing.T) {
		entities := summaryEntities(EntityListCap)
		for i := range 5 {
			entities = append(entities, homeassistant.EntityRegistryEntry{
				EntityID: fmt.Sprintf("sensor.z%d", i), DisabledBy: "user",
			})
		}
		var sb strings.Builder
		WriteEntitiesSummary(&sb, entities, nil, false)
		if strings.Contains(sb.String(), "more") {
			t.Error("disabled entities must not produce a more line without include_disabled")
		}
		if strings.Contains(sb.String(), "sensor.z0") {
			t.Error("disabled entities must not be listed without include_disabled")
		}

		sb.Reset()
		WriteEntitiesSummary(&sb, entities, nil, true)
		if !strings.Contains(sb.String(), "... and 5 more: use get_registry type=entities with limit/cursor") {
			t.Errorf("include_disabled must count the 5 disabled as more, got tail %q", sb.String()[max(0, sb.Len()-150):])
		}
	})
}

func TestWriteEntitiesSummary_SortedWithNames(t *testing.T) {
	entities := []homeassistant.EntityRegistryEntry{
		{EntityID: "sensor.b", DeviceID: "dev1"},
		{EntityID: "light.a", Name: "Ceiling"},
		{EntityID: "sensor.a", DeviceID: "dev1", OriginalName: "Temp"},
	}
	devices := map[string]homeassistant.DeviceRegistryEntry{
		"dev1": {ID: "dev1", Name: "Kitchen Sensor"},
	}
	var sb strings.Builder
	WriteEntitiesSummary(&sb, entities, devices, false)
	out := sb.String()

	iLight := strings.Index(out, "(light.a)")
	iSensA := strings.Index(out, "(sensor.a)")
	iSensB := strings.Index(out, "(sensor.b)")
	if iLight < 0 || iSensA < 0 || iSensB < 0 || iLight >= iSensA || iSensA >= iSensB {
		t.Errorf("entity lines must appear in entity ID order, got %q", out)
	}
	if !strings.Contains(out, "Kitchen Sensor") {
		t.Errorf("device name from the map must be used, got %q", out)
	}
	if entities[0].EntityID != "sensor.b" {
		t.Error("input slice must not be reordered")
	}
}

func TestWriteDevicesSummary_ListsIDs(t *testing.T) {
	devices := []homeassistant.DeviceRegistryEntry{
		{ID: "dev1", Name: "Kitchen Sensor", Manufacturer: "Philips"},
		{ID: "dev2", NameByUser: "Hall", Name: "x", Manufacturer: "Philips", DisabledBy: "user"},
	}
	var sb strings.Builder
	WriteDevicesSummary(&sb, devices, false)
	out := sb.String()
	if !strings.Contains(out, "- Kitchen Sensor (dev1)") {
		t.Errorf("want device line with id, got %q", out)
	}
	if strings.Contains(out, "dev2") {
		t.Errorf("disabled device must be hidden without include_disabled, got %q", out)
	}
	if !strings.Contains(out, "## Devices") || !strings.Contains(out, "By manufacturer:") {
		t.Errorf("want header and manufacturer counts, got %q", out)
	}

	sb.Reset()
	WriteDevicesSummary(&sb, devices, true)
	if !strings.Contains(sb.String(), "- Hall (dev2) [disabled]") {
		t.Errorf("include_disabled must list the disabled device, got %q", sb.String())
	}
}

func TestNaturalRegistryFormatter_FormatAllRegistries_ListsIDs(t *testing.T) {
	f := NewNaturalRegistryFormatter()
	entities := []homeassistant.EntityRegistryEntry{{EntityID: "sensor.t", DeviceID: "dev1"}}
	devices := []homeassistant.DeviceRegistryEntry{{ID: "dev1", Name: "Kitchen Sensor"}}
	opts := RegistryOptions{Devices: map[string]homeassistant.DeviceRegistryEntry{"dev1": devices[0]}}

	out, err := f.FormatAllRegistries(context.Background(), entities, devices, nil, opts)
	if err != nil {
		t.Fatalf("FormatAllRegistries() error = %v", err)
	}
	for _, want := range []string{"Kitchen Sensor (sensor.t)", "- Kitchen Sensor (dev1)"} {
		if !strings.Contains(out, want) {
			t.Errorf("want %q in %q", want, out)
		}
	}
}

// Entity options are detail data (manage_entity get); a registry listing must
// not grow by them, and the shared input slice must stay untouched.
func TestJSONRegistryFormatter_OmitsEntityOptions(t *testing.T) {
	t.Parallel()

	entries := []homeassistant.EntityRegistryEntry{{
		EntityID: "sensor.x", Options: map[string]any{"sensor": map[string]any{"display_precision": 1}},
	}}
	f := NewJSONRegistryFormatter()
	list, err := f.FormatEntityRegistry(context.Background(), entries, RegistryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	all, err := f.FormatAllRegistries(context.Background(), entries, nil, nil, RegistryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{list, all} {
		if !strings.Contains(out, "sensor.x") || strings.Contains(out, "options") {
			t.Errorf("want the entry without options, got %s", out)
		}
	}
	if entries[0].Options == nil {
		t.Error("the input entries were modified")
	}
}
