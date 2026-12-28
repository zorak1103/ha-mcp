//go:build integration

package integration

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

type TraceIntegrationTestSuite struct {
	AutomationTestSuite
}

func TestTraceIntegration(t *testing.T) {
	suite.Run(t, new(TraceIntegrationTestSuite))
}

// TestListAutomationTraces verifies that we can list automation traces.
func (s *TraceIntegrationTestSuite) TestListAutomationTraces() {
	// Call trace/list WebSocket command for automations
	response, err := s.Client().SendHACSCommand(s.Context(), "trace/list", map[string]any{
		"domain": "automation",
	})
	s.Require().NoError(err, "Failed to list automation traces")
	s.NotNil(response, "Response should not be nil")

	s.T().Log("Successfully listed automation traces")

	// Note: We don't assert on trace count as it depends on automation executions
	// This test verifies the API integration works correctly
}

// TestListScriptTraces verifies that we can list script traces.
func (s *TraceIntegrationTestSuite) TestListScriptTraces() {
	// Call trace/list WebSocket command for scripts
	response, err := s.Client().SendHACSCommand(s.Context(), "trace/list", map[string]any{
		"domain": "script",
	})
	s.Require().NoError(err, "Failed to list script traces")
	s.NotNil(response, "Response should not be nil")

	s.T().Log("Successfully listed script traces")
}

// TestListAllTraces verifies listing traces for both domains.
func (s *TraceIntegrationTestSuite) TestListAllTraces() {
	// Note: trace/list requires domain parameter, so test both domains separately

	// List automation traces
	response, err := s.Client().SendHACSCommand(s.Context(), "trace/list", map[string]any{
		"domain": "automation",
	})
	s.Require().NoError(err, "Failed to list automation traces")
	s.NotNil(response, "Automation traces response should not be nil")

	// List script traces
	response, err = s.Client().SendHACSCommand(s.Context(), "trace/list", map[string]any{
		"domain": "script",
	})
	s.Require().NoError(err, "Failed to list script traces")
	s.NotNil(response, "Script traces response should not be nil")

	s.T().Log("Successfully listed traces for both automation and script domains")
}

// TestGetTrace verifies that we can get a specific trace by item_id and run_id.
// It lists automation traces first to find a valid run_id and item_id, then
// calls trace/get. The test is skipped gracefully if no traces are available.
func (s *TraceIntegrationTestSuite) TestGetTrace() {
	// List automation traces to find a valid item_id and run_id
	response, err := s.Client().SendHACSCommand(s.Context(), "trace/list", map[string]any{
		"domain": "automation",
	})
	s.Require().NoError(err, "Failed to list automation traces")

	// Parse response as a list of traces
	traces, ok := response.([]any)
	if !ok || len(traces) == 0 {
		s.T().Skip("Skipping TestGetTrace: no automation traces available")
		return
	}

	// Extract item_id and run_id from the first trace
	firstTrace, ok := traces[0].(map[string]any)
	if !ok {
		s.T().Skip("Skipping TestGetTrace: invalid trace format")
		return
	}

	itemID, _ := firstTrace["item_id"].(string)
	runID, _ := firstTrace["run_id"].(string)

	if itemID == "" || runID == "" {
		s.T().Skip("Skipping TestGetTrace: trace missing item_id or run_id")
		return
	}

	s.T().Logf("Getting trace for item_id=%s, run_id=%s", itemID, runID)

	// Call trace/get with the extracted item_id and run_id
	traceResponse, err := s.Client().SendHACSCommand(s.Context(), "trace/get", map[string]any{
		"domain":  "automation",
		"item_id": itemID,
		"run_id":  runID,
	})
	s.Require().NoError(err, "Failed to get automation trace")
	s.NotNil(traceResponse, "Trace response should not be nil")

	s.T().Logf("Successfully retrieved trace for %s", itemID)
}

// TestManageTraceList_FiltersByEntityAfterTrigger verifies that manage_trace list with an
// entity_id filter returns a non-empty result once a fresh trace exists for that automation.
// This is the regression case for the item_id resolution bug: a wrong item_id returns an empty
// list from HA's trace API, not an error, which is why the pre-fix version of this suite (a
// raw trace/list call with item_id=entity_id, asserting only NoError/NotNil) never caught it.
func (s *TraceIntegrationTestSuite) TestManageTraceList_FiltersByEntityAfterTrigger() {
	_, automationEntityID, traces := s.createTriggeredAutomationWithTrace()

	s.T().Logf("Found %d trace(s) for %s", len(traces), automationEntityID)
}

