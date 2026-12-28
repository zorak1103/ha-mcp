package handlers

import (
	"fmt"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/handlers/formatter"
)

// formatRegistry formats the registry section for natural language output.
func (h *AnalysisHandlers) formatRegistry(parts []string, reg *RegistryInfo) []string {
	parts = append(parts, "\nRegistry:")
	if reg.Platform != "" {
		parts = append(parts, fmt.Sprintf("- Platform: %s", reg.Platform))
	}
	if reg.AreaName != "" {
		parts = append(parts, fmt.Sprintf("- Area: %s (%s)", reg.AreaName, reg.AreaID))
	} else if reg.AreaID != "" {
		parts = append(parts, fmt.Sprintf("- Area: %s", reg.AreaID))
	}
	parts = h.formatDeviceDetails(parts, reg)
	if len(reg.Labels) > 0 {
		parts = append(parts, fmt.Sprintf("- Labels: %s", strings.Join(reg.Labels, ", ")))
	}
	if len(reg.Aliases) > 0 {
		parts = append(parts, fmt.Sprintf("- Aliases: %s", strings.Join(reg.Aliases, ", ")))
	}
	if reg.DisabledBy != "" {
		parts = append(parts, fmt.Sprintf("- Disabled by: %s", reg.DisabledBy))
	}
	if reg.HiddenBy != "" {
		parts = append(parts, fmt.Sprintf("- Hidden by: %s", reg.HiddenBy))
	}
	return parts
}

// formatDeviceDetails formats the device line: name, manufacturer and model,
// then the device id in parentheses (the id alone when nothing else is known).
func (h *AnalysisHandlers) formatDeviceDetails(parts []string, reg *RegistryInfo) []string {
	if reg.DeviceName == "" && reg.Manufacturer == "" && reg.Model == "" && reg.DeviceID == "" {
		return parts
	}
	device := reg.DeviceName
	if reg.Manufacturer != "" || reg.Model != "" {
		extra := strings.TrimSpace(reg.Manufacturer + " " + reg.Model)
		if extra != "" && device != "" {
			device = fmt.Sprintf("%s [%s]", device, extra)
		} else if extra != "" {
			device = extra
		}
	}
	if reg.DeviceID != "" {
		if device == "" {
			device = reg.DeviceID
		} else {
			device = fmt.Sprintf("%s (%s)", device, reg.DeviceID)
		}
	}
	return append(parts, fmt.Sprintf("- Device: %s", device))
}

func (h *AnalysisHandlers) generateEntitySummary(analysis *EntityAnalysis) string {
	var parts []string

	// Entity info
	name := analysis.EntityID
	if analysis.FriendlyName != "" {
		name = analysis.FriendlyName
	}
	status := "is currently " + analysis.State
	if analysis.NoState != "" {
		status = "has no state (" + analysis.NoState + ")"
	}
	parts = append(parts, fmt.Sprintf("'%s' (%s) %s.", name, analysis.Domain, status))
	if hint := deletedEntityHint(analysis); hint != "" {
		parts = append(parts, hint)
	}

	// References
	if analysis.References.TotalReferences == 0 {
		parts = append(parts, fmt.Sprintf(
			"No references found (scanned: %s).",
			strings.Join(analysis.References.ScannedSources, ", "),
		))
	} else {
		refParts := []string{}
		if len(analysis.References.Automations) > 0 {
			refParts = append(refParts, fmt.Sprintf("%d automation(s)", len(analysis.References.Automations)))
		}
		if len(analysis.References.Scripts) > 0 {
			refParts = append(refParts, fmt.Sprintf("%d script(s)", len(analysis.References.Scripts)))
		}
		if len(analysis.References.Scenes) > 0 {
			refParts = append(refParts, fmt.Sprintf("%d scene(s)", len(analysis.References.Scenes)))
		}
		if len(analysis.References.Groups) > 0 {
			refParts = append(refParts, fmt.Sprintf("%d group(s)", len(analysis.References.Groups)))
		}
		if len(analysis.References.Dashboards) > 0 {
			refParts = append(refParts, fmt.Sprintf("%d dashboard(s)", len(analysis.References.Dashboards)))
		}
		if len(analysis.References.HelperTemplates) > 0 {
			refParts = append(refParts, fmt.Sprintf("%d helper template(s)", len(analysis.References.HelperTemplates)))
		}
		parts = append(parts, fmt.Sprintf("Referenced by %s.", strings.Join(refParts, ", ")))
	}

	if len(analysis.References.FailedSources) > 0 {
		parts = append(parts, formatScanFailureWarning(analysis.References.FailedOutcomes))
	}

	// Automation details
	for _, auto := range analysis.References.Automations {
		usedInStr := strings.Join(auto.UsedIn, ", ")
		autoName := auto.Alias
		if autoName == "" {
			autoName = auto.EntityID
		}
		parts = append(parts, fmt.Sprintf("- Automation '%s' uses it in: %s", autoName, usedInStr))
	}

	return strings.Join(parts, " ")
}

