// Package handlers provides MCP tool handlers for Home Assistant operations.
package handlers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// mockConsolidatedRegistryClient implements homeassistant.Client for consolidated registry tests.
type mockConsolidatedRegistryClient struct {
	homeassistant.Client
	entityRegistry []homeassistant.EntityRegistryEntry
	deviceRegistry []homeassistant.DeviceRegistryEntry
	areaRegistry   []homeassistant.AreaRegistryEntry
	entityErr      error
	deviceErr      error
	areaErr        error
}

func (m *mockConsolidatedRegistryClient) GetEntityRegistry(_ context.Context) ([]homeassistant.EntityRegistryEntry, error) {
	if m.entityErr != nil {
		return nil, m.entityErr
	}
	return m.entityRegistry, nil
}

func (m *mockConsolidatedRegistryClient) GetDeviceRegistry(_ context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
	if m.deviceErr != nil {
		return nil, m.deviceErr
	}
	return m.deviceRegistry, nil
}

func (m *mockConsolidatedRegistryClient) GetAreaRegistry(_ context.Context) ([]homeassistant.AreaRegistryEntry, error) {
	if m.areaErr != nil {
		return nil, m.areaErr
	}
	return m.areaRegistry, nil
}

func TestNewConsolidatedRegistryHandlers(t *testing.T) {
	t.Parallel()

	h := NewConsolidatedRegistryHandlers()
	if h == nil {
		t.Error("NewConsolidatedRegistryHandlers() returned nil, want non-nil")
	}
}

func TestConsolidatedRegistryHandlers_RegisterTools(t *testing.T) {
	t.Parallel()

	h := NewConsolidatedRegistryHandlers()
	registry := mcp.NewRegistry()

	h.RegisterTools(registry)

	tools := registry.ListTools()
	if len(tools) != 1 {
		t.Errorf("RegisterTools() registered %d tools, want 1", len(tools))
	}

	if len(tools) > 0 && tools[0].Name != "get_registry" {
		t.Errorf("Registered tool name = %q, want %q", tools[0].Name, "get_registry")
	}
}

func TestConsolidatedRegistryHandlers_GetRegistryTool_Schema(t *testing.T) {
	t.Parallel()

	h := NewConsolidatedRegistryHandlers()
	tool := h.getRegistryTool()

	tests := []struct {
		name      string
		checkFunc func(t *testing.T, tool mcp.Tool)
	}{
		{
			name: "has correct name",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				if tool.Name != "get_registry" {
					t.Errorf("tool.Name = %q, want %q", tool.Name, "get_registry")
				}
			},
		},
		{
			name: "has type parameter with enum",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				prop, ok := tool.InputSchema.Properties["type"]
				if !ok {
					t.Fatal("type property missing")
				}
				if len(prop.Enum) != 4 {
					t.Errorf("type enum has %d values, want 4 (entities, devices, areas, all)", len(prop.Enum))
				}
			},
		},
		{
			name: "has filter parameters",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				filters := []string{"domain", "platform", "device_id", "area_id", "manufacturer", "model"}
				for _, f := range filters {
					if _, ok := tool.InputSchema.Properties[f]; !ok {
						t.Errorf("filter property %q missing", f)
					}
				}
			},
		},
		{
			name: "has verbose parameter",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				if _, ok := tool.InputSchema.Properties["verbose"]; !ok {
					t.Error("verbose property missing")
				}
			},
		},
		{
			name: "has pagination parameters",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				if _, ok := tool.InputSchema.Properties["limit"]; !ok {
					t.Error("limit property missing")
				}
				if _, ok := tool.InputSchema.Properties["cursor"]; !ok {
					t.Error("cursor property missing")
				}
			},
		},
		{
			name: "has type as required",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				found := false
				for _, r := range tool.InputSchema.Required {
					if r == "type" {
						found = true
						break
					}
				}
				if !found {
					t.Error("type should be required")
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.checkFunc(t, tool)
		})
	}
}

