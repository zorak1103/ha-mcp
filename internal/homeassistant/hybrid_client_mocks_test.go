package homeassistant

import (
	"context"
	"encoding/json"
	"time"
)

// =============================================================================
// Mock implementations for comprehensive HybridClient testing
// =============================================================================

// mockWSOperations implements WSOperations for testing.
type mockWSOperations struct {
	getStatesFunc                 func(ctx context.Context) ([]Entity, error)
	getStateFunc                  func(ctx context.Context, entityID string) (*Entity, error)
	setStateFunc                  func(ctx context.Context, entityID string, state StateUpdate) (*Entity, error)
	getHistoryFunc                func(ctx context.Context, entityIDs []string, start, end time.Time, opts HistoryOptions) (map[string][]HistoryEntry, error)
	callServiceFunc               func(ctx context.Context, domain, service string, data map[string]any) ([]Entity, error)
	callServiceWithResponseFunc   func(ctx context.Context, domain, service string, data map[string]any) (map[string]any, error)
	listAutomationsFunc           func(ctx context.Context) ([]Automation, error)
	getAutomationFunc             func(ctx context.Context, automationID string) (*Automation, error)
	createAutomationFunc          func(ctx context.Context, config AutomationConfig) error
	updateAutomationFunc          func(ctx context.Context, automationID string, config AutomationConfig) error
	toggleAutomationFunc          func(ctx context.Context, entityID string, enabled bool) error
	listHelpersFunc               func(ctx context.Context) ([]Entity, error)
	createHelperFunc              func(ctx context.Context, config HelperConfig) error
	updateHelperFunc              func(ctx context.Context, helperID string, config HelperConfig) error
	deleteHelperFunc              func(ctx context.Context, helperID string) error
	setHelperValueFunc            func(ctx context.Context, entityID string, value any) error
	listScriptsFunc               func(ctx context.Context) ([]Entity, error)
	getScriptFunc                 func(ctx context.Context, scriptID string) (*Script, error)
	getScriptConfigFunc           func(ctx context.Context, entityID string) (*ScriptConfig, error)
	createScriptFunc              func(ctx context.Context, scriptID string, config ScriptConfig) error
	updateScriptFunc              func(ctx context.Context, scriptID string, config ScriptConfig) error
	listScenesFunc                func(ctx context.Context) ([]Entity, error)
	createSceneFunc               func(ctx context.Context, sceneID string, config SceneConfig) error
	updateSceneFunc               func(ctx context.Context, sceneID string, config SceneConfig) error
	getEntityRegistryFunc         func(ctx context.Context) ([]EntityRegistryEntry, error)
	getEntityRegistryEntryFunc    func(ctx context.Context, entityID string) (*EntityRegistryEntry, error)
	updateEntityRegistryEntryFunc func(ctx context.Context, entityID string, config EntityRegistryUpdateConfig) (*EntityRegistryEntry, error)
	getDeviceRegistryFunc         func(ctx context.Context) ([]DeviceRegistryEntry, error)
	getAreaRegistryFunc           func(ctx context.Context) ([]AreaRegistryEntry, error)
	createAreaFunc                func(ctx context.Context, config AreaConfig) (*AreaRegistryEntry, error)
	updateAreaFunc                func(ctx context.Context, areaID string, config AreaConfig) (*AreaRegistryEntry, error)
	deleteAreaFunc                func(ctx context.Context, areaID string) error
	getLabelRegistryFunc          func(ctx context.Context) ([]LabelRegistryEntry, error)
	createLabelFunc               func(ctx context.Context, config LabelConfig) (*LabelRegistryEntry, error)
	updateLabelFunc               func(ctx context.Context, labelID string, config LabelConfig) (*LabelRegistryEntry, error)
	deleteLabelFunc               func(ctx context.Context, labelID string) error
	getFloorRegistryFunc          func(ctx context.Context) ([]FloorRegistryEntry, error)
	createFloorFunc               func(ctx context.Context, config FloorConfig) (*FloorRegistryEntry, error)
	updateFloorFunc               func(ctx context.Context, floorID string, config FloorConfig) (*FloorRegistryEntry, error)
	deleteFloorFunc               func(ctx context.Context, floorID string) error
	getZonesFunc                  func(ctx context.Context) ([]ZoneRegistryEntry, error)
	createZoneFunc                func(ctx context.Context, config ZoneConfig) (*ZoneRegistryEntry, error)
	updateZoneFunc                func(ctx context.Context, zoneID string, config ZoneConfig) (*ZoneRegistryEntry, error)
	deleteZoneFunc                func(ctx context.Context, zoneID string) error
	getPersonsFunc                func(ctx context.Context) ([]PersonRegistryEntry, error)
	createPersonFunc              func(ctx context.Context, config PersonConfig) (*PersonRegistryEntry, error)
	updatePersonFunc              func(ctx context.Context, personID string, config PersonConfig) (*PersonRegistryEntry, error)
	deletePersonFunc              func(ctx context.Context, personID string) error
	getTagsFunc                   func(ctx context.Context) ([]TagRegistryEntry, error)
	createTagFunc                 func(ctx context.Context, config TagConfig) (*TagRegistryEntry, error)
	updateTagFunc                 func(ctx context.Context, tagID string, config TagConfig) (*TagRegistryEntry, error)
	deleteTagFunc                 func(ctx context.Context, tagID string) error
	signPathFunc                  func(ctx context.Context, path string, expires int) (string, error)
	getCameraStreamFunc           func(ctx context.Context, entityID string) (*StreamInfo, error)
	browseMediaFunc               func(ctx context.Context, mediaContentID string) (*MediaBrowseResult, error)
	getLovelaceConfigFunc         func(ctx context.Context, urlPath string) (map[string]any, error)
	saveLovelaceConfigFunc        func(ctx context.Context, urlPath string, config map[string]any) error
	listDashboardsFunc            func(ctx context.Context) ([]DashboardEntry, error)
	createDashboardFunc           func(ctx context.Context, config DashboardConfig) (*DashboardEntry, error)
	updateDashboardFunc           func(ctx context.Context, dashboardID string, config DashboardConfig) (*DashboardEntry, error)
	deleteDashboardFunc           func(ctx context.Context, dashboardID string) error
	getStatisticsFunc             func(ctx context.Context, statIDs []string, period string, start, end time.Time) ([]StatisticsResult, error)
	getTriggersForTargetFunc      func(ctx context.Context, target Target, expandGroup *bool) ([]string, error)
	getConditionsForTargetFunc    func(ctx context.Context, target Target, expandGroup *bool) ([]string, error)
	getServicesForTargetFunc      func(ctx context.Context, target Target, expandGroup *bool) ([]string, error)
	extractFromTargetFunc         func(ctx context.Context, target Target, expandGroup *bool) (*ExtractFromTargetResult, error)
	getHelperConfigFunc           func(ctx context.Context, platform, entityID string) (map[string]any, error)
	getConfigEntriesFunc          func(ctx context.Context, domain string) ([]ConfigEntryFull, error)
	getConfigEntryFunc            func(ctx context.Context, entryID string) (*ConfigEntryFull, error)
	sendHACSCommandFunc           func(ctx context.Context, command string, data map[string]any) (any, error)
	getSystemLogFunc              func(ctx context.Context) ([]SystemLogEntry, error)
	clearSystemLogFunc            func(ctx context.Context) error
}

