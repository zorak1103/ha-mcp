package handlers

import (
	"context"
	"fmt"

	"github.com/zorak1103/ha-mcp/internal/handlers/formatter"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

func (h *ConsolidatedHelperHandlers) handleGetDetails(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	entityID, _ := args[attrEntityID].(string)
	if entityID == "" {
		return errorResult("entity_id is required for get_details action"), nil
	}

	platform, _ := ParseHelperEntityID(entityID)
	switch platform {
	case platformSchedule:
		return h.handleGetDetailsSchedule(ctx, client, args)
	case platformCounter:
		return h.handleGetDetailsCounter(ctx, client, args)
	case platformTimer:
		return h.handleGetDetailsTimer(ctx, client, args)
	default:
		// helperEntityDomains is derived from every helperTypes entry's
		// validEntityDomains, so it can't drift out of sync with the domains
		// helper types actually create entities in the way a hand-maintained
		// list here did before (finding G1: siren/valve - switch_as_x's other
		// two target domains alongside cover/fan/light/lock - were missing
		// from the previous explicit case list, so get_details on those
		// entities errored even though update/delete worked fine on them).
		if helperEntityDomains[platform] {
			// Deliberately does NOT call checkHelperOnlyDomain here, unlike
			// update/delete: that guard exists to bound write blast radius
			// (an update/delete on a non-helper entity mutates or deletes a
			// real integration's entity), which a read has none of. Wiring it
			// in would also newly reject get_details on ordinary light/cover/
			// fan/lock/sensor entities that work today (helperPlatformsByDomain
			// covers more than just the two domains any single review round
			// has flagged), and would hard-fail a read on a transient entity
			// registry fetch error. See AGENTS.md's "API & Type Gotchas".
			return h.handleGetDetailsGeneric(ctx, client, args, platform)
		}
		return errorResult(fmt.Sprintf("get_details is not supported for helper type: %s", platform)), nil
	}
}

func (h *ConsolidatedHelperHandlers) handleGetDetailsSchedule(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	entityID, _ := args[attrEntityID].(string)

	state, err := client.GetState(ctx, entityID)
	if err != nil {
		return errorResult(fmt.Sprintf("Error getting schedule state: %v", err)), nil
	}

	config, configErr := client.GetHelperConfig(ctx, platformSchedule, entityID)
	if configErr != nil {
		config = make(map[string]any)
	}

	timeBlocks := parseTimeBlocks(config)
	details := buildScheduleDetails(state, timeBlocks)
	warning := attachScheduleConfiguration(config, configErr, details)

	formatStr, _ := args["format"].(string)
	format := formatter.ParseFormat(formatStr)

	helperFormatter := formatter.NewHelperFormatter(format)
	output, err := helperFormatter.FormatScheduleDetail(ctx, details)
	if err != nil {
		return errorResult(fmt.Sprintf("Error formatting schedule: %v", err)), nil
	}

	return appendResultWarning(successResult(output), warning), nil
}

func (h *ConsolidatedHelperHandlers) handleGetDetailsCounter(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	entityID, _ := args[attrEntityID].(string)

	state, err := client.GetState(ctx, entityID)
	if err != nil {
		return errorResult(fmt.Sprintf("Error getting counter state: %v", err)), nil
	}

	details := map[string]any{
		attrEntityID:    state.EntityID,
		"state":         state.State,
		"friendly_name": state.Attributes["friendly_name"],
	}

	// Extract counter-specific attributes and convert to strings for natural format
	if initial, ok := state.Attributes["initial"]; ok {
		details["initial"] = fmt.Sprintf("%v", initial)
	}
	if minimum, ok := state.Attributes["minimum"]; ok {
		details["minimum"] = fmt.Sprintf("%v", minimum)
	}
	if maximum, ok := state.Attributes["maximum"]; ok {
		details["maximum"] = fmt.Sprintf("%v", maximum)
	}
	if step, ok := state.Attributes["step"]; ok {
		details["step"] = fmt.Sprintf("%v", step)
	}
	warning := attachHelperConfiguration(ctx, client, entityID, platformCounter, details)

	formatStr, _ := args["format"].(string)
	format := formatter.ParseFormat(formatStr)

	helperFormatter := formatter.NewHelperFormatter(format)
	output, err := helperFormatter.FormatCounterDetail(ctx, details)
	if err != nil {
		return errorResult(fmt.Sprintf("Error formatting counter: %v", err)), nil
	}

	return appendResultWarning(successResult(output), warning), nil
}

func (h *ConsolidatedHelperHandlers) handleGetDetailsTimer(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	entityID, _ := args[attrEntityID].(string)

	state, err := client.GetState(ctx, entityID)
	if err != nil {
		return errorResult(fmt.Sprintf("Error getting timer state: %v", err)), nil
	}

	details := map[string]any{
		attrEntityID:    state.EntityID,
		"state":         state.State,
		"friendly_name": state.Attributes["friendly_name"],
	}

	// Extract timer-specific attributes (already strings in HA)
	if duration, ok := state.Attributes["duration"]; ok {
		details["duration"] = fmt.Sprintf("%v", duration)
	}
	if remaining, ok := state.Attributes["remaining"]; ok {
		details["remaining"] = fmt.Sprintf("%v", remaining)
	}
	if finishesAt, ok := state.Attributes["finishes_at"]; ok {
		details["finishes_at"] = fmt.Sprintf("%v", finishesAt)
	}
	warning := attachHelperConfiguration(ctx, client, entityID, platformTimer, details)

	formatStr, _ := args["format"].(string)
	format := formatter.ParseFormat(formatStr)

	helperFormatter := formatter.NewHelperFormatter(format)
	output, err := helperFormatter.FormatTimerDetail(ctx, details)
	if err != nil {
		return errorResult(fmt.Sprintf("Error formatting timer: %v", err)), nil
	}

	return appendResultWarning(successResult(output), warning), nil
}

func (h *ConsolidatedHelperHandlers) handleGetDetailsGeneric(ctx context.Context, client homeassistant.Client, args map[string]any, helperType string) (*mcp.ToolsCallResult, error) {
	entityID, _ := args[attrEntityID].(string)

	state, err := client.GetState(ctx, entityID)
	if err != nil {
		return errorResult(fmt.Sprintf("Error getting helper state: %v", err)), nil
	}

	details := buildHelperDetails(state, helperType)

	// Attach the helper's stored configuration (storage config or config
	// entry options) so get_details shows every field update can write;
	// template helpers additionally get their dedicated template lines.
	warning := attachHelperConfiguration(ctx, client, entityID, helperType, details)

	formatStr, _ := args["format"].(string)
	format := formatter.ParseFormat(formatStr)

	helperFormatter := formatter.NewHelperFormatter(format)
	output, err := helperFormatter.FormatHelperDetail(ctx, helperType, details)
	if err != nil {
		return errorResult(fmt.Sprintf("Error formatting helper: %v", err)), nil
	}

	return appendResultWarning(successResult(output), warning), nil
}

func buildHelperDetails(state *homeassistant.Entity, helperType string) map[string]any {
	details := map[string]any{
		attrEntityID:    state.EntityID,
		"state":         state.State,
		"friendly_name": state.Attributes["friendly_name"],
	}

	if builder, ok := helperDetailBuilders[helperType]; ok {
		builder(details, state)
	} else {
		addGenericDetails(details, state)
	}

	return details
}

// helperDetailBuilders maps a helper type to its hand-tuned detail builder.
// A type absent from this map falls back to addGenericDetails. Built from a
// function (not a package-level literal) so it can be compared against
// formatter.DedicatedDetailTypes() by TestHelperDetailBuilders_MatchDedicatedRenderers -
// the drift between this switch and NaturalHelperFormatter.FormatHelperDetail's
// switch (one silently ignoring helperType, one erroring on it) is what issue
// #216 was filed for.
var helperDetailBuilders = buildHelperDetailBuildersRegistry()

func buildHelperDetailBuildersRegistry() map[string]func(map[string]any, *homeassistant.Entity) {
	return map[string]func(map[string]any, *homeassistant.Entity){
		platformInputBoolean:       addInputBooleanDetails,
		platformInputNumber:        addInputNumberDetails,
		platformInputText:          addInputTextDetails,
		platformInputSelect:        addInputSelectDetails,
		platformInputDatetime:      addInputDatetimeDetails,
		platformInputButton:        addInputButtonDetails,
		platformGroup:              addGroupDetails,
		platformSensorEntity:       addSensorDetails,
		platformBinarySensorEntity: addBinarySensorDetails,
	}
}

// genericDetailSkipAttributes lists state attributes never surfaced by the
// generic get_details fallback: friendly_name is already a top-level detail
// key, supported_features is an opaque bitmask, and attribution is boilerplate
// noise repeated across most HA entities.
var genericDetailSkipAttributes = map[string]bool{
	"friendly_name":      true,
	"supported_features": true,
	"attribution":        true,
}

// addGenericDetails copies every state attribute not on genericDetailSkipAttributes
// into details. Used for domains without a dedicated add*Details builder
// (climate, humidifier, select, and the 15 template_* subtype domains) so
// get_details returns real content instead of just entity_id/state/friendly_name.
func addGenericDetails(details map[string]any, state *homeassistant.Entity) {
	for k, v := range state.Attributes {
		if genericDetailSkipAttributes[k] {
			continue
		}
		putDetail(details, k, v)
	}
}

// putDetail writes value into details under key, applying issue #216's
// collision policy so an attribute copy or template-config enrichment write
// can never silently overwrite entity_id/state/friendly_name or another
// already-set detail (finding C1): entity_id is renamed to "members",
// mirroring addGroupDetails' existing convention for group helpers whose
// entity_id state attribute IS their member list, not their own identity;
// any other collision is stored under "attr_<key>" rather than overwriting.
// putDetail writes value into details under key, applying issue #216's
// collision policy so an attribute copy or template-config enrichment write
// can never silently overwrite entity_id/state/friendly_name or another
// already-set detail (finding C1): entity_id is renamed to "members",
// mirroring addGroupDetails' existing convention for group helpers whose
// entity_id state attribute IS their member list, not their own identity;
// any other collision is stored under "attr_<key>" rather than overwriting.
// A second review round's finding (finding W2): the "attr_<key>" fallback can
// itself already be occupied by an attribute literally named that - which of
// two colliding attributes wins was decided by Go's randomized map iteration
// order in addGenericDetails. Once the first fallback is occupied, keep
// advancing ("attr_" + previous target) until an unoccupied key is found -
// terminates because target strictly grows and details is finite.
func putDetail(details map[string]any, key string, value any) {
	target := key
	if key == attrEntityID {
		target = "members"
	}
	if _, exists := details[target]; exists {
		target = "attr_" + key
	}
	for {
		if _, exists := details[target]; !exists {
			break
		}
		target = "attr_" + target
	}
	details[target] = value
}

func addInputBooleanDetails(details map[string]any, state *homeassistant.Entity) {
	if icon, ok := state.Attributes["icon"]; ok {
		details["icon"] = icon
	}
	if editable, ok := state.Attributes["editable"]; ok {
		details["editable"] = editable
	}
}

func addInputNumberDetails(details map[string]any, state *homeassistant.Entity) {
	if minVal, ok := state.Attributes["min"]; ok {
		details["min"] = fmt.Sprintf("%v", minVal)
	}
	if maxVal, ok := state.Attributes["max"]; ok {
		details["max"] = fmt.Sprintf("%v", maxVal)
	}
	if step, ok := state.Attributes["step"]; ok {
		details["step"] = fmt.Sprintf("%v", step)
	}
	if mode, ok := state.Attributes["mode"]; ok {
		details["mode"] = mode
	}
	if unit, ok := state.Attributes["unit_of_measurement"]; ok {
		details["unit_of_measurement"] = unit
	}
	if editable, ok := state.Attributes["editable"]; ok {
		details["editable"] = editable
	}
}

func addInputTextDetails(details map[string]any, state *homeassistant.Entity) {
	if minVal, ok := state.Attributes["min"]; ok {
		details["min"] = fmt.Sprintf("%v", minVal)
	}
	if maxVal, ok := state.Attributes["max"]; ok {
		details["max"] = fmt.Sprintf("%v", maxVal)
	}
	if mode, ok := state.Attributes["mode"]; ok {
		details["mode"] = mode
	}
	if pattern, ok := state.Attributes["pattern"]; ok {
		details["pattern"] = pattern
	}
	if editable, ok := state.Attributes["editable"]; ok {
		details["editable"] = editable
	}
}

func addInputSelectDetails(details map[string]any, state *homeassistant.Entity) {
	if options, ok := state.Attributes["options"]; ok {
		details["options"] = options
	}
	if editable, ok := state.Attributes["editable"]; ok {
		details["editable"] = editable
	}
}

func addInputDatetimeDetails(details map[string]any, state *homeassistant.Entity) {
	if hasDate, ok := state.Attributes["has_date"]; ok {
		details["has_date"] = hasDate
	}
	if hasTime, ok := state.Attributes["has_time"]; ok {
		details["has_time"] = hasTime
	}
	if year, ok := state.Attributes["year"]; ok {
		details["year"] = year
	}
	if month, ok := state.Attributes["month"]; ok {
		details["month"] = month
	}
	if day, ok := state.Attributes["day"]; ok {
		details["day"] = day
	}
	if hour, ok := state.Attributes["hour"]; ok {
		details["hour"] = hour
	}
	if minute, ok := state.Attributes["minute"]; ok {
		details["minute"] = minute
	}
	if second, ok := state.Attributes["second"]; ok {
		details["second"] = second
	}
	if timestamp, ok := state.Attributes["timestamp"]; ok {
		details["timestamp"] = timestamp
	}
	if editable, ok := state.Attributes["editable"]; ok {
		details["editable"] = editable
	}
}

func addInputButtonDetails(details map[string]any, state *homeassistant.Entity) {
	if icon, ok := state.Attributes["icon"]; ok {
		details["icon"] = icon
	}
	if editable, ok := state.Attributes["editable"]; ok {
		details["editable"] = editable
	}
}

func addGroupDetails(details map[string]any, state *homeassistant.Entity) {
	if members, ok := state.Attributes[attrEntityID]; ok {
		details["members"] = members
	}
	if all, ok := state.Attributes["all"]; ok {
		details["all"] = all
	}
}

func addSensorDetails(details map[string]any, state *homeassistant.Entity) {
	if unit, ok := state.Attributes["unit_of_measurement"]; ok {
		details["unit_of_measurement"] = unit
	}
	if deviceClass, ok := state.Attributes["device_class"]; ok {
		details["device_class"] = deviceClass
	}
	if stateClass, ok := state.Attributes["state_class"]; ok {
		details["state_class"] = stateClass
	}
	if source, ok := state.Attributes["source"]; ok {
		details["source"] = source
	}
}

func addBinarySensorDetails(details map[string]any, state *homeassistant.Entity) {
	if deviceClass, ok := state.Attributes["device_class"]; ok {
		details["device_class"] = deviceClass
	}
	if sourceEntity, ok := state.Attributes[attrEntityID]; ok {
		details["source_entity"] = sourceEntity
	}
	if hysteresis, ok := state.Attributes["hysteresis"]; ok {
		details["hysteresis"] = hysteresis
	}
	if sensorValue, ok := state.Attributes["sensor_value"]; ok {
		details["sensor_value"] = sensorValue
	}
}

// templateSensorStringOptions maps the string-valued options of a
// template sensor/binary_sensor (flat options) to their detail key. Empty
// strings are skipped.
var templateSensorStringOptions = []struct{ option, detail string }{
	{"state", "state_template"},
	{"availability", "availability_template"},
	{"unit_of_measurement", "unit_of_measurement"},
	{"device_class", "device_class"},
	{"state_class", "state_class"},
	{"device_id", "device_id"},
}

// addTemplateOptionsToDetails extracts template sensor/binary_sensor options
// from the flat config entry options and returns the set of option keys it
// rendered, so a caller can leave those out of any generic options dump.
func addTemplateOptionsToDetails(options, details map[string]any) map[string]bool {
	details["config_entry_type"] = platformTemplate
	consumed := map[string]bool{}

	for _, m := range templateSensorStringOptions {
		if v, ok := options[m.option].(string); ok && v != "" {
			details[m.detail] = v
			consumed[m.option] = true
		}
	}
	for _, key := range []string{"delay_on", "delay_off"} {
		if v, ok := options[key]; ok && v != nil {
			details[key] = v
			consumed[key] = true
		}
	}
	return consumed
}

// addTemplateSubtypeOptionsToDetails copies a template_* subtype's (issue
// #206) Options Flow config into details, driven by the same
// resolveTemplateFieldsForDomain table update() uses - so the detail output
// can't drift from what update actually accepts. Every tplTemplate-kind
// field's detail key gets a "_template" suffix (mirroring
// addTemplateOptionsToDetails' state -> state_template convention above),
// since nine of the fifteen subtypes reuse the arg name "state" for their
// Jinja template: writing it unsuffixed would silently overwrite the
// entity's real runtime state with a template string - issue #216's C1
// collision, reintroduced inside this very fix. Every write goes through
// putDetail as a safety net for any other, non-state collision.
//
// The universal fields (availability, device_id) are read too. The returned
// set holds the config keys that were rendered.
func addTemplateSubtypeOptionsToDetails(entityDomain string, options, details map[string]any) map[string]bool {
	putDetail(details, "config_entry_type", platformTemplate)
	consumed := map[string]bool{}

	// resolveTemplateFieldsForDomain returns a shared slice: read-only.
	for _, fields := range [][]templateField{resolveTemplateFieldsForDomain(entityDomain), templateUniversalFields} {
		for _, field := range fields {
			val, ok := options[field.configKey()]
			if !ok || val == nil {
				continue
			}
			key := field.arg
			if field.kind == tplTemplate {
				key += "_template"
			}
			putDetail(details, key, val)
			consumed[field.configKey()] = true
		}
	}
	return consumed
}

// =============================================================================
// Schedule Detail Helpers
// =============================================================================

// parseTimeBlocks extracts time blocks from schedule config for each day.
func parseTimeBlocks(config map[string]any) map[string][]map[string]string {
	days := []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}
	result := make(map[string][]map[string]string)

	for _, day := range days {
		if daySchedule, ok := config[day].([]any); ok {
			if blocks := parseDaySchedule(daySchedule); len(blocks) > 0 {
				result[day] = blocks
			}
		}
	}

	return result
}

