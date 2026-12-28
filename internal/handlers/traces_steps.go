package handlers

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zorak1103/ha-mcp/internal/handlers/formatter"
)

// Bounds of the "Steps:" section of a natural trace.
const (
	maxTraceStepLines      = 100 // step lines in execution order
	maxTraceLateErrors     = 20  // further lines for later steps with an error
	maxTraceVariables      = 20  // changed variables per step
	maxTraceValueRunes     = 100 // one variable or condition detail value
	maxTraceResultRunes    = 200 // target ids, event data, unknown result keys
	maxTraceErrorRunes     = 500 // one error text
	maxTraceTemplateErrors = 5   // template errors per step

	// haTraceNodeMaxLen is ACTION_TRACE_NODE_MAX_LEN in homeassistant/helpers/script.py: per step
	// path HA keeps only this many elements, the newest ones. Condition paths are not limited.
	haTraceNodeMaxLen = 20
)

// Path segments, config keys and step types of a trace.
const (
	traceKeyAction     = "action"
	traceKeySequence   = "sequence"
	traceKeyThen       = "then"
	traceKeyElse       = "else"
	traceKeyDefault    = "default"
	traceKeyOnComplete = "on_complete"
	traceKeyOnTimeout  = "on_timeout"
	traceKeyCondition  = "condition"
	traceKeyConditions = "conditions"
	traceKeyTrigger    = "trigger"
	traceKeyTriggers   = "triggers"
	traceKeyIf         = "if"
	traceKeyChoose     = "choose"
	traceKeyParallel   = "parallel"
	traceKeyRepeat     = "repeat"
	traceKeyVariables  = "variables"
	traceKeyDelay      = "delay"
	traceKeyEvent      = "event"
	traceKeyScene      = "scene"
	traceKeyStop       = "stop"
	traceKeyWait       = "wait"
	traceKeyEnabled    = "enabled"
	traceKeyResult     = "result"
	traceKeyError      = "error"
	traceKeyTplErrors  = "template_errors"
)

const (
	traceRunningNote  = "the run is still executing, so offsets can shift: read again from offset 0 once it has stopped"
	traceDisabledText = "disabled, skipped"
	traceEmptyText    = "\"\"" // an empty string value
)

// traceStepLists are the path segments followed by the index of a script step.
var traceStepLists = []string{
	traceKeyAction, traceKeySequence, traceKeyThen, traceKeyElse, traceKeyDefault, traceKeyOnComplete, traceKeyOnTimeout,
}

// traceElement is one recorded element of trace[path] (TraceElement.as_dict in HA's helpers/trace.py).
type traceElement struct {
	path    string
	segs    []string
	data    map[string]any
	index   int // position among the elements of path
	total   int // number of elements of path
	ts      time.Time
	hasTime bool
}

func (e traceElement) label() string {
	if e.total < 2 {
		return ""
	}
	n := len(e.segs)
	if e.total >= haTraceNodeMaxLen && n > 1 && slices.Contains(traceStepLists, e.segs[n-2]) {
		return fmt.Sprintf(" (%d of the last %d)", e.index+1, e.total)
	}
	return fmt.Sprintf(" (%d/%d)", e.index+1, e.total)
}

// collectTraceElements returns every element of a trace's path map in execution order, skipping
// malformed entries. The order comes from the timestamps: HA's own order is the insertion order of
// the path map, which JSON decoding into a Go map loses.
func collectTraceElements(trace map[string]any) []traceElement {
	var elements []traceElement
	for path, raw := range trace {
		list, _ := raw.([]any)
		first := len(elements)
		for _, item := range list {
			data, ok := item.(map[string]any)
			if !ok {
				continue
			}
			el := traceElement{path: path, segs: strings.Split(path, "/"), data: data, index: len(elements) - first}
			ts, err := time.Parse(time.RFC3339, getMapString(data, "timestamp", ""))
			el.ts, el.hasTime = ts, err == nil
			elements = append(elements, el)
		}
		for i := first; i < len(elements); i++ {
			elements[i].total = len(elements) - first
		}
	}
	slices.SortFunc(elements, compareTraceElements)
	return elements
}