func (m *mockWSOperations) GetStates(ctx context.Context) ([]Entity, error) {
	if m.getStatesFunc != nil {
		return m.getStatesFunc(ctx)
	}
	return nil, nil
}

func (m *mockWSOperations) GetState(ctx context.Context, entityID string) (*Entity, error) {
	if m.getStateFunc != nil {
		return m.getStateFunc(ctx, entityID)
	}
	return nil, nil
}

func (m *mockWSOperations) SetState(ctx context.Context, entityID string, state StateUpdate) (*Entity, error) {
	if m.setStateFunc != nil {
		return m.setStateFunc(ctx, entityID, state)
	}
	return nil, nil
}

func (m *mockWSOperations) GetHistory(ctx context.Context, entityIDs []string, start, end time.Time, opts HistoryOptions) (map[string][]HistoryEntry, error) {
	if m.getHistoryFunc != nil {
		return m.getHistoryFunc(ctx, entityIDs, start, end, opts)
	}
	return nil, nil
}

func (m *mockWSOperations) CallService(ctx context.Context, domain, service string, data map[string]any) ([]Entity, error) {
	if m.callServiceFunc != nil {
		return m.callServiceFunc(ctx, domain, service, data)
	}
	return nil, nil
}

func (m *mockWSOperations) CallServiceWithResponse(ctx context.Context, domain, service string, data map[string]any) (map[string]any, error) {
	if m.callServiceWithResponseFunc != nil {
		return m.callServiceWithResponseFunc(ctx, domain, service, data)
	}
	return nil, nil
}

func (m *mockWSOperations) ListStatisticIDs(context.Context, string) ([]StatisticMeta, error) {
	return nil, nil
}

