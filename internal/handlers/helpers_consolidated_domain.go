package handlers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// checkSourceEntityDomain validates that every source entity referenced by a
// domain-restricted Config Entry helper (utility_meter, statistics, trend,
// filter, generic_thermostat, switch_as_x, generic_hygrostat) has the domain
// (and, where constrained, device_class) HA's config flow actually requires,
// failing with an actionable wrapper recipe instead of letting an opaque
// HA-side validation error through. A type may constrain more than one field
// (generic_thermostat and generic_hygrostat each constrain both their
// actuator field and target_sensor_entity_id); every constraint is checked,
// not just the first. The device_class check only fires when the domain
// already matches and the constraint declares deviceClasses (currently only
// generic_thermostat/generic_hygrostat's target_sensor_entity_id, which HA
// requires to carry device_class=temperature/humidity respectively, not just
// domain=sensor) - and it fetches the source entity's state to read that
// attribute, so a fetch failure degrades to the domain-only result already
// computed rather than failing the whole call, mirroring
// checkUpdateSourceEntityDomain's registry-lookup-failure convention.
func checkSourceEntityDomain(ctx context.Context, client homeassistant.Client, helperType string, constraints []sourceEntityConstraint, args map[string]any) error {
	var errs []error
	for _, constraint := range constraints {
		if len(constraint.domains) == 0 {
			continue // malformed constraint (should never happen - see sourceEntityConstraint's doc comment); nothing to validate against
		}
		sourceEntityID, _ := args[constraint.field].(string)
		if sourceEntityID == "" {
			continue // missing entirely - let the existing validateRequiredFields report it, don't duplicate that error
		}
		domain := extractDomain(sourceEntityID)
		if !slices.Contains(constraint.domains, domain) {
			msg := fmt.Sprintf(
				"%q field %q requires a %s.* entity, got %q (domain %q).",
				helperType, constraint.field, strings.Join(constraint.domains, "/"), sourceEntityID, domain,
			)
			// wrapperRecipeFor returns "" for a malformed sourceEntityID rather
			// than interpolating it into the recipe - see its doc comment.
			if recipe := wrapperRecipeFor(constraint, sourceEntityID); recipe != "" {
				msg += " " + recipe
			}
			errs = append(errs, errors.New(msg))
			continue
		}
		if err := checkSourceEntityDeviceClass(ctx, client, helperType, constraint, sourceEntityID); err != nil {
			errs = append(errs, err)
		}
	}
	// generic_thermostat/generic_hygrostat constrain two fields each - join
	// so a caller who gets both wrong sees both problems in one round-trip
	// instead of fixing one, retrying, and hitting the other.
	return errors.Join(errs...)
}

// checkSourceEntityDeviceClass returns an error if sourceEntityID's
// device_class doesn't match constraint.deviceClasses, or nil if the
// constraint declares no device_class requirement, the entity already
// matches, or the state fetch fails (degrades to unchecked - see
// checkSourceEntityDomain's doc comment).
func checkSourceEntityDeviceClass(ctx context.Context, client homeassistant.Client, helperType string, constraint sourceEntityConstraint, sourceEntityID string) error {
	if len(constraint.deviceClasses) == 0 {
		return nil
	}
	state, err := client.GetState(ctx, sourceEntityID)
	if err != nil {
		slog.WarnContext(ctx, "source-entity device_class validation skipped: state fetch failed",
			attrEntityID, sourceEntityID, "error", err)
		return nil //nolint:nilerr // fetch failure degrades to unchecked, see checkSourceEntityDomain's doc comment
	}
	deviceClass, _ := state.Attributes["device_class"].(string)
	if slices.Contains(constraint.deviceClasses, deviceClass) {
		return nil
	}
	msg := fmt.Sprintf(
		"%q field %q requires a %s.* entity with device_class %s, got %q (device_class %q).",
		helperType, constraint.field, strings.Join(constraint.domains, "/"), strings.Join(constraint.deviceClasses, "/"), sourceEntityID, deviceClass,
	)
	if recipe := wrapperRecipeFor(constraint, sourceEntityID); recipe != "" {
		msg += " " + recipe
	}
	return errors.New(msg)
}

// sourceConstrainedTypes indexes helperTypes entries that have at least one
// sourceEntityConstraint, keyed by their platform name. Used by
// checkUpdateSourceEntityDomain to resolve the real integration platform via
// the entity registry - ParseHelperEntityID (used elsewhere in handleUpdate)
// only recovers the entity DOMAIN (e.g. "sensor" for a statistics helper),
// which is not sufficient to look up helperTypes by key. All 7 currently
// constrained types have map key == platform, so today this index is a
// clean 1:1 - but that is NOT structurally guaranteed: helperTypes already
// has two entries sharing platformTemplate (template_sensor,
// template_binary_sensor), and if either one ever gains a sourceEntities
// entry, buildSourceConstrainedTypes below would silently keep whichever one
// Go's map iteration visits last. TestSourceConstrainedTypes_PlatformsAreUnique
// guards against that collision going unnoticed.
var sourceConstrainedTypes = buildSourceConstrainedTypes()