func TestConsolidatedRegistryHandlers_HandleGetRegistry_Entities(t *testing.T) {
	t.Parallel()

	testEntities := []homeassistant.EntityRegistryEntry{
		{EntityID: "switch.test1", Platform: "fritz", DeviceID: "dev1", AreaID: "area1"},
		{EntityID: "switch.test2", Platform: "hue", DeviceID: "dev2", AreaID: "area1"},
		{EntityID: "light.test3", Platform: "hue", DeviceID: "dev2", AreaID: "area2"},
		{EntityID: "sensor.disabled", Platform: "mqtt", DeviceID: "dev3", DisabledBy: "user"},
	}

	tests := []struct {
		name            string
		args            map[string]any
		wantEntityCount int
		wantContains    []string
		wantNotContains []string
	}{
		{
			name:            "entities - no filters",
			args:            map[string]any{"type": "entities", "format": "json"},
			wantEntityCount: 3,
			wantContains:    []string{"switch.test1", "switch.test2", "light.test3"},
			wantNotContains: []string{"sensor.disabled"},
		},
		{
			name:            "entities - domain filter",
			args:            map[string]any{"type": "entities", "domain": "switch", "format": "json"},
			wantEntityCount: 2,
			wantContains:    []string{"switch.test1", "switch.test2"},
			wantNotContains: []string{"light.test3"},
		},
		{
			name:            "entities - platform filter",
			args:            map[string]any{"type": "entities", "platform": "hue", "format": "json"},
			wantEntityCount: 2,
			wantContains:    []string{"switch.test2", "light.test3"},
			wantNotContains: []string{"switch.test1"},
		},
		{
			name:            "entities - include_disabled",
			args:            map[string]any{"type": "entities", "include_disabled": true, "format": "json"},
			wantEntityCount: 4,
			wantContains:    []string{"sensor.disabled"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := NewConsolidatedRegistryHandlers()
			client := &mockConsolidatedRegistryClient{entityRegistry: testEntities}

			result, err := h.handleGetRegistry(context.Background(), client, tt.args)
			if err != nil {
				t.Fatalf("handleGetRegistry() error = %v", err)
			}

			if result.IsError {
				t.Fatalf("handleGetRegistry() returned error: %v", result.Content)
			}

			if len(result.Content) == 0 {
				t.Fatal("handleGetRegistry() returned no content")
			}

			content := result.Content[0].Text

			for _, want := range tt.wantContains {
				if !strings.Contains(content, want) {
					t.Errorf("Expected content to contain %q, but it didn't.\nContent: %s", want, content[:min(500, len(content))])
				}
			}

			for _, notWant := range tt.wantNotContains {
				if strings.Contains(content, notWant) {
					t.Errorf("Expected content NOT to contain %q, but it did", notWant)
				}
			}
		})
	}
}

func TestConsolidatedRegistryHandlers_HandleGetRegistry_Devices(t *testing.T) {
	t.Parallel()

	testDevices := []homeassistant.DeviceRegistryEntry{
		{ID: "dev1", Name: "Device 1", Manufacturer: "Philips", Model: "Hue Bridge", AreaID: "area1"},
		{ID: "dev2", Name: "Device 2", Manufacturer: "IKEA", Model: "Tradfri Gateway", AreaID: "area2"},
		{ID: "dev3", Name: "Device 3", Manufacturer: "Philips", Model: "Hue Bulb", AreaID: "area1", DisabledBy: "user"},
	}

	tests := []struct {
		name           string
		args           map[string]any
		wantContains   []string
		wantNotContain []string
	}{
		{
			name:           "devices - no filters",
			args:           map[string]any{"type": "devices", "format": "json"},
			wantContains:   []string{"dev1", "dev2"},
			wantNotContain: []string{"dev3"}, // disabled
		},
		{
			name:           "devices - manufacturer filter",
			args:           map[string]any{"type": "devices", "manufacturer": "Philips", "format": "json"},
			wantContains:   []string{"dev1"},
			wantNotContain: []string{"dev2"},
		},
		{
			name:           "devices - area filter",
			args:           map[string]any{"type": "devices", "area_id": "area1", "format": "json"},
			wantContains:   []string{"dev1"},
			wantNotContain: []string{"dev2"},
		},
		{
			name:         "devices - include_disabled",
			args:         map[string]any{"type": "devices", "include_disabled": true, "format": "json"},
			wantContains: []string{"dev1", "dev2", "dev3"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := NewConsolidatedRegistryHandlers()
			client := &mockConsolidatedRegistryClient{deviceRegistry: testDevices}

			result, err := h.handleGetRegistry(context.Background(), client, tt.args)
			if err != nil {
				t.Fatalf("handleGetRegistry() error = %v", err)
			}

			if result.IsError {
				t.Fatalf("handleGetRegistry() returned error: %v", result.Content)
			}

			content := result.Content[0].Text

			for _, want := range tt.wantContains {
				if !strings.Contains(content, want) {
					t.Errorf("Expected content to contain %q, but it didn't.\nContent: %s", want, content[:min(500, len(content))])
				}
			}

			for _, notWant := range tt.wantNotContain {
				if strings.Contains(content, notWant) {
					t.Errorf("Expected content NOT to contain %q, but it did", notWant)
				}
			}
		})
	}
}

