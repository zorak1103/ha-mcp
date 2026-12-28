package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// TestHelperEntityDomains_SupersetOfOldDispatchList pins that
// helperEntityDomains (derived from every helperTypes entry's
// validEntityDomains) covers at least every domain the hand-maintained case
// list it replaced in handleGetDetails used to accept, plus every
// templateSubtypeDomains entry - proving the derived-set rewrite drops no
// previously-working domain.
func TestHelperEntityDomains_SupersetOfOldDispatchList(t *testing.T) {
	t.Parallel()

	oldExplicitList := []string{
		platformInputBoolean, platformInputNumber, platformInputText, platformInputSelect,
		platformInputDatetime, platformInputButton, platformGroup, platformSensorEntity,
		platformBinarySensorEntity, "climate", "humidifier", "select",
	}
	for _, domain := range oldExplicitList {
		if !helperEntityDomains[domain] {
			t.Errorf("helperEntityDomains[%q] = false, want true (was accepted by the old explicit case list)", domain)
		}
	}
	for domain := range templateSubtypeDomains {
		if !helperEntityDomains[domain] {
			t.Errorf("helperEntityDomains[%q] = false, want true (was accepted via templateSubtypeDomains)", domain)
		}
	}
	for _, domain := range []string{"siren", "valve"} {
		if !helperEntityDomains[domain] {
			t.Errorf("helperEntityDomains[%q] = false, want true (switch_as_x target domain, finding G1)", domain)
		}
	}
}

// =============================================================================
// Helper Type Metadata Tests
// =============================================================================

func TestHelperTypeMetadata(t *testing.T) {
	t.Parallel()

	expectedTypes := []string{
		"input_boolean", "input_number", "input_text", "input_select",
		"input_datetime", "input_button", "counter", "timer", "schedule",
		"group", "template_sensor", "template_binary_sensor", "threshold",
		"derivative", "integral",
	}

	for _, helperType := range expectedTypes {
		t.Run(helperType, func(t *testing.T) {
			t.Parallel()
			meta, ok := helperTypes[helperType]
			if !ok {
				t.Errorf("helperTypes missing entry for %q", helperType)
				return
			}
			if meta.platform == "" {
				t.Errorf("helperTypes[%q].platform is empty", helperType)
			}
		})
	}
}

// TestHelperTypeMetadata_SourceEntityFields asserts that exactly the 7 helper
// types with a source-entity domain constraint carry sourceEntityDomains and
// sourceEntityField, and every other helper type is left at the zero value.
// TestHelperTypeMetadata_SourceEntityConstraints asserts the exact set of
// domain-constrained source-entity fields per helper type, including both
// constraints on generic_thermostat/generic_hygrostat (actuator field AND
// target_sensor_entity_id) - a prior version of this test checked only the
// first constraint and would not have caught a missing second one. Also
// asserts every constraint has a non-empty field and non-empty domains list,
// since an empty field would silently look up args[""] at runtime.
// TestPerTypeUpdateExcludedFields_KeysAreKnownHelperTypes guards
// perTypeUpdateExcludedFields against silent drift: its keys are free
// strings, not tied to helperTypes by the type system, so a typo or a
// future rename of a helperTypes key would silently disable the exclusion -
// re-advertising an unrecoverable field as updatable and reintroducing the
// exact data-loss bug perTypeUpdateExcludedFields exists to prevent, with
// no compile error. This also catches the mirror mistake: an excluded field
// name that no longer appears in that type's required/optional fields (a
// stale exclusion left behind after the field itself was removed).
func TestPerTypeUpdateExcludedFields_KeysAreKnownHelperTypes(t *testing.T) {
	t.Parallel()

	for typeName, excluded := range perTypeUpdateExcludedFields {
		t.Run(typeName, func(t *testing.T) {
			t.Parallel()

			meta, ok := helperTypes[typeName]
			if !ok {
				t.Fatalf("perTypeUpdateExcludedFields has key %q, which is not a known helperTypes entry", typeName)
			}

			allFields := make(map[string]bool, len(meta.requiredFields)+len(meta.optionalFields))
			for _, f := range meta.requiredFields {
				allFields[f] = true
			}
			for _, f := range meta.optionalFields {
				allFields[f] = true
			}

			for field := range excluded {
				if !allFields[field] {
					t.Errorf("perTypeUpdateExcludedFields[%q] excludes field %q, which is not in helperTypes[%q]'s required/optional fields", typeName, field, typeName)
				}
			}
		})
	}
}

