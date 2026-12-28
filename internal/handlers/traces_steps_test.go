package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/logging"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// traceAt returns the timestamp Home Assistant would record ms milliseconds into a test run.
// Whole seconds omit the fraction, as Python's isoformat does.
func traceAt(ms int) string {
	if ms%1000 == 0 {
		return fmt.Sprintf("2026-12-25T07:51:%02d+00:00", ms/1000)
	}
	return fmt.Sprintf("2026-12-25T07:51:%02d.%06d+00:00", ms/1000, ms%1000*1000)
}

// traceEl builds one trace element as HA's TraceElement.as_dict does; extra holds its optional keys.
func traceEl(ms int, extra map[string]any) map[string]any {
	el := map[string]any{"timestamp": traceAt(ms)}
	maps.Copy(el, extra)
	return el
}

func traceResult(kv map[string]any) map[string]any {
	return map[string]any{"result": kv}
}

// stoppedTrace wraps path data and config into a finished trace/get response, passed through JSON
// so the values have the types the WebSocket client delivers.
func stoppedTrace(t *testing.T, trace, config map[string]any) map[string]any {
	t.Helper()
	raw := map[string]any{"state": "stopped", "trace": trace}
	if config != nil {
		raw["config"] = config
	}
	data, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("marshal fixture: %v", err)
	}
	var response map[string]any
	if err := json.Unmarshal(data, &response); err != nil {
		t.Fatalf("unmarshal fixture: %v", err)
	}
	return response
}

// renderedSteps returns the lines below "Steps:" in the natural output, nil without that section.
func renderedSteps(response map[string]any) []string {
	_, steps, found := strings.Cut(NewTraceHandlers().formatTraceNatural(response, 0), "\n\nSteps:\n")
	if !found {
		return nil
	}
	return strings.Split(steps, "\n")
}

func assertSteps(t *testing.T, response map[string]any, want []string) {
	t.Helper()
	if got := renderedSteps(response); !reflect.DeepEqual(got, want) {
		t.Errorf("steps =\n%s\nwant\n%s\nfull output:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"),
			NewTraceHandlers().formatTraceNatural(response, 0))
	}
}