func (m *mockWSOperations) ValidateStatistics(context.Context) (map[string][]StatisticValidationIssue, error) {
	return nil, nil
}

func (m *mockWSOperations) ClearStatistics(context.Context, []string) error {
	return nil
}

func (m *mockWSOperations) ListAutomations(ctx context.Context) ([]Automation, error) {
	if m.listAutomationsFunc != nil {
		return m.listAutomationsFunc(ctx)
	}
	return nil, nil
}

func (m *mockWSOperations) GetAutomation(ctx context.Context, automationID string) (*Automation, error) {
	if m.getAutomationFunc != nil {
		return m.getAutomationFunc(ctx, automationID)
	}
	return nil, nil
}

func (m *mockWSOperations) CreateAutomation(ctx context.Context, config AutomationConfig) error {
	if m.createAutomationFunc != nil {
		return m.createAutomationFunc(ctx, config)
	}
	return nil
}

func (m *mockWSOperations) UpdateAutomation(ctx context.Context, automationID string, config AutomationConfig) error {
	if m.updateAutomationFunc != nil {
		return m.updateAutomationFunc(ctx, automationID, config)
	}
	return nil
}

func (m *mockWSOperations) ToggleAutomation(ctx context.Context, entityID string, enabled bool) error {
	if m.toggleAutomationFunc != nil {
		return m.toggleAutomationFunc(ctx, entityID, enabled)
	}
	return nil
}

func (m *mockWSOperations) ListHelpers(ctx context.Context) ([]Entity, error) {
	if m.listHelpersFunc != nil {
		return m.listHelpersFunc(ctx)
	}
	return nil, nil
}

func (m *mockWSOperations) CreateHelper(ctx context.Context, config HelperConfig) error {
	if m.createHelperFunc != nil {
		return m.createHelperFunc(ctx, config)
	}
	return nil
}

func (m *mockWSOperations) UpdateHelper(ctx context.Context, helperID string, config HelperConfig) error {
	if m.updateHelperFunc != nil {
		return m.updateHelperFunc(ctx, helperID, config)
	}
	return nil
}

func (m *mockWSOperations) DeleteHelper(ctx context.Context, helperID string) error {
	if m.deleteHelperFunc != nil {
		return m.deleteHelperFunc(ctx, helperID)
	}
	return nil
}

func (m *mockWSOperations) SetHelperValue(ctx context.Context, entityID string, value any) error {
	if m.setHelperValueFunc != nil {
		return m.setHelperValueFunc(ctx, entityID, value)
	}
	return nil
}

func (m *mockWSOperations) ListScripts(ctx context.Context) ([]Entity, error) {
	if m.listScriptsFunc != nil {
		return m.listScriptsFunc(ctx)
	}
	return nil, nil
}

func (m *mockWSOperations) GetScript(ctx context.Context, scriptID string) (*Script, error) {
	if m.getScriptFunc != nil {
		return m.getScriptFunc(ctx, scriptID)
	}
	return nil, nil
}

func (m *mockWSOperations) GetScriptConfig(ctx context.Context, entityID string) (*ScriptConfig, error) {
	if m.getScriptConfigFunc != nil {
		return m.getScriptConfigFunc(ctx, entityID)
	}
	return nil, nil
}

func (m *mockWSOperations) CreateScript(ctx context.Context, scriptID string, config ScriptConfig) error {
	if m.createScriptFunc != nil {
		return m.createScriptFunc(ctx, scriptID, config)
	}
	return nil
}

func (m *mockWSOperations) UpdateScript(ctx context.Context, scriptID string, config ScriptConfig) error {
	if m.updateScriptFunc != nil {
		return m.updateScriptFunc(ctx, scriptID, config)
	}
	return nil
}

func (m *mockWSOperations) ListScenes(ctx context.Context) ([]Entity, error) {
	if m.listScenesFunc != nil {
		return m.listScenesFunc(ctx)
	}
	return nil, nil
}

func (m *mockWSOperations) CreateScene(ctx context.Context, sceneID string, config SceneConfig) error {
	if m.createSceneFunc != nil {
		return m.createSceneFunc(ctx, sceneID, config)
	}
	return nil
}

func (m *mockWSOperations) UpdateScene(ctx context.Context, sceneID string, config SceneConfig) error {
	if m.updateSceneFunc != nil {
		return m.updateSceneFunc(ctx, sceneID, config)
	}
	return nil
}

