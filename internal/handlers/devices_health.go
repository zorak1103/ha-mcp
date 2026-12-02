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

// DeviceHealthReport represents the analysis results for device health.
type DeviceHealthReport struct {
	Issues     []DeviceHealthIssue    `json:"issues"`
	Statistics DeviceHealthStatistics `json:"statistics"`
	// Outages lists config entries whose devices are all unavailable at once; their
	// devices get no all_unavailable issue of their own.
	Outages []DeviceHealthOutage `json:"outages,omitempty"`
	// UncheckedReferenceSources names the config sources ("automation", "script") the
	// in-use scan could not fully read; referenced_by may miss entries from them.
	UncheckedReferenceSources []string `json:"unchecked_reference_sources,omitempty"`
}

// DeviceHealthIssue represents a single health issue detected for a device.
type DeviceHealthIssue struct {
	DeviceID     string `json:"device_id"`
	Name         string `json:"name"`
	Category     string `json:"category"`
	Details      string `json:"details"`
	Manufacturer string `json:"manufacturer,omitempty"`
	// Entities lists the entity IDs the issue is about (all_unavailable, diagnostic_only), sorted.
	Entities []string `json:"entities,omitempty"`
	// UnavailableSince is when the last entity of an all_unavailable device went down (RFC 3339, UTC).
	UnavailableSince string `json:"unavailable_since,omitempty"`
	// ReferencedBy lists the automations and scripts that still use an all_unavailable device.
	ReferencedBy []DeviceReference `json:"referenced_by,omitempty"`
	// Duplicates lists the other devices with the same display name (duplicate_name), sorted.
	Duplicates []string `json:"duplicates,omitempty"`
}

// deviceHealthInput holds the lookups the detectors share. It is built from all
// devices, before the manufacturer filter, so checks that compare devices (such
// as duplicate_name) still see devices outside the filter.
type deviceHealthInput struct {
	configEntries    map[string]homeassistant.ConfigEntryFull
	entitiesByDevice map[string][]homeassistant.EntityRegistryEntry
	devicesByID      map[string]homeassistant.DeviceRegistryEntry
	duplicates       map[string][]string
	states           map[string]homeassistant.Entity
	// outageDevices holds the devices of integration outages; they get no all_unavailable issue.
	outageDevices map[string]bool
	now           time.Time
}

func buildDeviceHealthInput(snapshot *AnalysisSnapshot, configEntries []homeassistant.ConfigEntryFull, now time.Time) *deviceHealthInput {
	devicesByID := make(map[string]homeassistant.DeviceRegistryEntry, len(snapshot.DeviceRegistry))
	for _, device := range snapshot.DeviceRegistry {
		devicesByID[device.ID] = device
	}
	return &deviceHealthInput{
		configEntries:    buildConfigEntryMap(configEntries),
		entitiesByDevice: buildEntitiesByDevice(snapshot.EntityRegistry),
		devicesByID:      devicesByID,
		duplicates:       findDuplicateNames(snapshot.DeviceRegistry),
		states:           buildStateMap(snapshot.AllStates),
		now:              now,
	}
}

// DeviceHealthStatistics provides aggregate counts from the health analysis.
type DeviceHealthStatistics struct {
	TotalDevices       int            `json:"total_devices"`
	HealthyDevices     int            `json:"healthy_devices"`
	ProblematicDevices int            `json:"problematic_devices"`
	ByCategory         map[string]int `json:"by_category"`
}

// handleDeviceHealth handles health mode analysis for devices.
func (h *DeviceQueryHandlers) handleDeviceHealth(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
) (*mcp.ToolsCallResult, error) {
	return h.handleDeviceHealthAnalyze(ctx, client, args)
}