func TestConsolidatedRegistryHandlers_HandleGetRegistry_Areas(t *testing.T) {
	t.Parallel()

	testAreas := []homeassistant.AreaRegistryEntry{
		{AreaID: "area1", Name: "Living Room"},
		{AreaID: "area2", Name: "Kitchen"},
	}

	h := NewConsolidatedRegistryHandlers()
	client := &mockConsolidatedRegistryClient{areaRegistry: testAreas}

	// Use format=json for backward compatibility (tests expect JSON field names)
	result, err := h.handleGetRegistry(context.Background(), client, map[string]any{"type": "areas", "format": "json"})
	if err != nil {
		t.Fatalf("handleGetRegistry() error = %v", err)
	}

	if result.IsError {
		t.Fatalf("handleGetRegistry() returned error: %v", result.Content)
	}

	content := result.Content[0].Text

	if !strings.Contains(content, "area1") {
		t.Error("Expected content to contain area1")
	}
	if !strings.Contains(content, "Living Room") {
		t.Error("Expected content to contain Living Room")
	}
	if !strings.Contains(content, "area2") {
		t.Error("Expected content to contain area2")
	}
	if !strings.Contains(content, "Kitchen") {
		t.Error("Expected content to contain Kitchen")
	}
}

func TestConsolidatedRegistryHandlers_HandleGetRegistry_All(t *testing.T) {
	t.Parallel()

	testEntities := []homeassistant.EntityRegistryEntry{
		{EntityID: "light.test1", Platform: "hue"},
		{EntityID: "switch.test2", Platform: "mqtt"},
	}
	testDevices := []homeassistant.DeviceRegistryEntry{
		{ID: "dev1", Name: "Device 1", Manufacturer: "Philips"},
		{ID: "dev2", Name: "Device 2", Manufacturer: "IKEA"},
	}
	testAreas := []homeassistant.AreaRegistryEntry{
		{AreaID: "area1", Name: "Living Room"},
	}

	h := NewConsolidatedRegistryHandlers()
	client := &mockConsolidatedRegistryClient{
		entityRegistry: testEntities,
		deviceRegistry: testDevices,
		areaRegistry:   testAreas,
	}

	result, err := h.handleGetRegistry(context.Background(), client, map[string]any{"type": "all"})
	if err != nil {
		t.Fatalf("handleGetRegistry() error = %v", err)
	}

	if result.IsError {
		t.Fatalf("handleGetRegistry() returned error: %v", result.Content)
	}

	content := result.Content[0].Text

	// Should contain entities section with domain summary
	if !strings.Contains(content, "## Entities") {
		t.Error("Expected content to contain '## Entities' section header")
	}
	if !strings.Contains(content, "light: 1") {
		t.Error("Expected content to contain 'light: 1' domain count")
	}
	// type=all lists the IDs a caller needs for follow-up calls
	if !strings.Contains(content, "(light.test1)") {
		t.Errorf("Expected content to list entity ID light.test1, got %q", content)
	}
	if !strings.Contains(content, "- Device 1 (dev1)") {
		t.Errorf("Expected content to list device ID dev1, got %q", content)
	}

	// Should contain devices section with manufacturer summary
	if !strings.Contains(content, "## Devices") {
		t.Error("Expected content to contain '## Devices' section header")
	}
	if !strings.Contains(content, "Philips") {
		t.Error("Expected content to contain 'Philips' manufacturer")
	}

	// Should contain areas section
	if !strings.Contains(content, "## Areas") {
		t.Error("Expected content to contain '## Areas' section header")
	}
	if !strings.Contains(content, "Living Room") {
		t.Error("Expected content to contain 'Living Room' area name")
	}
}

func TestConsolidatedRegistryHandlers_HandleGetRegistry_All_DeviceRegistryError(t *testing.T) {
	t.Parallel()

	h := NewConsolidatedRegistryHandlers()
	client := &mockConsolidatedRegistryClient{
		entityRegistry: []homeassistant.EntityRegistryEntry{{EntityID: "light.test1", DeviceID: "dev1"}},
		deviceErr:      errors.New("boom"),
		areaRegistry:   []homeassistant.AreaRegistryEntry{{AreaID: "area1", Name: "Living Room"}},
	}

	result, err := h.handleGetRegistry(context.Background(), client, map[string]any{"type": "all"})
	if err != nil {
		t.Fatalf("handleGetRegistry() error = %v", err)
	}
	if result.IsError {
		t.Fatalf("handleGetRegistry() returned error: %v", result.Content)
	}
	content := result.Content[0].Text
	if !strings.Contains(content, "(light.test1)") {
		t.Errorf("entity IDs must still be listed without the device registry, got %q", content)
	}
	if !strings.Contains(content, "Devices: Error -") {
		t.Errorf("want 'Devices: Error -' line, got %q", content)
	}
	if !strings.Contains(content, "## Areas") {
		t.Errorf("areas section must still render, got %q", content)
	}
}

