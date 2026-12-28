package homeassistant

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestWSClientImpl_GetStates(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		mockResult  any
		mockErr     error
		wantCount   int
		wantErr     bool
		errContains string
	}{
		{
			name: "success with entities",
			mockResult: []Entity{
				{EntityID: "light.living_room", State: "on"},
				{EntityID: "sensor.temperature", State: "22.5"},
			},
			wantCount: 2,
		},
		{
			name:       "success empty list",
			mockResult: []Entity{},
			wantCount:  0,
		},
		{
			name:        "command error",
			mockErr:     errors.New("connection lost"),
			wantErr:     true,
			errContains: "get_states command failed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mock := &mockWSClientSender{
				sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
					if cmdType != cmdGetStates {
						t.Errorf("unexpected command type: %s", cmdType)
					}
					if tt.mockErr != nil {
						return nil, tt.mockErr
					}
					return makeWSResultMsg(tt.mockResult), nil
				},
			}

			impl := newWSClientImplWithSender(mock)

			ctx := context.Background()
			entities, err := impl.GetStates(ctx)

			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if tt.errContains != "" && !strings.Contains(err.Error(), tt.errContains) {
					t.Errorf("error %q does not contain %q", err.Error(), tt.errContains)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if len(entities) != tt.wantCount {
				t.Errorf("got %d entities, want %d", len(entities), tt.wantCount)
			}
		})
	}
}

func TestWSClientImpl_GetState(t *testing.T) {
	t.Parallel()

	entities := []Entity{
		{EntityID: "light.living_room", State: "on"},
		{EntityID: "sensor.temperature", State: "22.5"},
		{EntityID: "switch.kitchen", State: "off"},
	}

	tests := []struct {
		name       string
		entityID   string
		wantState  string
		wantErr    bool
		wantErrIs  error
		wantErrMsg string
	}{
		{
			name:      "found entity",
			entityID:  "sensor.temperature",
			wantState: "22.5",
		},
		{
			name:       "entity not found",
			entityID:   "sensor.nonexistent",
			wantErr:    true,
			wantErrIs:  ErrEntityNotFound,
			wantErrMsg: "entity not found: sensor.nonexistent",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			impl := newWSClientImplWithSender(&mockWSClientSender{
				sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
					if cmdType == cmdGetStates {
						return makeWSResultMsg(entities), nil
					}
					return nil, errors.New("unexpected command")
				},
			})

			ctx := context.Background()
			entity, err := impl.GetState(ctx, tt.entityID)

			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if tt.wantErrIs != nil && !errors.Is(err, tt.wantErrIs) {
					t.Errorf("errors.Is(%v, %v) = false, want true", err, tt.wantErrIs)
				}
				if tt.wantErrMsg != "" && err.Error() != tt.wantErrMsg {
					t.Errorf("error = %q, want %q", err.Error(), tt.wantErrMsg)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if entity.State != tt.wantState {
				t.Errorf("got state %q, want %q", entity.State, tt.wantState)
			}
		})
	}
}