// TestSourceConstrainedTypes_PlatformsAreUnique guards
// buildSourceConstrainedTypes against a silent platform collision.
// sourceConstrainedTypes is keyed by platform, but helperTypes already has
// two entries sharing platformTemplate (template_sensor,
// template_binary_sensor) - harmless today since neither is constrained,
// but if either ever gains a sourceEntities entry, buildSourceConstrainedTypes
// would keep whichever one Go's random map iteration order visits last,
// silently and nondeterministically dropping the other's constraint. This
// test compares counts rather than iterating helperTypes and building a
// second index (which would just duplicate buildSourceConstrainedTypes'
// own logic and could share its bugs) - a real collision necessarily makes
// the counts diverge.
func TestSourceConstrainedTypes_PlatformsAreUnique(t *testing.T) {
	t.Parallel()

	constrainedTypeCount := 0
	for _, meta := range helperTypes {
		if len(meta.sourceEntities) > 0 {
			constrainedTypeCount++
		}
	}

	if constrainedTypeCount != len(sourceConstrainedTypes) {
		t.Errorf("helperTypes has %d source-constrained types but sourceConstrainedTypes has %d entries - "+
			"two constrained types share a platform name, so buildSourceConstrainedTypes silently dropped one",
			constrainedTypeCount, len(sourceConstrainedTypes))
	}
}

// TestSourceConstrainedTypes_AreAllConfigEntryFlow enforces the reachability
// invariant handleUpdate's comment asserts only in prose: no
// source-constrained helper type can reach the
// "ok && !RequiresConfigEntryFlow" merge branch, so
// checkUpdateSourceEntityDomain's skip on that branch is safe. If a future
// source-constrained type were ever added as a genuine WS helper (not a
// Config Entry Flow platform), this invariant would silently break and
// update-time domain validation would stop running for it, with no test
// failure pointing at the cause.
func TestSourceConstrainedTypes_AreAllConfigEntryFlow(t *testing.T) {
	t.Parallel()

	for name, meta := range helperTypes {
		if len(meta.sourceEntities) == 0 {
			continue
		}
		if !homeassistant.RequiresConfigEntryFlow(meta.platform) {
			t.Errorf("helperTypes[%q] has sourceEntities but platform %q is not a Config Entry Flow platform - "+
				"handleUpdate's merge branch (ok && !RequiresConfigEntryFlow) would reach this type, and its "+
				"skip of checkUpdateSourceEntityDomain on that branch assumes this can never happen",
				name, meta.platform)
		}
	}
}

func TestHelperTypeMetadata_SourceEntityConstraints(t *testing.T) {
	t.Parallel()

	want := map[string][]sourceEntityConstraint{
		"utility_meter": {{field: "source", domains: []string{"sensor"}}},
		"statistics":    {{field: "entity_id", domains: []string{"sensor", "binary_sensor"}}},
		"trend":         {{field: "entity_id", domains: []string{"sensor", "counter"}}},
		"filter":        {{field: "entity_id", domains: []string{"sensor"}}},
		"switch_as_x":   {{field: "entity_id", domains: []string{"switch"}}},
		"generic_thermostat": {
			{field: "heater_entity_id", domains: []string{"switch", "fan"}},
			{field: "target_sensor_entity_id", domains: []string{"sensor"}, deviceClasses: []string{"temperature"}},
		},
		"generic_hygrostat": {
			{field: "humidifier_entity_id", domains: []string{"switch", "fan"}},
			{field: "target_sensor_entity_id", domains: []string{"sensor"}, deviceClasses: []string{"humidity"}},
		},
	}

	for name, meta := range helperTypes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			wantConstraints := want[name] // nil for unconstrained types
			if !reflect.DeepEqual(meta.sourceEntities, wantConstraints) {
				t.Errorf("helperTypes[%q].sourceEntities = %+v, want %+v", name, meta.sourceEntities, wantConstraints)
			}
			for _, c := range meta.sourceEntities {
				if c.field == "" {
					t.Errorf("helperTypes[%q] has a sourceEntityConstraint with an empty field", name)
				}
				if len(c.domains) == 0 {
					t.Errorf("helperTypes[%q] sourceEntityConstraint %q has no domains", name, c.field)
				}
			}
		})
	}
}

