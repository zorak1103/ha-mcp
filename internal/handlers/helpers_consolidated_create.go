package handlers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

func (h *ConsolidatedHelperHandlers) handleCreate(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	helperType, _ := args["type"].(string)
	if helperType == "" {
		return errorResult("type is required for create action"), nil
	}

	meta, ok := helperTypes[helperType]
	if !ok {
		return errorResult(fmt.Sprintf("invalid helper type: %s (valid types: %s)", helperType, strings.Join(allHelperTypeNames, ", "))), nil
	}

	if err := checkSourceEntityDomain(ctx, client, helperType, meta.sourceEntities, args); err != nil {
		return errorResult(err.Error()), nil
	}

	id, _ := args["id"].(string)
	if id == "" {
		return errorResult("id is required for create action"), nil
	}

	name, _ := args["name"].(string)
	if name == "" {
		return errorResult("name is required for create action"), nil
	}

	// Validate type-specific required fields
	if err := validateRequiredFields(helperType, meta, args); err != nil {
		return errorResult(err.Error()), nil
	}

	// Build config
	config, err := buildHelperConfig(helperType, name, args)
	if err != nil {
		return errorResult(err.Error()), nil
	}

	// Determine if this is a WebSocket helper or Config Entry Flow helper
	isWSHelper := !homeassistant.RequiresConfigEntryFlow(meta.platform)

	var entityID string
	if isWSHelper {
		entityID, err = h.createWSHelper(ctx, client, id, name, config, meta, helperType)
	} else {
		entityID, err = h.createConfigEntryHelper(ctx, client, id, name, config, meta, helperType)
	}

	return renderCreateResult(helperType, name, entityID, err), nil
}

// renderCreateResult builds the final MCP result for a helper create call,
// handling three outcomes uniformly: a hard failure (errorResult), a
// success where the helper exists but carries a warning (unclaimed fields
// via *homeassistant.PartialApplyError, or an unresolved entity_id via
// entityUnresolvedError - see createConfigEntryHelper), and a clean
// success.
func renderCreateResult(helperType, name, entityID string, err error) *mcp.ToolsCallResult {
	var successMsg string
	if entityID != "" {
		successMsg = fmt.Sprintf("%s '%s' created successfully as %s", formatHelperType(helperType), name, entityID)
	} else {
		// Config Entry resolution couldn't confirm the real entity_id in
		// time, and the platform (currently only switch_as_x) is one where
		// name-based prediction is known to be unreliable - see
		// entityUnresolvedError.
		successMsg = fmt.Sprintf("%s '%s' created successfully (entity_id could not be confirmed)", formatHelperType(helperType), name)
	}

	var partial *homeassistant.PartialApplyError
	var unresolved *entityUnresolvedError
	hasPartial := errors.As(err, &partial)
	hasUnresolved := errors.As(err, &unresolved)
	if hasPartial || hasUnresolved {
		// The helper (and, for a PartialApplyError, its config entry)
		// already exists on Home Assistant's side by this point - this
		// must be a SUCCESS result carrying a warning, not an error
		// result. IsError:true here would read as "nothing happened" and
		// risk a caller retrying create, which would duplicate the helper.
		var warnings []string
		if hasPartial {
			warnings = append(warnings, renderPartialApplyWarning(partial)+
				". The helper exists - do not retry create; use manage_helper update, or delete it."+
				lightColorTempHint(templateSubtypes[helperType].domain, partial.Fields))
		}
		if hasUnresolved {
			warnings = append(warnings, unresolved.Error())
		}
		return successResult(fmt.Sprintf("%s\nWARNING: %s", successMsg, strings.Join(warnings, " ")))
	}
	if err != nil {
		return errorResult(err.Error())
	}

	return successResult(successMsg)
}