func TestWSClientImpl_SetState(t *testing.T) {
	t.Parallel()

	ws := &WSClient{}
	impl := &wsClientImpl{ws: ws}

	ctx := context.Background()
	_, err := impl.SetState(ctx, "light.test", StateUpdate{State: "on"})

	if err == nil {
		t.Fatal("expected error for SetState via WebSocket")
	}

	if !strings.Contains(err.Error(), "not supported via WebSocket") {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestWSClientImpl_CallService(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		domain      string
		service     string
		data        map[string]any
		mockResult  any
		mockErr     error
		wantErr     bool
		errContains string
	}{
		{
			name:    "successful service call",
			domain:  "light",
			service: "turn_on",
			data:    map[string]any{"entity_id": "light.living_room"},
			mockResult: map[string]any{
				"context": map[string]any{"id": "123"},
			},
		},
		{
			name:    "service call with nil data",
			domain:  "homeassistant",
			service: "restart",
			data:    nil,
			mockResult: map[string]any{
				"context": map[string]any{"id": "456"},
			},
		},
		{
			name:        "service call error",
			domain:      "invalid",
			service:     "test",
			mockErr:     errors.New("service not found"),
			wantErr:     true,
			errContains: "call_service failed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			impl := newWSClientImplWithSender(&mockWSClientSender{
				sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
					if cmdType != "call_service" {
						t.Errorf("unexpected command: %s", cmdType)
					}
					if params["domain"] != tt.domain {
						t.Errorf("domain mismatch: got %v, want %v", params["domain"], tt.domain)
					}
					if params["service"] != tt.service {
						t.Errorf("service mismatch: got %v, want %v", params["service"], tt.service)
					}
					if tt.mockErr != nil {
						return nil, tt.mockErr
					}
					return makeWSResultMsg(tt.mockResult), nil
				},
			})

			ctx := context.Background()
			_, err := impl.CallService(ctx, tt.domain, tt.service, tt.data)

			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if tt.errContains != "" && !strings.Contains(err.Error(), tt.errContains) {
					t.Errorf("error %q does not contain %q", err.Error(), tt.errContains)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestWSClientImpl_GetHistory(t *testing.T) {
	t.Parallel()

	// HistoryEntry uses float64 for timestamps (Unix seconds)
	historyData := map[string][]HistoryEntry{
		"sensor.temperature": {
			{State: "22.0", LastChanged: 1704110400.0}, // 2024-01-01T10:00:00
			{State: "22.5", LastChanged: 1704114000.0}, // 2024-01-01T11:00:00
		},
	}

	impl := newWSClientImplWithSender(&mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "history/history_during_period" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			if params["entity_ids"] == nil {
				t.Error("entity_ids not set")
			}
			return makeWSResultMsg(historyData), nil
		},
	})

	ctx := context.Background()
	start := time.Now().Add(-24 * time.Hour)
	end := time.Now()

	history, err := impl.GetHistory(ctx, []string{"sensor.temperature"}, start, end, HistoryOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(history) != 1 {
		t.Errorf("got %d history entities, want 1", len(history))
	}

	if len(history["sensor.temperature"]) != 2 {
		t.Errorf("got %d history entries, want 2", len(history["sensor.temperature"]))
	}
}

func TestWSClientImpl_GetHistory_MultipleEntities(t *testing.T) {
	t.Parallel()

	// HA omits an entity it has no rows for, so sensor.gone is absent from the response.
	historyData := map[string][]HistoryEntry{
		"sensor.a": {{State: "1", LastChanged: 1704110400.0}},
		"sensor.b": {{State: "2", LastChanged: 1704110400.0}, {State: "3", LastChanged: 1704114000.0}},
	}

	var gotIDs any
	impl := newWSClientImplWithSender(&mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "history/history_during_period" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			gotIDs = params["entity_ids"]
			return makeWSResultMsg(historyData), nil
		},
	})

	ids := []string{"sensor.a", "sensor.b", "sensor.gone"}
	history, err := impl.GetHistory(context.Background(), ids, time.Now().Add(-time.Hour), time.Time{}, HistoryOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	sent, ok := gotIDs.([]string)
	if !ok || len(sent) != 3 || sent[0] != "sensor.a" || sent[1] != "sensor.b" || sent[2] != "sensor.gone" {
		t.Errorf("entity_ids sent = %#v, want %v in request order", gotIDs, ids)
	}
	if len(history["sensor.a"]) != 1 || len(history["sensor.b"]) != 2 {
		t.Errorf("history = %v, want 1 entry for sensor.a and 2 for sensor.b", history)
	}
	if _, present := history["sensor.gone"]; present {
		t.Error("sensor.gone must be absent from the map when HA returns no rows for it")
	}
}