// updatableFieldSentinel returns a type-appropriate probe value for field on
// helper type name, matching whatever Go type assertion the real update
// builder (buildHelperConfig for WS types, buildConfigEntryUpdateConfig for
// Config Entry types) performs on that args key. "initial" is the only name
// whose expected type varies by helper type (bool/float64/string/int-via-
// float64), so it's special-cased; every other name has one consistent type
// across every helper type that declares it.
func updatableFieldSentinel(name, field string) any {
	if field == "initial" {
		switch name {
		case "input_boolean":
			return true
		case "input_number", "counter":
			return float64(5)
		default: // input_text, input_select, input_datetime: string
			return "test-value"
		}
	}

	switch field {
	case "options", "entities", "tariffs", "entity_ids",
		"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday",
		"fan_speed_list":
		return []any{"probe"}
	case "has_date", "has_time", "restore", "all", "delta_values", "net_consumption",
		"periodically_resetting", "invert", "ac_mode",
		"code_arm_required", "verify_ssl", "backup", "specific_version":
		return true
	case "lower", "upper", "hysteresis", "min", "max", "step", "offset", "percentile",
		"min_gradient", "sample_duration", "min_temp", "max_temp", "target_temp",
		"cold_tolerance", "hot_tolerance", "min_humidity", "max_humidity",
		"target_humidity", "dry_tolerance", "wet_tolerance", "minimum", "maximum",
		"round", "time_window", "round_digits", "sampling_size", "precision",
		"min_samples", "max_samples", "delay_on", "delay_off",
		"radius", "time_constant", "lower_bound", "upper_bound",
		"speed_count",
		"away_temp", "eco_temp", "home_temp", "comfort_temp", "sleep_temp", "activity_temp":
		// argReader's num/integer/str readers all accept a float64 (str
		// coerces it to a decimal string), so one numeric sentinel exercises
		// every numeric-or-numeric-string field uniformly.
		return float64(1)
	case "disarm", "arm_away", "arm_custom_bypass", "arm_home", "arm_night", "arm_vacation",
		"trigger", "press", "open", "close", "stop", "set_position", "turn_on", "turn_off",
		"set_percentage", "install", "select_option", "lock", "unlock", "set_value",
		"set_level", "set_hs", "set_temperature", "start", "set_fan_speed", "pause",
		"return_to_base", "clean_spot", "locate":
		// An HA ActionSelector value: a single action object is enough to
		// exercise argReader.actionValue uniformly across every action field.
		return map[string]any{"action": "input_boolean.toggle"}
	default:
		// icon, state, source, unit_of_measurement, device_class, state_class,
		// unit_time, unit_prefix, method, group_type, mode, pattern, duration,
		// cycle, max_age, after_time, before_time, after_offset, before_offset,
		// heater_entity_id, target_sensor_entity_id, humidifier_entity_id,
		// target_domain, window_size (raw - accepts a string), and every
		// template subtype's plain-string/template field (position, level,
		// hs, temperature, code_format, lock_code_format, options_template,
		// event_type, event_types, percentage, url, in_zones, latitude,
		// longitude, location_accuracy, fan_speed, condition, humidity,
		// temperature_unit, forecast_daily, forecast_hourly, availability,
		// device_id, installed_version, latest_version, in_progress,
		// release_summary, release_url, title, update_percentage): every
		// remaining name is read as a plain string.
		return "test-value"
	}
}

