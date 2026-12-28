package homeassistant

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// =============================================================================
// Comprehensive HybridClient tests using mocks
// =============================================================================

func TestHybridClient_WSOperations_GetStates(t *testing.T) {
	t.Parallel()

	expectedEntities := []Entity{
		{EntityID: "light.living_room", State: "on"},
		{EntityID: "sensor.temperature", State: "22.5"},
	}

	mockWS := &mockWSOperations{
		getStatesFunc: func(_ context.Context) ([]Entity, error) {
			return expectedEntities, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})
	entities, err := client.GetStates(context.Background())

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(entities) != 2 {
		t.Errorf("got %d entities, want 2", len(entities))
	}
}

func TestHybridClient_WSOperations_GetState(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{
		getStateFunc: func(_ context.Context, entityID string) (*Entity, error) {
			if entityID == "light.test" {
				return &Entity{EntityID: "light.test", State: "on"}, nil
			}
			return nil, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})
	entity, err := client.GetState(context.Background(), "light.test")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if entity.State != "on" {
		t.Errorf("got state %q, want on", entity.State)
	}
}

func TestHybridClient_WSOperations_CallService(t *testing.T) {
	t.Parallel()

	called := false
	mockWS := &mockWSOperations{
		callServiceFunc: func(_ context.Context, domain, service string, _ map[string]any) ([]Entity, error) {
			called = true
			if domain != "light" || service != "turn_on" {
				t.Errorf("domain/service mismatch: %s.%s", domain, service)
			}
			return []Entity{}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})
	_, err := client.CallService(context.Background(), "light", "turn_on", nil)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !called {
		t.Error("CallService was not called")
	}
}

func TestHybridClient_WSOperations_ListAutomations(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{
		listAutomationsFunc: func(_ context.Context) ([]Automation, error) {
			return []Automation{
				{EntityID: "automation.test1"},
				{EntityID: "automation.test2"},
			}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})
	automations, err := client.ListAutomations(context.Background())

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(automations) != 2 {
		t.Errorf("got %d automations, want 2", len(automations))
	}
}

func TestHybridClient_WSOperations_GetAutomation(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{
		getAutomationFunc: func(_ context.Context, automationID string) (*Automation, error) {
			return &Automation{EntityID: "automation." + automationID}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})
	automation, err := client.GetAutomation(context.Background(), "test")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if automation.EntityID != "automation.test" {
		t.Errorf("got entity ID %q, want automation.test", automation.EntityID)
	}
}

