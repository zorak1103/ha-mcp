package handlers

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/handlers/formatter"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// EntityDependencies represents all dependencies of an automation or script.
type EntityDependencies struct {
	EntityID     string                `json:"entity_id"`
	FriendlyName string                `json:"friendly_name,omitempty"`
	Type         string                `json:"type"` // "automation" or "script"
	Dependencies *DependencyCategories `json:"dependencies"`
	Summary      string                `json:"summary"`

	// configMissing: HA returned no config, so empty Dependencies do not mean "none".
	configMissing bool
}

// DependencyCategories organizes dependencies by their role.
type DependencyCategories struct {
	Triggers   []DependencyEntry `json:"triggers,omitempty"`
	Conditions []DependencyEntry `json:"conditions,omitempty"`
	Actions    []DependencyEntry `json:"actions,omitempty"`
	Variables  []string          `json:"variables,omitempty"`
	Areas      []string          `json:"areas,omitempty"`
	Devices    []string          `json:"devices,omitempty"`
	Services   []string          `json:"services,omitempty"`
}

// DependencyEntry represents a single dependency.
type DependencyEntry struct {
	EntityID    string `json:"entity_id"`
	Type        string `json:"type,omitempty"`        // e.g., "state", "numeric_state", "time"
	Description string `json:"description,omitempty"` // Human-readable description
}

func (h *AnalysisHandlers) handleGetEntityDependencies(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	entityID, ok := args[attrEntityID].(string)
	if !ok || entityID == "" {
		return &mcp.ToolsCallResult{
			Content: []mcp.ContentBlock{mcp.NewTextContent("entity_id is required")},
			IsError: true,
		}, nil
	}

	var deps *EntityDependencies
	var err error

	switch {
	case strings.HasPrefix(entityID, "automation."):
		deps, err = h.getAutomationDependencies(ctx, client, entityID)
	case strings.HasPrefix(entityID, "script."):
		deps, err = h.getScriptDependencies(ctx, client, entityID)
	default:
		return &mcp.ToolsCallResult{
			Content: []mcp.ContentBlock{mcp.NewTextContent("entity_id must be an automation or script (e.g., 'automation.my_automation' or 'script.my_script')")},
			IsError: true,
		}, nil
	}

	if err != nil {
		return &mcp.ToolsCallResult{
			Content: []mcp.ContentBlock{mcp.NewTextContent(fmt.Sprintf("Error getting dependencies: %v", err))},
			IsError: true,
		}, nil
	}

	format := formatter.ParseFormat(getStringArg(args, "format"))
	if format == formatter.FormatNatural {
		return successResult(h.formatDependenciesNatural(deps)), nil
	}

	// JSON format
	output, err := json.Marshal(deps)
	if err != nil {
		return &mcp.ToolsCallResult{
			Content: []mcp.ContentBlock{mcp.NewTextContent(fmt.Sprintf("Error formatting dependencies: %v", err))},
			IsError: true,
		}, nil
	}

	return &mcp.ToolsCallResult{
		Content: []mcp.ContentBlock{mcp.NewTextContent(string(output))},
	}, nil
}

func (h *AnalysisHandlers) getAutomationDependencies(ctx context.Context, client homeassistant.Client, entityID string) (*EntityDependencies, error) {
	automationID := strings.TrimPrefix(entityID, "automation.")
	automation, err := client.GetAutomation(ctx, automationID)
	if err != nil {
		return nil, err
	}

	name := automation.FriendlyName
	if name == "" && automation.Config != nil {
		name = automation.Config.Alias
	}

	deps := &EntityDependencies{
		EntityID:     entityID,
		FriendlyName: name,
		Type:         "automation",
		Dependencies: &DependencyCategories{},
	}

	if automation.Config == nil {
		deps.configMissing = true
		deps.Summary = "Automation configuration not available"
		return deps, nil
	}

	// Extract triggers
	deps.Dependencies.Triggers = h.extractDependenciesFromSlice(automation.Config.Triggers, "trigger")

	// Extract conditions
	deps.Dependencies.Conditions = h.extractDependenciesFromSlice(automation.Config.Conditions, "condition")

	// Extract actions
	deps.Dependencies.Actions = h.extractDependenciesFromSlice(automation.Config.Actions, usedInAction)

	// Extract services used
	deps.Dependencies.Services = h.extractServicesFromSlice(automation.Config.Actions)

	// Extract areas and devices; triggers and conditions can use them without an entity_id
	all := slices.Concat(automation.Config.Triggers, automation.Config.Conditions, automation.Config.Actions)
	deps.Dependencies.Areas = h.extractAreasFromSlice(all)
	deps.Dependencies.Devices = h.extractDevicesFromSlice(all)

	// Generate summary
	deps.Summary = h.generateDependencySummary(deps)

	return deps, nil
}