func TestFormatTraceSteps_Paths(t *testing.T) {
	t.Parallel()

	light := map[string]any{"action": "light.turn_on"}
	lightCall := map[string]any{"params": map[string]any{"domain": "light", "service": "turn_on"}, "running_script": false}
	tpl := "{{ true }}"

	tests := []struct {
		name   string
		trace  map[string]any
		config map[string]any
		want   []string
	}{
		{
			name: "issue example",
			trace: map[string]any{
				"action/2/choose/0/conditions/0": []any{traceEl(4, traceResult(map[string]any{"result": false}))},
				"action/2":                       []any{traceEl(3, traceResult(map[string]any{"choice": "default"}))},
				"action/1": []any{traceEl(2, map[string]any{"changed_variables": map[string]any{
					"ts_before": "2026-12-25T07:51:43+00:00", "batt": 81}})},
				"action/0": []any{traceEl(1, traceResult(map[string]any{"choice": "else"}))},
			},
			config: map[string]any{"actions": []any{
				map[string]any{"if": []any{tpl}, "then": []any{light}, "else": []any{}},
				map[string]any{"variables": map[string]any{"batt": 1}},
				map[string]any{"choose": []any{map[string]any{"conditions": tpl, "sequence": []any{light}}}, "default": []any{}},
			}},
			want: []string{
				"action/0 if → else",
				"action/1 variables: batt=81, ts_before=2026-12-25T07:51:43+00:00",
				"action/2 choose → default",
				"  choose/0/conditions/0 template → false",
			},
		},
		{
			name: "top level order, aliases and condition detail",
			trace: map[string]any{
				"action/0": []any{traceEl(1000, traceResult(lightCall))},
				"trigger/0": []any{traceEl(0, map[string]any{"changed_variables": map[string]any{
					"this": map[string]any{}, "trigger": map[string]any{"id": "0"}, "context": map[string]any{}}})},
				"condition/0": []any{traceEl(1, traceResult(map[string]any{"result": true}))},
				"condition/0/entity_id/0": []any{traceEl(2, traceResult(map[string]any{
					"result": true, "state": "on", "wanted_state": "on"}))},
			},
			config: map[string]any{
				"triggers":   []any{map[string]any{"trigger": "state", "alias": "Door"}},
				"conditions": []any{map[string]any{"condition": "state", "entity_id": "light.a", "state": "on"}},
				"actions":    []any{map[string]any{"action": "light.turn_on", "alias": "Lamp\non"}},
			},
			want: []string{
				"trigger/0 state \"Door\"",
				"condition/0 state → true",
				"  entity_id/0 light.a → true (state=on, wanted_state=on)",
				"action/0 service \"Lamp on\" → light.turn_on",
			},
		},
		{
			name: "timestamps decide, with and without microseconds",
			trace: map[string]any{
				"action/10": []any{traceEl(1000, nil)},
				"action/2":  []any{traceEl(500, nil)},
				"action/1":  []any{traceEl(1001, nil)},
			},
			want: []string{"action/2", "action/10", "action/1"},
		},
		{
			name: "equal timestamps fall back to numeric path order, parents and phases first",
			trace: map[string]any{
				"action/10":               []any{traceEl(5, nil)},
				"action/2/then/0":         []any{traceEl(5, nil)},
				"action/2/if":             []any{traceEl(5, nil)},
				"action/2":                []any{traceEl(5, nil)},
				"condition/0":             []any{traceEl(5, nil)},
				"trigger/0":               []any{traceEl(5, nil)},
				"action/2/if/condition/0": []any{traceEl(5, nil)},
			},
			want: []string{
				"trigger/0", "condition/0", "action/2", "  if", "    condition/0", "  then/0", "action/10",
			},
		},
		{
			name: "nested if in choose, option index and alias",
			trace: map[string]any{
				"sequence/0":                            []any{traceEl(1, traceResult(map[string]any{"choice": 1}))},
				"sequence/0/choose/0":                   []any{traceEl(2, traceResult(map[string]any{"result": false}))},
				"sequence/0/choose/0/conditions/0":      []any{traceEl(3, traceResult(map[string]any{"result": false}))},
				"sequence/0/choose/1":                   []any{traceEl(4, traceResult(map[string]any{"result": true}))},
				"sequence/0/choose/1/sequence/0":        []any{traceEl(5, traceResult(map[string]any{"choice": "then"}))},
				"sequence/0/choose/1/sequence/0/if":     []any{traceEl(6, traceResult(map[string]any{"result": true}))},
				"sequence/0/choose/1/sequence/0/then/0": []any{traceEl(7, traceResult(lightCall))},
			},
			config: map[string]any{"sequence": map[string]any{"choose": []any{
				map[string]any{"conditions": map[string]any{"or": []any{tpl}}, "sequence": light},
				map[string]any{"alias": "Night", "conditions": []any{}, "sequence": map[string]any{
					"if": tpl, "then": light}},
			}}},
			want: []string{
				"sequence/0 choose → option 1 (0-based) \"Night\"",
				"  choose/0 → false",
				"    conditions/0 or → false",
				"  choose/1 \"Night\" → true",
				"    sequence/0 if → then",
				"      if → true",
				"      then/0 service → light.turn_on",
			},
		},
		{
			name: "repeat iterations",
			trace: map[string]any{
				"action/0": []any{traceEl(0, nil)},
				"action/0/repeat": []any{
					traceEl(1, map[string]any{"result": map[string]any{"result": true},
						"changed_variables": map[string]any{"repeat": map[string]any{"index": 1, "first": true}}}),
					traceEl(4, traceResult(map[string]any{"result": false})),
				},
				"action/0/repeat/while/0": []any{
					traceEl(2, traceResult(map[string]any{"result": true})),
					traceEl(5, traceResult(map[string]any{"result": false})),
				},
				"action/0/repeat/sequence/0": []any{traceEl(3, traceResult(map[string]any{"delay": 0.5, "done": true}))},
			},
			config: map[string]any{"action": []any{map[string]any{"repeat": map[string]any{
				"while": []any{tpl}, "sequence": []any{map[string]any{"delay": 1}}}}}},
			want: []string{
				"action/0 repeat",
				"  repeat (1/2) → true | variables: repeat={\"first\":true,\"index\":1}",
				"    while/0 template (1/2) → true",
				"    sequence/0 delay → 0.5s",
				"  repeat (2/2) → false",
				"    while/0 template (2/2) → false",
			},
		},
		{
			name: "interleaved parallel branches keep unambiguous paths",
			trace: map[string]any{
				"action/0":                              []any{traceEl(0, nil)},
				"action/0/parallel/0/sequence/0":        []any{traceEl(1, traceResult(map[string]any{"choice": "then"}))},
				"action/0/parallel/1/sequence/0":        []any{traceEl(2, traceResult(lightCall))},
				"action/0/parallel/0/sequence/0/then/0": []any{traceEl(3, traceResult(lightCall))},
			},
			config: map[string]any{"actions": []any{map[string]any{"parallel": []any{
				map[string]any{"if": tpl, "then": []any{light}},
				map[string]any{"sequence": []any{light}},
			}}}},
			want: []string{
				"action/0 parallel",
				"  parallel/0/sequence/0 if → then",
				"  parallel/1/sequence/0 service → light.turn_on",
				"    action/0/parallel/0/sequence/0/then/0 service → light.turn_on",
			},
		},
		{
			name: "missing timestamps come last and are marked",
			trace: map[string]any{
				"action/0": []any{map[string]any{}},
				"action/1": []any{traceEl(1, nil)},
				"action/2": []any{map[string]any{"timestamp": "garbage"}},
			},
			want: []string{
				"action/1",
				"action/0 (no timestamp, order unknown)",
				"action/2 (no timestamp, order unknown)",
			},
		},
		{
			name: "malformed entries are skipped",
			trace: map[string]any{
				"action/0": "text",
				"action/1": []any{},
				"action/2": []any{nil, "x", traceEl(1, map[string]any{
					"result": "odd", "changed_variables": []any{1}, "child_id": 5, "template_errors": "bad\ntemplate", "error": nil})},
				"action/3": nil,
			},
			config: map[string]any{"actions": 7},
			want:   []string{"action/2 → odd | TEMPLATE ERROR: bad template"},
		},
		{
			name:   "config that does not match gives no type",
			trace:  map[string]any{"action/3": []any{traceEl(1, nil)}, "action/0/then/x": []any{traceEl(2, nil)}},
			config: map[string]any{"actions": []any{light}},
			want:   []string{"action/3", "action/0/then/x"},
		},
		{
			name:   "both spellings at once are ambiguous",
			trace:  map[string]any{"action/0": []any{traceEl(1, nil)}},
			config: map[string]any{"actions": []any{light}, "action": []any{map[string]any{"delay": 1}}},
			want:   []string{"action/0"},
		},
		{
			name: "singular keys, single dicts, nested trigger lists and shorthand conditions",
			trace: map[string]any{
				"trigger/1":                []any{traceEl(0, nil)},
				"condition/0":              []any{traceEl(1, traceResult(map[string]any{"result": true}))},
				"condition/0/conditions/0": []any{traceEl(2, traceResult(map[string]any{"result": true}))},
				"condition/0/conditions/0/entity_id/1": []any{traceEl(3, traceResult(map[string]any{
					"result": false, "state": 4.5, "wanted_state_above": 10}))},
				"action/0": []any{traceEl(4, nil)},
			},
			config: map[string]any{
				"trigger": []any{map[string]any{"triggers": []any{
					map[string]any{"platform": "sun"}, map[string]any{"platform": "time"}}}},
				"condition": map[string]any{"condition": []any{
					map[string]any{"condition": "numeric_state", "entity_id": "sensor.a, sensor.b"}}},
				"action": map[string]any{"service": "light.turn_on"},
			},
			want: []string{
				"trigger/1 time",
				"condition/0 and → true",
				"  conditions/0 numeric_state → true",
				"    entity_id/1 sensor.b → false (state=4.5, wanted_state_above=10)",
				"action/0 service",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assertSteps(t, stoppedTrace(t, tt.trace, tt.config), tt.want)
		})
	}
}

