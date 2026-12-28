//go:build integration

package integration

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

type EntityManageIntegrationTestSuite struct {
	IntegrationTestSuite
}

func TestEntityManageIntegration(t *testing.T) {
	suite.Run(t, new(EntityManageIntegrationTestSuite))
}

func (s *EntityManageIntegrationTestSuite) TestEntityUpdateBasicFields() {
	// Create a helper entity to test registry updates on
	testName := GenerateTestID("entity_update")
	entityID := BuildEntityID("input_boolean", testName)

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteHelper(s.Context(), entityID)
	})

	// Create input_boolean helper
	config := homeassistant.HelperConfig{
		Platform: "input_boolean",
		Config: map[string]any{
			"name": testName,
		},
	}

	err := s.Client().CreateHelper(s.Context(), config)
	s.Require().NoError(err, "Failed to create helper")

	_, err = s.WaitForEntity(entityID, 5*time.Second)
	s.Require().NoError(err, "Helper did not appear")

	// Wait for entity to be registered
	time.Sleep(500 * time.Millisecond)

	// Get entity registry entry before update to verify it exists
	registry, err := s.Client().GetEntityRegistry(s.Context())
	s.Require().NoError(err, "Failed to get entity registry")

	var found bool
	for _, entry := range registry {
		if entry.EntityID == entityID {
			found = true
			s.T().Logf("Found entity in registry: EntityID=%s, Name=%s", entry.EntityID, entry.Name)
			break
		}
	}
	s.Require().True(found, "Entity should exist in registry before update")

	// Update entity registry: change name only (icon may not work for all entity types)
	updateConfig := homeassistant.EntityRegistryUpdateConfig{
		Name: stringPtr("Updated Test Name"),
	}

	updated, err := s.Client().UpdateEntityRegistryEntry(s.Context(), entityID, updateConfig)
	if err != nil {
		s.T().Logf("Update error: %v", err)
	}
	s.Require().NoError(err, "Failed to update entity")
	s.Require().NotNil(updated, "Updated entity should not be nil")
	s.T().Logf("Updated entity: EntityID=%s, Name=%s", updated.EntityID, updated.Name)

	// Verify the updated entity is returned directly (API wraps response in "entity_entry")
	s.Equal(entityID, updated.EntityID, "Entity ID should not change")
	s.Equal("Updated Test Name", updated.Name, "Name should be updated")

	// Cleanup
	err = s.Client().DeleteHelper(s.Context(), entityID)
	s.Require().NoError(err)
}

func (s *EntityManageIntegrationTestSuite) TestEntityUpdateDisable() {
	// Create a helper entity to test disabling
	testName := GenerateTestID("entity_disable")
	entityID := BuildEntityID("input_boolean", testName)

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteHelper(s.Context(), entityID)
	})

	// Create helper
	config := homeassistant.HelperConfig{
		Platform: "input_boolean",
		Config: map[string]any{
			"name": testName,
		},
	}

	err := s.Client().CreateHelper(s.Context(), config)
	s.Require().NoError(err, "Failed to create helper")

	_, err = s.WaitForEntity(entityID, 5*time.Second)
	s.Require().NoError(err, "Helper did not appear")

	time.Sleep(500 * time.Millisecond)

	// Disable entity
	updateConfig := homeassistant.EntityRegistryUpdateConfig{
		DisabledBy: stringPtr("user"),
	}

	_, err = s.Client().UpdateEntityRegistryEntry(s.Context(), entityID, updateConfig)
	s.Require().NoError(err, "Failed to disable entity")

	// Verify via registry
	time.Sleep(500 * time.Millisecond)
	registry, err := s.Client().GetEntityRegistry(s.Context())
	s.Require().NoError(err)

	var disabledEntry *homeassistant.EntityRegistryEntry
	for _, entry := range registry {
		if entry.EntityID == entityID {
			disabledEntry = &entry
			break
		}
	}
	s.Require().NotNil(disabledEntry)
	s.Equal("user", disabledEntry.DisabledBy, "Entity should be disabled by user")

	// Re-enable via the empty-string clear sentinel (serialized as JSON null,
	// issue #264) and verify disabled_by is cleared.
	clearSentinel := ""
	_, err = s.Client().UpdateEntityRegistryEntry(s.Context(), entityID, homeassistant.EntityRegistryUpdateConfig{
		DisabledBy: &clearSentinel,
	})
	s.Require().NoError(err, "Failed to re-enable entity (disabled_by null)")

	time.Sleep(500 * time.Millisecond)
	registry, err = s.Client().GetEntityRegistry(s.Context())
	s.Require().NoError(err)
	for _, entry := range registry {
		if entry.EntityID == entityID {
			s.Empty(entry.DisabledBy, "disabled_by should be cleared after re-enable")
			break
		}
	}

	// Cleanup
	err = s.Client().DeleteHelper(s.Context(), entityID)
	s.Require().NoError(err)
}

