package handlers

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

func TestNewAnalysisHandlers(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()

	if h == nil {
		t.Error("NewAnalysisHandlers() returned nil, want non-nil")
	}
}

func TestAnalysisHandlers_RegisterTools(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()
	registry := mcp.NewRegistry()

	h.RegisterTools(registry)

	tools := registry.ListTools()
	if len(tools) != 2 {
		t.Errorf("RegisterTools() registered %d tools, want 2", len(tools))
	}

	expectedTools := map[string]bool{
		"analyze_entity":          false,
		"get_entity_dependencies": false,
	}

	for _, tool := range tools {
		if _, ok := expectedTools[tool.Name]; ok {
			expectedTools[tool.Name] = true
		}
	}

	for name, found := range expectedTools {
		if !found {
			t.Errorf("Tool %q not registered", name)
		}
	}
}

func TestAnalysisHandlers_analyzeEntityTool(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()
	tool := h.analyzeEntityTool()

	tests := []struct {
		name      string
		checkFunc func(t *testing.T, tool mcp.Tool)
	}{
		{
			name: "has correct name",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				if tool.Name != "analyze_entity" {
					t.Errorf("tool.Name = %q, want %q", tool.Name, "analyze_entity")
				}
			},
		},
		{
			name: "has description",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				if tool.Description == "" {
					t.Error("tool.Description is empty, want non-empty")
				}
			},
		},
		{
			name: "has object schema type",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				if tool.InputSchema.Type != testSchemaTypeObject {
					t.Errorf("tool.InputSchema.Type = %q, want %q", tool.InputSchema.Type, testSchemaTypeObject)
				}
			},
		},
		{
			name: "requires entity_id",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				found := false
				for _, req := range tool.InputSchema.Required {
					if req == "entity_id" {
						found = true
						break
					}
				}
				if !found {
					t.Error("entity_id not in required fields")
				}
			},
		},
		{
			name: "has include_history property",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				if _, ok := tool.InputSchema.Properties["include_history"]; !ok {
					t.Error("include_history property missing")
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

func TestAnalysisHandlers_getEntityDependenciesTool(t *testing.T) {
	t.Parallel()

	h := NewAnalysisHandlers()
	tool := h.getEntityDependenciesTool()

	tests := []struct {
		name      string
		checkFunc func(t *testing.T, tool mcp.Tool)
	}{
		{
			name: "has correct name",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				if tool.Name != "get_entity_dependencies" {
					t.Errorf("tool.Name = %q, want %q", tool.Name, "get_entity_dependencies")
				}
			},
		},
		{
			name: "has description",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				if tool.Description == "" {
					t.Error("tool.Description is empty, want non-empty")
				}
			},
		},
		{
			name: "requires entity_id",
			checkFunc: func(t *testing.T, tool mcp.Tool) {
				t.Helper()
				found := false
				for _, req := range tool.InputSchema.Required {
					if req == "entity_id" {
						found = true
						break
					}
				}
				if !found {
					t.Error("entity_id not in required fields")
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

func TestAnalysisHandlers_handleAnalyzeEntity(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		args         map[string]any
		client       *mockAnalysisClient
		wantContains string
		wantError    bool
	}{
		{
			name: "success json format",
			args: map[string]any{
				"entity_id": "light.living_room",
				"format":    "json",
			},
			client: &mockAnalysisClient{
				GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   "light.living_room",
						State:      "on",
						Attributes: map[string]any{"friendly_name": "Living Room Light"},
					}, nil
				},
			},
			wantContains: "light.living_room",
			wantError:    false,
		},
		{
			name: "success with history json format",
			args: map[string]any{
				"entity_id":       "light.living_room",
				"include_history": true,
				"format":          "json",
			},
			client: &mockAnalysisClient{
				GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   "light.living_room",
						State:      "on",
						Attributes: map[string]any{"friendly_name": "Living Room Light"},
					}, nil
				},
				GetHistoryFn: func(_ context.Context, _ []string, _, _ time.Time, _ homeassistant.HistoryOptions) (map[string][]homeassistant.HistoryEntry, error) {
					return map[string][]homeassistant.HistoryEntry{
						"light.living_room": {
							{State: "on", LastChanged: 1704067200},
							{State: "off", LastChanged: 1704063600},
						},
					}, nil
				},
			},
			wantContains: "history",
			wantError:    false,
		},
		{
			name: "success natural format default",
			args: map[string]any{
				"entity_id": "light.living_room",
			},
			client: &mockAnalysisClient{
				GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   "light.living_room",
						State:      "on",
						Attributes: map[string]any{"friendly_name": "Living Room Light"},
					}, nil
				},
			},
			wantContains: "light.living_room",
			wantError:    false,
		},
		{
			name: "success natural format explicit",
			args: map[string]any{
				"entity_id": "light.living_room",
				"format":    "natural",
			},
			client: &mockAnalysisClient{
				GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   "light.living_room",
						State:      "on",
						Attributes: map[string]any{"friendly_name": "Living Room Light"},
					}, nil
				},
			},
			wantContains: "Living Room Light",
			wantError:    false,
		},
		{
			name: "success natural with references",
			args: map[string]any{
				"entity_id": "light.kitchen",
				"format":    "natural",
			},
			client: &mockAnalysisClient{
				GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   "light.kitchen",
						State:      "off",
						Attributes: map[string]any{"friendly_name": "Kitchen Light"},
					}, nil
				},
				ListAutomationsFn: func(_ context.Context) ([]homeassistant.Automation, error) {
					return []homeassistant.Automation{
						{
							EntityID:     "automation.kitchen_motion",
							FriendlyName: "Kitchen Motion",
							State:        "on",
						},
					}, nil
				},
				GetAutomationFn: func(_ context.Context, automationID string) (*homeassistant.Automation, error) {
					if automationID == "kitchen_motion" {
						return &homeassistant.Automation{
							EntityID:     "automation.kitchen_motion",
							FriendlyName: "Kitchen Motion",
							State:        "on",
							Config: &homeassistant.AutomationConfig{
								Triggers: []any{
									map[string]any{"entity_id": "light.kitchen"},
								},
							},
						}, nil
					}
					return nil, errors.New("not found")
				},
				ListScriptsFn: func(_ context.Context) ([]homeassistant.Entity, error) {
					return []homeassistant.Entity{}, nil
				},
				ListScenesFn: func(_ context.Context) ([]homeassistant.Entity, error) {
					return []homeassistant.Entity{}, nil
				},
				GetStatesFn: func(_ context.Context) ([]homeassistant.Entity, error) {
					return []homeassistant.Entity{}, nil
				},
			},
			wantContains: "References",
			wantError:    false,
		},
		{
			name:         "missing entity_id",
			args:         map[string]any{"format": "json"},
			client:       &mockAnalysisClient{},
			wantContains: "entity_id is required",
			wantError:    true,
		},
		{
			name: "empty entity_id",
			args: map[string]any{
				"entity_id": "",
				"format":    "json",
			},
			client:       &mockAnalysisClient{},
			wantContains: "entity_id is required",
			wantError:    true,
		},
		{
			name: "client error",
			args: map[string]any{
				"entity_id": "light.living_room",
				"format":    "json",
			},
			client: &mockAnalysisClient{
				GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return nil, errors.New("entity not found")
				},
			},
			wantContains: "error getting entity state",
			wantError:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := NewAnalysisHandlers()
			result, err := h.handleAnalyzeEntity(context.Background(), tt.client, tt.args)

			if err != nil {
				t.Errorf("handleAnalyzeEntity() returned error: %v", err)
				return
			}

			if result == nil {
				t.Fatal("handleAnalyzeEntity() returned nil result")
			}

			if result.IsError != tt.wantError {
				t.Errorf("handleAnalyzeEntity() IsError = %v, want %v", result.IsError, tt.wantError)
			}

			if len(result.Content) == 0 {
				t.Fatal("handleAnalyzeEntity() returned empty content")
			}

			text := result.Content[0].Text
			if !strings.Contains(text, tt.wantContains) {
				t.Errorf("handleAnalyzeEntity() result = %q, want to contain %q", text, tt.wantContains)
			}
		})
	}
}