// TestFormatTraceSteps_Element covers what one element's line says about its result, variables,
// child run and errors. The element is always action/0.
func TestFormatTraceSteps_Element(t *testing.T) {
	t.Parallel()

	manyVariables := map[string]any{}
	for i := range 22 {
		manyVariables[fmt.Sprintf("v%02d", i)] = 1
	}

	tests := []struct {
		name  string
		step  any
		extra map[string]any
		want  string
	}{
		{
			name: "service with targets",
			step: map[string]any{"action": "light.turn_on"},
			extra: traceResult(map[string]any{"running_script": false, "params": map[string]any{
				"domain": "light", "service": "turn_on",
				"service_data": map[string]any{"entity_id": "light.a", "brightness": 5},
				"target":       map[string]any{"entity_id": []any{"light.a", "light.b"}, "area_id": []any{"kitchen"}},
			}}),
			want: "action/0 service → light.turn_on (entity_id=light.a, light.b; area_id=kitchen) {\"brightness\":5}",
		},
		{
			name: "service data is sorted and bounded",
			step: map[string]any{"action": "x.y"},
			extra: traceResult(map[string]any{"params": map[string]any{"domain": "x", "service": "y",
				"service_data": map[string]any{"b": strings.Repeat("ö", 300), "a": 1}, "target": map[string]any{}}}),
			want: "action/0 service → x.y {\"a\":1,\"b\":\"" + strings.Repeat("ö", 200-len(`{"a":1,"b":"`)) + "...",
		},
		{
			name: "other call parameters stay visible",
			step: map[string]any{"action": "x.y"},
			extra: traceResult(map[string]any{"params": map[string]any{"domain": "x", "service": "y",
				"service_data": "odd", "target": map[string]any{"entity_id": "x.a", "other": 1}, "return_response": true}}),
			want: "action/0 service → x.y (entity_id=x.a), " +
				"{\"params\":{\"return_response\":true,\"service_data\":\"odd\",\"target\":{\"other\":1}}}",
		},
		{
			name:  "stop without a reason",
			step:  map[string]any{"stop": ""},
			extra: traceResult(map[string]any{"stop": "", "error": false}),
			want:  "action/0 stop → \"\"",
		},
		{
			name:  "service without config",
			extra: traceResult(map[string]any{"params": map[string]any{"domain": "light", "service": "turn_on"}}),
			want:  "action/0 → light.turn_on",
		},
		{
			name:  "delay not finished, no config",
			extra: traceResult(map[string]any{"delay": 5.0, "done": false}),
			want:  "action/0 → delay 5s, not finished",
		},
		{
			name: "wait timeout aborts",
			step: map[string]any{"wait_template": "{{ x }}"},
			extra: map[string]any{"result": map[string]any{"timeout": true, "wait": map[string]any{
				"remaining": 0.0, "completed": false}}, "error": "TimeoutError"},
			want: "action/0 wait_template → timeout, run aborted | ERROR: TimeoutError",
		},
		{
			name:  "wait timeout continues",
			step:  map[string]any{"wait_template": "{{ x }}"},
			extra: traceResult(map[string]any{"wait": map[string]any{"remaining": 0.0, "completed": false}}),
			want:  "action/0 wait_template → timeout",
		},
		{
			name: "wait completed by trigger",
			step: map[string]any{"wait_for_trigger": []any{}},
			extra: map[string]any{
				"result": map[string]any{"wait": map[string]any{"remaining": nil, "completed": true,
					"trigger": map[string]any{"platform": "state", "description": "state of light.a"}}},
				"changed_variables": map[string]any{"wait": map[string]any{"completed": true}},
			},
			want: "action/0 wait_for_trigger → completed by state of light.a",
		},
		{
			name: "wait completed by a trigger without description",
			step: map[string]any{"wait_for_trigger": []any{}},
			extra: traceResult(map[string]any{"wait": map[string]any{"remaining": nil, "completed": true,
				"trigger": map[string]any{"platform": "sun"}}}),
			want: "action/0 wait_for_trigger → completed by sun",
		},
		{
			name:  "null result of a condition disabled in the config",
			step:  map[string]any{"condition": "state", "enabled": false},
			extra: traceResult(map[string]any{"result": nil}),
			want:  "action/0 condition → disabled, skipped",
		},
		{
			name:  "wait still open",
			extra: traceResult(map[string]any{"wait": map[string]any{"remaining": nil, "completed": false}}),
			want:  "action/0 → wait not completed",
		},
		{
			name: "wait without triggers",
			step: map[string]any{"wait_for_trigger": []any{}},
			extra: traceResult(map[string]any{"triggers_attached": false,
				"wait": map[string]any{"remaining": 5, "completed": false}}),
			want: "action/0 wait_for_trigger → no triggers attached, skipped",
		},
		{
			name:  "stop",
			step:  map[string]any{"stop": "Done"},
			extra: traceResult(map[string]any{"stop": "Done", "error": false}),
			want:  "action/0 stop → \"Done\"",
		},
		{
			name: "stop with error",
			step: map[string]any{"stop": "Bad"},
			extra: map[string]any{"result": map[string]any{"stop": "Bad", "error": true},
				"error": "Bad"},
			want: "action/0 stop → \"Bad\" (error) | ERROR: Bad",
		},
		{
			name:  "event",
			step:  map[string]any{"event": "my_event"},
			extra: traceResult(map[string]any{"event": "my_event", "event_data": map[string]any{"a": "<1>"}}),
			want:  "action/0 event → my_event {\"a\":\"<1>\"}",
		},
		{
			name:  "scene",
			step:  map[string]any{"scene": "scene.x"},
			extra: traceResult(map[string]any{"scene": "scene.x"}),
			want:  "action/0 scene → scene.x",
		},
		{
			name:  "disabled step",
			step:  map[string]any{"delay": 1, "enabled": false, "alias": "Nap"},
			extra: traceResult(map[string]any{"enabled": false}),
			want:  "action/0 delay \"Nap\" → disabled, skipped",
		},
		{
			name: "disabled parallel branch is not a disabled step",
			step: map[string]any{"parallel": []any{map[string]any{
				"enabled": false, "sequence": []any{map[string]any{"delay": 1}}}}},
			extra: traceResult(map[string]any{"enabled": false}),
			want:  "action/0 parallel → a disabled branch was skipped",
		},
		{
			name:  "null result of another condition",
			step:  map[string]any{"condition": "state", "enabled": "{{ true }}"},
			extra: traceResult(map[string]any{"result": nil}),
			want:  "action/0 condition → no result",
		},
		{
			name:  "unknown result keys",
			step:  map[string]any{"set_conversation_response": "hi"},
			extra: traceResult(map[string]any{"conversation_response": "hi\nyou"}),
			want:  "action/0 set_conversation_response → {\"conversation_response\":\"hi\\nyou\"}",
		},
		{
			name:  "malformed params stay visible",
			extra: traceResult(map[string]any{"params": 1, "wait": 2}),
			want:  "action/0 → {\"params\":1,\"wait\":2}",
		},
		{
			name: "child run",
			step: map[string]any{"action": "script.x"},
			extra: map[string]any{
				"child_id": map[string]any{"domain": "script", "item_id": "x", "run_id": "r1"},
				"result":   map[string]any{"params": map[string]any{"domain": "script", "service": "x"}, "running_script": true},
			},
			want: "action/0 service → script.x | child trace: script.x run_id=r1",
		},
		{
			name: "errors flattened to one line",
			step: map[string]any{"action": "light.turn_on"},
			extra: map[string]any{"error": "Service\n  not found",
				"template_errors": []any{"first\nerror", "second"}},
			want: "action/0 service | ERROR: Service not found | TEMPLATE ERROR: first error | TEMPLATE ERROR: second",
		},
		{
			name: "nested and empty variables",
			step: map[string]any{"variables": map[string]any{}, "alias": "Set"},
			extra: map[string]any{"changed_variables": map[string]any{
				"b": map[string]any{"z": 1, "a": []any{true, nil}}, "a": "", "this": 1}},
			want: "action/0 variables \"Set\": a=\"\", b={\"a\":[true,null],\"z\":1}",
		},
		{
			name:  "variables of another step",
			step:  map[string]any{"action": "x.y"},
			extra: map[string]any{"changed_variables": map[string]any{"resp": 1}},
			want:  "action/0 service | variables: resp=1",
		},
		{
			name:  "template shorthand step",
			step:  "{{ false }}",
			extra: traceResult(map[string]any{"result": false, "entities": []any{"light.a"}}),
			want:  "action/0 condition → false (entities=[\"light.a\"])",
		},
		{
			name:  "multibyte value is cut between runes",
			step:  map[string]any{"variables": map[string]any{}},
			extra: map[string]any{"changed_variables": map[string]any{"v": strings.Repeat("ä", 101)}},
			want:  "action/0 variables: v=" + strings.Repeat("ä", 100) + "...",
		},
		{
			name: "long variable and template error lists are bounded",
			step: map[string]any{"variables": map[string]any{}},
			extra: map[string]any{
				"changed_variables": manyVariables,
				"template_errors":   []any{"1", "2", "3", "4", "5", "6", "7"},
			},
			want: "action/0 variables: v00=1, v01=1, v02=1, v03=1, v04=1, v05=1, v06=1, v07=1, v08=1, v09=1, " +
				"v10=1, v11=1, v12=1, v13=1, v14=1, v15=1, v16=1, v17=1, v18=1, v19=1, +2 more" +
				" | TEMPLATE ERROR: 1 | TEMPLATE ERROR: 2 | TEMPLATE ERROR: 3 | TEMPLATE ERROR: 4 | TEMPLATE ERROR: 5" +
				" | +2 more template errors",
		},
		{
			name:  "errors keep more text than variables",
			extra: map[string]any{"error": strings.Repeat("ü", 501)},
			want:  "action/0 | ERROR: " + strings.Repeat("ü", 500) + "...",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var config map[string]any
			if tt.step != nil {
				config = map[string]any{"actions": []any{tt.step}}
			}
			response := stoppedTrace(t, map[string]any{"action/0": []any{traceEl(1, tt.extra)}}, config)
			before, err := json.Marshal(response)
			if err != nil {
				t.Fatal(err)
			}
			assertSteps(t, response, []string{tt.want})
			if after, _ := json.Marshal(response); string(after) != string(before) {
				t.Errorf("response was mutated:\n%s\nwant\n%s", after, before)
			}
			if out := strings.Join(renderedSteps(response), "\n"); !utf8.ValidString(out) {
				t.Errorf("invalid UTF-8: %q", out)
			}
		})
	}
}