// compareTraceElements orders by timestamp, then path, then element index. Elements without a
// timestamp come after all others, which keeps the order total.
func compareTraceElements(a, b traceElement) int {
	switch {
	case a.hasTime && !b.hasTime:
		return -1
	case !a.hasTime && b.hasTime:
		return 1
	case a.hasTime && !a.ts.Equal(b.ts):
		return a.ts.Compare(b.ts)
	}
	return cmp.Or(
		slices.CompareFunc(a.segs, b.segs, compareTraceSegments),
		cmp.Compare(a.index, b.index),
	)
}

// compareTraceSegments orders the segments of two paths at the same position: numbers by value and
// before names, the names HA evaluates first before the others.
func compareTraceSegments(a, b string) int {
	numA, errA := strconv.Atoi(a)
	numB, errB := strconv.Atoi(b)
	switch {
	case errA == nil && errB == nil:
		return cmp.Or(cmp.Compare(numA, numB), cmp.Compare(a, b))
	case errA == nil:
		return -1
	case errB == nil:
		return 1
	}
	return cmp.Or(cmp.Compare(traceSegmentRank(a), traceSegmentRank(b)), cmp.Compare(a, b))
}

func traceSegmentRank(seg string) int {
	switch seg {
	case traceKeyTrigger:
		return 0
	case traceKeyCondition, traceKeyIf:
		return 1
	default:
		return 2
	}
}

// formatTraceSteps renders the executed path of a trace/get response as a "Steps:" section with one
// line per recorded element, skipping the first offset elements. It returns "" when nothing is
// recorded and no offset is given.
//
// offset counts elements in execution order, so late errors printed ahead of their place do not
// move the offset the next call continues with.
func formatTraceSteps(response map[string]any, offset int) string {
	trace, _ := response["trace"].(map[string]any)
	elements := collectTraceElements(trace)
	total := len(elements)
	stopped := getMapString(response, "state", "") == "stopped"
	// While a run executes, HA drops old elements of a looping step, which moves the later ones.
	rangeNote, note := "", ""
	if !stopped {
		rangeNote, note = "; "+traceRunningNote, " ("+traceRunningNote+")"
	}
	switch {
	case total == 0 && offset == 0:
		return ""
	case offset >= total:
		return fmt.Sprintf("Steps:\nNo steps at offset=%d: this run has %d recorded step(s)%s.", offset, total, note)
	}

	r := &traceStepRenderer{
		config:  traceConfigNode{kind: traceNodeRoot, value: response["config"]},
		stopped: stopped,
		byPath:  make(map[string][]traceElement),
		printed: make(map[string]int),
	}
	for _, el := range elements {
		r.byPath[el.path] = append(r.byPath[el.path], el)
	}

	end := min(total, offset+maxTraceStepLines)
	late := lateTraceErrors(elements[end:])
	if len(late) == total-end {
		end, late = total, nil // everything after the cap is printed anyway
	}
	lines := []string{"Steps:"}
	if offset > 0 {
		lines = append(lines, fmt.Sprintf("(steps %d-%d of %d, offset=%d%s)", offset+1, end, total, offset, rangeNote))
	}
	for _, el := range elements[offset:end] {
		lines = append(lines, r.line(el))
	}
	if end < total {
		next := fmt.Sprintf("offset=%d", end)
		if runID := getMapString(response, "run_id", ""); runID != "" {
			// Without run_id the next call could select a newer run.
			next = "run_id=" + traceOneLine(runID) + " " + next
		}
		lines = append(lines, omittedTraceStepsLine(elements[end:], late, next+note))
		for _, el := range late {
			lines = append(lines, r.line(el))
		}
	}
	return strings.Join(lines, "\n")
}

// lateTraceErrors picks the elements to print although they are beyond the line cap: those with an
// error, then those with template errors, the latest first until maxTraceLateErrors is reached (the
// error that ended the run is the last one). They are returned in execution order.
func lateTraceErrors(rest []traceElement) []traceElement {
	var late []traceElement
	for _, key := range []string{traceKeyError, traceKeyTplErrors} {
		for _, el := range slices.Backward(rest) {
			if len(late) == maxTraceLateErrors {
				break
			}
			if el.data[key] != nil && (key == traceKeyError || el.data[traceKeyError] == nil) {
				late = append(late, el)
			}
		}
	}
	slices.SortFunc(late, compareTraceElements)
	return late
}

