//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/zorak1103/ha-mcp/internal/handlers/formatter"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// DeviceManageIntegrationTestSuite tests manage_device at the API level.
// Devices cannot be created or deleted via API — tests find an existing device,
// apply changes, and restore original values in cleanup.
type DeviceManageIntegrationTestSuite struct {
	IntegrationTestSuite
}

func TestDeviceManageIntegration(t *testing.T) {
	suite.Run(t, new(DeviceManageIntegrationTestSuite))
}

// findAnyDevice returns the first non-disabled device from the registry, or nil
// if the registry is empty.
func (s *DeviceManageIntegrationTestSuite) findAnyDevice() *homeassistant.DeviceRegistryEntry {
	devices, err := s.Client().GetDeviceRegistry(s.Context())
	if err != nil || len(devices) == 0 {
		return nil
	}
	for i := range devices {
		if devices[i].DisabledBy == "" {
			return &devices[i]
		}
	}
	return nil
}

// findDeviceByID returns a device entry from the registry, or nil if not found.
func (s *DeviceManageIntegrationTestSuite) findDeviceByID(deviceID string) *homeassistant.DeviceRegistryEntry {
	devices, err := s.Client().GetDeviceRegistry(s.Context())
	if err != nil {
		return nil
	}
	for i := range devices {
		if devices[i].ID == deviceID {
			return &devices[i]
		}
	}
	return nil
}

// assertDeviceAttrIsNone asserts through a rendered template that a device registry
// attribute is unset (null), not an empty string (issue #429). DeviceRegistryEntry
// decodes both as "", so only the template can tell them apart.
func (s *DeviceManageIntegrationTestSuite) assertDeviceAttrIsNone(deviceID, attr string) {
	tmpl := fmt.Sprintf("{{ device_attr('%s', '%s') is none }}", deviceID, attr)
	out, err := s.Client().RenderTemplate(s.Context(), tmpl)
	s.Require().NoError(err, "rendering the device_attr template should succeed")
	s.Equal("True", strings.TrimSpace(out), "%s should be stored as null after clearing", attr)
}

// TestDeviceRegistryList verifies that GetDeviceRegistry returns a parseable result.
func (s *DeviceManageIntegrationTestSuite) TestDeviceRegistryList() {
	devices, err := s.Client().GetDeviceRegistry(s.Context())
	s.Require().NoError(err, "GetDeviceRegistry should succeed")
	s.T().Logf("Found %d device(s) in registry", len(devices))

	// Basic structural checks on whatever devices are present
	for _, d := range devices {
		s.NotEmpty(d.ID, "every device entry should have an ID")
	}
}

// TestDeviceUpdateNameByUser sets a custom display name on a device, verifies it,
// then restores the original name.
func (s *DeviceManageIntegrationTestSuite) TestDeviceUpdateNameByUser() {
	device := s.findAnyDevice()
	if device == nil {
		s.T().Skip("no devices available in registry")
	}

	deviceID := device.ID
	originalName := device.NameByUser

	// Restore original name on cleanup
	s.RegisterCleanup(func() {
		_, _ = s.Client().UpdateDeviceRegistryEntry(s.Context(), deviceID,
			homeassistant.DeviceRegistryUpdateConfig{NameByUser: &originalName})
	})

	customName := "mcptest_device_name"
	updated, err := s.Client().UpdateDeviceRegistryEntry(s.Context(), deviceID,
		homeassistant.DeviceRegistryUpdateConfig{NameByUser: &customName})
	s.Require().NoError(err, "UpdateDeviceRegistryEntry should succeed")

	// API may return empty entry — verify via registry if needed
	if updated != nil && updated.ID != "" {
		s.Equal(customName, updated.NameByUser, "NameByUser should be updated")
	} else {
		time.Sleep(500 * time.Millisecond)
		d := s.findDeviceByID(deviceID)
		s.Require().NotNil(d, "device should exist in registry")
		s.Equal(customName, d.NameByUser, "NameByUser should be reflected in registry")
	}

	// Restore
	_, err = s.Client().UpdateDeviceRegistryEntry(s.Context(), deviceID,
		homeassistant.DeviceRegistryUpdateConfig{NameByUser: &originalName})
	s.Require().NoError(err, "restoring original name should succeed")

	// A device that started without a name must end without one (null, not "").
	if originalName == "" {
		s.assertDeviceAttrIsNone(deviceID, "name_by_user")
	}
}

