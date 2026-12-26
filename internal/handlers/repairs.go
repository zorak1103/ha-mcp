package handlers

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/zorak1103/ha-mcp/internal/handlers/formatter"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

const (
	repairsActionList = "list"

	// repairsArgAction reuses the existing constant: another raw "action" literal reaches
	// goconst's min-occurrences (see schemaTypeObject).
	repairsArgAction             = usedInAction
	repairsArgIncludeDescription = "include_description"

	repairsTranslationCategory = "issues"
	repairsFallbackLanguage    = "en"
)

// repairSeverities lists the severities Home Assistant uses, most severe first.
var repairSeverities = []string{"critical", "error", "warning"}

// RepairsHandlers provides handlers for Home Assistant repair issues.
type RepairsHandlers struct{}

// NewRepairsHandlers creates a new RepairsHandlers instance.
func NewRepairsHandlers() *RepairsHandlers {
	return &RepairsHandlers{}
}

// RegisterTools registers all repair-related tools with the registry.
func (h *RepairsHandlers) RegisterTools(registry *mcp.Registry) {
	registry.RegisterTool(h.manageRepairsTool(), h.handleManageRepairs)
}

// manageRepairsTool returns the tool definition for repair issues.
func (h *RepairsHandlers) manageRepairsTool() mcp.Tool {
	return mcp.Tool{
		Name: "manage_repairs",
		Description: "List Home Assistant repair issues (Settings > Repairs): problems that Home Assistant and integrations report, " +
			"such as broken references, deprecations and failed setups. Use action=list to find issues, and again after a fix to verify that the issue is gone. " +
			"Home Assistant leaves out issues whose config entry is disabled, so a missing issue is not always a fixed one.",
		InputSchema: mcp.JSONSchema{
			Type: schemaTypeObject,
			Properties: map[string]mcp.JSONSchema{
				repairsArgAction: {
					Type:        "string",
					Enum:        []string{repairsActionList},
					Description: "Action to perform: 'list' to retrieve repair issues",
				},
				"domain": {
					Type:        "string",
					Description: "Only issues reported by or about this integration (case-insensitive exact match on domain or issue_domain, e.g. 'mqtt'). Default: all",
				},
				"severity": {
					Type:        "string",
					Enum:        repairSeverities,
					Description: "Only issues with this severity. Default: all",
				},
				"include_ignored": {
					Type:        "boolean",
					Description: "Also list issues the user has ignored. Default: false (only their number is shown)",
				},
				repairsArgIncludeDescription: {
					Type:        "boolean",
					Description: "Include the issue descriptions. Default: true. Set to false to reduce token usage.",
				},
				"format": formatParamSchema(""),
			},
			Required: []string{repairsArgAction},
		},
	}
}

// handleManageRepairs dispatches to the appropriate action handler.
func (h *RepairsHandlers) handleManageRepairs(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
) (*mcp.ToolsCallResult, error) {
	action := getString(args, repairsArgAction)
	if action != repairsActionList {
		return errorResult(fmt.Sprintf("invalid action %q: must be one of [%s]", action, repairsActionList)), nil
	}
	return h.handleRepairsList(ctx, client, args)
}

// handleRepairsList fetches, filters and formats the repair issues.
func (h *RepairsHandlers) handleRepairsList(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
) (*mcp.ToolsCallResult, error) {
	filter, err := parseRepairsFilter(args)
	if err != nil {
		return errorResult(err.Error()), nil
	}

	issues, err := client.ListRepairIssues(ctx)
	if err != nil {
		return errorResult(fmt.Sprintf("error listing repair issues: %v", err)), nil
	}

	shown, ignoredHidden := filter.apply(issues)
	sortRepairIssues(shown)

	list := repairsList{IgnoredHidden: ignoredHidden, Count: len(shown), Issues: []repairIssueView{}}
	loc := time.UTC
	if len(shown) > 0 {
		var resources map[string]string
		resources, loc, err = loadRepairTexts(ctx, client, shown)
		if err != nil {
			list.Note = fmt.Sprintf("Issue texts could not be loaded (%v); showing translation keys and placeholders.", err)
		}
		list.Issues = repairIssueViews(shown, resources, filter.includeDescription)
	}

	if getString(args, "format") == formatJSON {
		return jsonResult(list)
	}
	return textResult(formatRepairsNatural(list, filter, loc)), nil
}

