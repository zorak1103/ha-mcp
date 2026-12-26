// coverage-exempt: mechanical output formatting with no business logic
package formatter

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// Message constants for automation formatter.
const (
	MsgNoAutomationsFound = "No automations found."
)

// State and mode constants.
const (
	stateOn          = "on"
	stateOff         = "off"
	stateUnavailable = "unavailable"
	modeSingle       = "single"
)

// maxRecentlyTriggered caps the "Recently triggered" section of the automation list.
const maxRecentlyTriggered = 5

// Automation state labels shown in natural output.
const (
	automationLabelEnabled  = "enabled"
	automationLabelDisabled = "disabled"
	automationLabelUnknown  = "state unknown"
)

// AutomationListOptions configures automation list formatting.
type AutomationListOptions struct {
	Verbose bool
	Limit   int
}

// AutomationFormatter defines the interface for formatting automation responses.
type AutomationFormatter interface {
	// FormatList formats a list of automations.
	FormatList(ctx context.Context, automations []homeassistant.Automation,
		configs map[string]*homeassistant.AutomationConfig,
		opts AutomationListOptions) (string, error)

	// FormatDetail formats a single automation with full details.
	FormatDetail(ctx context.Context, automation homeassistant.Automation) (string, error)
}

// NewAutomationFormatter creates a new AutomationFormatter for the specified format.
func NewAutomationFormatter(format Format) AutomationFormatter {
	switch format {
	case FormatJSON:
		return NewJSONAutomationFormatter()
	case FormatNatural:
		return NewNaturalAutomationFormatter()
	default:
		return NewNaturalAutomationFormatter()
	}
}

// =============================================================================
// Natural Language Formatter
// =============================================================================

// NaturalAutomationFormatter produces human-readable automation output.
type NaturalAutomationFormatter struct {
	now time.Time
}

// NewNaturalAutomationFormatter creates a new NaturalAutomationFormatter.
func NewNaturalAutomationFormatter() *NaturalAutomationFormatter {
	return &NaturalAutomationFormatter{
		now: time.Now(),
	}
}

// FormatList formats a list of automations in natural language.
func (f *NaturalAutomationFormatter) FormatList(
	_ context.Context,
	automations []homeassistant.Automation,
	configs map[string]*homeassistant.AutomationConfig,
	opts AutomationListOptions,
) (string, error) {
	if len(automations) == 0 {
		return MsgNoAutomationsFound, nil
	}

	var result strings.Builder

	// Count enabled/disabled/unavailable
	enabled, disabled, unavailable := f.countByState(automations)

	// Summary line; the unavailable count only appears when there is one.
	fmt.Fprintf(&result, "%d automations (%d enabled, %d disabled", len(automations), enabled, disabled)
	if unavailable > 0 {
		fmt.Fprintf(&result, ", %d unavailable", unavailable)
	}
	result.WriteString(")\n\n")

	// Mode breakdown
	modeCounts := f.countByMode(automations, configs)
	if len(modeCounts) > 0 {
		result.WriteString("By mode: ")
		result.WriteString(f.formatModeCounts(modeCounts))
		result.WriteString("\n\n")
	}

	// Recently triggered section (enabled automations)
	recentlyTriggered := f.getRecentlyTriggered(automations, maxRecentlyTriggered)
	if len(recentlyTriggered) > 0 {
		result.WriteString("Recently triggered:\n")
		for _, auto := range recentlyTriggered {
			f.writeAutomationLine(&result, auto, configs, opts.Verbose)
		}
		result.WriteString("\n")
	}

	// Verbose: list all automations with details
	if opts.Verbose {
		result.WriteString("All automations:\n")
		for _, auto := range automations {
			f.writeAutomationLine(&result, auto, configs, true)
		}
	} else {
		f.writeOtherEnabled(&result, automations, recentlyTriggered, configs)
		f.writeStateSections(&result, automations)
	}

	return strings.TrimRight(result.String(), "\n"), nil
}

