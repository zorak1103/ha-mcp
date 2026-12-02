package handlers

import (
	"fmt"
	"strings"
)

// marketplaceYesNo renders a boolean as yes or no.
func marketplaceYesNo(v any) string {
	if b, _ := v.(bool); b {
		return "yes"
	}
	return "no"
}

// formatMarketplaceInfo renders the marketplace/info result.
func formatMarketplaceInfo(data any) string {
	info, ok := data.(map[string]any)
	if !ok {
		return "Marketplace information unavailable"
	}

	parts := []string{
		fmt.Sprintf("Version: %v", info["version"]),
		fmt.Sprintf("Stage: %v", info["stage"]),
		"GitHub connected: " + marketplaceYesNo(info["github_connected"]),
		"Warning accepted: " + marketplaceYesNo(info["warning_accepted"]),
	}
	if categories, ok := info["categories"].([]any); ok {
		names := make([]string, 0, len(categories))
		for _, c := range categories {
			names = append(names, fmt.Sprint(c))
		}
		parts = append(parts, "Categories: "+strings.Join(names, ", "))
	}
	if reason := getMapString(info, "disabled_reason", ""); reason != "" {
		parts = append(parts, "Disabled reason: "+reason)
	}
	parts = append(parts, "Pending tasks: "+marketplaceYesNo(info["has_pending_tasks"]))
	return strings.Join(parts, "\n")
}

// formatMarketplaceList renders a list of repository summaries.
func formatMarketplaceList(data any) string {
	repos, ok := data.([]any)
	if !ok || len(repos) == 0 {
		return "No repositories found"
	}

	lines := make([]string, 0, len(repos)+1)
	lines = append(lines, fmt.Sprintf("%d repositories", len(repos)))
	for _, r := range repos {
		repo, ok := r.(map[string]any)
		if !ok {
			continue
		}
		lines = append(lines, formatMarketplaceListLine(repo))
	}
	return strings.Join(lines, "\n")
}

// formatMarketplaceListLine renders one repository summary line.
func formatMarketplaceListLine(repo map[string]any) string {
	line := fmt.Sprintf("- %s [%s] id=%v (%s)",
		getMapString(repo, "name", "unknown"),
		getMapString(repo, "full_name", ""),
		repo["id"],
		getMapString(repo, "category", ""),
	)
	if installed, _ := repo["installed"].(bool); installed {
		line += fmt.Sprintf(" installed %v", repo["installed_version"])
	}
	if pending, _ := repo["pending_upgrade"].(bool); pending {
		line += fmt.Sprintf(" → %v available", repo["available_version"])
	}
	return line
}

// marketplaceRepositoryFields lists the detail lines of a repository in output order.
var marketplaceRepositoryFields = []struct{ label, key string }{
	{"Name", "name"},
	{"Full name", "full_name"},
	{"ID", "id"},
	{"Category", "category"},
	{"Status", "status"},
	{"Installed version", "installed_version"},
	{"Available version", "available_version"},
	{"Pending update", "pending_upgrade"},
	{"Beta", "beta"},
	{"Custom", "custom"},
	{"Replaces built-in", "replaces_built_in"},
	{"Update entity", "update_entity_id"},
	{"Description", "description"},
}

// formatMarketplaceRepository renders the marketplace/repository/info result.
func formatMarketplaceRepository(data any) string {
	repo, ok := data.(map[string]any)
	if !ok {
		return "Repository information unavailable"
	}

	var parts []string
	for _, f := range marketplaceRepositoryFields {
		value, present := repo[f.key]
		if !present {
			continue
		}
		if b, isBool := value.(bool); isBool {
			parts = append(parts, fmt.Sprintf("%s: %s", f.label, marketplaceYesNo(b)))
			continue
		}
		parts = append(parts, fmt.Sprintf("%s: %v", f.label, value))
	}

	if len(parts) == 0 {
		return "Repository information unavailable"
	}
	return strings.Join(parts, "\n")
}

// formatMarketplaceReleases renders the marketplace/repository/releases result.
func formatMarketplaceReleases(data any) string {
	releases, ok := data.([]any)
	if !ok || len(releases) == 0 {
		return "No releases found"
	}

	var parts []string
	for _, r := range releases {
		rel, ok := r.(map[string]any)
		if !ok {
			continue
		}
		line := fmt.Sprintf("- %v", rel["tag"])
		if prerelease, _ := rel["prerelease"].(bool); prerelease {
			line += " (prerelease)"
		}
		if published := getMapString(rel, "published_at", ""); published != "" {
			line += " — " + published
		}
		parts = append(parts, line)
	}
	return strings.Join(parts, "\n")
}

// formatMarketplaceCritical renders the marketplace/critical/list result.
func formatMarketplaceCritical(data any) string {
	critical, ok := data.([]any)
	if !ok || len(critical) == 0 {
		return "No critical repositories found"
	}

	var parts []string
	for _, c := range critical {
		item, ok := c.(map[string]any)
		if !ok {
			continue
		}
		line := fmt.Sprintf("- %v", item["repository"])
		if reason := getMapString(item, "reason", ""); reason != "" {
			line += ": " + reason
		}
		if acknowledged, _ := item["acknowledged"].(bool); acknowledged {
			line += " (acknowledged)"
		}
		parts = append(parts, line)
	}
	return strings.Join(parts, "\n")
}

// formatMarketplaceReleaseNotes renders the combined release_notes result.
func formatMarketplaceReleaseNotes(data any) string {
	combined, ok := data.(map[string]any)
	if !ok {
		return "Release notes unavailable"
	}

	var notes string
	switch v := combined["release_notes"].(type) {
	case string:
		notes = v
	case map[string]any:
		notes = getMapString(v, "release_notes", "")
	}
	if notes == "" {
		return fmt.Sprintf("No release notes available for repository %v", combined["repository_id"])
	}
	return fmt.Sprintf("Release notes for repository %v (%v):\n\n%s", combined["repository_id"], combined["update_entity_id"], notes)
}
