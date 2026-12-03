package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/handlers/formatter"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// stillRunningSentence opens every "still running" reply of a service call.
const stillRunningSentence = "Home Assistant had not answered when the server's time budget neared its end. " +
	"The call was sent and is probably still running; it was not stopped."

// callServiceWithinBudget calls domain.service and stops waiting postWriteHeadroom before ctx's
// deadline, so the handler still has time to build a reply. stillRunning is true (with a nil
// error) only when that earlier deadline ended a call whose frame was already sent: Home
// Assistant keeps running it, so it is neither an error nor a finished call. Every other
// outcome (success, rejection, a deadline before the send, a canceled caller) is returned as
// client.CallService returned it. Without a ctx deadline this is plain client.CallService.
func callServiceWithinBudget(ctx context.Context, client homeassistant.Client, domain, service string, data map[string]any) (stillRunning bool, err error) {
	deadline, ok := ctx.Deadline()
	if !ok {
		_, err = client.CallService(ctx, domain, service, data)
		return false, err
	}

	callCtx, cancel := context.WithDeadline(ctx, deadline.Add(-postWriteHeadroom))
	defer cancel()

	_, err = client.CallService(callCtx, domain, service, data)
	if err != nil && ctx.Err() == nil && callCtx.Err() != nil &&
		errors.Is(err, context.DeadlineExceeded) && errors.Is(err, homeassistant.ErrOutcomeUnknown) {
		return true, nil
	}
	return false, err
}

// stillRunningHint tells the caller where to watch a call that outlived the budget.
const stillRunningHint = "Watch it with get_state or query_entities on the targets, or with get_logbook."

// currentStateJSON is one target's state in the still-running json output.
type currentStateJSON struct {
	EntityID string `json:"entity_id"`
	State    string `json:"state"`
}

// serviceStillRunningResult is call_service's reply for a call that was cut off at the budget:
// a success result (never an error) that says the call is still running and shows each target's
// current state, read once. format=json stays one JSON document: the service-success fields
// without "success" (a client must not read "done"), plus still_running, note and current_state.
func serviceStillRunningResult(ctx context.Context, client homeassistant.Client, format formatter.Format, domain, service string, targets []string, data map[string]any) (*mcp.ToolsCallResult, error) {
	var states []currentStateJSON
	for _, id := range targets {
		if entity, err := client.GetState(ctx, id); err == nil && entity != nil {
			states = append(states, currentStateJSON{EntityID: entity.EntityID, State: entity.State})
		}
	}
	note := stillRunningSentence + " " + stillRunningHint

	if format != formatter.FormatJSON {
		var sb strings.Builder
		fmt.Fprintf(&sb, "%s.%s is still running. %s", domain, service, note)
		if len(states) > 0 {
			sb.WriteString("\nCurrent state:")
			for _, s := range states {
				fmt.Fprintf(&sb, "\n- %s: %s", s.EntityID, s.State)
			}
		}
		return successResult(sb.String()), nil
	}

	output, err := formatter.New(formatter.FormatJSON).FormatServiceSuccess(ctx, domain, service, targets, data)
	if err != nil {
		return errorResult(fmt.Sprintf("Error formatting result: %v", err)), nil
	}
	dec := json.NewDecoder(strings.NewReader(output))
	dec.UseNumber() // keep large integers in the service data exact
	var doc map[string]any
	if decErr := dec.Decode(&doc); decErr != nil {
		return errorResult(fmt.Sprintf("Error formatting result: decoding service result: %v", decErr)), nil
	}
	delete(doc, "success")
	doc["still_running"] = true
	doc["note"] = note
	if len(states) > 0 {
		doc["current_state"] = states
	}
	body, err := json.Marshal(doc)
	if err != nil {
		return errorResult(fmt.Sprintf("Error formatting result: encoding service result: %v", err)), nil
	}
	return successResult(string(body)), nil
}
