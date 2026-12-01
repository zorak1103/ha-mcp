package handlers

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// automationEntityPrefix is the entity ID domain prefix of automations.
const automationEntityPrefix = "automation."

// maxAutomationHints caps the "did you mean" candidates resolveAutomationEntityID names.
const maxAutomationHints = 3

// errAutomationNotFound marks a resolveAutomationEntityID failure where the list was read
// but nothing matched, as opposed to a failure to read the list at all.
var errAutomationNotFound = errors.New("automation not found")

// errAmbiguousAutomationMatch marks a resolveAutomationForWrite failure where the input equals
// the friendly name of more than one automation.
var errAmbiguousAutomationMatch = errors.New("ambiguous automation identifier")

// resolveAutomationTarget picks the automation a single-item action works on.
// automation_id is used as given when present, otherwise entity_id; callers keep
// their own downstream handling (normalize, GetAutomation, findAutomationByID).
//
// entity_id is only accepted as a target when it carries the "automation."
// prefix: on list the same argument filters by referenced entity, so a value
// such as "light.kitchen" must never silently fall back to filtering or to an
// alias search. When both arguments are given they must name the same
// automation, otherwise the call is rejected instead of silently picking one:
// a pair that agrees as strings is used as given without an API call, any other
// pair is decided by resolveAutomationPair and yields the real entity_id.
// A non-string value is rejected as well, because the server's type check lets
// a JSON number through for a string property. action and missingHint only
// shape the error texts; args stays the last parameter for the schema audit.
//
// The returned error result is non-nil exactly when target is empty.
func resolveAutomationTarget(ctx context.Context, client homeassistant.Client, action, missingHint string, args map[string]any) (target string, errResult *mcp.ToolsCallResult) {
	automationID, errMsg := stringArgValue("automation_id", args["automation_id"])
	if errMsg != "" {
		return "", errorResult(errMsg)
	}
	entityID, errMsg := stringArgValue(attrEntityID, args[attrEntityID])
	if errMsg != "" {
		return "", errorResult(errMsg)
	}

	if entityID != "" && !strings.HasPrefix(entityID, automationEntityPrefix) {
		return "", errorResult(fmt.Sprintf(
			"entity_id %q is not an automation: action=%s takes the automation as automation_id or entity_id 'automation.<id>'",
			entityID, action))
	}

	switch {
	case automationID != "" && entityID != "":
		if resolved, _ := normalizeAutomationID(automationID); resolved == entityID {
			return automationID, nil
		}
		target, err := resolveAutomationPair(ctx, client, automationID, entityID)
		if err != nil {
			return "", errorResult(err.Error())
		}
		return target, nil
	case automationID != "":
		return automationID, nil
	case entityID != "":
		return entityID, nil
	}

	msg := fmt.Sprintf("automation_id is required for %s action (or pass entity_id 'automation.<id>')", action)
	if missingHint != "" {
		msg += ". " + missingHint
	}
	return "", errorResult(msg)
}

// matchAutomationEntityID finds the automation input names exactly: its entity_id first (full or
// bare slug, case-insensitive like HA's own entity_id validation), then its config id
// (case-sensitive), so an entity slug wins over another automation's colliding config id. entityID is empty when nothing matches; hints then lists up to maxAutomationHints
// entity ids, in list order, whose friendly name contains the bare input case-insensitively.
// A hint is never a match: HA ignores service calls on unknown entity ids, so acting on a guess
// would report success for the wrong automation.
func matchAutomationEntityID(automations []homeassistant.Automation, input string) (entityID string, hints []string) {
	wantEntity, bare := normalizeAutomationID(input)
	for i := range automations {
		if strings.EqualFold(automations[i].EntityID, wantEntity) {
			return automations[i].EntityID, nil
		}
	}
	for i := range automations {
		if automations[i].ConfigID != "" && automations[i].ConfigID == bare {
			return automations[i].EntityID, nil
		}
	}

	needle := strings.ToLower(bare)
	for i := range automations {
		if len(hints) == maxAutomationHints {
			break
		}
		if strings.Contains(strings.ToLower(automations[i].FriendlyName), needle) {
			hints = append(hints, automations[i].EntityID)
		}
	}
	return "", hints
}

// resolveAutomationEntityID returns the real entity_id of the automation input names by entity_id,
// bare slug or config id (see matchAutomationEntityID). A list failure, context errors included,
// is returned as is; only an input that matches nothing wraps errAutomationNotFound.
func resolveAutomationEntityID(ctx context.Context, client homeassistant.Client, input string) (string, error) {
	automations, err := client.ListAutomations(ctx)
	if err != nil {
		return "", fmt.Errorf("listing automations: %w", err)
	}
	entityID, hints := matchAutomationEntityID(automations, input)
	if entityID != "" {
		return entityID, nil
	}
	return "", fmt.Errorf("%w: %s (matched against entity_id and config id)%s", errAutomationNotFound, input, automationHintSuffix(hints))
}

// errAutomationPairConflict marks a matchAutomationPair failure: automation_id and entity_id do not
// name the same automation, or one of them names none.
var errAutomationPairConflict = errors.New("automation_id conflicts with entity_id")