// omittedTraceStepsLine says how many elements of rest are not printed and how to get them: next
// holds the arguments of the call that continues there.
func omittedTraceStepsLine(rest, late []traceElement, next string) string {
	failed := 0
	for _, el := range rest {
		if el.data[traceKeyError] != nil || el.data[traceKeyTplErrors] != nil {
			failed++
		}
	}
	text := fmt.Sprintf("... %d more step(s) left out", len(rest)-len(late))
	if hidden := failed - len(late); hidden > 0 {
		text += fmt.Sprintf(" (%d with an error)", hidden)
	}
	text += "; continue with " + next
	if len(late) > 0 {
		text += ". Later steps with an error:"
	}
	return text
}

// traceStepRenderer renders elements in execution order, keeping track of the lines printed so far.
type traceStepRenderer struct {
	config  traceConfigNode
	stopped bool
	byPath  map[string][]traceElement
	printed map[string]int // per path the index of the last printed element, plus one
	open    []string       // paths of the line above and the lines it hangs under
}

// place returns the indentation and the path text for the next line. The path is relative to its
// nearest printed ancestor while that ancestor is the line this one visibly hangs under. The full path
// is printed when lines of another branch came in between (parallel) or when the ancestor's element
// of this loop iteration is not printed.
func (r *traceStepRenderer) place(el traceElement) (indent, pathText string) {
	for len(r.open) > 0 && !strings.HasPrefix(el.path, r.open[len(r.open)-1]+"/") {
		r.open = r.open[:len(r.open)-1]
	}
	depth, nearest := 0, ""
	for i := 1; i < len(el.segs); i++ {
		if ancestor := strings.Join(el.segs[:i], "/"); r.parentPrinted(ancestor, el) {
			depth++
			nearest = ancestor
		}
	}
	pathText = el.path
	if nearest != "" && len(r.open) > 0 && r.open[len(r.open)-1] == nearest {
		pathText = strings.TrimPrefix(el.path, nearest+"/")
	}
	r.open = append(r.open, el.path)
	r.printed[el.path] = el.index + 1
	return strings.Repeat("  ", depth), traceOneLine(pathText)
}

// parentPrinted reports whether the ancestor element that el was recorded under, the last one of
// that path before el, is the last printed one of its path.
func (r *traceStepRenderer) parentPrinted(ancestor string, el traceElement) bool {
	if r.printed[ancestor] == 0 {
		return false
	}
	for _, candidate := range slices.Backward(r.byPath[ancestor]) {
		if compareTraceElements(candidate, el) < 0 {
			return r.printed[ancestor] == candidate.index+1
		}
	}
	return false
}

func (r *traceStepRenderer) line(el traceElement) string {
	indent, pathText := r.place(el)
	node := r.config
	for _, seg := range el.segs {
		node = node.child(seg)
	}
	typ, alias := node.describe()

	var b strings.Builder
	b.WriteString(indent + pathText)
	if typ != "" {
		b.WriteString(" " + typ)
	}
	b.WriteString(quotedTraceAlias(alias) + el.label())
	if !el.hasTime {
		b.WriteString(" (no timestamp, order unknown)")
	}
	if result := r.resultText(el, node, typ); result != "" {
		b.WriteString(" → " + result)
	}
	if variables := traceVariablesText(el.data); variables != "" {
		if typ == traceKeyVariables {
			b.WriteString(": " + variables)
		} else {
			b.WriteString(" | variables: " + variables)
		}
	}
	b.WriteString(traceChildText(el.data))
	b.WriteString(traceErrorsText(el.data))
	return b.String()
}

func quotedTraceAlias(alias string) string {
	if alias = traceOneLine(alias); alias == "" {
		return ""
	}
	return " \"" + formatter.TruncateRunes(alias, maxTraceValueRunes) + "\""
}

// resultText renders an element's result. Keys no formatter knows are appended as compact JSON.
func (r *traceStepRenderer) resultText(el traceElement, node traceConfigNode, typ string) string {
	raw := el.data[traceKeyResult]
	if raw == nil {
		if r.noBranchTaken(el, node, typ) {
			return "no branch taken"
		}
		return ""
	}
	result, ok := raw.(map[string]any)
	if !ok {
		return traceValueText(raw, maxTraceResultRunes)
	}

	in := traceResultInput{rest: maps.Clone(result), node: node, typ: typ}
	var parts []string
	for _, format := range []func(traceResultInput) string{
		traceEnabledText, traceChoiceText, traceConditionText, traceServiceText, traceDelayText,
		traceWaitText, traceStopText, traceEventText, traceSceneText,
	} {
		if text := format(in); text != "" {
			parts = append(parts, text)
		}
	}
	if len(in.rest) > 0 {
		parts = append(parts, traceValueText(in.rest, maxTraceResultRunes))
	}
	return strings.Join(parts, ", ")
}

