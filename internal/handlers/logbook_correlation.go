package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/zorak1103/ha-mcp/internal/handlers/formatter"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// correlationSingleEntityHint explains why a correlation call with fewer than 2 entities can
// never produce a group (shouldIncludeGroup needs 2 distinct entities).
const correlationSingleEntityHint = "correlation mode compares events across entities and needs at least 2 entity_ids; " +
	"use mode=entries to list one entity's events"

// CorrelationReport represents logbook event correlations.
type CorrelationReport struct {
	EntityIDs    []string           `json:"entity_ids"`
	TimeRange    string             `json:"time_range"`
	TotalEvents  int                `json:"total_events"`
	Correlations []CorrelationGroup `json:"correlations"`
	Hint         string             `json:"hint,omitempty"`
}

// CorrelationGroup represents events that occurred within the time window.
type CorrelationGroup struct {
	Timestamp string            `json:"timestamp"`
	Events    []CorrelatedEvent `json:"events"`
}

// CorrelatedEvent represents a single event in a correlation group.
type CorrelatedEvent struct {
	EntityID string `json:"entity_id"`
	State    string `json:"state"`
	When     string `json:"when"`
	Name     string `json:"name"`
	DelayMs  int64  `json:"delay_ms"`
}

// handleCorrelation handles correlation mode requests.
func (h *LogbookHandlers) handleCorrelation(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
) (*mcp.ToolsCallResult, error) {
	// Parse and validate entity_ids
	rawIDs, ok := args[attrEntityIDs]
	if !ok || isAbsentArg(rawIDs) {
		return errorResult("entity_ids is required for correlation mode"), nil
	}
	entityIDs, err := parseStrictEntityIDList(attrEntityIDs, rawIDs)
	if err != nil {
		return errorResult(err.Error()), nil
	}

	// Parse time range
	loc := displayLocation(ctx, client)
	startTime, endTime, err := parseLogbookTimes(args, loc)
	if err != nil {
		return errorResult(fmt.Sprintf("Invalid time format: %v", err)), nil
	}

	// Fetch and build correlation report
	maxTimeDelta := getMaxTimeDelta(args)
	allEntries, failed := fetchLogbookEntriesForCorrelation(ctx, client, entityIDs, startTime, endTime)
	if len(failed) == len(entityIDs) {
		return errorResult("Could not fetch the logbook for any entity: " + formatScanFailureWarning(failed)), nil
	}
	correlations := buildCorrelationGroups(allEntries, maxTimeDelta)

	// Build and format report; partial fetch failures are reported as a second block
	// so a format=json first block stays valid JSON.
	report := buildCorrelationReport(entityIDs, formatTimeRange(startTime, endTime, loc), allEntries, correlations)
	res := formatCorrelationOutput(report, args, loc)
	return appendResultWarning(res, formatScanFailureWarning(failed)), nil
}

// fetchLogbookEntriesForCorrelation fetches and parses logbook entries for all entity IDs,
// one GetLogbook call per entity. It returns one failed ScanOutcome per entity whose
// fetch failed, in input order.
func fetchLogbookEntriesForCorrelation(
	ctx context.Context,
	client homeassistant.Client,
	entityIDs []string,
	startTime, endTime time.Time,
) ([]correlationEntry, []ScanOutcome) {
	allEntries := make([]correlationEntry, 0)
	var failed []ScanOutcome

	for _, entityID := range entityIDs {
		entries, fetchErr := client.GetLogbook(ctx, startTime.Format(time.RFC3339), endTime.Format(time.RFC3339), []string{entityID})
		if fetchErr != nil {
			failed = append(failed, ScanOutcome{Source: entityID, Err: fetchErr})
			continue
		}

		for _, entry := range entries {
			timestamp, parseErr := parseTimeString(entry.When)
			if parseErr != nil {
				continue
			}

			allEntries = append(allEntries, correlationEntry{
				Timestamp: timestamp,
				EntityID:  entry.EntityID,
				Name:      entry.Name,
				State:     entry.State,
				When:      entry.When,
			})
		}
	}

	// Sort by timestamp
	slices.SortFunc(allEntries, func(a, b correlationEntry) int {
		return a.Timestamp.Compare(b.Timestamp)
	})

	return allEntries, failed
}

// buildCorrelationReport creates the correlation report structure.
func buildCorrelationReport(
	entityIDs []string,
	timeRange string,
	allEntries []correlationEntry,
	correlations []CorrelationGroup,
) CorrelationReport {
	report := CorrelationReport{
		EntityIDs:    entityIDs,
		TimeRange:    timeRange,
		TotalEvents:  len(allEntries),
		Correlations: correlations,
	}
	if len(entityIDs) < 2 {
		report.Hint = correlationSingleEntityHint
	}
	return report
}

