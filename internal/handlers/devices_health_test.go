package handlers

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

func TestQueryDevices_Health_Analyze(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		args         map[string]any
		setupMock    func(*UniversalMockClient)
		wantError    bool
		wantContains []string
	}{
		{
			name: "detect disabled devices",
			args: map[string]any{
				"mode":       "health",
				"action":     "analyze",
				"categories": []any{"disabled"},
				"format":     "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(_ context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{
						{ID: "device1", Name: "Disabled Device", DisabledBy: "user"},
						{ID: "device2", Name: "Enabled Device"},
					}, nil
				}
				m.GetEntityRegistryFn = func(_ context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{}, nil
				}
				m.GetConfigEntriesFn = func(_ context.Context, _ string) ([]homeassistant.ConfigEntryFull, error) {
					return []homeassistant.ConfigEntryFull{}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Device Health Report", "Disabled", "device1"},
		},
		{
			name: "detect orphaned config entries",
			args: map[string]any{
				"mode":       "health",
				"action":     "analyze",
				"categories": []any{"orphaned_config_entry"},
				"format":     "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(_ context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{
						{
							ID:            "device1",
							Name:          "Device with Orphaned Entry",
							ConfigEntries: []string{"config_entry_1", "config_entry_nonexistent"},
						},
					}, nil
				}
				m.GetEntityRegistryFn = func(_ context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{}, nil
				}
				m.GetConfigEntriesFn = func(_ context.Context, _ string) ([]homeassistant.ConfigEntryFull, error) {
					return []homeassistant.ConfigEntryFull{
						{EntryID: "config_entry_1"},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Device Health Report", "Orphaned Config Entries", "device1"},
		},
		{
			name: "detect config entry errors",
			args: map[string]any{
				"mode":       "health",
				"action":     "analyze",
				"categories": []any{"config_entry_error"},
				"format":     "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(_ context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{
						{
							ID:            "device1",
							Name:          "Device with Failed Entry",
							ConfigEntries: []string{"config_entry_1"},
						},
					}, nil
				}
				m.GetEntityRegistryFn = func(_ context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{}, nil
				}
				m.GetConfigEntriesFn = func(_ context.Context, _ string) ([]homeassistant.ConfigEntryFull, error) {
					return []homeassistant.ConfigEntryFull{
						{EntryID: "config_entry_1", State: "setup_retry"},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Device Health Report", "Config Entry Error", "device1", "setup_retry"},
		},
		{
			name: "detect devices with no entities",
			args: map[string]any{
				"mode":       "health",
				"action":     "analyze",
				"categories": []any{"no_entities"},
				"format":     "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(_ context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{
						{ID: "device1", Name: "Device Without Entities"},
						{ID: "device2", Name: "Device With Entities"},
					}, nil
				}
				m.GetEntityRegistryFn = func(_ context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{EntityID: "sensor.test", DeviceID: "device2"},
					}, nil
				}
				m.GetConfigEntriesFn = func(_ context.Context, _ string) ([]homeassistant.ConfigEntryFull, error) {
					return []homeassistant.ConfigEntryFull{}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Device Health Report", "No Entities", "device1"},
		},
		{
			name: "detect devices with no config entries",
			args: map[string]any{
				"mode":       "health",
				"action":     "analyze",
				"categories": []any{"no_config_entries"},
				"format":     "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(_ context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{
						{ID: "device1", Name: "Device Without Config", ConfigEntries: []string{}},
						{ID: "device2", Name: "Device With Config", ConfigEntries: []string{"entry1"}},
					}, nil
				}
				m.GetEntityRegistryFn = func(_ context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{}, nil
				}
				m.GetConfigEntriesFn = func(_ context.Context, _ string) ([]homeassistant.ConfigEntryFull, error) {
					return []homeassistant.ConfigEntryFull{
						{EntryID: "entry1"},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Device Health Report", "No Config Entries", "device1"},
		},
		{
			name: "multiple categories combined",
			args: map[string]any{
				"mode":       "health",
				"action":     "analyze",
				"categories": []any{"disabled", "no_entities"},
				"format":     "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(_ context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{
						{ID: "device1", Name: "Disabled Device", DisabledBy: "user"},
						{ID: "device2", Name: "Device Without Entities"},
						{ID: "device3", Name: "Healthy Device"},
					}, nil
				}
				m.GetEntityRegistryFn = func(_ context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{EntityID: "sensor.test", DeviceID: "device3"},
					}, nil
				}
				m.GetConfigEntriesFn = func(_ context.Context, _ string) ([]homeassistant.ConfigEntryFull, error) {
					return []homeassistant.ConfigEntryFull{}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Device Health Report", "Disabled", "device1", "No Entities", "device2"},
		},
		{
			name: "no issues detected",
			args: map[string]any{
				"mode":   "health",
				"action": "analyze",
				"format": "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(_ context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{
						{ID: "device1", Name: "Healthy Device", ConfigEntries: []string{"entry1"}},
					}, nil
				}
				m.GetEntityRegistryFn = func(_ context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{EntityID: "sensor.test", DeviceID: "device1"},
					}, nil
				}
				m.GetConfigEntriesFn = func(_ context.Context, _ string) ([]homeassistant.ConfigEntryFull, error) {
					return []homeassistant.ConfigEntryFull{
						{EntryID: "entry1", State: "loaded"},
					}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Device Health Report", "No issues detected"},
		},
		{
			name: "manufacturer filter",
			args: map[string]any{
				"mode":         "health",
				"action":       "analyze",
				"manufacturer": "ACME",
				"format":       "natural",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(_ context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{
						{ID: "device1", Name: "ACME Device", Manufacturer: "ACME", DisabledBy: "user"},
						{ID: "device2", Name: "Other Device", Manufacturer: "Other", DisabledBy: "user"},
					}, nil
				}
				m.GetEntityRegistryFn = func(_ context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{}, nil
				}
				m.GetConfigEntriesFn = func(_ context.Context, _ string) ([]homeassistant.ConfigEntryFull, error) {
					return []homeassistant.ConfigEntryFull{}, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Device Health Report", "ACME Device", "device1"},
		},
		{
			name: "JSON format output",
			args: map[string]any{
				"mode":       "health",
				"action":     "analyze",
				"categories": []any{"disabled"},
				"format":     "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(_ context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{
						{ID: "device1", Name: "Disabled Device", DisabledBy: "user"},
					}, nil
				}
				m.GetEntityRegistryFn = func(_ context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{}, nil
				}
				m.GetConfigEntriesFn = func(_ context.Context, _ string) ([]homeassistant.ConfigEntryFull, error) {
					return []homeassistant.ConfigEntryFull{}, nil
				}
			},
			wantError:    false,
			wantContains: []string{`"issues"`, `"statistics"`, `"category":"disabled"`, `"device_id":"device1"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mockClient := &UniversalMockClient{}
			if tt.setupMock != nil {
				tt.setupMock(mockClient)
			}

			h := NewDeviceQueryHandlers()
			result, err := h.handleQueryDevices(context.Background(), mockClient, tt.args)

			if tt.wantError && err == nil {
				t.Errorf("expected error but got none")
			}
			if !tt.wantError && err != nil {
				t.Errorf("unexpected error: %v", err)
			}

			if result != nil && len(result.Content) > 0 {
				content := result.Content[0].Text
				for _, want := range tt.wantContains {
					if !strings.Contains(content, want) {
						t.Errorf("output missing expected string %q\nGot: %s", want, content)
					}
				}
			}
		})
	}
}

func TestQueryDevicesHealth_RejectsNonStringManufacturer(t *testing.T) {
	t.Parallel()

	runFilterTypeCases(t, NewDeviceQueryHandlers().handleQueryDevices, []filterTypeCase{
		{
			name:      "health numeric manufacturer",
			args:      map[string]any{"mode": "health", "manufacturer": float64(1)},
			want:      "manufacturer must be a string, got float64",
			setupMock: mustNotCallHA,
		},
		{
			name: "health empty manufacturer means no filter",
			args: map[string]any{"mode": "health", "manufacturer": ""},
		},
		{
			name: "health empty array manufacturer means no filter",
			args: map[string]any{"mode": "health", "manufacturer": []any{}},
		},
	})
}

func TestQueryDevicesHealth_RejectsUnknownCategory(t *testing.T) {
	t.Parallel()

	// The server checks only the top-level type of "categories", not its elements
	// against the enum, so the handler must refuse an unknown category instead of
	// filtering on it and reporting a healthy installation.
	runFilterTypeCases(t, NewDeviceQueryHandlers().handleQueryDevices, []filterTypeCase{
		{
			name:      "unknown category",
			args:      map[string]any{"mode": "health", "categories": []any{"disabled", "bogus"}},
			want:      `invalid argument categories: unknown category "bogus" (valid: disabled, `,
			setupMock: mustNotCallHA,
		},
		{
			name:      "non-string category",
			args:      map[string]any{"mode": "health", "categories": []any{float64(1)}},
			want:      "invalid argument categories: element 0 is float64, not a string",
			setupMock: mustNotCallHA,
		},
		{
			name: "known categories",
			args: map[string]any{"mode": "health", "categories": []any{"all_unavailable", "diagnostic_only", "duplicate_name"}},
		},
	})
}

func TestQueryDevicesHealth_NamesByUserName(t *testing.T) {
	t.Parallel()

	mockClient := &UniversalMockClient{}
	mockClient.GetDeviceRegistryFn = func(_ context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
		return []homeassistant.DeviceRegistryEntry{
			{ID: "dev1", Name: "TS0201", NameByUser: "Kitchen Sensor", DisabledBy: "user"},
			{ID: "dev2", DisabledBy: "user"},
			{ID: "dev3", NameByUser: "Lamp (old)\nx", DisabledBy: "user"},
		}, nil
	}
	mockClient.GetEntityRegistryFn = func(_ context.Context) ([]homeassistant.EntityRegistryEntry, error) {
		return nil, nil
	}
	mockClient.GetConfigEntriesFn = func(_ context.Context, _ string) ([]homeassistant.ConfigEntryFull, error) {
		return nil, nil
	}

	h := NewDeviceQueryHandlers()
	args := func(format string) map[string]any {
		return map[string]any{
			"mode": "health", "action": "analyze",
			"categories": []any{"disabled"}, "format": format,
		}
	}

	t.Run("json uses name_by_user first", func(t *testing.T) {
		t.Parallel()
		result, err := h.handleQueryDevices(context.Background(), mockClient, args("json"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var report DeviceHealthReport
		if err := json.Unmarshal([]byte(result.Content[0].Text), &report); err != nil {
			t.Fatalf("invalid JSON: %v", err)
		}
		names := map[string]string{}
		for _, issue := range report.Issues {
			names[issue.DeviceID] = issue.Name
		}
		if names["dev1"] != "Kitchen Sensor" {
			t.Errorf("dev1 name = %q, want %q", names["dev1"], "Kitchen Sensor")
		}
	})

	t.Run("natural names every device on one line", func(t *testing.T) {
		t.Parallel()
		result, err := h.handleQueryDevices(context.Background(), mockClient, args("natural"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		out := result.Content[0].Text
		for _, want := range []string{
			"**Kitchen Sensor** (`dev1`)",
			"**Unnamed device** (`dev2`)",
			"**Lamp old x** (`dev3`)",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("output missing %q\nGot: %s", want, out)
			}
		}
		if strings.Contains(out, "TS0201") {
			t.Errorf("output must not contain the model name TS0201\nGot: %s", out)
		}
	})
}

// deviceHealthResult runs query_devices mode=health with args on m and fails the
// test on a Go error.
func deviceHealthResult(t *testing.T, h *DeviceQueryHandlers, m *UniversalMockClient, args map[string]any) *mcp.ToolsCallResult {
	t.Helper()
	full := map[string]any{"mode": "health"}
	maps.Copy(full, args)
	res, err := h.handleQueryDevices(context.Background(), m, full)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res == nil || len(res.Content) == 0 {
		t.Fatal("empty result")
	}
	return res
}

// deviceHealthJSON runs the health check with format=json and decodes block 1.
func deviceHealthJSON(t *testing.T, h *DeviceQueryHandlers, m *UniversalMockClient, args map[string]any) DeviceHealthReport {
	t.Helper()
	full := map[string]any{"format": "json"}
	maps.Copy(full, args)
	res := deviceHealthResult(t, h, m, full)
	var report DeviceHealthReport
	if err := json.Unmarshal([]byte(res.Content[0].Text), &report); err != nil {
		t.Fatalf("block 1 is not JSON: %v\n%s", err, res.Content[0].Text)
	}
	return report
}

// issuesOf returns the report's issues of one category, keyed by device ID.
func issuesOf(report DeviceHealthReport, category string) map[string]DeviceHealthIssue {
	out := map[string]DeviceHealthIssue{}
	for _, issue := range report.Issues {
		if issue.Category == category {
			out[issue.DeviceID] = issue
		}
	}
	return out
}

func TestFindDuplicateNames(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		devices []homeassistant.DeviceRegistryEntry
		want    map[string][]string
	}{
		{
			name: "case and whitespace folded",
			devices: []homeassistant.DeviceRegistryEntry{
				{ID: "d1", Name: "Motion"},
				{ID: "d2", Name: " motion "},
			},
			want: map[string][]string{"d1": {"d2"}, "d2": {"d1"}},
		},
		{
			name: "name_by_user wins over name",
			devices: []homeassistant.DeviceRegistryEntry{
				{ID: "d1", Name: "Motion", NameByUser: "Hall"},
				{ID: "d2", Name: "Motion"},
			},
		},
		{
			name: "unnamed devices are not grouped",
			devices: []homeassistant.DeviceRegistryEntry{
				{ID: "d1"},
				{ID: "d2", Name: "  "},
			},
		},
		{
			name: "disabled twin is grouped",
			devices: []homeassistant.DeviceRegistryEntry{
				{ID: "d1", Name: "Motion"},
				{ID: "d2", Name: "Motion", DisabledBy: "user"},
			},
			want: map[string][]string{"d1": {"d2"}, "d2": {"d1"}},
		},
		{
			name: "three members list the other two sorted",
			devices: []homeassistant.DeviceRegistryEntry{
				{ID: "c", Name: "Lamp"},
				{ID: "a", Name: "Lamp"},
				{ID: "b", Name: "LAMP"},
				{ID: "x", Name: "Other"},
			},
			want: map[string][]string{"a": {"b", "c"}, "b": {"a", "c"}, "c": {"a", "b"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := findDuplicateNames(tt.devices)
			if len(got) == 0 && len(tt.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("findDuplicateNames() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestFormatIDList(t *testing.T) {
	t.Parallel()

	if got := formatIDList([]string{"a", "b"}); got != "a, b" {
		t.Errorf("two IDs = %q, want %q", got, "a, b")
	}
	got := formatIDList([]string{"a", "b", "c", "d", "e", "f", "g", "h"})
	if want := "a, b, c, d, e and 3 more"; got != want {
		t.Errorf("eight IDs = %q, want %q", got, want)
	}
}

func duplicateNameMock() *UniversalMockClient {
	m := &UniversalMockClient{}
	m.GetDeviceRegistryFn = func(context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
		return []homeassistant.DeviceRegistryEntry{
			{ID: "dev1", Name: "Motion", Manufacturer: "Xiaomi", Model: "RTCGQ11LM", ConfigEntries: []string{"ce_z2m"}},
			{ID: "dev2", Name: "motion", Manufacturer: "Aqara"},
			{ID: "dev3", Name: "Lamp"},
		}, nil
	}
	m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) { return nil, nil }
	m.GetConfigEntriesFn = func(context.Context, string) ([]homeassistant.ConfigEntryFull, error) {
		return []homeassistant.ConfigEntryFull{{EntryID: "ce_z2m", Domain: "mqtt", State: "loaded"}}, nil
	}
	return m
}

func TestDeviceHealth_DuplicateName(t *testing.T) {
	t.Parallel()
	h := NewDeviceQueryHandlers()

	t.Run("json", func(t *testing.T) {
		t.Parallel()
		report := deviceHealthJSON(t, h, duplicateNameMock(), nil)
		dups := issuesOf(report, deviceCategoryDuplicateName)
		if !reflect.DeepEqual(dups["dev1"].Duplicates, []string{"dev2"}) {
			t.Errorf("dev1 duplicates = %v, want [dev2]", dups["dev1"].Duplicates)
		}
		if !reflect.DeepEqual(dups["dev2"].Duplicates, []string{"dev1"}) {
			t.Errorf("dev2 duplicates = %v, want [dev1]", dups["dev2"].Duplicates)
		}
		if _, ok := dups["dev3"]; ok {
			t.Error("dev3 must not be a duplicate")
		}
		if got := report.Statistics.ByCategory[deviceCategoryDuplicateName]; got != 2 {
			t.Errorf("by_category.duplicate_name = %d, want 2", got)
		}
	})

	t.Run("natural", func(t *testing.T) {
		t.Parallel()
		out := deviceHealthResult(t, h, duplicateNameMock(), map[string]any{"format": "natural"}).Content[0].Text
		if !strings.Contains(out, "### Duplicate Names (2)") {
			t.Errorf("missing section\n%s", out)
		}
		var dev2Line string
		for line := range strings.SplitSeq(out, "\n") {
			if strings.Contains(line, "(`dev2`)") && strings.Contains(line, "same name as") {
				dev2Line = line
			}
		}
		if !strings.Contains(dev2Line, "same name as dev1 (Xiaomi RTCGQ11LM, mqtt)") {
			t.Errorf("dev2 line = %q\n%s", dev2Line, out)
		}
		if strings.Index(out, "### Duplicate Names") < strings.Index(out, "### No Config Entries") {
			t.Errorf("Duplicate Names must follow No Config Entries\n%s", out)
		}
	})

	t.Run("twin outside manufacturer filter", func(t *testing.T) {
		t.Parallel()
		report := deviceHealthJSON(t, h, duplicateNameMock(), map[string]any{"manufacturer": "Aqara"})
		dups := issuesOf(report, deviceCategoryDuplicateName)
		if len(dups) != 1 || !reflect.DeepEqual(dups["dev2"].Duplicates, []string{"dev1"}) {
			t.Errorf("duplicate issues = %+v, want only dev2 with [dev1]", dups)
		}
	})

	t.Run("category filter", func(t *testing.T) {
		t.Parallel()
		report := deviceHealthJSON(t, h, duplicateNameMock(), map[string]any{"categories": []any{"disabled"}})
		if dups := issuesOf(report, deviceCategoryDuplicateName); len(dups) != 0 {
			t.Errorf("duplicate_name issues with categories=[disabled]: %+v", dups)
		}
	})
}

func TestDetectDiagnosticOnly(t *testing.T) {
	t.Parallel()

	own := func(id, category string) homeassistant.EntityRegistryEntry {
		return homeassistant.EntityRegistryEntry{EntityID: id, DeviceID: "dev1", ConfigEntryID: "ce1", EntityCategory: category}
	}
	device := homeassistant.DeviceRegistryEntry{ID: "dev1", Name: "Sensor", ConfigEntries: []string{"ce1"}}

	tests := []struct {
		name        string
		device      homeassistant.DeviceRegistryEntry
		entities    []homeassistant.EntityRegistryEntry
		wantFlagged bool
		wantIDs     []string
	}{
		{
			name:        "only own diagnostic",
			device:      device,
			entities:    []homeassistant.EntityRegistryEntry{own("sensor.x_linkquality", "diagnostic")},
			wantFlagged: true,
			wantIDs:     []string{"sensor.x_linkquality"},
		},
		{
			name:   "foreign non-diagnostic is ignored",
			device: device,
			entities: []homeassistant.EntityRegistryEntry{
				own("sensor.x_linkquality", "diagnostic"),
				{EntityID: "sensor.x_battery_plus", DeviceID: "dev1", ConfigEntryID: "ce_bn"},
			},
			wantFlagged: true,
			wantIDs:     []string{"sensor.x_linkquality"},
		},
		{
			name:   "own disabled functional entity",
			device: device,
			entities: []homeassistant.EntityRegistryEntry{
				own("sensor.x_linkquality", "diagnostic"),
				{EntityID: "sensor.x_temperature", DeviceID: "dev1", ConfigEntryID: "ce1", DisabledBy: "user"},
			},
		},
		{
			name:     "own config entity",
			device:   device,
			entities: []homeassistant.EntityRegistryEntry{own("sensor.x_linkquality", "diagnostic"), own("select.x_mode", "config")},
		},
		{
			name:     "only foreign entities",
			device:   device,
			entities: []homeassistant.EntityRegistryEntry{{EntityID: "sensor.x_bn", DeviceID: "dev1", ConfigEntryID: "ce_bn", EntityCategory: "diagnostic"}},
		},
		{
			name:     "device without config entries",
			device:   homeassistant.DeviceRegistryEntry{ID: "dev1", Name: "Sensor"},
			entities: []homeassistant.EntityRegistryEntry{own("sensor.x_linkquality", "diagnostic")},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			in := &deviceHealthInput{entitiesByDevice: map[string][]homeassistant.EntityRegistryEntry{"dev1": tt.entities}}
			issues := detectDiagnosticOnly(tt.device, in, nil)
			if !tt.wantFlagged {
				if len(issues) != 0 {
					t.Errorf("unexpected issue: %+v", issues)
				}
				return
			}
			if len(issues) != 1 {
				t.Fatalf("issues = %+v, want one", issues)
			}
			if !reflect.DeepEqual(issues[0].Entities, tt.wantIDs) {
				t.Errorf("Entities = %v, want %v", issues[0].Entities, tt.wantIDs)
			}
			if want := "only diagnostic entities left: " + strings.Join(tt.wantIDs, ", "); issues[0].Details != want {
				t.Errorf("Details = %q, want %q", issues[0].Details, want)
			}
		})
	}
}

func TestDeviceHealth_DiagnosticOnly(t *testing.T) {
	t.Parallel()

	m := duplicateNameMock()
	m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
		return []homeassistant.EntityRegistryEntry{
			{EntityID: "sensor.motion_linkquality", DeviceID: "dev1", ConfigEntryID: "ce_z2m", EntityCategory: "diagnostic"},
		}, nil
	}
	h := NewDeviceQueryHandlers()

	t.Run("json", func(t *testing.T) {
		t.Parallel()
		report := deviceHealthJSON(t, h, m, nil)
		issue, ok := issuesOf(report, deviceCategoryDiagnosticOnly)["dev1"]
		if !ok || !reflect.DeepEqual(issue.Entities, []string{"sensor.motion_linkquality"}) {
			t.Errorf("diagnostic_only issue for dev1 = %+v (found %v)", issue, ok)
		}
	})

	t.Run("natural", func(t *testing.T) {
		t.Parallel()
		out := deviceHealthResult(t, h, m, map[string]any{"format": "natural"}).Content[0].Text
		diag := strings.Index(out, "### Diagnostic-Only Devices (1)")
		dup := strings.Index(out, "### Duplicate Names")
		if diag < 0 || dup < 0 || diag > dup {
			t.Errorf("want Diagnostic-Only Devices (1) before Duplicate Names\n%s", out)
		}
	})
}

func TestQueryDevicesSchema_Categories(t *testing.T) {
	t.Parallel()

	items := buildQueryDevicesSchema().Properties["categories"].Items
	if items == nil {
		t.Fatal("categories has no items schema")
	}
	want := []string{
		"disabled", "orphaned_config_entry", "config_entry_error", "no_entities", "no_config_entries",
		"all_unavailable", "diagnostic_only", "duplicate_name",
	}
	if !reflect.DeepEqual(items.Enum, want) {
		t.Errorf("categories enum = %v, want %v", items.Enum, want)
	}
	desc := buildQueryDevicesSchema().Properties["categories"].Description
	for _, c := range want {
		if !strings.Contains(desc, c) {
			t.Errorf("categories description does not name %q: %q", c, desc)
		}
	}
}