func (h *DeviceQueryHandlers) handleDeviceHealthAnalyze(
	ctx context.Context,
	client homeassistant.Client,
	args map[string]any,
) (*mcp.ToolsCallResult, error) {
	manufacturerFilter, errMsg := stringArgValue("manufacturer", args["manufacturer"])
	if errMsg != "" {
		return errorResult(errMsg), nil
	}
	categoryFilter, errMsg := parseDeviceCategoriesFilter(args)
	if errMsg != "" {
		return errorResult(errMsg), nil
	}

	// Create snapshot for parallel fetching
	snapshot := CreateAnalysisSnapshot(ctx, client)

	// Fetch config entries (needed for orphaned_config_entry and config_entry_error detection)
	configEntries, _ := client.GetConfigEntries(ctx, "")
	in := buildDeviceHealthInput(snapshot, configEntries, h.now())

	var warnings []string
	var outages []DeviceHealthOutage
	if shouldDetect(deviceCategoryAllUnavailable, categoryFilter) {
		if len(in.states) == 0 && len(snapshot.EntityRegistry) > 0 {
			warnings = append(warnings, "entity states could not be read; all_unavailable was not checked")
		}
		outages, in.outageDevices = detectOutages(snapshot.DeviceRegistry, in)
		outages = filterOutagesByManufacturer(outages, in, manufacturerFilter)
	}

	issues := collectDeviceIssues(snapshot.DeviceRegistry, in, categoryFilter, manufacturerFilter)
	unchecked, refWarning := h.attachDeviceReferences(ctx, client, issues, in)
	if refWarning != "" {
		warnings = append(warnings, refWarning)
	}
	report := DeviceHealthReport{
		Issues:                    issues,
		Statistics:                buildDeviceHealthStatistics(len(snapshot.DeviceRegistry), issues, outages),
		Outages:                   outages,
		UncheckedReferenceSources: unchecked,
	}

	format, _ := args["format"].(string)
	return renderDeviceHealthResult(report, format, warnings)
}

// collectDeviceIssues runs every detector on the devices that pass the manufacturer filter.
func collectDeviceIssues(
	devices []homeassistant.DeviceRegistryEntry,
	in *deviceHealthInput,
	categoryFilter map[string]bool,
	manufacturerFilter string,
) []DeviceHealthIssue {
	var issues []DeviceHealthIssue
	for _, device := range devices {
		if manufacturerFilter != "" && device.Manufacturer != manufacturerFilter {
			continue
		}
		issues = append(issues, detectDeviceIssues(device, in, categoryFilter)...)
	}
	return issues
}

// buildDeviceHealthStatistics counts problematic devices over issues and the
// devices of the shown outages; outage devices count under integration_outage.
func buildDeviceHealthStatistics(total int, issues []DeviceHealthIssue, outages []DeviceHealthOutage) DeviceHealthStatistics {
	problematic := make(map[string]bool)
	for _, issue := range issues {
		problematic[issue.DeviceID] = true
	}
	byCategory := countByCategory(issues)
	outageDevices := make(map[string]bool)
	for _, outage := range outages {
		for _, id := range outage.deviceIDs {
			problematic[id] = true
			outageDevices[id] = true
		}
	}
	if len(outageDevices) > 0 {
		byCategory[deviceReportIntegrationOutage] = len(outageDevices)
	}
	return DeviceHealthStatistics{
		TotalDevices:       total,
		HealthyDevices:     total - len(problematic),
		ProblematicDevices: len(problematic),
		ByCategory:         byCategory,
	}
}

// renderDeviceHealthResult formats the report and appends each warning as its own
// WARNING block, so a format=json result's first block stays one JSON document.
func renderDeviceHealthResult(report DeviceHealthReport, format string, warnings []string) (*mcp.ToolsCallResult, error) {
	var res *mcp.ToolsCallResult
	if format == "json" {
		var err error
		if res, err = formatDeviceHealthReportJSON(report); err != nil {
			return nil, err
		}
	} else {
		res = formatDeviceHealthReportNatural(report)
	}
	for _, warning := range warnings {
		res = appendResultWarning(res, warning)
	}
	return res, nil
}

// detectDeviceIssues detects all issues for a single device.
func detectDeviceIssues(
	device homeassistant.DeviceRegistryEntry,
	in *deviceHealthInput,
	categoryFilter map[string]bool,
) []DeviceHealthIssue {
	var issues []DeviceHealthIssue

	issues = append(issues, detectDisabledDevice(device, categoryFilter)...)
	issues = append(issues, detectOrphanedConfigEntries(device, in.configEntries, categoryFilter)...)
	issues = append(issues, detectConfigEntryErrors(device, in.configEntries, categoryFilter)...)
	issues = append(issues, detectNoEntities(device, in.entitiesByDevice, categoryFilter)...)
	issues = append(issues, detectNoConfigEntries(device, categoryFilter)...)
	issues = append(issues, detectAllUnavailable(device, in, categoryFilter)...)
	issues = append(issues, detectDiagnosticOnly(device, in, categoryFilter)...)
	issues = append(issues, detectDuplicateName(device, in, categoryFilter)...)

	return issues
}