func TestHybridClient_RESTOperations_CreateAutomation(t *testing.T) {
	t.Parallel()

	called := false
	mockREST := &mockRESTOperations{
		createAutomationFunc: func(_ context.Context, config AutomationConfig) error {
			called = true
			if config.Alias != "Test Automation" {
				t.Errorf("got alias %q, want Test Automation", config.Alias)
			}
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(&mockWSOperations{}, mockREST)
	err := client.CreateAutomation(context.Background(), AutomationConfig{Alias: "Test Automation"})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !called {
		t.Error("REST CreateAutomation was not called")
	}
}

func TestHybridClient_RESTOperations_UpdateAutomation(t *testing.T) {
	t.Parallel()

	called := false
	mockREST := &mockRESTOperations{
		updateAutomationFunc: func(_ context.Context, automationID string, _ AutomationConfig) error {
			called = true
			if automationID != "test_automation" {
				t.Errorf("got automation ID %q, want test_automation", automationID)
			}
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(&mockWSOperations{}, mockREST)
	err := client.UpdateAutomation(context.Background(), "test_automation", AutomationConfig{})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !called {
		t.Error("REST UpdateAutomation was not called")
	}
}

func TestHybridClient_WSOperations_ToggleAutomation(t *testing.T) {
	t.Parallel()

	called := false
	mockWS := &mockWSOperations{
		toggleAutomationFunc: func(_ context.Context, entityID string, enabled bool) error {
			called = true
			if entityID != "automation.test" || !enabled {
				t.Errorf("got entityID=%s enabled=%v, want automation.test true", entityID, enabled)
			}
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})
	err := client.ToggleAutomation(context.Background(), "automation.test", true)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !called {
		t.Error("ToggleAutomation was not called")
	}
}

func TestHybridClient_WSOperations_ListHelpers(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{
		listHelpersFunc: func(_ context.Context) ([]Entity, error) {
			return []Entity{{EntityID: "input_boolean.test"}}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})
	helpers, err := client.ListHelpers(context.Background())

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(helpers) != 1 {
		t.Errorf("got %d helpers, want 1", len(helpers))
	}
}

func TestHybridClient_WSOperations_CreateHelper(t *testing.T) {
	t.Parallel()

	called := false
	mockWS := &mockWSOperations{
		createHelperFunc: func(_ context.Context, _ HelperConfig) error {
			called = true
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})
	err := client.CreateHelper(context.Background(), HelperConfig{})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !called {
		t.Error("CreateHelper was not called")
	}
}

func TestHybridClient_WSOperations_UpdateHelper(t *testing.T) {
	t.Parallel()

	called := false
	mockWS := &mockWSOperations{
		updateHelperFunc: func(_ context.Context, helperID string, _ HelperConfig) error {
			called = true
			if helperID != "test_helper" {
				t.Errorf("got helperID %q, want test_helper", helperID)
			}
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})
	err := client.UpdateHelper(context.Background(), "test_helper", HelperConfig{})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !called {
		t.Error("UpdateHelper was not called")
	}
}

func TestHybridClient_WSOperations_DeleteHelper(t *testing.T) {
	t.Parallel()

	called := false
	mockWS := &mockWSOperations{
		deleteHelperFunc: func(_ context.Context, helperID string) error {
			called = true
			if helperID != "test_helper" {
				t.Errorf("got helperID %q, want test_helper", helperID)
			}
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})
	err := client.DeleteHelper(context.Background(), "test_helper")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !called {
		t.Error("DeleteHelper was not called")
	}
}

func TestHybridClient_WSOperations_SetHelperValue(t *testing.T) {
	t.Parallel()

	called := false
	mockWS := &mockWSOperations{
		setHelperValueFunc: func(_ context.Context, entityID string, value any) error {
			called = true
			if entityID != "input_number.test" {
				t.Errorf("got entityID %q, want input_number.test", entityID)
			}
			if value != 42 {
				t.Errorf("got value %v, want 42", value)
			}
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})
	err := client.SetHelperValue(context.Background(), "input_number.test", 42)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !called {
		t.Error("SetHelperValue was not called")
	}
}

func TestHybridClient_WSOperations_ListScripts(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{
		listScriptsFunc: func(_ context.Context) ([]Entity, error) {
			return []Entity{{EntityID: "script.test"}}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})
	scripts, err := client.ListScripts(context.Background())

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(scripts) != 1 {
		t.Errorf("got %d scripts, want 1", len(scripts))
	}
}

func TestHybridClient_WSOperations_GetScript(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{
		getScriptFunc: func(_ context.Context, scriptID string) (*Script, error) {
			return &Script{EntityID: scriptID}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})
	script, err := client.GetScript(context.Background(), "test_script")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if script.EntityID != "test_script" {
		t.Errorf("got script EntityID %q, want test_script", script.EntityID)
	}
}

func TestHybridClient_WSOperations_GetScriptConfig(t *testing.T) {
	t.Parallel()

	var gotID string
	mockWS := &mockWSOperations{
		getScriptConfigFunc: func(_ context.Context, entityID string) (*ScriptConfig, error) {
			gotID = entityID
			return &ScriptConfig{Alias: "Delegated"}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})
	cfg, err := client.GetScriptConfig(context.Background(), "script.test_script")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotID != "script.test_script" {
		t.Errorf("delegated ID %q, want script.test_script", gotID)
	}
	if cfg == nil || cfg.Alias != "Delegated" {
		t.Errorf("unexpected config: %+v", cfg)
	}
}

func TestHybridClient_RESTOperations_CreateScript(t *testing.T) {
	t.Parallel()

	called := false
	mockREST := &mockRESTOperations{
		createScriptFunc: func(_ context.Context, scriptID string, _ ScriptConfig) error {
			called = true
			if scriptID != "new_script" {
				t.Errorf("got scriptID %q, want new_script", scriptID)
			}
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(&mockWSOperations{}, mockREST)
	err := client.CreateScript(context.Background(), "new_script", ScriptConfig{})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !called {
		t.Error("REST CreateScript was not called")
	}
}

func TestHybridClient_RESTOperations_UpdateScript(t *testing.T) {
	t.Parallel()

	called := false
	mockREST := &mockRESTOperations{
		updateScriptFunc: func(_ context.Context, scriptID string, _ ScriptConfig) error {
			called = true
			if scriptID != "test_script" {
				t.Errorf("got scriptID %q, want test_script", scriptID)
			}
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(&mockWSOperations{}, mockREST)
	err := client.UpdateScript(context.Background(), "test_script", ScriptConfig{})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !called {
		t.Error("REST UpdateScript was not called")
	}
}

func TestHybridClient_WSOperations_ListScenes(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{
		listScenesFunc: func(_ context.Context) ([]Entity, error) {
			return []Entity{{EntityID: "scene.test"}}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})
	scenes, err := client.ListScenes(context.Background())

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(scenes) != 1 {
		t.Errorf("got %d scenes, want 1", len(scenes))
	}
}

func TestHybridClient_RESTOperations_CreateScene(t *testing.T) {
	t.Parallel()

	called := false
	mockREST := &mockRESTOperations{
		createSceneFunc: func(_ context.Context, sceneID string, _ SceneConfig) error {
			called = true
			if sceneID != "new_scene" {
				t.Errorf("got sceneID %q, want new_scene", sceneID)
			}
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(&mockWSOperations{}, mockREST)
	err := client.CreateScene(context.Background(), "new_scene", SceneConfig{})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !called {
		t.Error("REST CreateScene was not called")
	}
}

func TestHybridClient_RESTOperations_UpdateScene(t *testing.T) {
	t.Parallel()

	called := false
	mockREST := &mockRESTOperations{
		updateSceneFunc: func(_ context.Context, sceneID string, _ SceneConfig) error {
			called = true
			if sceneID != "test_scene" {
				t.Errorf("got sceneID %q, want test_scene", sceneID)
			}
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(&mockWSOperations{}, mockREST)
	err := client.UpdateScene(context.Background(), "test_scene", SceneConfig{})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !called {
		t.Error("REST UpdateScene was not called")
	}
}

func TestHybridClient_RESTOperations_GetScene(t *testing.T) {
	t.Parallel()

	called := false
	mockREST := &mockRESTOperations{
		getSceneFunc: func(_ context.Context, sceneID string) (*Scene, error) {
			called = true
			if sceneID != "morning_scene" {
				t.Errorf("got sceneID %q, want morning_scene", sceneID)
			}
			return &Scene{EntityID: "scene.morning_scene", Config: &SceneConfig{Name: "Morning Scene"}}, nil
		},
	}

	client := NewHybridClientWithInterfaces(&mockWSOperations{}, mockREST)
	scene, err := client.GetScene(context.Background(), "morning_scene")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !called {
		t.Error("REST GetScene was not called")
	}
	if scene == nil || scene.Config == nil || scene.Config.Name != "Morning Scene" {
		t.Errorf("unexpected scene: %+v", scene)
	}
}

func TestHybridClient_GetConfigFileEntry_DelegatesToREST(t *testing.T) {
	t.Parallel()
	var gotDomain, gotConfigID string
	mockREST := &mockRESTOperations{
		getConfigFileEntryFunc: func(_ context.Context, domain, configID string) (json.RawMessage, bool, error) {
			gotDomain, gotConfigID = domain, configID
			return json.RawMessage(`{"id":"example_toggle"}`), true, nil
		},
	}
	client := NewHybridClientWithInterfaces(&mockWSOperations{}, mockREST)

	entry, found, err := client.GetConfigFileEntry(context.Background(), "script", "example_toggle")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !found || string(entry) != `{"id":"example_toggle"}` {
		t.Errorf("expected the REST layer's entry to propagate, got entry=%q found=%v", entry, found)
	}
	if gotDomain != "script" || gotConfigID != "example_toggle" {
		t.Errorf("expected delegation with (script, example_toggle), got (%s, %s)", gotDomain, gotConfigID)
	}
}

func TestHybridClient_WSOperations_Registries(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{
		getEntityRegistryFunc: func(_ context.Context) ([]EntityRegistryEntry, error) {
			return []EntityRegistryEntry{{EntityID: "light.test"}}, nil
		},
		getEntityRegistryEntryFunc: func(_ context.Context, entityID string) (*EntityRegistryEntry, error) {
			return &EntityRegistryEntry{EntityID: entityID, UniqueID: "1700000000001"}, nil
		},
		getDeviceRegistryFunc: func(_ context.Context) ([]DeviceRegistryEntry, error) {
			return []DeviceRegistryEntry{{ID: "device1"}}, nil
		},
		getAreaRegistryFunc: func(_ context.Context) ([]AreaRegistryEntry, error) {
			return []AreaRegistryEntry{{AreaID: "area1"}}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})

	t.Run("GetEntityRegistry", func(t *testing.T) {
		entries, err := client.GetEntityRegistry(context.Background())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(entries) != 1 {
			t.Errorf("got %d entries, want 1", len(entries))
		}
	})

	t.Run("GetEntityRegistryEntry", func(t *testing.T) {
		entry, err := client.GetEntityRegistryEntry(context.Background(), "automation.morning_routine")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if entry == nil || entry.UniqueID != "1700000000001" {
			t.Errorf("got %+v, want UniqueID = 1700000000001", entry)
		}
	})

	t.Run("GetDeviceRegistry", func(t *testing.T) {
		entries, err := client.GetDeviceRegistry(context.Background())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(entries) != 1 {
			t.Errorf("got %d entries, want 1", len(entries))
		}
	})

	t.Run("GetAreaRegistry", func(t *testing.T) {
		entries, err := client.GetAreaRegistry(context.Background())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(entries) != 1 {
			t.Errorf("got %d entries, want 1", len(entries))
		}
	})
}

func TestHybridClient_WSOperations_Media(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{
		signPathFunc: func(_ context.Context, path string, _ int) (string, error) {
			return path + "?signed=true", nil
		},
		getCameraStreamFunc: func(_ context.Context, _ string) (*StreamInfo, error) {
			return &StreamInfo{URL: "http://stream"}, nil
		},
		browseMediaFunc: func(_ context.Context, _ string) (*MediaBrowseResult, error) {
			return &MediaBrowseResult{Title: "Media"}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})

	t.Run("SignPath", func(t *testing.T) {
		path, err := client.SignPath(context.Background(), "/api/test", 30)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if path != "/api/test?signed=true" {
			t.Errorf("got path %q, want /api/test?signed=true", path)
		}
	})

	t.Run("GetCameraStream", func(t *testing.T) {
		stream, err := client.GetCameraStream(context.Background(), "camera.test")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if stream.URL != "http://stream" {
			t.Errorf("got URL %q, want http://stream", stream.URL)
		}
	})

	t.Run("BrowseMedia", func(t *testing.T) {
		result, err := client.BrowseMedia(context.Background(), "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Title != "Media" {
			t.Errorf("got title %q, want Media", result.Title)
		}
	})
}

func TestHybridClient_WSOperations_Config(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{
		getLovelaceConfigFunc: func(_ context.Context, _ string) (map[string]any, error) {
			return map[string]any{"title": "Home"}, nil
		},
		getHelperConfigFunc: func(_ context.Context, _, _ string) (map[string]any, error) {
			return map[string]any{"name": "Test Schedule"}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})

	t.Run("GetLovelaceConfig", func(t *testing.T) {
		config, err := client.GetLovelaceConfig(context.Background(), "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if config["title"] != "Home" {
			t.Errorf("got title %v, want Home", config["title"])
		}
	})

	t.Run("GetHelperConfig", func(t *testing.T) {
		config, err := client.GetHelperConfig(context.Background(), "schedule", "schedule.test")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if config["name"] != "Test Schedule" {
			t.Errorf("got name %v, want Test Schedule", config["name"])
		}
	})
}

func TestHybridClient_WSOperations_Statistics(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{
		getStatisticsFunc: func(_ context.Context, statIDs []string, _ string, _, _ time.Time) ([]StatisticsResult, error) {
			results := make([]StatisticsResult, len(statIDs))
			for i, id := range statIDs {
				results[i] = StatisticsResult{StatisticID: id}
			}
			return results, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})
	stats, err := client.GetStatistics(context.Background(), []string{"sensor.energy", "sensor.power"}, "hour", time.Now().Add(-24*time.Hour), time.Now())

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(stats) != 2 {
		t.Errorf("got %d stats, want 2", len(stats))
	}
}

func TestHybridClient_WSOperations_Targets(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{
		getTriggersForTargetFunc: func(_ context.Context, _ Target, _ *bool) ([]string, error) {
			return []string{"trigger1", "trigger2"}, nil
		},
		getConditionsForTargetFunc: func(_ context.Context, _ Target, _ *bool) ([]string, error) {
			return []string{"condition1"}, nil
		},
		getServicesForTargetFunc: func(_ context.Context, _ Target, _ *bool) ([]string, error) {
			return []string{"service1", "service2", "service3"}, nil
		},
		extractFromTargetFunc: func(_ context.Context, _ Target, _ *bool) (*ExtractFromTargetResult, error) {
			return &ExtractFromTargetResult{
				ReferencedEntities: []string{"light.test"},
			}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})
	target := Target{EntityID: []string{"light.test"}}

	t.Run("GetTriggersForTarget", func(t *testing.T) {
		triggers, err := client.GetTriggersForTarget(context.Background(), target, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(triggers) != 2 {
			t.Errorf("got %d triggers, want 2", len(triggers))
		}
	})

	t.Run("GetConditionsForTarget", func(t *testing.T) {
		conditions, err := client.GetConditionsForTarget(context.Background(), target, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(conditions) != 1 {
			t.Errorf("got %d conditions, want 1", len(conditions))
		}
	})

	t.Run("GetServicesForTarget", func(t *testing.T) {
		services, err := client.GetServicesForTarget(context.Background(), target, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(services) != 3 {
			t.Errorf("got %d services, want 3", len(services))
		}
	})

	t.Run("ExtractFromTarget", func(t *testing.T) {
		result, err := client.ExtractFromTarget(context.Background(), target, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(result.ReferencedEntities) != 1 {
			t.Errorf("got %d entities, want 1", len(result.ReferencedEntities))
		}
	})
}

func TestHybridClient_WSOperations_SetState(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{
		setStateFunc: func(_ context.Context, entityID string, state StateUpdate) (*Entity, error) {
			return &Entity{EntityID: entityID, State: state.State}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})
	entity, err := client.SetState(context.Background(), "sensor.test", StateUpdate{State: "42"})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if entity.State != "42" {
		t.Errorf("got state %q, want 42", entity.State)
	}
}

func TestHybridClient_WSOperations_GetHistory(t *testing.T) {
	t.Parallel()

	mockWS := &mockWSOperations{
		getHistoryFunc: func(_ context.Context, _ []string, _, _ time.Time, _ HistoryOptions) (map[string][]HistoryEntry, error) {
			return map[string][]HistoryEntry{
				"light.test": {{State: "on"}, {State: "off"}},
			}, nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, &mockRESTOperations{})
	history, err := client.GetHistory(context.Background(), []string{"light.test"}, time.Now().Add(-24*time.Hour), time.Now(), HistoryOptions{})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(history) != 1 || len(history["light.test"]) != 2 {
		t.Errorf("unexpected history structure")
	}
}
