package formatter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/jsonorder"
)

// msgBlueprintNotExpanded replaces the Triggers, Conditions and Actions sections of an
// automation whose blueprint Home Assistant could not expand (all three lists empty).
const msgBlueprintNotExpanded = "Triggers, conditions and actions: defined by the blueprint, not expanded by Home Assistant (blueprint missing or inputs invalid)"

// msgScriptBlueprintNotExpanded replaces the Sequence section of a script whose blueprint
// Home Assistant could not expand (empty sequence).
const msgScriptBlueprintNotExpanded = "Sequence: defined by the blueprint, not expanded by Home Assistant (blueprint missing or inputs invalid)"

// actionTargetKeys lists the target keys of a service action in their rendering order.
var actionTargetKeys = []string{"entity_id", "device_id", "area_id", "floor_id", "label_id"}

// deviceConfigKeys lists the fields of a device trigger, condition or action in their
// rendering order (one order for all three kinds).
var deviceConfigKeys = []string{"domain", "type", "subtype", "device_id", "entity_id"}

// formatActionTarget renders the full target of a service action for natural output:
// a string target (a template) verbatim, else every entity_id, device_id, area_id,
// floor_id and label_id of the target block, else the top-level entity_id (legacy
// format), else the target keys found in data. entity_id values are unlabeled, the
// others read "key: a, b"; groups are joined by "; ". Nothing is collapsed, and every
// value is sanitized so it stays on one line. An action without a target yields "".
func formatActionTarget(actionMap map[string]any) string {
	switch target := actionMap["target"].(type) {
	case string:
		if target != "" {
			return oneLine(target)
		}
	case map[string]any:
		if rendered := formatTargetKeys(target); rendered != "" {
			return rendered
		}
	}
	if ids := StringList(actionMap["entity_id"]); len(ids) > 0 {
		return oneLine(strings.Join(ids, ", "))
	}
	if data, ok := actionMap["data"].(map[string]any); ok {
		return formatTargetKeys(data)
	}
	return ""
}

// formatTargetKeys renders the target keys of m (see formatActionTarget); keys without
// a usable string value are skipped.
func formatTargetKeys(m map[string]any) string {
	var parts []string
	for _, key := range actionTargetKeys {
		values := StringList(m[key])
		if len(values) == 0 {
			continue
		}
		joined := oneLine(strings.Join(values, ", "))
		if key == "entity_id" {
			parts = append(parts, joined)
			continue
		}
		parts = append(parts, key+": "+joined)
	}
	return strings.Join(parts, "; ")
}

// formatCondition renders one condition for natural output, shared by the automation
// formatter (top-level conditions, choose options, if blocks, inline condition steps)
// and the script formatter (condition steps). State, time and numeric_state conditions
// show their entity and values, a device condition reads "device condition (...)" (see
// formatDeviceConfig); any other type reads "<type>: <entity_id>" or the type alone,
// flattened to one line (a shorthand template condition is its template).
func formatCondition(condition any) string {
	condMap, ok := condition.(map[string]any)
	if !ok {
		return "unknown condition"
	}

	condType, _ := condMap["condition"].(string)
	entityID := stringOrList(condMap["entity_id"], entityListSep)

	switch condType {
	case "state":
		state := stringOrList(condMap["state"], StateListSep)
		return fmt.Sprintf("state: %s = %s", entityID, state)
	case "time":
		after, _ := condMap["after"].(string)
		before, _ := condMap["before"].(string)
		if after != "" && before != "" {
			return fmt.Sprintf("time: %s - %s", after, before)
		}
		return "time condition"
	case "numeric_state":
		parts := []string{entityID}
		if v, ok := condMap["above"]; ok {
			parts = append(parts, fmt.Sprintf("above %v", v))
		}
		if v, ok := condMap["below"]; ok {
			parts = append(parts, fmt.Sprintf("below %v", v))
		}
		return "numeric_state: " + strings.Join(parts, " ")
	case "device":
		return formatDeviceConfig("device condition", condMap)
	default:
		condType = oneLine(condType)
		if entityID != "" {
			return fmt.Sprintf("%s: %s", condType, entityID)
		}
		return condType
	}
}