func detectDisabledDevice(device homeassistant.DeviceRegistryEntry, filter map[string]bool) []DeviceHealthIssue {
	if !shouldDetect(deviceCategoryDisabled, filter) || device.DisabledBy == "" {
		return nil
	}
	return []DeviceHealthIssue{{
		DeviceID:     device.ID,
		Name:         device.DisplayName(),
		Category:     deviceCategoryDisabled,
		Details:      fmt.Sprintf("disabled by %s", device.DisabledBy),
		Manufacturer: device.Manufacturer,
	}}
}

func detectOrphanedConfigEntries(
	device homeassistant.DeviceRegistryEntry,
	configEntryMap map[string]homeassistant.ConfigEntryFull,
	filter map[string]bool,
) []DeviceHealthIssue {
	if !shouldDetect(deviceCategoryOrphanedConfigEntry, filter) {
		return nil
	}

	var issues []DeviceHealthIssue
	for _, ceID := range device.ConfigEntries {
		if _, found := configEntryMap[ceID]; !found {
			issues = append(issues, DeviceHealthIssue{
				DeviceID:     device.ID,
				Name:         device.DisplayName(),
				Category:     deviceCategoryOrphanedConfigEntry,
				Details:      fmt.Sprintf("references non-existent config entry %s", ceID),
				Manufacturer: device.Manufacturer,
			})
		}
	}
	return issues
}

func detectConfigEntryErrors(
	device homeassistant.DeviceRegistryEntry,
	configEntryMap map[string]homeassistant.ConfigEntryFull,
	filter map[string]bool,
) []DeviceHealthIssue {
	if !shouldDetect(deviceCategoryConfigEntryError, filter) {
		return nil
	}

	var issues []DeviceHealthIssue
	for _, ceID := range device.ConfigEntries {
		if ce, found := configEntryMap[ceID]; found && ce.State != "loaded" {
			issues = append(issues, DeviceHealthIssue{
				DeviceID:     device.ID,
				Name:         device.DisplayName(),
				Category:     deviceCategoryConfigEntryError,
				Details:      fmt.Sprintf("config entry %s has state %s", ceID, ce.State),
				Manufacturer: device.Manufacturer,
			})
		}
	}
	return issues
}

func detectNoEntities(
	device homeassistant.DeviceRegistryEntry,
	entitiesByDevice map[string][]homeassistant.EntityRegistryEntry,
	filter map[string]bool,
) []DeviceHealthIssue {
	if !shouldDetect(deviceCategoryNoEntities, filter) || len(entitiesByDevice[device.ID]) > 0 {
		return nil
	}
	return []DeviceHealthIssue{{
		DeviceID:     device.ID,
		Name:         device.DisplayName(),
		Category:     deviceCategoryNoEntities,
		Details:      "no entities reference this device",
		Manufacturer: device.Manufacturer,
	}}
}

func detectNoConfigEntries(device homeassistant.DeviceRegistryEntry, filter map[string]bool) []DeviceHealthIssue {
	if !shouldDetect(deviceCategoryNoConfigEntries, filter) || len(device.ConfigEntries) > 0 {
		return nil
	}
	return []DeviceHealthIssue{{
		DeviceID:     device.ID,
		Name:         device.DisplayName(),
		Category:     deviceCategoryNoConfigEntries,
		Details:      "device has no config entries",
		Manufacturer: device.Manufacturer,
	}}
}

// Helper functions

// parseDeviceCategoriesFilter reads the categories filter (nil = all). The server
// checks only that "categories" is an array, not its elements against the enum, so
// an unknown or non-string element is refused here: filtering on it would report
// a healthy installation.
func parseDeviceCategoriesFilter(args map[string]any) (map[string]bool, string) {
	categoriesAny, ok := args["categories"].([]any)
	if !ok {
		return nil, ""
	}

	categorySet := make(map[string]bool, len(categoriesAny))
	for i, catAny := range categoriesAny {
		catStr, ok := catAny.(string)
		if !ok {
			return nil, fmt.Sprintf("invalid argument categories: element %d is %T, not a string", i, catAny)
		}
		if !slices.Contains(deviceHealthCategories, catStr) {
			return nil, fmt.Sprintf("invalid argument categories: unknown category %q (valid: %s)",
				catStr, strings.Join(deviceHealthCategories, ", "))
		}
		categorySet[catStr] = true
	}

	if len(categorySet) == 0 {
		return nil, ""
	}
	return categorySet, ""
}

