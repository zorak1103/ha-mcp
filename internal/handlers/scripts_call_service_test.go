package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

func TestScriptHandlers_CallService(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		args           map[string]any
		callServiceErr error
		callServiceRes []homeassistant.Entity
		wantError      bool
		wantContains   string
	}{
		{
			name: "success json format",
			args: map[string]any{
				"domain":  "light",
				"service": "turn_on",
				"format":  "json",
			},
			wantError:    false,
			wantContains: "success",
		},
		{
			name: "success with data json format",
			args: map[string]any{
				"domain":  "light",
				"service": "turn_on",
				"format":  "json",
				"data": map[string]any{
					"entity_id":  "light.living_room",
					"brightness": 255,
				},
			},
			callServiceRes: []homeassistant.Entity{
				{EntityID: "light.living_room", State: "on"},
			},
			wantError:    false,
			wantContains: "success",
		},
		{
			name: "success natural format default",
			args: map[string]any{
				"domain":  "light",
				"service": "turn_on",
			},
			wantError:    false,
			wantContains: "OK Turned on",
		},
		{
			name: "success natural format explicit",
			args: map[string]any{
				"domain":  "light",
				"service": "turn_on",
				"format":  "natural",
			},
			wantError:    false,
			wantContains: "OK Turned on",
		},
		{
			name: "success natural with single entity",
			args: map[string]any{
				"domain":  "light",
				"service": "turn_off",
				"format":  "natural",
				"data": map[string]any{
					"entity_id": "light.bedroom",
				},
			},
			callServiceRes: []homeassistant.Entity{
				{EntityID: "light.bedroom", State: "off"},
			},
			wantError:    false,
			wantContains: "OK Turned off light.bedroom",
		},
		{
			name: "success natural with multiple entities",
			args: map[string]any{
				"domain":  "light",
				"service": "toggle",
				"format":  "natural",
				"data": map[string]any{
					"entity_id": []any{"light.bedroom", "light.kitchen"},
				},
			},
			callServiceRes: []homeassistant.Entity{
				{EntityID: "light.bedroom", State: "off"},
				{EntityID: "light.kitchen", State: "on"},
			},
			wantError:    false,
			wantContains: "OK Toggled 2 entities",
		},
		{
			name: "missing domain",
			args: map[string]any{
				"service": "turn_on",
				"format":  "json",
			},
			wantError:    true,
			wantContains: "domain is required",
		},
		{
			name: "empty domain",
			args: map[string]any{
				"domain":  "",
				"service": "turn_on",
				"format":  "json",
			},
			wantError:    true,
			wantContains: "domain is required",
		},
		{
			name: "missing service",
			args: map[string]any{
				"domain": "light",
				"format": "json",
			},
			wantError:    true,
			wantContains: "service is required",
		},
		{
			name: "empty service",
			args: map[string]any{
				"domain":  "light",
				"service": "",
				"format":  "json",
			},
			wantError:    true,
			wantContains: "service is required",
		},
		{
			name: "client error",
			args: map[string]any{
				"domain":  "light",
				"service": "turn_on",
				"format":  "json",
			},
			callServiceErr: errors.New("service call failed"),
			wantError:      true,
			wantContains:   "Error calling service",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &mockScriptClient{
				callServiceFn: func(_ context.Context, domain, service string, _ map[string]any) ([]homeassistant.Entity, error) {
					if wantDomain, _ := tt.args["domain"].(string); domain != wantDomain {
						t.Errorf("domain = %q, want %q", domain, wantDomain)
					}
					if wantService, _ := tt.args["service"].(string); service != wantService {
						t.Errorf("service = %q, want %q", service, wantService)
					}
					if tt.callServiceErr != nil {
						return nil, tt.callServiceErr
					}
					return tt.callServiceRes, nil
				},
			}

			h := NewScriptHandlers()
			result, err := h.handleCallService(context.Background(), client, tt.args)

			if err != nil {
				t.Errorf("handleCallService() returned error: %v", err)
				return
			}

			if result.IsError != tt.wantError {
				t.Errorf("IsError = %v, want %v", result.IsError, tt.wantError)
			}

			if len(result.Content) == 0 {
				t.Error("Content is empty")
				return
			}

			content := result.Content[0].Text
			if tt.wantContains != "" && !strings.Contains(content, tt.wantContains) {
				t.Errorf("Content = %q, want to contain %q", content, tt.wantContains)
			}
		})
	}
}