// Issue #264: a rename-only update that also carries disabled_by/hidden_by
// (the empty-string clear sentinels, serialized as JSON null) must succeed -
// HA previously rejected the whole update with "not a valid value at
// 'disabled_by'; Got ”" because the sentinels were sent as empty strings.
func (s *EntityManageIntegrationTestSuite) TestEntityRenameWithEnumSentinels() {
	testName := GenerateTestID("entity_rename_enum")
	entityID := BuildEntityID("input_boolean", testName)
	newTestName := GenerateTestID("entity_renamed_enum")
	newEntityID := BuildEntityID("input_boolean", newTestName)

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteHelper(s.Context(), entityID)
		_ = s.Client().RemoveEntityRegistryEntry(s.Context(), newEntityID)
	})

	err := s.Client().CreateHelper(s.Context(), homeassistant.HelperConfig{
		Platform: "input_boolean",
		Config:   map[string]any{"name": testName},
	})
	s.Require().NoError(err, "failed to create helper")

	_, err = s.WaitForEntity(entityID, 5*time.Second)
	s.Require().NoError(err, "helper did not appear")
	time.Sleep(500 * time.Millisecond)

	// Rename + clear both enum fields in one call - the exact shape the
	// issue reported failing.
	clearSentinel := ""
	_, err = s.Client().UpdateEntityRegistryEntry(s.Context(), entityID, homeassistant.EntityRegistryUpdateConfig{
		NewEntityID: &newEntityID,
		DisabledBy:  &clearSentinel,
		HiddenBy:    &clearSentinel,
	})
	s.Require().NoError(err, "rename-only update with enum sentinels should not be rejected")

	// Metadata-only update with sentinels, no other field present.
	_, err = s.Client().UpdateEntityRegistryEntry(s.Context(), newEntityID, homeassistant.EntityRegistryUpdateConfig{
		DisabledBy: &clearSentinel,
		HiddenBy:   &clearSentinel,
	})
	s.Require().NoError(err, "metadata-only update with enum sentinels should not be rejected")

	// Verify the rename landed and the entity is neither disabled nor hidden.
	time.Sleep(1 * time.Second)
	registry, err := s.Client().GetEntityRegistry(s.Context())
	s.Require().NoError(err)
	var found *homeassistant.EntityRegistryEntry
	for _, entry := range registry {
		if entry.EntityID == newEntityID {
			found = &entry
			break
		}
	}
	s.Require().NotNil(found, "renamed entity should exist in registry")
	s.Empty(found.DisabledBy, "disabled_by should be clear")
	s.Empty(found.HiddenBy, "hidden_by should be clear")
}

func (s *EntityManageIntegrationTestSuite) TestEntityUpdateAliases() {
	// Create a helper entity
	testName := GenerateTestID("entity_aliases")
	entityID := BuildEntityID("input_boolean", testName)

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteHelper(s.Context(), entityID)
	})

	// Create helper
	config := homeassistant.HelperConfig{
		Platform: "input_boolean",
		Config: map[string]any{
			"name": testName,
		},
	}

	err := s.Client().CreateHelper(s.Context(), config)
	s.Require().NoError(err, "Failed to create helper")

	_, err = s.WaitForEntity(entityID, 5*time.Second)
	s.Require().NoError(err, "Helper did not appear")

	time.Sleep(500 * time.Millisecond)

	// Update with aliases only
	updateConfig := homeassistant.EntityRegistryUpdateConfig{
		Aliases: []string{"test_alias_1", "test_alias_2"},
	}

	_, err = s.Client().UpdateEntityRegistryEntry(s.Context(), entityID, updateConfig)
	s.Require().NoError(err, "Failed to update aliases")

	// The registry list has no aliases; only the single entry does.
	entry, err := s.Client().GetEntityRegistryEntry(s.Context(), entityID)
	s.Require().NoError(err)
	s.Equal([]string{"test_alias_1", "test_alias_2"}, entry.Aliases, "Aliases should be updated")

	// Cleanup
	err = s.Client().DeleteHelper(s.Context(), entityID)
	s.Require().NoError(err)
}