func buildSourceConstrainedTypes() map[string]helperTypeMetadata {
	result := make(map[string]helperTypeMetadata, len(helperTypes))
	for _, meta := range helperTypes {
		if len(meta.sourceEntities) > 0 {
			result[meta.platform] = meta
		}
	}
	return result
}

// updatableSourceEntities filters out any constraint whose field is the
// update-identifier field (see isUpdateIdentifierField). There is no
// caller-suppliable value behind that constraint on update. Validating it
// anyway would either vacuously pass (statistics/trend/filter, whose own
// domain always matches) or always fail (switch_as_x, whose own domain
// never matches "switch").
func updatableSourceEntities(constraints []sourceEntityConstraint) []sourceEntityConstraint {
	filtered := make([]sourceEntityConstraint, 0, len(constraints))
	for _, c := range constraints {
		if isUpdateIdentifierField(c.field) {
			continue
		}
		filtered = append(filtered, c)
	}
	return filtered
}

// updatableSourceEntityFields is the set of args keys any
// checkUpdateSourceEntityDomain call could possibly validate - every field
// name updatableSourceEntities(meta.sourceEntities) keeps, across every
// source-constrained type, built once from sourceConstrainedTypes so it can
// never drift from the constraint table. Lets checkUpdateSourceEntityDomain
// skip its entity-registry fetch entirely when the caller's update args
// touch none of these fields: checkSourceEntityDomain would return nil
// anyway in that case (it `continue`s past every constraint whose field is
// absent from args), so the short-circuit reaches the same answer without
// paying for a fetch - a real cost, since HybridClient.UpdateHelper does its
// own registry lookup right after via c.ws.GetEntityRegistry, which
// bypasses CachedClient entirely.
var updatableSourceEntityFields = buildUpdatableSourceEntityFields()

func buildUpdatableSourceEntityFields() map[string]bool {
	fields := make(map[string]bool)
	for _, meta := range sourceConstrainedTypes {
		for _, c := range updatableSourceEntities(meta.sourceEntities) {
			fields[c.field] = true
		}
	}
	return fields
}

func hasAnyUpdatableSourceEntityField(args map[string]any) bool {
	for field := range updatableSourceEntityFields {
		if _, present := args[field]; present {
			return true
		}
	}
	return false
}

// unguardedHelperDomains are the entity domains checkHelperOnlyDomain leaves
// alone: the WS-managed helper domains (input_*, counter, timer, schedule,
// group), where the entity domain is the helper platform itself, so a real
// integration has no entity there to collide with. Every other helperTypes
// entity domain is guarded. This and configEntryGroupDomains below are the only
// hand-maintained literals in this group; guardedHelperDomains is derived from
// this one plus helperTypes so it can't drift out of sync with a newly added
// helper type.
var unguardedHelperDomains = map[string]bool{
	"input_boolean": true, "input_number": true, "input_text": true, "input_select": true,
	"input_datetime": true, "input_button": true, "counter": true, "timer": true,
	"schedule": true, "group": true,
}

// guardedHelperDomains is the set of entity domains a real, non-helper
// integration can also create entities in (a Hue light is domain "light", a
// Hue temperature sensor is domain "sensor", a Zigbee plug is domain "switch").
// Derived from helperTypes' validEntityDomains minus unguardedHelperDomains, so
// a future helper type touching a new domain is automatically covered by
// checkHelperOnlyDomain without anyone having to remember to update this set
// by hand - the exact drift risk a hand-maintained list here would otherwise
// reopen.
var guardedHelperDomains = buildGuardedHelperDomains()

func buildGuardedHelperDomains() map[string]bool {
	m := map[string]bool{}
	for _, meta := range helperTypes {
		for _, domain := range meta.validEntityDomains {
			if !unguardedHelperDomains[domain] {
				m[domain] = true
			}
		}
	}
	return m
}

// configEntryGroupDomains are the guarded entity domains the config-entry
// "group" helper (sensor, binary_sensor, light, cover, fan, lock and switch
// groups) creates entities in; it mirrors the group types in
// entityDomainToGroupType (internal/homeassistant/hybrid_client.go) that are
// guarded here, which TestConfigEntryGroupDomains_CoverEveryGuardedGroupType
// pins. helperTypes["group"] only declares the legacy "group" entity domain, so
// this platform is not derivable from validEntityDomains and has to be allowed
// here explicitly.
var configEntryGroupDomains = []string{"sensor", "binary_sensor", "light", "cover", "fan", "lock", "switch"}

