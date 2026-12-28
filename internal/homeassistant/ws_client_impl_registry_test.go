package homeassistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestWSClientImpl_GetEntityRegistry(t *testing.T) {
	t.Parallel()

	registryEntries := []EntityRegistryEntry{
		{EntityID: "light.living_room", Platform: "hue", DeviceID: "device1"},
		{EntityID: "sensor.temp", Platform: "mqtt", DeviceID: "device2"},
	}

	impl := newWSClientImplWithSender(&mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			if cmdType != "config/entity_registry/list" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			return makeWSResultMsg(registryEntries), nil
		},
	})

	ctx := context.Background()
	entries, err := impl.GetEntityRegistry(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(entries) != 2 {
		t.Errorf("got %d entries, want 2", len(entries))
	}

	if diff := cmp.Diff(registryEntries, entries); diff != "" {
		t.Errorf("entries mismatch (-want +got):\n%s", diff)
	}
}

// TestWSClientImpl_GetEntityRegistryEntry verifies the single-entity variant sends
// "config/entity_registry/get" with the entity_id param and unmarshals a single entry.
func TestWSClientImpl_GetEntityRegistryEntry(t *testing.T) {
	t.Parallel()

	wantEntry := EntityRegistryEntry{EntityID: "automation.morning_routine", UniqueID: "1700000000001"}

	impl := newWSClientImplWithSender(&mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "config/entity_registry/get" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			if params["entity_id"] != "automation.morning_routine" {
				t.Errorf("params[entity_id] = %v, want %q", params["entity_id"], "automation.morning_routine")
			}
			return makeWSResultMsg(wantEntry), nil
		},
	})

	ctx := context.Background()
	entry, err := impl.GetEntityRegistryEntry(ctx, "automation.morning_routine")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if diff := cmp.Diff(&wantEntry, entry); diff != "" {
		t.Errorf("entry mismatch (-want +got):\n%s", diff)
	}
}

// TestWSClientImpl_GetEntityRegistryEntry_Error verifies a transport error is wrapped and
// propagated, not swallowed into a nil entry.
func TestWSClientImpl_GetEntityRegistryEntry_Error(t *testing.T) {
	t.Parallel()

	impl := newWSClientImplWithSender(&mockWSClientSender{
		sendCommandFunc: func(context.Context, string, map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("entity not found")
		},
	})

	entry, err := impl.GetEntityRegistryEntry(context.Background(), "automation.nonexistent")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if entry != nil {
		t.Errorf("expected nil entry on error, got: %+v", entry)
	}
}

func TestWSClientImpl_GetDeviceRegistry(t *testing.T) {
	t.Parallel()

	deviceEntries := []DeviceRegistryEntry{
		{ID: "device1", Name: "Living Room Hub", Manufacturer: "Philips"},
		{ID: "device2", Name: "Temperature Sensor", Manufacturer: "Xiaomi"},
	}

	impl := newWSClientImplWithSender(&mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			if cmdType != "config/device_registry/list" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			return makeWSResultMsg(deviceEntries), nil
		},
	})

	ctx := context.Background()
	entries, err := impl.GetDeviceRegistry(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(entries) != 2 {
		t.Errorf("got %d entries, want 2", len(entries))
	}
}

func TestWSClientImpl_GetAreaRegistry(t *testing.T) {
	t.Parallel()

	areaEntries := []AreaRegistryEntry{
		{AreaID: "area1", Name: "Living Room"},
		{AreaID: "area2", Name: "Kitchen"},
	}

	impl := newWSClientImplWithSender(&mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			if cmdType != "config/area_registry/list" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			return makeWSResultMsg(areaEntries), nil
		},
	})

	ctx := context.Background()
	entries, err := impl.GetAreaRegistry(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(entries) != 2 {
		t.Errorf("got %d entries, want 2", len(entries))
	}
}