// createWSHelper creates a WebSocket-based helper, using id to control entity slug.
func (h *ConsolidatedHelperHandlers) createWSHelper(
	ctx context.Context,
	client homeassistant.Client,
	id, name string,
	config map[string]any,
	meta helperTypeMetadata,
	helperType string,
) (string, error) {
	idSlug := slugifyName(id)
	nameSlug := slugifyName(name)
	needsUpdate := idSlug != nameSlug

	if needsUpdate {
		// Override config name with id to control entity slug
		config["name"] = id
	}

	helper := homeassistant.HelperConfig{
		Platform: meta.platform,
		ID:       id,
		Config:   config,
	}

	if err := client.CreateHelper(ctx, helper); err != nil {
		return "", fmt.Errorf("error creating %s: %w", helperType, err)
	}

	if needsUpdate {
		// Restore display name and re-send full config: HA requires all type-specific
		// mandatory fields (e.g. min/max for input_number, has_date/has_time for
		// input_datetime) even in update calls — a name-only payload is rejected.
		config["name"] = name
		updateConfig := homeassistant.HelperConfig{
			Platform: meta.platform,
			Config:   config,
		}
		if updateErr := client.UpdateHelper(ctx, id, updateConfig); updateErr != nil {
			return "", fmt.Errorf("%s created as %s.%s, but failed to set display name: %w",
				formatHelperType(helperType), meta.entityPrefix, idSlug, updateErr)
		}
	}

	return fmt.Sprintf("%s.%s", meta.entityPrefix, idSlug), nil
}

// createConfigEntryHelper creates a Config Entry Flow helper, using name for entity slug.
// If an icon is provided in config, it will be set via Entity Registry after creation.
func (h *ConsolidatedHelperHandlers) createConfigEntryHelper(
	ctx context.Context,
	client homeassistant.Client,
	id, name string,
	config map[string]any,
	meta helperTypeMetadata,
	helperType string,
) (string, error) {
	// Extract and REMOVE icon before creation
	// Config Entry Flow doesn't support icon in create flow
	icon, hasIcon := config["icon"].(string)
	if hasIcon {
		delete(config, "icon")
	}

	helper := homeassistant.HelperConfig{Platform: meta.platform, ID: id, Config: config}
	realEntityID, partialErr, err := h.createHelperEntityAllowingPartial(ctx, client, helper, helperType)
	if err != nil {
		return "", err
	}

	// CreateHelperEntity resolves the real id HA assigned via the entity
	// registry - authoritative when available. It returns "" when
	// resolution can't confirm an id in time (or for platforms it doesn't
	// apply to). Name-based prediction is structurally unable to get
	// switch_as_x right (HA derives that entity's name from the wrapped
	// source switch, not from any field this tool submits, #224), so it is
	// used as a fallback only for platforms where entityIDPredictable
	// reports it's safe.
	entityID := realEntityID
	if entityID == "" && entityIDPredictable(meta.platform) {
		entityID = predictConfigEntryEntityID(name, config, meta)
	}

	// Unresolved AND prediction unsafe: never report or write to a guessed
	// id - not even as informational text in the success message, since a
	// caller-controlled guess like <target_domain>.<slugified name> may
	// legitimately name an unrelated, pre-existing entity. Report it
	// instead via entityUnresolvedError; the helper still exists, so this
	// is a warning, not a failure.
	if entityID == "" {
		return "", errors.Join(partialErr, &entityUnresolvedError{helperType: helperType, iconRequested: hasIcon && icon != ""})
	}

	if hasIcon && icon != "" {
		return h.applyCreateIcon(ctx, client, entityID, icon, helperType, partialErr)
	}

	return entityID, partialErr
}

// createHelperEntityAllowingPartial calls CreateHelperEntity and separates a
// *homeassistant.PartialApplyError (the config entry already exists on
// Home Assistant's side - callers fall through to resolve/predict the
// entity id and apply the icon exactly as on a full success, instead of
// treating creation as never having happened) from a genuine failure (no
// entity to report on, so err is returned directly and callers must stop).
//
// partialErr is returned as a plain error, not the typed pointer: a nil
// *PartialApplyError boxed directly in the plain error return would be a
// non-nil interface holding a nil pointer (the classic Go typed-nil-in-
// interface trap) - a caller's `err != nil` check would then be true, and
// calling Error() on it would panic dereferencing the nil receiver.
func (h *ConsolidatedHelperHandlers) createHelperEntityAllowingPartial(
	ctx context.Context, client homeassistant.Client, helper homeassistant.HelperConfig, helperType string,
) (entityID string, partialErr, err error) {
	var partial *homeassistant.PartialApplyError
	realEntityID, createErr := client.CreateHelperEntity(configEntryResolveContext(ctx), helper)
	if createErr != nil {
		if !errors.As(createErr, &partial) {
			return "", nil, fmt.Errorf("error creating %s: %w", helperType, createErr)
		}
		partialErr = partial
	}
	return realEntityID, partialErr, nil
}