func TestScriptHandlers_CallService_ReturnResponse(t *testing.T) {
	t.Parallel()

	completeValue := strings.Repeat("x", 401)
	tests := []struct {
		name                 string
		args                 map[string]any
		response             map[string]any
		responseErr          error
		wantContains         string
		wantHeaderContains   string
		wantResponseCall     bool
		wantRegularCall      bool
		wantError            bool
		wantJSONResponseKey  bool
		wantNoStateSnapshots bool
	}{
		{
			name: "natural formats complete response",
			args: map[string]any{
				"domain":          "weather",
				"service":         "get_forecasts",
				"format":          "natural",
				"return_response": true,
				"data":            map[string]any{"entity_id": "weather.home"},
			},
			response: map[string]any{
				"weather.home": map[string]any{"forecast": completeValue},
			},
			wantContains:         completeValue,
			wantHeaderContains:   "weather.home",
			wantResponseCall:     true,
			wantNoStateSnapshots: true,
		},
		{
			name: "json contains complete response",
			args: map[string]any{
				"domain":          "recorder",
				"service":         "get_statistics",
				"format":          "json",
				"return_response": true,
			},
			response:            map[string]any{"sensor.temperature": map[string]any{"mean": 21.5}},
			wantResponseCall:    true,
			wantJSONResponseKey: true,
		},
		{
			name: "empty response is successful",
			args: map[string]any{
				"domain":          "recorder",
				"service":         "get_statistics",
				"return_response": true,
			},
			wantContains:     "service returned no response data",
			wantResponseCall: true,
		},
		{
			name: "response client error",
			args: map[string]any{
				"domain":          "weather",
				"service":         "get_forecasts",
				"return_response": true,
			},
			responseErr:      errors.New("response call failed"),
			wantContains:     "Error calling service",
			wantResponseCall: true,
			wantError:        true,
		},
		{
			name: "invalid response flag",
			args: map[string]any{
				"domain":          "weather",
				"service":         "get_forecasts",
				"return_response": "true",
			},
			wantContains: "must be a boolean",
			wantError:    true,
		},
		{
			name: "false uses regular service call",
			args: map[string]any{
				"domain":          "light",
				"service":         "turn_on",
				"return_response": false,
			},
			wantContains:     "OK Turned on",
			wantResponseCall: false,
			wantRegularCall:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var regularCalls int
			var responseCalls int
			client := &mockScriptClient{
				callServiceFn: func(_ context.Context, domain, service string, data map[string]any) ([]homeassistant.Entity, error) {
					if domain != tt.args["domain"] || service != tt.args["service"] {
						t.Errorf("CallService() received %s.%s, want %v.%v", domain, service, tt.args["domain"], tt.args["service"])
					}
					wantData, _ := tt.args["data"].(map[string]any)
					if !reflect.DeepEqual(data, wantData) {
						t.Errorf("CallService() data = %#v, want %#v", data, wantData)
					}
					regularCalls++
					return nil, nil
				},
				callServiceWithResponseFn: func(_ context.Context, domain, service string, data map[string]any) (map[string]any, error) {
					if domain != tt.args["domain"] || service != tt.args["service"] {
						t.Errorf("CallServiceWithResponse() received %s.%s, want %v.%v", domain, service, tt.args["domain"], tt.args["service"])
					}
					wantData, _ := tt.args["data"].(map[string]any)
					if !reflect.DeepEqual(data, wantData) {
						t.Errorf("CallServiceWithResponse() data = %#v, want %#v", data, wantData)
					}
					responseCalls++
					return tt.response, tt.responseErr
				},
			}
			if tt.wantNoStateSnapshots {
				client.getStateFn = func(context.Context, string) (*homeassistant.Entity, error) {
					t.Errorf("GetState called for response-type service")
					return nil, errors.New("unexpected state snapshot")
				}
			}

			result, err := NewScriptHandlers().handleCallService(context.Background(), client, tt.args)
			if err != nil {
				t.Fatalf("handleCallService() returned error: %v", err)
			}
			if result.IsError != tt.wantError {
				t.Errorf("IsError = %v, want %v", result.IsError, tt.wantError)
			}
			if len(result.Content) == 0 {
				t.Fatal("Content is empty")
			}
			content := result.Content[0].Text
			if !strings.Contains(content, tt.wantContains) {
				t.Errorf("Content = %q, want to contain %q", content, tt.wantContains)
			}
			if tt.wantHeaderContains != "" && !strings.Contains(content, tt.wantHeaderContains) {
				t.Errorf("Content = %q, want header to contain %q", content, tt.wantHeaderContains)
			}
			if got := responseCalls > 0; got != tt.wantResponseCall {
				t.Errorf("CallServiceWithResponse called = %v, want %v", got, tt.wantResponseCall)
			}
			if got := regularCalls > 0; got != tt.wantRegularCall {
				t.Errorf("CallService called = %v, want %v", got, tt.wantRegularCall)
			}
			if tt.wantJSONResponseKey {
				var parsed map[string]any
				if err := json.Unmarshal([]byte(content), &parsed); err != nil {
					t.Fatalf("response output is invalid JSON: %v", err)
				}
				if _, ok := parsed["response"]; !ok {
					t.Error("response output has no response key")
				}
			}
		})
	}
}