func (m *mockWSOperations) GetEntityRegistry(ctx context.Context) ([]EntityRegistryEntry, error) {
	if m.getEntityRegistryFunc != nil {
		return m.getEntityRegistryFunc(ctx)
	}
	return nil, nil
}

func (m *mockWSOperations) GetEntityRegistryEntry(ctx context.Context, entityID string) (*EntityRegistryEntry, error) {
	if m.getEntityRegistryEntryFunc != nil {
		return m.getEntityRegistryEntryFunc(ctx, entityID)
	}
	return nil, nil
}

func (m *mockWSOperations) GetDeviceRegistry(ctx context.Context) ([]DeviceRegistryEntry, error) {
	if m.getDeviceRegistryFunc != nil {
		return m.getDeviceRegistryFunc(ctx)
	}
	return nil, nil
}

func (m *mockWSOperations) GetAreaRegistry(ctx context.Context) ([]AreaRegistryEntry, error) {
	if m.getAreaRegistryFunc != nil {
		return m.getAreaRegistryFunc(ctx)
	}
	return nil, nil
}

func (m *mockWSOperations) CreateArea(ctx context.Context, config AreaConfig) (*AreaRegistryEntry, error) {
	if m.createAreaFunc != nil {
		return m.createAreaFunc(ctx, config)
	}
	return nil, nil
}

func (m *mockWSOperations) UpdateArea(ctx context.Context, areaID string, config AreaConfig) (*AreaRegistryEntry, error) {
	if m.updateAreaFunc != nil {
		return m.updateAreaFunc(ctx, areaID, config)
	}
	return nil, nil
}

func (m *mockWSOperations) DeleteArea(ctx context.Context, areaID string) error {
	if m.deleteAreaFunc != nil {
		return m.deleteAreaFunc(ctx, areaID)
	}
	return nil
}

func (m *mockWSOperations) GetLabelRegistry(ctx context.Context) ([]LabelRegistryEntry, error) {
	if m.getLabelRegistryFunc != nil {
		return m.getLabelRegistryFunc(ctx)
	}
	return nil, nil
}

func (m *mockWSOperations) CreateLabel(ctx context.Context, config LabelConfig) (*LabelRegistryEntry, error) {
	if m.createLabelFunc != nil {
		return m.createLabelFunc(ctx, config)
	}
	return nil, nil
}

func (m *mockWSOperations) UpdateLabel(ctx context.Context, labelID string, config LabelConfig) (*LabelRegistryEntry, error) {
	if m.updateLabelFunc != nil {
		return m.updateLabelFunc(ctx, labelID, config)
	}
	return nil, nil
}

func (m *mockWSOperations) DeleteLabel(ctx context.Context, labelID string) error {
	if m.deleteLabelFunc != nil {
		return m.deleteLabelFunc(ctx, labelID)
	}
	return nil
}

func (m *mockWSOperations) GetFloorRegistry(ctx context.Context) ([]FloorRegistryEntry, error) {
	if m.getFloorRegistryFunc != nil {
		return m.getFloorRegistryFunc(ctx)
	}
	return nil, nil
}

func (m *mockWSOperations) CreateFloor(ctx context.Context, config FloorConfig) (*FloorRegistryEntry, error) {
	if m.createFloorFunc != nil {
		return m.createFloorFunc(ctx, config)
	}
	return nil, nil
}

func (m *mockWSOperations) UpdateFloor(ctx context.Context, floorID string, config FloorConfig) (*FloorRegistryEntry, error) {
	if m.updateFloorFunc != nil {
		return m.updateFloorFunc(ctx, floorID, config)
	}
	return nil, nil
}

func (m *mockWSOperations) DeleteFloor(ctx context.Context, floorID string) error {
	if m.deleteFloorFunc != nil {
		return m.deleteFloorFunc(ctx, floorID)
	}
	return nil
}

func (m *mockWSOperations) GetZones(ctx context.Context) ([]ZoneRegistryEntry, error) {
	if m.getZonesFunc != nil {
		return m.getZonesFunc(ctx)
	}
	return nil, nil
}

func (m *mockWSOperations) CreateZone(ctx context.Context, config ZoneConfig) (*ZoneRegistryEntry, error) {
	if m.createZoneFunc != nil {
		return m.createZoneFunc(ctx, config)
	}
	return nil, nil
}

func (m *mockWSOperations) UpdateZone(ctx context.Context, zoneID string, config ZoneConfig) (*ZoneRegistryEntry, error) {
	if m.updateZoneFunc != nil {
		return m.updateZoneFunc(ctx, zoneID, config)
	}
	return nil, nil
}