// TestFormatTraceSteps_NoBranchTaken pins that "no branch taken" is claimed only when the recorded
// conditions prove it.
func TestFormatTraceSteps_NoBranchTaken(t *testing.T) {
	t.Parallel()

	falseResult := traceResult(map[string]any{"result": false})
	ifStep := map[string]any{"if": []any{"{{ x }}"}, "then": []any{}}
	chooseStep := map[string]any{"choose": []any{
		map[string]any{"conditions": []any{"{{ x }}"}, "sequence": []any{}},
		map[string]any{"conditions": []any{"{{ y }}"}, "sequence": []any{}},
	}}

	tests := []struct {
		name  string
		step  any
		trace map[string]any
		state string
		want  string
		// wantClaim is whether any line may say "no branch taken".
		wantClaim bool
	}{
		{
			name:      "if",
			step:      ifStep,
			trace:     map[string]any{"action/0": []any{traceEl(1, nil)}, "action/0/if": []any{traceEl(2, falseResult)}},
			want:      "action/0 if → no branch taken",
			wantClaim: true,
		},
		{
			name: "choose with every option evaluated",
			step: chooseStep,
			trace: map[string]any{"action/0": []any{traceEl(1, nil)},
				"action/0/choose/0": []any{traceEl(2, falseResult)}, "action/0/choose/1": []any{traceEl(3, falseResult)}},
			want:      "action/0 choose → no branch taken",
			wantClaim: true,
		},
		{
			name: "choose with an option not evaluated",
			step: chooseStep,
			trace: map[string]any{"action/0": []any{traceEl(1, nil)},
				"action/0/choose/0": []any{traceEl(2, falseResult)}},
			want: "action/0 choose",
		},
		{
			name:  "nothing evaluated",
			step:  ifStep,
			trace: map[string]any{"action/0": []any{traceEl(1, nil)}},
			want:  "action/0 if",
		},
		{
			name:  "run still going",
			step:  ifStep,
			state: "running",
			trace: map[string]any{"action/0": []any{traceEl(1, nil)}, "action/0/if": []any{traceEl(2, falseResult)}},
			want:  "action/0 if",
		},
		{
			name: "step failed",
			step: ifStep,
			trace: map[string]any{"action/0": []any{traceEl(1, map[string]any{"error": "boom"})},
				"action/0/if": []any{traceEl(2, falseResult)}},
			want: "action/0 if | ERROR: boom",
		},
		{
			name: "else exists, so a missing choice is unexplained",
			step: map[string]any{"if": []any{"{{ x }}"}, "then": []any{}, "else": []any{}},
			trace: map[string]any{"action/0": []any{traceEl(1, nil)},
				"action/0/if": []any{traceEl(2, falseResult)}},
			want: "action/0 if",
		},
		{
			name:      "single element without timestamps",
			step:      ifStep,
			trace:     map[string]any{"action/0": []any{map[string]any{}}, "action/0/if": []any{falseResult}},
			want:      "action/0 if (no timestamp, order unknown) → no branch taken",
			wantClaim: true,
		},
		{
			name: "an earlier iteration proves nothing for a later one",
			step: ifStep,
			trace: map[string]any{
				"action/0":    []any{traceEl(3, map[string]any{"error": "x"}), traceEl(5, nil)},
				"action/0/if": []any{traceEl(4, falseResult)},
				"action/1":    []any{traceEl(0, nil)},
			},
			want: "action/1",
		},
		{
			name: "only the iteration whose conditions were evaluated",
			step: ifStep,
			trace: map[string]any{"action/0": []any{traceEl(1, nil), traceEl(3, nil)},
				"action/0/if": []any{traceEl(4, falseResult)}},
			want:      "action/0 if (1/2)",
			wantClaim: true, // on the second one
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			response := stoppedTrace(t, tt.trace, map[string]any{"actions": []any{tt.step}})
			if tt.state != "" {
				response["state"] = tt.state
			}
			steps := renderedSteps(response)
			if len(steps) == 0 || steps[0] != tt.want {
				t.Errorf("steps = %q, want first line %q", steps, tt.want)
			}
			if got := strings.Contains(strings.Join(steps, "\n"), "no branch taken"); got != tt.wantClaim {
				t.Errorf("claims no branch taken = %v, want %v: %q", got, tt.wantClaim, steps)
			}
		})
	}
}