// TestGetTrace_LatestByAutomationID verifies manage_trace get with only a bare automation_id (no
// domain, entity_id or run_id) resolves the automation, picks its newest run and returns it.
func (s *TraceIntegrationTestSuite) TestGetTrace_LatestByAutomationID() {
	automationID, _, traces := s.createTriggeredAutomationWithTrace()

	result := s.CallTool("manage_trace", map[string]any{
		"action":        "get",
		"automation_id": automationID,
		"format":        "json",
	})
	s.Require().False(result.IsError, "manage_trace get should succeed: %s", resultText(result))

	var trace map[string]any
	err := json.Unmarshal([]byte(resultText(result)), &trace)
	s.Require().NoError(err, "manage_trace get JSON should parse as an object")
	s.Require().NotContains(trace, "warning", "no warning expected for a resolved automation with a trace")

	selected, _ := trace["selected_run_id"].(string)
	s.Require().NotEmpty(selected, "selected_run_id must be reported when run_id is defaulted")
	s.Equal(selected, trace["run_id"], "the returned trace must be the selected run")

	runIDs := make([]any, 0, len(traces))
	for _, t := range traces {
		if m, ok := t.(map[string]any); ok {
			runIDs = append(runIDs, m["run_id"])
		}
	}
	s.Contains(runIDs, selected, "selected run must be one of the listed traces")

	// Natural format names the defaulted run on the first line.
	natural := s.CallTool("manage_trace", map[string]any{
		"action":        "get",
		"automation_id": automationID,
	})
	s.Require().False(natural.IsError, "manage_trace get (natural) should succeed: %s", resultText(natural))
	s.Contains(resultText(natural), "(latest)")
}

// TestManageTraceList_ByAutomationID verifies manage_trace list filters by automation_id together
// with an explicit domain (the exact repro of #378, which used to return every automation's
// traces) and that debug accepts entity_id 'automation.<id>' as an alias (#381).
//
// The helper creates the automation with ID == Alias == automationID, so object id, config id and
// unique_id are all identical. This test therefore cannot tell resolution through the registry
// unique_id apart from an item_id built directly from automation_id; only the unit test with a
// differing UniqueID pins that rule.
func (s *TraceIntegrationTestSuite) TestManageTraceList_ByAutomationID() {
	automationID, entityID, traces := s.createTriggeredAutomationWithTrace()

	result := s.CallTool("manage_trace", map[string]any{
		"action":        "list",
		"domain":        "automation",
		"automation_id": automationID,
		"format":        "json",
	})
	s.Require().False(result.IsError, "manage_trace list by automation_id should succeed: %s", resultText(result))

	var listed []any
	s.Require().NoError(json.Unmarshal([]byte(resultText(result)), &listed), "list JSON should parse as an array")

	runIDSet := func(items []any) map[string]bool {
		set := make(map[string]bool, len(items))
		for _, item := range items {
			if m, ok := item.(map[string]any); ok {
				if id, _ := m["run_id"].(string); id != "" {
					set[id] = true
				}
			}
		}
		return set
	}
	s.Require().NotEmpty(runIDSet(traces), "the helper's trace list must carry run_ids")
	s.Equal(runIDSet(traces), runIDSet(listed), "list by automation_id must return exactly this automation's traces")

	debug := s.CallTool("manage_trace", map[string]any{
		"action":    "debug",
		"entity_id": entityID,
	})
	s.False(debug.IsError, "manage_trace debug by entity_id should succeed: %s", resultText(debug))
}