func (m *mockWSOperations) DeleteZone(ctx context.Context, zoneID string) error {
	if m.deleteZoneFunc != nil {
		return m.deleteZoneFunc(ctx, zoneID)
	}
	return nil
}

func (m *mockWSOperations) GetPersons(ctx context.Context) ([]PersonRegistryEntry, error) {
	if m.getPersonsFunc != nil {
		return m.getPersonsFunc(ctx)
	}
	return nil, nil
}

func (m *mockWSOperations) CreatePerson(ctx context.Context, config PersonConfig) (*PersonRegistryEntry, error) {
	if m.createPersonFunc != nil {
		return m.createPersonFunc(ctx, config)
	}
	return &PersonRegistryEntry{ID: "person_123"}, nil
}

func (m *mockWSOperations) UpdatePerson(ctx context.Context, personID string, config PersonConfig) (*PersonRegistryEntry, error) {
	if m.updatePersonFunc != nil {
		return m.updatePersonFunc(ctx, personID, config)
	}
	return nil, nil
}

func (m *mockWSOperations) DeletePerson(ctx context.Context, personID string) error {
	if m.deletePersonFunc != nil {
		return m.deletePersonFunc(ctx, personID)
	}
	return nil
}

func (m *mockWSOperations) GetTags(ctx context.Context) ([]TagRegistryEntry, error) {
	if m.getTagsFunc != nil {
		return m.getTagsFunc(ctx)
	}
	return nil, nil
}

func (m *mockWSOperations) CreateTag(ctx context.Context, config TagConfig) (*TagRegistryEntry, error) {
	if m.createTagFunc != nil {
		return m.createTagFunc(ctx, config)
	}
	return &TagRegistryEntry{TagID: "tag_123"}, nil
}

func (m *mockWSOperations) UpdateTag(ctx context.Context, tagID string, config TagConfig) (*TagRegistryEntry, error) {
	if m.updateTagFunc != nil {
		return m.updateTagFunc(ctx, tagID, config)
	}
	return nil, nil
}

func (m *mockWSOperations) DeleteTag(ctx context.Context, tagID string) error {
	if m.deleteTagFunc != nil {
		return m.deleteTagFunc(ctx, tagID)
	}
	return nil
}

func (m *mockWSOperations) RemoveEntityRegistryEntry(_ context.Context, _ string) error {
	return nil
}

func (m *mockWSOperations) UpdateEntityRegistryEntry(ctx context.Context, entityID string, config EntityRegistryUpdateConfig) (*EntityRegistryEntry, error) {
	if m.updateEntityRegistryEntryFunc != nil {
		return m.updateEntityRegistryEntryFunc(ctx, entityID, config)
	}
	return nil, nil
}

func (m *mockWSOperations) RemoveDeviceConfigEntry(_ context.Context, _, _ string) error {
	return nil
}

func (m *mockWSOperations) UpdateDeviceRegistryEntry(_ context.Context, _ string, _ DeviceRegistryUpdateConfig) (*DeviceRegistryEntry, error) {
	return nil, nil
}

func (m *mockWSOperations) SignPath(ctx context.Context, path string, expires int) (string, error) {
	if m.signPathFunc != nil {
		return m.signPathFunc(ctx, path, expires)
	}
	return "", nil
}

func (m *mockWSOperations) GetCameraStream(ctx context.Context, entityID string) (*StreamInfo, error) {
	if m.getCameraStreamFunc != nil {
		return m.getCameraStreamFunc(ctx, entityID)
	}
	return nil, nil
}

func (m *mockWSOperations) BrowseMedia(ctx context.Context, mediaContentID string) (*MediaBrowseResult, error) {
	if m.browseMediaFunc != nil {
		return m.browseMediaFunc(ctx, mediaContentID)
	}
	return nil, nil
}

func (m *mockWSOperations) GetLovelaceConfig(ctx context.Context, urlPath string) (map[string]any, error) {
	if m.getLovelaceConfigFunc != nil {
		return m.getLovelaceConfigFunc(ctx, urlPath)
	}
	return nil, nil
}

func (m *mockWSOperations) SaveLovelaceConfig(ctx context.Context, urlPath string, config map[string]any) error {
	if m.saveLovelaceConfigFunc != nil {
		return m.saveLovelaceConfigFunc(ctx, urlPath, config)
	}
	return nil
}

func (m *mockWSOperations) ListDashboards(ctx context.Context) ([]DashboardEntry, error) {
	if m.listDashboardsFunc != nil {
		return m.listDashboardsFunc(ctx)
	}
	return nil, nil
}