// TestFormatTraceSteps_LoopRetention pins that a step path holding HA's maximum of 20 elements is
// not numbered as if those were all iterations; condition paths have no such maximum.
func TestFormatTraceSteps_LoopRetention(t *testing.T) {
	t.Parallel()

	var elements []any
	for i := range 20 {
		elements = append(elements, traceEl(i, nil))
	}
	steps := renderedSteps(stoppedTrace(t, map[string]any{"action/0/repeat/sequence/0": elements}, nil))
	if len(steps) != 20 || steps[1] != "action/0/repeat/sequence/0 (2 of the last 20)" {
		t.Errorf("step lines = %q", steps)
	}
	steps = renderedSteps(stoppedTrace(t, map[string]any{"action/0/repeat/until/0": elements}, nil))
	if len(steps) != 20 || steps[1] != "action/0/repeat/until/0 (2/20)" {
		t.Errorf("condition lines = %q", steps)
	}
}

func TestFormatTraceSteps_Cap(t *testing.T) {
	t.Parallel()

	build := func(total int, errorAt ...int) map[string]any {
		trace := map[string]any{}
		for i := range total {
			trace[fmt.Sprintf("action/%d", i)] = []any{traceEl(i, nil)}
		}
		for _, i := range errorAt {
			trace[fmt.Sprintf("action/%d", i)] = []any{traceEl(i, map[string]any{"error": "boom"})}
		}
		return trace
	}
	manyErrors := make([]int, 0, 50)
	for i := 100; i < 150; i++ {
		manyErrors = append(manyErrors, i)
	}

	tests := []struct {
		name     string
		trace    map[string]any
		wantLen  int
		wantTail []string
	}{
		{"exactly at the cap", build(100), 100, []string{"action/99"}},
		{
			"beyond the cap", build(103), 101,
			[]string{"action/99", "... 3 more step(s) left out; continue with offset=100"},
		},
		{
			"error beyond the cap", build(103, 101), 102,
			[]string{
				"... 2 more step(s) left out; continue with offset=100. Later steps with an error:",
				"action/101 | ERROR: boom",
			},
		},
		{
			"errors beyond the cap are bounded, the last ones win", build(150, manyErrors...), 121,
			[]string{"action/148 | ERROR: boom", "action/149 | ERROR: boom"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			steps := renderedSteps(stoppedTrace(t, tt.trace, nil))
			if len(steps) != tt.wantLen {
				t.Fatalf("%d lines, want %d:\n%s", len(steps), tt.wantLen, strings.Join(steps, "\n"))
			}
			if tail := steps[len(steps)-len(tt.wantTail):]; !reflect.DeepEqual(tail, tt.wantTail) {
				t.Errorf("tail = %q, want %q", tail, tt.wantTail)
			}
		})
	}
	bounded := strings.Join(renderedSteps(stoppedTrace(t, build(150, manyErrors...), nil)), "\n")
	if want := "... 30 more step(s) left out (30 with an error); continue with offset=100."; !strings.Contains(bounded, want) {
		t.Errorf("output lacks %q:\n%s", want, bounded)
	}
}