// TestUpdatableFieldSentinel_AgreesWithTemplateFieldKind guards the drift
// risk in updatableFieldSentinel's hand-maintained case lists: for every
// arg name owned by a template subtype (or templateUniversalFields), the
// sentinel value's Go type must match what that field's templateFieldKind
// actually produces via argReader (tplAction -> map[string]any,
// tplNumber -> float64, tplBool -> bool, tplStringArray -> []any,
// tplTemplate/tplString -> string). A future template field added with a
// kind that doesn't match whichever hardcoded case list happens to catch
// its name would otherwise pass TestUpdatableFields_AreActuallyReadByUpdatePath
// for the wrong reason (or fail confusingly) instead of failing here with
// a precise, actionable mismatch.
func TestUpdatableFieldSentinel_AgreesWithTemplateFieldKind(t *testing.T) {
	t.Parallel()

	kindByArg := make(map[string]templateFieldKind)
	for _, subtype := range templateSubtypes {
		for _, f := range subtype.fields {
			kindByArg[f.arg] = f.kind
		}
	}
	for _, f := range templateUniversalFields {
		kindByArg[f.arg] = f.kind
	}

	for arg, kind := range kindByArg {
		got := updatableFieldSentinel("template_sensor", arg) // name is irrelevant except for "initial", which no template field uses
		switch kind {
		case tplAction:
			if _, ok := got.(map[string]any); !ok {
				t.Errorf("field %q has kind tplAction but sentinel returned %T, want map[string]any", arg, got)
			}
		case tplNumber:
			if _, ok := got.(float64); !ok {
				t.Errorf("field %q has kind tplNumber but sentinel returned %T, want float64", arg, got)
			}
		case tplBool:
			if _, ok := got.(bool); !ok {
				t.Errorf("field %q has kind tplBool but sentinel returned %T, want bool", arg, got)
			}
		case tplStringArray:
			if _, ok := got.([]any); !ok {
				t.Errorf("field %q has kind tplStringArray but sentinel returned %T, want []any", arg, got)
			}
		case tplTemplate, tplString:
			if _, ok := got.(string); !ok {
				t.Errorf("field %q has kind %v but sentinel returned %T, want string", arg, kind, got)
			}
		}
	}
}

// updateConfigKeyAliases now lives in production (helpers_config_builders_extended.go)
// so splitAppliedFields can use the same table these contract tests do.

// configKeyFor resolves the config key a field lands under for helper type
// name, delegating to the same production resolver splitAppliedFields uses
// (resolveUpdateConfigKey) rather than a second, hand-maintained per-type
// alias table. A hand-copied table here could disagree with
// resolveTemplateFieldsForDomain's domain-dependent renames (e.g. "state"
// -> value_template only for template_alarm_control_panel/template_switch,
// "open"/"close"/"stop"/"set_position" -> *_cover only for template_cover)
// without this test noticing - exactly the drift class this contract test
// exists to catch.
func configKeyFor(name, field string) string {
	return resolveUpdateConfigKey(helperTypes[name].entityPrefix, field)
}

// TestUpdatableFields_AreActuallyReadByUpdatePath asserts every field name
// updatableFieldNames() advertises as accepted on update is actually
// consumed by the real update builder - the property updateExcludedFields
// exists to make explicit. Without this, the generated per-type description
// in manage_helper's schema can silently drift from the update code (as it
// already had for "entity_id", "filter", and min_max's "type" - all three
// are excluded via updateExcludedFields, not just documented as such).
func TestUpdatableFields_AreActuallyReadByUpdatePath(t *testing.T) {
	t.Parallel()

	for name, meta := range helperTypes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fields := updatableFieldNames(name)
			args := make(map[string]any, len(fields))
			for _, field := range fields {
				args[field] = updatableFieldSentinel(name, field)
			}

			config := updateBuilderConfig(t, name, meta, args)

			for _, field := range fields {
				key := configKeyFor(name, field)
				if _, present := config[key]; !present {
					t.Errorf("field %q (config key %q) is listed as updatable for %q but was not read by the update builder - add it to perTypeUpdateExcludedFields or fix the builder", field, key, name)
				}
			}
		})
	}
}

// updateBuilderConfig runs args through the real update builder for helper
// type name (buildConfigEntryUpdateConfig for Config Entry platforms,
// buildHelperConfig for WS storage helpers) and returns the config it builds.
func updateBuilderConfig(t *testing.T, name string, meta helperTypeMetadata, args map[string]any) map[string]any {
	t.Helper()

	if homeassistant.RequiresConfigEntryFlow(meta.platform) {
		// Mirrors handleUpdate: buildConfigEntryUpdateConfig is called
		// with the entity DOMAIN (meta.entityPrefix), not the
		// helperTypes map key - that distinction matters for the
		// entity-domain gates in the update builder. meta.platform
		// is passed as the resolved min_max_type platform too - it's the
		// real integration platform for every entry here, same as what
		// resolveConfigEntryPlatformForMinMaxType would return.
		config, err := buildConfigEntryUpdateConfig(configEntryUpdateContext{entityDomain: meta.entityPrefix, minMaxPlatform: meta.platform}, args)
		if err != nil {
			t.Fatalf("buildConfigEntryUpdateConfig(%q, ...) returned error: %v", name, err)
		}
		return config
	}

	config, err := buildHelperConfig(name, "Test Name", args)
	if err != nil {
		t.Fatalf("buildHelperConfig(%q, ...) returned error: %v", name, err)
	}
	return config
}