// formatAnalysisNatural formats an EntityAnalysis in natural language.
func (h *AnalysisHandlers) formatAnalysisNatural(analysis *EntityAnalysis, verbose bool) string {
	var parts []string

	// Entity info with friendly name
	name := analysis.FriendlyName
	if name == "" {
		name = analysis.EntityID
	}
	if analysis.NoState != "" {
		parts = append(parts,
			fmt.Sprintf("%s has no state (%s)", formatter.FormatNameWithID(name, analysis.EntityID), analysis.NoState),
			fmt.Sprintf("Domain: %s", analysis.Domain),
		)
	} else {
		parts = append(parts,
			fmt.Sprintf("%s is %s", formatter.FormatNameWithID(name, analysis.EntityID), analysis.State),
			fmt.Sprintf("Domain: %s | Last changed: %s", analysis.Domain, analysis.LastChanged),
		)
	}

	if hint := deletedEntityHint(analysis); hint != "" {
		parts = append(parts, hint)
	}

	// Registry metadata
	if analysis.Registry != nil {
		parts = h.formatRegistry(parts, analysis.Registry)
	}

	// References section
	if analysis.References.TotalReferences == 0 {
		parts = append(parts, fmt.Sprintf(
			"\nNo references found (scanned: %s).",
			strings.Join(analysis.References.ScannedSources, ", "),
		))
	} else {
		parts = h.formatReferences(parts, analysis.References, verbose)
	}

	if len(analysis.References.FailedSources) > 0 {
		parts = append(parts, formatScanFailureWarning(analysis.References.FailedOutcomes))
	}

	// History
	if len(analysis.History) > 0 {
		parts = h.formatHistory(parts, analysis.History)
	}

	return strings.Join(parts, "\n")
}

func (h *AnalysisHandlers) formatReferences(parts []string, refs *EntityReferences, verbose bool) []string {
	parts = append(parts, fmt.Sprintf("\nReferences (%d total):", refs.TotalReferences))
	parts = h.formatAutomationRefs(parts, refs.Automations, verbose)
	parts = h.formatScriptRefs(parts, refs.Scripts, verbose)

	// Scenes
	if len(refs.Scenes) > 0 {
		parts = append(parts, fmt.Sprintf("- %d scenes:", len(refs.Scenes)))
		for _, scene := range refs.Scenes {
			parts = append(parts, fmt.Sprintf("  • %s", scene.EntityID))
		}
	}

	// Groups
	if len(refs.Groups) > 0 {
		parts = append(parts, fmt.Sprintf("- %d groups:", len(refs.Groups)))
		for _, group := range refs.Groups {
			parts = append(parts, fmt.Sprintf("  • %s", group))
		}
	}

	// Area references
	if len(refs.AreaReferences) > 0 {
		parts = append(parts, fmt.Sprintf("- Area references: %d", len(refs.AreaReferences)))
	}

	// Dashboards
	if len(refs.Dashboards) > 0 {
		parts = append(parts, fmt.Sprintf("- %d dashboard(s):", len(refs.Dashboards)))
		for _, dash := range refs.Dashboards {
			label := dash.URLPath
			if label == "" {
				label = "default"
			}
			parts = append(parts, fmt.Sprintf("  • %s (%d location(s))", label, len(dash.Paths)))
		}
	}

	// Helper templates
	if len(refs.HelperTemplates) > 0 {
		parts = append(parts, fmt.Sprintf("- %d helper template(s):", len(refs.HelperTemplates)))
		for _, ht := range refs.HelperTemplates {
			parts = append(parts, fmt.Sprintf("  • %s (%s)", ht.EntityID, strings.Join(ht.Fields, ", ")))
		}
	}

	return parts
}

func (h *AnalysisHandlers) formatAutomationRefs(parts []string, autos []AutomationReference, verbose bool) []string {
	if len(autos) == 0 {
		return parts
	}
	parts = append(parts, fmt.Sprintf("- %d automations:", len(autos)))
	for _, auto := range autos {
		name := auto.Alias
		if name == "" {
			name = auto.EntityID
		}
		parts = append(parts, fmt.Sprintf("  • %s (%s, %s)", name, auto.State, strings.Join(auto.UsedIn, "+")))
		for _, rp := range auto.Paths {
			parts = append(parts, formatReferencePath(rp))
		}
		if verbose {
			for _, ex := range auto.Excerpts {
				parts = append(parts, fmt.Sprintf("    %s: %s", ex.Section, ex.Summary))
			}
		}
	}
	return parts
}