// traceGetClient answers trace/get with response and every registry lookup with a unique id.
func traceGetClient(response any) *UniversalMockClient {
	return &UniversalMockClient{
		GetEntityRegistryEntryFn: func(_ context.Context, id string) (*homeassistant.EntityRegistryEntry, error) {
			return &homeassistant.EntityRegistryEntry{EntityID: id, UniqueID: "1"}, nil
		},
		SendHACSCommandFn: func(_ context.Context, cmd string, _ map[string]any) (any, error) {
			if cmd != "trace/get" {
				return nil, fmt.Errorf("wrong command: %s", cmd)
			}
			return response, nil
		},
	}
}

// getTraceText calls manage_trace get for run r1 with the additional args and returns its text.
func getTraceText(t *testing.T, response any, extra map[string]any) string {
	t.Helper()
	args := map[string]any{"action": "get", "entity_id": "automation.x", "run_id": "r1"}
	maps.Copy(args, extra)
	result, err := NewTraceHandlers().HandleManageTrace(context.Background(), traceGetClient(response), args)
	if err != nil || result.IsError {
		t.Fatalf("get failed: err=%v result=%+v", err, result)
	}
	return result.Content[0].Text
}

// stepLines returns the lines below "Steps:".
func stepLines(t *testing.T, text string) []string {
	t.Helper()
	_, steps, found := strings.Cut(text, "\n\nSteps:\n")
	if !found {
		t.Fatalf("no steps in:\n%s", text)
	}
	return strings.Split(steps, "\n")
}

var traceContinueHint = regexp.MustCompile(`left out.*; continue with run_id=r1 offset=(\d+)`)

// flatTrace builds a run of total steps action/0.. of which those in errorAt failed.
func flatTrace(t *testing.T, total int, errorAt ...int) map[string]any {
	t.Helper()
	trace := map[string]any{}
	for i := range total {
		var extra map[string]any
		if slices.Contains(errorAt, i) {
			extra = map[string]any{"error": "boom"}
		}
		trace[fmt.Sprintf("action/%d", i)] = []any{traceEl(i, extra)}
	}
	response := stoppedTrace(t, trace, nil)
	response["run_id"] = "r1"
	return response
}

// TestManageTrace_Get_OffsetReachesEveryStep follows the printed hints from the first page on. Late
// errors printed ahead of their page must not make a step unreachable.
func TestManageTrace_Get_OffsetReachesEveryStep(t *testing.T) {
	t.Parallel()

	const total = 350
	response := flatTrace(t, total, 101, 102, 230, 349)
	var got []string
	args := map[string]any{}
	for page := 0; ; page++ {
		if page > 5 {
			t.Fatal("the hints do not end")
		}
		text := getTraceText(t, response, args)
		if !strings.HasPrefix(text, "Trace Execution Path:\n\nState: stopped") {
			t.Errorf("header lines missing:\n%s", text)
		}
		if again := getTraceText(t, response, args); again != text {
			t.Error("the same call gave a different order")
		}
		match := traceContinueHint.FindStringSubmatch(text)
		for _, line := range stepLines(t, text) {
			if strings.HasPrefix(line, "... ") {
				break // the lines below it are later errors
			}
			if strings.HasPrefix(line, "action/") {
				got = append(got, strings.Fields(line)[0])
			}
		}
		if match == nil {
			break
		}
		next, err := strconv.Atoi(match[1])
		if err != nil {
			t.Fatal(err)
		}
		args["offset"] = float64(next)
	}

	want := make([]string, total)
	for i := range want {
		want[i] = fmt.Sprintf("action/%d", i)
	}
	if !slices.Equal(got, want) {
		t.Errorf("steps read by following the hints = %v", got)
	}
}

func TestManageTrace_Get_Offset(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		response  map[string]any
		offset    any
		wantFirst []string
		wantTail  []string
	}{
		{
			"middle page", flatTrace(t, 250, 240), 100.0,
			[]string{"(steps 101-200 of 250, offset=100)", "action/100"},
			[]string{
				"action/199",
				"... 49 more step(s) left out; continue with run_id=r1 offset=200. Later steps with an error:",
				"action/240 | ERROR: boom",
			},
		},
		{
			"last page", flatTrace(t, 250), 200,
			[]string{"(steps 201-250 of 250, offset=200)", "action/200"}, []string{"action/249"},
		},
		{"zero is the first page", flatTrace(t, 2), 0.0, []string{"action/0"}, []string{"action/1"}},
		{
			"past the end", flatTrace(t, 250), 250.0,
			[]string{"No steps at offset=250: this run has 250 recorded step(s)."}, nil,
		},
		{
			"nothing recorded", flatTrace(t, 0), 1.0,
			[]string{"No steps at offset=1: this run has 0 recorded step(s)."}, nil,
		},
		{
			"only errors remain, so nothing is left out", flatTrace(t, 102, 100, 101), 0.0,
			[]string{"action/0"}, []string{"action/99", "action/100 | ERROR: boom", "action/101 | ERROR: boom"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			lines := stepLines(t, getTraceText(t, tt.response, map[string]any{"offset": tt.offset}))
			if len(lines) < len(tt.wantFirst) || !slices.Equal(lines[:len(tt.wantFirst)], tt.wantFirst) {
				t.Errorf("lines = %q, want them to start with %q", lines, tt.wantFirst)
			}
			if len(lines) < len(tt.wantTail) || !slices.Equal(lines[len(lines)-len(tt.wantTail):], tt.wantTail) {
				t.Errorf("lines = %q, want them to end with %q", lines, tt.wantTail)
			}
		})
	}
}