// formatConditionStep renders a condition step of an action list or script sequence as
// "condition: " plus formatCondition, so a step that can stop the run is not mistaken
// for an action. It reports false when m has no non-empty condition string.
func formatConditionStep(m map[string]any) (string, bool) {
	if condType, _ := m["condition"].(string); condType == "" {
		return "", false
	}
	return "condition: " + formatCondition(m), true
}

// formatDeviceConfig renders a device trigger, condition or action as
// "<kind> (domain: D, type: T, subtype: S, device_id: ID, entity_id: E)": fixed order,
// absent keys skipped, each value flattened to one line; kind alone when none of the
// keys has a value.
func formatDeviceConfig(kind string, m map[string]any) string {
	parts := make([]string, 0, len(deviceConfigKeys))
	for _, key := range deviceConfigKeys {
		values := StringList(m[key])
		if len(values) == 0 {
			continue
		}
		parts = append(parts, key+": "+oneLine(strings.Join(values, ", ")))
	}
	if len(parts) == 0 {
		return kind
	}
	return kind + " (" + strings.Join(parts, ", ") + ")"
}

// formatDeviceAction renders a device action through formatDeviceConfig
// ("device action (...)"). It reports false when m is no device action: device_id is not
// a non-empty string, the map is a service call (action or service is set), or it is
// an inline condition step (condition is set, e.g. a device condition in an action list).
func formatDeviceAction(m map[string]any) (string, bool) {
	if deviceID, _ := m["device_id"].(string); deviceID == "" {
		return "", false
	}
	for _, key := range []string{"action", "service", "condition"} {
		if _, isOther := m[key]; isOther {
			return "", false
		}
	}
	return formatDeviceConfig("device action", m), true
}

// readBlueprintRef returns the raw use_blueprint value of a config's source JSON, decoded
// untyped with UseNumber, so a malformed reference Home Assistant failed to expand still
// renders and numbers keep their literal; false for nil, invalid JSON, an absent key or
// null. Home Assistant returns use_blueprint only for a blueprint it could not expand.
func readBlueprintRef(src []byte) (any, bool) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(src, &top); err != nil {
		return nil, false
	}
	raw, ok := top["use_blueprint"]
	if !ok {
		return nil, false
	}
	return decodeBlueprintRef(raw)
}

// decodeBlueprintRef decodes a raw use_blueprint value like readBlueprintRef does.
func decodeBlueprintRef(raw []byte) (any, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var ref any
	if err := dec.Decode(&ref); err != nil || ref == nil {
		return nil, false
	}
	return ref, true
}

// resolveBlueprintRef picks the blueprint reference to show for a config: the running
// config's own use_blueprint (a reference Home Assistant could not expand) when present,
// else the reference stored in the config file (stored, a working blueprint Home Assistant
// expanded). The order is the reference's own member order; false when neither exists.
func resolveBlueprintRef(src []byte, cfgOrder *jsonorder.Order, stored json.RawMessage) (any, *jsonorder.Order, bool) {
	if ref, ok := readBlueprintRef(src); ok {
		return ref, cfgOrder.Field("use_blueprint"), true
	}
	if len(stored) == 0 {
		return nil, nil, false
	}
	ref, ok := decodeBlueprintRef(stored)
	if !ok {
		return nil, nil, false
	}
	order, err := jsonorder.Capture(stored)
	if err != nil {
		order = nil
	}
	return ref, order, true
}

// writeBlueprintSection writes the blueprint reference of a config Home Assistant could
// not expand. A map reference reads "Blueprint: <path>" ("(no path)" when absent), then
// its input: a non-empty map as a "Blueprint inputs (N):" key/value section in document
// order (order is the use_blueprint member's order), any other non-null value as
// "Blueprint inputs: <value>". Any other reference reads "Blueprint: <value>".
func writeBlueprintSection(result *strings.Builder, ref any, order *jsonorder.Order) {
	m, isMap := ref.(map[string]any)
	if !isMap {
		result.WriteString("Blueprint: " + formatConfigValue(ref, order) + "\n")
		return
	}
	path := "(no path)"
	if p, ok := m["path"]; ok {
		path = formatConfigValue(p, order.Field("path"))
	}
	result.WriteString("Blueprint: " + path + "\n")

	input, hasInput := m["input"]
	if !hasInput || input == nil {
		return
	}
	if inputMap, ok := input.(map[string]any); ok && len(inputMap) > 0 {
		writeKeyValueSection(result, "Blueprint inputs", inputMap, order.Field("input"))
		return
	}
	result.WriteString("Blueprint inputs: " + formatConfigValue(input, order.Field("input")) + "\n")
}