// matchAutomationPair decides a call that passes both automation_id and entity_id. Each side is
// matched with matchAutomationEntityID (entity_id, bare slug or config id; never a friendly name);
// when both name the same automation its real entity id is returned. Otherwise the error wraps
// errAutomationPairConflict and names what each side resolved to: the call must never fall back to
// either name, since that would act on the automation the caller may not have meant.
func matchAutomationPair(automations []homeassistant.Automation, automationID, entityID string) (string, error) {
	fromID, _ := matchAutomationEntityID(automations, automationID)
	fromEntity, _ := matchAutomationEntityID(automations, entityID)
	if fromID != "" && fromID == fromEntity {
		return fromID, nil
	}
	return "", automationPairConflictError(fmt.Sprintf(
		"automation_id %q (%s) conflicts with entity_id %q (%s): pass only one of them",
		automationID, pairSideLabel(fromID), entityID, pairSideLabel(fromEntity)))
}

// automationPairConflictError is matchAutomationPair's error: its text is the user-facing message
// alone (a %w prefix would repeat the sentinel's text), and it unwraps to errAutomationPairConflict.
type automationPairConflictError string

func (e automationPairConflictError) Error() string { return string(e) }

func (automationPairConflictError) Unwrap() error { return errAutomationPairConflict }

// pairSideLabel names what one side of an automation_id/entity_id pair resolved to.
func pairSideLabel(entityID string) string {
	if entityID == "" {
		return "no automation"
	}
	return entityID
}

// resolveAutomationPair lists the automations once and decides the pair with matchAutomationPair.
// A list failure means the pair cannot be verified: it is returned as an error that does not wrap
// errAutomationPairConflict.
func resolveAutomationPair(ctx context.Context, client homeassistant.Client, automationID, entityID string) (string, error) {
	automations, err := client.ListAutomations(ctx)
	if err != nil {
		return "", fmt.Errorf("cannot check automation_id %q against entity_id %q: listing automations: %w",
			automationID, entityID, err)
	}
	return matchAutomationPair(automations, automationID, entityID)
}

// automationHintSuffix renders matchAutomationEntityID's hints as the "; did you mean …?" tail
// of a not-found error, or "" when there are none.
func automationHintSuffix(hints []string) string {
	if len(hints) == 0 {
		return ""
	}
	return "; did you mean " + strings.Join(hints, ", ") + "?"
}

// matchAutomationFriendlyName returns the automations whose friendly name equals input
// case-insensitively, in list order. Unlike the hints it is an exact comparison.
func matchAutomationFriendlyName(automations []homeassistant.Automation, input string) []homeassistant.Automation {
	var matches []homeassistant.Automation
	for i := range automations {
		if automations[i].FriendlyName != "" && strings.EqualFold(automations[i].FriendlyName, input) {
			matches = append(matches, automations[i])
		}
	}
	return matches
}

// resolveAutomationForWrite returns the automation a write (update, patch, delete) targets.
// input must name it exactly: entity_id or bare slug, config id (see matchAutomationEntityID),
// or a friendly name that equals exactly one automation's, case-insensitively. A partial name is
// refused with errAutomationNotFound and its hints, a friendly name shared by several automations
// with errAmbiguousAutomationMatch listing all of them. A list or config fetch failure is
// returned as is and never falls back to a search: a write must not land on a guess. The result
// carries the listed ConfigID for automationWriteConfigID.
func resolveAutomationForWrite(ctx context.Context, client homeassistant.Client, input string) (*homeassistant.Automation, error) {
	automations, err := client.ListAutomations(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing automations: %w", err)
	}

	target, hints := matchAutomationEntityID(automations, input)
	if target == "" {
		byName := matchAutomationFriendlyName(automations, input)
		switch len(byName) {
		case 0:
			return nil, fmt.Errorf("%w: %s (matched against entity_id, config id and friendly name)%s",
				errAutomationNotFound, input, automationHintSuffix(hints))
		case 1:
			target = byName[0].EntityID
		default:
			names := make([]string, len(byName))
			for i := range byName {
				names[i] = fmt.Sprintf("%s (%s)", byName[i].FriendlyName, byName[i].EntityID)
			}
			return nil, fmt.Errorf("%w: %q matches %d automations: %s - use the exact entity_id",
				errAmbiguousAutomationMatch, input, len(byName), strings.Join(names, ", "))
		}
	}

	current, err := client.GetAutomation(ctx, strings.TrimPrefix(target, automationEntityPrefix))
	if err != nil {
		return nil, fmt.Errorf("getting automation %s: %w", target, err)
	}
	// A copy: the client (or its cache) may share the value it returned, so filling in the
	// identifiers in place would race between parallel calls.
	resolved := *current
	if resolved.EntityID == "" {
		resolved.EntityID = target
	}
	if resolved.ConfigID == "" {
		resolved.ConfigID = listedAutomationConfigID(automations, target)
	}
	return &resolved, nil
}

// listedAutomationConfigID returns the config id the listing reports for entityID, or "".
func listedAutomationConfigID(automations []homeassistant.Automation, entityID string) string {
	for i := range automations {
		if automations[i].EntityID == entityID {
			return automations[i].ConfigID
		}
	}
	return ""
}

// automationWriteConfigID returns the config id a REST write (update, patch, delete) to the
// automation resolveAutomationForWrite returned must use: its stored config's id, else its listed
// config id. It never derives one from the caller's input: that slug can be another automation's
// config id, so the write would land on it. An automation without either (YAML without an id) is
// refused, since the config API cannot address it.
func automationWriteConfigID(current *homeassistant.Automation) (string, error) {
	if current.Config != nil && current.Config.ID != "" {
		return current.Config.ID, nil
	}
	if current.ConfigID != "" {
		return current.ConfigID, nil
	}
	return "", fmt.Errorf("%s has no config id (defined in YAML without an id), so the config API cannot write it: "+
		"edit its source file, then reload automations", current.EntityID)
}