// TestEntityAliasModes drives add, remove and get through manage_entity and
// checks that Home Assistant's computed-name placeholder (null) survives (#530).
func (s *EntityManageIntegrationTestSuite) TestEntityAliasModes() {
	name := GenerateTestID("entity_alias_modes")
	entityID := BuildEntityID("input_boolean", name)
	s.RegisterCleanup(func() { _ = s.Client().DeleteHelper(s.Context(), entityID) })
	s.Require().NoError(s.Client().CreateHelper(s.Context(), homeassistant.HelperConfig{
		Platform: "input_boolean",
		Config:   map[string]any{"name": name},
	}))
	_, err := s.WaitForEntity(entityID, 5*time.Second)
	s.Require().NoError(err, "Helper did not appear")

	stored := func() []string {
		entry, err := s.Client().GetEntityRegistryEntry(s.Context(), entityID)
		s.Require().NoError(err)
		return entry.Aliases
	}
	update := func(mode string, aliases ...any) {
		result := s.CallTool("manage_entity", map[string]any{
			"action": "update", "entity_id": entityID, "aliases": aliases, "alias_mode": mode,
		})
		s.Require().False(result.IsError, resultText(result))
	}

	initial := stored() // [""] where Home Assistant has the placeholder, else empty
	update("add", "alias one")
	update("add", "alias two")
	s.Equal(append(slices.Clone(initial), "alias one", "alias two"), stored(), "add must keep the stored aliases")

	got := resultText(s.CallTool("manage_entity", map[string]any{"action": "get", "entity_id": entityID}))
	s.Contains(got, "Aliases: alias one, alias two")
	got = resultText(s.CallTool("analyze_entity", map[string]any{"entity_id": entityID}))
	s.Contains(got, "- Aliases: alias one, alias two", "analyze_entity must show the stored aliases (#532)")

	update("remove", "alias one")
	s.Equal(append(slices.Clone(initial), "alias two"), stored(), "remove must keep the other aliases")

	update("replace", "alias three")
	s.Equal(append(slices.Clone(initial), "alias three"), stored(), "replace must keep the placeholder")
}

