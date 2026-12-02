package handlers

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

func TestDeviceManageHandlers_RegisterTools(t *testing.T) {
	t.Parallel()

	registry := mcp.NewRegistry()
	handler := NewDeviceManageHandlers()

	handler.RegisterTools(registry)

	tools := registry.ListTools()
	if len(tools) != 1 {
		t.Errorf("expected 1 tool, got %d", len(tools))
	}

	if tools[0].Name != "manage_device" {
		t.Errorf("expected tool 'manage_device', got '%s'", tools[0].Name)
	}
}

func TestManageDevice_Schema(t *testing.T) {
	t.Parallel()

	handler := NewDeviceManageHandlers()
	tool := handler.manageDeviceTool()

	if tool.Name != "manage_device" {
		t.Errorf("expected tool name 'manage_device', got '%s'", tool.Name)
	}

	// Verify action enum has 3 values: get, update, delete
	actionProp, ok := tool.InputSchema.Properties["action"]
	if !ok {
		t.Fatal("expected 'action' property in schema")
	}
	if len(actionProp.Enum) != 3 {
		t.Errorf("expected 3 action enum values, got %d", len(actionProp.Enum))
	}

	expectedActions := []string{"get", "update", "delete"}
	for _, expected := range expectedActions {
		found := false
		for _, enum := range actionProp.Enum {
			if enum == expected {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected action '%s' not found in enum", expected)
		}
	}

	// Verify format enum
	formatProp, ok := tool.InputSchema.Properties["format"]
	if !ok {
		t.Fatal("expected 'format' property in schema")
	}
	if len(formatProp.Enum) != 2 {
		t.Errorf("expected 2 format enum values, got %d", len(formatProp.Enum))
	}

	// Verify Required field contains "action"
	if len(tool.InputSchema.Required) == 0 {
		t.Error("expected Required field to contain action")
	}
	foundAction := false
	for _, req := range tool.InputSchema.Required {
		if req == "action" {
			foundAction = true
			break
		}
	}
	if !foundAction {
		t.Error("expected 'action' in Required field")
	}

	// Verify disabled_by enum has 2 values
	disabledByProp, ok := tool.InputSchema.Properties["disabled_by"]
	if !ok {
		t.Fatal("expected 'disabled_by' property in schema")
	}
	if len(disabledByProp.Enum) != 2 {
		t.Errorf("expected 2 disabled_by enum values, got %d", len(disabledByProp.Enum))
	}

	// Verify dry_run (delete preview) is a boolean
	dryRunProp, ok := tool.InputSchema.Properties["dry_run"]
	if !ok {
		t.Fatal("expected 'dry_run' property in schema")
	}
	if dryRunProp.Type != "boolean" {
		t.Errorf("expected dry_run type boolean, got %q", dryRunProp.Type)
	}

	// Verify required properties count
	if len(tool.InputSchema.Properties) < 6 {
		t.Errorf("expected at least 6 properties in schema, got %d", len(tool.InputSchema.Properties))
	}
}

func TestHandleManageDevice(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name        string
		args        map[string]any
		setupMock   func(*UniversalMockClient)
		wantErr     bool
		wantIsError bool
		wantContain string
	}

	tests := []testCase{
		// =========================
		// Get Action Tests
		// =========================
		{
			name: "get - found with natural format",
			args: map[string]any{
				"action":    "get",
				"device_id": "abc123",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{
						{
							ID:           "abc123",
							Name:         "Living Room Hub",
							Manufacturer: "Philips",
							Model:        "Hue Bridge",
							AreaID:       "living_room",
							NameByUser:   "My Hub",
							Labels:       []string{"smart", "hub"},
						},
					}, nil
				}
			},
			wantContain: "Living Room Hub",
		},
		{
			name: "get - found with json format",
			args: map[string]any{
				"action":    "get",
				"device_id": "abc123",
				"format":    "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{
						{
							ID:           "abc123",
							Name:         "Living Room Hub",
							Manufacturer: "Philips",
						},
					}, nil
				}
			},
			wantContain: `"id":"abc123"`,
		},
		{
			name: "get - not found",
			args: map[string]any{
				"action":    "get",
				"device_id": "nonexistent",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{}, nil
				}
			},
			wantIsError: true,
			wantContain: "not found",
		},
		{
			name: "get - missing device_id",
			args: map[string]any{
				"action": "get",
			},
			wantIsError: true,
			wantContain: "device_id is required",
		},
		{
			name: "get - API error",
			args: map[string]any{
				"action":    "get",
				"device_id": "abc123",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return nil, errors.New("API connection failed")
				}
			},
			wantErr: true,
		},

		// =========================
		// Update Action Tests
		// =========================
		{
			name: "update - name_by_user",
			args: map[string]any{
				"action":       "update",
				"device_id":    "abc123",
				"name_by_user": "My Custom Name",
			},
			setupMock: func(m *UniversalMockClient) {
				m.UpdateDeviceRegistryEntryFn = func(_ context.Context, deviceID string, config homeassistant.DeviceRegistryUpdateConfig) (*homeassistant.DeviceRegistryEntry, error) {
					if deviceID != "abc123" {
						t.Errorf("expected device_id 'abc123', got '%s'", deviceID)
					}
					if config.NameByUser == nil || *config.NameByUser != "My Custom Name" {
						t.Error("expected name_by_user to be 'My Custom Name'")
					}
					return &homeassistant.DeviceRegistryEntry{
						ID:         deviceID,
						NameByUser: "My Custom Name",
					}, nil
				}
			},
			wantContain: "My Custom Name",
		},
		{
			name: "update - area_id",
			args: map[string]any{
				"action":    "update",
				"device_id": "abc123",
				"area_id":   "bedroom",
			},
			setupMock: func(m *UniversalMockClient) {
				m.UpdateDeviceRegistryEntryFn = func(_ context.Context, _ string, config homeassistant.DeviceRegistryUpdateConfig) (*homeassistant.DeviceRegistryEntry, error) {
					if config.AreaID == nil || *config.AreaID != "bedroom" {
						t.Error("expected area_id to be 'bedroom'")
					}
					return &homeassistant.DeviceRegistryEntry{
						ID:     "abc123",
						AreaID: "bedroom",
					}, nil
				}
			},
			wantContain: "bedroom",
		},
		{
			name: "update - disable",
			args: map[string]any{
				"action":      "update",
				"device_id":   "abc123",
				"disabled_by": "user",
			},
			setupMock: func(m *UniversalMockClient) {
				m.UpdateDeviceRegistryEntryFn = func(_ context.Context, _ string, config homeassistant.DeviceRegistryUpdateConfig) (*homeassistant.DeviceRegistryEntry, error) {
					if config.DisabledBy == nil || *config.DisabledBy != "user" {
						t.Error("expected disabled_by to be 'user'")
					}
					return &homeassistant.DeviceRegistryEntry{
						ID:         "abc123",
						DisabledBy: "user",
					}, nil
				}
			},
			wantContain: "user",
		},
		{
			name: "update - enable (none maps to empty string)",
			args: map[string]any{
				"action":      "update",
				"device_id":   "abc123",
				"disabled_by": "none",
			},
			setupMock: func(m *UniversalMockClient) {
				m.UpdateDeviceRegistryEntryFn = func(_ context.Context, _ string, config homeassistant.DeviceRegistryUpdateConfig) (*homeassistant.DeviceRegistryEntry, error) {
					if config.DisabledBy == nil || *config.DisabledBy != "" {
						t.Error("expected disabled_by to be empty string (mapped from 'none')")
					}
					return &homeassistant.DeviceRegistryEntry{
						ID:         "abc123",
						DisabledBy: "",
					}, nil
				}
			},
			wantContain: "updated successfully",
		},
		{
			// Issue #264: an explicit empty string means "no change" - it must be
			// omitted from the update so HA's enum validation never sees "".
			name: "update - empty string disabled_by is omitted",
			args: map[string]any{
				"action":       "update",
				"device_id":    "abc123",
				"name_by_user": "Renamed",
				"disabled_by":  "",
			},
			setupMock: func(m *UniversalMockClient) {
				m.UpdateDeviceRegistryEntryFn = func(_ context.Context, _ string, config homeassistant.DeviceRegistryUpdateConfig) (*homeassistant.DeviceRegistryEntry, error) {
					if config.DisabledBy != nil {
						t.Errorf("expected disabled_by to be omitted, got %q", *config.DisabledBy)
					}
					if config.NameByUser == nil || *config.NameByUser != "Renamed" {
						t.Error("expected name_by_user to be 'Renamed'")
					}
					return &homeassistant.DeviceRegistryEntry{
						ID:         "abc123",
						NameByUser: "Renamed",
					}, nil
				}
			},
			wantContain: "updated successfully",
		},
		{
			// Issue #429: an empty string clears name_by_user / area_id. The handler
			// must forward it as a non-nil pointer to "" (the client sends JSON null).
			name: "update - empty name_by_user and area_id reach client as clear sentinel",
			args: map[string]any{
				"action":       "update",
				"device_id":    "abc123",
				"name_by_user": "",
				"area_id":      "",
			},
			setupMock: func(m *UniversalMockClient) {
				m.UpdateDeviceRegistryEntryFn = func(_ context.Context, _ string, config homeassistant.DeviceRegistryUpdateConfig) (*homeassistant.DeviceRegistryEntry, error) {
					if config.NameByUser == nil || *config.NameByUser != "" {
						t.Errorf("expected name_by_user to be a pointer to \"\", got %v", config.NameByUser)
					}
					if config.AreaID == nil || *config.AreaID != "" {
						t.Errorf("expected area_id to be a pointer to \"\", got %v", config.AreaID)
					}
					return &homeassistant.DeviceRegistryEntry{ID: "abc123"}, nil
				}
			},
			wantContain: "updated successfully",
		},
		{
			name: "update - labels with replace mode",
			args: map[string]any{
				"action":     "update",
				"device_id":  "abc123",
				"labels":     []any{"smart", "hub"},
				"label_mode": arrayModeReplace,
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetLabelRegistryFn = func(context.Context) ([]homeassistant.LabelRegistryEntry, error) {
					return []homeassistant.LabelRegistryEntry{{LabelID: "smart"}, {LabelID: "hub"}}, nil
				}
				m.UpdateDeviceRegistryEntryFn = func(_ context.Context, _ string, config homeassistant.DeviceRegistryUpdateConfig) (*homeassistant.DeviceRegistryEntry, error) {
					if len(config.Labels) != 2 || config.Labels[0] != "smart" || config.Labels[1] != "hub" {
						t.Errorf("expected labels ['smart', 'hub'], got %v", config.Labels)
					}
					return &homeassistant.DeviceRegistryEntry{
						ID:     "abc123",
						Labels: config.Labels,
					}, nil
				}
			},
			wantContain: "smart",
		},
		{
			name: "update - missing device_id",
			args: map[string]any{
				"action":       "update",
				"name_by_user": "New Name",
			},
			wantIsError: true,
			wantContain: "device_id is required",
		},
		{
			name: "update - no fields provided",
			args: map[string]any{
				"action":    "update",
				"device_id": "abc123",
			},
			wantIsError: true,
			wantContain: "at least one field",
		},
		{
			name: "update - API error",
			args: map[string]any{
				"action":       "update",
				"device_id":    "abc123",
				"name_by_user": "New Name",
			},
			setupMock: func(m *UniversalMockClient) {
				m.UpdateDeviceRegistryEntryFn = func(context.Context, string, homeassistant.DeviceRegistryUpdateConfig) (*homeassistant.DeviceRegistryEntry, error) {
					return nil, errors.New("API connection failed")
				}
			},
			wantErr: true,
		},
		{
			name: "update - json format",
			args: map[string]any{
				"action":       "update",
				"device_id":    "abc123",
				"name_by_user": "New Name",
				"format":       "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.UpdateDeviceRegistryEntryFn = func(context.Context, string, homeassistant.DeviceRegistryUpdateConfig) (*homeassistant.DeviceRegistryEntry, error) {
					return &homeassistant.DeviceRegistryEntry{
						ID:         "abc123",
						NameByUser: "New Name",
					}, nil
				}
			},
			wantContain: `"id":"abc123"`,
		},

		// =========================
		// Label Mode Tests
		// =========================
		{
			name: "update - labels with add mode merges with existing",
			args: map[string]any{
				"action":     "update",
				"device_id":  "abc123",
				"labels":     []any{"new_label"},
				"label_mode": arrayModeAdd,
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{
						{ID: "abc123", Labels: []string{"existing_label"}},
					}, nil
				}
				m.GetLabelRegistryFn = func(context.Context) ([]homeassistant.LabelRegistryEntry, error) {
					return []homeassistant.LabelRegistryEntry{{LabelID: "new_label"}, {LabelID: "existing_label"}}, nil
				}
				m.UpdateDeviceRegistryEntryFn = func(_ context.Context, _ string, config homeassistant.DeviceRegistryUpdateConfig) (*homeassistant.DeviceRegistryEntry, error) {
					if len(config.Labels) != 2 {
						t.Errorf("expected 2 labels after add, got %v", config.Labels)
					}
					return &homeassistant.DeviceRegistryEntry{ID: "abc123", Labels: config.Labels}, nil
				}
			},
			wantContain: "existing_label",
		},
		{
			name: "update - labels with remove mode removes specified",
			args: map[string]any{
				"action":     "update",
				"device_id":  "abc123",
				"labels":     []any{"remove_me"},
				"label_mode": arrayModeRemove,
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{
						{ID: "abc123", Labels: []string{"keep_me", "remove_me"}},
					}, nil
				}
				m.UpdateDeviceRegistryEntryFn = func(_ context.Context, _ string, config homeassistant.DeviceRegistryUpdateConfig) (*homeassistant.DeviceRegistryEntry, error) {
					if len(config.Labels) != 1 || config.Labels[0] != "keep_me" {
						t.Errorf("expected [keep_me] after remove, got %v", config.Labels)
					}
					return &homeassistant.DeviceRegistryEntry{ID: "abc123", Labels: config.Labels}, nil
				}
			},
			wantContain: "keep_me",
		},
		{
			name: "update - unknown label rejected",
			args: map[string]any{
				"action":     "update",
				"device_id":  "abc123",
				"labels":     []any{"not_a_real_label"},
				"label_mode": arrayModeReplace,
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetLabelRegistryFn = func(context.Context) ([]homeassistant.LabelRegistryEntry, error) {
					return []homeassistant.LabelRegistryEntry{{LabelID: "smart"}}, nil
				}
			},
			wantIsError: true,
			wantContain: "unknown label(s)",
		},
		// =========================
		// Delete Action Tests
		// =========================
		{
			name: "delete - success natural format",
			args: map[string]any{
				"action":    "delete",
				"device_id": "abc123",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(_ context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{
						{ID: "abc123", Name: "Test Device", ConfigEntries: []string{"entry1"}},
					}, nil
				}
				m.GetConfigEntriesFn = func(_ context.Context, _ string) ([]homeassistant.ConfigEntryFull, error) {
					return []homeassistant.ConfigEntryFull{
						{EntryID: "entry1", Domain: "test_integration", SupportsRemoveDevice: true},
					}, nil
				}
				m.RemoveDeviceConfigEntryFn = func(_ context.Context, deviceID, _ string) error {
					if deviceID != "abc123" {
						t.Errorf("expected device_id 'abc123', got '%s'", deviceID)
					}
					return nil
				}
			},
			wantContain: "deleted from registry",
		},
		{
			name: "delete - success json format",
			args: map[string]any{
				"action":    "delete",
				"device_id": "abc123",
				"format":    "json",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(_ context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{
						{ID: "abc123", Name: "Test Device", ConfigEntries: []string{"entry1"}},
					}, nil
				}
				m.GetConfigEntriesFn = func(_ context.Context, _ string) ([]homeassistant.ConfigEntryFull, error) {
					return []homeassistant.ConfigEntryFull{
						{EntryID: "entry1", Domain: "test_integration", SupportsRemoveDevice: true},
					}, nil
				}
				m.RemoveDeviceConfigEntryFn = func(context.Context, string, string) error {
					return nil
				}
			},
			wantContain: `"deleted":true`,
		},
		{
			name: "delete - missing device_id",
			args: map[string]any{
				"action": "delete",
			},
			wantIsError: true,
			wantContain: "device_id is required",
		},
		{
			name: "delete - device not found",
			args: map[string]any{
				"action":    "delete",
				"device_id": "nonexistent",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(_ context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{}, nil
				}
			},
			wantIsError: true,
			wantContain: "not found",
		},
		{
			name: "delete - unsupported removal",
			args: map[string]any{
				"action":    "delete",
				"device_id": "abc123",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(_ context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{
						{ID: "abc123", Name: "Test Device", ConfigEntries: []string{"entry1"}},
					}, nil
				}
				m.GetConfigEntriesFn = func(_ context.Context, _ string) ([]homeassistant.ConfigEntryFull, error) {
					return []homeassistant.ConfigEntryFull{
						{EntryID: "entry1", Domain: "test_integration", SupportsRemoveDevice: false},
					}, nil
				}
			},
			wantIsError: true,
			wantContain: "does not support device removal",
		},
		{
			// Issue #403: a refused delete names a way forward. The original
			// error text stays first.
			name: "delete - refused with only-device hint",
			args: map[string]any{
				"action":    "delete",
				"device_id": "abc123",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(_ context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{
						{ID: "abc123", Name: "Phone", ConfigEntries: []string{"entry1"}},
					}, nil
				}
				m.GetConfigEntriesFn = func(_ context.Context, _ string) ([]homeassistant.ConfigEntryFull, error) {
					return []homeassistant.ConfigEntryFull{
						{EntryID: "entry1", Domain: "mobile_app", SupportsRemoveDevice: false},
					}, nil
				}
			},
			wantIsError: true,
			wantContain: "failed to delete device 'abc123': integration mobile_app does not support device removal; " +
				"this device is the only device of config entry entry1 (mobile_app); " +
				"remove it with manage_config_entry(action='delete', entry_id='entry1')",
		},
		{
			// Pre-flight: with entries [supports, refuses] nothing may be removed,
			// otherwise the device is left half-deleted.
			name: "delete - partial support removes nothing",
			args: map[string]any{
				"action":    "delete",
				"device_id": "abc123",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(_ context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return []homeassistant.DeviceRegistryEntry{
						{ID: "abc123", ConfigEntries: []string{"entry_ok", "entry_no"}},
					}, nil
				}
				m.GetConfigEntriesFn = func(_ context.Context, _ string) ([]homeassistant.ConfigEntryFull, error) {
					return []homeassistant.ConfigEntryFull{
						{EntryID: "entry_ok", Domain: "hue", SupportsRemoveDevice: true},
						{EntryID: "entry_no", Domain: "mobile_app", SupportsRemoveDevice: false},
					}, nil
				}
				m.RemoveDeviceConfigEntryFn = func(_ context.Context, _, ceID string) error {
					t.Errorf("RemoveDeviceConfigEntry must not be called when any entry refuses removal (called for %s)", ceID)
					return nil
				}
			},
			wantIsError: true,
			wantContain: "integration mobile_app does not support device removal",
		},
		{
			name: "delete - API error fetching registry",
			args: map[string]any{
				"action":    "delete",
				"device_id": "abc123",
			},
			setupMock: func(m *UniversalMockClient) {
				m.GetDeviceRegistryFn = func(context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return nil, errors.New("API connection failed")
				}
			},
			wantErr: true,
		},

		// =========================
		// Invalid Action Tests
		// =========================
		{
			name: "invalid action",
			args: map[string]any{
				"action": "invalid",
			},
			wantIsError: true,
			wantContain: "unsupported action",
		},
		{
			name:        "missing action",
			args:        map[string]any{},
			wantIsError: true,
			wantContain: "action is required",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			mock := &UniversalMockClient{}
			if tc.setupMock != nil {
				tc.setupMock(mock)
			}

			handler := NewDeviceManageHandlers()
			result, err := handler.handleManageDevice(context.Background(), mock, tc.args)

			if tc.wantErr {
				if err == nil {
					t.Error("expected error, got nil")
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if result == nil || len(result.Content) == 0 {
				t.Fatal("expected result with content")
			}

			if result.IsError != tc.wantIsError {
				t.Errorf("result.IsError = %v, want %v", result.IsError, tc.wantIsError)
			}

			resultText := result.Content[0].Text
			if tc.wantContain != "" && !strings.Contains(resultText, tc.wantContain) {
				t.Errorf("expected result to contain '%s', got: %s", tc.wantContain, resultText)
			}
		})
	}
}