func buildEntitiesByDevice(entities []homeassistant.EntityRegistryEntry) map[string][]homeassistant.EntityRegistryEntry {
	m := make(map[string][]homeassistant.EntityRegistryEntry)
	for _, entity := range entities {
		if entity.DeviceID != "" {
			m[entity.DeviceID] = append(m[entity.DeviceID], entity)
		}
	}
	return m
}

func shouldDetect(category string, filter map[string]bool) bool {
	if filter == nil {
		return true // No filter = detect all
	}
	return filter[category]
}

func countByCategory(issues []DeviceHealthIssue) map[string]int {
	counts := make(map[string]int)
	for _, issue := range issues {
		counts[issue.Category]++
	}
	return counts
}

// Formatting functions

func formatDeviceHealthReportJSON(report DeviceHealthReport) (*mcp.ToolsCallResult, error) {
	data, err := json.Marshal(report)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal report: %w", err)
	}

	return &mcp.ToolsCallResult{
		Content: []mcp.ContentBlock{mcp.NewTextContent(string(data))},
	}, nil
}

// deviceHealthSections is the natural output's section order and titles.
var deviceHealthSections = []struct{ category, title string }{
	{deviceCategoryDisabled, "Disabled Devices"},
	{deviceCategoryOrphanedConfigEntry, "Orphaned Config Entries"},
	{deviceCategoryConfigEntryError, "Config Entry Errors"},
	{deviceCategoryNoEntities, "No Entities"},
	{deviceCategoryNoConfigEntries, "No Config Entries"},
	{deviceCategoryAllUnavailable, "Fully Unavailable Devices"},
	{deviceCategoryDiagnosticOnly, "Diagnostic-Only Devices"},
	{deviceCategoryDuplicateName, "Duplicate Names"},
}

// healthIssueDisplayName renders an issue name on one line for natural output,
// falling back to the unnamed-device label when the device has no name.
func healthIssueDisplayName(issue DeviceHealthIssue) string {
	if name := formatter.SanitizeDisplayName(issue.Name); name != "" {
		return name
	}
	return formatter.UnnamedDeviceLabel
}

func formatDeviceHealthReportNatural(report DeviceHealthReport) *mcp.ToolsCallResult {
	var sb strings.Builder

	sb.WriteString("# Device Health Report\n\n")

	// Summary
	sb.WriteString("## Summary\n")
	fmt.Fprintf(&sb, "- Total devices: %d\n", report.Statistics.TotalDevices)
	fmt.Fprintf(&sb, "- Healthy devices: %d\n", report.Statistics.HealthyDevices)
	fmt.Fprintf(&sb, "- Problematic devices: %d\n\n", report.Statistics.ProblematicDevices)

	writeDeviceHealthOutages(&sb, report.Outages)

	if len(report.Issues) == 0 && len(report.Outages) == 0 {
		sb.WriteString("No issues detected. All devices are healthy.\n")
		return &mcp.ToolsCallResult{
			Content: []mcp.ContentBlock{mcp.NewTextContent(sb.String())},
		}
	}

	if len(report.Issues) == 0 {
		return &mcp.ToolsCallResult{
			Content: []mcp.ContentBlock{mcp.NewTextContent(sb.String())},
		}
	}

	// Issues by category
	sb.WriteString("## Issues\n\n")

	// Group issues by category
	byCategory := make(map[string][]DeviceHealthIssue)
	for _, issue := range report.Issues {
		byCategory[issue.Category] = append(byCategory[issue.Category], issue)
	}

	// Display each category, in section order
	for _, section := range deviceHealthSections {
		issues := byCategory[section.category]
		if len(issues) == 0 {
			continue
		}

		fmt.Fprintf(&sb, "### %s (%d)\n", section.title, len(issues))
		for _, issue := range issues {
			fmt.Fprintf(&sb, "- **%s** (`%s`)", healthIssueDisplayName(issue), issue.DeviceID)
			if issue.Manufacturer != "" {
				fmt.Fprintf(&sb, " [%s]", issue.Manufacturer)
			}
			if issue.Details != "" {
				fmt.Fprintf(&sb, ": %s", issue.Details)
			}
			sb.WriteString("\n")
		}
		sb.WriteString("\n")
	}

	return &mcp.ToolsCallResult{
		Content: []mcp.ContentBlock{mcp.NewTextContent(sb.String())},
	}
}