// formatCorrelationOutput formats the correlation report based on format parameter; loc is the
// zone of the natural timestamps.
func formatCorrelationOutput(report CorrelationReport, args map[string]any, loc *time.Location) *mcp.ToolsCallResult {
	formatStr := getString(args, "format")
	format := formatter.ParseFormat(formatStr)

	var output string
	if format == formatter.FormatJSON {
		data, marshalErr := json.Marshal(report)
		if marshalErr != nil {
			return errorResult(fmt.Sprintf("Error formatting correlation report: %v", marshalErr))
		}
		output = string(data)
	} else {
		output = formatCorrelationNatural(report, loc)
	}

	return successResult(output)
}

// correlationEntry represents a logbook entry with parsed timestamp.
type correlationEntry struct {
	Timestamp time.Time
	EntityID  string
	Name      string
	State     string
	When      string
}

// getMaxTimeDelta extracts max_time_delta_seconds from args.
func getMaxTimeDelta(args map[string]any) time.Duration {
	if delta, ok := args["max_time_delta_seconds"]; ok {
		switch v := delta.(type) {
		case float64:
			return time.Duration(v) * time.Second
		case int:
			return time.Duration(v) * time.Second
		}
	}
	return 60 * time.Second // default: 60 seconds
}

// buildCorrelationGroups groups events within maxTimeDelta of each other.
func buildCorrelationGroups(entries []correlationEntry, maxTimeDelta time.Duration) []CorrelationGroup {
	if len(entries) == 0 {
		return []CorrelationGroup{}
	}

	groups := make([]CorrelationGroup, 0)
	currentGroup := []correlationEntry{entries[0]}
	groupStartTime := entries[0].Timestamp

	for i := 1; i < len(entries); i++ {
		entry := entries[i]
		timeSinceGroupStart := entry.Timestamp.Sub(groupStartTime)

		if timeSinceGroupStart <= maxTimeDelta {
			// Add to current group
			currentGroup = append(currentGroup, entry)
		} else {
			// Finalize current group if it has multiple entities
			if shouldIncludeGroup(currentGroup) {
				groups = append(groups, buildGroup(currentGroup, groupStartTime))
			}

			// Start new group
			currentGroup = []correlationEntry{entry}
			groupStartTime = entry.Timestamp
		}
	}

	// Don't forget the last group
	if shouldIncludeGroup(currentGroup) {
		groups = append(groups, buildGroup(currentGroup, groupStartTime))
	}

	return groups
}

// shouldIncludeGroup checks if a group should be included (multiple entities or interesting pattern).
func shouldIncludeGroup(group []correlationEntry) bool {
	if len(group) < 2 {
		return false
	}

	// Check if group has events from different entities
	entitySet := make(map[string]bool)
	for _, entry := range group {
		entitySet[entry.EntityID] = true
	}

	return len(entitySet) > 1
}

// buildGroup converts a slice of correlation entries into a CorrelationGroup.
func buildGroup(entries []correlationEntry, groupStartTime time.Time) CorrelationGroup {
	events := make([]CorrelatedEvent, 0, len(entries))

	for _, entry := range entries {
		delayMs := entry.Timestamp.Sub(groupStartTime).Milliseconds()
		events = append(events, CorrelatedEvent{
			EntityID: entry.EntityID,
			State:    entry.State,
			When:     entry.When,
			Name:     entry.Name,
			DelayMs:  delayMs,
		})
	}

	return CorrelationGroup{
		Timestamp: groupStartTime.Format(time.RFC3339),
		Events:    events,
	}
}

// formatCorrelationNatural formats correlation report in natural language. Group times are in
// loc, the zone the "Time Range" line names.
func formatCorrelationNatural(report CorrelationReport, loc *time.Location) string {
	var result strings.Builder

	fmt.Fprintf(&result, "Logbook Correlation Analysis\n\n")
	fmt.Fprintf(&result, "Entities: %s\n", strings.Join(report.EntityIDs, ", "))
	fmt.Fprintf(&result, "Time Range: %s\n", report.TimeRange)
	fmt.Fprintf(&result, "Total Events: %d\n", report.TotalEvents)
	fmt.Fprintf(&result, "Correlated Groups: %d\n\n", len(report.Correlations))

	if report.Hint != "" {
		fmt.Fprintf(&result, "%s.", report.Hint)
		return result.String()
	}
	if len(report.Correlations) == 0 {
		result.WriteString("No correlated events found. Events from different entities did not occur within the time window.")
		return result.String()
	}

	result.WriteString("Correlations (events within time window):\n\n")
	for i, group := range report.Correlations {
		groupTime, _ := parseTimeString(group.Timestamp)
		fmt.Fprintf(&result, "%d. %s\n", i+1, formatter.FormatLocalTime(groupTime, loc, "2006-01-02 15:04:05"))

		for _, event := range group.Events {
			if event.DelayMs == 0 {
				fmt.Fprintf(&result, "   - %s: %s\n", event.Name, event.State)
			} else {
				fmt.Fprintf(&result, "   - %s: %s (+%dms)\n", event.Name, event.State, event.DelayMs)
			}
		}
		result.WriteString("\n")
	}

	return strings.TrimSuffix(result.String(), "\n")
}