// noBranchTaken reports whether an if/choose step without a result ran no branch. HA sets no result
// then, but neither does a step that was stopped, failed or is still running. So this needs a
// finished run, a step without error, no else/default (HA would have recorded that choice), and the
// last condition block recorded as not true during this very element.
func (r *traceStepRenderer) noBranchTaken(el traceElement, node traceConfigNode, typ string) bool {
	step, ok := node.value.(map[string]any)
	if !ok || !r.stopped || el.data[traceKeyError] != nil {
		return false
	}
	var fallback, lastBlock string
	switch typ {
	case traceKeyIf:
		fallback, lastBlock = traceKeyElse, "/if"
	case traceKeyChoose:
		fallback, lastBlock = traceKeyDefault, fmt.Sprintf("/choose/%d", len(traceConfigList(step[traceKeyChoose]))-1)
	default:
		return false
	}
	if _, hasFallback := step[fallback]; hasFallback {
		return false
	}
	for _, block := range r.byPath[el.path+lastBlock] {
		if result, isMap := block.data[traceKeyResult].(map[string]any); isMap && r.recordedDuring(block, el) {
			return result[traceKeyResult] == false || result[traceKeyResult] == nil
		}
	}
	return false
}

// recordedDuring reports whether block was recorded in the loop iteration that el belongs to: not
// before el and before the next element of el's path.
func (r *traceStepRenderer) recordedDuring(block, el traceElement) bool {
	if el.total == 1 && (!el.hasTime || !block.hasTime) {
		return true
	}
	if !el.hasTime || !block.hasTime || block.ts.Before(el.ts) {
		return false
	}
	for _, sibling := range r.byPath[el.path] {
		if sibling.index == el.index+1 {
			return sibling.hasTime && block.ts.Before(sibling.ts)
		}
	}
	return true
}

// traceResultInput is what the result formatters read. Each formatter deletes the keys it renders
// from rest and returns "" when its key is missing or malformed.
type traceResultInput struct {
	rest map[string]any
	node traceConfigNode
	typ  string
}

// name returns "<kind> " when the line does not show the step type, so the text explains itself.
func (in traceResultInput) name(kind string) string {
	if in.typ == "" {
		return kind + " "
	}
	return ""
}

// traceEnabledText renders enabled=false. HA sets it for a disabled step, and also on a parallel
// step for each of its disabled branches.
func traceEnabledText(in traceResultInput) string {
	enabled, ok := in.rest[traceKeyEnabled].(bool)
	if !ok {
		return ""
	}
	delete(in.rest, traceKeyEnabled)
	if enabled {
		return ""
	}
	if step, isMap := in.node.value.(map[string]any); isMap && in.typ == traceKeyParallel && step[traceKeyEnabled] == nil {
		return "a disabled branch was skipped"
	}
	return traceDisabledText
}

func traceChoiceText(in traceResultInput) string {
	choice, ok := in.rest["choice"]
	if !ok {
		return ""
	}
	delete(in.rest, "choice")
	text := traceValueText(choice, maxTraceValueRunes)
	if _, isName := choice.(string); isName {
		return text
	}
	_, alias := in.node.child(traceKeyChoose).child(text).describe()
	return "option " + text + " (0-based)" + quotedTraceAlias(alias)
}

// traceConditionText renders a condition's outcome with everything HA recorded about it
// (state/wanted_state, now/after, entities, ...) as the reason.
func traceConditionText(in traceResultInput) string {
	outcome, ok := in.rest[traceKeyResult]
	if !ok {
		return ""
	}
	delete(in.rest, traceKeyResult)
	text := "no result"
	if outcome != nil {
		text = traceValueText(outcome, maxTraceValueRunes)
	} else if cond, isMap := in.node.value.(map[string]any); isMap && cond[traceKeyEnabled] == false {
		text = traceDisabledText
	}

	details := make([]string, 0, len(in.rest))
	for _, key := range slices.Sorted(maps.Keys(in.rest)) {
		details = append(details, traceOneLine(key)+"="+traceValueText(in.rest[key], maxTraceValueRunes))
	}
	clear(in.rest)
	if len(details) > 0 {
		text += " (" + strings.Join(details, ", ") + ")"
	}
	return text
}