// TestTraceByConfigIDWithDifferentSlug pins #437: manage_trace finds an automation by a config id
// whose slug differs from its alias-derived entity id (list/get/debug), and both tools accept
// automation_id + entity_id when they name the same automation, refusing a pair that does not.
func (s *TraceIntegrationTestSuite) TestTraceByConfigIDWithDifferentSlug() {
	configID := GenerateTestID("trace_slug")
	s.RegisterCleanup(func() {
		_ = s.Client().DeleteAutomation(s.Context(), configID)
	})

	// An event trigger nobody fires: the only run comes from the trigger action below.
	err := s.Client().CreateAutomation(s.Context(), homeassistant.AutomationConfig{
		ID:    configID,
		Alias: configID + " wake 06:30",
		Mode:  "single",
		Triggers: []any{
			map[string]any{"platform": "event", "event_type": configID + "_never_fired"},
		},
		Actions: []any{
			map[string]any{"delay": "00:00:00"},
		},
	})
	s.Require().NoError(err, "Failed to create automation")

	// The entity id cannot be predicted from the alias (gotcha), so find it by config id.
	var realEntityID string
	s.Require().Eventually(func() bool {
		automations, listErr := s.Client().ListAutomations(s.Context())
		if listErr != nil {
			return false
		}
		for i := range automations {
			if automations[i].ConfigID == configID {
				realEntityID = automations[i].EntityID
				return true
			}
		}
		return false
	}, 30*time.Second, 250*time.Millisecond, "automation did not appear in the list")
	s.Require().NotEqual(BuildEntityID("automation", configID), realEntityID,
		"fixture must give the automation an entity id that differs from automation.<config id>")

	trigger := s.CallTool("manage_automation", map[string]any{
		"action":        "trigger",
		"automation_id": configID,
	})
	s.Require().False(trigger.IsError, "trigger by config id should succeed: %s", resultText(trigger))

	// 1. list by config id waits for and returns the real automation's trace.
	list := s.CallTool("manage_trace", map[string]any{
		"action":        "list",
		"automation_id": configID,
		"wait":          true,
		"format":        "json",
	})
	s.Require().False(list.IsError, "list by config id should succeed: %s", resultText(list))
	var listed []any
	s.Require().NoError(json.Unmarshal([]byte(resultText(list)), &listed), "list JSON should parse as an array")
	s.NotEmpty(listed, "list by config id must return the triggered run")

	// 2. get by config id returns the newest run.
	get := s.CallTool("manage_trace", map[string]any{
		"action":        "get",
		"automation_id": configID,
	})
	s.Require().False(get.IsError, "get by config id should succeed: %s", resultText(get))
	s.True(strings.HasPrefix(resultText(get), "Run ID:"), "get should start with the run id: %s", resultText(get))

	// 3. debug by config id reports on the real entity.
	debug := s.CallTool("manage_trace", map[string]any{
		"action":        "debug",
		"automation_id": configID,
	})
	s.Require().False(debug.IsError, "debug by config id should succeed: %s", resultText(debug))
	s.Contains(resultText(debug), realEntityID)

	// 4. a pair naming the same automation is accepted by both tools.
	pairGet := s.CallTool("manage_trace", map[string]any{
		"action":        "get",
		"automation_id": configID,
		"entity_id":     realEntityID,
	})
	s.False(pairGet.IsError, "manage_trace get with a matching pair should succeed: %s", resultText(pairGet))
	pairAutomation := s.CallTool("manage_automation", map[string]any{
		"action":        "get",
		"automation_id": configID,
		"entity_id":     realEntityID,
	})
	s.False(pairAutomation.IsError, "manage_automation get with a matching pair should succeed: %s", resultText(pairAutomation))

	// 5. a pair naming two different things is refused. (Not automation.<config id>: that agrees
	// as a string with the bare config id and is taken as given, without a listing.)
	conflict := s.CallTool("manage_automation", map[string]any{
		"action":        "toggle",
		"automation_id": configID,
		"entity_id":     BuildEntityID("automation", GenerateTestID("other")),
		"enabled":       true,
	})
	s.True(conflict.IsError, "a pair naming different automations must fail: %s", resultText(conflict))
	s.Contains(resultText(conflict), "conflicts with entity_id")
}

