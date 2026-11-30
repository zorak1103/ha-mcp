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

// resolveAutomationTarget picks the automation a single-item action works on.
// automation_id is used as given when present, otherwise entity_id; callers keep
// their own downstream handling (normalize, GetAutomation, findAutomationByID).
//
// entity_id is only accepted as a target when it carries the "automation."
// prefix: on list the same argument filters by referenced entity, so a value
// such as "light.kitchen" must never silently fall back to filtering or to an
// alias search. When both arguments are given they must name the same
// automation, otherwise the call is rejected instead of silently picking one.
// A non-string value is rejected as well, because the server's type check lets
// a JSON number through for a string property. action and missingHint only
// shape the error texts; args stays the last parameter for the schema audit.
//
// The returned error result is non-nil exactly when target is empty.
func resolveAutomationTarget(action, missingHint string, args map[string]any) (target string, errResult *mcp.ToolsCallResult) {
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
		if resolved, _ := normalizeAutomationID(automationID); resolved != entityID {
			return "", errorResult(fmt.Sprintf(
				"automation_id %q conflicts with entity_id %q: pass only one of them", automationID, entityID))
		}
		return automationID, nil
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
	hintSuffix := ""
	if len(hints) > 0 {
		hintSuffix = "; did you mean " + strings.Join(hints, ", ") + "?"
	}
	return "", fmt.Errorf("%w: %s (matched against entity_id and config id)%s", errAutomationNotFound, input, hintSuffix)
}