// applyCreateIcon sets the icon via Entity Registry on the entity created by
// createConfigEntryHelper. entityID is guaranteed non-empty here -
// createConfigEntryHelper returns early via entityUnresolvedError before
// ever reaching this call when resolution failed and prediction was unsafe
// for the platform (currently only switch_as_x, #224), so this never writes
// to a guessed id.
func (h *ConsolidatedHelperHandlers) applyCreateIcon(
	ctx context.Context, client homeassistant.Client, entityID, icon, helperType string, partialErr error,
) (string, error) {
	waitForEntityAppear(ctx, client, entityID)

	updateCfg := homeassistant.EntityRegistryUpdateConfig{Icon: &icon}
	if _, err := client.UpdateEntityRegistryEntry(ctx, entityID, updateCfg); err != nil {
		// Non-fatal: entity was created successfully, just couldn't set icon
		return entityID, errors.Join(partialErr, fmt.Errorf("%s created as %s, but failed to set icon: %w", formatHelperType(helperType), entityID, err))
	}

	return entityID, partialErr
}

// entityUnresolvedError signals a Config Entry helper was created
// successfully but its real entity_id could not be confirmed via the entity
// registry, and - because name-based prediction is unsafe for this platform
// (entityIDPredictable, currently only switch_as_x, #224) - neither the
// entity_id itself nor (when requested) its icon could be reported/applied.
// handleCreate renders this as a success result with an appended WARNING,
// the same as a *homeassistant.PartialApplyError, rather than as a failure:
// the helper genuinely exists.
type entityUnresolvedError struct {
	helperType    string
	iconRequested bool
}

func (w *entityUnresolvedError) Error() string {
	msg := fmt.Sprintf("%s created, but its entity_id could not be confirmed in time", formatHelperType(w.helperType))
	if w.iconRequested {
		msg += "; icon not applied"
	}
	return msg + "."
}

// entityIDPredictable reports whether a Config Entry platform's created
// entity_id can be derived from name via predictConfigEntryEntityID.
// switch_as_x cannot (#224): HA names the wrapper after the wrapped source
// switch, not from any field submitted to the flow, so the "prediction" is
// really just <target_domain>.<slugified name> - a caller-controlled guess
// that may legitimately name an unrelated, pre-existing entity. That makes
// it unsafe to use as an icon-update write target once we already know the
// guess can be wrong, so callers must skip prediction entirely for these
// platforms rather than use it as a lesser-confidence fallback.
func entityIDPredictable(platform string) bool {
	return platform != platformSwitchAsX
}

// configEntryResolveContext stamps the tool's configured wait onto ctx so
// CreateHelperEntity's entity-registry resolution honors HA_WAIT_TIMEOUT_MS
// instead of a hardcoded default. Each poll tick is a FULL entity-registry
// fetch (unlike a single-entity GetState poll), so the interval is floored
// at 500ms even when the configured wait is tuned tighter for fast
// single-entity waits elsewhere in the same create call.
func configEntryResolveContext(ctx context.Context) context.Context {
	cfg := pollerConfigFromContext(ctx)
	const minInterval = 500 * time.Millisecond
	cfg.PollInterval = max(cfg.PollInterval, minInterval)
	return homeassistant.WithEntityPollerConfig(ctx, cfg)
}