// writeOtherEnabled writes the enabled automations the "Recently triggered" section leaves
// out: those that never ran and those beyond its limit. At most CompactListCap are listed,
// followed by a note counting the rest.
func (f *NaturalAutomationFormatter) writeOtherEnabled(
	result *strings.Builder,
	automations, recentlyTriggered []homeassistant.Automation,
	configs map[string]*homeassistant.AutomationConfig,
) {
	shown := make(map[string]bool, len(recentlyTriggered))
	for _, auto := range recentlyTriggered {
		shown[auto.EntityID] = true
	}
	var others []homeassistant.Automation
	for _, auto := range automations {
		if auto.State == stateOn && !shown[auto.EntityID] {
			others = append(others, auto)
		}
	}
	if len(others) == 0 {
		return
	}

	title := "Enabled"
	if len(recentlyTriggered) > 0 {
		title = "Other enabled"
	}
	fmt.Fprintf(result, "%s (%d):\n", title, len(others))
	for _, auto := range others[:min(len(others), CompactListCap)] {
		f.writeAutomationLine(result, auto, configs, false)
	}
	if len(others) > CompactListCap {
		fmt.Fprintln(result, FormatOverflowNote(len(others)-CompactListCap))
	}
	result.WriteString("\n")
}

// nameWithID returns "Name [slug]", the form the ID for a follow-up call is read from.
func (f *NaturalAutomationFormatter) nameWithID(auto homeassistant.Automation) string {
	return fmt.Sprintf("%s [%s]", f.getDisplayName(auto), strings.TrimPrefix(auto.EntityID, "automation."))
}

// writeStateSections writes the non-verbose "Disabled (N):" and "Unavailable (N):"
// sections, separated by one blank line. An unavailable automation whose state is not
// literally "unavailable" (e.g. empty after a failed GetState) carries its state label.
func (f *NaturalAutomationFormatter) writeStateSections(result *strings.Builder, automations []homeassistant.Automation) {
	disabledAutomations := f.getDisabled(automations)
	if len(disabledAutomations) > 0 {
		fmt.Fprintf(result, "Disabled (%d):\n", len(disabledAutomations))
		for _, auto := range disabledAutomations {
			fmt.Fprintf(result, "- %s\n", f.nameWithID(auto))
		}
	}

	unavailableAutomations := f.getUnavailable(automations)
	if len(unavailableAutomations) == 0 {
		return
	}
	if len(disabledAutomations) > 0 {
		result.WriteString("\n")
	}
	fmt.Fprintf(result, "Unavailable (%d):\n", len(unavailableAutomations))
	for _, auto := range unavailableAutomations {
		if auto.State == stateUnavailable {
			fmt.Fprintf(result, "- %s\n", f.nameWithID(auto))
			continue
		}
		fmt.Fprintf(result, "- %s (%s)\n", f.nameWithID(auto), automationStateLabel(auto.State))
	}
}

// FormatDetail formats a single automation with full details.
func (f *NaturalAutomationFormatter) FormatDetail(
	_ context.Context,
	automation homeassistant.Automation,
) (string, error) {
	var result strings.Builder

	// Header: Name (state)
	name := f.getDisplayName(automation)
	fmt.Fprintf(&result, "Automation: %s (%s)\n", name, automationStateLabel(automation.State))

	// Mode and last triggered
	if automation.Config != nil {
		mode := automation.Config.Mode
		if mode == "" {
			mode = modeSingle
		}
		modeStr := mode
		if automation.Config.Max > 0 {
			modeStr = fmt.Sprintf("%s (max: %d)", mode, automation.Config.Max)
		}
		result.WriteString("Mode: " + modeStr)
	}

	if automation.LastTriggered != "" {
		lastTime, err := time.Parse(time.RFC3339, automation.LastTriggered)
		if err == nil {
			result.WriteString(" | Last triggered: " + FormatTimeSince(lastTime, f.now))
		}
	}
	result.WriteString("\n")

	// Description
	if automation.Config != nil && automation.Config.Description != "" {
		result.WriteString("\n" + automation.Config.Description + "\n")
	}

	if automation.Config != nil {
		f.writeConfigBody(&result, automation.Config, automation.UseBlueprint)
	}

	return strings.TrimSuffix(result.String(), "\n"), nil
}