func TestBuildServiceData(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		args    map[string]any
		want    map[string]any
		wantErr string
	}{
		{name: "both absent", args: map[string]any{}, want: nil},
		{
			name: "data only",
			args: map[string]any{"data": map[string]any{"brightness": 255}},
			want: map[string]any{"brightness": 255},
		},
		{
			name: "target only",
			args: map[string]any{"target": map[string]any{"entity_id": "light.kitchen"}},
			want: map[string]any{"entity_id": "light.kitchen"},
		},
		{
			name: "disjoint keys",
			args: map[string]any{
				"data":   map[string]any{"brightness": 255},
				"target": map[string]any{"entity_id": "light.kitchen"},
			},
			want: map[string]any{"brightness": 255, "entity_id": "light.kitchen"},
		},
		{
			name: "entity_id in both: target wins",
			args: map[string]any{
				"data":   map[string]any{"entity_id": "light.from_data", "brightness": 255},
				"target": map[string]any{"entity_id": "light.from_target"},
			},
			want: map[string]any{"entity_id": "light.from_target", "brightness": 255},
		},
		{
			name: "empty target with data",
			args: map[string]any{
				"data":   map[string]any{"brightness": 255},
				"target": map[string]any{},
			},
			want: map[string]any{"brightness": 255},
		},
		{name: "target string", args: map[string]any{"target": "light.x"}, wantErr: "target must be an object"},
		{name: "target array", args: map[string]any{"target": []any{}}, wantErr: "target must be an object"},
		{name: "target nil", args: map[string]any{"target": nil}, wantErr: "target must be an object"},
		{name: "data string", args: map[string]any{"data": "light.x"}, wantErr: "data must be an object"},
		{name: "data array", args: map[string]any{"data": []any{}}, wantErr: "data must be an object"},
		{name: "data number", args: map[string]any{"data": 5.0}, wantErr: "data must be an object"},
		{name: "data nil is absent", args: map[string]any{"data": nil}, want: nil},
		{
			name: "data nil with target",
			args: map[string]any{"data": nil, "target": map[string]any{"entity_id": "light.kitchen"}},
			want: map[string]any{"entity_id": "light.kitchen"},
		},
		{name: "data empty object", args: map[string]any{"data": map[string]any{}}, want: map[string]any{}},
		{
			name:    "bad data with valid target",
			args:    map[string]any{"data": "x", "target": map[string]any{"entity_id": "light.kitchen"}},
			wantErr: "data must be an object",
		},
		{
			name:    "bad data and bad target reports data",
			args:    map[string]any{"data": "x", "target": "y"},
			wantErr: "data must be an object",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dataBefore, _ := tt.args["data"].(map[string]any)
			dataSnapshot := maps.Clone(dataBefore)
			targetBefore, _ := tt.args["target"].(map[string]any)
			targetSnapshot := maps.Clone(targetBefore)

			got, err := buildServiceData(tt.args)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("buildServiceData() error = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("buildServiceData() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("buildServiceData() mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(dataSnapshot, dataBefore); diff != "" {
				t.Errorf("caller's data map was mutated (-before +after):\n%s", diff)
			}
			if diff := cmp.Diff(targetSnapshot, targetBefore); diff != "" {
				t.Errorf("caller's target map was mutated (-before +after):\n%s", diff)
			}
		})
	}
}