func (m *mockWSOperations) CreateDashboard(ctx context.Context, config DashboardConfig) (*DashboardEntry, error) {
	if m.createDashboardFunc != nil {
		return m.createDashboardFunc(ctx, config)
	}
	return nil, nil
}

func (m *mockWSOperations) UpdateDashboard(ctx context.Context, dashboardID string, config DashboardConfig) (*DashboardEntry, error) {
	if m.updateDashboardFunc != nil {
		return m.updateDashboardFunc(ctx, dashboardID, config)
	}
	return nil, nil
}

func (m *mockWSOperations) DeleteDashboard(ctx context.Context, dashboardID string) error {
	if m.deleteDashboardFunc != nil {
		return m.deleteDashboardFunc(ctx, dashboardID)
	}
	return nil
}

func (m *mockWSOperations) GetStatistics(ctx context.Context, statIDs []string, period string, start, end time.Time) ([]StatisticsResult, error) {
	if m.getStatisticsFunc != nil {
		return m.getStatisticsFunc(ctx, statIDs, period, start, end)
	}
	return nil, nil
}

func (m *mockWSOperations) GetTriggersForTarget(ctx context.Context, target Target, expandGroup *bool) ([]string, error) {
	if m.getTriggersForTargetFunc != nil {
		return m.getTriggersForTargetFunc(ctx, target, expandGroup)
	}
	return nil, nil
}

func (m *mockWSOperations) GetConditionsForTarget(ctx context.Context, target Target, expandGroup *bool) ([]string, error) {
	if m.getConditionsForTargetFunc != nil {
		return m.getConditionsForTargetFunc(ctx, target, expandGroup)
	}
	return nil, nil
}

func (m *mockWSOperations) GetServicesForTarget(ctx context.Context, target Target, expandGroup *bool) ([]string, error) {
	if m.getServicesForTargetFunc != nil {
		return m.getServicesForTargetFunc(ctx, target, expandGroup)
	}
	return nil, nil
}

func (m *mockWSOperations) ExtractFromTarget(ctx context.Context, target Target, expandGroup *bool) (*ExtractFromTargetResult, error) {
	if m.extractFromTargetFunc != nil {
		return m.extractFromTargetFunc(ctx, target, expandGroup)
	}
	return nil, nil
}

func (m *mockWSOperations) GetHelperConfig(ctx context.Context, platform, entityID string) (map[string]any, error) {
	if m.getHelperConfigFunc != nil {
		return m.getHelperConfigFunc(ctx, platform, entityID)
	}
	return nil, nil
}

func (m *mockWSOperations) GetConfigEntries(ctx context.Context, domain string) ([]ConfigEntryFull, error) {
	if m.getConfigEntriesFunc != nil {
		return m.getConfigEntriesFunc(ctx, domain)
	}
	return nil, nil
}

func (m *mockWSOperations) GetConfigEntry(ctx context.Context, entryID string) (*ConfigEntryFull, error) {
	if m.getConfigEntryFunc != nil {
		return m.getConfigEntryFunc(ctx, entryID)
	}
	return nil, nil
}

func (m *mockWSOperations) SendHACSCommand(ctx context.Context, command string, data map[string]any) (any, error) {
	if m.sendHACSCommandFunc != nil {
		return m.sendHACSCommandFunc(ctx, command, data)
	}
	return nil, nil
}

func (m *mockWSOperations) GetSystemLog(ctx context.Context) ([]SystemLogEntry, error) {
	if m.getSystemLogFunc != nil {
		return m.getSystemLogFunc(ctx)
	}
	return nil, nil
}

func (m *mockWSOperations) ClearSystemLog(ctx context.Context) error {
	if m.clearSystemLogFunc != nil {
		return m.clearSystemLogFunc(ctx)
	}
	return nil
}

func (m *mockWSOperations) ListRepairIssues(context.Context) ([]RepairIssue, error) { return nil, nil }
func (m *mockWSOperations) GetTranslations(context.Context, string, string, []string) (map[string]string, error) {
	return nil, nil
}