// TestDeviceUpdateAreaAssignment assigns a test area to a device, verifies it,
// then clears the area assignment and deletes the test area.
func (s *DeviceManageIntegrationTestSuite) TestDeviceUpdateAreaAssignment() {
	device := s.findAnyDevice()
	if device == nil {
		s.T().Skip("no devices available in registry")
	}

	deviceID := device.ID
	originalAreaID := device.AreaID

	// Create a test area to assign
	areaName := GenerateTestID("dev_area")
	createdArea, err := s.Client().CreateArea(s.Context(), homeassistant.AreaConfig{Name: areaName})
	s.Require().NoError(err, "failed to create test area")
	testAreaID := createdArea.AreaID

	// Restore original area assignment and delete test area on cleanup
	s.RegisterCleanup(func() {
		_, _ = s.Client().UpdateDeviceRegistryEntry(s.Context(), deviceID,
			homeassistant.DeviceRegistryUpdateConfig{AreaID: &originalAreaID})
		_ = s.Client().DeleteArea(s.Context(), testAreaID)
	})

	time.Sleep(500 * time.Millisecond)

	// Assign test area to device
	updated, err := s.Client().UpdateDeviceRegistryEntry(s.Context(), deviceID,
		homeassistant.DeviceRegistryUpdateConfig{AreaID: &testAreaID})
	s.Require().NoError(err, "assigning area to device should succeed")

	if updated != nil && updated.ID != "" {
		s.Equal(testAreaID, updated.AreaID, "AreaID should be updated")
	} else {
		time.Sleep(500 * time.Millisecond)
		d := s.findDeviceByID(deviceID)
		s.Require().NotNil(d, "device should exist in registry")
		s.Equal(testAreaID, d.AreaID, "AreaID should be reflected in registry")
	}

	// Clear area assignment
	emptyAreaID := ""
	_, err = s.Client().UpdateDeviceRegistryEntry(s.Context(), deviceID,
		homeassistant.DeviceRegistryUpdateConfig{AreaID: &emptyAreaID})
	s.Require().NoError(err, "clearing area assignment should succeed")

	time.Sleep(500 * time.Millisecond)
	d := s.findDeviceByID(deviceID)
	s.Require().NotNil(d)
	s.Empty(d.AreaID, "AreaID should be cleared")
	s.assertDeviceAttrIsNone(deviceID, "area_id")

	// Restore original area
	_, err = s.Client().UpdateDeviceRegistryEntry(s.Context(), deviceID,
		homeassistant.DeviceRegistryUpdateConfig{AreaID: &originalAreaID})
	s.Require().NoError(err, "restoring original area should succeed")
	_ = s.Client().DeleteArea(s.Context(), testAreaID)
}

// TestDeviceDeleteDryRunChangesNothing runs manage_device delete with dry_run on a
// real device and verifies the plan parses and the device is still there. It never
// runs a real delete.
func (s *DeviceManageIntegrationTestSuite) TestDeviceDeleteDryRunChangesNothing() {
	device := s.findAnyDevice()
	if device == nil {
		s.T().Skip("no devices available in registry")
	}

	result := s.CallTool("manage_device", map[string]any{
		"action":    "delete",
		"device_id": device.ID,
		"dry_run":   true,
		"format":    "json",
	})
	s.Require().NotNil(result)
	s.Require().False(result.IsError, "dry run should not fail: %+v", result.Content)
	s.Require().NotEmpty(result.Content)

	var plan map[string]any
	s.Require().NoError(json.Unmarshal([]byte(result.Content[0].Text), &plan), "dry run JSON should parse: %s", result.Content[0].Text)
	s.Equal(true, plan["dry_run"], "dry_run should be true")
	s.Equal(device.ID, plan["device_id"], "device_id should match")
	s.Contains(plan, "config_entries", "config_entries should be present")
	s.Contains(plan, "removable", "removable should be present")

	s.NotNil(s.findDeviceByID(device.ID), "device must still exist after a dry run")
}