func TestConsolidatedRegistryHandlers_HandleGetRegistry_Errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		args         map[string]any
		client       *mockConsolidatedRegistryClient
		wantContains string
	}{
		{
			name:         "missing type parameter",
			args:         map[string]any{},
			client:       &mockConsolidatedRegistryClient{},
			wantContains: "type",
		},
		{
			name:         "invalid type parameter",
			args:         map[string]any{"type": "invalid"},
			client:       &mockConsolidatedRegistryClient{},
			wantContains: "Invalid type",
		},
		{
			name:         "entity registry error",
			args:         map[string]any{"type": "entities"},
			client:       &mockConsolidatedRegistryClient{entityErr: errors.New("connection failed")},
			wantContains: "Error",
		},
		{
			name:         "device registry error",
			args:         map[string]any{"type": "devices"},
			client:       &mockConsolidatedRegistryClient{deviceErr: errors.New("connection failed")},
			wantContains: "Error",
		},
		{
			name:         "area registry error",
			args:         map[string]any{"type": "areas"},
			client:       &mockConsolidatedRegistryClient{areaErr: errors.New("connection failed")},
			wantContains: "Error",
		},
		{
			name: "entities with area_id filter propagates device registry error",
			args: map[string]any{"type": "entities", "area_id": "area1"},
			client: &mockConsolidatedRegistryClient{
				entityRegistry: []homeassistant.EntityRegistryEntry{{EntityID: "light.one"}},
				deviceErr:      errors.New("connection failed"),
			},
			wantContains: "Error getting device registry",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := NewConsolidatedRegistryHandlers()
			result, err := h.handleGetRegistry(context.Background(), tt.client, tt.args)

			if err != nil {
				t.Fatalf("handleGetRegistry() returned unexpected Go error: %v", err)
			}

			if !result.IsError {
				t.Errorf("handleGetRegistry() IsError = false, want true")
			}

			content := result.Content[0].Text
			if !strings.Contains(content, tt.wantContains) {
				t.Errorf("Error message should contain %q, got: %s", tt.wantContains, content)
			}
		})
	}
}

func TestRegisterConsolidatedRegistryTools(t *testing.T) {
	t.Parallel()

	registry := mcp.NewRegistry()
	RegisterConsolidatedRegistryTools(registry)

	tools := registry.ListTools()
	if len(tools) != 1 {
		t.Errorf("RegisterConsolidatedRegistryTools() registered %d tools, want 1", len(tools))
	}

	if len(tools) > 0 && tools[0].Name != "get_registry" {
		t.Errorf("Tool name = %q, want %q", tools[0].Name, "get_registry")
	}
}

func TestConsolidatedRegistryHandlers_GetRegistryTool_HasFormatParameter(t *testing.T) {
	t.Parallel()

	h := NewConsolidatedRegistryHandlers()
	tool := h.getRegistryTool()

	prop, ok := tool.InputSchema.Properties["format"]
	if !ok {
		t.Fatal("format property missing")
	}

	if len(prop.Enum) != 2 {
		t.Errorf("format enum has %d values, want 2 (natural, json)", len(prop.Enum))
	}
}

func TestConsolidatedRegistryHandlers_HandleGetRegistry_Entities_FormatJSON(t *testing.T) {
	t.Parallel()

	testEntities := []homeassistant.EntityRegistryEntry{
		{EntityID: "light.test1", Platform: "hue", Name: "Test Light"},
	}

	h := NewConsolidatedRegistryHandlers()
	client := &mockConsolidatedRegistryClient{entityRegistry: testEntities}

	result, err := h.handleGetRegistry(context.Background(), client, map[string]any{
		"type":   "entities",
		"format": "json",
	})
	if err != nil {
		t.Fatalf("handleGetRegistry() error = %v", err)
	}

	if result.IsError {
		t.Fatalf("handleGetRegistry() returned error: %v", result.Content)
	}

	content := result.Content[0].Text

	// JSON format should contain entity_id as JSON field
	if !strings.Contains(content, `"entity_id"`) {
		t.Errorf("Expected JSON output to contain entity_id field, got: %s", content[:min(500, len(content))])
	}
	if !strings.Contains(content, `"light.test1"`) {
		t.Errorf("Expected JSON output to contain entity_id value, got: %s", content[:min(500, len(content))])
	}
}

func TestConsolidatedRegistryHandlers_HandleGetRegistry_Entities_FormatNatural(t *testing.T) {
	t.Parallel()

	testEntities := []homeassistant.EntityRegistryEntry{
		{EntityID: "light.test1", Platform: "hue", Name: "Test Light"},
		{EntityID: "sensor.test2", Platform: "mqtt", Name: "Test Sensor"},
	}

	h := NewConsolidatedRegistryHandlers()
	client := &mockConsolidatedRegistryClient{entityRegistry: testEntities}

	result, err := h.handleGetRegistry(context.Background(), client, map[string]any{
		"type":   "entities",
		"format": "natural",
	})
	if err != nil {
		t.Fatalf("handleGetRegistry() error = %v", err)
	}

	if result.IsError {
		t.Fatalf("handleGetRegistry() returned error: %v", result.Content)
	}

	content := result.Content[0].Text

	// Natural format should contain summary
	if !strings.Contains(content, "Found 2 entities") {
		t.Errorf("Expected natural output to contain count summary, got: %s", content[:min(500, len(content))])
	}
	// Should contain domain breakdown
	if !strings.Contains(content, "By Domain") {
		t.Errorf("Expected natural output to contain domain breakdown, got: %s", content[:min(500, len(content))])
	}
	// Non-verbose output still lists the entity IDs (#425)
	for _, id := range []string{"light.test1", "sensor.test2"} {
		if !strings.Contains(content, id) {
			t.Errorf("Expected non-verbose natural output to list %s, got: %s", id, content[:min(500, len(content))])
		}
	}
}

