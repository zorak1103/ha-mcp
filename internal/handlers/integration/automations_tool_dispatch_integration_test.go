//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

type AutomationToolDispatchTestSuite struct {
	AutomationTestSuite
}

func TestAutomationToolDispatch(t *testing.T) {
	suite.Run(t, new(AutomationToolDispatchTestSuite))
}

// TestAutomationUpdateAndPatchViaTool covers the documented config-ID-vs-
// entity-slug normalization gotcha (AGENTS.md: "manage_automation update ...
// UI-created automations have numeric config IDs differing from entity_id
// suffix") by driving both update and a semantic patch op through the real
// manage_automation tool.
func (s *AutomationToolDispatchTestSuite) TestAutomationUpdateAndPatchViaTool() {
	triggerName := GenerateTestID("auto_td_trigger")
	triggerEntityID := BuildEntityID("input_button", triggerName)
	automationID := GenerateTestID("auto_td")

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteAutomation(s.Context(), automationID)
		_ = s.Client().DeleteHelper(s.Context(), triggerEntityID)
	})

	err := s.Client().CreateHelper(s.Context(), homeassistant.HelperConfig{
		Platform: "input_button",
		Config:   map[string]any{"name": triggerName},
	})
	s.Require().NoError(err, "Failed to create trigger input_button")
	_, err = s.WaitForEntity(triggerEntityID, 30*time.Second)
	s.Require().NoError(err)

	automationConfig := homeassistant.AutomationConfig{
		ID:          automationID,
		Alias:       automationID,
		Description: "original description",
		Mode:        "single",
		Triggers: []any{
			map[string]any{
				"platform":  "state",
				"entity_id": triggerEntityID,
			},
		},
		Actions: []any{
			map[string]any{
				"service": "input_button.press",
				"target":  map[string]any{"entity_id": triggerEntityID},
			},
		},
	}
	err = s.Client().CreateAutomation(s.Context(), automationConfig)
	s.Require().NoError(err, "Failed to create automation")

	_, err = s.WaitForAutomation(automationID, 30*time.Second)
	s.Require().NoError(err, "Automation did not appear")

	// Action under test 1: update via the real manage_automation tool.
	updateResult := s.CallTool("manage_automation", map[string]any{
		"action":        "update",
		"automation_id": automationID,
		"description":   "updated via tool dispatch test",
	})
	s.Require().False(updateResult.IsError, "manage_automation update should succeed, got: %s", resultText(updateResult))

	time.Sleep(1 * time.Second)

	afterUpdate, err := s.Client().GetAutomation(s.Context(), automationID)
	s.Require().NoError(err)
	s.Require().NotNil(afterUpdate.Config)
	s.Equal("updated via tool dispatch test", afterUpdate.Config.Description)

	// Action under test 2: patch (one semantic op) via the real manage_automation tool.
	patchResult := s.CallTool("manage_automation", map[string]any{
		"action":        "patch",
		"automation_id": automationID,
		"operations": []any{
			map[string]any{
				"op":      "add",
				"match":   map[string]any{"entity_id": triggerEntityID},
				"section": "triggers",
				"field":   "for",
				"value":   "00:00:05",
			},
		},
	})
	s.Require().False(patchResult.IsError, "manage_automation patch should succeed, got: %s", resultText(patchResult))

	time.Sleep(1 * time.Second)

	afterPatch, err := s.Client().GetAutomation(s.Context(), automationID)
	s.Require().NoError(err)
	s.Require().NotNil(afterPatch.Config)
	s.Require().NotEmpty(afterPatch.Config.Triggers)
	trigger, ok := afterPatch.Config.Triggers[0].(map[string]any)
	s.Require().True(ok, "trigger should be a map")
	s.Equal("00:00:05", trigger["for"], "trigger should have 'for' field added via semantic patch")
}

