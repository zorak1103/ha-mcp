package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

func TestEntityIDOccursIn(t *testing.T) {
	t.Parallel()

	tests := []struct {
		s    string
		want bool
	}{
		{"sensor.foo", true},
		{"states('sensor.foo')", true},
		{"{{ states.sensor.foo.state }}", true},
		{"sensor.foo_2", false},
		{"xsensor.foo", false},
		{"sensor.foo_2, sensor.foo", true},
		{"binary_sensor.foo", false},
	}
	for _, tt := range tests {
		if got := entityIDOccursIn(tt.s, "sensor.foo"); got != tt.want {
			t.Errorf("entityIDOccursIn(%q, sensor.foo) = %v, want %v", tt.s, got, tt.want)
		}
	}
}

func TestForEachSearchedString(t *testing.T) {
	t.Parallel()

	node := map[string]any{
		"a": "x",
		"b": []any{"y", map[string]any{"c": "z"}, 3.0, true, nil},
		"k": "w",
		// scene.apply names its entities as map keys; other keys are structure.
		"entities": map[string]any{"light.example": "on", "light.other": map[string]any{"state": "off"}},
	}
	var got []string
	forEachSearchedString(node, func(s string) { got = append(got, s) })
	slices.Sort(got)
	if want := []string{"light.example", "light.other", "off", "on", "w", "x", "y", "z"}; !reflect.DeepEqual(got, want) {
		t.Errorf("strings = %v, want %v", got, want)
	}
}

// Device IDs as HA makes them (32 hex characters): matched as substrings.
const (
	refDev1 = "1f0e2d3c4b5a69788796a5b4c3d2e1f0"
	refDev2 = "2a2b2c2d2e2f30313233343536373839"
)

// referenceMock serves automations a (off, device trigger on refDev1) and c (uses
// sensor.dev2_temp_2), and scripts b (template on sensor.dev2_temp) and d (uses
// refDev1's disabled switch).
func referenceMock() *UniversalMockClient {
	m := &UniversalMockClient{}
	m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
		return []homeassistant.Automation{
			{EntityID: "automation.a", State: "off"},
			{EntityID: "automation.c", State: "on"},
		}, nil
	}
	m.GetAutomationFn = func(_ context.Context, id string) (*homeassistant.Automation, error) {
		switch id {
		case "a":
			return &homeassistant.Automation{EntityID: "automation.a", Config: &homeassistant.AutomationConfig{
				Triggers: []any{map[string]any{"trigger": "device", "device_id": refDev1, "type": "turned_on"}},
			}}, nil
		case "c":
			return &homeassistant.Automation{EntityID: "automation.c", Config: &homeassistant.AutomationConfig{
				Actions: []any{map[string]any{"action": "light.turn_on", "target": map[string]any{"entity_id": "sensor.dev2_temp_2"}}},
			}}, nil
		}
		return nil, errors.New("unknown automation " + id)
	}
	m.ListScriptsFn = func(context.Context) ([]homeassistant.Entity, error) {
		return []homeassistant.Entity{{EntityID: "script.b", State: "off"}, {EntityID: "script.d", State: "off"}}, nil
	}
	m.GetScriptConfigFn = func(_ context.Context, entityID string) (*homeassistant.ScriptConfig, error) {
		switch entityID {
		case "script.b":
			return &homeassistant.ScriptConfig{Sequence: []any{map[string]any{"wait_template": "{{ states('sensor.dev2_temp') | float > 3 }}"}}}, nil
		case "script.d":
			return &homeassistant.ScriptConfig{Sequence: []any{map[string]any{"action": "switch.turn_off", "entity_id": []any{"switch.dev1_disabled"}}}}, nil
		}
		return nil, errors.New("unknown script " + entityID)
	}
	return m
}

func TestScanDeviceReferences(t *testing.T) {
	t.Parallel()

	candidates := map[string][]string{
		refDev1: {"sensor.dev1_x", "switch.dev1_disabled"},
		refDev2: {"sensor.dev2_temp"},
	}
	refs, unchecked, err := NewDeviceQueryHandlers().scanDeviceReferences(context.Background(), referenceMock(), candidates)
	if err != nil || len(unchecked) != 0 {
		t.Fatalf("unchecked = %v, err = %v; want none", unchecked, err)
	}
	want := map[string][]DeviceReference{
		refDev1: {{Type: "automation", ID: "automation.a", State: "off"}, {Type: "script", ID: "script.d"}},
		refDev2: {{Type: "script", ID: "script.b"}},
	}
	if !reflect.DeepEqual(refs, want) {
		t.Errorf("refs = %+v\nwant %+v", refs, want)
	}
}