// TestHandleManageDevice_LabelWarningPropagation regression-covers the adversarial-review
// findings on issue #242's label guard: a registry-fetch failure must proceed with a WARNING
// content block (not silent success), and a malformed labels element must be refused before
// any write - never silently dropped into a zero-length slice that could wipe existing labels.
func TestHandleManageDevice_LabelWarningPropagation(t *testing.T) {
	t.Parallel()

	t.Run("update - registry fetch error still writes but appends a WARNING block", func(t *testing.T) {
		t.Parallel()
		mock := &UniversalMockClient{
			GetLabelRegistryFn: func(context.Context) ([]homeassistant.LabelRegistryEntry, error) {
				return nil, errors.New("registry unavailable")
			},
			UpdateDeviceRegistryEntryFn: func(_ context.Context, _ string, config homeassistant.DeviceRegistryUpdateConfig) (*homeassistant.DeviceRegistryEntry, error) {
				if len(config.Labels) != 1 || config.Labels[0] != "whatever" {
					t.Errorf("expected labels to still be applied despite registry fetch failure, got %v", config.Labels)
				}
				return &homeassistant.DeviceRegistryEntry{ID: "abc123", Labels: config.Labels}, nil
			},
		}
		handler := NewDeviceManageHandlers()

		result, err := handler.handleManageDevice(context.Background(), mock, map[string]any{
			"action":     "update",
			"device_id":  "abc123",
			"labels":     []any{"whatever"},
			"label_mode": arrayModeReplace,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.IsError {
			t.Fatalf("expected success, got error result: %v", result)
		}
		if len(result.Content) < 2 || !strings.Contains(result.Content[len(result.Content)-1].Text, "WARNING:") {
			t.Fatalf("expected a WARNING content block, got: %+v", result.Content)
		}
	})

	t.Run("update - malformed labels argument is refused before any write", func(t *testing.T) {
		t.Parallel()
		mock := &UniversalMockClient{
			UpdateDeviceRegistryEntryFn: func(context.Context, string, homeassistant.DeviceRegistryUpdateConfig) (*homeassistant.DeviceRegistryEntry, error) {
				t.Fatal("UpdateDeviceRegistryEntry must not be called when labels is malformed")
				return nil, nil
			},
		}
		handler := NewDeviceManageHandlers()

		result, err := handler.handleManageDevice(context.Background(), mock, map[string]any{
			"action":     "update",
			"device_id":  "abc123",
			"labels":     []any{"ok", 42},
			"label_mode": arrayModeReplace,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !result.IsError || !strings.Contains(result.Content[0].Text, "labels[1]") {
			t.Fatalf("expected a refusal naming the malformed element, got: %+v", result)
		}
	})
}