// TestPatchLegacyTriggerWithOptionsGivesHint pins issue #304: a legacy trigger
// (state, numeric_state, ...) written with the purpose-specific `options`
// wrapper is rejected by HA with an opaque schema error, and the tool must name
// the cause and the fix. It then applies the hinted flat shape to prove the fix
// actually works.
func (s *AutomationToolDispatchTestSuite) TestPatchLegacyTriggerWithOptionsGivesHint() {
	triggerName := GenerateTestID("auto_opt_trigger")
	triggerEntityID := BuildEntityID("input_button", triggerName)
	automationID := GenerateTestID("auto_opt")

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteAutomation(s.Context(), automationID)
		_ = s.Client().DeleteHelper(s.Context(), triggerEntityID)
	})

	err := s.Client().CreateHelper(s.Context(), homeassistant.HelperConfig{
		Platform: "input_button",
		Config:   map[string]any{"name": triggerName},
	})
	s.Require().NoError(err, "Failed to create trigger input_button")
	_, err = s.WaitForEntity(triggerEntityID, 30*time.Second)
	s.Require().NoError(err)

	err = s.Client().CreateAutomation(s.Context(), homeassistant.AutomationConfig{
		ID:    automationID,
		Alias: automationID,
		Mode:  "single",
		Triggers: []any{
			map[string]any{"platform": "state", "entity_id": triggerEntityID},
		},
		Actions: []any{
			map[string]any{"service": "input_button.press", "target": map[string]any{"entity_id": triggerEntityID}},
		},
	})
	s.Require().NoError(err, "Failed to create automation")
	_, err = s.WaitForAutomation(automationID, 30*time.Second)
	s.Require().NoError(err, "Automation did not appear")

	patchTrigger := func(trigger map[string]any) *mcp.ToolsCallResult {
		return s.CallTool("manage_automation", map[string]any{
			"action":        "patch",
			"automation_id": automationID,
			"operations": []any{
				map[string]any{"op": "add", "path": "/triggers/-", "value": trigger},
			},
		})
	}

	// Wrong shape: options wrapper on a legacy trigger.
	bad := patchTrigger(map[string]any{
		"trigger":   "state",
		"entity_id": triggerEntityID,
		"to":        "on",
		"options":   map[string]any{"for": "00:15:00"},
	})
	s.Require().True(bad.IsError, "legacy trigger with options must be rejected")
	s.Contains(resultText(bad), "Hint:")
	s.Contains(resultText(bad), "flat keys")

	// Wrong shape: target wrapper on a legacy trigger.
	badTarget := patchTrigger(map[string]any{
		"trigger": "state",
		"target":  map[string]any{"entity_id": triggerEntityID},
		"to":      "on",
	})
	s.Require().True(badTarget.IsError, "legacy trigger with target must be rejected")
	s.Contains(resultText(badTarget), "Hint:")
	s.Contains(resultText(badTarget), "flat keys")

	// The hinted fix: flat keys.
	good := patchTrigger(map[string]any{
		"trigger":   "state",
		"entity_id": triggerEntityID,
		"to":        "on",
		"for":       "00:15:00",
	})
	s.Require().False(good.IsError, "flat-shape trigger should be accepted, got: %s", resultText(good))
}

// TestAutomationUpdate_ConfigFileEntryExists_StorageManaged verifies the config-file existence
// guard (added to prevent writes silently orphaning entries not already present in the managed
// config file) does not falsely refuse a storage-managed automation created through the
// tool — the regression this change must not introduce.
func (s *AutomationToolDispatchTestSuite) TestAutomationUpdate_ConfigFileEntryExists_StorageManaged() {
	triggerName := GenerateTestID("auto_probe_trigger")
	triggerEntityID := BuildEntityID("input_button", triggerName)
	automationID := GenerateTestID("auto_probe")

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteAutomation(s.Context(), automationID)
		_ = s.Client().DeleteHelper(s.Context(), triggerEntityID)
	})

	err := s.Client().CreateHelper(s.Context(), homeassistant.HelperConfig{
		Platform: "input_button",
		Config:   map[string]any{"name": triggerName},
	})
	s.Require().NoError(err, "Failed to create trigger input_button")
	_, err = s.WaitForEntity(triggerEntityID, 30*time.Second)
	s.Require().NoError(err)

	automationConfig := homeassistant.AutomationConfig{
		ID:          automationID,
		Alias:       automationID,
		Description: "original description",
		Mode:        "single",
		Triggers: []any{
			map[string]any{"platform": "state", "entity_id": triggerEntityID},
		},
		Actions: []any{
			map[string]any{"service": "input_button.press", "target": map[string]any{"entity_id": triggerEntityID}},
		},
	}
	err = s.Client().CreateAutomation(s.Context(), automationConfig)
	s.Require().NoError(err, "Failed to create automation")
	_, err = s.WaitForAutomation(automationID, 30*time.Second)
	s.Require().NoError(err, "Automation did not appear")

	// Confirm the probe itself reports true for a real storage-managed automation.
	entry, found, err := s.Client().GetConfigFileEntry(s.Context(), "automation", automationID)
	s.Require().NoError(err)
	s.True(found, "a storage-managed automation must probe as present in automations.yaml")
	s.Contains(string(entry), automationID, "the stored entry body must be returned")

	// And the real tool path must still succeed end-to-end.
	updateResult := s.CallTool("manage_automation", map[string]any{
		"action":        "update",
		"automation_id": automationID,
		"description":   "updated via config-file-guard probe test",
	})
	s.Require().False(updateResult.IsError, "update on a storage-managed automation must succeed, got: %s", resultText(updateResult))
}