// significant_changes_only is HA's default (true) and hides attribute-only updates outside a few
// domains, so it is sent as false only when the caller asks for every update.
func TestWSClientImpl_GetHistory_AllUpdatesOption(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		opts     HistoryOptions
		wantSent bool
	}{
		{name: "default leaves the HA default alone", opts: HistoryOptions{}, wantSent: false},
		{name: "all updates disables significant_changes_only", opts: HistoryOptions{AllUpdates: true}, wantSent: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var params map[string]any
			impl := newWSClientImplWithSender(&mockWSClientSender{
				sendCommandFunc: func(_ context.Context, _ string, p map[string]any) (*WSResultMessage, error) {
					params = p
					return makeWSResultMsg(map[string][]HistoryEntry{}), nil
				},
			})

			if _, err := impl.GetHistory(context.Background(), []string{"sensor.a"}, time.Now().Add(-time.Hour), time.Time{}, tt.opts); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			got, present := params["significant_changes_only"]
			if present != tt.wantSent {
				t.Fatalf("significant_changes_only present = %v, want %v (params %v)", present, tt.wantSent, params)
			}
			if tt.wantSent && got != false {
				t.Errorf("significant_changes_only = %v, want false", got)
			}
		})
	}
}

func TestWSClientImpl_GetHistory_NoEntityIDs(t *testing.T) {
	t.Parallel()

	impl := newWSClientImplWithSender(&mockWSClientSender{
		sendCommandFunc: func(context.Context, string, map[string]any) (*WSResultMessage, error) {
			t.Error("no command must be sent without entity IDs")
			return makeWSResultMsg(map[string][]HistoryEntry{}), nil
		},
	})

	if _, err := impl.GetHistory(context.Background(), nil, time.Now().Add(-time.Hour), time.Time{}, HistoryOptions{}); err == nil {
		t.Fatal("expected an error for an empty entity ID list")
	}
}

// =============================================================================
// Tests using newWSClientImplWithSender (actual implementation testing)
// =============================================================================

func TestWSClientImplWithSender_GetStates(t *testing.T) {
	t.Parallel()

	entities := []Entity{
		{EntityID: "light.living_room", State: "on"},
		{EntityID: "sensor.temperature", State: "22.5"},
	}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			if cmdType != cmdGetStates {
				t.Errorf("unexpected command type: %s", cmdType)
			}
			return makeWSResultMsg(entities), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	result, err := client.GetStates(context.Background())

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 2 {
		t.Errorf("got %d entities, want 2", len(result))
	}
}

func TestWSClientImplWithSender_GetStates_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("connection failed")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetStates(context.Background())

	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "get_states command failed") {
		t.Errorf("error should contain 'get_states command failed', got: %v", err)
	}
}

func TestWSClientImplWithSender_GetStates_UnmarshalError(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return &WSResultMessage{
				Success: true,
				Result:  []byte("invalid json"),
			}, nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetStates(context.Background())

	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "failed to unmarshal") {
		t.Errorf("error should contain 'failed to unmarshal', got: %v", err)
	}
}

func TestWSClientImplWithSender_GetState(t *testing.T) {
	t.Parallel()

	entities := []Entity{
		{EntityID: "light.living_room", State: "on"},
		{EntityID: "sensor.temperature", State: "22.5"},
	}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return makeWSResultMsg(entities), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	entity, err := client.GetState(context.Background(), "sensor.temperature")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if entity.State != "22.5" {
		t.Errorf("got state %q, want 22.5", entity.State)
	}
}

func TestWSClientImplWithSender_GetState_NotFound(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return makeWSResultMsg([]Entity{}), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetState(context.Background(), "nonexistent.entity")

	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "entity not found") {
		t.Errorf("error should contain 'entity not found', got: %v", err)
	}
	if !errors.Is(fmt.Errorf("outer: %w", err), ErrEntityNotFound) {
		t.Errorf("errors.Is(wrapped %v, ErrEntityNotFound) = false, want true", err)
	}
}

