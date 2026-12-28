// Package handlers provides MCP tool handlers for Home Assistant operations.
package handlers

import (
	"encoding/json"
	"fmt"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// ReferencePath is a single location where an entity ID appears in a config,
// expressed as an RFC 6901 JSON Pointer path with a compact action context label.
type ReferencePath struct {
	Path    string `json:"path"`
	Context string `json:"context,omitempty"`
}

// collectEntityPaths recursively walks node looking for string leaves and
// entity ID map keys that name entityID as a whole ID (entityIDOccursIn: the value
// itself, a comma-separated list, a template) and returns the RFC 6901 pointer path to each match, rooted
// at prefix. Map keys are visited in sorted order for deterministic output.
func collectEntityPaths(node any, entityID, prefix string) []string {
	return collectMatchPaths(node, prefix, func(s string) bool { return entityIDOccursIn(s, entityID) })
}

// referencesEntity reports whether node names entityID anywhere. It is defined by
// collectEntityPaths, so usage, paths and excerpts of a reference always agree.
func referencesEntity(node any, entityID string) bool {
	return len(collectEntityPaths(node, entityID, "")) > 0
}

// collectSectionReferencePaths collects all ReferencePaths for an entity_id
// within a top-level section array (triggers, conditions, actions, sequence).
// Each top-level step that contains the entity yields one ReferencePath per match,
// all sharing the step-level context label.
func collectSectionReferencePaths(section []any, sectionName, kind, entityID string) []ReferencePath {
	var result []ReferencePath
	for i, item := range section {
		stepPrefix := fmt.Sprintf("/%s/%d", sectionName, i)
		paths := collectEntityPaths(item, entityID, stepPrefix)
		if len(paths) == 0 {
			continue
		}
		// Derive context from the top-level step node.
		ctx := ""
		if stepMap, ok := item.(map[string]any); ok {
			ctx = referencePathContext(kind, stepMap)
		}
		for _, p := range paths {
			result = append(result, ReferencePath{Path: p, Context: ctx})
		}
	}
	return result
}

// collectAutomationReferencePaths collects all ReferencePaths for an entity_id
// across all three sections of an AutomationConfig (triggers, conditions, actions).
func collectAutomationReferencePaths(config *homeassistant.AutomationConfig, entityID string) []ReferencePath {
	var paths []ReferencePath
	paths = append(paths, collectSectionReferencePaths(config.Triggers, "triggers", "trigger", entityID)...)
	paths = append(paths, collectSectionReferencePaths(config.Conditions, "conditions", "condition", entityID)...)
	paths = append(paths, collectSectionReferencePaths(config.Actions, "actions", "action", entityID)...)
	return paths
}

// used_in and excerpt section names of the config parts outside the step lists.
const (
	usedInVariables        = "variables"
	usedInTriggerVariables = "trigger_variables"
	usedInFields           = "fields"
	usedInBlueprintInput   = "blueprint_input"
)

// configSection is one searched part of a config. The step lists (triggers,
// conditions, actions, sequence) have no name.
type configSection struct {
	name  string // used_in and excerpt section name
	path  string // RFC 6901 pointer to value
	value any
}

// unmodeledSections holds the searched config keys that AutomationConfig and
// ScriptConfig do not model. HA returns use_blueprint only for a blueprint it
// could not expand; a working one arrives expanded into the modeled keys.
type unmodeledSections struct {
	TriggerVariables any `json:"trigger_variables"`
	UseBlueprint     any `json:"use_blueprint"`
}

// decodeUnmodeledSections reads them from a config's SourceJSON. source is nil
// for a config built in code, which has none of these keys.
func decodeUnmodeledSections(source []byte) unmodeledSections {
	var u unmodeledSections
	if len(source) > 0 {
		_ = json.Unmarshal(source, &u) // cannot fail: the config was decoded from source
	}
	return u
}

func (u unmodeledSections) blueprintInput() configSection {
	ref, _ := u.UseBlueprint.(map[string]any)
	return configSection{usedInBlueprintInput, "/" + blueprintRefKey + "/input", ref["input"]}
}

// automationSections returns the searched parts of config outside its step lists.
func automationSections(config *homeassistant.AutomationConfig) []configSection {
	unmodeled := decodeUnmodeledSections(config.SourceJSON())
	return []configSection{
		{usedInVariables, "/variables", config.Variables},
		{usedInTriggerVariables, "/trigger_variables", unmodeled.TriggerVariables},
		unmodeled.blueprintInput(),
	}
}

// scriptSections is automationSections for a script.
func scriptSections(config *homeassistant.ScriptConfig) []configSection {
	return []configSection{
		{usedInVariables, "/variables", config.Variables},
		{usedInFields, "/fields", config.Fields},
		decodeUnmodeledSections(config.SourceJSON()).blueprintInput(),
	}
}

// searchedAutomationSections returns every searched part of config: the step lists
// and automationSections.
func searchedAutomationSections(config *homeassistant.AutomationConfig) []configSection {
	return append([]configSection{
		{path: "/triggers", value: config.Triggers},
		{path: "/conditions", value: config.Conditions},
		{path: "/actions", value: config.Actions},
	}, automationSections(config)...)
}

// searchedScriptSections is searchedAutomationSections for a script.
func searchedScriptSections(config *homeassistant.ScriptConfig) []configSection {
	return append([]configSection{
		{path: "/sequence", value: config.Sequence},
	}, scriptSections(config)...)
}

// sectionReferences collects what the sections contribute to a reference to
// entityID: the names of those that name it, every matching path and one excerpt
// per such section.
func sectionReferences(sections []configSection, entityID string) (usedIn []string, paths []ReferencePath, excerpts []UsageExcerpt) {
	for _, sec := range sections {
		found := collectEntityPaths(sec.value, entityID, sec.path)
		if len(found) == 0 {
			continue
		}
		usedIn = append(usedIn, sec.name)
		for _, p := range found {
			paths = append(paths, ReferencePath{Path: p})
		}
		excerpts = append(excerpts, UsageExcerpt{Section: sec.name, Summary: "references " + entityID})
	}
	return usedIn, paths, excerpts
}

// referencePathContext returns a compact context label for a top-level config step.
// kind is "action", "trigger", or "condition".
func referencePathContext(kind string, step map[string]any) string {
	switch kind {
	case "action":
		if svc, ok := step["action"].(string); ok {
			return "action: " + svc
		}
		if svc, ok := step["service"].(string); ok {
			return "action: " + svc
		}
		if _, ok := step["choose"]; ok {
			return "action: choose"
		}
		if _, ok := step["if"]; ok {
			return "action: if/then"
		}
		return "action"
	case "trigger":
		if p, ok := step["platform"].(string); ok {
			return "trigger: " + p
		}
		if p, ok := step["trigger"].(string); ok {
			return "trigger: " + p
		}
		return "trigger"
	case "condition":
		if c, ok := step["condition"].(string); ok {
			return "condition: " + c
		}
		return "condition"
	}
	return kind
}