// getDetailsShowsConfigKey reports whether the get_details JSON (details)
// shows the stored-config key for a helper of entityDomain with the stored
// value want: under the key itself or its "_template" form (the template
// readers render value templates that way), as friendly_name for "name",
// under the tool-facing arg name of a template field that maps to key, or -
// for a schedule weekday - inside details["schedule"]. Each candidate is
// searched at top level and inside details["configuration"]. Presence alone
// is not enough: buildHelperDetails always seeds entity_id, state and
// friendly_name, so a candidate only counts when its value renders (via
// fmt.Sprint, since builders store numbers as strings and JSON decodes
// numbers as float64) the same as want.
func getDetailsShowsConfigKey(details map[string]any, entityDomain, key string, want any) bool {
	wantText := fmt.Sprint(want)
	candidates := []string{key, key + "_template"}
	if key == "name" {
		candidates = append(candidates, "friendly_name")
	}
	fields := append(slices.Clone(resolveTemplateFieldsForDomain(entityDomain)), templateUniversalFields...)
	for _, f := range fields {
		if f.configKey() == key {
			candidates = append(candidates, f.arg, f.arg+"_template")
		}
	}

	scopes := []map[string]any{details}
	if cfg, ok := details["configuration"].(map[string]any); ok {
		scopes = append(scopes, cfg)
	}
	for _, scope := range scopes {
		for _, c := range candidates {
			if got, ok := scope[c]; ok && fmt.Sprint(got) == wantText {
				return true
			}
		}
	}

	if schedule, ok := details["schedule"].(map[string]any); ok && slices.Contains(scheduleWeekdays, key) {
		got, shown := schedule[key]
		return shown && fmt.Sprint(got) == wantText
	}
	return false
}

// pinGetDetailsExemptions lists (helper type -> updatable field) pairs that
// are intentionally NOT visible in get_details, each with its reason. It is
// empty on purpose: the property is that every field update can write is
// readable back, so an entry here must justify why a field is write-only.
var pinGetDetailsExemptions = map[string]map[string]string{}

// pinScheduleBlock is a well-formed schedule time block: the sentinel
// []any{"probe"} is not one, and get_details renders only parseable blocks.
func pinScheduleBlock() []any {
	return []any{map[string]any{"from": "09:00:00", "to": "17:00:00"}}
}

// pinHelperMock builds the mock client for a get_details pin run: the helper
// entity's state plus its stored config - config-entry platforms serve cfg as
// the (flat) options with icon in the entity registry entry, WS storage
// helpers serve cfg (plus its storage id) from GetHelperConfig.
func pinHelperMock(meta helperTypeMetadata, entityID string, cfg map[string]any) *UniversalMockClient {
	m := &UniversalMockClient{}
	// HA derives an entity's friendly_name from its stored name, so the mock
	// state carries the stored name (the "name" field is shown as
	// friendly_name). State stays "x", which no sentinel equals, so a state
	// template can't match the seeded top-level state by coincidence.
	friendlyName := "Test Name"
	if n, ok := cfg["name"].(string); ok {
		friendlyName = n
	}
	m.GetStateFn = func(context.Context, string) (*homeassistant.Entity, error) {
		return &homeassistant.Entity{
			EntityID:   entityID,
			State:      "x",
			Attributes: map[string]any{"friendly_name": friendlyName},
		}, nil
	}

	stored := make(map[string]any, len(cfg)+1)
	maps.Copy(stored, cfg)
	if homeassistant.RequiresConfigEntryFlow(meta.platform) {
		entry := homeassistant.EntityRegistryEntry{EntityID: entityID, Platform: meta.platform, ConfigEntryID: "pin"}
		if icon, ok := stored["icon"].(string); ok {
			entry.Icon = icon
			delete(stored, "icon")
		}
		m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return []homeassistant.EntityRegistryEntry{entry}, nil
		}
		m.GetConfigEntryOptionsFn = func(context.Context, string) (map[string]any, error) {
			return stored, nil
		}
		return m
	}

	stored["id"] = "pin_test"
	for _, day := range scheduleWeekdays {
		if _, ok := stored[day]; ok {
			stored[day] = pinScheduleBlock()
		}
	}
	m.GetHelperConfigFn = func(context.Context, string, string) (map[string]any, error) {
		return stored, nil
	}
	return m
}