// oneLine keeps a config value on one line for natural output: every line break,
// together with the spaces and tabs around it, becomes a single space, so a
// multi-line template reads "{{ x | list }}" rather than "{{ x  | list }}", and a
// value cannot forge extra lines. Whitespace-only lines are dropped; the value's own
// leading and trailing whitespace is kept. Every natural config section uses it (not
// sanitizeDisplayValue, which leaves "{{ x  | list }}"), so a value reads the same as
// an action target and as a variable.
func oneLine(s string) string {
	if !strings.ContainsAny(s, "\r\n") {
		return s
	}
	segments := strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' })
	parts := make([]string, 0, len(segments))
	for i, segment := range segments {
		if i > 0 {
			segment = strings.TrimLeft(segment, " \t")
		}
		if i < len(segments)-1 {
			segment = strings.TrimRight(segment, " \t")
		}
		if segment != "" {
			parts = append(parts, segment)
		}
	}
	return strings.Join(parts, " ")
}

// writeKeyValueSection writes "<title> (N):" and one "- key: value" line per entry of m,
// keys in jsonorder.OrderedKeys order (document order when order was captured, else
// sorted), values rendered by formatConfigValue with the member's sub-order.
func writeKeyValueSection(result *strings.Builder, title string, m map[string]any, order *jsonorder.Order) {
	fmt.Fprintf(result, "%s (%d):\n", title, len(m))
	for _, key := range jsonorder.OrderedKeys(m, order) {
		result.WriteString("- " + oneLine(key) + ": " + formatConfigValue(m[key], order.Field(key)) + "\n")
	}
}

// formatConfigValue renders a config value exactly, on one line, for natural output, so
// an LLM can copy it into a patch: nil reads null and "" reads ""; a string that is
// itself valid JSON (a number, bool, null, object, list or quoted string) is JSON-quoted
// so it cannot pass for the typed value it spells; other strings go through oneLine (same flattening as action targets); json.Number keeps its
// literal; maps and slices are written as compact JSON in recorded key order; other
// scalars are JSON-encoded. Nothing is HTML-escaped and no float turns into 1e+06.
func formatConfigValue(v any, order *jsonorder.Order) string {
	switch t := v.(type) {
	case nil:
		return "null"
	case string:
		if t == "" || json.Valid([]byte(t)) {
			return encodeConfigScalar(t)
		}
		return oneLine(t)
	case json.Number:
		return t.String()
	case map[string]any, []any:
		var buf bytes.Buffer
		writeConfigJSON(&buf, v, order)
		return buf.String()
	default:
		return encodeConfigScalar(v)
	}
}

// writeConfigJSON writes v as compact JSON: map keys in jsonorder.OrderedKeys order,
// scalars through encodeConfigScalar.
func writeConfigJSON(buf *bytes.Buffer, v any, order *jsonorder.Order) {
	switch t := v.(type) {
	case map[string]any:
		if t == nil {
			buf.WriteString("null")
			return
		}
		buf.WriteByte('{')
		for i, key := range jsonorder.OrderedKeys(t, order) {
			if i > 0 {
				buf.WriteByte(',')
			}
			buf.WriteString(encodeConfigScalar(key))
			buf.WriteByte(':')
			writeConfigJSON(buf, t[key], order.Field(key))
		}
		buf.WriteByte('}')
	case []any:
		if t == nil {
			buf.WriteString("null")
			return
		}
		buf.WriteByte('[')
		for i, item := range t {
			if i > 0 {
				buf.WriteByte(',')
			}
			writeConfigJSON(buf, item, order.Item(i))
		}
		buf.WriteByte(']')
	default:
		buf.WriteString(encodeConfigScalar(v))
	}
}

// encodeConfigScalar JSON-encodes v without HTML escaping and without the encoder's
// trailing newline. A value JSON cannot encode (e.g. NaN) falls back to its %v text,
// flattened by oneLine.
func encodeConfigScalar(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return oneLine(fmt.Sprint(v))
	}
	return strings.TrimSuffix(buf.String(), "\n")
}