// TestManageTrace_Get_OffsetOfRunningRun pins the warning that offsets of a run which is still
// executing can shift: HA drops old elements of a looping step.
func TestManageTrace_Get_OffsetOfRunningRun(t *testing.T) {
	t.Parallel()

	const note = "the run is still executing, so offsets can shift: read again from offset 0 once it has stopped"
	response := flatTrace(t, 250, 240)
	response["state"] = "running"

	first := stepLines(t, getTraceText(t, response, nil))
	if want := "... 149 more step(s) left out; continue with run_id=r1 offset=100 (" + note + "). Later steps with an error:"; first[100] != want {
		t.Errorf("hint = %q, want %q", first[100], want)
	}
	last := stepLines(t, getTraceText(t, response, map[string]any{"offset": 200.0}))
	if want := "(steps 201-250 of 250, offset=200; " + note + ")"; last[0] != want {
		t.Errorf("range line = %q, want %q", last[0], want)
	}
	past := stepLines(t, getTraceText(t, response, map[string]any{"offset": 250.0}))
	if want := "No steps at offset=250: this run has 250 recorded step(s) (" + note + ")."; past[0] != want {
		t.Errorf("past the end = %q, want %q", past[0], want)
	}

	response["state"] = "stopped"
	for _, offset := range []float64{0, 100, 250} {
		if text := getTraceText(t, response, map[string]any{"offset": offset}); strings.Contains(text, "still executing") {
			t.Errorf("a stopped run must carry no note at offset=%v", offset)
		}
	}
}

// TestManageTrace_Get_OffsetContext pins that a line keeps its meaning when the elements it relates
// to are not printed on the same page.
func TestManageTrace_Get_OffsetContext(t *testing.T) {
	t.Parallel()

	const loop = "action/500/repeat/sequence/0"
	trace := map[string]any{
		loop: []any{traceEl(99, nil), traceEl(300, nil), traceEl(302, nil)},
		loop + "/if": []any{
			traceEl(100, traceResult(map[string]any{"result": false})),
			traceEl(301, traceResult(map[string]any{"result": false})),
			traceEl(303, map[string]any{"error": "boom"}),
		},
	}
	for i := range 99 {
		trace[fmt.Sprintf("action/%d", i)] = []any{traceEl(i, nil)}
	}
	for i := 101; i < 300; i++ {
		trace[fmt.Sprintf("action/%d", i)] = []any{traceEl(i, nil)}
	}
	response := stoppedTrace(t, trace, map[string]any{"actions": func() []any {
		steps := make([]any, 501)
		steps[500] = map[string]any{"repeat": map[string]any{
			"sequence": map[string]any{"if": "{{ x }}", "then": []any{}}}}
		return steps
	}()})

	// Page 1 prints iteration 1 of the if step; the late error belongs to iteration 3.
	first := stepLines(t, getTraceText(t, response, nil))
	if want := loop + " if (1/3) → no branch taken"; first[99] != want {
		t.Errorf("line 100 = %q, want %q", first[99], want)
	}
	if want := loop + "/if (3/3) | ERROR: boom"; first[len(first)-1] != want {
		t.Errorf("late error = %q, want the full path %q", first[len(first)-1], want)
	}

	second := stepLines(t, getTraceText(t, response, map[string]any{"offset": 100.0}))
	if want := loop + "/if (1/3) → false"; second[1] != want {
		t.Errorf("first step of page 2 = %q, want %q", second[1], want)
	}

	last := stepLines(t, getTraceText(t, response, map[string]any{"offset": 300.0}))
	want := []string{
		"(steps 301-304 of 304, offset=300)",
		loop + " if (2/3) → no branch taken", "  if (2/3) → false",
		loop + " if (3/3)", "  if (3/3) | ERROR: boom",
	}
	if !slices.Equal(last, want) {
		t.Errorf("last page = %q, want %q", last, want)
	}
}

func TestManageTrace_Get_OffsetArgument(t *testing.T) {
	t.Parallel()

	response := flatTrace(t, 3)
	if with, without := getTraceText(t, response, map[string]any{"format": "json", "offset": 2.0}),
		getTraceText(t, response, map[string]any{"format": "json"}); with != without {
		t.Errorf("json must ignore offset: %s", with)
	}
	if lines := stepLines(t, getTraceText(t, response, map[string]any{"offset": nil})); len(lines) != 3 {
		t.Errorf("null offset = %q, want all steps", lines)
	}

	for _, tt := range []struct {
		action  string
		offset  any
		wantErr string
	}{
		{"get", -1.0, "invalid offset -1: must be a non-negative integer"},
		{"get", 1.5, "invalid offset 1.5: must be a non-negative integer"},
		{"get", "5", "invalid offset 5: must be a non-negative integer"},
		{"get", 1e19, "must not exceed"},
		{"list", 5.0, "offset (only for action=get)"},
		{"debug", 0.0, "offset (only for action=get)"},
	} {
		client := &UniversalMockClient{SendHACSCommandFn: func(_ context.Context, cmd string, _ map[string]any) (any, error) {
			t.Errorf("unexpected %s call", cmd)
			return nil, nil
		}}
		result, err := NewTraceHandlers().HandleManageTrace(context.Background(), client,
			map[string]any{"action": tt.action, "entity_id": "automation.x", "run_id": nil, "offset": tt.offset})
		if err != nil {
			t.Fatal(err)
		}
		if text := result.Content[0].Text; !result.IsError || !strings.Contains(text, tt.wantErr) {
			t.Errorf("%s offset=%v: IsError=%v text=%q, want error %q", tt.action, tt.offset, result.IsError, text, tt.wantErr)
		}
	}
}