// TestWSClientImpl_ZonePersonCommands guards the exact WebSocket command
// strings for the zone and person collection APIs against the real
// wsClientImpl (not a test re-implementation). Home Assistant registers these
// under the bare domain prefix (zone/list, person/list, ...) via its
// collection helper - NOT under config/ like the entity/device/area
// registries. A regression to a config/-prefixed command fails against every
// HA version with unknown_command, so this runs in normal CI without a live
// Home Assistant.
func TestWSClientImpl_ZonePersonCommands(t *testing.T) {
	t.Parallel()

	const (
		zoneID   = "home"
		personID = "abc123"
	)

	tests := []struct {
		name       string
		wantCmd    string
		wantParams map[string]any // subset that must be present; nil to skip
		mockResult any
		invoke     func(ctx context.Context, c *wsClientImpl) error
	}{
		{
			name:       "GetZones",
			wantCmd:    "zone/list",
			mockResult: []ZoneRegistryEntry{{ID: zoneID, Name: "Home"}},
			invoke: func(ctx context.Context, c *wsClientImpl) error {
				_, err := c.GetZones(ctx)
				return err
			},
		},
		{
			name:       "CreateZone",
			wantCmd:    "zone/create",
			mockResult: ZoneRegistryEntry{ID: zoneID, Name: "Home"},
			invoke: func(ctx context.Context, c *wsClientImpl) error {
				_, err := c.CreateZone(ctx, ZoneConfig{Name: "Home"})
				return err
			},
		},
		{
			name:       "UpdateZone",
			wantCmd:    "zone/update",
			wantParams: map[string]any{"zone_id": zoneID},
			mockResult: ZoneRegistryEntry{ID: zoneID, Name: "Home"},
			invoke: func(ctx context.Context, c *wsClientImpl) error {
				_, err := c.UpdateZone(ctx, zoneID, ZoneConfig{Name: "Home"})
				return err
			},
		},
		{
			name:       "DeleteZone",
			wantCmd:    "zone/delete",
			wantParams: map[string]any{"zone_id": zoneID},
			invoke: func(ctx context.Context, c *wsClientImpl) error {
				return c.DeleteZone(ctx, zoneID)
			},
		},
		{
			name:    "GetPersons",
			wantCmd: "person/list",
			// Home Assistant's person/list command returns an object with
			// separate "storage" and "config" (YAML) arrays, not a bare
			// list, unlike zone/list.
			mockResult: map[string]any{
				"storage": []PersonRegistryEntry{{ID: personID, Name: "Alice"}},
				"config":  []PersonRegistryEntry{},
			},
			invoke: func(ctx context.Context, c *wsClientImpl) error {
				_, err := c.GetPersons(ctx)
				return err
			},
		},
		{
			name:       "CreatePerson",
			wantCmd:    "person/create",
			mockResult: PersonRegistryEntry{ID: personID, Name: "Alice"},
			invoke: func(ctx context.Context, c *wsClientImpl) error {
				_, err := c.CreatePerson(ctx, PersonConfig{Name: "Alice"})
				return err
			},
		},
		{
			name:       "UpdatePerson",
			wantCmd:    "person/update",
			wantParams: map[string]any{"person_id": personID},
			mockResult: PersonRegistryEntry{ID: personID, Name: "Alice"},
			invoke: func(ctx context.Context, c *wsClientImpl) error {
				_, err := c.UpdatePerson(ctx, personID, PersonConfig{Name: "Alice"})
				return err
			},
		},
		{
			name:       "DeletePerson",
			wantCmd:    "person/delete",
			wantParams: map[string]any{"person_id": personID},
			invoke: func(ctx context.Context, c *wsClientImpl) error {
				return c.DeletePerson(ctx, personID)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var (
				gotCmd    string
				gotParams map[string]any
			)
			c := newWSClientImplWithSender(&mockWSClientSender{
				sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
					gotCmd = cmdType
					gotParams = params
					return makeWSResultMsg(tt.mockResult), nil
				},
			})

			if err := tt.invoke(context.Background(), c); err != nil {
				t.Fatalf("%s returned error: %v", tt.name, err)
			}

			if gotCmd != tt.wantCmd {
				t.Errorf("%s sent command %q, want %q (a config/-prefixed value is the regression)", tt.name, gotCmd, tt.wantCmd)
			}

			for k, want := range tt.wantParams {
				got, ok := gotParams[k]
				if !ok {
					t.Errorf("%s params missing %q", tt.name, k)
					continue
				}
				if got != want {
					t.Errorf("%s params[%q] = %v, want %v", tt.name, k, got, want)
				}
			}
		})
	}
}