// TestManageAutomationTrigger drives manage_automation action=trigger end to end: the new run is
// reported by run_id, skip_condition is honored in both directions (HA defaults it to true), the
// run's trace is readable by that run_id, and an unknown automation is an error (HA itself would
// silently accept the unknown entity_id).
func (s *AutomationToolDispatchTestSuite) TestManageAutomationTrigger() {
	targetName := GenerateTestID("auto_trig_target")
	targetEntityID := BuildEntityID("input_boolean", targetName)
	buttonName := GenerateTestID("auto_trig_button")
	buttonEntityID := BuildEntityID("input_button", buttonName)
	automationID := GenerateTestID("auto_trig")
	automationEntityID := BuildEntityID("automation", automationID)

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteAutomation(s.Context(), automationID)
		_ = s.Client().DeleteHelper(s.Context(), targetEntityID)
		_ = s.Client().DeleteHelper(s.Context(), buttonEntityID)
	})

	err := s.Client().CreateHelper(s.Context(), homeassistant.HelperConfig{
		Platform: "input_boolean",
		Config:   map[string]any{"name": targetName, "initial": false},
	})
	s.Require().NoError(err, "Failed to create target input_boolean")
	err = s.Client().CreateHelper(s.Context(), homeassistant.HelperConfig{
		Platform: "input_button",
		Config:   map[string]any{"name": buttonName},
	})
	s.Require().NoError(err, "Failed to create trigger input_button")
	_, err = s.WaitForEntity(targetEntityID, 30*time.Second)
	s.Require().NoError(err)
	_, err = s.WaitForEntity(buttonEntityID, 30*time.Second)
	s.Require().NoError(err)

	// The button is never pressed, so every run in this test comes from the trigger action. The
	// condition is false while the target is off, which makes skip_condition observable.
	err = s.Client().CreateAutomation(s.Context(), homeassistant.AutomationConfig{
		ID:    automationID,
		Alias: automationID,
		Mode:  "single",
		Triggers: []any{
			map[string]any{"platform": "state", "entity_id": buttonEntityID},
		},
		Conditions: []any{
			map[string]any{"condition": "state", "entity_id": targetEntityID, "state": "on"},
		},
		Actions: []any{
			map[string]any{"service": "input_boolean.turn_on", "target": map[string]any{"entity_id": targetEntityID}},
		},
	})
	s.Require().NoError(err, "Failed to create automation")
	_, err = s.WaitForAutomation(automationID, 30*time.Second)
	s.Require().NoError(err, "Automation did not appear")
	_, err = s.WaitForEntity(automationEntityID, 30*time.Second)
	s.Require().NoError(err, "Automation entity did not appear")

	trigger := func(args map[string]any) map[string]any {
		args["action"] = "trigger"
		args["automation_id"] = automationID
		args["format"] = "json"
		result := s.CallTool("manage_automation", args)
		s.Require().False(result.IsError, "trigger should succeed: %s", resultText(result))
		var out map[string]any
		s.Require().NoError(json.Unmarshal([]byte(resultText(result)), &out), "trigger JSON should parse")
		s.Require().NotContains(out, "warning", "the new run should have been followed")
		return out
	}

	// 1. skip_condition=false evaluates the false condition: a rejected run with its own run_id.
	rejected := trigger(map[string]any{"skip_condition": false})
	s.Equal(automationEntityID, rejected["entity_id"])
	s.Equal("failed_conditions", rejected["script_execution"])
	s.NotEmpty(rejected["run_id"])
	state, err := s.Client().GetState(s.Context(), targetEntityID)
	s.Require().NoError(err)
	s.Equal("off", state.State, "a run stopped at its conditions must not execute the actions")

	// 2. Default skips the conditions, so the actions run and the target turns on.
	ran := trigger(map[string]any{})
	runID, _ := ran["run_id"].(string)
	s.Require().NotEmpty(runID)
	s.NotEqual(rejected["run_id"], runID, "each trigger is a new run")
	s.Eventually(func() bool {
		st, getErr := s.Client().GetState(s.Context(), targetEntityID)
		return getErr == nil && st.State == "on"
	}, 15*time.Second, 250*time.Millisecond, "the triggered run should have turned the target on")

	// 3. The reported run_id addresses exactly that run's trace.
	traceResult := s.CallTool("manage_trace", map[string]any{
		"action":        "get",
		"automation_id": automationID,
		"run_id":        runID,
		"format":        "json",
	})
	s.Require().False(traceResult.IsError, "manage_trace get should succeed: %s", resultText(traceResult))
	var trace map[string]any
	s.Require().NoError(json.Unmarshal([]byte(resultText(traceResult)), &trace))
	s.Equal(runID, trace["run_id"])

	// 4. HA accepts an unknown entity_id silently; the tool must not.
	unknown := s.CallTool("manage_automation", map[string]any{
		"action":        "trigger",
		"automation_id": GenerateTestID("auto_trig_missing"),
	})
	s.True(unknown.IsError, "triggering a nonexistent automation must be an error")
}