// TestManageTrace_Get_OffsetThroughServer follows the printed hint with format=json under the
// server's default size limit, which answers with the natural format instead.
func TestManageTrace_Get_OffsetThroughServer(t *testing.T) {
	t.Parallel()

	registry := mcp.NewRegistry()
	RegisterTraceTools(registry)
	client := traceGetClient(flatTrace(t, 400))
	server := mcp.NewServer(nil, client, registry, 0, logging.New(logging.LevelOff)).HTTPServer().Handler

	call := func(offset int) string {
		t.Helper()
		body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"manage_trace","arguments":`+
			`{"action":"get","entity_id":"automation.x","run_id":"r1","format":"json","offset":%d}}}`, offset)
		w := httptest.NewRecorder()
		server.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", strings.NewReader(body)))
		var response struct {
			Result mcp.ToolsCallResult `json:"result"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || len(response.Result.Content) == 0 {
			t.Fatalf("response %q: %v", w.Body.String(), err)
		}
		return response.Result.Content[0].Text
	}

	first := call(0)
	if !strings.Contains(first, "too large for format=json") {
		t.Fatalf("the fixture must exceed the size limit: %.200s", first)
	}
	match := traceContinueHint.FindStringSubmatch(first)
	if match == nil || match[1] != "100" {
		t.Fatalf("no continue hint in:\n%s", first)
	}
	if lines := stepLines(t, call(100)); lines[0] != "(steps 101-200 of 400, offset=100)" || lines[1] != "action/100" {
		t.Errorf("second page starts with %q", lines[:2])
	}
}

func TestManageTrace_Get_IncludeConfig(t *testing.T) {
	t.Parallel()

	full := func() any {
		return map[string]any{
			"run_id": "r1", "trace": map[string]any{}, "blueprint_inputs": map[string]any{"a": "b"},
			"config": map[string]any{"alias": "x"},
		}
	}
	tests := []struct {
		name       string
		args       map[string]any
		response   any
		unresolved bool
		wantKeys   []string
		wantErr    string
		wantText   string
	}{
		{"default keeps config", map[string]any{"run_id": "r1"}, full(), false,
			[]string{"blueprint_inputs", "config", "run_id", "trace"}, "", ""},
		{"true keeps config", map[string]any{"run_id": "r1", "include_config": true}, full(), false,
			[]string{"blueprint_inputs", "config", "run_id", "trace"}, "", ""},
		{"null counts as absent", map[string]any{"run_id": "r1", "include_config": nil}, full(), false,
			[]string{"blueprint_inputs", "config", "run_id", "trace"}, "", ""},
		{"false drops only config", map[string]any{"run_id": "r1", "include_config": false}, full(), false,
			[]string{"blueprint_inputs", "run_id", "trace"}, "", ""},
		{"false with a defaulted run", map[string]any{"include_config": false}, full(), false,
			[]string{"blueprint_inputs", "run_id", "selected_run_id", "trace"}, "", ""},
		{"false with a non-map response", map[string]any{"include_config": false}, "odd", false,
			[]string{"selected_run_id", "trace"}, "", ""},
		{"false with a warning", map[string]any{"run_id": "r1", "include_config": false}, nil, true,
			[]string{"trace", "warning"}, "", ""},
		{"natural never shows the config", map[string]any{"run_id": "r1", "include_config": false, "format": "natural"}, full(), false,
			nil, "", "Trace Execution Path:"},
		{"non-boolean", map[string]any{"run_id": "r1", "include_config": "false"}, full(), false,
			nil, "invalid include_config string: must be a boolean", ""},
		{"list", map[string]any{"action": "list", "include_config": false}, full(), false,
			nil, "include_config (only for action=get)", ""},
		{"debug", map[string]any{"action": "debug", "include_config": true}, full(), false,
			nil, "include_config (only for action=get)", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := &UniversalMockClient{
				SendHACSCommandFn: func(_ context.Context, cmd string, _ map[string]any) (any, error) {
					if tt.wantErr != "" {
						t.Errorf("unexpected %s call", cmd)
					}
					if cmd == "trace/list" {
						return []any{map[string]any{"run_id": "r1", "timestamp": map[string]any{"start": traceAt(0)}}}, nil
					}
					return tt.response, nil
				},
			}
			if !tt.unresolved {
				client.GetEntityRegistryEntryFn = func(_ context.Context, id string) (*homeassistant.EntityRegistryEntry, error) {
					return &homeassistant.EntityRegistryEntry{EntityID: id, UniqueID: "1"}, nil
				}
			}
			args := map[string]any{"action": "get", "entity_id": "automation.x", "format": "json"}
			maps.Copy(args, tt.args)

			result, err := NewTraceHandlers().HandleManageTrace(context.Background(), client, args)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			text := result.Content[0].Text
			if result.IsError != (tt.wantErr != "") || !strings.Contains(text, tt.wantErr) {
				t.Fatalf("IsError = %v, text = %q, want error %q", result.IsError, text, tt.wantErr)
			}
			if tt.wantKeys == nil {
				if !strings.Contains(text, tt.wantText) {
					t.Errorf("text = %q, want %q", text, tt.wantText)
				}
				return
			}
			var got map[string]any
			if err := json.Unmarshal([]byte(text), &got); err != nil {
				t.Fatalf("result is not a JSON object: %v", err)
			}
			if keys := slices.Sorted(maps.Keys(got)); !reflect.DeepEqual(keys, tt.wantKeys) {
				t.Errorf("keys = %v, want %v", keys, tt.wantKeys)
			}
			if m, ok := tt.response.(map[string]any); ok && m["config"] == nil {
				t.Error("the response map was mutated")
			}
		})
	}
}