// TestGetTrace_ShowsExecutedSteps verifies the natural get output against a real trace: an if that
// takes its else branch, a variables step and a choose without a matching branch, in execution
// order. It also checks include_config=false in JSON. The automation only sets variables.
func (s *TraceIntegrationTestSuite) TestGetTrace_ShowsExecutedSteps() {
	configID := GenerateTestID("trace_steps")
	s.RegisterCleanup(func() {
		_ = s.Client().DeleteAutomation(s.Context(), configID)
	})

	setVariable := func(name string, value any) map[string]any {
		return map[string]any{"variables": map[string]any{name: value}}
	}
	never := []any{map[string]any{"condition": "template", "value_template": "{{ false }}"}}
	err := s.Client().CreateAutomation(s.Context(), homeassistant.AutomationConfig{
		ID:    configID,
		Alias: configID,
		Mode:  "single",
		// An event trigger nobody fires: the only run comes from the trigger action below.
		Triggers: []any{
			map[string]any{"platform": "event", "event_type": configID + "_never_fired"},
		},
		Actions: []any{
			map[string]any{
				"if":   never,
				"then": []any{setVariable("branch", "then")},
				"else": []any{setVariable("branch", "else")},
			},
			setVariable("batt", 81),
			map[string]any{"choose": []any{
				map[string]any{"conditions": never, "sequence": []any{setVariable("unused", 1)}},
			}},
		},
	})
	s.Require().NoError(err, "Failed to create automation")
	_, err = s.WaitForAutomation(configID, 30*time.Second)
	s.Require().NoError(err, "Automation did not appear")

	trigger := s.CallTool("manage_automation", map[string]any{"action": "trigger", "automation_id": configID})
	s.Require().False(trigger.IsError, "trigger should succeed: %s", resultText(trigger))

	var text string
	s.Require().Eventually(func() bool {
		result := s.CallTool("manage_trace", map[string]any{"action": "get", "automation_id": configID})
		text = resultText(result)
		return !result.IsError && strings.Contains(text, "State: stopped")
	}, 30*time.Second, 250*time.Millisecond, "the run did not finish")

	_, steps, found := strings.Cut(text, "\nSteps:\n")
	s.Require().True(found, "natural get must list the steps: %s", text)
	last := -1
	for _, want := range []string{
		"action/0 if → else",
		"action/1 variables: batt=81",
		"action/2 choose → no branch taken",
		"conditions/0 template → false",
	} {
		pos := strings.Index(steps, want)
		s.Greater(pos, last, "steps must contain %q after the lines before it:\n%s", want, steps)
		last = pos
	}

	result := s.CallTool("manage_trace", map[string]any{
		"action":         "get",
		"automation_id":  configID,
		"format":         "json",
		"include_config": false,
	})
	s.Require().False(result.IsError, "manage_trace get (json) should succeed: %s", resultText(result))
	var trace map[string]any
	s.Require().NoError(json.Unmarshal([]byte(resultText(result)), &trace), "get JSON should parse as an object")
	s.NotContains(trace, "config")
	s.Contains(trace, "trace")
}

// createTriggeredAutomationWithTrace creates a state-triggered mcptest_ automation, fires it via an
// input_button press and waits (manage_trace list wait=true) until it has at least one trace.
// Returns the bare automation id, its entity_id, and the trace list.
func (s *TraceIntegrationTestSuite) createTriggeredAutomationWithTrace() (automationID, automationEntityID string, traces []any) {
	targetName := GenerateTestID("trace_target")
	targetEntityID := BuildEntityID("input_boolean", targetName)
	triggerName := GenerateTestID("trace_trigger")
	triggerEntityID := BuildEntityID("input_button", triggerName)
	automationID = GenerateTestID("trace_automation")
	automationEntityID = BuildEntityID("automation", automationID)

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteAutomation(s.Context(), automationID)
		_ = s.Client().DeleteHelper(s.Context(), targetEntityID)
		_ = s.Client().DeleteHelper(s.Context(), triggerEntityID)
	})

	err := s.Client().CreateHelper(s.Context(), homeassistant.HelperConfig{
		Platform: "input_boolean",
		Config:   map[string]any{"name": targetName, "initial": false},
	})
	s.Require().NoError(err, "Failed to create target input_boolean")

	err = s.Client().CreateHelper(s.Context(), homeassistant.HelperConfig{
		Platform: "input_button",
		Config:   map[string]any{"name": triggerName},
	})
	s.Require().NoError(err, "Failed to create trigger input_button")

	_, err = s.WaitForEntity(targetEntityID, 30*time.Second)
	s.Require().NoError(err)
	_, err = s.WaitForEntity(triggerEntityID, 30*time.Second)
	s.Require().NoError(err)

	// Alias must match ID because HA derives entity_id from alias (slugified).
	err = s.Client().CreateAutomation(s.Context(), homeassistant.AutomationConfig{
		ID:    automationID,
		Alias: automationID,
		Mode:  "single",
		Triggers: []any{
			map[string]any{"platform": "state", "entity_id": triggerEntityID},
		},
		Actions: []any{
			map[string]any{"service": "input_boolean.toggle", "target": map[string]any{"entity_id": targetEntityID}},
		},
	})
	s.Require().NoError(err, "Failed to create automation")

	_, err = s.WaitForAutomation(automationID, 30*time.Second)
	s.Require().NoError(err, "Automation did not appear")

	_, err = s.Client().CallService(s.Context(), "input_button", "press", map[string]any{
		"entity_id": triggerEntityID,
	})
	s.Require().NoError(err, "Failed to press trigger button")

	// manage_trace records asynchronously - use the tool's own wait=true polling rather than a
	// fixed sleep.
	result := s.CallTool("manage_trace", map[string]any{
		"action":    "list",
		"entity_id": automationEntityID,
		"wait":      true,
		"format":    "json",
	})
	s.Require().False(result.IsError, "manage_trace list should succeed: %s", resultText(result))

	err = json.Unmarshal([]byte(resultText(result)), &traces)
	s.Require().NoError(err, "manage_trace list JSON should parse as an array")
	s.Require().NotEmpty(traces, "expected at least one trace for %s after triggering it - an empty "+
		"result here means entity_id was not correctly resolved to HA's trace item_id", automationEntityID)

	return automationID, automationEntityID, traces
}

