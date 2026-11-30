// Package handlers provides MCP tool handlers for Home Assistant operations.
package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// Tests use UniversalMockClient from testing_helpers_test.go

func TestHandleGetState(t *testing.T) {
	t.Parallel()

	testEntityData := &homeassistant.Entity{
		EntityID: "light.living_room",
		State:    "on",
		Attributes: map[string]any{
			"friendly_name": "Living Room Light",
			"brightness":    255,
		},
		LastChanged: time.Now(),
		LastUpdated: time.Now(),
	}

	tests := []struct {
		name         string
		args         map[string]any
		setupMock    func(*UniversalMockClient)
		wantError    bool
		wantContains []string
	}{
		{
			name: "success - returns entity state",
			args: map[string]any{"entity_id": "light.living_room", "format": "json"},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return testEntityData, nil
				}
			},
			wantError:    false,
			wantContains: []string{"light.living_room", "on", "Living Room Light", "brightness", "255"},
		},
		{
			name:         "error - missing entity_id",
			args:         map[string]any{},
			setupMock:    nil,
			wantError:    true,
			wantContains: []string{"entity_id or entity_ids is required"},
		},
		{
			name:         "error - empty entity_id",
			args:         map[string]any{"entity_id": ""},
			setupMock:    nil,
			wantError:    true,
			wantContains: []string{"entity_id is required"},
		},
		{
			name: "error - client error",
			args: map[string]any{"entity_id": "light.nonexistent"},
			setupMock: func(m *UniversalMockClient) {
				m.GetStateFn = func(_ context.Context, _ string) (*homeassistant.Entity, error) {
					return nil, errors.New("entity not found")
				}
			},
			wantError:    true,
			wantContains: []string{"Error getting state", "entity not found"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := &EntityHandlers{}
			client := &UniversalMockClient{}
			if tt.setupMock != nil {
				tt.setupMock(client)
			}

			result, err := h.handleGetState(context.Background(), client, tt.args)
			if err != nil {
				t.Fatalf("handleGetState() unexpected error = %v", err)
			}

			if result.IsError != tt.wantError {
				t.Errorf("IsError = %v, want %v", result.IsError, tt.wantError)
			}

			if len(result.Content) == 0 {
				t.Fatal("handleGetState() returned no content")
			}

			content := result.Content[0].Text
			assertContainsAll(t, content, tt.wantContains)
		})
	}
}

