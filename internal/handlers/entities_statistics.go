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

const (
	// statisticsNaturalRowCap caps the rows shown per statistic id when no limit is given.
	statisticsNaturalRowCap = 50

	statisticsPeriod5Minute = "5minute"
	statisticsPeriodDefault = "hour"
)

// statisticsParams holds the parsed parameters of a mode=statistics query.
type statisticsParams struct {
	ids        []string
	period     string
	start, end time.Time
	page       PaginationParams
}

// parseStatisticsParams extracts and validates all mode=statistics parameters.
func parseStatisticsParams(args map[string]any) (*statisticsParams, error) {
	ids, err := parseStatisticIDs(args)
	if err != nil {
		return nil, err
	}

	start, end, err := parseTimeRange(args)
	if err != nil {
		return nil, err
	}
	if !start.Before(end) {
		return nil, fmt.Errorf("the start of the time range (%s) must be before its end (%s)",
			start.Format(time.RFC3339), end.Format(time.RFC3339))
	}

	period := getStringArg(args, "period")
	if period == "" {
		period = statisticsPeriodDefault
	}

	page, err := ParsePaginationParams(args, buildStatisticsFiltersMap(args, ids, period))
	if err != nil {
		return nil, fmt.Errorf("error parsing pagination parameters: %w", err)
	}

	return &statisticsParams{ids: ids, period: period, start: start, end: end, page: page}, nil
}

// parseStatisticIDs extracts statistic_ids from args. An element that is not a non-empty
// string is an error, never silently dropped.
func parseStatisticIDs(args map[string]any) ([]string, error) {
	raw := args["statistic_ids"]
	if isAbsentArg(raw) {
		return nil, fmt.Errorf("statistic_ids is required")
	}
	return parseNonEmptyStringArray("statistic_ids", raw)
}

// buildStatisticsFiltersMap creates a map of filter values for the pagination hash. The time
// arguments go in as supplied: a relative window resolves to other times on every call, which
// would invalidate each cursor.
func buildStatisticsFiltersMap(args map[string]any, statIDs []string, period string) map[string]any {
	filters := map[string]any{"statistic_ids": statIDs, "period": period}
	for _, key := range []string{"start_time", "end_time", "hours"} {
		if v := args[key]; !isAbsentArg(v) {
			filters[key] = v
		}
	}
	return filters
}

// handleStatistics handles mode=statistics requests.
func (h *ConsolidatedEntityQueryHandlers) handleStatistics(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
) (*mcp.ToolsCallResult, error) {
	params, err := parseStatisticsParams(args)
	if err != nil {
		return errorResult(err.Error()), nil
	}

	statistics, err := client.GetStatistics(ctx, params.ids, params.period, params.start, params.end)
	if err != nil {
		return errorResult(fmt.Sprintf("Error getting statistics: %v", err)), nil
	}

	if formatter.ParseFormat(getStringArg(args, "format")) == formatter.FormatNatural {
		return successResult(formatStatisticsNatural(statistics, params, displayLocation(ctx, client))), nil
	}

	// JSON format (backward compatible), a page shrunk to the byte budget
	render := func(page PaginatedResponse[homeassistant.StatisticsResult]) ([]byte, error) {
		items := page.Items
		if items == nil {
			items = []homeassistant.StatisticsResult{} // an array, never null
		}
		result, marshalErr := json.Marshal(items)
		if marshalErr != nil {
			return nil, marshalErr
		}
		return buildPaginatedStatisticsResponse(page, result, params), nil
	}
	_, response, err := ApplyBudgetedPagination(statistics, params.page, mcp.JSONResponseBudgetFromContext(ctx), render)
	if err != nil {
		return errorResult(fmt.Sprintf("Error formatting statistics: %v", err)), nil
	}

	return successResult(string(response)), nil
}