func (h *AnalysisHandlers) formatScriptRefs(parts []string, scripts []ScriptReference, verbose bool) []string {
	if len(scripts) == 0 {
		return parts
	}
	parts = append(parts, fmt.Sprintf("- %d scripts:", len(scripts)))
	for _, script := range scripts {
		name := script.FriendlyName
		if name == "" {
			name = script.EntityID
		}
		parts = append(parts, fmt.Sprintf("  • %s (%s)", name, script.UsedIn))
		for _, rp := range script.Paths {
			parts = append(parts, formatReferencePath(rp))
		}
		if verbose {
			for _, ex := range script.Excerpts {
				parts = append(parts, fmt.Sprintf("    %s: %s", ex.Section, ex.Summary))
			}
		}
	}
	return parts
}

// formatReferencePath formats a single ReferencePath as an indented line.
func formatReferencePath(rp ReferencePath) string {
	if rp.Context != "" {
		return fmt.Sprintf("    %s  (%s)", rp.Path, rp.Context)
	}
	return fmt.Sprintf("    %s", rp.Path)
}

func (h *AnalysisHandlers) formatHistory(parts []string, history []HistoryEntry) []string {
	totalCount := len(history)
	parts = append(parts, fmt.Sprintf("\nHistory (last 24h): %d state changes", totalCount))

	// Show up to 10 most recent changes
	const maxEntries = 10
	showCount := totalCount
	if showCount > maxEntries {
		showCount = maxEntries
	}

	// Start from the end to show newest entries first
	startIdx := totalCount - showCount
	for i := startIdx; i < totalCount; i++ {
		entry := history[i]
		parts = append(parts, fmt.Sprintf("- State: %s at %s", entry.State, entry.LastChanged))
	}

	// Add truncation message if we're showing a subset
	if totalCount > maxEntries {
		parts = append(parts, fmt.Sprintf("(Showing %d of %d changes)", showCount, totalCount))
	}

	return parts
}

// formatDependenciesNatural formats EntityDependencies in natural language.
func (h *AnalysisHandlers) formatDependenciesNatural(deps *EntityDependencies) string {
	var parts []string

	// Entity info
	name := deps.FriendlyName
	if name == "" {
		name = deps.EntityID
	}
	parts = append(parts, fmt.Sprintf("%s (%s) - %s", deps.EntityID, name, deps.Type))

	if deps.configMissing {
		parts = append(parts, "\n"+deps.Summary)
		return strings.Join(parts, "\n")
	}

	// Dependencies section
	d := deps.Dependencies
	totalDeps := len(d.Triggers) + len(d.Conditions) + len(d.Actions)
	if totalDeps+len(d.Variables)+len(d.Services)+len(d.Areas)+len(d.Devices) == 0 {
		parts = append(parts, "\nNo entity dependencies found.")
		return strings.Join(parts, "\n")
	}

	parts = append(parts, "\nDependencies:")
	parts = appendDependencyEntries(parts, "Triggers", d.Triggers)
	parts = appendDependencyEntries(parts, "Conditions", d.Conditions)
	parts = appendDependencyEntries(parts, "Actions", d.Actions)
	parts = appendDependencyNames(parts, "Variables", d.Variables)
	parts = appendDependencyNames(parts, "Services", d.Services)
	parts = appendDependencyNames(parts, "Areas", d.Areas)
	parts = appendDependencyNames(parts, "Devices", d.Devices)
	parts = appendDependencyNames(parts, "Not found as entities (deleted, or no entity ID)", deps.UnknownReferences)
	if deps.ReferenceCheckError != "" {
		parts = append(parts, "- Note: "+deps.ReferenceCheckError)
	}

	// Summary
	if totalDeps > 0 {
		parts = append(parts, fmt.Sprintf("\nSummary: Uses %d entities across triggers, conditions, and actions.", totalDeps))
	}

	return strings.Join(parts, "\n")
}

// appendDependencyEntries appends a line with the count and entity IDs of entries, if any.
func appendDependencyEntries(parts []string, label string, entries []DependencyEntry) []string {
	if len(entries) == 0 {
		return parts
	}
	ids := make([]string, len(entries))
	for i, e := range entries {
		ids[i] = e.EntityID
	}
	return append(parts, fmt.Sprintf("- %s (%d): %s", label, len(ids), strings.Join(ids, ", ")))
}

// appendDependencyNames appends a line listing names, if any.
func appendDependencyNames(parts []string, label string, names []string) []string {
	if len(names) == 0 {
		return parts
	}
	return append(parts, fmt.Sprintf("- %s: %s", label, strings.Join(names, ", ")))
}