// writeConfigBody writes the config sections of a detail view, each preceded by a blank
// line: Blueprint (a use_blueprint reference Home Assistant could not expand, else the stored
// one of an expanded blueprint automation), Variables (top-level, only when set), then
// Triggers, Conditions and Actions - or, for a blueprint with all three lists empty,
// msgBlueprintNotExpanded in their place.
func (f *NaturalAutomationFormatter) writeConfigBody(result *strings.Builder, cfg *homeassistant.AutomationConfig, stored json.RawMessage) {
	ref, refOrder, hasBlueprint := resolveBlueprintRef(cfg.SourceJSON(), cfg.KeyOrder, stored)
	if hasBlueprint {
		result.WriteString("\n")
		writeBlueprintSection(result, ref, refOrder)
	}

	if len(cfg.Variables) > 0 {
		result.WriteString("\n")
		writeKeyValueSection(result, "Variables", cfg.Variables, cfg.KeyOrder.Field("variables"))
	}

	if hasBlueprint && len(cfg.Triggers) == 0 && len(cfg.Conditions) == 0 && len(cfg.Actions) == 0 {
		result.WriteString("\n" + msgBlueprintNotExpanded + "\n")
		return
	}

	result.WriteString("\n")
	f.writeTriggersSection(result, cfg.Triggers)

	if len(cfg.Conditions) > 0 {
		result.WriteString("\n")
		f.writeConditionsSection(result, cfg.Conditions)
	} else {
		result.WriteString("\nConditions: None\n")
	}

	result.WriteString("\n")
	f.writeActionsSection(result, cfg.Actions)
}

// Helper methods for NaturalAutomationFormatter

// countByState counts automations by state: enabled (on), disabled (off) and
// unavailable (every other state, including the empty state of a failed GetState).
func (f *NaturalAutomationFormatter) countByState(automations []homeassistant.Automation) (enabled, disabled, unavailable int) {
	for _, auto := range automations {
		switch auto.State {
		case stateOn:
			enabled++
		case stateOff:
			disabled++
		default:
			unavailable++
		}
	}
	return
}

func (f *NaturalAutomationFormatter) countByMode(
	automations []homeassistant.Automation,
	configs map[string]*homeassistant.AutomationConfig,
) map[string]int {
	counts := make(map[string]int)
	for _, auto := range automations {
		mode := modeSingle // default mode
		autoID := strings.TrimPrefix(auto.EntityID, "automation.")
		if cfg, ok := configs[autoID]; ok && cfg != nil && cfg.Mode != "" {
			mode = cfg.Mode
		}
		counts[mode]++
	}
	return counts
}

func (f *NaturalAutomationFormatter) formatModeCounts(counts map[string]int) string {
	// Sort modes by count descending
	type kv struct {
		Key   string
		Value int
	}
	var sorted []kv
	for k, v := range counts {
		sorted = append(sorted, kv{k, v})
	}
	slices.SortFunc(sorted, func(a, b kv) int {
		return cmp.Or(
			cmp.Compare(b.Value, a.Value),
			cmp.Compare(a.Key, b.Key),
		)
	})

	var parts []string
	for _, kv := range sorted {
		parts = append(parts, fmt.Sprintf("%s: %d", kv.Key, kv.Value))
	}
	return strings.Join(parts, ", ")
}