// TestGetByEntityIDAlias pins issue #381: entity_id 'automation.<id>' addresses
// a single automation exactly like automation_id, while an entity_id of another
// domain is rejected by name instead of falling back to a search.
func (s *AutomationToolDispatchTestSuite) TestGetByEntityIDAlias() {
	automationID := GenerateTestID("auto_alias")

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteAutomation(s.Context(), automationID)
	})

	err := s.Client().CreateAutomation(s.Context(), homeassistant.AutomationConfig{
		ID:    automationID,
		Alias: automationID,
		Mode:  "single",
		Triggers: []any{
			map[string]any{"platform": "state", "entity_id": "sun.sun"},
		},
		Actions: []any{
			map[string]any{"service": "logbook.log", "data": map[string]any{"name": "mcptest", "message": "alias"}},
		},
	})
	s.Require().NoError(err, "Failed to create automation")

	created, err := s.WaitForAutomation(automationID, 30*time.Second)
	s.Require().NoError(err, "Automation did not appear")
	s.Require().NotEmpty(created.EntityID)

	got := s.CallTool("manage_automation", map[string]any{
		"action":    "get",
		"entity_id": created.EntityID,
	})
	s.Require().False(got.IsError, "get by entity_id alias should succeed: %s", resultText(got))
	s.Contains(resultText(got), automationID)

	other := s.CallTool("manage_automation", map[string]any{
		"action":    "get",
		"entity_id": "light.mcptest_none",
	})
	s.True(other.IsError, "a non-automation entity_id must be an error")
	s.Contains(resultText(other), "is not an automation")
}

// waitForEntityIDByConfigID polls ListAutomations until it lists an automation whose config id is
// configID and returns that automation's entity_id. An automation's entity_id cannot be predicted
// from its alias (docs/agents/gotchas.md), so tests whose alias differs from the config id must
// look it up this way.
func (s *AutomationToolDispatchTestSuite) waitForEntityIDByConfigID(configID string, timeout time.Duration) string {
	var entityID string
	s.Require().Eventually(func() bool {
		automations, err := s.Client().ListAutomations(s.Context())
		if err != nil {
			return false
		}
		for _, auto := range automations {
			if auto.ConfigID == configID && auto.EntityID != "" {
				entityID = auto.EntityID
				return true
			}
		}
		return false
	}, timeout, 500*time.Millisecond, "no automation with config id %s appeared", configID)
	return entityID
}

