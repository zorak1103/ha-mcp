package formatter

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// Domain constants
const (
	domainLight = "light"
)

// CompactListCap is the maximum number of entities shown in a single compact or
// per-group natural-language entity list before an overflow note is appended. Keeps
// non-verbose output token-bounded (~3k chars max) regardless of how many entities
// matched a query or fell into one group.
const CompactListCap = 50

// FormatOverflowNote returns the note appended when a list is truncated at
// CompactListCap, so callers outside this package produce byte-identical wording.
func FormatOverflowNote(remaining int) string {
	return fmt.Sprintf("... and %d more (use pagination or verbose=true for full list)", remaining)
}

// State constants
const (
	stateUnknown = "unknown"
	stateIsOff   = "is off"
)

// NaturalFormatter produces human-readable, LLM-optimized output.
type NaturalFormatter struct {
	now time.Time
}

// NewNaturalFormatter creates a new NaturalFormatter.
func NewNaturalFormatter() *NaturalFormatter {
	return &NaturalFormatter{
		now: time.Now(),
	}
}

// WithNow returns a copy of the formatter with a specific time for testing.
func (f *NaturalFormatter) WithNow(now time.Time) *NaturalFormatter {
	return &NaturalFormatter{now: now}
}

// FormatEntity formats a single entity in natural language.
func (f *NaturalFormatter) FormatEntity(_ context.Context, entity homeassistant.Entity) (string, error) {
	return f.formatEntityNL(entity, true), nil
}

// FormatEntityCompact formats a single entity in natural language without the
// "Changed X ago" timestamp suffix (entity_id is still included).
func (f *NaturalFormatter) FormatEntityCompact(_ context.Context, entity homeassistant.Entity) (string, error) {
	return f.formatEntityNL(entity, false), nil
}

// FormatEntities formats a list of entities in natural language.
func (f *NaturalFormatter) FormatEntities(_ context.Context, entities []homeassistant.Entity, opts EntityListOptions) (string, error) {
	if len(entities) == 0 {
		return "No entities found.", nil
	}

	var parts []string

	// Summary statistics
	if opts.IncludeSummary || !opts.Verbose {
		parts = append(parts, f.buildEntitiesSummary(entities))
	}

	// Group by domain or list entities
	switch {
	case opts.GroupByDomain:
		parts = append(parts, f.formatEntitiesByDomain(entities, opts.Verbose))
	case opts.Verbose:
		// List all entities with full detail, including the "Changed X ago" suffix —
		// what distinguishes verbose from the CompactList branch below.
		for _, e := range entities {
			parts = append(parts, "- "+f.formatEntityNL(e, true))
		}
	case opts.CompactList:
		// Compact per-entity list capped at CompactListCap — makes non-verbose output actionable
		capped := entities
		if len(capped) > CompactListCap {
			capped = capped[:CompactListCap]
		}
		lines := make([]string, 0, len(capped)+1)
		for _, e := range capped {
			lines = append(lines, "- "+f.formatEntityNL(e, false))
		}
		if len(entities) > CompactListCap {
			lines = append(lines, FormatOverflowNote(len(entities)-CompactListCap))
		}
		parts = append(parts, strings.Join(lines, "\n"))
	}

	return strings.Join(parts, "\n\n"), nil
}