func TestRegisterAnalysisTools(t *testing.T) {
	t.Parallel()

	registry := mcp.NewRegistry()
	RegisterAnalysisTools(registry, NewConfigLoader())

	tools := registry.ListTools()
	if len(tools) != 2 {
		t.Errorf("RegisterAnalysisTools() registered %d tools, want 2", len(tools))
	}
}

func TestAnalysisHandlers_handleAnalyzeEntity_withRegistry(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		args         map[string]any
		client       *mockAnalysisClient
		wantContains []string
	}{
		{
			name: "natural format includes registry section",
			args: map[string]any{
				"entity_id": "light.living_room",
				"format":    "natural",
			},
			client: &mockAnalysisClient{
				GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   "light.living_room",
						State:      "on",
						Attributes: map[string]any{"friendly_name": "Living Room Light"},
					}, nil
				},
				GetEntityRegistryFn: func(_ context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{
							EntityID: "light.living_room",
							Platform: "hue",
							DeviceID: "dev1",
							AreaID:   "living_room",
						},
					}, nil
				},
				GetDeviceRegistryFn: func(_ context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{
						{ID: "dev1", Name: "Hue Bulb", Manufacturer: "Signify", Model: "LCA001"},
					}, nil
				},
				GetAreaRegistryFn: func(_ context.Context) ([]homeassistant.AreaRegistryEntry, error) {
					return []homeassistant.AreaRegistryEntry{
						{AreaID: "living_room", Name: "Living Room"},
					}, nil
				},
			},
			wantContains: []string{"Platform:", "Area:", "Device:"},
		},
		{
			name: "json format includes registry field",
			args: map[string]any{
				"entity_id": "light.living_room",
				"format":    "json",
			},
			client: &mockAnalysisClient{
				GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   "light.living_room",
						State:      "on",
						Attributes: map[string]any{},
					}, nil
				},
				GetEntityRegistryFn: func(_ context.Context) ([]homeassistant.EntityRegistryEntry, error) {
					return []homeassistant.EntityRegistryEntry{
						{EntityID: "light.living_room", Platform: "hue"},
					}, nil
				},
			},
			wantContains: []string{`"registry"`, `"platform"`},
		},
		{
			name: "no registry entry results in no registry section",
			args: map[string]any{
				"entity_id": "light.virtual",
				"format":    "natural",
			},
			client: &mockAnalysisClient{
				GetStateFn: func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return &homeassistant.Entity{
						EntityID:   "light.virtual",
						State:      "on",
						Attributes: map[string]any{},
					}, nil
				},
			},
			wantContains: []string{"light.virtual"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := NewAnalysisHandlers()
			result, err := h.handleAnalyzeEntity(context.Background(), tt.client, tt.args)
			if err != nil {
				t.Fatalf("handleAnalyzeEntity() returned error: %v", err)
			}
			if result == nil || len(result.Content) == 0 {
				t.Fatal("handleAnalyzeEntity() returned nil/empty result")
			}

			text := result.Content[0].Text
			for _, want := range tt.wantContains {
				if !strings.Contains(text, want) {
					t.Errorf("output missing %q, got:\n%s", want, text)
				}
			}
		})
	}
}