func (s *EntityManageIntegrationTestSuite) TestEntityRename() {
	// Create a helper entity to test renaming
	testName := GenerateTestID("entity_rename")
	oldEntityID := BuildEntityID("input_boolean", testName)
	newTestName := GenerateTestID("entity_renamed")
	newEntityID := BuildEntityID("input_boolean", newTestName)

	s.RegisterCleanup(func() {
		// Try to delete both old and new entity IDs
		_ = s.Client().DeleteHelper(s.Context(), oldEntityID)
		_ = s.Client().DeleteHelper(s.Context(), newEntityID)
	})

	// Create helper
	config := homeassistant.HelperConfig{
		Platform: "input_boolean",
		Config: map[string]any{
			"name": testName,
		},
	}

	err := s.Client().CreateHelper(s.Context(), config)
	s.Require().NoError(err, "Failed to create helper")

	entity, err := s.WaitForEntity(oldEntityID, 5*time.Second)
	s.Require().NoError(err, "Helper did not appear")
	s.Equal(oldEntityID, entity.EntityID)

	time.Sleep(500 * time.Millisecond)

	// Rename entity
	updateConfig := homeassistant.EntityRegistryUpdateConfig{
		NewEntityID: &newEntityID,
	}

	_, err = s.Client().UpdateEntityRegistryEntry(s.Context(), oldEntityID, updateConfig)
	s.Require().NoError(err, "Failed to rename entity")

	// Wait for rename to propagate
	time.Sleep(1 * time.Second)

	// Verify rename in registry
	registry, err := s.Client().GetEntityRegistry(s.Context())
	s.Require().NoError(err)

	var foundNew bool
	for _, entry := range registry {
		if entry.EntityID == newEntityID {
			foundNew = true
			s.T().Logf("Found renamed entity: %s", newEntityID)
			break
		}
	}
	s.Require().True(foundNew, "Renamed entity should exist in registry")

	// Verify old entity ID is gone
	_, err = s.Client().GetState(s.Context(), oldEntityID)
	s.Error(err, "Old entity ID should not exist")

	// Verify new entity ID exists and wait for it to be fully available
	entity, err = s.WaitForEntity(newEntityID, 5*time.Second)
	s.Require().NoError(err, "New entity ID should exist")
	s.Equal(newEntityID, entity.EntityID)

	// Cleanup using entity registry removal (after rename, DeleteHelper may not work)
	// Use RemoveEntityRegistryEntry which removes the entity from registry
	err = s.Client().RemoveEntityRegistryEntry(s.Context(), newEntityID)
	s.Require().NoError(err, "Failed to remove renamed entity")

	// Wait for deletion
	time.Sleep(1 * time.Second)

	// Verify deletion via registry
	registry, err = s.Client().GetEntityRegistry(s.Context())
	s.Require().NoError(err)

	var stillExists bool
	for _, entry := range registry {
		if entry.EntityID == newEntityID {
			stillExists = true
			break
		}
	}
	s.False(stillExists, "Entity should be removed from registry")
}

func (s *EntityManageIntegrationTestSuite) TestEntityUpdateLabels() {
	testName := GenerateTestID("entity_labels")
	entityID := BuildEntityID("input_boolean", testName)

	// Create a test label first (entity labels must exist in label registry)
	labelID := s.CreateTestLabel("entity_lbl")

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteHelper(s.Context(), entityID)
	})

	// Create helper entity
	err := s.Client().CreateHelper(s.Context(), homeassistant.HelperConfig{
		Platform: "input_boolean",
		Config:   map[string]any{"name": testName},
	})
	s.Require().NoError(err, "failed to create helper")

	_, err = s.WaitForEntity(entityID, 5*time.Second)
	s.Require().NoError(err, "helper did not appear")
	time.Sleep(500 * time.Millisecond)

	// Set label on entity
	_, err = s.Client().UpdateEntityRegistryEntry(s.Context(), entityID, homeassistant.EntityRegistryUpdateConfig{
		Labels: []string{labelID},
	})
	s.Require().NoError(err, "failed to set labels")

	// Verify label in registry
	time.Sleep(500 * time.Millisecond)
	registry, err := s.Client().GetEntityRegistry(s.Context())
	s.Require().NoError(err)

	var found bool
	for _, entry := range registry {
		if entry.EntityID == entityID {
			found = true
			s.Contains(entry.Labels, labelID, "label should be set on entity")
			break
		}
	}
	s.Require().True(found, "entity should exist in registry")

	// Clear labels (replace with empty — note: omitempty may prevent full clear;
	// this verifies the API round-trip for the label field)
	secondLabelID := s.CreateTestLabel("entity_lbl2")

	_, err = s.Client().UpdateEntityRegistryEntry(s.Context(), entityID, homeassistant.EntityRegistryUpdateConfig{
		Labels: []string{secondLabelID},
	})
	s.Require().NoError(err, "failed to replace labels")

	time.Sleep(500 * time.Millisecond)
	registry, err = s.Client().GetEntityRegistry(s.Context())
	s.Require().NoError(err)
	for _, entry := range registry {
		if entry.EntityID == entityID {
			s.Contains(entry.Labels, secondLabelID, "new label should replace old label")
			s.NotContains(entry.Labels, labelID, "old label should be replaced")
			break
		}
	}

	// Cleanup
	err = s.Client().DeleteHelper(s.Context(), entityID)
	s.Require().NoError(err)
}