// TestGetReportsDisabledAutomation pins issue #423: manage_automation get reports the real state
// and name of an automation. The alias differs from the config id, so the bare-config-id get goes
// through findAutomationByID; the automation is toggled by entity_id (#424).
func (s *AutomationToolDispatchTestSuite) TestGetReportsDisabledAutomation() {
	automationID := GenerateTestID("auto_state")
	alias := automationID + " State Check"

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteAutomation(s.Context(), automationID)
	})

	err := s.Client().CreateAutomation(s.Context(), homeassistant.AutomationConfig{
		ID:    automationID,
		Alias: alias,
		Mode:  "single",
		Triggers: []any{
			map[string]any{"platform": "event", "event_type": automationID + "_event"},
		},
		Actions: []any{
			map[string]any{"service": "logbook.log", "data": map[string]any{"name": "mcptest", "message": "state"}},
		},
	})
	s.Require().NoError(err, "Failed to create automation")
	entityID := s.waitForEntityIDByConfigID(automationID, 30*time.Second)

	toggle := func(enabled bool, wantState string) {
		result := s.CallTool("manage_automation", map[string]any{
			"action":    "toggle",
			"entity_id": entityID,
			"enabled":   enabled,
		})
		s.Require().False(result.IsError, "toggle should succeed: %s", resultText(result))
		s.Require().Eventually(func() bool {
			st, getErr := s.Client().GetState(s.Context(), entityID)
			return getErr == nil && st != nil && st.State == wantState
		}, 15*time.Second, 250*time.Millisecond, "%s should reach state %q", entityID, wantState)
	}
	getNatural := func() string {
		result := s.CallTool("manage_automation", map[string]any{
			"action":        "get",
			"automation_id": automationID,
		})
		s.Require().False(result.IsError, "get should succeed: %s", resultText(result))
		return resultText(result)
	}

	toggle(false, "off")

	natural := getNatural()
	s.Contains(natural, "Automation: "+alias+" (disabled)")
	s.NotContains(natural, "(enabled)")

	jsonResult := s.CallTool("manage_automation", map[string]any{
		"action":    "get",
		"entity_id": entityID,
		"format":    "json",
	})
	s.Require().False(jsonResult.IsError, "get (json) should succeed: %s", resultText(jsonResult))
	var got map[string]any
	s.Require().NoError(json.Unmarshal([]byte(resultText(jsonResult)), &got), "get JSON should parse")
	s.Equal("off", got["state"])
	s.Equal(alias, got["friendly_name"])

	deps := s.CallTool("get_entity_dependencies", map[string]any{"entity_id": entityID})
	s.Require().False(deps.IsError, "get_entity_dependencies should succeed: %s", resultText(deps))
	s.Contains(resultText(deps), fmt.Sprintf("%s (%s) - automation", entityID, alias))

	toggle(true, "on")
	s.Contains(getNatural(), alias+" (enabled)")
}

// TestWritesRefusePartialAliasMatch pins issue #438 against Home Assistant: delete and update refuse
// an automation_id that is only a fragment of the alias (nothing is deleted), while the exact
// friendly name still deletes it.
func (s *AutomationToolDispatchTestSuite) TestWritesRefusePartialAliasMatch() {
	automationID := GenerateTestID("partial_guard")
	alias := automationID + " Partial Guard"
	fragment := automationID + " Partial"

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteAutomation(s.Context(), automationID)
	})

	err := s.Client().CreateAutomation(s.Context(), homeassistant.AutomationConfig{
		ID:    automationID,
		Alias: alias,
		Mode:  "single",
		Triggers: []any{
			map[string]any{"platform": "event", "event_type": automationID + "_event"},
		},
		Actions: []any{
			map[string]any{"service": "logbook.log", "data": map[string]any{"name": "mcptest", "message": "partial guard"}},
		},
	})
	s.Require().NoError(err, "Failed to create automation")
	entityID := s.waitForEntityIDByConfigID(automationID, 30*time.Second)

	del := s.CallTool("manage_automation", map[string]any{"action": "delete", "automation_id": fragment})
	s.Require().True(del.IsError, "delete by alias fragment must be refused: %s", resultText(del))
	s.Contains(resultText(del), "did you mean "+entityID)
	_, err = s.Client().GetState(s.Context(), entityID)
	s.Require().NoError(err, "%s must still exist after the refused delete", entityID)

	upd := s.CallTool("manage_automation", map[string]any{"action": "update", "automation_id": fragment, "description": "x"})
	s.Require().True(upd.IsError, "update by alias fragment must be refused: %s", resultText(upd))

	exact := s.CallTool("manage_automation", map[string]any{"action": "delete", "automation_id": alias})
	s.Require().False(exact.IsError, "delete by exact friendly name should succeed: %s", resultText(exact))
	s.Require().Eventually(func() bool {
		_, getErr := s.Client().GetState(s.Context(), entityID)
		return getErr != nil
	}, 15*time.Second, 250*time.Millisecond, "%s should disappear after the exact delete", entityID)
}