func TestEntityHandlers_GetState_Batch(t *testing.T) {
	t.Parallel()

	testStates := []homeassistant.Entity{
		{
			EntityID: "light.living_room",
			State:    "on",
			Attributes: map[string]any{
				"friendly_name": "Living Room Light",
			},
		},
		{
			EntityID: "light.bedroom",
			State:    "off",
			Attributes: map[string]any{
				"friendly_name": "Bedroom Light",
			},
		},
		{
			EntityID: "switch.kitchen",
			State:    "on",
			Attributes: map[string]any{
				"friendly_name": "Kitchen Switch",
			},
		},
	}

	tests := []handlerTestCase{
		{
			name: "multiple entities - natural format",
			args: map[string]any{"entity_ids": []any{"light.living_room", "light.bedroom", "switch.kitchen"}, "format": "natural"},
			setupMock: func(m *UniversalMockClient) {
				m.GetStatesFn = func(_ context.Context) ([]homeassistant.Entity, error) {
					return testStates, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Living Room Light (light.living_room) is on", "Bedroom Light (light.bedroom) is off", "Kitchen Switch (switch.kitchen) is on"},
		},
		{
			name: "multiple entities - json format",
			args: map[string]any{"entity_ids": []any{"light.living_room", "light.bedroom"}, "format": "json"},
			setupMock: func(m *UniversalMockClient) {
				m.GetStatesFn = func(_ context.Context) ([]homeassistant.Entity, error) {
					return testStates, nil
				}
			},
			wantError:    false,
			wantContains: []string{"light.living_room", "light.bedroom", "\"state\""},
		},
		{
			name: "entity not found in batch",
			args: map[string]any{"entity_ids": []any{"light.living_room", "light.nonexistent"}},
			setupMock: func(m *UniversalMockClient) {
				m.GetStatesFn = func(_ context.Context) ([]homeassistant.Entity, error) {
					return testStates, nil
				}
			},
			wantError:    false,
			wantContains: []string{"Living Room Light", "light.nonexistent: not found"},
		},
		{
			name:         "both entity_id and entity_ids provided",
			args:         map[string]any{"entity_id": "light.test", "entity_ids": []any{"light.other"}},
			wantError:    true,
			wantContains: []string{"Cannot specify both", "entity_id", "entity_ids"},
		},
		{
			name:         "invalid entity_ids type",
			args:         map[string]any{"entity_ids": "not-an-array"},
			wantError:    true,
			wantContains: []string{"entity_ids", "array"},
		},
		{
			name: "client error in batch",
			args: map[string]any{"entity_ids": []any{"light.test"}},
			setupMock: func(m *UniversalMockClient) {
				m.GetStatesFn = func(_ context.Context) ([]homeassistant.Entity, error) {
					return nil, errors.New("connection refused")
				}
			},
			wantError:    true,
			wantContains: []string{"Error", "connection refused"},
		},
	}

	h := NewEntityHandlers()
	runHandlerTestCases(t, tests, h.handleGetState)
}

// getStateRegistryMock serves entity registry lookups for the get_state
// registry-only tests and counts calls per method.
type getStateRegistryMock struct {
	entries    []homeassistant.EntityRegistryEntry
	listErr    error
	entryErr   error
	listCalls  atomic.Int32
	entryCalls atomic.Int32
}

func (r *getStateRegistryMock) install(m *UniversalMockClient) {
	m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
		r.listCalls.Add(1)
		if r.listErr != nil {
			return nil, r.listErr
		}
		return r.entries, nil
	}
	m.GetEntityRegistryEntryFn = func(_ context.Context, entityID string) (*homeassistant.EntityRegistryEntry, error) {
		r.entryCalls.Add(1)
		if r.entryErr != nil {
			return nil, r.entryErr
		}
		for _, e := range r.entries {
			if e.EntityID == entityID {
				entry := e
				return &entry, nil
			}
		}
		return nil, fmt.Errorf("%w: not_found - Entity not found", homeassistant.ErrCommandRejected)
	}
}

func (r *getStateRegistryMock) assertCalls(t *testing.T, wantEntry, wantList int32) {
	t.Helper()
	if got := r.entryCalls.Load(); got != wantEntry {
		t.Errorf("GetEntityRegistryEntry calls = %d, want %d", got, wantEntry)
	}
	if got := r.listCalls.Load(); got != wantList {
		t.Errorf("GetEntityRegistry calls = %d, want %d", got, wantList)
	}
}

// getStateNotFoundFn returns a GetStateFn that reports every entity as missing
// with the homeassistant.ErrEntityNotFound sentinel, like the real client.
func getStateNotFoundFn() func(context.Context, string) (*homeassistant.Entity, error) {
	return func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
		return nil, fmt.Errorf("%w: %s", homeassistant.ErrEntityNotFound, entityID)
	}
}

// failRegistryCalls makes every entity registry lookup fail the test.
func failRegistryCalls(t *testing.T, m *UniversalMockClient) {
	t.Helper()
	m.GetEntityRegistryFn = func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
		t.Error("GetEntityRegistry must not be called")
		return nil, errors.New("unexpected registry list call")
	}
	m.GetEntityRegistryEntryFn = func(_ context.Context, entityID string) (*homeassistant.EntityRegistryEntry, error) {
		t.Errorf("GetEntityRegistryEntry(%q) must not be called", entityID)
		return nil, errors.New("unexpected registry entry call")
	}
}