func (h *AnalysisHandlers) getScriptDependencies(ctx context.Context, client homeassistant.Client, entityID string) (*EntityDependencies, error) {
	scriptID := strings.TrimPrefix(entityID, "script.")
	state, err := client.GetState(ctx, "script."+scriptID)
	if err != nil {
		return nil, err
	}

	friendlyName := ""
	if fn, ok := state.Attributes["friendly_name"].(string); ok {
		friendlyName = fn
	}

	deps := &EntityDependencies{
		EntityID:     entityID,
		FriendlyName: friendlyName,
		Type:         "script",
		Dependencies: &DependencyCategories{},
	}

	// The state has no "sequence" attribute; only the stored config does.
	cfg, err := client.GetScriptConfig(ctx, entityID)
	if err != nil {
		return nil, err
	}
	if cfg == nil {
		deps.configMissing = true
		deps.Summary = "Script configuration not available"
		return deps, nil
	}

	// Scripts only have actions (sequence)
	deps.Dependencies.Actions = h.extractDependenciesFromSlice(cfg.Sequence, usedInAction)
	deps.Dependencies.Services = h.extractServicesFromSlice(cfg.Sequence)
	deps.Dependencies.Areas = h.extractAreasFromSlice(cfg.Sequence)
	deps.Dependencies.Devices = h.extractDevicesFromSlice(cfg.Sequence)

	deps.Summary = h.generateDependencySummary(deps)

	return deps, nil
}

// extractDependenciesFromSlice extracts entity dependencies from a config slice.
func (h *AnalysisHandlers) extractDependenciesFromSlice(items []any, _ string) []DependencyEntry {
	seen := make(map[string]DependencyEntry)

	for _, item := range items {
		h.extractDependenciesRecursive(item, seen)
	}

	return h.dependenciesToSortedSlice(seen)
}

// dependenciesToSortedSlice converts a dependency map to a sorted slice.
func (h *AnalysisHandlers) dependenciesToSortedSlice(seen map[string]DependencyEntry) []DependencyEntry {
	result := make([]DependencyEntry, 0, len(seen))
	for _, dep := range seen {
		result = append(result, dep)
	}
	slices.SortFunc(result, func(a, b DependencyEntry) int {
		return cmp.Compare(a.EntityID, b.EntityID)
	})
	return result
}

// extractDependenciesRecursive traverses a value recursively and extracts dependencies.
func (h *AnalysisHandlers) extractDependenciesRecursive(val any, seen map[string]DependencyEntry) {
	if val == nil {
		return
	}

	switch v := val.(type) {
	case []any:
		h.extractDependenciesFromSliceRecursive(v, seen)
	case map[string]any:
		h.extractDependenciesFromMap(v, seen)
	}
}

// extractDependenciesFromSliceRecursive processes a slice of items recursively.
func (h *AnalysisHandlers) extractDependenciesFromSliceRecursive(items []any, seen map[string]DependencyEntry) {
	for _, item := range items {
		h.extractDependenciesRecursive(item, seen)
	}
}

// extractDependenciesFromMap extracts dependencies from a map structure.
func (h *AnalysisHandlers) extractDependenciesFromMap(m map[string]any, seen map[string]DependencyEntry) {
	h.extractDirectEntityDependency(m, seen)
	h.extractTargetEntityDependency(m, seen)
	h.extractKeyEntityDependencies(m, seen)
	h.recurseIntoNestedStructures(m, seen)
}

// extractDirectEntityDependency adds every entity of the map's (string or list)
// entity_id as a dependency; an entity already in seen keeps its first entry.
func (h *AnalysisHandlers) extractDirectEntityDependency(m map[string]any, seen map[string]DependencyEntry) {
	entityIDs := h.extractEntityIDs(m)
	if len(entityIDs) == 0 {
		return
	}

	triggerType := h.extractTriggerType(m)
	description := h.generateTriggerDescription(m, triggerType)
	for _, entityID := range entityIDs {
		if _, exists := seen[entityID]; exists {
			continue
		}
		seen[entityID] = DependencyEntry{
			EntityID:    entityID,
			Type:        triggerType,
			Description: description,
		}
	}
}

// extractTargetEntityDependency adds every entity of the target field's (string or
// list) entity_id as a dependency; an entity already in seen keeps its first entry.
func (h *AnalysisHandlers) extractTargetEntityDependency(m map[string]any, seen map[string]DependencyEntry) {
	target, ok := m["target"].(map[string]any)
	if !ok {
		return
	}

	for _, entityID := range h.extractEntityIDs(target) {
		if _, exists := seen[entityID]; exists {
			continue
		}
		seen[entityID] = DependencyEntry{
			EntityID:    entityID,
			Type:        "target",
			Description: "Action target",
		}
	}
}