// TestWSClientImpl_GetPersons_MergesStorageAndConfig guards against a second,
// distinct bug in the person WebSocket API discovered once the command
// prefix fix let requests actually reach Home Assistant: person/list uses a
// custom collection handler that responds with {"storage": [...], "config":
// [...]} - separating storage-managed persons from YAML-configured ones -
// unlike zone/list and the other collection APIs, which return a plain
// array. Naively unmarshalling the response into []PersonRegistryEntry fails
// with a JSON type error. GetPersons must merge both sources so YAML-defined
// persons are still visible to callers.
func TestWSClientImpl_GetPersons_MergesStorageAndConfig(t *testing.T) {
	t.Parallel()

	c := newWSClientImplWithSender(&mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return makeWSResultMsg(map[string]any{
				"storage": []PersonRegistryEntry{{ID: "storage1", Name: "Alice"}},
				"config":  []PersonRegistryEntry{{ID: "config1", Name: "Bob"}},
			}), nil
		},
	})

	entries, err := c.GetPersons(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2 (1 storage + 1 config): %+v", len(entries), entries)
	}

	var gotIDs []string
	for _, e := range entries {
		gotIDs = append(gotIDs, e.ID)
	}
	want := []string{"storage1", "config1"}
	if diff := cmp.Diff(want, gotIDs); diff != "" {
		t.Errorf("person IDs mismatch (-want +got):\n%s", diff)
	}
}

func TestWSClientImplWithSender_GetEntityRegistry(t *testing.T) {
	t.Parallel()

	entries := []EntityRegistryEntry{
		{EntityID: "light.test", Platform: "hue"},
	}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			if cmdType != "config/entity_registry/list" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			return makeWSResultMsg(entries), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	result, err := client.GetEntityRegistry(context.Background())

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 {
		t.Errorf("got %d entries, want 1", len(result))
	}
}

func TestWSClientImplWithSender_GetDeviceRegistry(t *testing.T) {
	t.Parallel()

	entries := []DeviceRegistryEntry{
		{ID: "device1", Name: "Test Device"},
	}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			if cmdType != "config/device_registry/list" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			return makeWSResultMsg(entries), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	result, err := client.GetDeviceRegistry(context.Background())

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 {
		t.Errorf("got %d entries, want 1", len(result))
	}
}

func TestWSClientImplWithSender_GetAreaRegistry(t *testing.T) {
	t.Parallel()

	entries := []AreaRegistryEntry{
		{AreaID: "area1", Name: "Living Room"},
	}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			if cmdType != "config/area_registry/list" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			return makeWSResultMsg(entries), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	result, err := client.GetAreaRegistry(context.Background())

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 {
		t.Errorf("got %d entries, want 1", len(result))
	}
}

