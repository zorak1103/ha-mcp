package handlers

import (
	"fmt"
	"slices"
	"strings"
)

// Platform constants for helpers.
const (
	platformInputBoolean           = "input_boolean"
	platformInputNumber            = "input_number"
	platformInputText              = "input_text"
	platformInputSelect            = "input_select"
	platformInputDatetime          = "input_datetime"
	platformInputButton            = "input_button"
	platformCounter                = "counter"
	platformTimer                  = "timer"
	platformSchedule               = "schedule"
	platformGroup                  = "group"
	platformIntegration            = "integration"
	platformSensorEntity           = "sensor"
	platformBinarySensorEntity     = "binary_sensor"
	platformTemplate               = "template"
	helperTypeTemplateSensor       = "template_sensor"
	helperTypeTemplateBinarySensor = "template_binary_sensor"
	platformUtilityMeter           = "utility_meter"
	platformMinMax                 = "min_max"
	platformStatistics             = "statistics"
	platformTrend                  = "trend"
	platformRandom                 = "random"
	platformFilter                 = "filter"
	platformTod                    = "tod"
	platformGenericThermostat      = "generic_thermostat"
	platformSwitchAsX              = "switch_as_x"
	platformGenericHygrostat       = "generic_hygrostat"
	helperTypeRandomSensor         = "random_sensor"
	helperTypeRandomBinarySensor   = "random_binary_sensor"
	serviceSetValue                = "set_value"
	helperActionUpdate             = "update"
	// thermostatEntityDomain is generic_thermostat's validEntityDomains
	// entry - gates addExtendedConfigEntryFields' preset-temperature fields
	// to this platform only. Unlike the min_max_type gate, which resolves
	// the real integration PLATFORM via the entity registry because a
	// domain can host more than one platform, this gates on the entity
	// DOMAIN directly - correct only because "climate" is used by exactly
	// one helperTypes entry (generic_thermostat). If a second config-entry
	// helper type is ever added under the "climate" domain, this gate would
	// need the same registry-platform resolution min_max_type uses instead
	// of a plain domain comparison. TestThermostatEntityDomain_IsUniqueAcrossHelperTypes
	// pins the single-owner assumption so that addition fails a test rather
	// than silently leaking preset fields into the new type's updates.
	thermostatEntityDomain = "climate"
	// hygrostatDefaultDeviceClass is the device_class a new
	// generic_hygrostat gets when the caller names none (HA requires one).
	hygrostatDefaultDeviceClass = "humidifier"
)

// sourceEntityConstraint restricts one args field of a helper type to a set
// of allowed entity domains (e.g. generic_thermostat's heater_entity_id must
// be a switch.*). A helper type can have more than one constrained field -
// generic_thermostat and generic_hygrostat each constrain both their
// actuator field and their target_sensor_entity_id field.
type sourceEntityConstraint struct {
	field         string   // args key holding the source entity_id; never empty
	domains       []string // allowed domains for that entity_id; never empty
	deviceClasses []string // allowed device_class values within domains, or empty for unconstrained
}

// helperTypeMetadata defines metadata for each helper type.
type helperTypeMetadata struct {
	platform           string                   // Home Assistant platform name
	entityPrefix       string                   // Prefix for resulting entity_id (e.g., "sensor" for derivative)
	supportedActions   []string                 // Actions supported by this helper type
	requiredFields     []string                 // Fields required for create operation
	optionalFields     []string                 // Optional fields for create operation
	validEntityDomains []string                 // Valid domains for delete/action validation
	sourceEntities     []sourceEntityConstraint // Domain constraints on source-entity args fields; empty = unconstrained
}

// perTypeUpdateExcludedFields lists (helper type -> field) exclusions that
// apply only to that specific type, because a sibling type sharing the same
// field name doesn't have the same problem: filter's "filter" field is a
// create-only selector the update builder never reads on update (see
// AGENTS.md's "manage_helper update field docs" gotcha) - not a
// storage-config gap, since GetHelperConfig's "<platform>/list" does return
// it; the update builder just never forwards it.
var perTypeUpdateExcludedFields = buildPerTypeUpdateExcludedFields()