// allTargetsActionStep returns a service-call step whose target names three entities, a device and
// an area (mcptest ids, nothing needs to exist), and the texts natural get must show for it.
func allTargetsActionStep() (step map[string]any, want []string) {
	a := BuildEntityID("input_boolean", GenerateTestID("tgt_a"))
	b := BuildEntityID("input_boolean", GenerateTestID("tgt_b"))
	c := BuildEntityID("input_boolean", GenerateTestID("tgt_c"))
	dev := GenerateTestID("tgt_dev")
	area := GenerateTestID("tgt_area")

	step = map[string]any{
		"action": "input_boolean.turn_on",
		"target": map[string]any{
			"entity_id": []any{a, b, c},
			"device_id": []any{dev},
			"area_id":   []any{area},
		},
	}
	return step, []string{a, b, c, "device_id: " + dev, "area_id: " + area}
}

// TestGetNaturalListsAllActionTargets pins issue #404: natural get lists every target of an
// action (entities, devices, areas) instead of collapsing them into "(+N more)".
func (s *AutomationToolDispatchTestSuite) TestGetNaturalListsAllActionTargets() {
	automationID := GenerateTestID("auto_targets")
	step, want := allTargetsActionStep()

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteAutomation(s.Context(), automationID)
	})

	err := s.Client().CreateAutomation(s.Context(), homeassistant.AutomationConfig{
		ID:    automationID,
		Alias: automationID,
		Mode:  "single",
		Triggers: []any{
			map[string]any{"platform": "event", "event_type": automationID + "_event"},
		},
		Actions: []any{step},
	})
	s.Require().NoError(err, "Failed to create automation")
	_, err = s.WaitForAutomation(automationID, 30*time.Second)
	s.Require().NoError(err, "Automation did not appear")

	result := s.CallTool("manage_automation", map[string]any{
		"action":        "get",
		"automation_id": automationID,
	})
	s.Require().False(result.IsError, "get should succeed: %s", resultText(result))
	text := resultText(result)
	for _, w := range want {
		s.Contains(text, w)
	}
	s.NotContains(text, "more)")
}

// TestGetBlueprintAutomationExpanded is a guard for decision D2 of issue #404: Home Assistant
// returns a working blueprint automation expanded (triggers, actions), not as its use_blueprint
// reference. It skips only when blueprint/save is unavailable; a save rejection fails it.
func (s *AutomationToolDispatchTestSuite) TestGetBlueprintAutomationExpanded() {
	automationID := GenerateTestID("auto_bp")
	motionEntityID, lightEntityID := s.createBlueprintAutomation(automationID)

	result := s.CallTool("manage_automation", map[string]any{
		"action":        "get",
		"automation_id": automationID,
	})
	s.Require().False(result.IsError, "get should succeed: %s", resultText(result))
	text := resultText(result)
	s.Contains(text, "Triggers (")
	s.Contains(text, motionEntityID)
	s.Contains(text, lightEntityID)
	s.NotContains(text, "Triggers: None")
	// #427: the stored reference is shown although Home Assistant returned the entry expanded.
	s.Contains(text, "Blueprint: "+testBlueprintPath(automationID))
	s.Contains(text, "no_motion_wait")
}

// testAutomationBlueprintYAML is a minimal automation blueprint with the input names of the
// bundled homeassistant/motion_light.yaml, which a test instance need not have installed.
const testAutomationBlueprintYAML = `blueprint:
  name: %s
  domain: automation
  input:
    motion_entity:
      name: Motion Sensor
      selector:
        entity: {}
    light_target:
      name: Light
      selector:
        target:
          entity:
            domain: light
    no_motion_wait:
      name: Wait time
      default: 120
      selector:
        number:
          min: 0
          max: 3600
          unit_of_measurement: seconds
triggers:
  - trigger: state
    entity_id: !input motion_entity
    to: "on"
actions:
  - action: light.turn_on
    target: !input light_target
  - delay:
      seconds: !input no_motion_wait
`

// testBlueprintPath is the blueprint path createBlueprintAutomation saves the blueprint of
// automationID under (blueprint/save appends .yaml, blueprint/delete needs it).
func testBlueprintPath(automationID string) string {
	return "mcptest/" + automationID + ".yaml"
}

