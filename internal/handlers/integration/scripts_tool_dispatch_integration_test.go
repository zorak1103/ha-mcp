//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

type ScriptToolDispatchTestSuite struct {
	ScriptTestSuite
}

func TestScriptToolDispatch(t *testing.T) {
	suite.Run(t, new(ScriptToolDispatchTestSuite))
}

// TestScriptUpdateViaTool covers the documented GetScript-vs-GetState gotcha
// (AGENTS.md: "GetState returns only state + friendly_name, not full script
// config") by updating only the description via the real manage_script tool
// and confirming the sequence (untouched) survives - if the handler ever
// regressed to building its base config from GetState instead of GetScript,
// this would silently wipe the sequence.
func (s *ScriptToolDispatchTestSuite) TestScriptUpdateViaTool() {
	targetName := GenerateTestID("script_td_target")
	targetEntityID := BuildEntityID("input_boolean", targetName)
	scriptID := GenerateTestID("script_td")
	scriptEntityID := BuildEntityID("script", scriptID)

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteScript(s.Context(), scriptID)
		_ = s.Client().DeleteHelper(s.Context(), targetEntityID)
	})

	err := s.Client().CreateHelper(s.Context(), homeassistant.HelperConfig{
		Platform: "input_boolean",
		Config:   map[string]any{"name": targetName, "initial": false},
	})
	s.Require().NoError(err, "Failed to create target input_boolean")
	_, err = s.WaitForEntity(targetEntityID, 10*time.Second)
	s.Require().NoError(err)

	scriptConfig := homeassistant.ScriptConfig{
		Alias:       "Tool Dispatch Test Script",
		Description: "original description",
		Mode:        "single",
		Sequence: []any{
			map[string]any{
				"service": "input_boolean.turn_on",
				"target":  map[string]any{"entity_id": targetEntityID},
			},
		},
	}
	err = s.Client().CreateScript(s.Context(), scriptID, scriptConfig)
	s.Require().NoError(err, "Failed to create script")

	_, err = s.WaitForEntity(scriptEntityID, scriptAppearTimeout)
	s.Require().NoError(err, "Script did not appear")

	// The action under test: update (description only) via the real manage_script tool.
	result := s.CallTool("manage_script", map[string]any{
		"action":      "update",
		"script_id":   scriptID,
		"description": "updated via tool dispatch test",
	})
	s.Require().False(result.IsError, "manage_script update should succeed, got: %s", resultText(result))

	time.Sleep(1 * time.Second)

	updated, err := s.Client().GetScript(s.Context(), scriptEntityID)
	s.Require().NoError(err)
	s.Require().NotNil(updated.Config)
	s.Equal("updated via tool dispatch test", updated.Config.Description)
	s.Require().Len(updated.Config.Sequence, 1, "sequence must survive an update that only touches description")

	step, ok := updated.Config.Sequence[0].(map[string]any)
	s.Require().True(ok, "sequence step should be a map")

	// Home Assistant normalizes the "service" key to "action" for service-call
	// sequence steps on newer versions when it saves/reads back a script -
	// accept either key so this test doesn't depend on the HA version's schema.
	actionValue, hasAction := step["action"].(string)
	serviceValue, hasService := step["service"].(string)
	switch {
	case hasAction:
		s.Equal("input_boolean.turn_on", actionValue, "sequence content must be preserved, not wiped")
	case hasService:
		s.Equal("input_boolean.turn_on", serviceValue, "sequence content must be preserved, not wiped")
	default:
		s.Fail("sequence step is missing both \"action\" and \"service\" keys", "step: %#v", step)
	}
}