// extractKeyEntityDependencies adds every map key shaped like an entity ID (scene.apply's
// entities map) as a dependency, as collectMapMatchPaths does for the reverse lookups; an
// entity already in seen keeps its first entry.
func (h *AnalysisHandlers) extractKeyEntityDependencies(m map[string]any, seen map[string]DependencyEntry) {
	for key := range m {
		if !entityIDPattern.MatchString(key) {
			continue
		}
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = DependencyEntry{
			EntityID:    key,
			Type:        "target",
			Description: "Action target",
		}
	}
}

// recurseIntoNestedStructures recurses into nested structures for dependency extraction,
// in sorted key order: an entity keeps its first entry, so the order must be stable.
func (h *AnalysisHandlers) recurseIntoNestedStructures(m map[string]any, seen map[string]DependencyEntry) {
	for _, key := range slices.Sorted(maps.Keys(m)) {
		if h.shouldRecurseIntoKey(key) {
			h.extractDependenciesRecursive(m[key], seen)
		}
	}
}

// shouldRecurseIntoKey determines if a key should be recursively searched for dependencies.
func (h *AnalysisHandlers) shouldRecurseIntoKey(key string) bool {
	recursiveKeys := map[string]bool{
		"data":               true,
		"entities":           true,
		"choose":             true,
		"sequence":           true,
		targetInfoConditions: true,
		"then":               true,
		"else":               true,
		"default":            true,
		"repeat":             true,
		"while":              true,
		"until":              true,
		"parallel":           true,
		"if":                 true,
		"wait_for_trigger":   true,
		"and":                true,
		"or":                 true,
		"not":                true,
	}
	return recursiveKeys[key]
}

// extractEntityIDs returns the entity IDs of the map's entity_id, which HA accepts
// as a string or a list (see formatter.StringList). HA's cv.comp_entity_ids also accepts a
// comma-separated string ("light.a, light.b"), so every item is split on ",", each part
// trimmed of spaces and empty parts dropped, keeping the order. HA splits only a bare
// string (a list item with a comma fails its validation); splitting list items as well is
// harmless leniency for configs HA would reject anyway.
func (h *AnalysisHandlers) extractEntityIDs(m map[string]any) []string {
	var ids []string
	for _, item := range formatter.StringList(m[attrEntityID]) {
		ids = append(ids, splitEntityIDString(item)...)
	}
	return ids
}

func (h *AnalysisHandlers) extractTriggerType(m map[string]any) string {
	if t, ok := m["trigger"].(string); ok {
		return t
	}
	if t, ok := m["platform"].(string); ok {
		return t
	}
	if _, ok := m["condition"]; ok {
		return excerptConditionState
	}
	if _, ok := m["action"].(string); ok {
		return usedInAction
	}
	if _, ok := m["service"].(string); ok {
		return "service_call"
	}
	return ""
}

// quotedAlternatives renders a string-or-list state field (see formatter.StringList)
// with each item formatted by format (e.g. "'%s'" or "%q") and the items joined by
// formatter.StateListSep (HA matches any one of them); a field without usable items
// renders as "".
func quotedAlternatives(v any, format string) string {
	items := formatter.StringList(v)
	quoted := make([]string, len(items))
	for i, item := range items {
		quoted[i] = fmt.Sprintf(format, item)
	}
	return strings.Join(quoted, formatter.StateListSep)
}

func (h *AnalysisHandlers) generateTriggerDescription(m map[string]any, triggerType string) string {
	switch triggerType {
	case excerptTriggerState:
		to := quotedAlternatives(m["to"], "'%s'")
		from := quotedAlternatives(m["from"], "'%s'")
		if from != "" && to != "" {
			return fmt.Sprintf("State change from %s to %s", from, to)
		} else if to != "" {
			return fmt.Sprintf("State changes to %s", to)
		}
		if formatter.StateChangesOnly(m) {
			return "State trigger (" + formatter.StateChangesOnlyLabel + ")"
		}
		return "State trigger"
	case excerptTriggerNumericState:
		if above, ok := m["above"]; ok {
			return fmt.Sprintf("Numeric state above %v", above)
		}
		if below, ok := m["below"]; ok {
			return fmt.Sprintf("Numeric state below %v", below)
		}
		return "Numeric state trigger"
	case triggerTypeTime:
		if at, ok := m["at"].(string); ok {
			return fmt.Sprintf("At time %s", at)
		}
		return "Time trigger"
	case "condition":
		if condType, ok := m["condition"].(string); ok {
			return fmt.Sprintf("%s condition", condType)
		}
		return "Condition"
	default:
		return ""
	}
}

