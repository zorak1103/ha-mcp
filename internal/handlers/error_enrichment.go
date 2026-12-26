package handlers

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// configErrorHint maps HA 400-error bodies to an actionable suggestion. A body
// matches when it contains pattern or matches re; an unset matcher never matches.
// Both see the lowercased primary error text.
type configErrorHint struct {
	pattern    string
	re         *regexp.Regexp
	suggestion string
}

func (h configErrorHint) matches(body string) bool {
	return (h.pattern != "" && strings.Contains(body, h.pattern)) ||
		(h.re != nil && h.re.MatchString(body))
}

// enrichConfigError appends an actionable hint when HA returns a 400 validation
// error whose body matches one of the provided hint patterns. Returns the original
// message unchanged when no match is found or the error is not a 400 APIError.
func enrichConfigError(msg string, err error, hints []configErrorHint) string {
	var apiErr *homeassistant.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 400 {
		return msg
	}
	body := strings.ToLower(primaryErrorText(apiErr.Message))
	for _, hint := range hints {
		if hint.matches(body) {
			return msg + "\n\nHint: " + hint.suggestion
		}
	}
	return msg
}

// primaryErrorText returns the "message" field of the JSON object in an HA error body.
// HA 2026.12 also lists secondary errors in "errors", which must not pick the hint.
// Returns the whole body when it holds no decodable message.
func primaryErrorText(body string) string {
	start := strings.Index(body, "{")
	if start < 0 {
		return body
	}
	var payload struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(body[start:]), &payload); err != nil || payload.Message == "" {
		return body
	}
	return payload.Message
}

//nolint:gochecknoglobals // static lookup tables for error enrichment

// templateSyntaxErrorHint is shared by automation and script hint tables.
const templateSyntaxErrorHint = "Jinja2 template syntax error. \"unexpected '}'\" " +
	"(or similar) usually means an unbalanced brace — check that every '{{' has a " +
	"matching '}}' and every '{%' a matching '%}', and look for a stray or missing " +
	"brace. If the braces are balanced, the expression may be too complex for one " +
	"block: split it into multiple '{% set %}' lines and keep the final '{{ ... }}' " +
	"simple (chaining filters like from_json with and/or in one block can also trip " +
	"the parser). Example: {% set days = states('input_text.x') %}" +
	"{% set empty = days in ['unknown','unavailable',''] %}{{ empty }}. " +
	"The data[...] path shown in the error above identifies which template failed."

// HA (seen on 2026.12) reports an unknown key as "not a valid option at '<path>'", with
// an optional ", did you mean 'x'?" before the path; older versions say "extra keys not
// allowed".
var (
	unknownKeyRe = regexp.MustCompile(`not a valid option[^"]* at '`)

	// sunWhichKeyRe matches an unknown key named 'which' at any path.
	sunWhichKeyRe = regexp.MustCompile(`not a valid option[^"]* at '(?:[^']*\.)?which'`)

	// legacyTriggerShapeRe matches options/target directly on a trigger (top level or in a
	// wait_for_trigger at any depth), or as the bare key older versions report. Other
	// paths, such as an action's target, must not match.
	legacyTriggerShapeRe = regexp.MustCompile(
		`not a valid option[^"]* at '(?:(?:triggers?|(?:[^']*\.)?wait_for_trigger)(?:\[\d+\])?\.)?(?:options|target)'`)

	// waitTriggerShapeRe is the script variant: scripts have triggers only in
	// wait_for_trigger, so a bare options/target must keep the script hint.
	waitTriggerShapeRe = regexp.MustCompile(
		`not a valid option[^"]* at '(?:[^']*\.)?wait_for_trigger(?:\[\d+\])?\.(?:options|target)'`)
)

// legacyTriggerShapeHint explains HA's "not a valid option at 'triggers[N].options'" (or ".target'")
// rejection of a legacy trigger written in the purpose-specific shape.
const legacyTriggerShapeHint = "If this is a legacy trigger type (state, numeric_state, time, ...), it takes flat keys, " +
	"not the purpose-specific shape. Move the contents of options to the trigger's top level, e.g. \"for\", " +
	"and put entity_id at the top level instead of under target. " +
	"target/options are only for purpose-specific triggers such as power.crossed_threshold."

var automationErrorHints = []configErrorHint{
	{
		// Must precede the generic unknown-key entry, which matches the same messages.
		re:         legacyTriggerShapeRe,
		suggestion: legacyTriggerShapeHint,
	},
	{
		// Specific match before the generic unknown-key entry.
		pattern:    "data['which']",
		re:         sunWhichKeyRe,
		suggestion: "'which' is not a valid key for the sun condition. Use: {\"condition\": \"state\", \"entity_id\": \"sun.sun\", \"state\": \"above_horizon\"} or \"below_horizon\" instead.",
	},
	{
		pattern:    "extra keys not allowed",
		re:         unknownKeyRe,
		suggestion: "The config contains an unrecognized key. Common mistakes: (1) 'sun' condition does not exist — use {\"condition\": \"state\", \"entity_id\": \"sun.sun\", \"state\": \"above_horizon\"} instead. (2) Check that trigger/condition/action keys match the HA schema for that type.",
	},
	{
		pattern:    "required key not provided",
		suggestion: "A required field is missing. Triggers need 'trigger' (type) key; conditions need 'condition' key; actions need 'action' (service) key.",
	},
	{
		pattern:    "expected a list",
		suggestion: "The 'trigger', 'condition', or 'automation_action' field must be an array (list), not a single object.",
	},
	{
		pattern:    "unable to find action",
		suggestion: "The service name in 'action' may be wrong. Use 'domain.service' format, e.g. 'light.turn_on', 'notify.mobile_app'. Check available services with call_service tool.",
	},
	{
		// Specific match before the generic "invalid template" catch-all below.
		pattern:    "templatesyntaxerror",
		suggestion: templateSyntaxErrorHint,
	},
	{
		pattern:    "invalid template",
		suggestion: "Template syntax error. HA uses Jinja2: {{ states('sensor.x') }}, {{ is_state('entity', 'on') }}, etc.",
	},
}

var scriptErrorHints = []configErrorHint{
	{
		// Must precede the generic unknown-key entry, which matches the same messages.
		re:         waitTriggerShapeRe,
		suggestion: legacyTriggerShapeHint,
	},
	{
		pattern:    "extra keys not allowed",
		re:         unknownKeyRe,
		suggestion: "The script config contains an unrecognized key. Script actions use the 'action' key (not 'service'). Check that all sequence step keys match the HA schema.",
	},
	{
		pattern:    "required key not provided",
		suggestion: "A required field is missing from the script config. Each sequence step needs an 'action' key.",
	},
	{
		// Specific match before the generic "invalid template" catch-all below.
		pattern:    "templatesyntaxerror",
		suggestion: templateSyntaxErrorHint,
	},
	{
		pattern:    "invalid template",
		suggestion: "Template syntax error in script. HA uses Jinja2: {{ states('sensor.x') }}, {{ is_state('entity', 'on') }}, etc.",
	},
}

var sceneErrorHints = []configErrorHint{
	{
		pattern:    "extra keys not allowed",
		re:         unknownKeyRe,
		suggestion: "The scene config contains an unrecognized key. Entity entries use 'state' and attribute keys only — remove any unknown fields.",
	},
	{
		pattern:    "required key not provided",
		suggestion: "A required field is missing from the scene config. Each entity entry needs at least a 'state' field.",
	},
}