// repairsFilter holds the parsed arguments of action=list.
type repairsFilter struct {
	domain             string
	severity           string
	includeIgnored     bool
	includeDescription bool
}

// parseRepairsFilter reads the arguments strictly, so a wrong type is an error and not "no filter".
func parseRepairsFilter(args map[string]any) (repairsFilter, error) {
	filter := repairsFilter{includeDescription: true}
	if err := readStringFilters(args, []stringFilterField{
		{"domain", &filter.domain},
		{"severity", &filter.severity},
	}); err != nil {
		return filter, err
	}

	var err error
	if filter.includeIgnored, err = parseBoolArg(args, "include_ignored"); err != nil {
		return filter, err
	}
	if _, present := args[repairsArgIncludeDescription]; present {
		filter.includeDescription, err = parseBoolArg(args, repairsArgIncludeDescription)
	}
	return filter, err
}

// apply returns the issues to show and the number of ignored issues that were left out although
// they match the domain and severity filters.
func (f repairsFilter) apply(issues []homeassistant.RepairIssue) (shown []homeassistant.RepairIssue, ignoredHidden int) {
	for _, issue := range issues {
		if f.domain != "" && !strings.EqualFold(issue.Domain, f.domain) && !strings.EqualFold(issue.IssueDomain, f.domain) {
			continue
		}
		if f.severity != "" && issue.Severity != f.severity {
			continue
		}
		if issue.Ignored && !f.includeIgnored {
			ignoredHidden++
			continue
		}
		shown = append(shown, issue)
	}
	return shown, ignoredHidden
}

// sortRepairIssues orders by severity (unknown last), then newest first. An unreadable creation
// time sorts last within its severity.
func sortRepairIssues(issues []homeassistant.RepairIssue) {
	rank := func(severity string) int {
		if i := slices.Index(repairSeverities, severity); i >= 0 {
			return i
		}
		return len(repairSeverities)
	}
	slices.SortStableFunc(issues, func(a, b homeassistant.RepairIssue) int {
		// A failed parse yields the zero time, which is older than any real one.
		createdA, _ := time.Parse(time.RFC3339, a.Created)
		createdB, _ := time.Parse(time.RFC3339, b.Created)
		return cmp.Or(cmp.Compare(rank(a.Severity), rank(b.Severity)), createdB.Compare(createdA))
	})
}

// loadRepairTexts loads the translations for the given issues in Home Assistant's language, and
// its time zone. On an error the zone is still usable and the issues can be shown without texts.
func loadRepairTexts(
	ctx context.Context,
	client homeassistant.Client,
	issues []homeassistant.RepairIssue,
) (map[string]string, *time.Location, error) {
	cfg, err := client.GetConfig(ctx)
	if err != nil {
		return nil, time.UTC, err
	}
	language := repairsFallbackLanguage
	if cfg != nil && cfg.Language != "" {
		language = cfg.Language
	}

	domains := make(map[string]struct{}, len(issues))
	for _, issue := range issues {
		domains[issue.Domain] = struct{}{}
	}
	resources, err := client.GetTranslations(ctx, language, repairsTranslationCategory, slices.Sorted(maps.Keys(domains)))
	return resources, locationFromConfig(cfg), err
}