func TestConsolidatedRegistryHandlers_HandleGetRegistry_Devices_FormatJSON(t *testing.T) {
	t.Parallel()

	testDevices := []homeassistant.DeviceRegistryEntry{
		{ID: "dev1", Name: "Test Device", Manufacturer: "Philips"},
	}

	h := NewConsolidatedRegistryHandlers()
	client := &mockConsolidatedRegistryClient{deviceRegistry: testDevices}

	result, err := h.handleGetRegistry(context.Background(), client, map[string]any{
		"type":   "devices",
		"format": "json",
	})
	if err != nil {
		t.Fatalf("handleGetRegistry() error = %v", err)
	}

	if result.IsError {
		t.Fatalf("handleGetRegistry() returned error: %v", result.Content)
	}

	content := result.Content[0].Text

	// JSON format should contain id as JSON field
	if !strings.Contains(content, `"id"`) {
		t.Errorf("Expected JSON output to contain id field, got: %s", content[:min(500, len(content))])
	}
}

func TestConsolidatedRegistryHandlers_HandleGetRegistry_Areas_FormatJSON(t *testing.T) {
	t.Parallel()

	testAreas := []homeassistant.AreaRegistryEntry{
		{AreaID: "living_room", Name: "Living Room"},
	}

	h := NewConsolidatedRegistryHandlers()
	client := &mockConsolidatedRegistryClient{areaRegistry: testAreas}

	result, err := h.handleGetRegistry(context.Background(), client, map[string]any{
		"type":   "areas",
		"format": "json",
	})
	if err != nil {
		t.Fatalf("handleGetRegistry() error = %v", err)
	}

	if result.IsError {
		t.Fatalf("handleGetRegistry() returned error: %v", result.Content)
	}

	content := result.Content[0].Text

	// JSON format should contain area_id as JSON field
	if !strings.Contains(content, `"area_id"`) {
		t.Errorf("Expected JSON output to contain area_id field, got: %s", content[:min(500, len(content))])
	}
}

func TestConsolidatedRegistryHandlers_HandleGetRegistry_Devices_IncludeEntities(t *testing.T) {
	t.Parallel()

	h := NewConsolidatedRegistryHandlers()

	deviceRegistry := []homeassistant.DeviceRegistryEntry{
		{ID: "device_1", Name: "Hue Bridge", Manufacturer: "Philips", AreaID: "living_room"},
		{ID: "device_2", Name: "Smart Plug", Manufacturer: "Sonoff", AreaID: "bedroom"},
	}

	entityRegistry := []homeassistant.EntityRegistryEntry{
		{EntityID: "light.living_1", DeviceID: "device_1", Name: "Living Light 1"},
		{EntityID: "light.living_2", DeviceID: "device_1", Name: "Living Light 2"},
		{EntityID: "switch.bedroom", DeviceID: "device_2", Name: "Bedroom Switch"},
		{EntityID: "sensor.temperature", DeviceID: "", Name: "Temp Sensor"}, // no device
	}

	client := &mockConsolidatedRegistryClient{
		deviceRegistry: deviceRegistry,
		entityRegistry: entityRegistry,
	}

	tests := []struct {
		name            string
		args            map[string]any
		wantContains    []string
		wantNotContains []string
	}{
		{
			name:         "include_entities true - natural format",
			args:         map[string]any{"type": "devices", "include_entities": true, "format": "natural"},
			wantContains: []string{"Hue Bridge", "light.living_1", "light.living_2", "Entities (2):"},
		},
		{
			name:            "include_entities false - natural format",
			args:            map[string]any{"type": "devices", "include_entities": false, "format": "natural"},
			wantNotContains: []string{"light.living_1", "Entities ("},
		},
		{
			name:         "include_entities true - json format",
			args:         map[string]any{"type": "devices", "include_entities": true, "format": "json"},
			wantContains: []string{"\"entities\"", "\"light.living_1\""},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := h.handleGetRegistry(context.Background(), client, tt.args)
			if err != nil {
				t.Fatalf("handleGetRegistry() error = %v", err)
			}

			if result.IsError {
				t.Fatalf("handleGetRegistry() returned error: %v", result.Content)
			}

			content := result.Content[0].Text

			for _, want := range tt.wantContains {
				if !strings.Contains(content, want) {
					t.Errorf("Expected output to contain %q, got: %s", want, content[:min(500, len(content))])
				}
			}

			for _, notWant := range tt.wantNotContains {
				if strings.Contains(content, notWant) {
					t.Errorf("Expected output NOT to contain %q, got: %s", notWant, content[:min(500, len(content))])
				}
			}
		})
	}
}