// FormatHistory formats history entries in natural language.
// entries is one entity's HistoryEntry rows (already filtered and limited by the handler).
// Always shows entries with absolute timestamps; verbose adds attribute details.
func (f *NaturalFormatter) FormatHistory(_ context.Context, entityID string, entries []homeassistant.HistoryEntry, opts HistoryOptions) (string, error) {
	if len(entries) == 0 {
		// Differentiate between "entity not found" vs "entity exists but no history"
		if !opts.EntityExists {
			return fmt.Sprintf(`Entity %s was not found in Home Assistant.

Please verify:
- The entity_id is spelled correctly
- The entity exists in your Home Assistant instance
- You have access permissions to view this entity`, entityID), nil
		}
		return formatNoHistory(entityID, opts), nil
	}

	var parts []string
	friendlyName := entityID

	// Get friendly name from first entry with attributes
	for _, entry := range entries {
		if name := GetStringAttr(entry.Attributes, "friendly_name"); name != "" {
			friendlyName = name
			break
		}
	}

	parts = append(parts, fmt.Sprintf("History for %s: %d state changes.", friendlyName, len(entries)))

	loc := opts.Location
	if loc == nil {
		loc = time.UTC
	}
	limit := opts.Limit
	if limit == 0 {
		limit = 20
	}
	// Clamp to [0, len(entries)] so a negative limit shows nothing and the
	// overflow note counts every entry, and so the slice below is always in range.
	showCount := max(0, min(limit, len(entries)))
	for _, entry := range entries[:showCount] {
		ts := FormatLocalTime(entry.LastChangedTime(), loc, MinuteLayout)
		if opts.Verbose {
			if attrs := formatHistoryAttributes(entry.Attributes); attrs != "" {
				parts = append(parts, fmt.Sprintf("%s → %s (%s)", ts, entry.State, attrs))
			} else {
				parts = append(parts, fmt.Sprintf("%s → %s", ts, entry.State))
			}
		} else {
			parts = append(parts, fmt.Sprintf("%s → %s", ts, entry.State))
		}
	}
	if len(entries) > showCount {
		parts = append(parts, fmt.Sprintf("…and %d more", len(entries)-showCount))
	}

	return strings.Join(parts, "\n"), nil
}

// formatNoHistory explains an empty history of an existing entity, the most likely reason first.
func formatNoHistory(entityID string, opts HistoryOptions) string {
	const retention = "The requested period may be older than the recorder retention (purge_keep_days, default 10 days)"
	reasons := []string{
		"Entity may be excluded from recorder configuration",
		"Entity may have been newly created",
		"No state changes occurred in the requested period",
	}
	if opts.BeforeRetention {
		reasons = slices.Insert(reasons, 0, retention)
	} else {
		reasons = append(reasons, retention)
	}

	var tips []string
	if opts.HasStatistics {
		tips = append(tips, fmt.Sprintf(
			"This entity has a state_class, so long-term statistics may cover the period: query_entities with mode=statistics, statistic_ids=[%q] and the same time range", entityID))
	}
	tips = append(tips,
		"Check recorder configuration to ensure entity is not excluded",
		"For new entities, history may not be available yet",
		"Try increasing the time range if using filters")

	return fmt.Sprintf("No history found for %s.\n\nPossible reasons:\n- %s\n\nTips:\n- %s",
		entityID, strings.Join(reasons, "\n- "), strings.Join(tips, "\n- "))
}