func TestWSClientImplWithSender_GetEntityRegistry_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("registry error")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetEntityRegistry(context.Background())

	if err == nil || !strings.Contains(err.Error(), "get entity registry failed") {
		t.Errorf("expected get entity registry failed error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetEntityRegistry_UnmarshalError(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return &WSResultMessage{Success: true, Result: []byte("invalid")}, nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetEntityRegistry(context.Background())

	if err == nil || !strings.Contains(err.Error(), "failed to unmarshal") {
		t.Errorf("expected unmarshal error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetDeviceRegistry_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("registry error")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetDeviceRegistry(context.Background())

	if err == nil || !strings.Contains(err.Error(), "get device registry failed") {
		t.Errorf("expected get device registry failed error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetDeviceRegistry_UnmarshalError(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return &WSResultMessage{Success: true, Result: []byte("invalid")}, nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetDeviceRegistry(context.Background())

	if err == nil || !strings.Contains(err.Error(), "failed to unmarshal") {
		t.Errorf("expected unmarshal error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetAreaRegistry_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("registry error")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetAreaRegistry(context.Background())

	if err == nil || !strings.Contains(err.Error(), "get area registry failed") {
		t.Errorf("expected get area registry failed error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetAreaRegistry_UnmarshalError(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return &WSResultMessage{Success: true, Result: []byte("invalid")}, nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetAreaRegistry(context.Background())

	if err == nil || !strings.Contains(err.Error(), "failed to unmarshal") {
		t.Errorf("expected unmarshal error, got: %v", err)
	}
}

func TestWSClientImplWithSender_UpdateEntityRegistryEntry(t *testing.T) {
	t.Parallel()

	// Home Assistant wraps entity registry update responses in an "entity_entry" key.
	// This test verifies the unwrapping is correct and fields are populated.
	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "config/entity_registry/update" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			if params["entity_id"] != "light.living_room" {
				t.Errorf("unexpected entity_id: %v", params["entity_id"])
			}
			return makeWSResultMsg(map[string]any{
				"entity_entry": map[string]any{
					"entity_id": "light.living_room",
					"name":      "Updated Name",
					"platform":  "hue",
				},
			}), nil
		},
	}

	name := "Updated Name"
	client := newWSClientImplWithSender(mock)
	result, err := client.UpdateEntityRegistryEntry(context.Background(), "light.living_room", EntityRegistryUpdateConfig{
		Name: &name,
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.EntityID != "light.living_room" {
		t.Errorf("got EntityID %q, want %q", result.EntityID, "light.living_room")
	}
	if result.Name != "Updated Name" {
		t.Errorf("got Name %q, want %q", result.Name, "Updated Name")
	}
}

func TestWSClientImplWithSender_UpdateEntityRegistryEntry_Rename(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return makeWSResultMsg(map[string]any{
				"entity_entry": map[string]any{
					"entity_id": "light.main_room",
					"name":      "Main Room Light",
					"platform":  "hue",
				},
			}), nil
		},
	}

	newID := "light.main_room"
	client := newWSClientImplWithSender(mock)
	result, err := client.UpdateEntityRegistryEntry(context.Background(), "light.living_room", EntityRegistryUpdateConfig{
		NewEntityID: &newID,
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.EntityID != "light.main_room" {
		t.Errorf("got EntityID %q, want %q", result.EntityID, "light.main_room")
	}
}

func TestWSClientImplWithSender_UpdateEntityRegistryEntry_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("connection failed")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.UpdateEntityRegistryEntry(context.Background(), "light.living_room", EntityRegistryUpdateConfig{})

	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

// Issue #264: HA's entity/device registry update commands validate
// disabled_by/hidden_by with vol.Any(None, "user") - an empty string fails
// enum validation ("not a valid value at 'disabled_by'; Got ”") and rejects
// the whole update. The empty string is therefore the internal clear sentinel
// and must serialize as JSON null; an unset field must be omitted entirely.
func TestWSClientImplWithSender_UpdateEntityRegistryEntry_EnumFieldSerialization(t *testing.T) {
	t.Parallel()

	empty := ""
	user := "user"
	cases := []struct {
		name       string
		disabledBy *string
		hiddenBy   *string
		check      func(t *testing.T, params map[string]any)
	}{
		{
			name:       "empty string sentinel sends JSON null (clear)",
			disabledBy: &empty,
			hiddenBy:   &empty,
			check: func(t *testing.T, params map[string]any) {
				t.Helper()
				v, ok := params["disabled_by"]
				if !ok {
					t.Fatal("expected disabled_by key present with null value")
				}
				if v != nil {
					t.Errorf("expected disabled_by null, got %v", v)
				}
				v, ok = params["hidden_by"]
				if !ok {
					t.Fatal("expected hidden_by key present with null value")
				}
				if v != nil {
					t.Errorf("expected hidden_by null, got %v", v)
				}
			},
		},
		{
			name:       "explicit user value forwarded unchanged",
			disabledBy: &user,
			hiddenBy:   &user,
			check: func(t *testing.T, params map[string]any) {
				t.Helper()
				if params["disabled_by"] != "user" {
					t.Errorf("expected disabled_by 'user', got %v", params["disabled_by"])
				}
				if params["hidden_by"] != "user" {
					t.Errorf("expected hidden_by 'user', got %v", params["hidden_by"])
				}
			},
		},
		{
			name: "unset fields omitted entirely",
			check: func(t *testing.T, params map[string]any) {
				t.Helper()
				if _, ok := params["disabled_by"]; ok {
					t.Error("expected disabled_by key to be absent")
				}
				if _, ok := params["hidden_by"]; ok {
					t.Error("expected hidden_by key to be absent")
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var captured map[string]any
			mock := &mockWSClientSender{
				sendCommandFunc: func(_ context.Context, _ string, params map[string]any) (*WSResultMessage, error) {
					captured = params
					return makeWSResultMsg(map[string]any{
						"entity_entry": map[string]any{"entity_id": "light.living_room"},
					}), nil
				},
			}
			client := newWSClientImplWithSender(mock)
			_, err := client.UpdateEntityRegistryEntry(context.Background(), "light.living_room", EntityRegistryUpdateConfig{
				DisabledBy: tc.disabledBy,
				HiddenBy:   tc.hiddenBy,
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			tc.check(t, captured)
		})
	}
}

func TestWSClientImplWithSender_UpdateDeviceRegistryEntry_DisabledBySerialization(t *testing.T) {
	t.Parallel()

	empty := ""
	user := "user"
	cases := []struct {
		name       string
		disabledBy *string
		check      func(t *testing.T, params map[string]any)
	}{
		{
			name:       "empty string sentinel sends JSON null (clear)",
			disabledBy: &empty,
			check: func(t *testing.T, params map[string]any) {
				t.Helper()
				v, ok := params["disabled_by"]
				if !ok {
					t.Fatal("expected disabled_by key present with null value")
				}
				if v != nil {
					t.Errorf("expected disabled_by null, got %v", v)
				}
			},
		},
		{
			name:       "explicit user value forwarded unchanged",
			disabledBy: &user,
			check: func(t *testing.T, params map[string]any) {
				t.Helper()
				if params["disabled_by"] != "user" {
					t.Errorf("expected disabled_by 'user', got %v", params["disabled_by"])
				}
			},
		},
		{
			name: "unset field omitted entirely",
			check: func(t *testing.T, params map[string]any) {
				t.Helper()
				if _, ok := params["disabled_by"]; ok {
					t.Error("expected disabled_by key to be absent")
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var captured map[string]any
			mock := &mockWSClientSender{
				sendCommandFunc: func(_ context.Context, _ string, params map[string]any) (*WSResultMessage, error) {
					captured = params
					return makeWSResultMsg(map[string]any{
						"device_entry": map[string]any{"id": "abc123"},
					}), nil
				},
			}
			client := newWSClientImplWithSender(mock)
			_, err := client.UpdateDeviceRegistryEntry(context.Background(), "abc123", DeviceRegistryUpdateConfig{
				DisabledBy: tc.disabledBy,
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			tc.check(t, captured)
		})
	}
}

// Issue #530: Home Assistant lists the computed-name placeholder in an entity's
// aliases as null and drops "" on write, so it must go back out as null.
func TestWSClientImplWithSender_EntityAliases_PlaceholderRoundTrip(t *testing.T) {
	t.Parallel()

	var sent map[string]any
	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, msgType string, params map[string]any) (*WSResultMessage, error) {
			entry := map[string]any{"entity_id": "light.x", "aliases": []any{nil, "lamp"}}
			if msgType == "config/entity_registry/get" {
				return makeWSResultMsg(entry), nil
			}
			sent = params
			return makeWSResultMsg(map[string]any{"entity_entry": entry}), nil
		},
	}
	client := newWSClientImplWithSender(mock)
	entry, err := client.GetEntityRegistryEntry(context.Background(), "light.x")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := client.UpdateEntityRegistryEntry(context.Background(), "light.x", EntityRegistryUpdateConfig{Aliases: entry.Aliases}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got, err := json.Marshal(sent["aliases"])
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(got) != `[null,"lamp"]` {
		t.Errorf("sent aliases = %s, want [null,\"lamp\"]", got)
	}

	if _, err := client.UpdateEntityRegistryEntry(context.Background(), "light.x", EntityRegistryUpdateConfig{Aliases: []string{}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got, _ := json.Marshal(sent["aliases"]); string(got) != "[]" {
		t.Errorf("sent aliases = %s, want [] (clear)", got)
	}
}

// Issue #446: entity name, icon and area_id clear with JSON null; "" is the
// internal clear sentinel and must not be sent verbatim.
func TestWSClientImplWithSender_UpdateEntityRegistryEntry_ClearSerialization(t *testing.T) {
	t.Parallel()

	empty := ""
	lamp := "Lamp"
	icon := "mdi:lamp"
	kitchen := "kitchen"
	cases := []struct {
		name       string
		cfg        EntityRegistryUpdateConfig
		wantKeys   map[string]any // key -> expected value (nil means JSON null)
		absentKeys []string
	}{
		{
			name:     "empty name sends JSON null (clear)",
			cfg:      EntityRegistryUpdateConfig{Name: &empty},
			wantKeys: map[string]any{"name": nil},
		},
		{
			name:     "empty icon sends JSON null (clear)",
			cfg:      EntityRegistryUpdateConfig{Icon: &empty},
			wantKeys: map[string]any{"icon": nil},
		},
		{
			name:     "empty area_id sends JSON null (clear)",
			cfg:      EntityRegistryUpdateConfig{AreaID: &empty},
			wantKeys: map[string]any{"area_id": nil},
		},
		{
			name:     "non-empty values forwarded unchanged",
			cfg:      EntityRegistryUpdateConfig{Name: &lamp, Icon: &icon, AreaID: &kitchen},
			wantKeys: map[string]any{"name": "Lamp", "icon": "mdi:lamp", "area_id": "kitchen"},
		},
		{
			name:       "unset fields omitted entirely",
			absentKeys: []string{"name", "icon", "area_id"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var captured map[string]any
			mock := &mockWSClientSender{
				sendCommandFunc: func(_ context.Context, _ string, params map[string]any) (*WSResultMessage, error) {
					captured = params
					return makeWSResultMsg(map[string]any{
						"entity_entry": map[string]any{"entity_id": "light.x"},
					}), nil
				},
			}
			client := newWSClientImplWithSender(mock)
			if _, err := client.UpdateEntityRegistryEntry(context.Background(), "light.x", tc.cfg); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			for key, want := range tc.wantKeys {
				got, ok := captured[key]
				if !ok {
					t.Errorf("expected %s key present", key)
					continue
				}
				if got != want {
					t.Errorf("%s = %#v, want %#v", key, got, want)
				}
			}
			for _, key := range tc.absentKeys {
				if _, ok := captured[key]; ok {
					t.Errorf("expected %s key absent", key)
				}
			}
		})
	}
}

func TestWSClientImplWithSender_UpdateDeviceRegistryEntry_ClearSerialization(t *testing.T) {
	t.Parallel()

	empty := ""
	lamp := "Lamp"
	kitchen := "kitchen"
	cases := []struct {
		name       string
		cfg        DeviceRegistryUpdateConfig
		wantKeys   map[string]any // key -> expected value (nil means JSON null)
		absentKeys []string
	}{
		{
			name:     "empty name_by_user sends JSON null (clear)",
			cfg:      DeviceRegistryUpdateConfig{NameByUser: &empty},
			wantKeys: map[string]any{"name_by_user": nil},
		},
		{
			name:     "empty area_id sends JSON null (clear)",
			cfg:      DeviceRegistryUpdateConfig{AreaID: &empty},
			wantKeys: map[string]any{"area_id": nil},
		},
		{
			name:     "non-empty values forwarded unchanged",
			cfg:      DeviceRegistryUpdateConfig{NameByUser: &lamp, AreaID: &kitchen},
			wantKeys: map[string]any{"name_by_user": "Lamp", "area_id": "kitchen"},
		},
		{
			name:       "unset fields omitted entirely",
			absentKeys: []string{"name_by_user", "area_id"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var captured map[string]any
			mock := &mockWSClientSender{
				sendCommandFunc: func(_ context.Context, _ string, params map[string]any) (*WSResultMessage, error) {
					captured = params
					return makeWSResultMsg(map[string]any{
						"device_entry": map[string]any{"id": "abc123"},
					}), nil
				},
			}
			client := newWSClientImplWithSender(mock)
			if _, err := client.UpdateDeviceRegistryEntry(context.Background(), "abc123", tc.cfg); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			for key, want := range tc.wantKeys {
				got, ok := captured[key]
				if !ok {
					t.Errorf("expected %s key present", key)
					continue
				}
				if got != want {
					t.Errorf("%s = %#v, want %#v", key, got, want)
				}
			}
			for _, key := range tc.absentKeys {
				if _, ok := captured[key]; ok {
					t.Errorf("expected %s key absent", key)
				}
			}
		})
	}
}

func TestWSClientImplWithSender_UpdateDeviceRegistryEntry(t *testing.T) {
	t.Parallel()

	// Home Assistant wraps device registry update responses in a "device_entry" key.
	// This test verifies the unwrapping is correct and fields are populated.
	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "config/device_registry/update" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			if params["device_id"] != "abc123" {
				t.Errorf("unexpected device_id: %v", params["device_id"])
			}
			return makeWSResultMsg(map[string]any{
				"device_entry": map[string]any{
					"id":           "abc123",
					"name_by_user": "My Custom Name",
					"area_id":      "bedroom",
				},
			}), nil
		},
	}

	nameByUser := "My Custom Name"
	areaID := "bedroom"
	client := newWSClientImplWithSender(mock)
	result, err := client.UpdateDeviceRegistryEntry(context.Background(), "abc123", DeviceRegistryUpdateConfig{
		NameByUser: &nameByUser,
		AreaID:     &areaID,
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.ID != "abc123" {
		t.Errorf("got ID %q, want %q", result.ID, "abc123")
	}
	if result.NameByUser != "My Custom Name" {
		t.Errorf("got NameByUser %q, want %q", result.NameByUser, "My Custom Name")
	}
	if result.AreaID != "bedroom" {
		t.Errorf("got AreaID %q, want %q", result.AreaID, "bedroom")
	}
}

func TestWSClientImplWithSender_UpdateDeviceRegistryEntry_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("connection failed")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.UpdateDeviceRegistryEntry(context.Background(), "abc123", DeviceRegistryUpdateConfig{})

	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

// Issue #528: options and options_domain are sent only together; nil options
// go out as JSON null, which removes the domain's block.
func TestWSClientImplWithSender_UpdateEntityRegistryEntry_Options(t *testing.T) {
	t.Parallel()

	options := map[string]any{"display_precision": 1}
	cases := []struct {
		name string
		cfg  EntityRegistryUpdateConfig
		want map[string]any
	}{
		{"set", EntityRegistryUpdateConfig{OptionsDomain: "sensor", Options: options},
			map[string]any{"entity_id": "sensor.x", "options_domain": "sensor", "options": options}},
		{"remove block", EntityRegistryUpdateConfig{OptionsDomain: "sensor"},
			map[string]any{"entity_id": "sensor.x", "options_domain": "sensor", "options": nil}},
		{"not supplied", EntityRegistryUpdateConfig{}, map[string]any{"entity_id": "sensor.x"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var captured map[string]any
			client := newWSClientImplWithSender(&mockWSClientSender{
				sendCommandFunc: func(_ context.Context, _ string, params map[string]any) (*WSResultMessage, error) {
					captured = params
					return makeWSResultMsg(map[string]any{"entity_entry": map[string]any{
						"entity_id": "sensor.x", "options": map[string]any{"sensor": options},
					}}), nil
				},
			})
			entry, err := client.UpdateEntityRegistryEntry(context.Background(), "sensor.x", tc.cfg)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got, want := fmt.Sprintf("%#v", captured), fmt.Sprintf("%#v", tc.want); got != want {
				t.Errorf("params = %s, want %s", got, want)
			}
			if _, ok := entry.Options["sensor"].(map[string]any); !ok {
				t.Errorf("entry.Options = %v, want the sensor block decoded", entry.Options)
			}
		})
	}
}