// TestExecuteWithVariablesViaTool pins issue #545: manage_script execute hands its variables to the
// script, so a required select field accepts a valid option and the sequence can read it.
func (s *ScriptToolDispatchTestSuite) TestExecuteWithVariablesViaTool() {
	targetName := GenerateTestID("script_exec_target")
	targetEntityID := BuildEntityID("input_text", targetName)
	scriptID := GenerateTestID("script_exec")
	scriptEntityID := BuildEntityID("script", scriptID)

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteScript(s.Context(), scriptID)
		_ = s.Client().DeleteHelper(s.Context(), targetEntityID)
	})

	err := s.Client().CreateHelper(s.Context(), homeassistant.HelperConfig{
		Platform: "input_text",
		Config:   map[string]any{"name": targetName},
	})
	s.Require().NoError(err, "Failed to create target input_text")
	_, err = s.WaitForEntity(targetEntityID, 10*time.Second)
	s.Require().NoError(err)

	err = s.Client().CreateScript(s.Context(), scriptID, homeassistant.ScriptConfig{
		Alias: scriptID,
		Mode:  "single",
		Fields: map[string]any{
			"mode_field": map[string]any{
				"required": true,
				"selector": map[string]any{"select": map[string]any{"options": []any{"A", "B"}}},
			},
		},
		Sequence: []any{map[string]any{
			"action": "input_text.set_value",
			"target": map[string]any{"entity_id": targetEntityID},
			"data":   map[string]any{"value": "{{ mode_field }}"},
		}},
	})
	s.Require().NoError(err, "Failed to create script")
	_, err = s.WaitForEntity(scriptEntityID, scriptAppearTimeout)
	s.Require().NoError(err, "Script did not appear")

	result := s.CallTool("manage_script", map[string]any{
		"action":    "execute",
		"script_id": scriptEntityID,
		"variables": map[string]any{"mode_field": "B"},
	})
	s.Require().False(result.IsError, "execute with variables should succeed: %s", resultText(result))

	s.Require().Eventually(func() bool {
		state, stateErr := s.Client().GetState(s.Context(), targetEntityID)
		return stateErr == nil && state.State == "B"
	}, 10*time.Second, 200*time.Millisecond, "the script should have written the passed variable")
}

// TestRenamedScriptWritesUseRegistryKey pins issues #552 and #556: a renamed script is patched and
// deleted by its unique_id, also when its new slug is the scripts.yaml key of another script.
func (s *ScriptToolDispatchTestSuite) TestRenamedScriptWritesUseRegistryKey() {
	oldKey := GenerateTestID("script_old")
	takenKey := GenerateTestID("script_taken")
	renamedEntityID := BuildEntityID("script", takenKey)
	otherEntityID := renamedEntityID + "_2"

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteScript(s.Context(), oldKey)
		_ = s.Client().DeleteScript(s.Context(), takenKey)
	})

	err := s.Client().CreateScript(s.Context(), oldKey, homeassistant.ScriptConfig{
		Alias:    oldKey,
		Mode:     "single",
		Sequence: []any{map[string]any{"delay": 1}},
	})
	s.Require().NoError(err, "Failed to create script %s", oldKey)
	_, err = s.WaitForEntity(BuildEntityID("script", oldKey), scriptAppearTimeout)
	s.Require().NoError(err, "Script %s did not appear", oldKey)
	_, err = s.Client().UpdateEntityRegistryEntry(s.Context(), BuildEntityID("script", oldKey),
		homeassistant.EntityRegistryUpdateConfig{NewEntityID: &renamedEntityID})
	s.Require().NoError(err, "Failed to rename the script entity")
	_, err = s.WaitForEntity(renamedEntityID, 10*time.Second)
	s.Require().NoError(err)

	// Issue #568: create names the suffixed entity_id Home Assistant assigns.
	result := s.CallTool("manage_script", map[string]any{
		"action":    "create",
		"script_id": takenKey,
		"alias":     takenKey,
		"sequence":  []any{map[string]any{"delay": 1}},
	})
	s.Require().False(result.IsError, "create should succeed: %s", resultText(result))
	s.Contains(resultText(result), "entity_id: "+otherEntityID)
	_, err = s.WaitForEntity(otherEntityID, scriptAppearTimeout)
	s.Require().NoError(err, "Script %s did not appear", otherEntityID)

	result = s.CallTool("manage_script", map[string]any{
		"action":     "patch",
		"script_id":  renamedEntityID,
		"operations": []any{map[string]any{"op": "add", "path": "/description", "value": "patched"}},
	})
	s.Require().False(result.IsError, "patch of a renamed script should succeed: %s", resultText(result))
	raw, found, err := s.Client().GetConfigFileEntry(s.Context(), "script", oldKey)
	s.Require().NoError(err)
	s.Require().True(found)
	s.Contains(string(raw), "patched", "the patch must land on the renamed script's own key")

	result = s.CallTool("manage_script", map[string]any{"action": "delete", "script_id": takenKey})
	s.Require().True(result.IsError, "a bare id naming two scripts must be refused: %s", resultText(result))
	s.Contains(resultText(result), "ambiguous")

	result = s.CallTool("manage_script", map[string]any{"action": "delete", "script_id": renamedEntityID})
	s.Require().False(result.IsError, "delete should succeed: %s", resultText(result))
	_, found, err = s.Client().GetConfigFileEntry(s.Context(), "script", oldKey)
	s.Require().NoError(err)
	s.False(found, "the renamed script's entry must be gone")
	_, found, err = s.Client().GetConfigFileEntry(s.Context(), "script", takenKey)
	s.Require().NoError(err)
	s.True(found, "the other script must not be touched")
}

