package handlers

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

func (h *ConsolidatedHelperHandlers) handleUpdate(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	entityID, _ := args[attrEntityID].(string)
	if entityID == "" {
		return errorResult("entity_id is required for update action"), nil
	}

	if err := ValidateEntityID(entityID); err != nil {
		return errorResult(err.Error()), nil
	}

	// Extract entity domain and helper ID from entity_id. entityDomain is the
	// entity's domain (e.g. "sensor", "climate", "humidifier"), NOT the
	// integration platform name (e.g. "statistics", "generic_hygrostat") -
	// meta.platform and homeassistant.RequiresConfigEntryFlow below take the
	// latter. Conflating the two here was the root cause update's
	// source-domain check (checkUpdateSourceEntityDomain) had to work around.
	entityDomain, helperID := ParseHelperEntityID(entityID)
	if entityDomain == "" || helperID == "" {
		return errorResult(fmt.Sprintf("invalid entity_id format: %s (expected format: 'domain.object_id')", entityID)), nil
	}

	// Reject a same-domain entity that isn't actually a helper before doing
	// anything else - see checkHelperOnlyDomain's doc comment.
	if err := checkHelperOnlyDomain(ctx, client, entityID, entityDomain); err != nil {
		return errorResult(err.Error()), nil
	}

	// Determine helper type from entity domain
	// For most platforms, the helper type matches the entity domain
	// Special cases: sensor/binary_sensor could be template/threshold/derivative/integral/group
	helperType := entityDomain

	// Get metadata for validation
	meta, ok := helperTypes[helperType]

	// Re-validate domain-constrained source fields (utility_meter,
	// generic_thermostat, generic_hygrostat) before touching them - create's
	// checkSourceEntityDomain preflight doesn't cover update, which can
	// repoint the same fields at a mismatched entity and only surface HA's
	// opaque config-flow error. Skipped for genuine WebSocket helper types
	// (input_*, counter, timer, schedule, group): none of the 7
	// source-constrained types can ever reach this branch (their entities
	// live under sensor/binary_sensor/climate/humidifier/select, not under a
	// helperTypes key matching their own platform name), so paying a full
	// entity-registry fetch here on every input_boolean/counter/... update
	// would buy nothing.
	if !ok || homeassistant.RequiresConfigEntryFlow(meta.platform) {
		if err := checkUpdateSourceEntityDomain(ctx, client, entityID, args); err != nil {
			return errorResult(err.Error()), nil
		}
	}

	var config map[string]any
	var err error

	if ok {
		// The map key matching entityDomain ("ok") only tells us this entity
		// domain has metadata - it does NOT mean it's a WebSocket helper. See
		// buildKnownTypeUpdateConfig for why "group" must not take the merge path.
		config, err = buildKnownTypeUpdateConfig(ctx, client, entityID, helperType, meta, args)
	} else {
		// Unknown helper type (sensor/binary_sensor without metadata) - a
		// Config Entry Flow helper.
		config, err = buildUnknownTypeUpdateConfig(ctx, client, entityID, entityDomain, args)
	}
	if err != nil {
		return errorResult(err.Error()), nil
	}

	// Snapshot which keys actually made it into the built config BEFORE
	// calling UpdateHelper - client.UpdateHelper's config-entry path
	// (updateHelperViaOptionsFlow) deletes "icon"/"name" from this same map
	// in place after consuming them, so reading it afterwards would
	// misreport icon/name as never-applied even when they were (see
	// splitAppliedFields).
	appliedKeys := make(map[string]bool, len(config))
	for k := range config {
		appliedKeys[k] = true
	}

	// Create UpdateHelper request
	updateConfig := homeassistant.HelperConfig{
		Platform: entityDomain,
		Config:   config,
	}

	// Pass the FULL entity_id, not the stripped helperID: HybridClient.UpdateHelper
	// routes config-entry helpers (template, threshold, group, ...) to the Options
	// Flow REST API by matching the registry's full entity_id. A bare id never
	// matches, so the call silently falls through to the WS "<platform>/update"
	// command, which config-entry domains (sensor, binary_sensor, ...) don't have
	// and produces "unknown_command".
	var partial *homeassistant.PartialApplyError
	if updateErr := client.UpdateHelper(ctx, entityID, updateConfig); updateErr != nil {
		if !errors.As(updateErr, &partial) {
			return errorResult(fmt.Sprintf("error updating helper: %v", updateErr)), nil
		}
	}

	return successResult(renderUpdateResultMessage(entityID, entityDomain, args, appliedKeys, partial)), nil
}