// buildPerTypeUpdateExcludedFields returns the base per-type update-excluded
// field map, merged with device_class exclusions for template subtypes whose
// device_class is config-flow-only (not present in their OPTIONS_FLOW schema).
func buildPerTypeUpdateExcludedFields() map[string]map[string]bool {
	m := map[string]map[string]bool{
		"filter": {"filter": true},
	}
	for typeName := range perTypeDeviceClassSupport {
		if perTypeDeviceClassUpdateSupport[typeName] {
			// Also declared in this type's OPTIONS_FLOW schema (currently
			// only template_number) - not excluded from update.
			continue
		}
		if m[typeName] == nil {
			m[typeName] = map[string]bool{}
		}
		m[typeName]["device_class"] = true
	}
	return m
}

// isUpdateIdentifierField reports whether field is the tool's own "which
// helper are we updating" identifier for the update action (handleUpdate
// reads args["entity_id"] for exactly that), rather than a per-platform
// config value. "entity_id" is also a legitimate create-time config field
// for several types (statistics, trend, filter, switch_as_x, threshold) -
// on update the identifier meaning always wins, so no per-platform value
// can ever be forwarded under that name. isUpdateExcludedField,
// updatableSourceEntities, and buildConfigEntryUpdateConfig (which simply
// never reads args["entity_id"]) all derive from this single answer.
func isUpdateIdentifierField(field string) bool {
	return field == attrEntityID
}

// isUpdateExcludedField reports whether field is never forwarded to HA on
// update for helper type typeName.
//
// TestUpdatableFields_AreActuallyReadByUpdatePath enforces that every
// remaining name updatableFieldNames() returns actually round-trips through
// the real update builder, so a future field that stops being read on
// update fails a test rather than silently drifting from the generated
// docs.
func isUpdateExcludedField(typeName, field string) bool {
	return isUpdateIdentifierField(field) || perTypeUpdateExcludedFields[typeName][field]
}

// updatableFieldNames returns the field names accepted on update for this
// helper type (identified by typeName, its key in helperTypes):
// requiredFields (required only at create time) plus optionalFields, minus
// whatever isUpdateExcludedField reports as never forwarded to HA on
// update.
func updatableFieldNames(typeName string) []string {
	meta := helperTypes[typeName]
	all := append(append([]string{}, meta.requiredFields...), meta.optionalFields...)
	names := make([]string, 0, len(all))
	for _, name := range all {
		if isUpdateExcludedField(typeName, name) {
			continue
		}
		names = append(names, name)
	}
	return names
}

// updatableFieldsDescription renders a compact per-type "what update
// accepts" reference, generated from helperTypes so it can never drift
// from the code — same intent as manage_entity/manage_device's generated
// "Safe fields" lists. "icon" is omitted from every per-type line (it's
// accepted on all 41 types, so listing it 41 times would triple this
// block's size for zero information) - the caller documents it once instead.
//
// Renders to roughly 3.3KB across the 41 types (issue #206's 15 template_*
// subtypes account for more than half of that), added to manage_helper's
// tool description on every tools/list call. Only one group of types
// (input_boolean/input_button/random_binary_sensor) shares an identical
// remaining field set (icon-only, i.e. empty after the icon hoist) - not
// enough duplication across the other types to justify grouping
// identical-field-set types onto shared lines; revisit if a future helper
// type addition changes that balance.
func updatableFieldsDescription() string {
	names := make([]string, 0, len(helperTypes))
	for name := range helperTypes {
		names = append(names, name)
	}
	slices.Sort(names)

	var b strings.Builder
	for _, name := range names {
		updatable := updatableFieldNames(name)
		fields := make([]string, 0, len(updatable))
		for _, field := range updatable {
			if field != "icon" {
				fields = append(fields, field)
			}
		}
		fmt.Fprintf(&b, "\n  - %s: %s", name, strings.Join(fields, ", "))
	}
	return b.String()
}

// helperTypes contains metadata for all supported helper types.
var helperTypes = buildHelperTypesRegistry()

// helperEntityDomains is the set of every entity domain any helperTypes
// entry creates entities in, derived the same way templateSubtypeDomains
// (helpers_template_types.go) is derived from templateSubtypes - so a domain
// newly given to a helper type is automatically covered here without anyone
// having to remember to update a hand-maintained list, the exact drift that
// left siren/valve (switch_as_x's other two target domains, alongside
// cover/fan/light/lock) out of handleGetDetails' dispatch until finding G1.
var helperEntityDomains = buildHelperEntityDomains()

func buildHelperEntityDomains() map[string]bool {
	m := make(map[string]bool, len(helperTypes))
	for _, meta := range helperTypes {
		for _, domain := range meta.validEntityDomains {
			m[domain] = true
		}
	}
	return m
}

