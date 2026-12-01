package formatter

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/jsonorder"
)

// TestFormatActionTarget pins the natural rendering of a service action's full
// target (#404): every entity_id, device_id, area_id, floor_id and label_id is
// listed (no "+N more" collapse), a templated target is kept verbatim on one
// line, and a device action renders its device_id.
func TestFormatActionTarget(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		action map[string]any
		want   string
	}{
		{
			name: "target entity_id list lists every id",
			action: map[string]any{
				"action": "light.turn_on",
				"target": map[string]any{"entity_id": []any{"light.a", "light.b", "light.c"}},
			},
			want: "light.turn_on: light.a, light.b, light.c",
		},
		{
			name: "target device_id only",
			action: map[string]any{
				"action": "light.turn_on",
				"target": map[string]any{"device_id": "abc123"},
			},
			want: "light.turn_on: device_id: abc123",
		},
		{
			name: "target entity_id and area_id list",
			action: map[string]any{
				"action": "light.turn_on",
				"target": map[string]any{
					"entity_id": "light.a",
					"area_id":   []any{"kitchen", "office"},
				},
			},
			want: "light.turn_on: light.a; area_id: kitchen, office",
		},
		{
			name: "all five target keys in fixed order",
			action: map[string]any{
				"action": "light.turn_on",
				"target": map[string]any{
					"label_id":  "l1",
					"floor_id":  "f1",
					"area_id":   "a1",
					"device_id": "d1",
					"entity_id": "e1",
				},
			},
			want: "light.turn_on: e1; device_id: d1; area_id: a1; floor_id: f1; label_id: l1",
		},
		{
			name: "legacy service with top-level entity_id list",
			action: map[string]any{
				"service":   "light.turn_on",
				"entity_id": []any{"light.a", "light.b"},
			},
			want: "light.turn_on: light.a, light.b",
		},
		{
			name: "data target stays in the data parentheses too",
			action: map[string]any{
				"action": "light.turn_on",
				"data":   map[string]any{"area_id": "kitchen"},
			},
			want: "light.turn_on: area_id: kitchen (area_id: kitchen)",
		},
		{
			name: "templated string target verbatim",
			action: map[string]any{
				"action": "light.turn_on",
				"target": "{{ targets }}",
			},
			want: "light.turn_on: {{ targets }}",
		},
		{
			name: "empty entity_id list renders no target",
			action: map[string]any{
				"action": "light.turn_on",
				"target": map[string]any{"entity_id": []any{}},
			},
			want: "light.turn_on",
		},
		{
			name: "newline in a target value is sanitized to one line",
			action: map[string]any{
				"action": "light.turn_on",
				"target": map[string]any{"entity_id": "{{ x\n | list }}"},
			},
			want: "light.turn_on: {{ x | list }}",
		},
		{
			name: "device action renders its device_id",
			action: map[string]any{
				"device_id": "abc123",
				"domain":    "light",
				"type":      "turn_on",
				"entity_id": "light.x",
			},
			want: "device action (domain: light, type: turn_on, device_id: abc123, entity_id: light.x)",
		},
		{
			name: "inline device condition step renders as a condition",
			action: map[string]any{
				"condition": "device",
				"device_id": "abc123",
				"domain":    "light",
				"type":      "is_on",
				"entity_id": "light.x",
			},
			want: "condition: device condition (domain: light, type: is_on, device_id: abc123, entity_id: light.x)",
		},
	}

	f := NewNaturalAutomationFormatter()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := f.formatAction(tt.action); got != tt.want {
				t.Errorf("formatAction() = %q, want %q", got, tt.want)
			}
		})
	}

	t.Run("fifty entity ids are all listed", func(t *testing.T) {
		t.Parallel()

		ids := make([]any, 0, 50)
		for i := range 50 {
			ids = append(ids, fmt.Sprintf("light.l%02d", i))
		}
		got := f.formatAction(map[string]any{
			"action": "light.turn_on",
			"target": map[string]any{"entity_id": ids},
		})
		if !strings.Contains(got, "light.l49") {
			t.Errorf("formatAction() = %q, want it to contain %q", got, "light.l49")
		}
		if strings.Contains(got, "more") {
			t.Errorf("formatAction() = %q, must not collapse targets into \"more\"", got)
		}
	})
}