// traceServiceTargets are the keys that name what a service call acts on; HA accepts them in target
// and in service_data.
var traceServiceTargets = []string{attrEntityID, "device_id", "area_id", "floor_id", "label_id"}

// traceServiceText renders a service call: its name, the merged target ids and the other service
// data. Whatever else params holds stays in rest.
func traceServiceText(in traceResultInput) string {
	recorded, _ := in.rest["params"].(map[string]any)
	domain, service := getMapString(recorded, "domain", ""), getMapString(recorded, "service", "")
	if domain == "" || service == "" {
		return ""
	}
	delete(in.rest, "running_script")
	call := maps.Clone(recorded)
	delete(call, "domain")
	delete(call, "service")

	ids := make(map[string][]string)
	target := takeTraceTargets(call, "target", ids)
	data := takeTraceTargets(call, "service_data", ids)
	if len(target) > 0 {
		call["target"] = target
	}
	delete(in.rest, "params")
	if len(call) > 0 {
		in.rest["params"] = call
	}

	var targets []string
	for _, key := range traceServiceTargets {
		if len(ids[key]) > 0 {
			targets = append(targets, key+"="+formatter.TruncateRunes(strings.Join(ids[key], ", "), maxTraceResultRunes))
		}
	}
	text := traceOneLine(domain + "." + service)
	if len(targets) > 0 {
		text += " (" + strings.Join(targets, "; ") + ")"
	}
	if len(data) > 0 {
		text += " " + traceValueText(data, maxTraceResultRunes)
	}
	return text
}

// takeTraceTargets removes the map call[source] from call, adds its target ids to ids without
// duplicates and returns its other entries. A value that is not a map stays in call.
func takeTraceTargets(call map[string]any, source string, ids map[string][]string) map[string]any {
	raw, isMap := call[source].(map[string]any)
	if !isMap {
		if call[source] == nil {
			delete(call, source)
		}
		return nil
	}
	delete(call, source)
	others := maps.Clone(raw)
	for _, key := range traceServiceTargets {
		for _, id := range traceConfigList(raw[key]) {
			if text := traceValueText(id, maxTraceValueRunes); !slices.Contains(ids[key], text) {
				ids[key] = append(ids[key], text)
			}
		}
		delete(others, key)
	}
	return others
}

func traceDelayText(in traceResultInput) string {
	delay, ok := in.rest[traceKeyDelay]
	if !ok {
		return ""
	}
	text := in.name(traceKeyDelay) + traceValueText(delay, maxTraceValueRunes) + "s"
	if in.rest["done"] == false {
		text += ", not finished"
	}
	delete(in.rest, traceKeyDelay)
	delete(in.rest, "done")
	return text
}

// traceWaitText renders wait_template and wait_for_trigger. HA sets timeout only when the timeout
// aborts the run; a wait that timed out and went on has remaining=0 without being completed.
func traceWaitText(in traceResultInput) string {
	wait, ok := in.rest[traceKeyWait].(map[string]any)
	if !ok {
		return ""
	}
	timedOut, attached := in.rest["timeout"], in.rest["triggers_attached"]
	for _, key := range []string{traceKeyWait, "timeout", "triggers_attached"} {
		delete(in.rest, key)
	}

	text := "not completed"
	switch {
	case timedOut == true:
		text = "timeout, run aborted"
	case attached == false:
		text = "no triggers attached, skipped"
	case wait["completed"] == true:
		text = "completed" + traceWaitTriggerText(wait[traceKeyTrigger])
	case wait["remaining"] == float64(0):
		text = "timeout"
	}
	return in.name(traceKeyWait) + text
}

func traceWaitTriggerText(raw any) string {
	trigger, _ := raw.(map[string]any)
	for _, key := range []string{"description", attrEntityID, "platform"} {
		if text := getMapString(trigger, key, ""); text != "" {
			return " by " + traceValueText(text, maxTraceValueRunes)
		}
	}
	return ""
}