// renderUpdateResultMessage renders handleUpdate's success text, folding
// in a *homeassistant.PartialApplyError as a WARNING rather than an error -
// split out of handleUpdate to keep its cognitive complexity down. A
// partial apply is still a successful result: the fields every options
// flow step DID accept have already been committed to Home Assistant.
func renderUpdateResultMessage(entityID, entityDomain string, args map[string]any, appliedKeys map[string]bool, partial *homeassistant.PartialApplyError) string {
	applied, ignored, skipped := splitAppliedFields(entityDomain, args, appliedKeys)
	if partial == nil {
		return updateSuccessMessage(entityID, applied, ignored, skipped)
	}

	// Every field every options flow step DID accept has already been
	// committed by this point - move the rejected ones OUT of "applied"
	// (they reached the locally-built payload, which is all
	// splitAppliedFields can see, but HA's options flow rejected them) and
	// into the WARNING appended below.
	rejectedConfigKeys := make(map[string]bool, len(partial.Fields))
	for _, key := range partial.Fields {
		rejectedConfigKeys[key] = true
	}
	var stillApplied []string
	for _, argName := range applied {
		key := resolveUpdateConfigKey(entityDomain, argName)
		if !rejectedConfigKeys[key] {
			stillApplied = append(stillApplied, argName)
		}
	}
	msg := updateSuccessMessage(entityID, stillApplied, ignored, skipped)
	return fmt.Sprintf("%s\nWARNING: %s.%s", msg, renderPartialApplyWarning(partial), lightColorTempHint(entityDomain, partial.Fields))
}