// repairIssueView is a repair issue with its resolved texts.
type repairIssueView struct {
	homeassistant.RepairIssue
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

// repairsList is the result of action=list, and its format=json document.
type repairsList struct {
	Count         int               `json:"count"`
	IgnoredHidden int               `json:"ignored_hidden"`
	Note          string            `json:"note,omitempty"`
	Issues        []repairIssueView `json:"issues"`
}

func repairIssueViews(issues []homeassistant.RepairIssue, resources map[string]string, includeDescription bool) []repairIssueView {
	views := make([]repairIssueView, 0, len(issues))
	for _, issue := range issues {
		view := repairIssueView{RepairIssue: issue}
		view.Title, view.Description = repairIssueText(issue, resources)
		if !includeDescription {
			view.Description = ""
		}
		views = append(views, view)
	}
	return views
}

// formatRepairsNatural renders the list for reading, with times in loc.
func formatRepairsNatural(list repairsList, filter repairsFilter, loc *time.Location) string {
	if list.Count == 0 {
		return emptyRepairsText(list.IgnoredHidden, filter)
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "%s\n%s\n", repairsHeader(list, filter.includeIgnored), naturalTimesLine(loc))
	if list.Note != "" {
		fmt.Fprintf(&sb, "%s\n", list.Note)
	}
	for _, issue := range list.Issues {
		sb.WriteString("\n")
		writeRepairIssue(&sb, issue, loc)
	}
	return sb.String()
}

// repairsHeader counts the shown issues and names the ignored ones, shown or not.
func repairsHeader(list repairsList, includeIgnored bool) string {
	noun := pluralize(list.Count, "issue", "issues")
	if !includeIgnored {
		header := fmt.Sprintf("Found %d open repair %s", list.Count, noun)
		if list.IgnoredHidden > 0 {
			header += fmt.Sprintf(" (%d ignored not shown)", list.IgnoredHidden)
		}
		return header
	}

	header := fmt.Sprintf("Found %d repair %s", list.Count, noun)
	ignored := 0
	for _, issue := range list.Issues {
		if issue.Ignored {
			ignored++
		}
	}
	if ignored > 0 {
		header += fmt.Sprintf(" (%d ignored)", ignored)
	}
	return header
}

// emptyRepairsText says that nothing is left to show, and that ignored issues exist if so.
func emptyRepairsText(ignoredHidden int, filter repairsFilter) string {
	text := "No open repair issues found"
	if filter.includeIgnored {
		text = "No repair issues found"
	}
	if filter.domain != "" || filter.severity != "" {
		text += " matching the given filters"
	}
	text += "."
	if ignoredHidden > 0 {
		text += fmt.Sprintf(" %d ignored %s not shown; use include_ignored=true to list %s.",
			ignoredHidden, pluralize(ignoredHidden, "issue", "issues"), pluralize(ignoredHidden, "it", "them"))
	}
	return text
}

// writeRepairIssue writes one issue as a block of lines.
func writeRepairIssue(sb *strings.Builder, issue repairIssueView, loc *time.Location) {
	fmt.Fprintf(sb, "[%s] %s\n", cmp.Or(strings.ToUpper(issue.Severity), "UNKNOWN"), issue.Title)
	writeRepairLine(sb, "Issue", issue.Domain+" / "+issue.IssueID)
	if issue.IssueDomain != issue.Domain {
		writeRepairLine(sb, "For integration", issue.IssueDomain)
	}
	if issue.TranslationKey != issue.IssueID {
		writeRepairLine(sb, "Translation key", issue.TranslationKey)
	}
	writeRepairLine(sb, "Created", repairStatusText(issue.RepairIssue, loc))
	writeRepairLine(sb, "Description", issue.Description)
	writeRepairLine(sb, "Placeholders", repairPlaceholdersText(issue.TranslationPlaceholders))
	writeRepairLine(sb, "Learn more", issue.LearnMoreURL)
}

// writeRepairLine writes "  label: value", indenting further lines of the value alike. An empty
// value writes nothing.
func writeRepairLine(sb *strings.Builder, label, value string) {
	if value != "" {
		fmt.Fprintf(sb, "  %s: %s\n", label, strings.ReplaceAll(value, "\n", "\n  "))
	}
}

// repairStatusText is the "Created" line's value: creation time, fixable, ignored and breaks-in.
func repairStatusText(issue homeassistant.RepairIssue, loc *time.Location) string {
	text := issue.Created
	if created, err := time.Parse(time.RFC3339, issue.Created); err == nil {
		text = formatter.FormatLocalTime(created, loc, formatter.MinuteLayout)
	}
	if issue.IsFixable {
		text += " | Fixable: yes"
	} else {
		text += " | Fixable: no"
	}
	if issue.Ignored {
		text += " | Ignored: yes"
		if issue.DismissedVersion != "" {
			text += fmt.Sprintf(" (since %s)", issue.DismissedVersion)
		}
	}
	if issue.BreaksInHAVersion != "" {
		text += " | Breaks in: " + issue.BreaksInHAVersion
	}
	return text
}

// repairPlaceholdersText renders the placeholders as "name=value" pairs sorted by name.
func repairPlaceholdersText(placeholders map[string]any) string {
	pairs := make([]string, 0, len(placeholders))
	for _, name := range slices.Sorted(maps.Keys(placeholders)) {
		pairs = append(pairs, name+"="+repairPlaceholderText(placeholders[name]))
	}
	return strings.Join(pairs, ", ")
}