// helperPlatformsByDomain maps each of guardedHelperDomains to the set of real
// HA integration platforms allowed to own an entity there, derived from
// helperTypes' validEntityDomains so it can't drift (e.g. switch_as_x
// legitimately owns light.*/cover.*/.../valve.*, the 15 template_* subtypes
// each legitimately own exactly their own domain), plus the config-entry group
// platform for configEntryGroupDomains.
var helperPlatformsByDomain = buildHelperPlatformsByDomain()

func buildHelperPlatformsByDomain() map[string]map[string]bool {
	m := make(map[string]map[string]bool, len(guardedHelperDomains))
	for _, meta := range helperTypes {
		for _, domain := range meta.validEntityDomains {
			if !guardedHelperDomains[domain] {
				continue
			}
			if m[domain] == nil {
				m[domain] = map[string]bool{}
			}
			m[domain][meta.platform] = true
		}
	}
	for _, domain := range configEntryGroupDomains {
		if m[domain] == nil {
			m[domain] = map[string]bool{}
		}
		m[domain][platformGroup] = true
	}
	return m
}

// checkHelperOnlyDomain rejects an update/delete target entity when its
// domain is one of guardedHelperDomains and the entity registry's actual
// platform isn't one of the platforms helperPlatformsByDomain allows for that
// domain. Before this check, ParseHelperEntityID's domain-only match was the
// handlers' only gate: a real, non-helper entity sharing one of these domains
// (light.hue_office, a Zigbee switch.*, sensor.hue_temperature, ...) would
// reach client.UpdateHelper/DeleteHelper, which route any entity with a
// config_entry_id to an Options Flow submission against / deletion of THAT
// entity's real config entry - silently editing, reloading or removing a real
// integration instead of a helper. Unlike checkUpdateSourceEntityDomain, a
// registry fetch failure or a not-found entity hard-fails rather than
// degrading to an unchecked write: proceeding unchecked is exactly the gap
// this closes, so there is nothing safe to degrade to. That includes
// YAML-defined entities, which have no registry entry and no config entry to
// route to, so the write would not have worked on them anyway.
func checkHelperOnlyDomain(ctx context.Context, client homeassistant.Client, entityID, entityDomain string) error {
	allowed, gated := helperPlatformsByDomain[entityDomain]
	if !gated {
		return nil
	}
	entries, err := client.GetEntityRegistry(ctx)
	if err != nil {
		return fmt.Errorf("cannot verify %s is a helper entity: entity registry fetch failed: %w", entityID, err)
	}
	for _, entry := range entries {
		if entry.EntityID != entityID {
			continue
		}
		if allowed[entry.Platform] {
			return nil
		}
		return fmt.Errorf(
			"%s is not a helper entity - it belongs to the %q integration; manage_helper only manages helper-created entities",
			entityID, entry.Platform,
		)
	}
	return fmt.Errorf("cannot verify %s is a helper entity: entity not found in entity registry", entityID)
}

// checkUpdateSourceEntityDomain re-validates domain-constrained source
// fields on update (create-time validation alone left helpers with domain-
// constrained source fields updatable into a mismatched source with no
// preflight, since update never reused checkSourceEntityDomain). A registry lookup failure degrades to an
// unchecked update rather than blocking a legitimate edit, mirroring
// configWriteGuardError's "checked=false, proceed anyway" convention
// (yaml_defined.go:19-20) - unlike mergeCurrentHelperState's merge-fetch
// failure, skipping this check only skips a validation, not a data-loss risk.
//
// This fetch, checkHelperOnlyDomain's own fetch, and
// HybridClient.UpdateHelper's routing fetch immediately afterward are not
// deduplicated - up to three GetEntityRegistry round-trips per update.
// UpdateHelper's fetch goes through its internal c.ws.GetEntityRegistry
// (bypassing CachedClient by construction, the same way DeleteHelper's
// routing fetch does), so even routing this call through a caching client
// would not save that round-trip; checkHelperOnlyDomain's fetch only fires
// for the domains gated in helperPlatformsByDomain. Sharing one fetch
// across the handlers/homeassistant package boundary would mean threading
// entity-registry entries through the Client interface's UpdateHelper
// signature - a bigger interface change than the fetch cost justifies
// today; hasAnyUpdatableSourceEntityField already skips this particular
// fetch entirely for the common case where the update touches no
// source-constrained field.
func checkUpdateSourceEntityDomain(ctx context.Context, client homeassistant.Client, entityID string, args map[string]any) error {
	if !hasAnyUpdatableSourceEntityField(args) {
		return nil
	}
	entries, err := client.GetEntityRegistry(ctx)
	if err != nil {
		// Degrades to an unchecked update rather than blocking a legitimate
		// edit (see doc comment above), but a permanently-broken registry
		// fetch is otherwise indistinguishable from a passing check - log it
		// so the gap is at least visible.
		slog.WarnContext(ctx, "source-domain update validation skipped: entity registry fetch failed",
			attrEntityID, entityID, "error", err)
		return nil //nolint:nilerr // registry lookup failure degrades to an unchecked update, see doc comment above
	}
	for _, entry := range entries {
		if entry.EntityID != entityID {
			continue
		}
		meta, ok := sourceConstrainedTypes[entry.Platform]
		if !ok {
			return nil
		}
		return checkSourceEntityDomain(ctx, client, entry.Platform, updatableSourceEntities(meta.sourceEntities), args)
	}
	slog.WarnContext(ctx, "source-domain update validation skipped: entity not found in registry", attrEntityID, entityID)
	return nil
}