// TestUpdatableFields_AreVisibleInGetDetails is issue #292's regression pin:
// for every helper type, each field manage_helper update can write must be
// readable back through get_details. It feeds the update builder's config back
// as the helper's stored config and asserts every updatable field shows up in
// the JSON output, so a field that update can write but get_details hides
// (like a template binary_sensor's delay_on inside an options section) fails
// here by name.
func TestUpdatableFields_AreVisibleInGetDetails(t *testing.T) {
	t.Parallel()

	for name, meta := range helperTypes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fields := updatableFieldNames(name)
			if len(fields) == 0 {
				t.Fatalf("helper type %q has no updatable fields, so the pin would pass vacuously", name)
			}
			args := make(map[string]any, len(fields))
			for _, field := range fields {
				args[field] = updatableFieldSentinel(name, field)
			}
			cfg := updateBuilderConfig(t, name, meta, args)

			entityID := meta.entityPrefix + ".pin_test"
			client := pinHelperMock(meta, entityID, cfg)

			h := NewConsolidatedHelperHandlers()
			result, err := h.handleManageHelper(context.Background(), client, map[string]any{
				"action":    "get_details",
				"entity_id": entityID,
				"format":    "json",
			})
			if err != nil {
				t.Fatalf("handleManageHelper(get_details) returned error: %v", err)
			}
			if result.IsError {
				t.Fatalf("handleManageHelper(get_details) returned an error result: %s", result.Content[0].Text)
			}
			var details map[string]any
			if err := json.Unmarshal([]byte(result.Content[0].Text), &details); err != nil {
				t.Fatalf("get_details JSON output is not an object: %v\n%s", err, result.Content[0].Text)
			}

			for _, field := range fields {
				if reason, exempt := pinGetDetailsExemptions[name][field]; exempt {
					t.Logf("field %q of %q exempt: %s", field, name, reason)
					continue
				}
				key := configKeyFor(name, field)
				want := cfg[key]
				if !homeassistant.RequiresConfigEntryFlow(meta.platform) && slices.Contains(scheduleWeekdays, key) {
					want = pinScheduleBlock() // pinHelperMock swapped in a parseable block
				}
				if !getDetailsShowsConfigKey(details, meta.entityPrefix, key, want) {
					t.Errorf("field %q (config key %q) is writable for %q but not visible in get_details JSON", field, key, name)
				}
			}
		})
	}
}

// reservedManageHelperArgNames are manage_helper's own top-level dispatch
// arguments. min_max shipped with a real bug caused by its per-instance
// "type" config field sharing the literal args key handleCreate already
// consumes to pick which helper type to build - buildMinMaxConfig always
// read back the already-consumed "min_max" selector instead of the
// caller's intended calculation. TestHelperTypes_NoReservedArgNameCollisions
// guards the class, not just that one instance: no helperTypes entry may
// declare a create-time field with one of these names. "entity_id" and
// "name" are deliberately excluded - both are legitimate create-time config
// fields for several types (e.g. threshold's monitored source, every
// Config Entry type's display name); "entity_id"'s distinct update-side
// collision (colliding with "which helper is being updated") is already
// guarded by isUpdateIdentifierField.
var reservedManageHelperArgNames = map[string]bool{
	"action": true,
	"type":   true,
	"id":     true,
}

// TestHelperTypes_NoReservedArgNameCollisions is a regression test for the
// reserved-arg-name-collision bug class: it fails if any helperTypes entry's requiredFields or
// optionalFields reuses a name manage_helper's own dispatcher already
// consumes from the same args map before a type-specific builder ever sees
// it. See reservedManageHelperArgNames' doc comment for why min_max's fix
// was renaming to min_max_type rather than special-casing the read.
func TestHelperTypes_NoReservedArgNameCollisions(t *testing.T) {
	t.Parallel()

	for name, meta := range helperTypes {
		for _, field := range append(append([]string{}, meta.requiredFields...), meta.optionalFields...) {
			if reservedManageHelperArgNames[field] {
				t.Errorf("helperTypes[%q] declares field %q, which collides with manage_helper's own top-level dispatch argument of the same name - rename it (see min_max_type, renamed from a colliding \"type\" field, for the precedent)", name, field)
			}
		}
	}
}