// TestCreateAndExecuteCheckTheScript pins issues #565 and #566: create refuses a key that is already in
// scripts.yaml, also when its script was renamed; execute resolves that key and refuses an unknown script.
func (s *ScriptToolDispatchTestSuite) TestCreateAndExecuteCheckTheScript() {
	key := GenerateTestID("script_key")
	renamedEntityID := BuildEntityID("script", GenerateTestID("script_renamed"))
	createArgs := map[string]any{
		"action":    "create",
		"script_id": key,
		"alias":     key,
		"sequence":  []any{map[string]any{"delay": 0}},
	}
	s.RegisterCleanup(func() {
		_ = s.Client().DeleteScript(s.Context(), key)
	})

	result := s.CallTool("manage_script", createArgs)
	s.Require().False(result.IsError, "create with a free key should succeed: %s", resultText(result))
	_, err := s.WaitForEntity(BuildEntityID("script", key), scriptAppearTimeout)
	s.Require().NoError(err, "Script did not appear")
	_, err = s.Client().UpdateEntityRegistryEntry(s.Context(), BuildEntityID("script", key),
		homeassistant.EntityRegistryUpdateConfig{NewEntityID: &renamedEntityID})
	s.Require().NoError(err, "Failed to rename the script entity")
	_, err = s.WaitForEntity(renamedEntityID, 10*time.Second)
	s.Require().NoError(err)

	createArgs["alias"] = "overwritten"
	result = s.CallTool("manage_script", createArgs)
	s.Require().True(result.IsError, "create with an existing key must be refused: %s", resultText(result))
	s.Contains(resultText(result), renamedEntityID)
	raw, found, err := s.Client().GetConfigFileEntry(s.Context(), "script", key)
	s.Require().NoError(err)
	s.Require().True(found)
	s.NotContains(string(raw), "overwritten", "the existing script must not be touched")

	result = s.CallTool("manage_script", map[string]any{"action": "execute", "script_id": key})
	s.Require().False(result.IsError, "execute by scripts.yaml key should succeed: %s", resultText(result))
	s.Contains(resultText(result), renamedEntityID)
	s.Require().Eventually(func() bool {
		state, stateErr := s.Client().GetState(s.Context(), renamedEntityID)
		return stateErr == nil && state.Attributes["last_triggered"] != nil
	}, 10*time.Second, 200*time.Millisecond, "the renamed script should have run")

	result = s.CallTool("manage_script", map[string]any{"action": "execute", "script_id": GenerateTestID("script_missing")})
	s.Require().True(result.IsError, "execute of an unknown script must fail: %s", resultText(result))
	s.Contains(resultText(result), "does not exist")
}

