package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/zorak1103/ha-mcp/internal/handlers/formatter"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// AutomationDebugReport is the top-level consolidated debug report for an automation.
type AutomationDebugReport struct {
	Config             *AutomationDebugConfig `json:"config"`
	Trace              *AutomationDebugTrace  `json:"trace,omitempty"`
	TriggerStates      []TriggerEntityState   `json:"trigger_states,omitempty"`
	Logbook            []DebugLogbookEntry    `json:"logbook,omitempty"`
	LogbookHours       float64                `json:"logbook_hours"`
	TraceLookupWarning string                 `json:"trace_lookup_warning,omitempty"`
}

// AutomationDebugConfig is a summary of automation configuration.
type AutomationDebugConfig struct {
	Name           string   `json:"name"`
	EntityID       string   `json:"entity_id"`
	State          string   `json:"state"`
	Mode           string   `json:"mode,omitempty"`
	LastTriggered  string   `json:"last_triggered,omitempty"`
	TriggerCount   int      `json:"trigger_count"`
	ConditionCount int      `json:"condition_count"`
	ActionCount    int      `json:"action_count"`
	TriggerTypes   []string `json:"trigger_types,omitempty"`
}

// AutomationDebugTrace is a simplified view of a single trace execution.
type AutomationDebugTrace struct {
	RunID           string  `json:"run_id"`
	State           string  `json:"state"`
	Timestamp       string  `json:"timestamp"`
	Duration        float64 `json:"duration,omitempty"`
	Trigger         string  `json:"trigger,omitempty"`
	NotTriggered    bool    `json:"not_triggered,omitempty"`
	ScriptExecution string  `json:"script_execution,omitempty"`
	Error           string  `json:"error,omitempty"`
}

// TriggerEntityState holds the current state of a trigger entity.
type TriggerEntityState struct {
	EntityID    string `json:"entity_id"`
	State       string `json:"state"`
	LastChanged string `json:"last_changed"`
	TriggerType string `json:"trigger_type"`
}

// DebugLogbookEntry is a simplified logbook entry for the debug report.
type DebugLogbookEntry struct {
	When    string `json:"when"`
	Name    string `json:"name"`
	State   string `json:"state,omitempty"`
	Message string `json:"message,omitempty"`
}

// triggerEntityInfo holds entity ID and trigger platform type.
type triggerEntityInfo struct {
	entityID    string
	triggerType string
}

// handleDebugTrace handles the debug action: builds a consolidated automation debug report.
func (h *TraceHandlers) handleDebugTrace(ctx context.Context, client homeassistant.Client, args map[string]any, format string) (*mcp.ToolsCallResult, error) {
	target, errRes := resolveAutomationTarget(ctx, client, traceActionDebug, "", args)
	if errRes != nil {
		return errRes, nil
	}

	// Reject non-automation entity IDs (e.g., "light.living_room")
	if strings.Contains(target, ".") && !strings.HasPrefix(target, automationEntityPrefix) {
		return errorResult(fmt.Sprintf("debug action only supports automations, got: %q", target)), nil
	}

	// entity_id given (alone or as a pair resolveAutomationTarget already decided) is used as is;
	// automation_id alone may be a config id whose slug differs from the entity id.
	entityID, _ := normalizeAutomationID(target)
	if explicit, _ := args[attrEntityID].(string); explicit == "" {
		var errMsg string
		if entityID, errMsg = resolveTraceAutomationEntityID(ctx, client, target); errMsg != "" {
			return errorResult(errMsg), nil
		}
	}

	hours := getHoursFromArgs(args)
	if hours <= 0 {
		hours = 6.0
	}

	report, err := h.buildDebugReport(ctx, client, entityID, hours)
	if err != nil {
		return errorResult(fmt.Sprintf("failed to build debug report: %v", err)), nil
	}

	if format == formatJSON {
		jsonData, marshalErr := json.Marshal(report)
		if marshalErr != nil {
			return errorResult(fmt.Sprintf("failed to marshal debug report: %v", marshalErr)), nil
		}
		return successResult(string(jsonData)), nil
	}

	loc := time.UTC
	if len(report.Logbook) > 0 {
		loc = displayLocation(ctx, client)
	}
	return successResult(formatDebugNatural(report, loc)), nil
}

