package handlers

import (
	"errors"
	"fmt"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// configWriteKind names a config domain in a write-outcome message.
type configWriteKind struct {
	title string // "Automation"
	noun  string // "automation"
	tool  string // "manage_automation"
}

var (
	automationWriteKind = configWriteKind{title: "Automation", noun: "automation", tool: "manage_automation"}
	scriptWriteKind     = configWriteKind{title: "Script", noun: "script", tool: "manage_script"}
)

// writeOutcomeUnknownResult reports a write that may already have been applied (err wraps
// homeassistant.ErrOutcomeUnknown) as an error result that tells the caller to check the
// config before retrying. It returns (nil, false) for every other error so callers keep
// their existing error text.
func writeOutcomeUnknownResult(kind configWriteKind, action, id string, err error) (*mcp.ToolsCallResult, bool) {
	if !errors.Is(err, homeassistant.ErrOutcomeUnknown) {
		return nil, false
	}
	cause := ""
	if c := outcomeUnknownCause(err); c != "" {
		cause = " (" + c + ")"
	}
	return errorResult(fmt.Sprintf("%s '%s': %s outcome unknown - Home Assistant did not confirm the write%s. "+
		"The change may already be applied: check it with %s action=get before retrying. "+
		"get shows the change only after Home Assistant has reloaded the %s, which can take several seconds, "+
		"so re-check after a short wait (a blind retry of create can add a duplicate)",
		kind.title, id, action, cause, kind.tool, kind.noun)), true
}

// outcomeUnknownCause returns err's text without homeassistant.ErrOutcomeUnknown's
// own sentence, which the outcome-unknown result already says in its own words.
func outcomeUnknownCause(err error) string {
	sentinel := homeassistant.ErrOutcomeUnknown.Error()
	text := strings.Replace(err.Error(), sentinel+": ", "", 1)
	text = strings.Replace(text, sentinel, "", 1)
	return strings.TrimSuffix(strings.TrimSpace(text), ":")
}