// createBlueprintAutomation saves a test automation blueprint (see testAutomationBlueprintYAML)
// and creates the stored blueprint automation automationID from it, inputs motion_entity,
// light_target and no_motion_wait 45. It returns the motion and light entity ids used as inputs
// and skips the test only when blueprint/save is an unknown command. Cleanup deletes the
// automation, then the blueprint (Home Assistant refuses to delete a blueprint in use).
func (s *AutomationToolDispatchTestSuite) createBlueprintAutomation(automationID string) (motion, light string) {
	blueprintPath := testBlueprintPath(automationID)
	_, err := s.Client().SendHACSCommand(s.Context(), "blueprint/save", map[string]any{
		"domain": "automation",
		"path":   blueprintPath,
		"yaml":   fmt.Sprintf(testAutomationBlueprintYAML, automationID),
	})
	if err != nil && strings.Contains(err.Error(), "unknown_command") {
		s.T().Skipf("blueprint/save is not available: %v", err)
	}
	s.Require().NoError(err, "Failed to save the test blueprint")
	// Registered first so it runs last (t.Cleanup is LIFO), after the automation is gone.
	s.RegisterCleanup(func() { s.deleteTestBlueprint(blueprintPath) })

	motion = BuildEntityID("binary_sensor", automationID+"_motion")
	light = BuildEntityID("light", automationID+"_light")
	s.RegisterCleanup(func() {
		_ = s.Client().DeleteAutomation(s.Context(), automationID)
	})

	// use_blueprint is not a modeled field: decoding keeps it among the verbatim extra keys.
	raw, err := json.Marshal(map[string]any{
		"id":    automationID,
		"alias": automationID,
		"use_blueprint": map[string]any{
			"path": blueprintPath,
			"input": map[string]any{
				"motion_entity":  motion,
				"light_target":   map[string]any{"entity_id": light},
				"no_motion_wait": 45,
			},
		},
	})
	s.Require().NoError(err)
	var cfg homeassistant.AutomationConfig
	s.Require().NoError(json.Unmarshal(raw, &cfg))

	err = s.Client().CreateAutomation(s.Context(), cfg)
	s.Require().NoError(err, "Home Assistant rejected the blueprint automation")
	_, err = s.WaitForAutomation(automationID, 30*time.Second)
	s.Require().NoError(err, "Automation did not appear")
	return motion, light
}