// runGetState calls handleGetState and returns the result and its text.
func runGetState(t *testing.T, client *UniversalMockClient, args map[string]any) (bool, string) {
	t.Helper()
	result, err := NewEntityHandlers().handleGetState(context.Background(), client, args)
	if err != nil {
		t.Fatalf("handleGetState() unexpected error = %v", err)
	}
	if result == nil || len(result.Content) == 0 {
		t.Fatal("handleGetState() returned no content")
	}
	return result.IsError, result.Content[0].Text
}

func TestGetState_Single_DisabledRegistryEntry(t *testing.T) {
	t.Parallel()

	for _, format := range []string{"natural", "json"} {
		t.Run(format, func(t *testing.T) {
			t.Parallel()

			reg := &getStateRegistryMock{entries: []homeassistant.EntityRegistryEntry{{
				EntityID:   "binary_sensor.phone_android_auto",
				Platform:   "mobile_app",
				DisabledBy: "integration",
			}}}
			client := &UniversalMockClient{GetStateFn: getStateNotFoundFn()}
			reg.install(client)

			isError, text := runGetState(t, client, map[string]any{
				"entity_id": "binary_sensor.phone_android_auto",
				"format":    format,
			})

			if !isError {
				t.Error("IsError = false, want true")
			}
			want := "Error getting state: binary_sensor.phone_android_auto: disabled (by integration), no state"
			if text != want {
				t.Errorf("text = %q, want %q", text, want)
			}
			reg.assertCalls(t, 1, 0)
		})
	}
}

func TestGetState_Single_EnabledRegistryEntryNoState(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		entry homeassistant.EntityRegistryEntry
		want  string
	}{
		{
			name:  "with platform",
			entry: homeassistant.EntityRegistryEntry{EntityID: "sensor.x", Platform: "mqtt"},
			want:  "Error getting state: sensor.x: in entity registry (platform: mqtt), no state",
		},
		{
			name:  "without platform",
			entry: homeassistant.EntityRegistryEntry{EntityID: "sensor.y"},
			want:  "Error getting state: sensor.y: in entity registry, no state",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			reg := &getStateRegistryMock{entries: []homeassistant.EntityRegistryEntry{tt.entry}}
			client := &UniversalMockClient{GetStateFn: getStateNotFoundFn()}
			reg.install(client)

			isError, text := runGetState(t, client, map[string]any{"entity_id": tt.entry.EntityID})

			if !isError {
				t.Error("IsError = false, want true")
			}
			if text != tt.want {
				t.Errorf("text = %q, want %q", text, tt.want)
			}
			reg.assertCalls(t, 1, 0)
		})
	}
}

// Guard: a failing registry lookup keeps today's not-found text.
func TestGetState_Single_RegistryErrorKeepsText(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		entryErr error
	}{
		{
			name:     "rejected lookup",
			entryErr: fmt.Errorf("%w: not_found - Entity not found", homeassistant.ErrCommandRejected),
		},
		{
			name:     "transport error",
			entryErr: errors.New("connection lost"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			reg := &getStateRegistryMock{entryErr: tt.entryErr}
			client := &UniversalMockClient{GetStateFn: getStateNotFoundFn()}
			reg.install(client)

			isError, text := runGetState(t, client, map[string]any{"entity_id": "sensor.x"})

			if !isError {
				t.Error("IsError = false, want true")
			}
			want := "Error getting state: entity not found: sensor.x"
			if text != want {
				t.Errorf("text = %q, want %q", text, want)
			}
		})
	}
}

// Guard: only the not-found sentinel opens the registry lookup.
func TestGetState_Single_TransportErrorSkipsRegistry(t *testing.T) {
	t.Parallel()

	client := &UniversalMockClient{
		GetStateFn: func(context.Context, string) (*homeassistant.Entity, error) {
			return nil, errors.New("connection refused")
		},
	}
	failRegistryCalls(t, client)

	isError, text := runGetState(t, client, map[string]any{"entity_id": "sensor.x"})

	if !isError {
		t.Error("IsError = false, want true")
	}
	assertContainsAll(t, text, []string{"connection refused"})
}