// TestFormatDeviceAction pins which maps are device actions (#404): a device_id
// alone is not enough when the map is a service call or an inline condition step.
func TestFormatDeviceAction(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		m      map[string]any
		want   string
		wantOK bool
	}{
		{
			name:   "device action",
			m:      map[string]any{"device_id": "d1", "domain": "light", "type": "turn_off"},
			want:   "device action (domain: light, type: turn_off, device_id: d1)",
			wantOK: true,
		},
		{
			name: "action set is a service call",
			m:    map[string]any{"device_id": "d1", "action": "light.turn_on"},
		},
		{
			name: "service set is a service call",
			m:    map[string]any{"device_id": "d1", "service": "light.turn_on"},
		},
		{
			name: "condition set is an inline condition",
			m:    map[string]any{"condition": "device", "device_id": "d1", "domain": "light", "type": "is_on"},
		},
		{
			name:   "subtype is rendered",
			m:      map[string]any{"device_id": "d1", "domain": "zha", "type": "press", "subtype": "b1"},
			want:   "device action (domain: zha, type: press, subtype: b1, device_id: d1)",
			wantOK: true,
		},
		{
			name: "empty device_id",
			m:    map[string]any{"device_id": "", "domain": "light", "type": "turn_on"},
		},
		{
			name: "non-string device_id",
			m:    map[string]any{"device_id": 42, "domain": "light", "type": "turn_on"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := formatDeviceAction(tt.m)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("formatDeviceAction() = (%q, %v), want (%q, %v)", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

// TestFormatConditionStep pins condition steps in an action list or script sequence
// (#432): "condition: " plus the shared condition rendering, one line; a map without a
// non-empty condition string is no condition step.
func TestFormatConditionStep(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		m      map[string]any
		want   string
		wantOK bool
	}{
		{
			name:   "state step",
			m:      map[string]any{"condition": "state", "entity_id": "light.a", "state": "on"},
			want:   "condition: state: light.a = on",
			wantOK: true,
		},
		{
			name:   "shorthand template",
			m:      map[string]any{"condition": "{{ is_state('x',\n 'on') }}"},
			want:   "condition: {{ is_state('x', 'on') }}",
			wantOK: true,
		},
		{
			name: "no condition key",
			m:    map[string]any{"delay": "00:01:00"},
		},
		{
			name: "empty condition",
			m:    map[string]any{"condition": ""},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := formatConditionStep(tt.m)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("formatConditionStep() = (%q, %v), want (%q, %v)", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

// TestFormatDeviceConfig pins the one device renderer shared by device triggers,
// conditions and actions (#432): fixed key order domain, type, subtype, device_id,
// entity_id; absent keys skipped; values flattened to one line; the bare kind when
// none of the keys has a value.
func TestFormatDeviceConfig(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		kind string
		m    map[string]any
		want string
	}{
		{
			name: "full trigger",
			kind: "device trigger",
			m: map[string]any{
				"trigger": "device", "domain": "zha", "type": "remote_button_short_press",
				"subtype": "button_1", "device_id": "d1", "entity_id": "e1",
			},
			want: "device trigger (domain: zha, type: remote_button_short_press, subtype: button_1, device_id: d1, entity_id: e1)",
		},
		{
			name: "no keys",
			kind: "device trigger",
			m:    map[string]any{"trigger": "device"},
			want: "device trigger",
		},
		{
			name: "list and line break",
			kind: "device condition",
			m:    map[string]any{"type": "a\nb", "entity_id": []any{"e1", "e2"}},
			want: "device condition (type: a b, entity_id: e1, e2)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := formatDeviceConfig(tt.kind, tt.m); got != tt.want {
				t.Errorf("formatDeviceConfig(%q) = %q, want %q", tt.kind, got, tt.want)
			}
		})
	}
}

// TestOneLine pins the line flattening every natural config section shares (P9
// amended): a line break and the spaces/tabs around it become one space,
// whitespace-only lines drop, the value's own outer whitespace stays.
func TestOneLine(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		s    string
		want string
	}{
		{name: "no line break unchanged", s: "  {{ x  | list }} ", want: "  {{ x  | list }} "},
		{name: "indented continuation", s: "{{ x\n | list }}", want: "{{ x | list }}"},
		{name: "crlf and tabs", s: "a \t\r\n\tb", want: "a b"},
		{name: "lone carriage return", s: "a\rb", want: "a b"},
		{name: "whitespace-only line dropped", s: "a\n   \nb", want: "a b"},
		{name: "outer whitespace kept", s: " a\nb ", want: " a b "},
		{name: "only line breaks", s: "\n\n", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := oneLine(tt.s)
			if got != tt.want {
				t.Errorf("oneLine(%q) = %q, want %q", tt.s, got, tt.want)
			}
			if strings.ContainsAny(got, "\r\n") {
				t.Errorf("oneLine(%q) = %q, must not contain line breaks", tt.s, got)
			}
		})
	}
}

// TestFormatConfigValue pins the exact value rendering of the natural key/value
// sections (#404, P8, C5): values an LLM copies into a patch stay exact - no HTML
// escaping, no 1e+06, no line breaks (oneLine), and strings that read as a JSON
// number, bool or null are quoted so they cannot pass for one.
func TestFormatConfigValue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		v     any
		order *jsonorder.Order
		want  string
	}{
		{name: "nil", v: nil, want: "null"},
		{name: "empty string", v: "", want: `""`},
		{name: "newline flattened", v: "a\nb", want: "a b"},
		{name: "number-like string quoted", v: "120", want: `"120"`},
		{name: "bool-like string quoted", v: "true", want: `"true"`},
		{name: "null-like string quoted", v: "null", want: `"null"`},
		{name: "template verbatim", v: "{{ a > 1 and b < 2 }}", want: "{{ a > 1 and b < 2 }}"},
		{name: "JSON object string quoted", v: `{"a":1}`, want: `"{\"a\":1}"`},
		{name: "JSON list string quoted", v: `["a"]`, want: `"[\"a\"]"`},
		{name: "JSON quoted string quoted again", v: `"1"`, want: `"\"1\""`},
		{name: "braces that are no JSON verbatim", v: "{a}", want: "{a}"},
		{name: "json.Number literal", v: json.Number("21.50"), want: "21.50"},
		{name: "large float64 not exponent", v: float64(1000000), want: "1000000"},
		{name: "integral float64", v: float64(120), want: "120"},
		{name: "fractional float64", v: 21.5, want: "21.5"},
		{name: "bool", v: true, want: "true"},
		{name: "string list", v: []any{"a", "b"}, want: `["a","b"]`},
		{name: "map not HTML escaped", v: map[string]any{"cond": "a < b & c"}, want: `{"cond":"a < b & c"}`},
		{
			name:  "map in recorded order",
			v:     map[string]any{"b": float64(1), "a": float64(2)},
			order: &jsonorder.Order{Keys: []string{"b", "a"}},
			want:  `{"b":1,"a":2}`,
		},
		{name: "map nil order sorted", v: map[string]any{"b": float64(1), "a": float64(2)}, want: `{"a":2,"b":1}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := formatConfigValue(tt.v, tt.order); got != tt.want {
				t.Errorf("formatConfigValue(%#v) = %q, want %q", tt.v, got, tt.want)
			}
		})
	}
}

// TestReadBlueprintRef pins how the raw use_blueprint reference is read from a config's
// source JSON (#404, P7): untyped with UseNumber, so a malformed reference Home Assistant
// failed to expand still renders; nil, invalid JSON, an absent key and null report false.
func TestReadBlueprintRef(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		src  []byte
	}{
		{name: "nil source", src: nil},
		{name: "empty object", src: []byte(`{}`)},
		{name: "null reference", src: []byte(`{"use_blueprint":null}`)},
		{name: "invalid JSON", src: []byte(`not json`)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if ref, ok := readBlueprintRef(tt.src); ok || ref != nil {
				t.Errorf("readBlueprintRef(%q) = (%#v, %v), want (nil, false)", tt.src, ref, ok)
			}
		})
	}

	t.Run("path and input with UseNumber", func(t *testing.T) {
		t.Parallel()

		ref, ok := readBlueprintRef([]byte(`{"use_blueprint":{"path":"p.yaml","input":{"n":120}}}`))
		if !ok {
			t.Fatalf("readBlueprintRef() ok = false, want true")
		}
		m, isMap := ref.(map[string]any)
		if !isMap {
			t.Fatalf("ref = %#v, want map[string]any", ref)
		}
		if m["path"] != "p.yaml" {
			t.Errorf("path = %#v, want %q", m["path"], "p.yaml")
		}
		input, isMap := m["input"].(map[string]any)
		if !isMap {
			t.Fatalf("input = %#v, want map[string]any", m["input"])
		}
		if input["n"] != json.Number("120") {
			t.Errorf("input.n = %#v, want json.Number(\"120\")", input["n"])
		}
	})

	t.Run("malformed reference still read", func(t *testing.T) {
		t.Parallel()

		ref, ok := readBlueprintRef([]byte(`{"use_blueprint":{"path":5,"input":[]}}`))
		if !ok {
			t.Fatalf("readBlueprintRef() ok = false, want true")
		}
		if _, isMap := ref.(map[string]any); !isMap {
			t.Errorf("ref = %#v, want map[string]any", ref)
		}
	})
}