// TestGetNaturalListsAllActionTargets pins issue #404 for scripts: natural manage_script get lists
// every target of a step (entities, devices, areas) instead of collapsing them into "(+N more)".
func (s *ScriptToolDispatchTestSuite) TestGetNaturalListsAllActionTargets() {
	scriptID := GenerateTestID("script_targets")
	scriptEntityID := BuildEntityID("script", scriptID)
	step, want := allTargetsActionStep()

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteScript(s.Context(), scriptID)
	})

	err := s.Client().CreateScript(s.Context(), scriptID, homeassistant.ScriptConfig{
		Alias:    scriptID,
		Mode:     "single",
		Sequence: []any{step},
	})
	s.Require().NoError(err, "Failed to create script")
	_, err = s.WaitForEntity(scriptEntityID, scriptAppearTimeout)
	s.Require().NoError(err, "Script did not appear")

	result := s.CallTool("manage_script", map[string]any{
		"action":    "get",
		"script_id": scriptID,
	})
	s.Require().False(result.IsError, "get should succeed: %s", resultText(result))
	text := resultText(result)
	for _, w := range want {
		s.Contains(text, w)
	}
	s.NotContains(text, "more)")
}

// TestDependenciesFromScriptConfig pins issue #542: get_entity_dependencies lists the entities and
// services of a script's stored sequence, which Home Assistant does not expose as a state attribute.
func (s *ScriptToolDispatchTestSuite) TestDependenciesFromScriptConfig() {
	scriptID := GenerateTestID("script_deps")
	scriptEntityID := BuildEntityID("script", scriptID)
	targetEntityID := BuildEntityID("input_boolean", scriptID)

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteScript(s.Context(), scriptID)
	})

	err := s.Client().CreateScript(s.Context(), scriptID, homeassistant.ScriptConfig{
		Alias: scriptID,
		Mode:  "single",
		Sequence: []any{map[string]any{
			"action": "input_boolean.turn_on",
			"target": map[string]any{"entity_id": targetEntityID},
		}},
	})
	s.Require().NoError(err, "Failed to create script")
	_, err = s.WaitForEntity(scriptEntityID, scriptAppearTimeout)
	s.Require().NoError(err, "Script did not appear")

	result := s.CallTool("get_entity_dependencies", map[string]any{"entity_id": scriptEntityID})
	s.Require().False(result.IsError, "get_entity_dependencies should succeed: %s", resultText(result))
	s.Contains(resultText(result), targetEntityID)
	s.Contains(resultText(result), "input_boolean.turn_on")
}