func TestHandleGetRegistry_Devices_NaturalShowsDeviceIDs(t *testing.T) {
	t.Parallel()

	client := &mockConsolidatedRegistryClient{
		deviceRegistry: []homeassistant.DeviceRegistryEntry{
			{ID: "device_1", Name: "Hue color lamp 1", NameByUser: "Kitchen Lamp", Manufacturer: "Signify", AreaID: "kitchen"},
			{ID: "device_2", Name: "Smart Plug", Manufacturer: "Sonoff", AreaID: "bedroom"},
		},
		entityRegistry: []homeassistant.EntityRegistryEntry{
			{EntityID: "light.kitchen", DeviceID: "device_1", Name: "Kitchen Light"},
			{EntityID: "switch.plug", DeviceID: "device_2", Name: "Plug Switch"},
		},
	}

	tests := []struct {
		name string
		args map[string]any
	}{
		{name: "default natural", args: map[string]any{"type": "devices", "format": "natural"}},
		{name: "verbose", args: map[string]any{"type": "devices", "format": "natural", "verbose": true}},
		{name: "include_entities", args: map[string]any{"type": "devices", "format": "natural", "include_entities": true}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := NewConsolidatedRegistryHandlers()
			result, err := h.handleGetRegistry(context.Background(), client, tt.args)
			if err != nil {
				t.Fatalf("handleGetRegistry() error = %v", err)
			}
			if result.IsError {
				t.Fatalf("handleGetRegistry() returned error: %v", result.Content)
			}

			content := result.Content[0].Text
			for _, want := range []string{"Kitchen Lamp (device_1)", "Smart Plug (device_2)"} {
				if !strings.Contains(content, want) {
					t.Errorf("output missing %q, got:\n%s", want, content)
				}
			}
		})
	}
}

func TestHandleGetRegistry_Devices_NaturalPageListsEveryDevice(t *testing.T) {
	t.Parallel()

	const deviceCount = 70
	devices := make([]homeassistant.DeviceRegistryEntry, 0, deviceCount)
	for i := range deviceCount {
		devices = append(devices, homeassistant.DeviceRegistryEntry{
			ID:           fmt.Sprintf("dev%03d", i),
			Name:         fmt.Sprintf("Device %03d", i),
			Manufacturer: "Acme",
		})
	}
	client := &mockConsolidatedRegistryClient{deviceRegistry: devices}

	h := NewConsolidatedRegistryHandlers()
	result, err := h.handleGetRegistry(context.Background(), client, map[string]any{
		"type":   "devices",
		"format": "natural",
		"limit":  float64(60),
	})
	if err != nil {
		t.Fatalf("handleGetRegistry() error = %v", err)
	}
	if result.IsError {
		t.Fatalf("handleGetRegistry() returned error: %v", result.Content)
	}

	content := result.Content[0].Text
	for i := range 60 {
		want := fmt.Sprintf("Device %03d (dev%03d)", i, i)
		if !strings.Contains(content, want) {
			t.Errorf("page missing %q", want)
		}
	}
	if strings.Contains(content, "(dev060)") {
		t.Errorf("page should not contain the 61st device (dev060), got:\n%s", content)
	}
	if strings.Contains(content, "... and") {
		t.Errorf("page should not contain %q, got:\n%s", "... and", content)
	}
	if !strings.Contains(content, "Next cursor:") {
		t.Errorf("page should contain %q, got:\n%s", "Next cursor:", content)
	}
}

func TestGetRegistrySchema_DevicesListIDsByDefault(t *testing.T) {
	t.Parallel()

	if desc := getRegistryDescription(); !strings.Contains(desc, "lists every device as Name (device_id)") {
		t.Errorf("tool description should say %q, got:\n%s", "lists every device as Name (device_id)", desc)
	}
	verboseDesc := getRegistryProperties()["verbose"].Description
	if !strings.Contains(verboseDesc, "manufacturer, model, area") {
		t.Errorf("verbose description should mention %q, got: %s", "manufacturer, model, area", verboseDesc)
	}
	// verbose is shared by every type (type=entities lists entries only with it), so
	// its description must not read as device-only.
	if !strings.Contains(verboseDesc, "full details") {
		t.Errorf("verbose description should say %q for every type, got: %s", "full details", verboseDesc)
	}
}