// buildDebugReport orchestrates the 4 data fetches and assembles the debug report.
func (h *TraceHandlers) buildDebugReport(ctx context.Context, client homeassistant.Client, entityID string, hours float64) (*AutomationDebugReport, error) {
	cfg, triggers, err := fetchDebugAutomationConfig(ctx, client, entityID)
	if err != nil {
		return nil, err
	}

	latestTrace, traceResolved := h.fetchLatestTrace(ctx, client, entityID)
	triggerStates := fetchTriggerStates(ctx, client, triggers)
	logbook := fetchDebugLogbook(ctx, client, entityID, hours)

	report := &AutomationDebugReport{
		Config:        cfg,
		Trace:         latestTrace,
		TriggerStates: triggerStates,
		Logbook:       logbook,
		LogbookHours:  hours,
	}
	if latestTrace == nil && !traceResolved {
		report.TraceLookupWarning = unresolvedItemIDWarning(entityID)
	}
	return report, nil
}

// fetchDebugAutomationConfig retrieves the automation config summary and raw triggers list.
func fetchDebugAutomationConfig(ctx context.Context, client homeassistant.Client, entityID string) (*AutomationDebugConfig, []any, error) {
	_, configID := normalizeAutomationID(entityID)
	auto, err := client.GetAutomation(ctx, configID)
	if err != nil {
		return nil, nil, fmt.Errorf("automation not found: %w", err)
	}

	// The HA config endpoint does not return runtime state; fetch it separately.
	// Best-effort: leave State empty on error rather than failing the whole report.
	filled := withAutomationRuntimeState(ctx, client, *auto)

	cfg := &AutomationDebugConfig{
		EntityID:      entityID,
		State:         filled.State,
		LastTriggered: filled.LastTriggered,
	}

	var triggers []any
	if auto.Config != nil {
		cfg.Name = auto.Config.Alias
		cfg.Mode = auto.Config.Mode
		cfg.TriggerCount = len(auto.Config.Triggers)
		cfg.ConditionCount = len(auto.Config.Conditions)
		cfg.ActionCount = len(auto.Config.Actions)
		cfg.TriggerTypes = extractTriggerTypes(auto.Config.Triggers)
		triggers = auto.Config.Triggers
	}

	if cfg.Name == "" {
		cfg.Name = auto.FriendlyName
	}
	if cfg.Name == "" {
		cfg.Name = entityID
	}

	return cfg, triggers, nil
}

// fetchLatestTrace retrieves the most recent trace for the automation (best-effort, nil on failure).
func (h *TraceHandlers) fetchLatestTrace(ctx context.Context, client homeassistant.Client, entityID string) (*AutomationDebugTrace, bool) {
	itemID, resolved := resolveTraceItemID(ctx, client, traceDomainAutomation, entityID)
	data := map[string]any{
		"domain":  traceDomainAutomation,
		"item_id": itemID,
	}
	response, err := client.SendHACSCommand(ctx, "trace/list", data)
	if err != nil {
		return nil, resolved
	}

	latest := latestTraceEntry(parseTraceListResponse(response))
	if latest == nil {
		return nil, resolved
	}

	return buildDebugTrace(latest), resolved
}

// buildDebugTrace converts a raw trace map to an AutomationDebugTrace.
func buildDebugTrace(latest map[string]any) *AutomationDebugTrace {
	start, finish := traceTimestamps(latest)
	t := &AutomationDebugTrace{
		RunID:           getMapString(latest, "run_id", ""),
		State:           getMapString(latest, "state", ""),
		Timestamp:       start,
		Duration:        traceDuration(start, finish),
		ScriptExecution: getMapString(latest, "script_execution", ""),
		Error:           getMapString(latest, "error", ""),
	}
	if nt, ok := latest["not_triggered"].(bool); ok {
		t.NotTriggered = nt
	}
	switch v := latest["trigger"].(type) {
	case map[string]any:
		t.Trigger = getMapString(v, "description", "")
		if t.Trigger == "" {
			t.Trigger = getMapString(v, "platform", "")
		}
	case string:
		t.Trigger = v
	}
	return t
}