func traceStopText(in traceResultInput) string {
	reason, ok := in.rest[traceKeyStop]
	if !ok {
		return ""
	}
	text := traceValueText(reason, maxTraceErrorRunes)
	if text != traceEmptyText {
		text = "\"" + text + "\""
	}
	text = in.name(traceKeyStop) + text
	if in.rest[traceKeyError] == true {
		text += " (error)"
	}
	delete(in.rest, traceKeyStop)
	delete(in.rest, traceKeyError)
	return text
}

func traceEventText(in traceResultInput) string {
	event, ok := in.rest[traceKeyEvent]
	if !ok {
		return ""
	}
	text := in.name(traceKeyEvent) + traceValueText(event, maxTraceValueRunes)
	if data, _ := in.rest["event_data"].(map[string]any); len(data) > 0 {
		text += " " + traceValueText(data, maxTraceResultRunes)
	}
	delete(in.rest, traceKeyEvent)
	delete(in.rest, "event_data")
	return text
}

func traceSceneText(in traceResultInput) string {
	scene, ok := in.rest[traceKeyScene]
	if !ok {
		return ""
	}
	delete(in.rest, traceKeyScene)
	return in.name(traceKeyScene) + traceValueText(scene, maxTraceValueRunes)
}

// traceVariablesText renders changed_variables as sorted key=value pairs. It leaves out the
// variables HA injects into every run and a wait variable that repeats the step's own result.
func traceVariablesText(data map[string]any) string {
	variables, _ := data["changed_variables"].(map[string]any)
	result, _ := data[traceKeyResult].(map[string]any)

	var parts []string
	for _, key := range slices.Sorted(maps.Keys(variables)) {
		if key == "this" || key == "context" || key == traceKeyTrigger || (key == traceKeyWait && result[traceKeyWait] != nil) {
			continue
		}
		parts = append(parts, traceOneLine(key)+"="+traceValueText(variables[key], maxTraceValueRunes))
	}
	if more := len(parts) - maxTraceVariables; more > 0 {
		parts = append(parts[:maxTraceVariables], fmt.Sprintf("+%d more", more))
	}
	return strings.Join(parts, ", ")
}

func traceChildText(data map[string]any) string {
	child, _ := data["child_id"].(map[string]any)
	runID := getMapString(child, "run_id", "")
	if runID == "" {
		return ""
	}
	return " | child trace: " + traceOneLine(fmt.Sprintf("%s.%s run_id=%s",
		getMapString(child, "domain", ""), getMapString(child, "item_id", ""), runID))
}

func traceErrorsText(data map[string]any) string {
	var b strings.Builder
	if err := data[traceKeyError]; err != nil {
		b.WriteString(" | ERROR: " + traceValueText(err, maxTraceErrorRunes))
	}
	templateErrors := traceConfigList(data[traceKeyTplErrors])
	for i, err := range templateErrors {
		if i == maxTraceTemplateErrors {
			fmt.Fprintf(&b, " | +%d more template errors", len(templateErrors)-i)
			break
		}
		b.WriteString(" | TEMPLATE ERROR: " + traceValueText(err, maxTraceErrorRunes))
	}
	return b.String()
}

// traceOneLine collapses every run of whitespace, so a value cannot forge extra lines.
func traceOneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// traceValueText renders a string as its flattened text and any other value as compact JSON, cut
// after maxRunes runes.
func traceValueText(v any, maxRunes int) string {
	text, isString := v.(string)
	if isString {
		if text = traceOneLine(text); text == "" {
			return traceEmptyText
		}
		return formatter.TruncateRunes(text, maxRunes)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return formatter.TruncateRunes(traceOneLine(fmt.Sprint(v)), maxRunes)
	}
	return formatter.TruncateRunes(strings.TrimSuffix(buf.String(), "\n"), maxRunes)
}

// traceNodeKind says how to read a part of the config a trace path leads through.
type traceNodeKind int

const (
	traceNodeUnknown traceNodeKind = iota
	traceNodeRoot
	traceNodeSteps
	traceNodeStep
	traceNodeConditions
	traceNodeCondition
	traceNodeTriggers
	traceNodeTrigger
	traceNodeIf
	traceNodeOptions
	traceNodeOption
	traceNodeRepeat
	traceNodeBranches
	traceNodeBranch
	traceNodeEntities
	traceNodeEntity
)