// buildInputHelperTypesGroup returns metadata for the basic WS-backed input_* helpers.
func buildInputHelperTypesGroup() map[string]helperTypeMetadata {
	return map[string]helperTypeMetadata{
		"input_boolean": {
			platform:           "input_boolean",
			entityPrefix:       "input_boolean",
			supportedActions:   []string{"toggle"},
			requiredFields:     []string{},
			optionalFields:     []string{"icon", "initial"},
			validEntityDomains: []string{"input_boolean"},
		},
		"input_number": {
			platform:           "input_number",
			entityPrefix:       "input_number",
			supportedActions:   []string{"set"},
			requiredFields:     []string{"min", "max"},
			optionalFields:     []string{"icon", "step", "initial", "mode", "unit_of_measurement"},
			validEntityDomains: []string{"input_number"},
		},
		"input_text": {
			platform:           "input_text",
			entityPrefix:       "input_text",
			supportedActions:   []string{"set"},
			requiredFields:     []string{},
			optionalFields:     []string{"icon", "min", "max", "mode", "pattern", "initial"},
			validEntityDomains: []string{"input_text"},
		},
		"input_select": {
			platform:           "input_select",
			entityPrefix:       "input_select",
			supportedActions:   []string{"select", "set_options"},
			requiredFields:     []string{"options"},
			optionalFields:     []string{"icon", "initial"},
			validEntityDomains: []string{"input_select"},
		},
		"input_datetime": {
			platform:           "input_datetime",
			entityPrefix:       "input_datetime",
			supportedActions:   []string{"set"},
			requiredFields:     []string{},
			optionalFields:     []string{"icon", "has_date", "has_time", "initial"},
			validEntityDomains: []string{"input_datetime"},
		},
		"input_button": {
			platform:           "input_button",
			entityPrefix:       "input_button",
			supportedActions:   []string{"press"},
			requiredFields:     []string{},
			optionalFields:     []string{"icon"},
			validEntityDomains: []string{"input_button"},
		},
	}
}