// fetchTriggerStates retrieves the current state of each entity-based trigger (best-effort).
func fetchTriggerStates(ctx context.Context, client homeassistant.Client, triggers []any) []TriggerEntityState {
	infos := extractTriggerEntityIDs(triggers)
	if len(infos) == 0 {
		return nil
	}

	states := make([]TriggerEntityState, 0, len(infos))
	for _, info := range infos {
		entity, err := client.GetState(ctx, info.entityID)
		if err != nil {
			continue
		}
		lastChanged := ""
		if !entity.LastChanged.IsZero() {
			lastChanged = entity.LastChanged.Format(time.RFC3339)
		}
		states = append(states, TriggerEntityState{
			EntityID:    info.entityID,
			State:       entity.State,
			LastChanged: lastChanged,
			TriggerType: info.triggerType,
		})
	}
	return states
}

// fetchDebugLogbook retrieves logbook entries for the automation (best-effort, max 50 entries).
func fetchDebugLogbook(ctx context.Context, client homeassistant.Client, entityID string, hours float64) []DebugLogbookEntry {
	const maxLogbookEntries = 50
	now := time.Now()
	startTime := now.Add(-hoursToDuration(hours))

	entries, err := client.GetLogbook(ctx, startTime.Format(time.RFC3339), now.Format(time.RFC3339), []string{entityID})
	if err != nil {
		return nil
	}

	if len(entries) > maxLogbookEntries {
		entries = entries[len(entries)-maxLogbookEntries:]
	}

	result := make([]DebugLogbookEntry, 0, len(entries))
	for _, e := range entries {
		result = append(result, DebugLogbookEntry{
			When:    e.When,
			Name:    e.Name,
			State:   e.State,
			Message: e.Message,
		})
	}
	return result
}

// extractTriggerEntityIDs walks the trigger slice and extracts entity_id + trigger platform.
// Handles both string and []any entity_id values, and both legacy "platform" and modern
// "trigger" keys (HA 2024.10+). Deduplicates entity IDs to avoid redundant GetState calls.
func extractTriggerEntityIDs(triggers []any) []triggerEntityInfo {
	seen := make(map[string]bool)
	var result []triggerEntityInfo

	for _, t := range triggers {
		tMap, ok := t.(map[string]any)
		if !ok {
			continue
		}
		triggerType := triggerPlatformKey(tMap)
		for _, entityID := range triggerEntityIDList(tMap) {
			if !seen[entityID] {
				seen[entityID] = true
				result = append(result, triggerEntityInfo{
					entityID:    entityID,
					triggerType: triggerType,
				})
			}
		}
	}
	return result
}

// extractTriggerTypes returns deduplicated list of trigger platform types.
// Reads the modern "trigger" key first, then falls back to legacy "platform".
func extractTriggerTypes(triggers []any) []string {
	seen := make(map[string]bool)
	var types []string

	for _, t := range triggers {
		tMap, ok := t.(map[string]any)
		if !ok {
			continue
		}
		platform := triggerPlatformKey(tMap)
		if platform != "" && !seen[platform] {
			seen[platform] = true
			types = append(types, platform)
		}
	}
	return types
}

// triggerPlatformKey returns the trigger platform type from a trigger map, reading the
// modern "trigger" key (HA 2024.10+) first and falling back to the legacy "platform" key.
func triggerPlatformKey(tMap map[string]any) string {
	if v, ok := tMap["trigger"].(string); ok && v != "" {
		return v
	}
	return getMapString(tMap, "platform", "")
}

// triggerEntityIDList returns the entity IDs from a trigger map, supporting both a single
// string and a []any array. Non-string array elements are silently skipped.
func triggerEntityIDList(tMap map[string]any) []string {
	switch v := tMap[configKeyEntityID].(type) {
	case string:
		if v != "" {
			return []string{v}
		}
	case []any:
		var ids []string
		for _, elem := range v {
			if s, ok := elem.(string); ok && s != "" {
				ids = append(ids, s)
			}
		}
		return ids
	}
	return nil
}

// formatDebugNatural formats the debug report as a multi-section natural language string. loc is
// the zone of the logbook times; all other timestamps carry their own offset.
func formatDebugNatural(report *AutomationDebugReport, loc *time.Location) string {
	parts := []string{
		"=== Automation Debug Report ===",
		formatDebugConfigSection(report.Config),
		formatDebugTraceSection(report.Trace, report.TraceLookupWarning),
		formatDebugTriggerStatesSection(report.TriggerStates),
		formatDebugLogbookSection(report.Logbook, report.LogbookHours, loc),
	}
	return strings.Join(parts, "\n\n")
}