// rawEntityRegistryEntry reads an entity's registry entry through the raw
// config/entity_registry/get command, keeping each field as raw JSON so a
// stored null can be told from a stored empty string (the typed
// EntityRegistryEntry decodes both alike).
func (s *EntityManageIntegrationTestSuite) rawEntityRegistryEntry(entityID string) map[string]json.RawMessage {
	s.T().Helper()

	ws := homeassistant.NewWSClient(s.config.URL, s.config.Token)
	s.Require().NoError(ws.Connect(s.Context()), "Failed to connect WebSocket client")
	defer func() { _ = ws.Close() }()

	result, err := ws.SendCommand(s.Context(), "config/entity_registry/get", map[string]any{"entity_id": entityID})
	s.Require().NoError(err, "config/entity_registry/get failed")

	var raw map[string]json.RawMessage
	s.Require().NoError(json.Unmarshal(result.Result, &raw), "Failed to decode raw registry entry")
	return raw
}

// TestEntityClearFieldsStoresNull verifies that clearing name, icon and area_id
// with "" stores JSON null in the entity registry (issue #446), not "".
func (s *EntityManageIntegrationTestSuite) TestEntityClearFieldsStoresNull() {
	testName := GenerateTestID("entity_clear")
	entityID := BuildEntityID("input_boolean", testName)

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteHelper(s.Context(), entityID)
	})

	err := s.Client().CreateHelper(s.Context(), homeassistant.HelperConfig{
		Platform: "input_boolean",
		Config:   map[string]any{"name": testName},
	})
	s.Require().NoError(err, "Failed to create helper")

	_, err = s.WaitForEntity(entityID, 5*time.Second)
	s.Require().NoError(err, "Helper did not appear")
	time.Sleep(500 * time.Millisecond)

	// Clearing area_id on a fresh helper (never had one) must succeed and read null.
	res := s.CallTool("manage_entity", map[string]any{
		"action": "update", "entity_id": entityID, "area_id": "",
	})
	s.Require().False(res.IsError, "clearing area_id on a fresh helper failed: %s", resultText(res))
	s.Equal("null", string(s.rawEntityRegistryEntry(entityID)["area_id"]), "fresh-helper area_id should read null")

	args := map[string]any{
		"action": "update", "entity_id": entityID,
		"name": "Custom", "icon": "mdi:lamp",
	}
	areas, err := s.Client().GetAreaRegistry(s.Context())
	s.Require().NoError(err, "Failed to get area registry")
	checkArea := len(areas) > 0
	if checkArea {
		args["area_id"] = areas[0].AreaID
	} else {
		s.T().Log("no areas in the registry; skipping the area_id part")
	}
	res = s.CallTool("manage_entity", args)
	s.Require().False(res.IsError, "setting name/icon/area_id failed: %s", resultText(res))

	raw := s.rawEntityRegistryEntry(entityID)
	s.Equal(`"Custom"`, string(raw["name"]))
	s.Equal(`"mdi:lamp"`, string(raw["icon"]))

	clearArgs := map[string]any{
		"action": "update", "entity_id": entityID,
		"name": "", "icon": "",
	}
	if checkArea {
		clearArgs["area_id"] = ""
	}
	res = s.CallTool("manage_entity", clearArgs)
	s.Require().False(res.IsError, "clearing name/icon/area_id failed: %s", resultText(res))

	raw = s.rawEntityRegistryEntry(entityID)
	s.Equal("null", string(raw["name"]), "name should be stored as null")
	s.Equal("null", string(raw["icon"]), "icon should be stored as null")
	s.Equal("null", string(raw["area_id"]), "area_id should be stored as null")
}