func (f *NaturalAutomationFormatter) getRecentlyTriggered(automations []homeassistant.Automation, limit int) []homeassistant.Automation {
	// Filter enabled automations with last_triggered
	var triggered []homeassistant.Automation
	for _, auto := range automations {
		if auto.State == "on" && auto.LastTriggered != "" {
			triggered = append(triggered, auto)
		}
	}

	// Sort by last_triggered descending
	slices.SortFunc(triggered, func(a, b homeassistant.Automation) int {
		ta, _ := time.Parse(time.RFC3339, a.LastTriggered)
		tb, _ := time.Parse(time.RFC3339, b.LastTriggered)
		return tb.Compare(ta)
	})

	if len(triggered) > limit {
		return triggered[:limit]
	}
	return triggered
}

func (f *NaturalAutomationFormatter) getDisabled(automations []homeassistant.Automation) []homeassistant.Automation {
	var disabled []homeassistant.Automation
	for _, auto := range automations {
		if auto.State == stateOff {
			disabled = append(disabled, auto)
		}
	}
	return disabled
}

// getUnavailable returns the automations whose state is neither on nor off, in input order.
func (f *NaturalAutomationFormatter) getUnavailable(automations []homeassistant.Automation) []homeassistant.Automation {
	var unavailable []homeassistant.Automation
	for _, auto := range automations {
		if auto.State != stateOn && auto.State != stateOff {
			unavailable = append(unavailable, auto)
		}
	}
	return unavailable
}

// getDisplayName returns FriendlyName, else Config.Alias (nil-safe), else the entity slug.
func (f *NaturalAutomationFormatter) getDisplayName(auto homeassistant.Automation) string {
	if auto.FriendlyName != "" {
		return auto.FriendlyName
	}
	if auto.Config != nil && auto.Config.Alias != "" {
		return auto.Config.Alias
	}
	return strings.TrimPrefix(auto.EntityID, "automation.")
}

// automationStateLabel maps an automation's runtime state to its natural label: on/off read
// enabled/disabled, an empty state (GetState failed) reads "state unknown", anything else
// (e.g. unavailable) is shown verbatim.
func automationStateLabel(state string) string {
	switch state {
	case stateOn:
		return automationLabelEnabled
	case stateOff:
		return automationLabelDisabled
	case "":
		return automationLabelUnknown
	default:
		return state
	}
}

func (f *NaturalAutomationFormatter) writeAutomationLine(
	result *strings.Builder,
	auto homeassistant.Automation,
	configs map[string]*homeassistant.AutomationConfig,
	verbose bool,
) {
	fmt.Fprintf(result, "- %s (%s)", f.nameWithID(auto), automationStateLabel(auto.State))

	// Add last triggered time
	if auto.LastTriggered != "" {
		lastTime, err := time.Parse(time.RFC3339, auto.LastTriggered)
		if err == nil {
			fmt.Fprintf(result, " - %s", FormatTimeSince(lastTime, f.now))
		}
	}

	result.WriteString("\n")

	// Verbose: add trigger/action summary
	if verbose {
		autoID := strings.TrimPrefix(auto.EntityID, "automation.")
		if cfg, ok := configs[autoID]; ok && cfg != nil {
			triggerCount := len(cfg.Triggers)
			actionCount := len(cfg.Actions)
			fmt.Fprintf(result, "  %d trigger(s), %d action(s)\n", triggerCount, actionCount)
		}
	}
}

func (f *NaturalAutomationFormatter) writeTriggersSection(result *strings.Builder, triggers []any) {
	if len(triggers) == 0 {
		result.WriteString("Triggers: None\n")
		return
	}

	fmt.Fprintf(result, "Triggers (%d):\n", len(triggers))
	for _, t := range triggers {
		result.WriteString("- ")
		result.WriteString(f.formatTrigger(t))
		result.WriteString("\n")
	}
}

func (f *NaturalAutomationFormatter) formatTrigger(trigger any) string {
	triggerMap, ok := trigger.(map[string]any)
	if !ok {
		return "unknown trigger"
	}

	platform, _ := triggerMap["platform"].(string)
	if platform == "" {
		platform, _ = triggerMap["trigger"].(string)
	}

	entityID := stringOrList(triggerMap["entity_id"], entityListSep)

	if result := f.formatKnownTrigger(platform, entityID, triggerMap); result != "" {
		return result
	}

	return f.formatUnknownTrigger(platform, entityID, triggerMap)
}