// formatDebugConfigSection formats the automation configuration summary.
func formatDebugConfigSection(cfg *AutomationDebugConfig) string {
	if cfg == nil {
		return "Automation: (not found)"
	}
	name := cfg.Name
	if name == "" {
		name = cfg.EntityID
	}

	lines := []string{fmt.Sprintf("Automation: %s (%s)", name, cfg.EntityID)}

	stateLine := "State: " + cfg.State
	if cfg.Mode != "" {
		stateLine += " | Mode: " + cfg.Mode
	}
	if cfg.LastTriggered != "" {
		stateLine += " | Last triggered: " + cfg.LastTriggered
	}
	lines = append(lines, stateLine, fmt.Sprintf("Config: %d triggers, %d conditions, %d actions",
		cfg.TriggerCount, cfg.ConditionCount, cfg.ActionCount))

	if len(cfg.TriggerTypes) > 0 {
		lines = append(lines, "Trigger types: "+strings.Join(cfg.TriggerTypes, ", "))
	}
	return strings.Join(lines, "\n")
}

// formatDebugTraceSection formats the latest trace section.
func formatDebugTraceSection(trace *AutomationDebugTrace, warning string) string {
	lines := []string{"--- Latest Trace ---"}
	if trace == nil {
		if warning != "" {
			lines = append(lines, warning)
		} else {
			lines = append(lines, "No traces found.")
		}
		return strings.Join(lines, "\n")
	}

	runLine := "Run ID: " + trace.RunID
	if trace.NotTriggered {
		runLine += " (not triggered - condition evaluated but did not fire)"
	}
	lines = append(lines, runLine)

	stateLine := "State: " + trace.State
	if trace.ScriptExecution != "" {
		stateLine += " | Result: " + trace.ScriptExecution
	}
	if trace.Duration > 0 {
		stateLine += fmt.Sprintf(" | Duration: %.2fs", trace.Duration)
	}
	if trace.Timestamp != "" {
		stateLine += " | Timestamp: " + trace.Timestamp
	}
	lines = append(lines, stateLine)

	if trace.Trigger != "" {
		lines = append(lines, "Trigger: "+trace.Trigger)
	}
	if trace.Error != "" {
		lines = append(lines, "Error: "+trace.Error)
	}
	return strings.Join(lines, "\n")
}

// formatDebugTriggerStatesSection formats the trigger entity states section.
func formatDebugTriggerStatesSection(states []TriggerEntityState) string {
	lines := []string{"--- Trigger Entity States ---"}
	if len(states) == 0 {
		lines = append(lines, "No entity-based triggers found.")
		return strings.Join(lines, "\n")
	}

	for _, s := range states {
		line := fmt.Sprintf("- %s (%s): %s", s.EntityID, s.TriggerType, s.State)
		if s.LastChanged != "" {
			line += " (last changed: " + s.LastChanged + ")"
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// formatDebugLogbookSection formats the logbook section with times in loc, which it names once.
func formatDebugLogbookSection(entries []DebugLogbookEntry, hours float64, loc *time.Location) string {
	lines := []string{fmt.Sprintf("--- Logbook (last %g hours) ---", hours)}
	if len(entries) == 0 {
		lines = append(lines, "No logbook entries found.")
		return strings.Join(lines, "\n")
	}

	lines = append(lines, naturalTimesLine(loc))
	for _, e := range entries {
		when := formatLogbookWhen(e.When, loc)
		line := "- " + when + " | " + e.Name
		if e.State != "" {
			line += " | " + e.State
		} else if e.Message != "" {
			line += " | " + e.Message
		}
		lines = append(lines, line)
	}
	lines = append(lines, fmt.Sprintf("(%d entries)", len(entries)))
	return strings.Join(lines, "\n")
}

// formatLogbookWhen formats a logbook timestamp as date and time in loc if possible.
func formatLogbookWhen(when string, loc *time.Location) string {
	if t, err := time.Parse(time.RFC3339, when); err == nil {
		return formatter.FormatLocalTime(t, loc, time.DateTime)
	}
	return when
}