// updateSuccessMessage renders manage_helper update's success message,
// echoing which caller-supplied fields actually reached the payload sent to
// Home Assistant, and separately which ones the caller supplied but no
// builder ever read - a bare "updated successfully" left a caller unable
// to tell full application from a partial one, and echoing every
// non-dispatch arg name as "applied" unconditionally is wrong: manage_helper's
// own format/verbose output args, a typo'd field name, or a field silently
// dropped by a platform-specific gate like addGenericThermostatPresetFields
// would all be reported as successfully applied when nothing was ever sent
// for them. See splitAppliedFields for how the two lists are derived.
func updateSuccessMessage(entityID string, applied, ignored, skipped []string) string {
	if len(applied) == 0 && len(ignored) == 0 && len(skipped) == 0 {
		return fmt.Sprintf("Helper '%s' updated successfully", entityID)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Helper '%s' updated successfully", entityID)
	if len(applied) > 0 {
		sorted := append([]string{}, applied...)
		slices.Sort(sorted)
		fmt.Fprintf(&b, " (applied: %s)", homeassistant.BoundedFieldList(sorted))
	}
	if len(ignored) > 0 {
		sorted := append([]string{}, ignored...)
		slices.Sort(sorted)
		fmt.Fprintf(&b, " (ignored - not accepted by this helper type: %s)", homeassistant.BoundedFieldList(sorted))
	}
	if len(skipped) > 0 {
		sorted := append([]string{}, skipped...)
		slices.Sort(sorted)
		fmt.Fprintf(&b, " (ignored - no value supplied (null/empty): %s)", homeassistant.BoundedFieldList(sorted))
	}
	return b.String()
}

// renderPartialApplyWarning renders a *homeassistant.PartialApplyError's
// rejected fields for a manage_helper WARNING line, translating HA's
// config key names back to the caller's own arg names via
// argNamesForConfigKeys - updateConfigKeyAliases lives in this package,
// not internal/homeassistant, so the translation happens at this boundary
// rather than inside PartialApplyError.Error() itself.
func renderPartialApplyWarning(partial *homeassistant.PartialApplyError) string {
	argNames := argNamesForConfigKeys(partial.Fields)
	if partial.Op == homeassistant.PartialApplyUpdate {
		return fmt.Sprintf("field(s) %s were not accepted by any step of its options flow and have NOT been applied",
			homeassistant.BoundedFieldList(argNames))
	}
	return fmt.Sprintf("field(s) %s were not accepted by any step of the %s config flow and have NOT been applied",
		homeassistant.BoundedFieldList(argNames), partial.Platform)
}

// splitAppliedFields separates a caller's update args into fields that
// actually reached the payload sent to Home Assistant (present as a key in
// appliedKeys, a snapshot of the built config map taken before
// client.UpdateHelper runs) versus fields the caller supplied that no
// builder ever read (a typo, or a field belonging to a different helper
// type - e.g. generic_thermostat's preset fields on a non-climate helper,
// silently dropped by addGenericThermostatPresetFields' domain gate).
//
// appliedKeys must be snapshotted BEFORE client.UpdateHelper runs: for
// config-entry helpers, updateHelperViaOptionsFlow deletes "icon"/"name"
// from the same config map in place after using them, so reading config's
// keys after the call would misreport icon/name as ignored even when they
// were applied via the entity registry.
func splitAppliedFields(entityDomain string, args map[string]any, appliedKeys map[string]bool) (applied, ignored, skipped []string) {
	for name := range args {
		if updateDispatchOnlyArgNames[name] {
			continue
		}
		if isSkippable(args[name]) {
			// A null or empty-string value never reaches argReader's writers
			// (isSkippable short-circuits every str/num/strID/... method), so
			// it belongs in neither "applied" (nothing was sent for it,
			// even if a merged current value happens to share the config
			// key) nor "ignored - not accepted" (the field IS accepted;
			// the caller just supplied no value for it).
			skipped = append(skipped, name)
			continue
		}
		key := resolveUpdateConfigKey(entityDomain, name)
		if appliedKeys[key] {
			applied = append(applied, name)
		} else {
			ignored = append(ignored, name)
		}
	}
	return applied, ignored, skipped
}

// updateDispatchOnlyArgNames are manage_helper's own top-level dispatch/
// output args - never a helper config field, so splitAppliedFields must
// never classify them as applied or ignored regardless of which helper
// type is being updated.
var updateDispatchOnlyArgNames = map[string]bool{
	"action": true, "type": true, "id": true, attrEntityID: true,
	"format": true, "verbose": true,
}

// buildUnknownTypeUpdateConfig builds the update config for a helper whose
// entity domain has no helperTypes entry (sensor/binary_sensor/...) - these
// are always Config Entry Flow helpers, built as loose config rather than
// through a typed helperTypes-driven builder. Split out of handleUpdate to
// keep that function under the funlen limit.
//
// minMaxPlatform is resolved only when the caller actually supplied
// min_max_type, to avoid a registry fetch on every other config-entry
// update - and a mismatch here is a hard error, not a degraded skip: see
// resolveConfigEntryPlatformForMinMaxType's doc comment for why.
func buildUnknownTypeUpdateConfig(
	ctx context.Context, client homeassistant.Client, entityID, entityDomain string, args map[string]any,
) (map[string]any, error) {
	minMaxPlatform := ""
	if _, hasMinMaxType := args["min_max_type"]; hasMinMaxType {
		resolvedPlatform, err := resolveConfigEntryPlatformForMinMaxType(ctx, client, entityID)
		if err != nil {
			return nil, err
		}
		if resolvedPlatform != platformMinMax {
			return nil, fmt.Errorf(
				"min_max_type is only valid for min_max helpers; %s is a %s helper", entityID, resolvedPlatform,
			)
		}
		minMaxPlatform = resolvedPlatform
	}
	config, err := buildConfigEntryUpdateConfig(configEntryUpdateContext{
		entityDomain:   entityDomain,
		minMaxPlatform: minMaxPlatform,
	}, args)
	if err != nil {
		return nil, err
	}
	if err := checkDeviceTrackerUpdate(ctx, client, entityID, entityDomain, config); err != nil {
		return nil, err
	}
	return config, nil
}

// buildKnownTypeUpdateConfig builds the update config for a helperType that
// has an entry in helperTypes. See AGENTS.md's "Partial update merge" gotcha
// for why the merge gate below is !RequiresConfigEntryFlow(meta.platform)
// rather than helperTypes key presence (group is a helperTypes key but a
// Config Entry Flow platform, so it skips the merge).
//
// "threshold" and "derivative" are also Config Entry Flow platforms with map
// key == platform name, but unlike "group" they never even reach this
// function: their entities live under binary_sensor.*/sensor.*, so
// ParseHelperEntityID's platform for them is "binary_sensor"/"sensor" (not
// "threshold"/"derivative"), and handleUpdate's helperTypes[helperType]
// lookup misses entirely, routing them through buildConfigEntryUpdateConfig
// instead. "group" is the only type where a helperTypes key match still
// requires the Config-Entry-Flow branch below, because plain "group"
// entities keep their own domain as both their entity prefix and their map
// key.
func buildKnownTypeUpdateConfig(ctx context.Context, client homeassistant.Client, entityID, helperType string, meta helperTypeMetadata, args map[string]any) (map[string]any, error) {
	var updateName string
	effectiveArgs := args

	if homeassistant.RequiresConfigEntryFlow(meta.platform) {
		// Config Entry platform reached via the metadata branch: Options Flow
		// submission (see buildStepSubmission in internal/homeassistant/flow_steps.go)
		// already merges unchanged fields on the HA side, so no local merge
		// is needed here - args alone is the correct payload.
		updateName, _ = args["name"].(string)
	} else {
		// Known WebSocket helper type - merge current state so an update that
		// omits an optional/required field keeps its current value instead of
		// HA's <platform>/update resetting it to empty.
		merged, currentName, fetchErr := mergeCurrentHelperState(ctx, client, entityID, helperType, meta, args)
		if fetchErr != nil {
			return nil, fmt.Errorf(
				"cannot update %s: failed to read its current configuration (%w), and %s's update API replaces all fields (omitted fields would be reset to their defaults). %s",
				entityID, fetchErr, meta.platform, updateFetchFailureHint(fetchErr, entityID),
			)
		}
		effectiveArgs = merged
		if name, hasName := args["name"].(string); hasName && name != "" {
			updateName = name
		} else {
			updateName = currentName
		}
	}

	config, err := buildHelperConfig(helperType, updateName, effectiveArgs)
	if err != nil {
		return nil, err
	}

	// Remove name from config unless the caller supplied one or the merge
	// found a current friendly_name to preserve (buildHelperConfig adds an
	// empty name by default).
	if updateName == "" {
		delete(config, "name")
	}

	return config, nil
}

// mergeCurrentHelperState fetches entity_id's current stored config and
// merges its fields with the caller's args, so an update omitting an
// optional/required field keeps the current value instead of HA resetting
// it to empty. Filters strictly to updatableFieldNames(typeName).
//
// fetchErr is non-nil when the fetch itself failed - the caller must fail
// the update rather than proceed with a partial payload; see AGENTS.md's
// "Merge-fetch failure hard-fails the update" gotcha for why this is NOT
// the configWriteGuardError "checked=false, proceed anyway" convention.
func mergeCurrentHelperState(ctx context.Context, client homeassistant.Client, entityID, typeName string, meta helperTypeMetadata, args map[string]any) (merged map[string]any, currentName string, fetchErr error) {
	merged = make(map[string]any)
	fields := updatableFieldNames(typeName)

	current, err := client.GetHelperConfig(ctx, meta.platform, entityID)
	if err != nil {
		return nil, "", err
	}
	for _, field := range fields {
		if v, exists := current[field]; exists && v != nil {
			merged[field] = v
		}
	}
	// GetHelperConfig's map is "<platform>/list"'s raw stored entry, which
	// includes "name" - unlike GetState's Attributes, name isn't itself in
	// updatableFieldNames() (it's not a create/update field, it's passed as
	// buildHelperConfig's separate name argument). Without this, an update
	// omitting "name" would delete it from the payload and HA's
	// "<platform>/update" (every WS helper platform requires "name") would
	// reject the call.
	if name, exists := current["name"].(string); exists && name != "" {
		currentName = name
	}

	// Caller-supplied values always win, EXCEPT: the two "leave unset"
	// spellings argReader itself treats identically (see isSkippable) - an
	// explicit JSON null, and an empty string, since this API has no "clear
	// this field" spelling and letting either through would overwrite a good
	// merged value with one that argReader.str/num/etc. then silently skips
	// writing into the built config; and any field isUpdateExcludedField
	// reports for typeName - perTypeUpdateExcludedFields exists precisely to
	// stop a field from reaching the update payload, and a caller naming it
	// directly here must not be a back door around that, the same as the
	// first loop already refuses to reintroduce it from stored config.
	for k, v := range args {
		if isSkippable(v) || isUpdateExcludedField(typeName, k) {
			continue
		}
		merged[k] = v
	}

	return merged, currentName, nil
}

// updateFetchFailureHint gives an actionable next step for a failed
// mergeCurrentHelperState fetch. When the failure is specifically
// homeassistant.ErrHelperNotFoundInStorage, the two known causes are a
// YAML-defined helper (never registered in storage) or one renamed via the
// entity registry after creation (storage keeps the id assigned at
// creation, so it desyncs from the object_id the lookup uses) - matched via
// errors.Is rather than message text so an unrelated transport error whose
// text happens to contain "not found" doesn't get misattributed to either.
func updateFetchFailureHint(fetchErr error, entityID string) string {
	if errors.Is(fetchErr, homeassistant.ErrHelperNotFoundInStorage) {
		return fmt.Sprintf(
			"%s was not found among storage-managed helpers of this type. Either it was defined in "+
				"configuration.yaml rather than created via manage_helper or the HA UI (edit the YAML file "+
				"directly and reload instead), or its entity_id was renamed via the entity registry after "+
				"creation (retry using the entity's original entity_id, or recreate it).",
			entityID,
		)
	}
	return "Retry, or verify the entity exists."
}

// configEntryUpdateContext groups the two platform-identifying strings needed
// to build a config-entry helper's update payload. Both entityDomain and
// minMaxPlatform are plain strings with unrelated meanings (the entity's HA
// domain vs. a resolved min_max integration platform, only ever non-empty
// when the caller supplied min_max_type) - as adjacent positional parameters
// of the same type they were silently transposable at any call site with no
// compiler error. Named fields close that off.
type configEntryUpdateContext struct {
	entityDomain   string
	minMaxPlatform string
}

// buildConfigEntryUpdateConfig builds a loose config for Config Entry helper
// updates. Extracts all recognized Config Entry fields from args.
//
// Deliberately never reads "entity_id" - see isUpdateIdentifierField for why
// it's the tool's own "which helper are we updating" identifier, not a
// per-platform config value. Forwarding it once silently overwrote e.g. a
// threshold's monitored entity with the helper's own id (see AGENTS.md's
// "buildConfigEntryUpdateConfig leaked entity_id" gotcha).
//
//nolint:gocyclo // Routing to type-specific builders requires switch over all helper types
func buildConfigEntryUpdateConfig(entryCtx configEntryUpdateContext, args map[string]any) (map[string]any, error) {
	config := make(map[string]any)
	r := newArgReader(config, args)

	// Common fields
	r.str("name")
	r.str("icon")

	// Template helper fields
	r.str("state")
	r.strID("source")
	r.str("unit_of_measurement")
	// device_class is skipped here for template subtype domains whose
	// OPTIONS_FLOW schema doesn't declare it (issue #206) - most of the 15
	// don't (see perTypeUpdateExcludedFields' doc comment); template_number
	// is the one exception, and deviceClassSupportedOnTemplateUpdate is what
	// lets it through while still excluding the other 14. Reading it here
	// unconditionally for every template domain, as an earlier version of
	// this fix did, made splitAppliedFields report a caller-supplied
	// device_class as "applied" for those 14 even though no options flow
	// step ever accepted it.
	if deviceClassSupportedOnTemplateUpdate(entryCtx.entityDomain) {
		r.str("device_class")
	}
	r.str("state_class")

	// Threshold helper fields
	r.num("lower")
	r.num("upper")
	r.num("hysteresis")

	// Derivative/Integral helper fields. time_window is read here as a
	// plain string, but internal/homeassistant's isDurationField reinterprets
	// it by name and converts it to a duration dict before submission - a
	// new duration-shaped field added here must also be added to that list.
	r.integer("round")
	r.str("time_window")
	r.strOrClear("max_sub_interval")
	r.str("unit_time")
	r.str("unit_prefix")
	r.str("method")

	// Group helper fields
	r.anySlice("entities")
	r.boolean("all")
	r.str("group_type")

	// Template binary sensor fields. delay_on/delay_off are read here as
	// plain strings but reinterpreted as durations by name in
	// internal/homeassistant's isDurationField - see the time_window
	// comment above.
	r.str("delay_on")
	r.str("delay_off")

	if err := r.err(); err != nil {
		return nil, err
	}

	// Add fields for extended helper types
	if err := addExtendedConfigEntryFields(config, args, entryCtx); err != nil {
		return nil, err
	}

	return config, nil
}