// TestDeviceUpdateLabels sets labels on a device, verifies them, replaces them,
// then restores the original labels.
func (s *DeviceManageIntegrationTestSuite) TestDeviceUpdateLabels() {
	device := s.findAnyDevice()
	if device == nil {
		s.T().Skip("no devices available in registry")
	}

	deviceID := device.ID
	originalLabels := device.Labels

	// Create two test labels to use on the device
	label1ID := s.CreateTestLabel("dev_lbl1")
	label2ID := s.CreateTestLabel("dev_lbl2")

	// Restore original labels on cleanup
	s.RegisterCleanup(func() {
		_, _ = s.Client().UpdateDeviceRegistryEntry(s.Context(), deviceID,
			homeassistant.DeviceRegistryUpdateConfig{Labels: originalLabels})
	})

	time.Sleep(500 * time.Millisecond)

	// Set two labels on the device
	twoLabels := []string{label1ID, label2ID}
	updated, err := s.Client().UpdateDeviceRegistryEntry(s.Context(), deviceID,
		homeassistant.DeviceRegistryUpdateConfig{Labels: twoLabels})
	s.Require().NoError(err, "setting labels should succeed")

	if updated != nil && updated.ID != "" {
		s.ElementsMatch(twoLabels, updated.Labels, "both labels should be set")
	} else {
		time.Sleep(500 * time.Millisecond)
		d := s.findDeviceByID(deviceID)
		s.Require().NotNil(d)
		s.ElementsMatch(twoLabels, d.Labels, "both labels should be reflected in registry")
	}

	// Replace with only one label (replace semantics at API level)
	oneLabel := []string{label2ID}
	_, err = s.Client().UpdateDeviceRegistryEntry(s.Context(), deviceID,
		homeassistant.DeviceRegistryUpdateConfig{Labels: oneLabel})
	s.Require().NoError(err, "replacing labels should succeed")

	time.Sleep(500 * time.Millisecond)
	d := s.findDeviceByID(deviceID)
	s.Require().NotNil(d)
	s.ElementsMatch(oneLabel, d.Labels, "label should be replaced")
	s.NotContains(d.Labels, label1ID, "first label should no longer be present")

	// Restore original labels
	_, err = s.Client().UpdateDeviceRegistryEntry(s.Context(), deviceID,
		homeassistant.DeviceRegistryUpdateConfig{Labels: originalLabels})
	s.Require().NoError(err, "restoring labels should succeed")
}

// TestGetRegistryDevicesNaturalShowsIDs pins issue #404: natural get_registry type=devices lists
// the id of every device it holds, names a device by name_by_user first, and verbose output adds
// the default name when it differs.
func (s *DeviceManageIntegrationTestSuite) TestGetRegistryDevicesNaturalShowsIDs() {
	devices, err := s.Client().GetDeviceRegistry(s.Context())
	s.Require().NoError(err, "GetDeviceRegistry should succeed")
	var enabled []homeassistant.DeviceRegistryEntry
	for _, d := range devices {
		if d.DisabledBy == "" {
			enabled = append(enabled, d)
		}
	}
	if len(enabled) == 0 {
		s.T().Skip("no devices available in registry")
	}

	getDevices := func(args map[string]any) string {
		result := s.CallTool("get_registry", args)
		s.Require().False(result.IsError, "get_registry should succeed: %s", resultText(result))
		return resultText(result)
	}

	natural := getDevices(map[string]any{"type": "devices"})
	var missing []string
	for _, d := range enabled {
		if !strings.Contains(natural, d.ID) {
			missing = append(missing, d.ID)
		}
	}
	s.Empty(missing, "natural get_registry type=devices must list every enabled device id")

	var device *homeassistant.DeviceRegistryEntry
	for i := range enabled {
		if enabled[i].Name != "" {
			device = &enabled[i]
			break
		}
	}
	if device == nil {
		s.T().Log("no enabled device with a name: skipping the name_by_user part")
		return
	}

	deviceID := device.ID
	defaultName := device.Name
	originalNameByUser := device.NameByUser
	s.RegisterCleanup(func() {
		_, _ = s.Client().UpdateDeviceRegistryEntry(s.Context(), deviceID,
			homeassistant.DeviceRegistryUpdateConfig{NameByUser: &originalNameByUser})
	})

	nameByUser := GenerateTestID("dev")
	_, err = s.Client().UpdateDeviceRegistryEntry(s.Context(), deviceID,
		homeassistant.DeviceRegistryUpdateConfig{NameByUser: &nameByUser})
	s.Require().NoError(err, "UpdateDeviceRegistryEntry should succeed")

	natural = getDevices(map[string]any{"type": "devices"})
	wantLine := fmt.Sprintf("%s (%s)", nameByUser, deviceID)
	s.True(strings.Contains(natural, wantLine), "natural get_registry type=devices should contain %q", wantLine)

	verbose := getDevices(map[string]any{"type": "devices", "verbose": true, "limit": 1000})
	wantDefault := "default name: " + defaultName
	s.True(strings.Contains(verbose, wantDefault), "verbose get_registry type=devices should contain %q", wantDefault)
}