// predictConfigEntryEntityID guesses the entity_id a Config Entry helper
// create will produce, for use only when CreateHelperEntity's registry
// resolution couldn't confirm the real id in time. This is a best-effort
// fallback, not a source of truth - it cannot be correct for switch_as_x
// (see #224), whose real id HA derives from the wrapped source entity, not
// from name.
func predictConfigEntryEntityID(name string, config map[string]any, meta helperTypeMetadata) string {
	predictedSlug := slugifyName(name)
	prefix := meta.entityPrefix

	// Determine dynamic entity prefix for menu-based helpers
	switch meta.platform {
	case platformGroup:
		prefix = groupEntityPrefix(config)
	case platformRandom:
		// random helper creates sensor or binary_sensor based on type field
		if typeVal, ok := config["type"].(string); ok {
			prefix = typeVal
		}
	case platformSwitchAsX:
		// switch_as_x creates entity in target_domain
		if targetDomain, ok := config["target_domain"].(string); ok {
			prefix = targetDomain
		}
	}

	return fmt.Sprintf("%s.%s", prefix, predictedSlug)
}

// =============================================================================
// Validation Helpers
// =============================================================================

func validateRequiredFields(helperType string, meta helperTypeMetadata, args map[string]any) error {
	for _, field := range meta.requiredFields {
		if err := validateSingleField(field, helperType, args); err != nil {
			return err
		}
	}
	return nil
}

//nolint:gocyclo // Validation switch with many specific field types
func validateSingleField(field, helperType string, args map[string]any) error {
	switch field {
	case "options", "entities", "entity_ids":
		return validateNonEmptyArrayField(field, helperType, args)
	case "state":
		return validateNonEmptyStringField(field, "Jinja2 template", helperType, args)
	case configKeyEntityID:
		return validateNonEmptyStringField(field, "source entity", helperType, args)
	case "source":
		return validateNonEmptyStringField(field, "source sensor entity ID", helperType, args)
	case "min", "max":
		// Accept the same numeric-or-numeric-string values the config
		// builders coerce via argReader.num, so a required min/max isn't
		// rejected here only to have succeeded downstream.
		if _, ok := toFloat(args[field]); !ok {
			return fmt.Errorf("%s must be a number for %s", field, helperType)
		}
	default:
		// Presence-only: whether a present value is well-formed for this
		// field is the config builder's job (argReader reports a proper
		// type-mismatch error there). Every default-case field happens to
		// be string-typed today, but asserting to string here and treating
		// a failed assertion as "absent" would misreport "wrong type" as
		// "is required" - a lie, since the caller did supply it.
		if v, exists := args[field]; !exists || isSkippable(v) {
			return fmt.Errorf("%s is required for %s", field, helperType)
		}
	}
	return nil
}

// validateNonEmptyArrayField validates args[field] is a non-empty []any,
// the shape shared by options/entities/entity_ids - extracted to keep
// validateSingleField's cognitive complexity down.
func validateNonEmptyArrayField(field, helperType string, args map[string]any) error {
	arr, ok := args[field].([]any)
	if !ok {
		return fmt.Errorf("%s is required for %s and must be an array", field, helperType)
	}
	if len(arr) == 0 {
		return fmt.Errorf("%s must be a non-empty array for %s", field, helperType)
	}
	return nil
}

// validateNonEmptyStringField validates args[field] is a non-empty string,
// the shape shared by state/entity_id/source - extracted to keep
// validateSingleField's cognitive complexity down. description is the
// human-readable parenthetical each field's error message already used
// (e.g. "Jinja2 template", "source entity").
func validateNonEmptyStringField(field, description, helperType string, args map[string]any) error {
	s, _ := args[field].(string)
	if s == "" {
		return fmt.Errorf("%s (%s) is required for %s", field, description, helperType)
	}
	return nil
}

// slugifyName converts a name to a valid helper ID using the same logic as automation IDs.
func slugifyName(name string) string {
	return generateAutomationID(name)
}

// groupEntityPrefix derives the entity prefix for group helpers based on member entity domains.
// Returns the domain of the first member entity, or "group" as fallback.
func groupEntityPrefix(config map[string]any) string {
	if entities, ok := config["entities"].([]any); ok && len(entities) > 0 {
		if first, ok := entities[0].(string); ok {
			if idx := strings.Index(first, "."); idx > 0 {
				return first[:idx]
			}
		}
	}
	return "group"
}