func TestGetRegistry_RejectsArgsOfOtherTypes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		args         map[string]any
		wantContains []string
	}{
		{"devices rejects domain", map[string]any{"type": "devices", "domain": "light"}, []string{"domain (only for type=entities)"}},
		{"devices rejects platform and device_id", map[string]any{"type": "devices", "platform": "hue", "device_id": "d"}, []string{"device_id (only for type=entities)", "platform (only for type=entities)"}},
		{"entities rejects manufacturer", map[string]any{"type": "entities", "manufacturer": "x"}, []string{"manufacturer (only for type=devices)"}},
		{"entities rejects model and include_entities", map[string]any{"type": "entities", "model": "m", "include_entities": true}, []string{"include_entities (only for type=devices)", "model (only for type=devices)"}},
		{"areas rejects limit", map[string]any{"type": "areas", "limit": 5.0}, []string{"limit (only for type=entities|devices)"}},
		{"areas rejects cursor and offset", map[string]any{"type": "areas", "cursor": "c", "offset": 1.0}, []string{"cursor (only for type=entities|devices)", "offset (only for type=entities|devices)"}},
		{"all rejects area_id", map[string]any{"type": "all", "area_id": "a"}, []string{"area_id (only for type=entities|devices)"}},
		{"areas rejects include_disabled", map[string]any{"type": "areas", "include_disabled": true}, []string{"include_disabled (only for type=entities|devices|all)"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := NewConsolidatedRegistryHandlers()
			result, err := h.handleGetRegistry(context.Background(), &mockConsolidatedRegistryClient{}, tt.args)
			if err != nil {
				t.Fatalf("handleGetRegistry() error = %v", err)
			}
			if !result.IsError {
				t.Fatalf("expected an error result, got: %s", result.Content[0].Text)
			}
			text := result.Content[0].Text
			if !strings.Contains(text, "not applicable to type=") {
				t.Errorf("error %q does not name the active type", text)
			}
			for _, want := range tt.wantContains {
				if !strings.Contains(text, want) {
					t.Errorf("error %q does not contain %q", text, want)
				}
			}
		})
	}
}

func TestGetRegistry_AcceptsArgsOfTheSelectedType(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args map[string]any
	}{
		{"all with include_disabled", map[string]any{"type": "all", "include_disabled": true}},
		{"entities with its filters", map[string]any{"type": "entities", "domain": "light", "platform": "hue", "device_id": "d", "area_id": "a", "limit": 5.0, "offset": 0.0, "include_disabled": true, "format": "json", "verbose": true}},
		{"devices with its filters", map[string]any{"type": "devices", "manufacturer": "x", "model": "m", "include_entities": true, "area_id": "a", "limit": 5.0}},
		{"areas with format and verbose", map[string]any{"type": "areas", "format": "json", "verbose": true}},
		{"placeholders count as absent", map[string]any{"type": "areas", "domain": "", "limit": nil, "manufacturer": ""}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := NewConsolidatedRegistryHandlers()
			result, err := h.handleGetRegistry(context.Background(), &mockConsolidatedRegistryClient{}, tt.args)
			if err != nil {
				t.Fatalf("handleGetRegistry() error = %v", err)
			}
			if strings.Contains(result.Content[0].Text, "not applicable to") {
				t.Errorf("a valid argument was rejected: %s", result.Content[0].Text)
			}
		})
	}
}

func TestGetRegistry_NonStringTypeIsRejected(t *testing.T) {
	t.Parallel()

	h := NewConsolidatedRegistryHandlers()
	for name, typ := range map[string]any{"number": float64(1), "bool": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			result, err := h.handleGetRegistry(context.Background(), &mockConsolidatedRegistryClient{}, map[string]any{"type": typ})
			if err != nil {
				t.Fatalf("handleGetRegistry() error = %v", err)
			}
			if !result.IsError || !strings.Contains(result.Content[0].Text, "Invalid type") || !strings.Contains(result.Content[0].Text, "expected a string") {
				t.Errorf("expected a non-string type error, got: %s", result.Content[0].Text)
			}
		})
	}
}

func TestGetRegistryProperties_DescribeAppliesToTypes(t *testing.T) {
	t.Parallel()

	props := getRegistryProperties()
	want := map[string]string{
		"limit":            "type=entities and type=devices",
		"cursor":           "type=entities and type=devices",
		"include_disabled": "type=entities, type=devices and type=all",
	}
	for name, fragment := range want {
		if !strings.Contains(props[name].Description, fragment) {
			t.Errorf("%s description %q does not mention %q", name, props[name].Description, fragment)
		}
	}
}