// TestDependenciesOfNestedSteps pins issues #543, #547, #548 and #571: get_entity_dependencies lists
// entities inside repeat, parallel, if and wait_for_trigger, those that are map keys of scene.apply
// and those in snapshot_entities and variables, and the natural format shows areas and devices.
func (s *ScriptToolDispatchTestSuite) TestDependenciesOfNestedSteps() {
	scriptID := GenerateTestID("script_nested")
	scriptEntityID := BuildEntityID("script", scriptID)
	entity := func(suffix string) string { return BuildEntityID("input_boolean", scriptID+"_"+suffix) }
	area, device := scriptID+"_area", scriptID+"_device"
	turnOn := func(target map[string]any) map[string]any {
		return map[string]any{"action": "input_boolean.turn_on", "target": target}
	}

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteScript(s.Context(), scriptID)
	})

	err := s.Client().CreateScript(s.Context(), scriptID, homeassistant.ScriptConfig{
		Alias: scriptID,
		Mode:  "single",
		Sequence: []any{
			map[string]any{"repeat": map[string]any{
				"count":    2,
				"sequence": []any{turnOn(map[string]any{"entity_id": entity("repeat")})},
			}},
			map[string]any{"parallel": []any{turnOn(map[string]any{"entity_id": entity("parallel")})}},
			map[string]any{
				"if":   []any{map[string]any{"condition": "state", "entity_id": entity("if"), "state": "on"}},
				"then": []any{turnOn(map[string]any{"area_id": area, "device_id": device})},
			},
			map[string]any{"wait_for_trigger": []any{
				map[string]any{"trigger": "state", "entity_id": entity("wait")},
			}},
			map[string]any{
				"action": "scene.apply",
				"data":   map[string]any{"entities": map[string]any{entity("scene"): "on"}},
			},
			map[string]any{"action": "scene.create", "data": map[string]any{
				"scene_id":          scriptID,
				"snapshot_entities": []any{entity("snapshot")},
			}},
			map[string]any{"variables": map[string]any{
				"lamp": entity("variable"), "file": "snapshot.jpg", "self": scriptEntityID,
			}},
		},
	})
	s.Require().NoError(err, "Failed to create script")
	_, err = s.WaitForEntity(scriptEntityID, scriptAppearTimeout)
	s.Require().NoError(err, "Script did not appear")

	result := s.CallTool("get_entity_dependencies", map[string]any{"entity_id": scriptEntityID})
	s.Require().False(result.IsError, "get_entity_dependencies should succeed: %s", resultText(result))
	for _, want := range []string{entity("repeat"), entity("parallel"), entity("if"), entity("wait"), entity("scene"), entity("snapshot"), entity("variable"), area, device} {
		s.Contains(resultText(result), want)
	}

	// Issue #575: values with the shape of an entity ID that no entity has are marked.
	result = s.CallTool("get_entity_dependencies", map[string]any{"entity_id": scriptEntityID, "format": "json"})
	s.Require().False(result.IsError, "get_entity_dependencies should succeed: %s", resultText(result))
	var deps struct {
		Unknown []string `json:"unknown_references"`
	}
	s.Require().NoError(json.Unmarshal([]byte(resultText(result)), &deps))
	s.ElementsMatch([]string{entity("snapshot"), entity("variable"), "snapshot.jpg"}, deps.Unknown)
}

// TestCreateLegacyWaitTriggerWithOptionsGivesHint pins that a legacy trigger written with the
// purpose-specific options/target wrapper in a wait_for_trigger step is rejected with the
// flat-keys hint, as for automations.
func (s *ScriptToolDispatchTestSuite) TestCreateLegacyWaitTriggerWithOptionsGivesHint() {
	entityID := BuildEntityID("input_button", GenerateTestID("script_wait"))

	triggers := map[string]map[string]any{
		"options": {"trigger": "state", "entity_id": entityID, "options": map[string]any{"for": "00:15:00"}},
		"target":  {"trigger": "state", "target": map[string]any{"entity_id": entityID}},
	}
	for name, trigger := range triggers {
		scriptID := GenerateTestID("script_wait_" + name)
		s.RegisterCleanup(func() {
			_ = s.Client().DeleteScript(s.Context(), scriptID)
		})

		result := s.CallTool("manage_script", map[string]any{
			"action":    "create",
			"script_id": scriptID,
			"alias":     scriptID,
			"sequence":  []any{map[string]any{"wait_for_trigger": []any{trigger}}},
		})
		s.Require().True(result.IsError, "legacy wait_for_trigger with %s must be rejected", name)
		s.Contains(resultText(result), "wait_for_trigger[0]."+name)
		s.Contains(resultText(result), "flat keys")
	}
}

// testScriptBlueprintYAML is a minimal script blueprint with one input.
const testScriptBlueprintYAML = `blueprint:
  name: %s
  domain: script
  input:
    message:
      name: Message
      default: hello
sequence:
  - action: persistent_notification.create
    data:
      message: !input message
`