func (f *NaturalAutomationFormatter) formatKnownTrigger(platform, entityID string, triggerMap map[string]any) string {
	switch platform {
	case "state":
		return f.formatStateTrigger(entityID, triggerMap)
	case "time":
		at, _ := triggerMap["at"].(string)
		return fmt.Sprintf("time: %s", at)
	case "sun":
		event, _ := triggerMap["event"].(string)
		return fmt.Sprintf("sun: %s", event)
	case "device":
		return formatDeviceConfig("device trigger", triggerMap)
	case "numeric_state":
		return f.formatNumericStateTrigger(entityID, triggerMap)
	case "zone":
		return f.formatZoneTrigger(entityID, triggerMap)
	case "event":
		eventType, _ := triggerMap["event_type"].(string)
		return fmt.Sprintf("event: %s", eventType)
	case "template":
		return f.formatTemplateTrigger(triggerMap)
	case "homeassistant":
		event, _ := triggerMap["event"].(string)
		return fmt.Sprintf("homeassistant: %s", event)
	case "mqtt":
		topic, _ := triggerMap["topic"].(string)
		return fmt.Sprintf("mqtt: %s", topic)
	case "webhook":
		webhookID, _ := triggerMap["webhook_id"].(string)
		return fmt.Sprintf("webhook: %s", webhookID)
	default:
		return ""
	}
}

func (f *NaturalAutomationFormatter) formatStateTrigger(entityID string, triggerMap map[string]any) string {
	from := stringOrList(triggerMap["from"], StateListSep)
	to := stringOrList(triggerMap["to"], StateListSep)

	var parts []string
	parts = append(parts, entityID)

	if from != "" {
		parts = append(parts, "from: "+from)
	}
	if to != "" {
		parts = append(parts, "to: "+to)
	}
	if StateChangesOnly(triggerMap) {
		parts = append(parts, StateChangesOnlyLabel)
	}
	if forDur := formatForDuration(triggerMap); forDur != "" {
		parts = append(parts, "for: "+forDur)
	}

	return fmt.Sprintf("state: %s", strings.Join(parts, ", "))
}

func (f *NaturalAutomationFormatter) formatNumericStateTrigger(entityID string, triggerMap map[string]any) string {
	parts := []string{entityID}
	if v, ok := triggerMap["above"]; ok {
		parts = append(parts, fmt.Sprintf("above %v", v))
	}
	if v, ok := triggerMap["below"]; ok {
		parts = append(parts, fmt.Sprintf("below %v", v))
	}
	if forDur := formatForDuration(triggerMap); forDur != "" {
		parts = append(parts, "for "+forDur)
	}
	return "numeric_state: " + strings.Join(parts, " ")
}

// List separators for stringOrList (StateListSep is also used by the handlers'
// analysis output). A list of state values (trigger to/from, condition
// state) matches any one of them, so it reads as "on or off"; an entity list is neutral
// because a condition requires all entities to match while a trigger fires on any.
const (
	entityListSep = ", "
	StateListSep  = " or "
)

// StateChangesOnlyLabel is the wording for a state trigger that fires on state changes
// only (see StateChangesOnly), shared by the natural formatter and the analysis tools.
const StateChangesOnlyLabel = "state changes only"

// StateChangesOnly reports whether a state trigger fires on state changes only: HA
// ignores attribute-only changes once from or to is given, and a key present with a
// null value is the way to say so without naming a state. It is true when from or to
// is present with a nil value and neither has a value (see StringList); a from/to
// value already implies a state change, so nothing more needs saying then. With an
// attribute key HA compares that attribute instead of the state, so it is false.
func StateChangesOnly(trigger map[string]any) bool {
	if attr, ok := trigger["attribute"].(string); ok && attr != "" {
		return false
	}
	if len(StringList(trigger["from"])) > 0 || len(StringList(trigger["to"])) > 0 {
		return false
	}
	for _, key := range []string{"from", "to"} {
		if v, present := trigger[key]; present && v == nil {
			return true
		}
	}
	return false
}

