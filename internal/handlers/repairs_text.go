package handlers

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

const (
	repairTitleSuffix       = ".title"
	repairDescriptionSuffix = ".description"
)

// repairPlaceholder matches a {name} placeholder in a translated text.
var repairPlaceholder = regexp.MustCompile(`\{(\w+)\}`)

// repairIssueText resolves an issue's title and description from Home Assistant's "issues"
// translations. Without a title it returns "<domain>: <key>", as the HA frontend does; without
// a description it returns "".
func repairIssueText(issue homeassistant.RepairIssue, resources map[string]string) (title, description string) {
	key := issue.TranslationKey
	if key == "" {
		key = issue.IssueID
	}
	prefix := fmt.Sprintf("component.%s.issues.%s", issue.Domain, key)

	title = fillRepairPlaceholders(resources[prefix+repairTitleSuffix], issue.TranslationPlaceholders)
	if title == "" {
		title = fmt.Sprintf("%s: %s", issue.Domain, key)
	}
	description = fillRepairPlaceholders(repairDescriptionTemplate(prefix, resources), issue.TranslationPlaceholders)
	return title, description
}

// repairDescriptionTemplate returns the description text below prefix. Fixable issues usually
// have none of their own; theirs is in a repair flow step: init, confirm, or the first by name.
func repairDescriptionTemplate(prefix string, resources map[string]string) string {
	if text := resources[prefix+repairDescriptionSuffix]; text != "" {
		return text
	}

	stepPrefix := prefix + ".fix_flow.step."
	var otherSteps []string
	for key, text := range resources {
		step, isStep := strings.CutPrefix(key, stepPrefix)
		step, isDescription := strings.CutSuffix(step, repairDescriptionSuffix)
		if isStep && isDescription && text != "" && !strings.Contains(step, ".") {
			otherSteps = append(otherSteps, step)
		}
	}
	slices.Sort(otherSteps)

	for _, step := range append([]string{"init", "confirm"}, otherSteps...) {
		if text := resources[stepPrefix+step+repairDescriptionSuffix]; text != "" {
			return text
		}
	}
	return ""
}

// fillRepairPlaceholders replaces every {name} in one pass, so a value that itself contains
// {name} is not expanded again. An unknown placeholder stays as it is.
func fillRepairPlaceholders(text string, placeholders map[string]any) string {
	return repairPlaceholder.ReplaceAllStringFunc(text, func(match string) string {
		value, ok := placeholders[match[1:len(match)-1]]
		if !ok {
			return match
		}
		return repairPlaceholderText(value)
	})
}

// repairPlaceholderText renders a placeholder value: strings as they are, null as "", and
// anything else a custom integration sends as JSON.
func repairPlaceholderText(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	default:
		data, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(data)
	}
}