// traceConfigNode is the part of the run's config that a trace path points at. The zero value means
// the path has no known counterpart; its children are unknown too.
type traceConfigNode struct {
	kind  traceNodeKind
	value any
}

// traceConfigEdge leads from a config map to a child: the value of the one key in keys that is
// present, or the map itself without keys.
type traceConfigEdge struct {
	kind traceNodeKind
	keys []string
}

// traceItemKinds maps each list kind to the kind of its items.
var traceItemKinds = map[traceNodeKind]traceNodeKind{
	traceNodeSteps:      traceNodeStep,
	traceNodeConditions: traceNodeCondition,
	traceNodeTriggers:   traceNodeTrigger,
	traceNodeOptions:    traceNodeOption,
	traceNodeBranches:   traceNodeBranch,
	traceNodeEntities:   traceNodeEntity,
}

var traceConditionEdges = map[string]traceConfigEdge{
	traceKeyConditions: {traceNodeConditions, []string{traceKeyConditions, "and", "or", "not"}},
	attrEntityID:       {traceNodeEntities, []string{attrEntityID}},
}

// traceConfigEdges mirrors the trace_path calls in HA's helpers/script.py and helpers/condition.py.
var traceConfigEdges = map[traceNodeKind]map[string]traceConfigEdge{
	traceNodeRoot: {
		traceKeyTrigger:   {traceNodeTriggers, []string{traceKeyTriggers, traceKeyTrigger}},
		traceKeyCondition: {traceNodeConditions, []string{traceKeyConditions, traceKeyCondition}},
		traceKeyAction:    {traceNodeSteps, []string{"actions", traceKeyAction}},
		traceKeySequence:  {traceNodeSteps, []string{traceKeySequence}},
	},
	traceNodeStep: {
		traceKeyIf:         {traceNodeIf, nil},
		traceKeyThen:       {traceNodeSteps, []string{traceKeyThen}},
		traceKeyElse:       {traceNodeSteps, []string{traceKeyElse}},
		traceKeyChoose:     {traceNodeOptions, []string{traceKeyChoose}},
		traceKeyDefault:    {traceNodeSteps, []string{traceKeyDefault}},
		traceKeyRepeat:     {traceNodeRepeat, []string{traceKeyRepeat}},
		traceKeyParallel:   {traceNodeBranches, []string{traceKeyParallel}},
		traceKeySequence:   {traceNodeSteps, []string{traceKeySequence}},
		traceKeyOnComplete: {traceNodeSteps, []string{traceKeyOnComplete}},
		traceKeyOnTimeout:  {traceNodeSteps, []string{traceKeyOnTimeout}},
		traceKeyConditions: traceConditionEdges[traceKeyConditions],
		attrEntityID:       traceConditionEdges[attrEntityID],
	},
	traceNodeIf: {
		traceKeyCondition: {traceNodeConditions, []string{traceKeyIf}},
	},
	traceNodeOption: {
		traceKeyConditions: {traceNodeConditions, []string{traceKeyConditions}},
		traceKeySequence:   {traceNodeSteps, []string{traceKeySequence}},
	},
	traceNodeRepeat: {
		"while":          {traceNodeConditions, []string{"while"}},
		"until":          {traceNodeConditions, []string{"until"}},
		traceKeySequence: {traceNodeSteps, []string{traceKeySequence}},
	},
	traceNodeCondition: traceConditionEdges,
}

// child follows one path segment. Anything the config does not clearly contain gives the unknown
// node, so a line never shows a type or alias that belongs to another step.
func (n traceConfigNode) child(seg string) traceConfigNode {
	if itemKind, isList := traceItemKinds[n.kind]; isList {
		items := n.items()
		i, err := strconv.Atoi(seg)
		if err != nil || i < 0 || i >= len(items) {
			return traceConfigNode{}
		}
		return traceConfigNode{itemKind, items[i]}
	}

	m, isMap := n.value.(map[string]any)
	if n.kind == traceNodeBranch && seg == traceKeySequence {
		// A parallel branch is either {sequence: ...} or the step(s) themselves.
		if sequence, wrapped := m[traceKeySequence]; wrapped {
			return traceConfigNode{traceNodeSteps, sequence}
		}
		return traceConfigNode{traceNodeSteps, n.value}
	}
	edge, known := traceConfigEdges[n.kind][seg]
	if !isMap || !known {
		return traceConfigNode{}
	}
	if edge.keys == nil {
		return traceConfigNode{edge.kind, n.value}
	}
	if value, ok := singleTraceKey(m, edge.keys); ok {
		return traceConfigNode{edge.kind, value}
	}
	if list, ok := m[traceKeyCondition].([]any); ok && seg == traceKeyConditions {
		return traceConfigNode{edge.kind, list} // {condition: [...]} is short for "and"
	}
	return traceConfigNode{}
}