// buildStateHelperTypesGroup returns metadata for the remaining WS-backed
// state helpers (counter/timer/schedule/group) plus the two base template_*
// helper types (template_sensor/template_binary_sensor - not to be confused
// with the newer template_* subtypes merged in via templateHelperTypes()).
func buildStateHelperTypesGroup() map[string]helperTypeMetadata {
	return map[string]helperTypeMetadata{
		"counter": {
			platform:           "counter",
			entityPrefix:       "counter",
			supportedActions:   []string{"increment", "decrement", "reset", "set"},
			requiredFields:     []string{},
			optionalFields:     []string{"icon", "initial", "step", "minimum", "maximum", "restore"},
			validEntityDomains: []string{"counter"},
		},
		"timer": {
			platform:           "timer",
			entityPrefix:       "timer",
			supportedActions:   []string{"start", "pause", "cancel", "finish", "change"},
			requiredFields:     []string{},
			optionalFields:     []string{"icon", "duration", "restore"},
			validEntityDomains: []string{"timer"},
		},
		"schedule": {
			platform:           "schedule",
			entityPrefix:       "schedule",
			supportedActions:   []string{"reload"},
			requiredFields:     []string{},
			optionalFields:     []string{"icon", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"},
			validEntityDomains: []string{"schedule"},
		},
		"group": {
			platform:           "group",
			entityPrefix:       "group",
			supportedActions:   []string{"add_entities", "remove_entities", "reload"},
			requiredFields:     []string{"entities"},
			optionalFields:     []string{"icon", "all", "group_type"},
			validEntityDomains: []string{"group"},
		},
		"template_sensor": {
			platform:           platformTemplate,
			entityPrefix:       "sensor",
			supportedActions:   []string{},
			requiredFields:     []string{"state"},
			optionalFields:     []string{"icon", "unit_of_measurement", "device_class", "state_class"},
			validEntityDomains: []string{"sensor"},
		},
		"template_binary_sensor": {
			platform:           platformTemplate,
			entityPrefix:       "binary_sensor",
			supportedActions:   []string{},
			requiredFields:     []string{"state"},
			optionalFields:     []string{"icon", "device_class", "delay_on", "delay_off"},
			validEntityDomains: []string{"binary_sensor"},
		},
	}
}

// buildSensorCalcHelperTypesGroup returns metadata for the Config Entry
// helpers that derive a sensor/binary_sensor from a single source entity.
func buildSensorCalcHelperTypesGroup() map[string]helperTypeMetadata {
	return map[string]helperTypeMetadata{
		"threshold": {
			platform:           "threshold",
			entityPrefix:       "binary_sensor",
			supportedActions:   []string{},
			requiredFields:     []string{attrEntityID},
			optionalFields:     []string{"icon", "lower", "upper", "hysteresis", "device_class"},
			validEntityDomains: []string{"binary_sensor"},
		},
		"derivative": {
			platform:           "derivative",
			entityPrefix:       "sensor",
			supportedActions:   []string{},
			requiredFields:     []string{"source"},
			optionalFields:     []string{"icon", "round", "time_window", "max_sub_interval", "unit_time", "unit_prefix"},
			validEntityDomains: []string{"sensor"},
		},
		"integral": {
			platform:           "integration",
			entityPrefix:       "sensor",
			supportedActions:   []string{"reset"},
			requiredFields:     []string{"source"},
			optionalFields:     []string{"icon", "method", "round", "max_sub_interval", "unit_time", "unit_prefix"},
			validEntityDomains: []string{"sensor"},
		},
		"utility_meter": {
			platform:           platformUtilityMeter,
			entityPrefix:       "sensor",
			supportedActions:   []string{"calibrate"},
			requiredFields:     []string{"source"},
			optionalFields:     []string{"icon", "cycle", "offset", "delta_values", "net_consumption", "periodically_resetting", "tariffs"},
			validEntityDomains: []string{"sensor", "select"},
			sourceEntities:     []sourceEntityConstraint{{field: "source", domains: []string{"sensor"}}},
		},
		"min_max": {
			platform:           platformMinMax,
			entityPrefix:       "sensor",
			supportedActions:   []string{},
			requiredFields:     []string{"entity_ids", "min_max_type"},
			optionalFields:     []string{"icon", "round_digits"},
			validEntityDomains: []string{"sensor"},
		},
	}
}

// buildSensorAggregateHelperTypesGroup returns metadata for the remaining
// Config Entry sensor/binary_sensor helpers (statistics, trend, random,
// filter, time-of-day).
func buildSensorAggregateHelperTypesGroup() map[string]helperTypeMetadata {
	return map[string]helperTypeMetadata{
		"statistics": {
			platform:           platformStatistics,
			entityPrefix:       "sensor",
			supportedActions:   []string{},
			requiredFields:     []string{attrEntityID},
			optionalFields:     []string{"icon", "state_characteristic", "sampling_size", "max_age", "percentile", "precision"},
			validEntityDomains: []string{"sensor"},
			sourceEntities:     []sourceEntityConstraint{{field: attrEntityID, domains: []string{"sensor", "binary_sensor"}}},
		},
		"trend": {
			platform:           platformTrend,
			entityPrefix:       "binary_sensor",
			supportedActions:   []string{},
			requiredFields:     []string{attrEntityID},
			optionalFields:     []string{"icon", "min_gradient", "min_samples", "sample_duration", "max_samples", "invert"},
			validEntityDomains: []string{"binary_sensor"},
			sourceEntities:     []sourceEntityConstraint{{field: attrEntityID, domains: []string{"sensor", "counter"}}},
		},
		"random_sensor": {
			platform:           platformRandom,
			entityPrefix:       "sensor",
			supportedActions:   []string{},
			requiredFields:     []string{},
			optionalFields:     []string{"icon", "minimum", "maximum"},
			validEntityDomains: []string{"sensor"},
		},
		"random_binary_sensor": {
			platform:           platformRandom,
			entityPrefix:       "binary_sensor",
			supportedActions:   []string{},
			requiredFields:     []string{},
			optionalFields:     []string{"icon"},
			validEntityDomains: []string{"binary_sensor"},
		},
		"filter": {
			platform:           platformFilter,
			entityPrefix:       "sensor",
			supportedActions:   []string{},
			requiredFields:     []string{attrEntityID, "filter"},
			optionalFields:     []string{"icon", "window_size", "radius", "time_constant", "lower_bound", "upper_bound", "precision"},
			validEntityDomains: []string{"sensor"},
			sourceEntities:     []sourceEntityConstraint{{field: attrEntityID, domains: []string{"sensor"}}},
		},
		"tod": {
			platform:           platformTod,
			entityPrefix:       "binary_sensor",
			supportedActions:   []string{},
			requiredFields:     []string{"after_time", "before_time"},
			optionalFields:     []string{"icon", "after_offset", "before_offset"},
			validEntityDomains: []string{"binary_sensor"},
		},
	}
}

// buildClimateHelperTypesGroup returns metadata for the climate/humidifier/
// switch_as_x Config Entry helpers.
func buildClimateHelperTypesGroup() map[string]helperTypeMetadata {
	return map[string]helperTypeMetadata{
		"generic_thermostat": {
			platform:         platformGenericThermostat,
			entityPrefix:     "climate",
			supportedActions: []string{},
			requiredFields:   []string{"heater_entity_id", "target_sensor_entity_id"},
			// slices.Clip drops the spare capacity append() leaves on a
			// full-literal slice, so a future in-place append elsewhere can't
			// silently share/mutate this backing array.
			optionalFields: slices.Clip(append(
				[]string{"icon", "ac_mode", "min_temp", "max_temp", "target_temp", "cold_tolerance", "hot_tolerance"},
				genericThermostatPresetFieldNames()...,
			)),
			validEntityDomains: []string{"climate"},
			sourceEntities: []sourceEntityConstraint{
				{field: "heater_entity_id", domains: []string{"switch", "fan"}},
				{field: "target_sensor_entity_id", domains: []string{"sensor"}, deviceClasses: []string{"temperature"}},
			},
		},
		"switch_as_x": {
			platform:           platformSwitchAsX,
			entityPrefix:       "light",
			supportedActions:   []string{},
			requiredFields:     []string{attrEntityID, "target_domain"},
			optionalFields:     []string{"icon", "invert"},
			validEntityDomains: []string{"cover", "fan", "light", "lock", "siren", "valve"},
			sourceEntities:     []sourceEntityConstraint{{field: attrEntityID, domains: []string{"switch"}}},
		},
		"generic_hygrostat": {
			platform:           platformGenericHygrostat,
			entityPrefix:       "humidifier",
			supportedActions:   []string{},
			requiredFields:     []string{"humidifier_entity_id", "target_sensor_entity_id"},
			optionalFields:     []string{"icon", "min_humidity", "max_humidity", "target_humidity", "dry_tolerance", "wet_tolerance", "device_class"},
			validEntityDomains: []string{"humidifier"},
			sourceEntities: []sourceEntityConstraint{
				{field: "humidifier_entity_id", domains: []string{"switch", "fan"}},
				{field: "target_sensor_entity_id", domains: []string{"sensor"}, deviceClasses: []string{"humidity"}},
			},
		},
	}
}

// buildHelperTypesRegistry returns the base helperTypeMetadata registry for
// all non-template-subtype helpers, merged with metadata for the
// template_* subtypes (see helpers_template_types.go).
func buildHelperTypesRegistry() map[string]helperTypeMetadata {
	m := map[string]helperTypeMetadata{}
	for _, group := range []map[string]helperTypeMetadata{
		buildInputHelperTypesGroup(),
		buildStateHelperTypesGroup(),
		buildSensorCalcHelperTypesGroup(),
		buildSensorAggregateHelperTypesGroup(),
		buildClimateHelperTypesGroup(),
	} {
		for typeName, meta := range group {
			m[typeName] = meta
		}
	}
	for typeName, meta := range templateHelperTypes() {
		m[typeName] = meta
	}
	return m
}

// allSupportedActions lists all valid actions for the helper_action tool.
var allSupportedActions = []string{
	"toggle", "set", "increment", "decrement", "reset",
	"start", "pause", "cancel", "finish", "change",
	"press", "select", "set_options", "reload",
	"add_entities", "remove_entities", "calibrate",
}

// allHelperTypeNames lists all valid helper types for the manage_helper create action (sorted).
var allHelperTypeNames = sortedHelperTypeNames()

// sortedHelperTypeNames returns the full, sorted list of helper type names -
// the base set plus the template_* subtype names (see helpers_template_types.go).
func sortedHelperTypeNames() []string {
	names := []string{
		"counter", "derivative", "filter", "generic_hygrostat", "generic_thermostat",
		"group", "input_boolean", "input_button", "input_datetime", "input_number",
		"input_select", "input_text", "integral", "min_max", "random_binary_sensor",
		"random_sensor", "schedule", "statistics", "switch_as_x", "template_binary_sensor",
		"template_sensor", "threshold", "timer", "tod", "trend", "utility_meter",
	}
	names = append(names, templateSubtypeNames()...)
	slices.Sort(names)
	return names
}