// StringList reads a trigger/condition field that HA accepts either as a single
// string or as a list (the form the UI editor writes for entity_id, to, from, state).
// It returns the non-empty string items in order: a string yields itself, a list its
// string entries (non-string and empty entries are skipped). An empty string, an empty
// or all-non-string list, null and any other value yield nil.
func StringList(v any) []string {
	switch val := v.(type) {
	case string:
		if val == "" {
			return nil
		}
		return []string{val}
	case []any:
		var items []string
		for _, item := range val {
			if s, ok := item.(string); ok && s != "" {
				items = append(items, s)
			}
		}
		return items
	default:
		return nil
	}
}

// stringOrList renders a string-or-list field (see StringList) with list entries
// joined by sep; a field without usable items renders as "".
func stringOrList(v any, sep string) string {
	return strings.Join(StringList(v), sep)
}

// formatForDuration extracts a "for" duration from a trigger/condition map.
// HA supports both string form ("00:05:00") and map form ({hours, minutes, seconds}).
func formatForDuration(m map[string]any) string {
	if s, ok := m["for"].(string); ok {
		return s
	}
	if dm, ok := m["for"].(map[string]any); ok {
		if s, ok := FormatDuration(dm); ok {
			return s
		}
	}
	return ""
}

func (f *NaturalAutomationFormatter) formatZoneTrigger(entityID string, triggerMap map[string]any) string {
	zone, _ := triggerMap["zone"].(string)
	event, _ := triggerMap["event"].(string)
	return fmt.Sprintf("zone: %s %s %s", entityID, event, zone)
}

func (f *NaturalAutomationFormatter) formatTemplateTrigger(triggerMap map[string]any) string {
	tmpl, _ := triggerMap["value_template"].(string)
	if tmpl != "" {
		const maxLen = 80
		if len(tmpl) > maxLen {
			tmpl = tmpl[:maxLen-3] + "..."
		}
		return fmt.Sprintf("template: %s", tmpl)
	}
	return "template trigger"
}