// singleTraceKey returns the value of the only key of keys present in m. Several at once are
// ambiguous and count as none.
func singleTraceKey(m map[string]any, keys []string) (value any, ok bool) {
	for _, key := range keys {
		v, present := m[key]
		if !present {
			continue
		}
		if ok {
			return nil, false
		}
		value, ok = v, true
	}
	return value, ok
}

// items returns a list node's entries as HA indexes them.
func (n traceConfigNode) items() []any {
	list := traceConfigList(n.value)
	switch n.kind {
	case traceNodeEntities:
		if text, ok := n.value.(string); ok {
			list = nil
			for part := range strings.SplitSeq(text, ",") {
				list = append(list, strings.TrimSpace(part))
			}
		}
	case traceNodeTriggers:
		// HA flattens {triggers: [...]} entries before it numbers the triggers.
		var flat []any
		for _, item := range list {
			if m, ok := item.(map[string]any); ok && len(m) == 1 && m[traceKeyTriggers] != nil {
				flat = append(flat, traceConfigList(m[traceKeyTriggers])...)
				continue
			}
			flat = append(flat, item)
		}
		return flat
	}
	return list
}

// traceConfigList applies HA's ensure_list: nothing gives no items, a single value one item.
func traceConfigList(v any) []any {
	switch list := v.(type) {
	case nil:
		return nil
	case []any:
		return list
	default:
		return []any{v}
	}
}

// describe returns the type and alias to print for a node, empty where unknown.
func (n traceConfigNode) describe() (typ, alias string) {
	m, _ := n.value.(map[string]any)
	text, isText := n.value.(string)
	switch n.kind {
	case traceNodeStep:
		if typ = traceStepType(m); isText {
			typ = traceKeyCondition // a bare template
		}
	case traceNodeCondition:
		if typ = traceConditionType(m); isText {
			typ = "template"
		}
	case traceNodeTrigger:
		typ = traceOneLine(triggerPlatformKey(m))
	case traceNodeEntity:
		return traceOneLine(text), ""
	case traceNodeOption:
	default:
		return "", ""
	}
	return typ, getMapString(m, "alias", "")
}

func traceConditionType(m map[string]any) string {
	switch kind := m[traceKeyCondition].(type) {
	case string:
		if strings.Contains(kind, "{") {
			return "template"
		}
		return traceOneLine(kind)
	case []any:
		return "and"
	}
	for _, key := range []string{"and", "or", "not"} {
		if _, ok := m[key]; ok {
			return key
		}
	}
	return ""
}

// traceStepTypes lists the keys that define a step's type, in the precedence HA's
// determine_script_action applies when a step has several.
var traceStepTypes = []struct{ key, typ string }{
	{traceKeyDelay, traceKeyDelay},
	{"wait_template", "wait_template"},
	{traceKeyCondition, traceKeyCondition},
	{"and", traceKeyCondition},
	{"or", traceKeyCondition},
	{"not", traceKeyCondition},
	{traceKeyEvent, traceKeyEvent},
	{"device_id", "device"},
	{traceKeyScene, traceKeyScene},
	{traceKeyRepeat, traceKeyRepeat},
	{traceKeyChoose, traceKeyChoose},
	{"wait_for_trigger", "wait_for_trigger"},
	{traceKeyVariables, traceKeyVariables},
	{traceKeyIf, traceKeyIf},
	{traceKeyAction, "service"},
	{"service", "service"},
	{"service_template", "service"},
	{traceKeyStop, traceKeyStop},
	{traceKeyParallel, traceKeyParallel},
	{traceKeySequence, traceKeySequence},
	{"set_conversation_response", "set_conversation_response"},
}

func traceStepType(step map[string]any) string {
	for _, entry := range traceStepTypes {
		if _, ok := step[entry.key]; ok {
			return entry.typ
		}
	}
	return ""
}