func (h *AnalysisHandlers) extractServicesFromSlice(items []any) []string {
	seen := make(map[string]bool)
	for _, item := range items {
		h.extractServicesRecursive(item, seen)
	}

	result := make([]string, 0, len(seen))
	for svc := range seen {
		result = append(result, svc)
	}
	slices.Sort(result)
	return result
}

func (h *AnalysisHandlers) extractServicesRecursive(val any, seen map[string]bool) {
	if val == nil {
		return
	}

	switch v := val.(type) {
	case []any:
		for _, item := range v {
			h.extractServicesRecursive(item, seen)
		}
	case map[string]any:
		// Check for service or action key
		if svc, ok := v["service"].(string); ok {
			seen[svc] = true
		}
		if action, ok := v["action"].(string); ok {
			seen[action] = true
		}

		// Recurse
		for _, subval := range v {
			h.extractServicesRecursive(subval, seen)
		}
	}
}

func (h *AnalysisHandlers) extractAreasFromSlice(items []any) []string {
	seen := make(map[string]bool)
	for _, item := range items {
		h.extractAreasRecursive(item, seen)
	}

	result := make([]string, 0, len(seen))
	for area := range seen {
		result = append(result, area)
	}
	slices.Sort(result)
	return result
}

func (h *AnalysisHandlers) extractAreasRecursive(val any, seen map[string]bool) {
	if val == nil {
		return
	}

	switch v := val.(type) {
	case []any:
		for _, item := range v {
			h.extractAreasRecursive(item, seen)
		}
	case map[string]any:
		// Check for area_id
		if areaID, ok := v["area_id"].(string); ok {
			seen[areaID] = true
		}
		if areaIDs, ok := v["area_id"].([]any); ok {
			for _, a := range areaIDs {
				if aStr, ok := a.(string); ok {
					seen[aStr] = true
				}
			}
		}
		// Check target.area_id
		if target, ok := v["target"].(map[string]any); ok {
			if areaID, ok := target["area_id"].(string); ok {
				seen[areaID] = true
			}
		}

		// Recurse
		for _, subval := range v {
			h.extractAreasRecursive(subval, seen)
		}
	}
}

func (h *AnalysisHandlers) extractDevicesFromSlice(items []any) []string {
	seen := make(map[string]bool)
	for _, item := range items {
		h.extractDevicesRecursive(item, seen)
	}

	result := make([]string, 0, len(seen))
	for device := range seen {
		result = append(result, device)
	}
	slices.Sort(result)
	return result
}

func (h *AnalysisHandlers) extractDevicesRecursive(val any, seen map[string]bool) {
	if val == nil {
		return
	}

	switch v := val.(type) {
	case []any:
		for _, item := range v {
			h.extractDevicesRecursive(item, seen)
		}
	case map[string]any:
		// Check for device_id
		if deviceID, ok := v["device_id"].(string); ok {
			seen[deviceID] = true
		}
		if deviceIDs, ok := v["device_id"].([]any); ok {
			for _, d := range deviceIDs {
				if dStr, ok := d.(string); ok {
					seen[dStr] = true
				}
			}
		}
		// Check target.device_id
		if target, ok := v["target"].(map[string]any); ok {
			if deviceID, ok := target["device_id"].(string); ok {
				seen[deviceID] = true
			}
		}

		// Recurse
		for _, subval := range v {
			h.extractDevicesRecursive(subval, seen)
		}
	}
}

func (h *AnalysisHandlers) generateDependencySummary(deps *EntityDependencies) string {
	var parts []string

	name := deps.EntityID
	if deps.FriendlyName != "" {
		name = deps.FriendlyName
	}
	parts = append(parts, fmt.Sprintf("'%s' (%s) dependencies:", name, deps.Type))

	if len(deps.Dependencies.Triggers) > 0 {
		parts = append(parts, fmt.Sprintf("- %d trigger entity/entities", len(deps.Dependencies.Triggers)))
	}
	if len(deps.Dependencies.Conditions) > 0 {
		parts = append(parts, fmt.Sprintf("- %d condition entity/entities", len(deps.Dependencies.Conditions)))
	}
	if len(deps.Dependencies.Actions) > 0 {
		parts = append(parts, fmt.Sprintf("- %d action target(s)", len(deps.Dependencies.Actions)))
	}
	if len(deps.Dependencies.Services) > 0 {
		parts = append(parts, fmt.Sprintf("- Services: %s", strings.Join(deps.Dependencies.Services, ", ")))
	}
	if len(deps.Dependencies.Areas) > 0 {
		parts = append(parts, fmt.Sprintf("- Areas: %s", strings.Join(deps.Dependencies.Areas, ", ")))
	}
	if len(deps.Dependencies.Devices) > 0 {
		parts = append(parts, fmt.Sprintf("- Devices: %s", strings.Join(deps.Dependencies.Devices, ", ")))
	}

	return strings.Join(parts, " ")
}