// getStateBatchRegistryFixture is the shared setup of the batch registry-only
// tests: light.living_room has a state, sensor.disabled and sensor.nostate are
// registered without one, light.nonexistent is unknown.
func getStateBatchRegistryFixture(entries ...homeassistant.EntityRegistryEntry) (*UniversalMockClient, *getStateRegistryMock) {
	if entries == nil {
		entries = []homeassistant.EntityRegistryEntry{
			{EntityID: "sensor.disabled", Platform: "mobile_app", DisabledBy: "integration"},
			{EntityID: "sensor.nostate", Platform: "mqtt"},
		}
	}
	reg := &getStateRegistryMock{entries: entries}
	client := &UniversalMockClient{
		GetStatesFn: func(context.Context) ([]homeassistant.Entity, error) {
			return []homeassistant.Entity{testEntity("light.living_room", "on")}, nil
		},
	}
	reg.install(client)
	return client, reg
}

var getStateBatchRegistryIDs = []any{"light.living_room", "sensor.disabled", "sensor.nostate", "light.nonexistent"}

func TestGetState_Batch_RegistryOnlyNatural(t *testing.T) {
	t.Parallel()

	client, reg := getStateBatchRegistryFixture()

	isError, text := runGetState(t, client, map[string]any{
		"entity_ids": getStateBatchRegistryIDs,
		"format":     "natural",
	})

	if isError {
		t.Errorf("IsError = true, want false; text = %q", text)
	}
	lines := strings.Split(text, "\n")
	for _, want := range []string{
		"sensor.disabled: disabled (by integration), no state",
		"sensor.nostate: in entity registry (platform: mqtt), no state",
		"light.nonexistent: not found",
	} {
		if !slices.Contains(lines, want) {
			t.Errorf("output has no line %q; got:\n%s", want, text)
		}
	}
	assertNotContainsAny(t, text, []string{"sensor.disabled: not found", "sensor.nostate: not found"})
	reg.assertCalls(t, 0, 1)
}

func TestGetState_Batch_RegistryOnlyJSON(t *testing.T) {
	t.Parallel()

	client, reg := getStateBatchRegistryFixture(
		homeassistant.EntityRegistryEntry{EntityID: "sensor.disabled", Platform: "mobile_app", DisabledBy: "integration", DeviceID: "dev1"},
		homeassistant.EntityRegistryEntry{EntityID: "sensor.nostate", Platform: "mqtt"},
	)

	isError, text := runGetState(t, client, map[string]any{
		"entity_ids": getStateBatchRegistryIDs,
		"format":     "json",
	})

	if isError {
		t.Fatalf("IsError = true, want false; text = %q", text)
	}
	var got struct {
		NotFound     []string        `json:"not_found"`
		RegistryOnly json.RawMessage `json:"registry_only"`
	}
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatalf("unmarshal batch json: %v\n%s", err, text)
	}
	wantNotFound := []string{"sensor.disabled", "sensor.nostate", "light.nonexistent"}
	if !slices.Equal(got.NotFound, wantNotFound) {
		t.Errorf("not_found = %v, want %v", got.NotFound, wantNotFound)
	}
	if got.RegistryOnly == nil {
		t.Fatalf("registry_only missing; got:\n%s", text)
	}
	wantRegistryOnly := `[{"entity_id":"sensor.disabled","platform":"mobile_app","disabled_by":"integration","device_id":"dev1"},{"entity_id":"sensor.nostate","platform":"mqtt"}]`
	if gotRaw := compactJSON(t, string(got.RegistryOnly)); gotRaw != wantRegistryOnly {
		t.Errorf("registry_only = %s, want %s", gotRaw, wantRegistryOnly)
	}
	reg.assertCalls(t, 0, 1)
}