// formatHistoryAttributes formats relevant attributes for verbose history output.
// Skips noisy keys (friendly_name, entity_id). Returns at most 5 key=value pairs.
func formatHistoryAttributes(attrs map[string]any) string {
	if len(attrs) == 0 {
		return ""
	}
	skipKeys := map[string]bool{"friendly_name": true, "entity_id": true}
	keys := make([]string, 0, len(attrs))
	for k := range attrs {
		if !skipKeys[k] {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	const maxAttrs = 5
	if len(keys) > maxAttrs {
		keys = keys[:maxAttrs]
	}
	pairs := make([]string, 0, len(keys))
	for _, k := range keys {
		pairs = append(pairs, fmt.Sprintf("%s=%v", k, attrs[k]))
	}
	return strings.Join(pairs, ", ")
}

// FormatServiceSuccess formats a successful service call response.
func (f *NaturalFormatter) FormatServiceSuccess(_ context.Context, domain, service string, targets []string, _ map[string]any) (string, error) {
	action := formatServiceAction(domain, service)

	if len(targets) == 0 {
		return fmt.Sprintf("OK %s.", action), nil
	}

	if len(targets) == 1 {
		return fmt.Sprintf("OK %s %s.", action, targets[0]), nil
	}

	return fmt.Sprintf("OK %s %d entities.", action, len(targets)), nil
}

// FormatServiceResponse formats a response-type service call with its complete payload.
func (f *NaturalFormatter) FormatServiceResponse(ctx context.Context, domain, service string, targets []string, response map[string]any) (string, error) {
	header, err := f.FormatServiceSuccess(ctx, domain, service, targets, nil)
	if err != nil {
		return "", err
	}
	stateWaitNote := "\n\n(State changes were not polled for this response-type service call)"
	if len(response) == 0 {
		return header + "\n\n(service returned no response data)" + stateWaitNote, nil
	}

	payload, err := json.MarshalIndent(response, "", "  ") //nolint:forbidigo // natural output
	if err != nil {
		return "", fmt.Errorf("failed to marshal service response: %w", err)
	}
	if len(payload) > maxServiceResponseChars {
		truncated := truncateUTF8Bytes(string(payload), maxServiceResponseChars)
		note := fmt.Sprintf("\n\nResponse truncated from %d bytes; narrow the request with start_time, end_time, or entity_id.", len(payload))
		return header + "\n\nResponse:\n" + truncated + note + stateWaitNote, nil
	}
	return header + "\n\nResponse:\n" + string(payload) + stateWaitNote, nil
}

// FormatError formats an error response.
func (f *NaturalFormatter) FormatError(_ context.Context, err error) string {
	return fmt.Sprintf("Error: %s", err.Error())
}

// formatEntityNL formats a single entity with domain-specific details.
func (f *NaturalFormatter) formatEntityNL(entity homeassistant.Entity, includeTime bool) string {
	name := GetFriendlyName(entity.EntityID, entity.Attributes)
	domain := ExtractDomain(entity.EntityID)
	state := entity.State

	var details string
	if isStateMissing(state) {
		// Never reaches the domain wording, which reads every state but "on" as off or closed.
		domain = ""
	}
	switch domain {
	case domainLight:
		details = f.formatLightDetails(entity)
	case "climate":
		details = f.formatClimateDetails(entity)
	case "sensor":
		details = f.formatSensorDetails(entity)
	case "binary_sensor":
		details = f.formatBinarySensorDetails(entity)
	case "switch", "input_boolean":
		details = f.formatSwitchDetails(entity)
	case "cover":
		details = f.formatCoverDetails(entity)
	case "media_player":
		details = f.formatMediaPlayerDetails(entity)
	case "update":
		details = f.formatUpdateDetails(entity)
	default:
		details = fmt.Sprintf("is %s", state)
	}

	result := FormatNameWithID(name, entity.EntityID)
	result = fmt.Sprintf("%s %s", result, details)

	if includeTime && !entity.LastChanged.IsZero() {
		timeSince := FormatTimeSince(entity.LastChanged, f.now)
		if timeSince != stateUnknown {
			result += fmt.Sprintf(". Changed %s", timeSince)
		}
	}

	return result
}

// isStateMissing reports whether state means that Home Assistant has no value for the entity.
func isStateMissing(state string) bool {
	return state == stateUnavailable || state == stateUnknown
}

// formatLightDetails formats light-specific attributes.
func (f *NaturalFormatter) formatLightDetails(entity homeassistant.Entity) string {
	if entity.State != "on" {
		return stateIsOff
	}

	var parts []string
	parts = append(parts, "is on")

	// Brightness
	if brightness := GetIntAttr(entity.Attributes, "brightness"); brightness > 0 {
		percent := BrightnessToPercent(brightness)
		parts = append(parts, fmt.Sprintf("at %d%% brightness", percent))
	}

	// Color temperature
	if colorTemp := GetIntAttr(entity.Attributes, "color_temp_kelvin"); colorTemp > 0 {
		desc := ColorTempToDescription(colorTemp)
		if desc != "" {
			parts = append(parts, fmt.Sprintf("(%s)", desc))
		}
	}

	return strings.Join(parts, " ")
}

// formatClimateDetails formats climate-specific attributes.
func (f *NaturalFormatter) formatClimateDetails(entity homeassistant.Entity) string {
	state := entity.State
	if state == stateOff {
		return stateIsOff
	}

	var parts []string
	parts = append(parts, fmt.Sprintf("is %s", state))

	// Current temperature
	if currentTemp := GetFloatAttr(entity.Attributes, "current_temperature"); currentTemp > 0 {
		parts = append(parts, fmt.Sprintf("at %.1f°", currentTemp))
	}

	// Target temperature
	if targetTemp := GetFloatAttr(entity.Attributes, "temperature"); targetTemp > 0 {
		parts = append(parts, fmt.Sprintf("(target: %.1f°)", targetTemp))
	}

	return strings.Join(parts, " ")
}

// formatSensorDetails formats sensor-specific attributes.
func (f *NaturalFormatter) formatSensorDetails(entity homeassistant.Entity) string {
	state := entity.State
	unit := GetStringAttr(entity.Attributes, "unit_of_measurement")

	if unit != "" {
		return fmt.Sprintf("is %s %s", state, unit)
	}
	return fmt.Sprintf("is %s", state)
}

// formatBinarySensorDetails formats binary_sensor-specific attributes.
func (f *NaturalFormatter) formatBinarySensorDetails(entity homeassistant.Entity) string {
	state := entity.State
	deviceClass := GetStringAttr(entity.Attributes, "device_class")

	// Map device class to human-readable state
	switch deviceClass {
	case "motion":
		if state == "on" {
			return "detected motion"
		}
		return "no motion"
	case "door":
		if state == "on" {
			return "is open"
		}
		return "is closed"
	case "window":
		if state == "on" {
			return "is open"
		}
		return "is closed"
	case "occupancy":
		if state == "on" {
			return "is occupied"
		}
		return "is not occupied"
	case "presence":
		if state == "on" {
			return "is home"
		}
		return "is away"
	case "connectivity":
		if state == "on" {
			return "is connected"
		}
		return "is disconnected"
	default:
		return fmt.Sprintf("is %s", state)
	}
}

// formatSwitchDetails formats switch-specific attributes.
func (f *NaturalFormatter) formatSwitchDetails(entity homeassistant.Entity) string {
	if entity.State == "on" {
		return "is on"
	}
	return stateIsOff
}

// formatCoverDetails formats cover-specific attributes.
func (f *NaturalFormatter) formatCoverDetails(entity homeassistant.Entity) string {
	state := entity.State
	position := GetIntAttr(entity.Attributes, "current_position")

	if position > 0 && position < 100 {
		return fmt.Sprintf("is %s (%d%% open)", state, position)
	}
	return fmt.Sprintf("is %s", state)
}

// formatMediaPlayerDetails formats media_player-specific attributes.
func (f *NaturalFormatter) formatMediaPlayerDetails(entity homeassistant.Entity) string {
	state := entity.State
	if state == stateOff || state == "standby" {
		return stateIsOff
	}

	var parts []string
	parts = append(parts, fmt.Sprintf("is %s", state))

	// Media title
	if title := GetStringAttr(entity.Attributes, "media_title"); title != "" {
		artist := GetStringAttr(entity.Attributes, "media_artist")
		if artist != "" {
			parts = append(parts, fmt.Sprintf("- %s by %s", title, artist))
		} else {
			parts = append(parts, fmt.Sprintf("- %s", title))
		}
	}

	return strings.Join(parts, " ")
}

// formatUpdateDetails formats update-specific attributes.
func (f *NaturalFormatter) formatUpdateDetails(entity homeassistant.Entity) string {
	inProgress, _ := entity.Attributes["in_progress"].(bool)
	if inProgress {
		return "Installing update"
	}

	installedVersion := GetStringAttr(entity.Attributes, "installed_version")
	latestVersion := GetStringAttr(entity.Attributes, "latest_version")

	if entity.State == "on" && installedVersion != "" && latestVersion != "" {
		return fmt.Sprintf("Update available (%s -> %s)", installedVersion, latestVersion)
	}

	if entity.State == stateOff && installedVersion != "" {
		return fmt.Sprintf("Up to date (%s)", installedVersion)
	}

	return fmt.Sprintf("is %s", entity.State)
}

// buildEntitiesSummary builds a summary of entities by domain.
func (f *NaturalFormatter) buildEntitiesSummary(entities []homeassistant.Entity) string {
	total := len(entities)

	// Count by domain
	domains := make(map[string]int)
	for _, e := range entities {
		domains[ExtractDomain(e.EntityID)]++
	}
	unavailable := countState(entities, stateUnavailable)
	unknown := countState(entities, stateUnknown)

	// Build summary
	var parts []string
	parts = append(parts, fmt.Sprintf("%d entities total.", total))

	// Domain counts (sorted)
	var domainParts []string
	sortedDomains := make([]string, 0, len(domains))
	for d := range domains {
		sortedDomains = append(sortedDomains, d)
	}
	slices.Sort(sortedDomains)

	for _, domain := range sortedDomains {
		count := domains[domain]
		domainParts = append(domainParts, fmt.Sprintf("%s: %d", domain, count))
	}
	if len(domainParts) > 0 {
		parts = append(parts, strings.Join(domainParts, ", "))
	}

	// Only unavailable is a warning: unknown is normal for e.g. a new input_text or a notify entity.
	if unavailable > 0 {
		parts = append(parts, fmt.Sprintf("Warning: %d entities unavailable.", unavailable))
	}
	if unknown > 0 {
		parts = append(parts, fmt.Sprintf("Unknown state: %d entities.", unknown))
	}

	return strings.Join(parts, " ")
}

// countState counts the entities whose state is exactly state.
func countState(entities []homeassistant.Entity, state string) int {
	n := 0
	for _, e := range entities {
		if e.State == state {
			n++
		}
	}
	return n
}

// onOffGroupHeader is the header of a light, switch or input_boolean group. The unavailable
// and unknown counts appear only when there are any.
func onOffGroupHeader(domain string, entities []homeassistant.Entity) string {
	on := countState(entities, stateOn)
	unavailable := countState(entities, stateUnavailable)
	unknown := countState(entities, stateUnknown)

	header := fmt.Sprintf("**%s** (%d on, %d off", domain, on, len(entities)-on-unavailable-unknown)
	if unavailable > 0 {
		header += fmt.Sprintf(", %d unavailable", unavailable)
	}
	if unknown > 0 {
		header += fmt.Sprintf(", %d unknown", unknown)
	}
	return header + ")"
}

// formatEntitiesByDomain groups entities by domain and formats them.
func (f *NaturalFormatter) formatEntitiesByDomain(entities []homeassistant.Entity, verbose bool) string {
	// Group by domain
	byDomain := make(map[string][]homeassistant.Entity)
	for _, e := range entities {
		domain := ExtractDomain(e.EntityID)
		byDomain[domain] = append(byDomain[domain], e)
	}

	// Sort domains
	sortedDomains := make([]string, 0, len(byDomain))
	for d := range byDomain {
		sortedDomains = append(sortedDomains, d)
	}
	slices.Sort(sortedDomains)

	var parts []string
	for _, domain := range sortedDomains {
		domainEntities := byDomain[domain]
		parts = append(parts, f.formatDomainGroup(domain, domainEntities, verbose))
	}

	return strings.Join(parts, "\n\n")
}

// formatDomainGroup formats a group of entities from the same domain.
func (f *NaturalFormatter) formatDomainGroup(domain string, entities []homeassistant.Entity, verbose bool) string {
	var parts []string

	// Domain header with count
	header := fmt.Sprintf("**%s** (%d)", domain, len(entities))

	// For lights/switches, show on/off count
	if domain == domainLight || domain == "switch" || domain == "input_boolean" {
		header = onOffGroupHeader(domain, entities)
	}

	parts = append(parts, header)

	// Always show entities when domain grouping is used (explicit grouping)
	// Use compact format if not verbose
	for _, e := range entities {
		parts = append(parts, "- "+f.formatEntityNL(e, verbose))
	}

	return strings.Join(parts, "\n")
}

// formatServiceAction returns a human-readable action description.
func formatServiceAction(domain, service string) string {
	// Common patterns
	switch service {
	case "turn_on":
		return "Turned on"
	case "turn_off":
		return "Turned off"
	case "toggle":
		return "Toggled"
	case "reload":
		return "Reloaded"
	}

	// Domain-specific
	switch domain {
	case domainLight:
		return fmt.Sprintf("Set light %s", service)
	case "climate":
		return fmt.Sprintf("Set climate %s", service)
	default:
		return fmt.Sprintf("Called %s.%s", domain, service)
	}
}