// TestGetRegistryEntitiesAndAllNaturalShowIDs pins issue #425: non-verbose natural
// get_registry type=entities lists the entity ID of every entry on the page, and type=all
// lists every enabled device ID plus the first EntityListCap enabled entity IDs (in ID order),
// then points to type=entities paging when more exist.
func (s *DeviceManageIntegrationTestSuite) TestGetRegistryEntitiesAndAllNaturalShowIDs() {
	entities, err := s.Client().GetEntityRegistry(s.Context())
	s.Require().NoError(err, "GetEntityRegistry should succeed")
	var enabledIDs []string
	for _, e := range entities {
		if e.DisabledBy == "" {
			enabledIDs = append(enabledIDs, e.EntityID)
		}
	}
	if len(enabledIDs) == 0 {
		s.T().Skip("no enabled entities available in registry")
	}
	sort.Strings(enabledIDs)

	getRegistry := func(args map[string]any) string {
		result := s.CallTool("get_registry", args)
		s.Require().False(result.IsError, "get_registry should succeed: %s", resultText(result))
		return resultText(result)
	}

	const pageSize = 20
	page := enabledIDs[:min(pageSize, len(enabledIDs))]
	natural := getRegistry(map[string]any{"type": "entities", "limit": pageSize})
	var missing []string
	for _, id := range page {
		if !strings.Contains(natural, "("+id+")") {
			missing = append(missing, id)
		}
	}
	s.Empty(missing, "natural get_registry type=entities limit=%d must list the first enabled entity ids", pageSize)

	all := getRegistry(map[string]any{"type": "all"})
	listed := enabledIDs[:min(formatter.EntityListCap, len(enabledIDs))]
	missing = nil
	for _, id := range listed {
		if !strings.Contains(all, "("+id+")") {
			missing = append(missing, id)
		}
	}
	s.Empty(missing, "natural get_registry type=all must list the first %d enabled entity ids", len(listed))
	if len(enabledIDs) > formatter.EntityListCap {
		moreLine := fmt.Sprintf("... and %d more: use get_registry type=entities with limit/cursor",
			len(enabledIDs)-formatter.EntityListCap)
		s.Contains(all, moreLine, "type=all must point to type=entities paging past the cap")
	} else {
		s.NotContains(all, "more: use get_registry type=entities", "type=all must not show a more line under the cap")
	}

	devices, err := s.Client().GetDeviceRegistry(s.Context())
	s.Require().NoError(err, "GetDeviceRegistry should succeed")
	missing = nil
	for _, d := range devices {
		if d.DisabledBy == "" && !strings.Contains(all, "("+d.ID+")") {
			missing = append(missing, d.ID)
		}
	}
	s.Empty(missing, "natural get_registry type=all must list every enabled device id")
}

// TestAnalyzeTargetNaturalNamesDevices pins issue #426: natural analyze_target lists a referenced
// device as "Name (device_id)", naming it by name_by_user first, then name.
func (s *DeviceManageIntegrationTestSuite) TestAnalyzeTargetNaturalNamesDevices() {
	devices, err := s.Client().GetDeviceRegistry(s.Context())
	s.Require().NoError(err, "GetDeviceRegistry should succeed")
	var device *homeassistant.DeviceRegistryEntry
	for i := range devices {
		if devices[i].DisabledBy == "" && formatter.SanitizeDisplayName(devices[i].DisplayName()) != "" {
			device = &devices[i]
			break
		}
	}
	if device == nil {
		s.T().Skip("no enabled device with a display name in registry")
	}

	result := s.CallTool("analyze_target", map[string]any{"info": "entities", "device_id": device.ID})
	s.Require().False(result.IsError, "analyze_target should succeed: %s", resultText(result))
	want := fmt.Sprintf("%s (%s)", formatter.SanitizeDisplayName(device.DisplayName()), device.ID)
	s.Contains(resultText(result), want, "natural analyze_target should list the device as %q", want)
}