// TestScanDeviceReferences_AllConfigSections checks every place of a config that can name
// a device or its entities. The configs are decoded from JSON, as HA sends them, because
// trigger_variables and use_blueprint exist only in the source.
func TestScanDeviceReferences_AllConfigSections(t *testing.T) {
	t.Parallel()

	const (
		automation = "automation"
		script     = "script"
	)
	tests := []struct {
		name   string
		kind   string
		config string
		want   bool
	}{
		{"automation trigger", automation, `{"triggers": [{"trigger": "state", "entity_id": "light.dev1"}]}`, true},
		{"automation condition", automation, `{"conditions": [{"condition": "state", "entity_id": "light.dev1"}]}`, true},
		{"automation action map key", automation, `{"actions": [{"action": "scene.apply", "data": {"entities": {"light.dev1": "on"}}}]}`, true},
		{"automation variables", automation, `{"variables": {"lamp": "light.dev1"}}`, true},
		{"automation trigger_variables", automation, `{"trigger_variables": {"lamp": "light.dev1"}}`, true},
		{"automation blueprint input", automation, `{"use_blueprint": {"path": "x.yaml", "input": {"dev": "` + refDev1 + `"}}}`, true},
		{"automation other entity as map key", automation, `{"actions": [{"action": "scene.apply", "data": {"entities": {"light.dev1_2": "on"}}}]}`, false},
		{"automation description", automation, `{"description": "was light.dev1"}`, false},
		{"script sequence map key", script, `{"sequence": [{"action": "scene.apply", "data": {"entities": {"light.dev1": {"state": "on"}}}}]}`, true},
		{"script variables", script, `{"variables": {"lamp": "light.dev1"}}`, true},
		{"script fields", script, `{"fields": {"lamp": {"default": "light.dev1"}}}`, true},
		{"script blueprint input", script, `{"use_blueprint": {"path": "x.yaml", "input": {"lamp": "light.dev1"}}}`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := &UniversalMockClient{}
			m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) { return nil, nil }
			m.ListScriptsFn = func(context.Context) ([]homeassistant.Entity, error) { return nil, nil }
			ref := DeviceReference{Type: tt.kind, ID: tt.kind + ".x"}
			if tt.kind == automation {
				ref.State = "on"
				var cfg homeassistant.AutomationConfig
				if err := json.Unmarshal([]byte(tt.config), &cfg); err != nil {
					t.Fatal(err)
				}
				a := homeassistant.Automation{EntityID: ref.ID, State: ref.State}
				m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{a}, nil
				}
				m.GetAutomationFn = func(context.Context, string) (*homeassistant.Automation, error) {
					return &homeassistant.Automation{EntityID: ref.ID, Config: &cfg}, nil
				}
			} else {
				var cfg homeassistant.ScriptConfig
				if err := json.Unmarshal([]byte(tt.config), &cfg); err != nil {
					t.Fatal(err)
				}
				m.ListScriptsFn = func(context.Context) ([]homeassistant.Entity, error) {
					return []homeassistant.Entity{{EntityID: ref.ID}}, nil
				}
				m.GetScriptConfigFn = func(context.Context, string) (*homeassistant.ScriptConfig, error) { return &cfg, nil }
			}

			refs, unchecked, err := NewDeviceQueryHandlers().scanDeviceReferences(context.Background(), m, map[string][]string{refDev1: {"light.dev1"}})
			if err != nil || len(unchecked) != 0 {
				t.Fatalf("unchecked = %v, err = %v; want none", unchecked, err)
			}
			want := map[string][]DeviceReference{}
			if tt.want {
				want[refDev1] = []DeviceReference{ref}
			}
			if !reflect.DeepEqual(refs, want) {
				t.Errorf("refs = %+v, want %+v", refs, want)
			}
		})
	}
}

// deadDeviceRefMock is allUnavailableMock (dev_dead with sensor.a, sensor.b down)
// plus automation.a using sensor.a and script.b using dev_dead's device ID.
func deadDeviceRefMock() *UniversalMockClient {
	m := allUnavailableMock()
	m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
		return []homeassistant.Automation{{EntityID: "automation.a", State: "off"}, {EntityID: "automation.z", State: "on"}}, nil
	}
	m.GetAutomationFn = func(_ context.Context, id string) (*homeassistant.Automation, error) {
		if id == "z" {
			return &homeassistant.Automation{EntityID: "automation.z", Config: &homeassistant.AutomationConfig{}}, nil
		}
		return &homeassistant.Automation{EntityID: "automation.a", Config: &homeassistant.AutomationConfig{
			Conditions: []any{map[string]any{"condition": "state", "entity_id": "sensor.a", "state": "on"}},
		}}, nil
	}
	m.ListScriptsFn = func(context.Context) ([]homeassistant.Entity, error) {
		return []homeassistant.Entity{{EntityID: "script.b"}}, nil
	}
	m.GetScriptConfigFn = func(context.Context, string) (*homeassistant.ScriptConfig, error) {
		return &homeassistant.ScriptConfig{Sequence: []any{map[string]any{"wait_template": "{{ device_entities('dev_dead') | count > 0 }}"}}}, nil
	}
	return m
}