// deleteTestBlueprint removes a test automation blueprint, retrying for a while: Home Assistant
// refuses while an automation still uses it, and the deleted automation unloads asynchronously.
func (s *AutomationToolDispatchTestSuite) deleteTestBlueprint(blueprintPath string) {
	var err error
	for range 20 {
		_, err = s.Client().SendHACSCommand(s.Context(), "blueprint/delete", map[string]any{
			"domain": "automation",
			"path":   blueprintPath,
		})
		if err == nil {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	s.T().Logf("could not delete test blueprint %s: %v", blueprintPath, err)
}

// storedAutomationEntry returns automationID's entry as stored in automations.yaml.
func (s *AutomationToolDispatchTestSuite) storedAutomationEntry(automationID string) map[string]any {
	raw, found, err := s.Client().GetConfigFileEntry(s.Context(), "automation", automationID)
	s.Require().NoError(err)
	s.Require().True(found, "automation %s must have a stored entry", automationID)
	var entry map[string]any
	s.Require().NoError(json.Unmarshal(raw, &entry))
	return entry
}

// TestBlueprintAutomationUpdateKeepsReference pins the blueprint write bug: an alias update of a
// working blueprint automation must keep its use_blueprint reference, not store the expansion.
func (s *AutomationToolDispatchTestSuite) TestBlueprintAutomationUpdateKeepsReference() {
	automationID := GenerateTestID("auto_bp_upd")
	s.createBlueprintAutomation(automationID)

	result := s.CallTool("manage_automation", map[string]any{
		"action":        "update",
		"automation_id": automationID,
		"alias":         automationID + "_renamed",
	})
	s.Require().False(result.IsError, "update should succeed: %s", resultText(result))

	entry := s.storedAutomationEntry(automationID)
	ref, ok := entry["use_blueprint"].(map[string]any)
	s.Require().True(ok, "the stored entry lost use_blueprint: %v", entry)
	s.Equal(testBlueprintPath(automationID), ref["path"])
	s.NotContains(entry, "triggers", "the expanded triggers must not be stored")
	s.Equal(automationID+"_renamed", entry["alias"])
}

// TestBlueprintAutomationPatchInput pins that a patch on /use_blueprint/input/<name> changes the
// blueprint input in the stored entry and keeps the reference.
func (s *AutomationToolDispatchTestSuite) TestBlueprintAutomationPatchInput() {
	automationID := GenerateTestID("auto_bp_patch")
	s.createBlueprintAutomation(automationID)

	result := s.CallTool("manage_automation", map[string]any{
		"action":        "patch",
		"automation_id": automationID,
		"operations": []any{
			map[string]any{"op": "replace", "path": "/use_blueprint/input/no_motion_wait", "value": 90},
		},
	})
	s.Require().False(result.IsError, "patch should succeed: %s", resultText(result))
	s.Contains(resultText(result), "blueprint reference kept")

	entry := s.storedAutomationEntry(automationID)
	ref, ok := entry["use_blueprint"].(map[string]any)
	s.Require().True(ok, "the stored entry lost use_blueprint: %v", entry)
	s.Equal(testBlueprintPath(automationID), ref["path"])
	input, ok := ref["input"].(map[string]any)
	s.Require().True(ok, "use_blueprint has no input: %v", ref)
	s.EqualValues(90, input["no_motion_wait"])
	s.NotContains(entry, "triggers")
}

// TestBlueprintAutomationUpdateRefusesTrigger pins that update refuses a content argument on a
// blueprint automation and leaves the stored entry untouched.
func (s *AutomationToolDispatchTestSuite) TestBlueprintAutomationUpdateRefusesTrigger() {
	automationID := GenerateTestID("auto_bp_refuse")
	motionEntityID, _ := s.createBlueprintAutomation(automationID)

	before, found, err := s.Client().GetConfigFileEntry(s.Context(), "automation", automationID)
	s.Require().NoError(err)
	s.Require().True(found)

	result := s.CallTool("manage_automation", map[string]any{
		"action":        "update",
		"automation_id": automationID,
		"trigger": []any{
			map[string]any{"trigger": "state", "entity_id": motionEntityID, "to": "off"},
		},
	})
	s.Require().True(result.IsError, "update with trigger must be refused, got: %s", resultText(result))
	s.Contains(resultText(result), "trigger")
	s.Contains(resultText(result), testBlueprintPath(automationID))

	after, found, err := s.Client().GetConfigFileEntry(s.Context(), "automation", automationID)
	s.Require().NoError(err)
	s.Require().True(found)
	s.JSONEq(string(before), string(after), "the stored entry must be unchanged")
}

// TestToggleAndTriggerByConfigIDWithDifferentSlug pins #424: an automation whose alias slugifies
// to an entity id that differs from its config id must be toggled and triggered by config id on
// its real entity. HA ignores service calls on unknown entity ids, so acting on
// "automation.<config id>" would report success while nothing happened.
func (s *AutomationToolDispatchTestSuite) TestToggleAndTriggerByConfigIDWithDifferentSlug() {
	configID := GenerateTestID("auto_slug")
	s.RegisterCleanup(func() {
		_ = s.Client().DeleteAutomation(s.Context(), configID)
	})

	// An event trigger nobody fires: every run in this test comes from the trigger action.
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

	// 1. trigger by config id runs the real automation.
	triggerResult := s.CallTool("manage_automation", map[string]any{
		"action":        "trigger",
		"automation_id": configID,
		"format":        "json",
	})
	s.Require().False(triggerResult.IsError, "trigger by config id should succeed: %s", resultText(triggerResult))
	var triggered map[string]any
	s.Require().NoError(json.Unmarshal([]byte(resultText(triggerResult)), &triggered), "trigger JSON should parse")
	s.Equal(realEntityID, triggered["entity_id"])
	s.NotEmpty(triggered["run_id"], "the run of the real automation should have been observed")

	// 2. toggle by config id disables the real automation.
	toggleResult := s.CallTool("manage_automation", map[string]any{
		"action":        "toggle",
		"automation_id": configID,
		"enabled":       false,
	})
	s.Require().False(toggleResult.IsError, "toggle by config id should succeed: %s", resultText(toggleResult))
	s.Contains(resultText(toggleResult), realEntityID)
	s.Eventually(func() bool {
		st, getErr := s.Client().GetState(s.Context(), realEntityID)
		return getErr == nil && st.State == "off"
	}, 10*time.Second, 250*time.Millisecond, "the real automation entity should be off")

	// 3. an id that resolves to nothing is an error, not a silent success.
	missingResult := s.CallTool("manage_automation", map[string]any{
		"action":        "toggle",
		"automation_id": GenerateTestID("missing"),
		"enabled":       true,
	})
	s.True(missingResult.IsError, "toggle of an unknown automation must fail: %s", resultText(missingResult))
	s.Contains(resultText(missingResult), "automation not found")
}