// mockRESTOperations implements RESTOperations for testing.
type mockRESTOperations struct {
	createAutomationFunc                 func(ctx context.Context, config AutomationConfig) error
	updateAutomationFunc                 func(ctx context.Context, automationID string, config AutomationConfig) error
	deleteAutomationFunc                 func(ctx context.Context, automationID string) error
	createScriptFunc                     func(ctx context.Context, scriptID string, config ScriptConfig) error
	updateScriptFunc                     func(ctx context.Context, scriptID string, config ScriptConfig) error
	deleteScriptFunc                     func(ctx context.Context, scriptID string) error
	getSceneFunc                         func(ctx context.Context, sceneID string) (*Scene, error)
	createSceneFunc                      func(ctx context.Context, sceneID string, config SceneConfig) error
	updateSceneFunc                      func(ctx context.Context, sceneID string, config SceneConfig) error
	deleteSceneFunc                      func(ctx context.Context, sceneID string) error
	initConfigEntryFlowFunc              func(ctx context.Context, handler string) (*ConfigEntryFlowResult, error)
	submitConfigEntryFlowStepFunc        func(ctx context.Context, flowID string, data map[string]any) (*ConfigEntryFlowResult, error)
	deleteConfigEntryFunc                func(ctx context.Context, entryID string) (bool, error)
	getServicesFunc                      func(ctx context.Context) ([]Service, error)
	getConfigFunc                        func(ctx context.Context) (*Config, error)
	renderTemplateFunc                   func(ctx context.Context, template string) (string, error)
	getLogbookFunc                       func(ctx context.Context, startTime, endTime string, entityIDs []string) ([]LogbookEntry, error)
	checkConfigFunc                      func(ctx context.Context) (*ConfigCheckResult, error)
	initConfigEntryOptionsFlowFunc       func(ctx context.Context, entryID string) (*OptionsFlowResult, error)
	submitConfigEntryOptionsFlowStepFunc func(ctx context.Context, flowID string, data map[string]any) (*OptionsFlowResult, error)
	abortConfigEntryOptionsFlowFunc      func(ctx context.Context, flowID string) error
	abortConfigEntryFlowFunc             func(ctx context.Context, flowID string) error
	getCalendarsFunc                     func(ctx context.Context) ([]CalendarEntry, error)
	getCalendarEventsFunc                func(ctx context.Context, entityID, start, end string) ([]CalendarEvent, error)
	getCameraSnapshotFunc                func(ctx context.Context, entityID string) ([]byte, string, error)
	getConfigFileEntryFunc               func(ctx context.Context, domain, configID string) (json.RawMessage, bool, error)
}

func (m *mockRESTOperations) CreateAutomation(ctx context.Context, config AutomationConfig) error {
	if m.createAutomationFunc != nil {
		return m.createAutomationFunc(ctx, config)
	}
	return nil
}

func (m *mockRESTOperations) UpdateAutomation(ctx context.Context, automationID string, config AutomationConfig) error {
	if m.updateAutomationFunc != nil {
		return m.updateAutomationFunc(ctx, automationID, config)
	}
	return nil
}

func (m *mockRESTOperations) DeleteAutomation(ctx context.Context, automationID string) error {
	if m.deleteAutomationFunc != nil {
		return m.deleteAutomationFunc(ctx, automationID)
	}
	return nil
}

func (m *mockRESTOperations) CreateScript(ctx context.Context, scriptID string, config ScriptConfig) error {
	if m.createScriptFunc != nil {
		return m.createScriptFunc(ctx, scriptID, config)
	}
	return nil
}

func (m *mockRESTOperations) UpdateScript(ctx context.Context, scriptID string, config ScriptConfig) error {
	if m.updateScriptFunc != nil {
		return m.updateScriptFunc(ctx, scriptID, config)
	}
	return nil
}

func (m *mockRESTOperations) DeleteScript(ctx context.Context, scriptID string) error {
	if m.deleteScriptFunc != nil {
		return m.deleteScriptFunc(ctx, scriptID)
	}
	return nil
}

func (m *mockRESTOperations) GetScene(ctx context.Context, sceneID string) (*Scene, error) {
	if m.getSceneFunc != nil {
		return m.getSceneFunc(ctx, sceneID)
	}
	return nil, nil
}

func (m *mockRESTOperations) GetConfigFileEntry(ctx context.Context, domain, configID string) (json.RawMessage, bool, error) {
	if m.getConfigFileEntryFunc != nil {
		return m.getConfigFileEntryFunc(ctx, domain, configID)
	}
	return json.RawMessage("{}"), true, nil
}

func (m *mockRESTOperations) CreateScene(ctx context.Context, sceneID string, config SceneConfig) error {
	if m.createSceneFunc != nil {
		return m.createSceneFunc(ctx, sceneID, config)
	}
	return nil
}

func (m *mockRESTOperations) UpdateScene(ctx context.Context, sceneID string, config SceneConfig) error {
	if m.updateSceneFunc != nil {
		return m.updateSceneFunc(ctx, sceneID, config)
	}
	return nil
}