func TestGetRegistry_RejectsNonStringFilters(t *testing.T) {
	t.Parallel()

	mustNotFetch := func(t *testing.T, c *UniversalMockClient) {
		t.Helper()
		c.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			t.Errorf("HA must not be called for an invalid filter")
			return nil, nil
		}
		c.GetDeviceRegistryFn = func(context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
			t.Errorf("HA must not be called for an invalid filter")
			return nil, nil
		}
	}

	runFilterTypeCases(t, NewConsolidatedRegistryHandlers().handleGetRegistry, []filterTypeCase{
		{
			name:      "entities numeric domain",
			args:      map[string]any{"type": "entities", "domain": float64(1)},
			want:      "domain must be a string, got float64",
			setupMock: mustNotFetch,
		},
		{
			name:      "entities numeric platform",
			args:      map[string]any{"type": "entities", "platform": float64(1)},
			want:      "platform must be a string, got float64",
			setupMock: mustNotFetch,
		},
		{
			name:      "entities numeric device_id",
			args:      map[string]any{"type": "entities", "device_id": float64(1)},
			want:      "device_id must be a string, got float64",
			setupMock: mustNotFetch,
		},
		{
			name:      "entities numeric area_id",
			args:      map[string]any{"type": "entities", "area_id": float64(1)},
			want:      "area_id must be a string, got float64",
			setupMock: mustNotFetch,
		},
		{
			name:      "devices numeric area_id",
			args:      map[string]any{"type": "devices", "area_id": float64(1)},
			want:      "area_id must be a string, got float64",
			setupMock: mustNotFetch,
		},
		{
			name:      "devices numeric manufacturer",
			args:      map[string]any{"type": "devices", "manufacturer": float64(1)},
			want:      "manufacturer must be a string, got float64",
			setupMock: mustNotFetch,
		},
		{
			name:      "devices numeric model",
			args:      map[string]any{"type": "devices", "model": float64(1)},
			want:      "model must be a string, got float64",
			setupMock: mustNotFetch,
		},
		{
			name: "entities empty domain means no filter",
			args: map[string]any{"type": "entities", "domain": ""},
		},
		{
			name: "entities empty array domain means no filter",
			args: map[string]any{"type": "entities", "domain": []any{}},
		},
	})
}

// TestConsolidatedRegistryHandlers_HandleGetRegistry_Entities_DisplayName pins
// #434: the natural entity list uses HA display names, and a failed device
// registry fetch degrades to the name without the device.
func TestConsolidatedRegistryHandlers_HandleGetRegistry_Entities_DisplayName(t *testing.T) {
	t.Parallel()

	entries := []homeassistant.EntityRegistryEntry{
		{EntityID: "sensor.fridge_temp", Platform: "test", DeviceID: "dev1", OriginalName: "Temperature"},
	}
	tests := []struct {
		name   string
		client *mockConsolidatedRegistryClient
		want   string
	}{
		{
			name: "with device",
			client: &mockConsolidatedRegistryClient{
				entityRegistry: entries,
				deviceRegistry: []homeassistant.DeviceRegistryEntry{{ID: "dev1", Name: "Kitchen Sensor"}},
			},
			want: "- Kitchen Sensor Temperature (sensor.fridge_temp)",
		},
		{
			name:   "device registry fails",
			client: &mockConsolidatedRegistryClient{entityRegistry: entries, deviceErr: errors.New("boom")},
			want:   "- Temperature (sensor.fridge_temp)",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result, err := NewConsolidatedRegistryHandlers().handleGetRegistry(context.Background(), tt.client,
				map[string]any{"type": "entities", "format": "natural", "verbose": true})
			if err != nil {
				t.Fatalf("handleGetRegistry() error = %v", err)
			}
			if result.IsError {
				t.Fatalf("handleGetRegistry() IsError = true: %v", result.Content)
			}
			if content := result.Content[0].Text; !strings.Contains(content, tt.want) {
				t.Errorf("content missing %q, got:\n%s", tt.want, content)
			}
		})
	}
}

// TestConsolidatedRegistryHandlers_HandleGetRegistry_DevicesIncludeEntities_DisplayName
// pins #434: entities listed under a device are named the way HA names them.
func TestConsolidatedRegistryHandlers_HandleGetRegistry_DevicesIncludeEntities_DisplayName(t *testing.T) {
	t.Parallel()

	client := &mockConsolidatedRegistryClient{
		entityRegistry: []homeassistant.EntityRegistryEntry{
			{EntityID: "sensor.fridge_temp", Platform: "test", DeviceID: "dev1", OriginalName: "Temperature"},
		},
		deviceRegistry: []homeassistant.DeviceRegistryEntry{{ID: "dev1", Name: "Kitchen Sensor"}},
	}
	result, err := NewConsolidatedRegistryHandlers().handleGetRegistry(context.Background(), client,
		map[string]any{"type": "devices", "format": "natural", "include_entities": true})
	if err != nil {
		t.Fatalf("handleGetRegistry() error = %v", err)
	}
	if result.IsError {
		t.Fatalf("handleGetRegistry() IsError = true: %v", result.Content)
	}
	if content, want := result.Content[0].Text, "Kitchen Sensor Temperature (sensor.fridge_temp)"; !strings.Contains(content, want) {
		t.Errorf("content missing %q, got:\n%s", want, content)
	}
}