// parseDaySchedule parses time blocks for a single day.
func parseDaySchedule(daySchedule []any) []map[string]string {
	blocks := make([]map[string]string, 0, len(daySchedule))
	for _, block := range daySchedule {
		if timeBlock := parseTimeBlock(block); len(timeBlock) > 0 {
			blocks = append(blocks, timeBlock)
		}
	}
	return blocks
}

// parseTimeBlock parses a single time block with from/to times.
func parseTimeBlock(block any) map[string]string {
	blockMap, ok := block.(map[string]any)
	if !ok {
		return nil
	}
	timeBlock := make(map[string]string)
	if from, ok := blockMap["from"].(string); ok {
		timeBlock["from"] = from
	}
	if to, ok := blockMap["to"].(string); ok {
		timeBlock["to"] = to
	}
	return timeBlock
}

// buildScheduleDetails creates a formatted details object for schedule entities.
func buildScheduleDetails(state *homeassistant.Entity, timeBlocks map[string][]map[string]string) map[string]any {
	details := map[string]any{
		attrEntityID:    state.EntityID,
		"state":         state.State,
		"friendly_name": state.Attributes["friendly_name"],
	}

	if len(timeBlocks) > 0 {
		details["schedule"] = timeBlocks
	}

	if nextEvent, ok := state.Attributes["next_event"].(string); ok && nextEvent != "" {
		details["next_event"] = nextEvent
	}

	return details
}