func (m *mockRESTOperations) DeleteScene(ctx context.Context, sceneID string) error {
	if m.deleteSceneFunc != nil {
		return m.deleteSceneFunc(ctx, sceneID)
	}
	return nil
}

func (m *mockRESTOperations) InitConfigEntryFlow(ctx context.Context, handler string) (*ConfigEntryFlowResult, error) {
	if m.initConfigEntryFlowFunc != nil {
		return m.initConfigEntryFlowFunc(ctx, handler)
	}
	return nil, nil
}

func (m *mockRESTOperations) SubmitConfigEntryFlowStep(ctx context.Context, flowID string, data map[string]any) (*ConfigEntryFlowResult, error) {
	if m.submitConfigEntryFlowStepFunc != nil {
		return m.submitConfigEntryFlowStepFunc(ctx, flowID, data)
	}
	return nil, nil
}

func (m *mockRESTOperations) DeleteConfigEntry(ctx context.Context, entryID string) (bool, error) {
	if m.deleteConfigEntryFunc != nil {
		return m.deleteConfigEntryFunc(ctx, entryID)
	}
	return false, nil
}

func (m *mockRESTOperations) InitConfigEntryOptionsFlow(ctx context.Context, entryID string) (*OptionsFlowResult, error) {
	if m.initConfigEntryOptionsFlowFunc != nil {
		return m.initConfigEntryOptionsFlowFunc(ctx, entryID)
	}
	return nil, nil
}

func (m *mockRESTOperations) SubmitConfigEntryOptionsFlowStep(ctx context.Context, flowID string, data map[string]any) (*OptionsFlowResult, error) {
	if m.submitConfigEntryOptionsFlowStepFunc != nil {
		return m.submitConfigEntryOptionsFlowStepFunc(ctx, flowID, data)
	}
	return nil, nil
}

func (m *mockRESTOperations) AbortConfigEntryFlow(ctx context.Context, flowID string) error {
	if m.abortConfigEntryFlowFunc != nil {
		return m.abortConfigEntryFlowFunc(ctx, flowID)
	}
	return nil
}

func (m *mockRESTOperations) AbortConfigEntryOptionsFlow(ctx context.Context, flowID string) error {
	if m.abortConfigEntryOptionsFlowFunc != nil {
		return m.abortConfigEntryOptionsFlowFunc(ctx, flowID)
	}
	return nil
}

func (m *mockRESTOperations) GetServices(ctx context.Context) ([]Service, error) {
	if m.getServicesFunc != nil {
		return m.getServicesFunc(ctx)
	}
	return nil, nil
}

func (m *mockRESTOperations) GetConfig(ctx context.Context) (*Config, error) {
	if m.getConfigFunc != nil {
		return m.getConfigFunc(ctx)
	}
	return nil, nil
}

func (m *mockRESTOperations) RenderTemplate(ctx context.Context, template string) (string, error) {
	if m.renderTemplateFunc != nil {
		return m.renderTemplateFunc(ctx, template)
	}
	return "", nil
}

func (m *mockRESTOperations) GetLogbook(ctx context.Context, startTime, endTime string, entityIDs []string) ([]LogbookEntry, error) {
	if m.getLogbookFunc != nil {
		return m.getLogbookFunc(ctx, startTime, endTime, entityIDs)
	}
	return nil, nil
}

func (m *mockRESTOperations) CheckConfig(ctx context.Context) (*ConfigCheckResult, error) {
	if m.checkConfigFunc != nil {
		return m.checkConfigFunc(ctx)
	}
	return nil, nil
}

func (m *mockRESTOperations) GetCalendars(ctx context.Context) ([]CalendarEntry, error) {
	if m.getCalendarsFunc != nil {
		return m.getCalendarsFunc(ctx)
	}
	return nil, nil
}

func (m *mockRESTOperations) GetCalendarEvents(ctx context.Context, entityID, start, end string) ([]CalendarEvent, error) {
	if m.getCalendarEventsFunc != nil {
		return m.getCalendarEventsFunc(ctx, entityID, start, end)
	}
	return nil, nil
}

func (m *mockRESTOperations) GetCameraSnapshot(ctx context.Context, entityID string) ([]byte, string, error) {
	if m.getCameraSnapshotFunc != nil {
		return m.getCameraSnapshotFunc(ctx, entityID)
	}
	return nil, "", nil
}

// Ensure mocks implement interfaces
var (
	_ WSOperations   = (*mockWSOperations)(nil)
	_ RESTOperations = (*mockRESTOperations)(nil)
)