func (f *NaturalAutomationFormatter) formatUnknownTrigger(platform, entityID string, triggerMap map[string]any) string {
	if entityID != "" {
		return fmt.Sprintf("%s: %s", platform, entityID)
	}
	if platform != "" {
		return platform
	}
	// Fallback: show available keys
	var keys []string
	for k := range triggerMap {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return fmt.Sprintf("trigger (%s)", strings.Join(keys, ", "))
}

func (f *NaturalAutomationFormatter) writeConditionsSection(result *strings.Builder, conditions []any) {
	fmt.Fprintf(result, "Conditions (%d):\n", len(conditions))
	for _, c := range conditions {
		result.WriteString("- ")
		result.WriteString(formatCondition(c))
		result.WriteString("\n")
	}
}

func (f *NaturalAutomationFormatter) writeActionsSection(result *strings.Builder, actions []any) {
	if len(actions) == 0 {
		result.WriteString("Actions: None\n")
		return
	}

	fmt.Fprintf(result, "Actions (%d):\n", len(actions))
	for _, a := range actions {
		result.WriteString("- ")
		result.WriteString(f.formatAction(a))
		result.WriteString("\n")
	}
}

func (f *NaturalAutomationFormatter) formatAction(action any) string {
	actionMap, ok := action.(map[string]any)
	if !ok {
		return "unknown action"
	}

	service, _ := actionMap["service"].(string)
	if service == "" {
		return f.formatNonServiceAction(actionMap)
	}

	return f.formatServiceAction(service, actionMap)
}

func (f *NaturalAutomationFormatter) formatNonServiceAction(actionMap map[string]any) string {
	// Modern HA uses "action" key instead of legacy "service" — same target/data extraction applies.
	if actionType, ok := actionMap["action"].(string); ok && actionType != "" {
		return f.formatServiceAction(actionType, actionMap)
	}

	// Check for complex action types
	if result := f.formatComplexAction(actionMap); result != "" {
		return result
	}

	if text, ok := formatConditionStep(actionMap); ok {
		return text
	}

	if text, ok := formatDeviceAction(actionMap); ok {
		return text
	}

	// Fallback: show available keys
	return formatMapKeys(actionMap, "action")
}

func (f *NaturalAutomationFormatter) formatComplexAction(actionMap map[string]any) string {
	if choices, hasChoose := actionMap["choose"]; hasChoose {
		return f.formatChooseBlock(choices)
	}
	if _, hasIf := actionMap["if"]; hasIf {
		return f.formatIfBlock(actionMap)
	}
	if repeatVal, hasRepeat := actionMap["repeat"]; hasRepeat {
		return f.formatRepeatBlock(repeatVal)
	}
	if parallelVal, hasParallel := actionMap["parallel"]; hasParallel {
		return f.formatParallelBlock(parallelVal)
	}
	return ""
}

// formatRepeatAction formats a repeat action headline (count summary only).
// Used by TestFormatRepeatAction which tests the standalone summary format.
func formatRepeatAction(repeatVal any) string {
	repeatMap, ok := repeatVal.(map[string]any)
	if !ok {
		return "repeat action"
	}
	seq, _ := repeatMap["sequence"].([]any)
	seqLen := len(seq)
	if whileVal, hasWhile := repeatMap["while"]; hasWhile {
		conditions, _ := whileVal.([]any)
		return fmt.Sprintf("repeat while [%d condition(s)]: %d action(s) in sequence", len(conditions), seqLen)
	}
	if untilVal, hasUntil := repeatMap["until"]; hasUntil {
		conditions, _ := untilVal.([]any)
		return fmt.Sprintf("repeat until [%d condition(s)]: %d action(s) in sequence", len(conditions), seqLen)
	}
	if count, hasCount := repeatMap["count"]; hasCount {
		return fmt.Sprintf("repeat %v times: %d action(s) in sequence", count, seqLen)
	}
	return fmt.Sprintf("repeat: %d action(s) in sequence", seqLen)
}

// formatRepeatBlock renders a repeat action with its sequence inline.
func (f *NaturalAutomationFormatter) formatRepeatBlock(repeatVal any) string {
	repeatMap, ok := repeatVal.(map[string]any)
	if !ok {
		return "repeat action"
	}
	headline := formatRepeatAction(repeatVal)
	seq, _ := repeatMap["sequence"].([]any)
	if len(seq) == 0 {
		return headline
	}
	var b strings.Builder
	b.WriteString(headline)
	for _, a := range seq {
		b.WriteString("\n    - ")
		b.WriteString(f.formatAction(a))
	}
	return b.String()
}

// formatChooseBlock renders a choose block with each option's conditions and sequence.
func (f *NaturalAutomationFormatter) formatChooseBlock(choicesVal any) string {
	choices, _ := choicesVal.([]any)
	var b strings.Builder
	fmt.Fprintf(&b, "choose: %d option(s)", len(choices))
	for i, choice := range choices {
		cm, ok := choice.(map[string]any)
		if !ok {
			continue
		}
		fmt.Fprintf(&b, "\n  option %d:", i+1)
		if conds, ok := cm["conditions"].([]any); ok && len(conds) > 0 {
			for _, c := range conds {
				b.WriteString("\n    if: ")
				b.WriteString(formatCondition(c))
			}
		}
		if seq, ok := cm["sequence"].([]any); ok {
			for _, a := range seq {
				b.WriteString("\n    then: ")
				b.WriteString(f.formatAction(a))
			}
		}
	}
	return b.String()
}

// formatIfBlock renders an if/then/else block with branch actions.
func (f *NaturalAutomationFormatter) formatIfBlock(actionMap map[string]any) string {
	var b strings.Builder
	b.WriteString("conditional: if/then/else")
	if conds, ok := actionMap["if"].([]any); ok {
		for _, c := range conds {
			b.WriteString("\n  if: ")
			b.WriteString(formatCondition(c))
		}
	}
	if then, ok := actionMap["then"].([]any); ok {
		for _, a := range then {
			b.WriteString("\n  then: ")
			b.WriteString(f.formatAction(a))
		}
	}
	if els, ok := actionMap["else"].([]any); ok {
		for _, a := range els {
			b.WriteString("\n  else: ")
			b.WriteString(f.formatAction(a))
		}
	}
	return b.String()
}

// formatParallelBlock renders a parallel block with each branch.
func (f *NaturalAutomationFormatter) formatParallelBlock(parallelVal any) string {
	items, _ := parallelVal.([]any)
	if len(items) == 0 {
		return "parallel actions"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "parallel: %d branch(es)", len(items))
	for _, item := range items {
		b.WriteString("\n  - ")
		b.WriteString(f.formatAction(item))
	}
	return b.String()
}

func (f *NaturalAutomationFormatter) formatServiceAction(service string, actionMap map[string]any) string {
	target := formatActionTarget(actionMap)
	dataInfo := f.extractDataInfo(actionMap)

	if target != "" {
		return fmt.Sprintf("%s: %s%s", service, target, dataInfo)
	}
	return service + dataInfo
}

func (f *NaturalAutomationFormatter) extractDataInfo(actionMap map[string]any) string {
	data, ok := actionMap["data"].(map[string]any)
	if !ok || len(data) == 0 {
		return ""
	}

	var attrs []string
	for k, v := range data {
		attrs = append(attrs, fmt.Sprintf("%s: %v", k, v))
	}
	slices.Sort(attrs)
	return " (" + strings.Join(attrs, ", ") + ")"
}

func formatMapKeys(m map[string]any, prefix string) string {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return fmt.Sprintf("%s (%s)", prefix, strings.Join(keys, ", "))
}

// =============================================================================
// JSON Formatter
// =============================================================================

// JSONAutomationFormatter produces JSON output for automation data.
type JSONAutomationFormatter struct{}

// NewJSONAutomationFormatter creates a new JSONAutomationFormatter.
func NewJSONAutomationFormatter() *JSONAutomationFormatter {
	return &JSONAutomationFormatter{}
}

// FormatList formats a list of automations as JSON.
func (f *JSONAutomationFormatter) FormatList(
	_ context.Context,
	automations []homeassistant.Automation,
	_ map[string]*homeassistant.AutomationConfig,
	_ AutomationListOptions,
) (string, error) {
	if automations == nil {
		automations = []homeassistant.Automation{}
	}

	// Create compact output without configs for list
	type compactAutomation struct {
		EntityID      string `json:"entity_id"`
		State         string `json:"state"`
		Alias         string `json:"alias,omitempty"`
		LastTriggered string `json:"last_triggered,omitempty"`
	}

	compact := make([]compactAutomation, 0, len(automations))
	for _, auto := range automations {
		compact = append(compact, compactAutomation{
			EntityID:      auto.EntityID,
			State:         auto.State,
			Alias:         auto.FriendlyName,
			LastTriggered: auto.LastTriggered,
		})
	}

	data, err := json.Marshal(compact)
	if err != nil {
		return "", fmt.Errorf("failed to marshal automations: %w", err)
	}
	return string(data), nil
}

// FormatDetail formats a single automation as JSON.
func (f *JSONAutomationFormatter) FormatDetail(
	_ context.Context,
	automation homeassistant.Automation,
) (string, error) {
	data, err := json.Marshal(automation)
	if err != nil {
		return "", fmt.Errorf("failed to marshal automation: %w", err)
	}
	return string(data), nil
}