// createBlueprintScript saves a test script blueprint (see testScriptBlueprintYAML) and creates
// the stored blueprint script scriptID from it, input message "hi". It skips the test only when
// blueprint/save is an unknown command. Cleanup deletes the script, then the blueprint (Home
// Assistant refuses to delete a blueprint in use).
func (s *ScriptToolDispatchTestSuite) createBlueprintScript(scriptID string) {
	blueprintPath := testBlueprintPath(scriptID)
	s.saveTestBlueprint("script", blueprintPath, fmt.Sprintf(testScriptBlueprintYAML, scriptID))
	s.RegisterCleanup(func() {
		_ = s.Client().DeleteScript(s.Context(), scriptID)
	})

	// use_blueprint is not a modeled field: decoding keeps it among the verbatim extra keys.
	raw, err := json.Marshal(map[string]any{
		"alias": scriptID,
		"use_blueprint": map[string]any{
			"path":  blueprintPath,
			"input": map[string]any{"message": "hi"},
		},
	})
	s.Require().NoError(err)
	var cfg homeassistant.ScriptConfig
	s.Require().NoError(json.Unmarshal(raw, &cfg))

	s.Require().NoError(s.Client().CreateScript(s.Context(), scriptID, cfg), "Home Assistant rejected the blueprint script")
	_, err = s.WaitForEntity(BuildEntityID("script", scriptID), scriptAppearTimeout)
	s.Require().NoError(err, "Script did not appear")
}

// storedScriptEntry returns scriptID's entry as stored in scripts.yaml.
func (s *ScriptToolDispatchTestSuite) storedScriptEntry(scriptID string) map[string]any {
	raw, found, err := s.Client().GetConfigFileEntry(s.Context(), "script", scriptID)
	s.Require().NoError(err)
	s.Require().True(found, "script %s must have a stored entry", scriptID)
	var entry map[string]any
	s.Require().NoError(json.Unmarshal(raw, &entry))
	return entry
}

// TestBlueprintScriptUpdateKeepsReference pins the blueprint write bug for scripts: an alias
// update of a working blueprint script must keep its use_blueprint reference, not store the
// expansion (a sequence).
func (s *ScriptToolDispatchTestSuite) TestBlueprintScriptUpdateKeepsReference() {
	scriptID := GenerateTestID("script_bp_upd")
	s.createBlueprintScript(scriptID)

	got := s.CallTool("manage_script", map[string]any{"action": "get", "script_id": scriptID})
	s.Require().False(got.IsError, "get should succeed: %s", resultText(got))
	s.Contains(resultText(got), "Blueprint: "+testBlueprintPath(scriptID))

	result := s.CallTool("manage_script", map[string]any{
		"action":    "update",
		"script_id": scriptID,
		"alias":     scriptID + "_renamed",
	})
	s.Require().False(result.IsError, "update should succeed: %s", resultText(result))

	entry := s.storedScriptEntry(scriptID)
	ref, ok := entry["use_blueprint"].(map[string]any)
	s.Require().True(ok, "the stored entry lost use_blueprint: %v", entry)
	s.Equal(testBlueprintPath(scriptID), ref["path"])
	s.NotContains(entry, "sequence", "the expanded sequence must not be stored")
	s.Equal(scriptID+"_renamed", entry["alias"])
}

// TestBlueprintScriptPatchInput pins that a patch on /use_blueprint/input/<name> changes the
// blueprint input in the stored entry and keeps the reference.
func (s *ScriptToolDispatchTestSuite) TestBlueprintScriptPatchInput() {
	scriptID := GenerateTestID("script_bp_patch")
	s.createBlueprintScript(scriptID)

	result := s.CallTool("manage_script", map[string]any{
		"action":    "patch",
		"script_id": scriptID,
		"operations": []any{
			map[string]any{"op": "replace", "path": "/use_blueprint/input/message", "value": "bye"},
		},
	})
	s.Require().False(result.IsError, "patch should succeed: %s", resultText(result))
	s.Contains(resultText(result), "blueprint reference kept")

	entry := s.storedScriptEntry(scriptID)
	ref, ok := entry["use_blueprint"].(map[string]any)
	s.Require().True(ok, "the stored entry lost use_blueprint: %v", entry)
	s.Equal(testBlueprintPath(scriptID), ref["path"])
	input, ok := ref["input"].(map[string]any)
	s.Require().True(ok, "use_blueprint has no input: %v", ref)
	s.Equal("bye", input["message"])
	s.NotContains(entry, "sequence")
}
