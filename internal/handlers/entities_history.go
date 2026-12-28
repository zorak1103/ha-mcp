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

// historySection is the processed history of one requested entity.
type historySection struct {
	entityID string
	result   historyResult
	// exists is false only when the entity has no rows and GetState cannot find it.
	exists bool
	// recorded counts the entity's rows before the state filter.
	recorded int
	// hasStatistics is set only for an entity without shown rows whose state has a state_class.
	hasStatistics bool
}

// defaultRecorderRetention is HA's default purge_keep_days. The configured value is not
// available over the API.
const defaultRecorderRetention = 10 * 24 * time.Hour

// beforeRetention reports whether the whole period is older than the default retention.
func (p *historyParams) beforeRetention() bool {
	return p.endTime.Before(time.Now().Add(-defaultRecorderRetention))
}

// historySectionJSON is one entity's block in the json output: the whole document for one
// entity, one array element per entity for several.
type historySectionJSON struct {
	EntityID string `json:"entity_id"`
	Entries  any    `json:"entries"`
	// TotalCount counts the entity's rows after the state filter and before the limit cut.
	TotalCount int  `json:"total_count"`
	NotFound   bool `json:"not_found,omitempty"`
}

// handleHistory handles mode=history requests (adapted from handleGetHistory).
// One entity renders exactly as it always did; several entities render one section
// each, in request order. state and limit apply to every entity separately.
func (h *ConsolidatedEntityQueryHandlers) handleHistory(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
) (*mcp.ToolsCallResult, error) {
	params, err := parseHistoryParams(args)
	if err != nil {
		return errorResult(err.Error()), nil
	}

	// Attribute-only updates are dropped by HA's default query outside a few domains.
	opts := homeassistant.HistoryOptions{AllUpdates: params.attribute != ""}
	history, err := client.GetHistory(ctx, params.entityIDs, params.startTime, params.endTime, opts)
	if err != nil {
		return errorResult(fmt.Sprintf("Error getting history: %v", err)), nil
	}

	text, err := renderHistory(ctx, client, history, params)
	if err != nil {
		return errorResult(fmt.Sprintf("Error formatting history: %v", err)), nil
	}

	return &mcp.ToolsCallResult{Content: []mcp.ContentBlock{mcp.NewTextContent(text)}}, nil
}

// renderHistory formats the fetched rows as state sections or, with attribute set, as
// that attribute's transitions.
func renderHistory(
	ctx context.Context,
	client homeassistant.Client,
	history map[string][]homeassistant.HistoryEntry,
	params *historyParams,
) (string, error) {
	if params.attribute != "" {
		return renderAttributeHistory(ctx, client, history, params)
	}

	sections := buildHistorySections(ctx, client, history, params)
	if params.format == formatter.FormatNatural {
		return formatHistorySectionsNatural(ctx, client, sections, params)
	}
	return formatHistorySectionsJSON(sections, params)
}

// buildHistorySections applies state and limit to each requested entity's rows. GetState
// is consulted only for entities left without rows, to tell "not found" from "no changes".
func buildHistorySections(
	ctx context.Context,
	client homeassistant.Client,
	history map[string][]homeassistant.HistoryEntry,
	params *historyParams,
) []historySection {
	sections := make([]historySection, 0, len(params.entityIDs))
	for _, id := range params.entityIDs {
		result := processHistoryEntries(history[id], params.stateFilter, params.limit)
		section := historySection{entityID: id, result: result, exists: true, recorded: len(history[id])}
		if len(result.entries) == 0 {
			state, stateErr := client.GetState(ctx, id)
			section.exists = stateErr == nil
			section.hasStatistics = state != nil && formatter.GetStringAttr(state.Attributes, "state_class") != ""
		}
		sections = append(sections, section)
	}
	return sections
}

// formatHistorySectionsNatural renders each entity with the natural formatter, separated by a
// blank line. A first line names the time zone, unless no section shows a timestamp.
func formatHistorySectionsNatural(ctx context.Context, client homeassistant.Client, sections []historySection, params *historyParams) (string, error) {
	header, loc := "", time.UTC
	if slices.ContainsFunc(sections, func(s historySection) bool { return len(s.result.entries) > 0 }) {
		loc = displayLocation(ctx, client)
		header = naturalTimesHeader(loc)
	}

	parts := make([]string, 0, len(sections))
	for _, section := range sections {
		part, err := formatHistorySectionNatural(ctx, section, params, loc)
		if err != nil {
			return "", err
		}
		parts = append(parts, part)
	}
	return header + strings.Join(parts, "\n\n"), nil
}

// formatHistorySectionNatural formats one entity's history using the natural language formatter.
func formatHistorySectionNatural(ctx context.Context, section historySection, params *historyParams, loc *time.Location) (string, error) {
	if section.recorded > 0 && section.result.totalCount == 0 {
		// The recorder has the period, so none of the reasons for a missing history apply.
		return fmt.Sprintf("No history found for %s with state='%s': none of the %d recorded %s in the requested period matches.",
			section.entityID, params.stateFilter, section.recorded, pluralize(section.recorded, "row", "rows")), nil
	}

	opts := formatter.HistoryOptions{
		Verbose:         params.verbose,
		Limit:           params.limit,
		EntityExists:    section.exists,
		BeforeRetention: params.beforeRetention(),
		HasStatistics:   section.hasStatistics,
		Location:        loc,
	}
	if opts.Limit == 0 {
		opts.Limit = 20 // Default limit for natural language history output
	}

	output, err := formatter.NewNaturalFormatter().FormatHistory(ctx, section.entityID, section.result.entries, opts)
	if err != nil {
		return "", err
	}

	// Add filter info if filtered
	if params.stateFilter != "" {
		output += fmt.Sprintf(" (filtered by state='%s')", params.stateFilter)
	}

	// Add truncation notice if applicable
	if section.result.totalCount > len(section.result.entries) {
		output += fmt.Sprintf("\n\n[Showing %d of %d entries. Use limit parameter for more.]",
			len(section.result.entries), section.result.totalCount)
	}

	return output, nil
}

// formatHistorySectionsJSON renders the json format as one JSON document and nothing else: a
// single entity is one historySectionJSON object, several are an array of them in request order.
func formatHistorySectionsJSON(sections []historySection, params *historyParams) (string, error) {
	blocks := make([]historySectionJSON, 0, len(sections))
	for _, section := range sections {
		entries := section.result.entries
		if entries == nil {
			entries = []homeassistant.HistoryEntry{} // an array per entity, never null
		}
		blocks = append(blocks, historySectionJSON{
			EntityID:   section.entityID,
			Entries:    historyEntriesView(entries, params.verbose),
			TotalCount: section.result.totalCount,
			NotFound:   !section.exists,
		})
	}

	var data any = blocks
	if len(blocks) == 1 {
		data = blocks[0]
	}
	output, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	return string(output), nil
}