// formatStatisticsNatural renders one page of statistics grouped by statistic id, with times in
// loc. It names the queried range and every requested id without data in it.
func formatStatisticsNatural(statistics []homeassistant.StatisticsResult, params *statisticsParams, loc *time.Location) string {
	paginated := ApplyPagination(statistics, params.page)
	groupedStats := make(map[string][]homeassistant.StatisticsResult)
	var statIDs []string // in request order, as the rows are
	for _, stat := range paginated.Items {
		if _, seen := groupedStats[stat.StatisticID]; !seen {
			statIDs = append(statIDs, stat.StatisticID)
		}
		groupedStats[stat.StatisticID] = append(groupedStats[stat.StatisticID], stat)
	}

	var output strings.Builder
	fmt.Fprintf(&output, "Statistics for %d %s, period %s, %s:\n\n", len(statIDs), pluralize(len(statIDs), "entity", "entities"),
		params.period, formatTimeRange(params.start, params.end, loc))

	for _, statID := range statIDs {
		writeStatisticRows(&output, statID, groupedStats[statID], params.page.Limit == 0, loc)
	}
	writeMissingStatistics(&output, statistics, params)

	if paginated.Pagination.HasMore && paginated.Pagination.NextCursor != nil {
		fmt.Fprintf(&output, "\n[Page %d of results. Use cursor='%s' for next page]",
			(paginated.Pagination.Offset/params.page.Limit)+1,
			*paginated.Pagination.NextCursor)
	}
	return output.String()
}

// writeStatisticRows writes one statistic's rows; capped keeps only the newest ones.
func writeStatisticRows(output *strings.Builder, statID string, stats []homeassistant.StatisticsResult, capped bool, loc *time.Location) {
	fmt.Fprintf(output, "## %s\n%d data points\n\n", statID, len(stats))
	if hidden := len(stats) - statisticsNaturalRowCap; capped && hidden > 0 {
		fmt.Fprintf(output, "(%d older rows not shown; pass limit to page through all of them, or use a longer period)\n", hidden)
		stats = stats[hidden:]
	}
	for _, stat := range stats {
		if values := formatStatValues(stat); values != "" {
			fmt.Fprintf(output, "- %s: %s\n", stat.StartTime().In(loc).Format(time.RFC3339), values)
		}
	}
	output.WriteString("\n")
}

// writeMissingStatistics names the requested ids that have no row in the whole range, not
// just on the current page.
func writeMissingStatistics(output *strings.Builder, statistics []homeassistant.StatisticsResult, params *statisticsParams) {
	present := make(map[string]bool, len(params.ids))
	for _, stat := range statistics {
		present[stat.StatisticID] = true
	}
	missing := slices.DeleteFunc(slices.Clone(params.ids), func(id string) bool { return present[id] })
	if len(missing) == 0 {
		return
	}
	fmt.Fprintf(output, "No statistics in this range for: %s\n", strings.Join(missing, ", "))
	if params.period == statisticsPeriod5Minute {
		output.WriteString("5minute statistics are purged with the recorder history (purge_keep_days, default 10 days); use period=hour or longer for older data.\n")
	}
}

// formatStatValues formats individual stat fields.
func formatStatValues(stat homeassistant.StatisticsResult) string {
	var values []string

	if stat.Mean != nil {
		values = append(values, fmt.Sprintf("mean=%.2f", *stat.Mean))
	}
	if stat.Min != nil {
		values = append(values, fmt.Sprintf("min=%.2f", *stat.Min))
	}
	if stat.Max != nil {
		values = append(values, fmt.Sprintf("max=%.2f", *stat.Max))
	}
	if stat.Sum != nil {
		values = append(values, fmt.Sprintf("sum=%.2f", *stat.Sum))
	}
	if stat.State != nil {
		values = append(values, fmt.Sprintf("state=%.2f", *stat.State))
	}
	if stat.Change != nil {
		values = append(values, fmt.Sprintf("change=%.2f", *stat.Change))
	}

	return strings.Join(values, ", ")
}

// statisticsTimeRange is the queried window in a paginated json response.
type statisticsTimeRange struct {
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
}

// paginatedStatisticsResponse wraps statistics output with the queried window and pagination metadata.
type paginatedStatisticsResponse struct {
	Items      json.RawMessage     `json:"items"`
	TimeRange  statisticsTimeRange `json:"time_range"`
	Pagination PaginationMetadata  `json:"pagination"`
}

// buildPaginatedStatisticsResponse creates the final response JSON.
func buildPaginatedStatisticsResponse(paginated PaginatedResponse[homeassistant.StatisticsResult], itemsOutput []byte, params *statisticsParams) []byte {
	// If no pagination was applied (limit=0), return items directly for backwards compatibility
	if paginated.Pagination.Limit == 0 {
		return itemsOutput
	}

	result, _ := json.Marshal(paginatedStatisticsResponse{
		Items:      itemsOutput,
		TimeRange:  statisticsTimeRange{StartTime: params.start.Format(time.RFC3339), EndTime: params.end.Format(time.RFC3339)},
		Pagination: paginated.Pagination,
	})
	return result
}