// TestEntityClearNameShowsAutomationAlias pins that Home Assistant shows the
// automation alias as friendly_name once a registry name is cleared on an
// automation entity.
func (s *EntityManageIntegrationTestSuite) TestEntityClearNameShowsAutomationAlias() {
	testID := GenerateTestID("clear_alias")
	alias := testID + " Alias"
	oldEntityID := BuildEntityID("automation", testID+"_alias")
	newEntityID := BuildEntityID("automation", testID+"_renamed")

	s.RegisterCleanup(func() {
		_ = s.Client().DeleteAutomation(s.Context(), testID)
		_ = s.Client().RemoveEntityRegistryEntry(s.Context(), newEntityID)
		_ = s.Client().RemoveEntityRegistryEntry(s.Context(), oldEntityID)
	})

	err := s.Client().CreateAutomation(s.Context(), homeassistant.AutomationConfig{
		ID:    testID,
		Alias: alias,
		Mode:  "single",
		Triggers: []any{
			map[string]any{"platform": "event", "event_type": testID + "_never"},
		},
		Actions: []any{
			map[string]any{"delay": map[string]any{"seconds": 1}},
		},
	})
	s.Require().NoError(err, "Failed to create automation")

	_, err = s.WaitForEntity(oldEntityID, 30*time.Second)
	s.Require().NoError(err, "Automation entity did not appear")

	res := s.CallTool("manage_entity", map[string]any{
		"action": "update", "entity_id": oldEntityID,
		"new_entity_id": newEntityID, "name": "Custom",
	})
	s.Require().False(res.IsError, "rename failed: %s", resultText(res))
	_, err = s.WaitForEntity(newEntityID, 10*time.Second)
	s.Require().NoError(err, "Renamed automation entity did not appear")

	res = s.CallTool("manage_entity", map[string]any{
		"action": "update", "entity_id": newEntityID, "name": "",
	})
	s.Require().False(res.IsError, "clearing name failed: %s", resultText(res))

	var friendly any
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		state, err := s.Client().GetState(s.Context(), newEntityID)
		s.Require().NoError(err)
		friendly = state.Attributes["friendly_name"]
		if friendly != "Custom" {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	s.T().Logf("friendly_name after clearing name: %#v", friendly)
	s.Equal(alias, friendly, "friendly_name after clearing the registry name")
}

// Helper function to create string pointers
func stringPtr(s string) *string {
	return &s
}

// TestSensorDisplayOptions drives manage_entity through set, merge, an unusable
// unit and clear of the sensor display options (issue #528).
func (s *EntityManageIntegrationTestSuite) TestSensorDisplayOptions() {
	name := GenerateTestID("sensor_options")
	entityID := BuildEntityID("sensor", name)
	s.RegisterCleanup(func() { _ = s.Client().DeleteHelper(s.Context(), entityID) })
	s.Require().NoError(s.Client().CreateHelper(s.Context(), homeassistant.HelperConfig{
		Platform: "template",
		Config: map[string]any{
			"name": name, "template_type": "sensor", "state": "{{ 20 }}",
			"device_class": "temperature", "unit_of_measurement": "°C", "state_class": "measurement",
		},
	}))
	_, err := s.WaitForEntity(entityID, 5*time.Second)
	s.Require().NoError(err)

	unit := func() any {
		state, stateErr := s.Client().GetState(s.Context(), entityID)
		s.Require().NoError(stateErr)
		return state.Attributes["unit_of_measurement"]
	}
	initialUnit := unit()
	target := "K"

	update := func(args map[string]any) string {
		args["action"], args["entity_id"] = "update", entityID
		result := s.CallTool("manage_entity", args)
		s.Require().False(result.IsError, resultText(result))
		text := ""
		for _, c := range result.Content {
			text += c.Text + "\n"
		}
		return text
	}

	s.NotContains(update(map[string]any{"unit_of_measurement": target}), "WARNING:")
	s.Equal(target, unit(), "Home Assistant should report the new display unit")

	update(map[string]any{"display_precision": 1})
	got := resultText(s.CallTool("manage_entity", map[string]any{"action": "get", "entity_id": entityID}))
	s.Contains(got, "display_precision=1")
	s.Contains(got, "unit_of_measurement="+target, "setting the precision must keep the unit")

	s.Contains(update(map[string]any{"unit_of_measurement": "kg"}), "WARNING:")

	update(map[string]any{"unit_of_measurement": "", "display_precision": ""})
	got = resultText(s.CallTool("manage_entity", map[string]any{"action": "get", "entity_id": entityID}))
	s.NotContains(got, " display_precision=")
	s.NotContains(got, "unit_of_measurement=")
	s.Eventually(func() bool { return unit() == initialUnit }, 5*time.Second, 200*time.Millisecond, "clearing should restore the unit")
}