func TestGetState_Batch_SingleMissUsesEntryLookup(t *testing.T) {
	t.Parallel()

	const disabledLine = "sensor.disabled: disabled (by integration), no state"

	tests := []struct {
		name      string
		ids       []any
		wantLines int
	}{
		{
			name:      "one miss next to a found entity",
			ids:       []any{"light.living_room", "sensor.disabled"},
			wantLines: 1,
		},
		{
			name:      "duplicated miss is looked up once",
			ids:       []any{"sensor.disabled", "sensor.disabled"},
			wantLines: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client, reg := getStateBatchRegistryFixture()

			isError, text := runGetState(t, client, map[string]any{"entity_ids": tt.ids})

			if isError {
				t.Errorf("IsError = true, want false; text = %q", text)
			}
			if got := strings.Count(text, disabledLine); got != tt.wantLines {
				t.Errorf("%q appears %d times, want %d; got:\n%s", disabledLine, got, tt.wantLines, text)
			}
			assertNotContainsAny(t, text, []string{"sensor.disabled: not found"})
			reg.assertCalls(t, 1, 0)
		})
	}
}

// Guard: a batch without misses never touches the registry.
func TestGetState_Batch_AllFoundSkipsRegistry(t *testing.T) {
	t.Parallel()

	for _, format := range []string{"natural", "json"} {
		t.Run(format, func(t *testing.T) {
			t.Parallel()

			client := &UniversalMockClient{
				GetStatesFn: func(context.Context) ([]homeassistant.Entity, error) {
					return []homeassistant.Entity{testEntity("light.living_room", "on")}, nil
				},
			}
			failRegistryCalls(t, client)

			isError, text := runGetState(t, client, map[string]any{
				"entity_ids": []any{"light.living_room"},
				"format":     format,
			})

			if isError {
				t.Errorf("IsError = true, want false; text = %q", text)
			}
			assertNotContainsAny(t, text, []string{"registry_only", "not found"})
		})
	}
}

// Guard: a failing registry list keeps every miss as "not found".
func TestGetState_Batch_RegistryErrorKeepsText(t *testing.T) {
	t.Parallel()

	ids := []any{"light.living_room", "sensor.disabled", "sensor.nostate"}

	t.Run("natural", func(t *testing.T) {
		t.Parallel()

		client, reg := getStateBatchRegistryFixture()
		reg.listErr = errors.New("connection lost")
		reg.entryErr = errors.New("connection lost")

		isError, text := runGetState(t, client, map[string]any{"entity_ids": ids})

		if isError {
			t.Errorf("IsError = true, want false; text = %q", text)
		}
		lines := strings.Split(text, "\n")
		for _, want := range []string{"sensor.disabled: not found", "sensor.nostate: not found"} {
			if !slices.Contains(lines, want) {
				t.Errorf("output has no line %q; got:\n%s", want, text)
			}
		}
		assertNotContainsAny(t, text, []string{"no state"})
	})

	t.Run("json", func(t *testing.T) {
		t.Parallel()

		client, reg := getStateBatchRegistryFixture()
		reg.listErr = errors.New("connection lost")
		reg.entryErr = errors.New("connection lost")

		isError, text := runGetState(t, client, map[string]any{"entity_ids": ids, "format": "json"})

		if isError {
			t.Fatalf("IsError = true, want false; text = %q", text)
		}
		assertNotContainsAny(t, text, []string{"registry_only"})
		var got struct {
			NotFound []string `json:"not_found"`
		}
		if err := json.Unmarshal([]byte(text), &got); err != nil {
			t.Fatalf("unmarshal batch json: %v\n%s", err, text)
		}
		want := []string{"sensor.disabled", "sensor.nostate"}
		if !slices.Equal(got.NotFound, want) {
			t.Errorf("not_found = %v, want %v", got.NotFound, want)
		}
	})
}