func TestScriptHandlers_CallService_Target(t *testing.T) {
	t.Parallel()

	newClient := func(captured *map[string]any, calls *int, stateIDs *[]string) *mockScriptClient {
		return &mockScriptClient{
			callServiceFn: func(_ context.Context, _, _ string, data map[string]any) ([]homeassistant.Entity, error) {
				*calls++
				*captured = data
				return nil, nil
			},
			getStateFn: func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
				*stateIDs = append(*stateIDs, entityID)
				return nil, fmt.Errorf("%w: %s", homeassistant.ErrEntityNotFound, entityID)
			},
		}
	}

	t.Run("target entity_id reaches client and snapshotting", func(t *testing.T) {
		t.Parallel()

		var captured map[string]any
		var calls int
		var stateIDs []string
		client := newClient(&captured, &calls, &stateIDs)

		result, err := NewScriptHandlers().handleCallService(context.Background(), client, map[string]any{
			"domain":  "light",
			"service": "turn_on",
			"target":  map[string]any{"entity_id": "light.kitchen"},
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %s", result.Content[0].Text)
		}
		if diff := cmp.Diff(map[string]any{"entity_id": "light.kitchen"}, captured); diff != "" {
			t.Errorf("service data mismatch (-want +got):\n%s", diff)
		}
		if !slices.Contains(stateIDs, "light.kitchen") {
			t.Errorf("GetState requested %v, want light.kitchen among them", stateIDs)
		}
		if !strings.Contains(result.Content[0].Text, "light.kitchen") {
			t.Errorf("result %q does not mention light.kitchen", result.Content[0].Text)
		}
	})

	t.Run("data and target are merged", func(t *testing.T) {
		t.Parallel()

		var captured map[string]any
		var calls int
		var stateIDs []string
		client := newClient(&captured, &calls, &stateIDs)

		result, err := NewScriptHandlers().handleCallService(context.Background(), client, map[string]any{
			"domain":  "light",
			"service": "turn_on",
			"data":    map[string]any{"brightness": 255},
			"target":  map[string]any{"entity_id": "light.kitchen"},
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %s", result.Content[0].Text)
		}
		want := map[string]any{"brightness": 255, "entity_id": "light.kitchen"}
		if diff := cmp.Diff(want, captured); diff != "" {
			t.Errorf("service data mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("non-object target is refused before the call", func(t *testing.T) {
		t.Parallel()

		var captured map[string]any
		var calls int
		var stateIDs []string
		client := newClient(&captured, &calls, &stateIDs)

		result, err := NewScriptHandlers().handleCallService(context.Background(), client, map[string]any{
			"domain":  "light",
			"service": "turn_on",
			"target":  "light.kitchen",
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		if !result.IsError {
			t.Error("IsError = false, want true")
		}
		if !strings.Contains(result.Content[0].Text, "target must be an object") {
			t.Errorf("result %q does not contain %q", result.Content[0].Text, "target must be an object")
		}
		if calls != 0 {
			t.Errorf("CallService invoked %d times, want 0", calls)
		}
	})
}

func TestScriptHandlers_CallService_DataType(t *testing.T) {
	t.Parallel()

	newClient := func(captured *map[string]any, calls, responseCalls *int) *mockScriptClient {
		return &mockScriptClient{
			callServiceFn: func(_ context.Context, _, _ string, data map[string]any) ([]homeassistant.Entity, error) {
				*calls++
				*captured = data
				return nil, nil
			},
			callServiceWithResponseFn: func(context.Context, string, string, map[string]any) (map[string]any, error) {
				*responseCalls++
				return nil, nil
			},
			getStateFn: func(context.Context, string) (*homeassistant.Entity, error) {
				return nil, homeassistant.ErrEntityNotFound
			},
		}
	}

	refused := []struct {
		name string
		args map[string]any
	}{
		{
			name: "string data is refused before the call",
			args: map[string]any{"domain": "light", "service": "turn_on", "data": "light.kitchen"},
		},
		{
			name: "string data with a valid target is refused before the call",
			args: map[string]any{
				"domain": "light", "service": "turn_on",
				"data":   "light.kitchen",
				"target": map[string]any{"entity_id": "light.kitchen"},
			},
		},
		{
			name: "array data with return_response is refused before the call",
			args: map[string]any{"domain": "weather", "service": "get_forecasts", "data": []any{}, "return_response": true},
		},
	}
	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var captured map[string]any
			var calls, responseCalls int
			client := newClient(&captured, &calls, &responseCalls)

			result, err := NewScriptHandlers().handleCallService(context.Background(), client, tt.args)
			if err != nil {
				t.Fatalf("handleCallService() returned error: %v", err)
			}
			if !result.IsError {
				t.Error("IsError = false, want true")
			}
			if !strings.Contains(result.Content[0].Text, "data must be an object") {
				t.Errorf("result %q does not contain %q", result.Content[0].Text, "data must be an object")
			}
			if calls != 0 || responseCalls != 0 {
				t.Errorf("service invoked (CallService %d, CallServiceWithResponse %d), want 0 and 0", calls, responseCalls)
			}
		})
	}

	t.Run("data null calls the service with no data", func(t *testing.T) {
		t.Parallel()

		var captured map[string]any
		var calls, responseCalls int
		client := newClient(&captured, &calls, &responseCalls)

		result, err := NewScriptHandlers().handleCallService(context.Background(), client, map[string]any{
			"domain":  "light",
			"service": "turn_on",
			"data":    nil,
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %s", result.Content[0].Text)
		}
		if calls != 1 {
			t.Errorf("CallService invoked %d times, want 1", calls)
		}
		if captured != nil {
			t.Errorf("service data = %v, want nil", captured)
		}
	})
}

func TestScriptHandlers_CallService_NoWaitForTrigger(t *testing.T) {
	t.Parallel()

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})

	alwaysOn := func(getStateCalls *atomic.Int32) *mockScriptClient {
		return &mockScriptClient{
			callServiceFn: func(context.Context, string, string, map[string]any) ([]homeassistant.Entity, error) {
				return nil, nil
			},
			getStateFn: func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
				getStateCalls.Add(1)
				return &homeassistant.Entity{EntityID: entityID, State: "on"}, nil
			},
		}
	}

	assertQuiet := func(t *testing.T, result *mcp.ToolsCallResult, getStateCalls *atomic.Int32) string {
		t.Helper()
		if result.IsError {
			t.Fatalf("unexpected error result: %s", result.Content[0].Text)
		}
		text := result.Content[0].Text
		for _, unwanted := range []string{"warning", "State changes", "not confirmed"} {
			if strings.Contains(text, unwanted) {
				t.Errorf("result %q must not contain %q", text, unwanted)
			}
		}
		if n := getStateCalls.Load(); n != 0 {
			t.Errorf("GetState called %d times, want 0", n)
		}
		return text
	}

	t.Run("automation.trigger with data does not poll", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int32
		result, err := NewScriptHandlers().handleCallService(ctx, alwaysOn(&calls), map[string]any{
			"domain":  "automation",
			"service": "trigger",
			"data":    map[string]any{"entity_id": "automation.x"},
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		assertQuiet(t, result, &calls)
	})

	t.Run("automation.trigger with target does not poll and still names the entity", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int32
		result, err := NewScriptHandlers().handleCallService(ctx, alwaysOn(&calls), map[string]any{
			"domain":  "automation",
			"service": "trigger",
			"target":  map[string]any{"entity_id": "automation.x"},
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		text := assertQuiet(t, result, &calls)
		if !strings.Contains(text, "automation.x") {
			t.Errorf("result %q does not mention automation.x", text)
		}
	})

	t.Run("script.toggle with target does not poll and still names the entity", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int32
		result, err := NewScriptHandlers().handleCallService(ctx, alwaysOn(&calls), map[string]any{
			"domain":  "script",
			"service": "toggle",
			"target":  map[string]any{"entity_id": "script.morning_routine"},
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		text := assertQuiet(t, result, &calls)
		if !strings.Contains(text, "script.morning_routine") {
			t.Errorf("result %q does not mention script.morning_routine", text)
		}
	})

	t.Run("script called by object id does not poll", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int32
		result, err := NewScriptHandlers().handleCallService(ctx, alwaysOn(&calls), map[string]any{
			"domain":  "script",
			"service": "morning_routine",
			"data":    map[string]any{"entity_id": "script.morning_routine"},
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		assertQuiet(t, result, &calls)
	})

	t.Run("script.turn_on still does not poll", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int32
		result, err := NewScriptHandlers().handleCallService(ctx, alwaysOn(&calls), map[string]any{
			"domain":  "script",
			"service": "turn_on",
			"target":  map[string]any{"entity_id": "script.morning_routine"},
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		assertQuiet(t, result, &calls)
	})

	t.Run("script.turn_off still waits and reports an unconfirmed change", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int32
		result, err := NewScriptHandlers().handleCallService(ctx, alwaysOn(&calls), map[string]any{
			"domain":  "script",
			"service": "turn_off",
			"target":  map[string]any{"entity_id": "script.morning_routine"},
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %s", result.Content[0].Text)
		}
		if !strings.Contains(result.Content[0].Text, "state change not confirmed") {
			t.Errorf("result %q does not contain %q", result.Content[0].Text, "state change not confirmed")
		}
	})

	t.Run("automation.turn_on still waits and reports an unconfirmed change", func(t *testing.T) {
		t.Parallel()

		var calls atomic.Int32
		result, err := NewScriptHandlers().handleCallService(ctx, alwaysOn(&calls), map[string]any{
			"domain":  "automation",
			"service": "turn_on",
			"data":    map[string]any{"entity_id": "automation.x"},
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %s", result.Content[0].Text)
		}
		if !strings.Contains(result.Content[0].Text, "state change not confirmed") {
			t.Errorf("result %q does not contain %q", result.Content[0].Text, "state change not confirmed")
		}
	})

	t.Run("automation.turn_on reports the state flip", func(t *testing.T) {
		t.Parallel()

		var called atomic.Bool
		client := &mockScriptClient{
			callServiceFn: func(context.Context, string, string, map[string]any) ([]homeassistant.Entity, error) {
				called.Store(true)
				return nil, nil
			},
			getStateFn: func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
				state := "off"
				if called.Load() {
					state = "on"
				}
				return &homeassistant.Entity{EntityID: entityID, State: state}, nil
			},
		}

		result, err := NewScriptHandlers().handleCallService(ctx, client, map[string]any{
			"domain":  "automation",
			"service": "turn_on",
			"data":    map[string]any{"entity_id": "automation.x"},
		})
		if err != nil {
			t.Fatalf("handleCallService() returned error: %v", err)
		}
		if result.IsError {
			t.Fatalf("unexpected error result: %s", result.Content[0].Text)
		}
		if !strings.Contains(result.Content[0].Text, "State changes: automation.x: off → on") {
			t.Errorf("result %q does not contain the off → on state change", result.Content[0].Text)
		}
	})
}

func TestScriptHandlers_CallService_ReturnResponseTarget(t *testing.T) {
	t.Parallel()

	var captured map[string]any
	client := &mockScriptClient{
		callServiceWithResponseFn: func(_ context.Context, _, _ string, data map[string]any) (map[string]any, error) {
			captured = data
			return map[string]any{"weather.home": map[string]any{"forecast": "sunny"}}, nil
		},
	}

	result, err := NewScriptHandlers().handleCallService(context.Background(), client, map[string]any{
		"domain":          "weather",
		"service":         "get_forecasts",
		"return_response": true,
		"target":          map[string]any{"entity_id": "weather.home"},
	})
	if err != nil {
		t.Fatalf("handleCallService() returned error: %v", err)
	}
	if result.IsError {
		t.Fatalf("unexpected error result: %s", result.Content[0].Text)
	}
	if got := captured["entity_id"]; got != "weather.home" {
		t.Errorf("response call data entity_id = %v, want weather.home (data %#v)", got, captured)
	}
}

func TestCallServiceTool_Schema(t *testing.T) {
	tool := NewScriptHandlers().callServiceTool()

	if len(tool.InputSchema.Properties) != 6 {
		t.Fatalf("property count = %d, want 6", len(tool.InputSchema.Properties))
	}
	targetSchema, ok := tool.InputSchema.Properties["target"]
	if !ok {
		t.Fatal("target property is missing")
	}
	if targetSchema.Type != "object" {
		t.Errorf("target type = %q, want object", targetSchema.Type)
	}
	responseSchema, ok := tool.InputSchema.Properties["return_response"]
	if !ok {
		t.Fatal("return_response property is missing")
	}
	if responseSchema.Type != "boolean" {
		t.Errorf("return_response type = %q, want boolean", responseSchema.Type)
	}
	if len(tool.InputSchema.Required) != 2 || tool.InputSchema.Required[0] != "domain" || tool.InputSchema.Required[1] != "service" {
		t.Errorf("required = %#v, want [domain service]", tool.InputSchema.Required)
	}
}

func TestExtractEntityTargets(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		data     map[string]any
		expected []string
	}{
		{
			name:     "nil data",
			data:     nil,
			expected: []string{},
		},
		{
			name:     "no entity_id",
			data:     map[string]any{"brightness": 255},
			expected: []string{},
		},
		{
			name:     "single string entity_id",
			data:     map[string]any{"entity_id": "light.bedroom"},
			expected: []string{"light.bedroom"},
		},
		{
			name: "[]any slice entity_id",
			data: map[string]any{
				"entity_id": []any{"light.bedroom", "light.kitchen"},
			},
			expected: []string{"light.bedroom", "light.kitchen"},
		},
		{
			name: "[]string slice entity_id",
			data: map[string]any{
				"entity_id": []string{"light.bedroom", "light.kitchen"},
			},
			expected: []string{"light.bedroom", "light.kitchen"},
		},
		{
			name:     "empty string entity_id",
			data:     map[string]any{"entity_id": ""},
			expected: []string{},
		},
		{
			name: "empty []any slice",
			data: map[string]any{
				"entity_id": []any{},
			},
			expected: []string{},
		},
		{
			name: "mixed valid and invalid in []any",
			data: map[string]any{
				"entity_id": []any{"light.bedroom", 123, "light.kitchen"},
			},
			expected: []string{"light.bedroom", "light.kitchen"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := extractEntityTargets(tt.data)
			if len(got) != len(tt.expected) {
				t.Errorf("extractEntityTargets() length = %d, want %d", len(got), len(tt.expected))
				return
			}
			for i, exp := range tt.expected {
				if got[i] != exp {
					t.Errorf("extractEntityTargets()[%d] = %q, want %q", i, got[i], exp)
				}
			}
		})
	}
}

func TestCallService_JSONIsPure(t *testing.T) {
	t.Parallel()

	ctx := mcp.WithWaitConfig(context.Background(), mcp.WaitConfig{Timeout: 50 * time.Millisecond, PollInterval: 5 * time.Millisecond})
	args := map[string]any{"domain": "light", "service": "turn_on", "data": map[string]any{"entity_id": "light.a"}, "format": "json"}
	client := func(flips bool) *mockScriptClient {
		var called atomic.Bool
		return &mockScriptClient{
			callServiceFn: func(context.Context, string, string, map[string]any) ([]homeassistant.Entity, error) {
				called.Store(true)
				return nil, nil
			},
			getStateFn: func(_ context.Context, entityID string) (*homeassistant.Entity, error) {
				state := "off"
				if flips && called.Load() {
					state = "on"
				}
				return &homeassistant.Entity{EntityID: entityID, State: state}, nil
			},
		}
	}

	t.Run("confirmed change is a field", func(t *testing.T) {
		t.Parallel()

		result, err := NewScriptHandlers().handleCallService(ctx, client(true), args)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		fields := jsonObjectFields(t, pureJSONText(t, result))
		want := compactJSON(t, `[{"entity_id":"light.a","old_state":"off","new_state":"on"}]`)
		if fields["state_changes"] != want {
			t.Errorf("state_changes = %s, want %s", fields["state_changes"], want)
		}
		if len(result.Content) != 1 {
			t.Errorf("len(Content) = %d, want 1", len(result.Content))
		}
	})

	t.Run("unconfirmed change is a WARNING block", func(t *testing.T) {
		t.Parallel()

		result, err := NewScriptHandlers().handleCallService(ctx, client(false), args)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, has := jsonObjectFields(t, pureJSONText(t, result))["state_changes"]; has {
			t.Error("no confirmed change, so no state_changes field")
		}
		if len(result.Content) != 2 {
			t.Fatalf("len(Content) = %d, want 2 (JSON + WARNING)", len(result.Content))
		}
		if got, want := result.Content[1].Text, "WARNING: state change not confirmed within timeout for: light.a"; got != want {
			t.Errorf("warning = %q, want %q", got, want)
		}
	})
}