// TestDebugAutomation verifies that all 4 API calls used by the debug action work against real HA.
// It finds an existing automation, then exercises GetAutomation, trace/list, GetState, and GetLogbook.
func (s *TraceIntegrationTestSuite) TestDebugAutomation() {
	// Find an existing automation to debug
	automations, err := s.Client().ListAutomations(s.Context())
	s.Require().NoError(err, "Failed to list automations")

	if len(automations) == 0 {
		s.T().Skip("Skipping TestDebugAutomation: no automations available")
		return
	}

	// Pick the first automation
	testAuto := automations[0]
	entityID := testAuto.EntityID
	configID := strings.TrimPrefix(entityID, "automation.")

	s.T().Logf("Debugging automation: %s", entityID)

	// 1. Verify GetAutomation works (fetches config, triggers, mode, etc.)
	fullAuto, err := s.Client().GetAutomation(s.Context(), configID)
	s.Require().NoError(err, "GetAutomation should succeed")
	s.Require().NotNil(fullAuto, "GetAutomation should return automation")
	s.T().Logf("Automation state: %s, config: %v", fullAuto.State, fullAuto.Config != nil)

	// 2. Verify trace/list works for this automation, routed through the manage_trace tool
	// (not a raw client.SendHACSCommand call with item_id=entityID) so the entity_id -> item_id
	// resolution the handler actually performs is what gets exercised here.
	result := s.CallTool("manage_trace", map[string]any{
		"action":    "list",
		"domain":    "automation",
		"entity_id": entityID,
		"format":    "json",
	})
	s.Require().False(result.IsError, "manage_trace list should succeed: %s", resultText(result))
	s.T().Logf("manage_trace list response: %s", resultText(result))

	// 3. Verify GetState works (for trigger entity states)
	entityState, err := s.Client().GetState(s.Context(), entityID)
	s.Require().NoError(err, "GetState for automation should succeed")
	s.NotNil(entityState, "Entity state should not be nil")
	s.T().Logf("Automation entity state: %s", entityState.State)

	// 4. Verify GetLogbook works for the automation
	now := time.Now()
	startTime := now.Add(-6 * time.Hour)
	logbook, err := s.Client().GetLogbook(s.Context(), startTime.Format(time.RFC3339), now.Format(time.RFC3339), []string{entityID})
	s.Require().NoError(err, "GetLogbook should succeed")
	s.T().Logf("Found %d logbook entries for %s in last 6 hours", len(logbook), entityID)

	s.T().Log("All 4 debug action API calls succeeded")
}

// TestDebugReportsLastTriggered pins issue #423 (D3c): manage_trace debug reports the automation's
// last_triggered, which GetAutomation alone never fills.
func (s *TraceIntegrationTestSuite) TestDebugReportsLastTriggered() {
	_, entityID, _ := s.createTriggeredAutomationWithTrace()

	debug := s.CallTool("manage_trace", map[string]any{
		"action":    "debug",
		"entity_id": entityID,
	})
	s.Require().False(debug.IsError, "manage_trace debug should succeed: %s", resultText(debug))
	s.Contains(resultText(debug), "Last triggered: ")
}