func TestDeviceHealth_ReferenceScanPartialFailure(t *testing.T) {
	t.Parallel()

	t.Run("script listing fails", func(t *testing.T) {
		t.Parallel()
		m := deadDeviceRefMock()
		m.ListScriptsFn = func(context.Context) ([]homeassistant.Entity, error) { return nil, errors.New("ws timeout") }
		res := deviceHealthResult(t, healthHandlerAt(healthNow), m, map[string]any{"format": "json"})
		if res.IsError {
			t.Fatalf("scan failure turned the report into an error: %s", res.Content[0].Text)
		}
		var report DeviceHealthReport
		if err := json.Unmarshal([]byte(res.Content[0].Text), &report); err != nil {
			t.Fatalf("block 1 is not JSON: %v", err)
		}
		issue := issuesOf(report, deviceCategoryAllUnavailable)["dev_dead"]
		if want := []DeviceReference{{Type: "automation", ID: "automation.a", State: "off"}}; !reflect.DeepEqual(issue.ReferencedBy, want) {
			t.Errorf("ReferencedBy = %+v, want %+v", issue.ReferencedBy, want)
		}
		if !reflect.DeepEqual(report.UncheckedReferenceSources, []string{"script"}) {
			t.Errorf("unchecked_reference_sources = %v, want [script]", report.UncheckedReferenceSources)
		}
		last := res.Content[len(res.Content)-1].Text
		if !strings.HasPrefix(last, "WARNING: in-use check incomplete (script):") || !strings.HasSuffix(last, "; referenced_by may be missing entries") {
			t.Errorf("last block = %q", last)
		}
	})

	t.Run("one automation config fails", func(t *testing.T) {
		t.Parallel()
		m := deadDeviceRefMock()
		inner := m.GetAutomationFn
		m.GetAutomationFn = func(ctx context.Context, id string) (*homeassistant.Automation, error) {
			if id == "z" {
				return nil, errors.New("not found")
			}
			return inner(ctx, id)
		}
		report := deviceHealthJSON(t, healthHandlerAt(healthNow), m, nil)
		if !reflect.DeepEqual(report.UncheckedReferenceSources, []string{"automation"}) {
			t.Errorf("unchecked_reference_sources = %v, want [automation]", report.UncheckedReferenceSources)
		}
		if refs := issuesOf(report, deviceCategoryAllUnavailable)["dev_dead"].ReferencedBy; len(refs) != 2 {
			t.Errorf("ReferencedBy = %+v, want automation.a and script.b", refs)
		}
	})
}

func TestDeviceHealth_NoScanWithoutDeadDevices(t *testing.T) {
	t.Parallel()

	failOnLoad := func(t *testing.T, m *UniversalMockClient) {
		t.Helper()
		m.ListAutomationsFn = func(context.Context) ([]homeassistant.Automation, error) {
			t.Error("automations must not be loaded")
			return nil, nil
		}
		m.ListScriptsFn = func(context.Context) ([]homeassistant.Entity, error) {
			t.Error("scripts must not be loaded")
			return nil, nil
		}
	}

	tests := []struct {
		name string
		mock func() *UniversalMockClient
		args map[string]any
	}{
		{
			name: "no dead device",
			mock: func() *UniversalMockClient {
				m := allUnavailableMock()
				m.GetStatesFn = func(context.Context) ([]homeassistant.Entity, error) {
					return []homeassistant.Entity{{EntityID: "sensor.a", State: "on"}, {EntityID: "sensor.b", State: "unknown"}}, nil
				}
				return m
			},
		},
		{
			name: "category filter excludes all_unavailable",
			mock: allUnavailableMock,
			args: map[string]any{"categories": []any{"duplicate_name"}},
		},
		{
			name: "all dead devices are in an outage",
			mock: outageMock,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := tt.mock()
			failOnLoad(t, m)
			deviceHealthJSON(t, healthHandlerAt(healthNow), m, tt.args)
		})
	}
}

func TestDeviceHealth_UsedByDetails(t *testing.T) {
	t.Parallel()

	out := deviceHealthResult(t, healthHandlerAt(healthNow), deadDeviceRefMock(), map[string]any{"format": "natural"}).Content[0].Text
	for line := range strings.SplitSeq(out, "\n") {
		if strings.Contains(line, "(`dev_dead`)") && strings.Contains(line, "unavailable or unknown") {
			if !strings.HasSuffix(line, "; used by: automation.a (off), script.b") {
				t.Errorf("dead device line = %q", line)
			}
			return
		}
	}
	t.Errorf("no all_unavailable line for dev_dead\n%s", out)
}