func TestWSClientImplWithSender_GetHistory(t *testing.T) {
	t.Parallel()

	historyData := map[string][]HistoryEntry{
		"sensor.temp": {
			{State: "22.0", LastChanged: 1704110400.0},
			{State: "22.5", LastChanged: 1704114000.0},
		},
	}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "history/history_during_period" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			if params["start_time"] == nil {
				t.Error("start_time not set")
			}
			return makeWSResultMsg(historyData), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	start := time.Now().Add(-24 * time.Hour)
	history, err := client.GetHistory(context.Background(), []string{"sensor.temp"}, start, time.Time{}, HistoryOptions{})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(history) != 1 || len(history["sensor.temp"]) != 2 {
		t.Errorf("unexpected history length")
	}
}

func TestWSClientImplWithSender_GetHistory_WithEndTime(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, params map[string]any) (*WSResultMessage, error) {
			if params["end_time"] == nil {
				t.Error("end_time should be set")
			}
			return makeWSResultMsg(map[string][]HistoryEntry{}), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	start := time.Now().Add(-24 * time.Hour)
	end := time.Now()
	_, err := client.GetHistory(context.Background(), []string{"sensor.temp"}, start, end, HistoryOptions{})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestWSClientImplWithSender_CallService(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "call_service" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			if params["domain"] != "light" {
				t.Errorf("domain mismatch: %v", params["domain"])
			}
			if params["service"] != "turn_on" {
				t.Errorf("service mismatch: %v", params["service"])
			}
			return makeWSResultMsg(map[string]any{"context": map[string]any{"id": "123"}}), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.CallService(context.Background(), "light", "turn_on", map[string]any{"entity_id": "light.test"})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestWSClientImplWithSender_CallService_NilData(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, params map[string]any) (*WSResultMessage, error) {
			if params["service_data"] != nil {
				t.Error("service_data should be nil")
			}
			return makeWSResultMsg(map[string]any{}), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.CallService(context.Background(), "homeassistant", "restart", nil)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestWSClientImplWithSender_CallService_NilResult(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return &WSResultMessage{Success: true, Result: nil}, nil
		},
	}

	client := newWSClientImplWithSender(mock)
	entities, err := client.CallService(context.Background(), "light", "turn_on", nil)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// When result is nil, entities can also be nil (no error is expected)
	_ = entities
}

// =============================================================================
// Additional Error Path Tests
// =============================================================================

func TestWSClientImplWithSender_GetHistory_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("history failed")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetHistory(context.Background(), []string{"sensor.temp"}, time.Now(), time.Time{}, HistoryOptions{})

	if err == nil || !strings.Contains(err.Error(), "history command failed") {
		t.Errorf("expected history command failed error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetHistory_UnmarshalError(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return &WSResultMessage{Success: true, Result: []byte("invalid json")}, nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetHistory(context.Background(), []string{"sensor.temp"}, time.Now(), time.Time{}, HistoryOptions{})

	if err == nil || !strings.Contains(err.Error(), "failed to unmarshal") {
		t.Errorf("expected unmarshal error, got: %v", err)
	}
}

func TestWSClientImplWithSender_CallService_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("service error")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.CallService(context.Background(), "light", "turn_on", nil)

	if err == nil || !strings.Contains(err.Error(), "call_service failed") {
		t.Errorf("expected call_service failed error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetState_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("get states error")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetState(context.Background(), "light.test")

	if err == nil {
		t.Error("expected error, got nil")
	}
}

// =============================================================================
// Full Config Branch Coverage Tests
// =============================================================================

func TestWSClientImplWithSender_GetHistory_BothStartAndEnd(t *testing.T) {
	t.Parallel()

	historyData := map[string][]HistoryEntry{
		"sensor.temp": {{State: "22.5"}, {State: "23.0"}},
	}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "history/history_during_period" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			if params["end_time"] == nil {
				t.Error("end_time should be set when provided")
			}
			return makeWSResultMsg(historyData), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	start := time.Now().Add(-1 * time.Hour)
	end := time.Now()
	history, err := client.GetHistory(context.Background(), []string{"sensor.temp"}, start, end, HistoryOptions{})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(history) != 1 || len(history["sensor.temp"]) != 2 {
		t.Errorf("expected 1 entity with 2 entries, got %d entities", len(history))
	}
}

func TestWSClientImplWithSender_CallService_WithData(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "call_service" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			if params["service_data"] == nil {
				t.Error("service_data should be set when data is provided")
			}
			serviceData := params["service_data"].(map[string]any)
			if serviceData["entity_id"] != "light.test" {
				t.Errorf("entity_id mismatch: %v", serviceData["entity_id"])
			}
			return makeWSResultMsg(map[string]any{
				"context":  Context{ID: "123"},
				"response": []Entity{{EntityID: "light.test", State: "on"}},
			}), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	entities, err := client.CallService(context.Background(), "light", "turn_on", map[string]any{
		"entity_id":  "light.test",
		"brightness": 255,
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(entities) != 1 {
		t.Errorf("expected 1 entity, got %d", len(entities))
	}
}

func TestWSClientImplWithSender_SetState(t *testing.T) {
	t.Parallel()

	client := newWSClientImplWithSender(&mockWSClientSender{})
	_, err := client.SetState(context.Background(), "light.test", StateUpdate{State: "on"})

	if err == nil || !strings.Contains(err.Error(), "not supported via WebSocket") {
		t.Errorf("expected not supported error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetState_EntityMissing(t *testing.T) {
	t.Parallel()

	entities := []Entity{
		{EntityID: "light.other", State: "on"},
	}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return makeWSResultMsg(entities), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetState(context.Background(), "light.nonexistent")

	if err == nil || !strings.Contains(err.Error(), "entity not found") {
		t.Errorf("expected entity not found error, got: %v", err)
	}
}

func TestWSClientImplWithSender_CallService_NoData(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "call_service" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			// service_data should NOT be present when data is nil
			if _, hasServiceData := params["service_data"]; hasServiceData {
				t.Error("service_data should not be set when data is nil")
			}
			return makeWSResultMsg(map[string]any{"context": Context{ID: "test"}}), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.CallService(context.Background(), "homeassistant", "restart", nil)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestWSClientImplWithSender_CallServiceWithResponse_NonObject(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		response any
		want     any
	}{
		{name: "list", response: []any{"one", "two"}, want: []any{"one", "two"}},
		{name: "scalar", response: "done", want: "done"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := &mockWSClientSender{
				sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
					if cmdType != "call_service" {
						t.Errorf("unexpected command: %s", cmdType)
					}
					if params["return_response"] != true {
						t.Error("return_response = false, want true")
					}
					return makeWSResultMsg(map[string]any{"context": Context{ID: "test"}, "response": tt.response}), nil
				},
			}

			client := newWSClientImplWithSender(mock)
			response, err := client.CallServiceWithResponse(context.Background(), "test", "respond", nil)
			if err != nil {
				t.Fatalf("CallServiceWithResponse() error = %v", err)
			}
			if responseValue, ok := response["response"]; !ok || !reflect.DeepEqual(responseValue, tt.want) {
				t.Errorf("response[response] = %#v, want %#v", responseValue, tt.want)
			}
		})
	}
}

func TestWSClientImplWithSender_CallServiceWithResponse_EmptyResponse(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return makeWSResultMsg(map[string]any{"context": Context{ID: "test"}}), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	response, err := client.CallServiceWithResponse(context.Background(), "test", "respond", nil)
	if err != nil {
		t.Fatalf("CallServiceWithResponse() error = %v", err)
	}
	if response == nil {
		t.Fatal("CallServiceWithResponse() returned nil map, want empty map")
	}
	if len(response) != 0 {
		t.Errorf("response = %#v, want empty map", response)
	}
}