// resolveConfigEntryPlatformForMinMaxType resolves the real integration
// platform for entityID via the entity registry. It exists to gate
// min_max_type out of addExtendedConfigEntryFields for every config-entry
// helper type other than min_max: that builder is a one-size-fits-all
// update payload shared by template, threshold, group (sensor-domain),
// statistics, ... - none of which have a helperTypes key matching their
// entity domain, so they all reach buildConfigEntryUpdateConfig the same
// way min_max does. Without this check, a caller could pass min_max_type on
// e.g. a sensor-domain group update and silently rewrite its aggregation
// type, since HA's group CONF_TYPE enum is a superset of min_max's.
//
// Unlike checkUpdateSourceEntityDomain, a lookup failure here does NOT
// degrade to an unchecked update: that function only skips a validation on
// failure, but silently dropping min_max_type here would report the update
// as successful while discarding the one field the caller asked to change -
// the same class of risk mergeCurrentHelperState guards against for
// WebSocket helpers (see AGENTS.md's "Merge-fetch failure hard-fails the
// update" gotcha).
func resolveConfigEntryPlatformForMinMaxType(ctx context.Context, client homeassistant.Client, entityID string) (string, error) {
	entries, err := client.GetEntityRegistry(ctx)
	if err != nil {
		return "", fmt.Errorf("cannot verify min_max_type applies to %s: entity registry fetch failed: %w", entityID, err)
	}
	for _, entry := range entries {
		if entry.EntityID == entityID {
			return entry.Platform, nil
		}
	}
	return "", fmt.Errorf("cannot verify min_max_type applies to %s: entity not found in entity registry", entityID)
}

// wrapperRecipeFor returns an actionable next step for a source-domain
// mismatch, or "" if sourceEntityID is not a well-formed entity_id. The
// well-formedness check is enforced here, at the sink, rather than at each
// call site: wrapperRecipeFor interpolates sourceEntityID unescaped into a
// Jinja template string inside a ready-to-run manage_helper call, and a
// malformed value (e.g. containing "') }}{{ ") could otherwise turn an
// error message into a template-injection payload that an agent might
// copy-paste and execute. When "sensor" is an allowed domain, it's a
// ready-to-run manage_helper template_sensor wrapper recipe (manage_helper
// can create that type today) - and includes the constraint's device_class
// when one is required (e.g. generic_thermostat's target_sensor_entity_id
// needs device_class=temperature), since a wrapper without it would just
// trade this error for HA's device_class rejection. When "switch" is
// allowed instead, it's an honest pointer at the Home Assistant UI, since
// manage_helper cannot create a template switch wrapper yet - fabricating a
// manage_helper call for a helper type that doesn't exist would just trade
// one failure for another. Returns "" when neither applies - the caller's
// message already lists the allowed domains, and no better recipe exists.
func wrapperRecipeFor(constraint sourceEntityConstraint, sourceEntityID string) string {
	if ValidateEntityID(sourceEntityID) != nil {
		return ""
	}
	if slices.Contains(constraint.domains, platformSensorEntity) {
		deviceClass := ""
		if len(constraint.deviceClasses) > 0 {
			deviceClass = fmt.Sprintf(", device_class=%q", constraint.deviceClasses[0])
		}
		return fmt.Sprintf(
			`Wrap it first: manage_helper(action="create", type="template_sensor", id="<wrapper_id>", name="<Wrapper Name>", state="{{ states('%s') | float(0) }}", unit_of_measurement="<unit>", state_class="measurement"%s)`,
			sourceEntityID, deviceClass,
		)
	}
	if slices.Contains(constraint.domains, "switch") {
		return fmt.Sprintf(
			"manage_helper cannot create a template switch wrapper yet - create one via "+
				"Settings → Devices & Services → Helpers → Template → Switch in the Home "+
				"Assistant UI, with turn_on/turn_off calling input_boolean.turn_on/turn_off "+
				"on %s, then retry with the wrapper's entity_id",
			sourceEntityID,
		)
	}
	return ""
}
