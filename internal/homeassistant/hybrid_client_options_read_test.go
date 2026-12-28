package homeassistant

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestExtractOptionsFromSchema_SkipsNilSuggestedValue is a regression test for a
// bug where a field whose suggested_value is JSON null (key present, value nil -
// which Home Assistant reports for an optional field left unset at creation)
// was included in the extracted options map as a literal nil, which then got
// resubmitted to Home Assistant's Options Flow API as an explicit null and
// rejected as a type error. A field must be omitted from the result exactly
// like a genuinely-absent field would be - but a real zero value (e.g. 0.0)
// must NOT be treated the same as nil and must still be included.
// TestGetConfigEntryOptions_WalksAllStepsAndAborts is a regression test for
// #202's underlying visibility gap: reading only the first form step's
// schema made every value living on a later step (e.g. generic_thermostat's
// presets) invisible to manage_helper get_details, even though update could
// (after this fix) write them. This asserts every step's values are merged
// into the result. Neither mock response sets LastStep (simulating an HA
// version, or a step, that doesn't report it), so the walk must submit the
// final step to discover there is nothing more - which does commit it
// (create_entry), a harmless no-op since only round-tripped current values
// are ever sent. The flow is aborted afterward regardless.
func TestGetConfigEntryOptions_WalksAllStepsAndAborts(t *testing.T) {
	t.Parallel()

	var abortedFlowID string
	step := 0
	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{
				FlowID: "flow-read",
				Type:   flowTypeForm,
				StepID: "init",
				DataSchema: []OptionsFlowField{
					{Name: "heater", Description: map[string]any{"suggested_value": "switch.heater"}},
				},
			}, nil
		},
		submitConfigEntryOptionsFlowStepFunc: func(context.Context, string, map[string]any) (*OptionsFlowResult, error) {
			step++
			if step == 1 {
				return &OptionsFlowResult{
					FlowID: "flow-read",
					Type:   flowTypeForm,
					StepID: "presets",
					DataSchema: []OptionsFlowField{
						{Name: "away_temp", Description: map[string]any{"suggested_value": 16.0}},
					},
				}, nil
			}
			return &OptionsFlowResult{FlowID: "flow-read", Type: flowTypeCreateEntry}, nil
		},
		abortConfigEntryOptionsFlowFunc: func(_ context.Context, flowID string) error {
			abortedFlowID = flowID
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	options, err := client.GetConfigEntryOptions(context.Background(), "config-read")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := map[string]any{"heater": "switch.heater", "away_temp": 16.0}
	if !reflect.DeepEqual(options, want) {
		t.Errorf("GetConfigEntryOptions() = %v, want %v (values from both steps merged)", options, want)
	}
	if step != 2 {
		t.Fatalf("got %d submissions, want 2 (submitting the last step is how its absence of a successor is discovered)", step)
	}
	if abortedFlowID != "flow-read" {
		t.Errorf("aborted flow id = %q, want %q", abortedFlowID, "flow-read")
	}
}

// TestGetConfigEntryOptions_StopsAtLastStepWithoutSubmittingIt is the
// side-effect-free counterpart: when HA reports last_step:true on a step's
// own response, that step's values can be read directly from its schema
// without ever submitting it - avoiding the harmless-but-unnecessary
// create_entry commit the fallback path above accepts.
func TestGetConfigEntryOptions_StopsAtLastStepWithoutSubmittingIt(t *testing.T) {
	t.Parallel()

	trueVal := true
	submitCount := 0
	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{
				FlowID: "flow-last",
				Type:   flowTypeForm,
				StepID: "init",
				DataSchema: []OptionsFlowField{
					{Name: "heater", Description: map[string]any{"suggested_value": "switch.heater"}},
				},
			}, nil
		},
		submitConfigEntryOptionsFlowStepFunc: func(context.Context, string, map[string]any) (*OptionsFlowResult, error) {
			submitCount++
			return &OptionsFlowResult{
				FlowID:   "flow-last",
				Type:     flowTypeForm,
				StepID:   "presets",
				LastStep: &trueVal,
				DataSchema: []OptionsFlowField{
					{Name: "away_temp", Description: map[string]any{"suggested_value": 16.0}},
				},
			}, nil
		},
		abortConfigEntryOptionsFlowFunc: func(context.Context, string) error { return nil },
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	options, err := client.GetConfigEntryOptions(context.Background(), "config-last")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := map[string]any{"heater": "switch.heater", "away_temp": 16.0}
	if !reflect.DeepEqual(options, want) {
		t.Errorf("GetConfigEntryOptions() = %v, want %v", options, want)
	}
	if submitCount != 1 {
		t.Errorf("submit called %d times, want 1 (the last step's values are read from its own response, never submitted)", submitCount)
	}
}

func TestExtractOptionsFromSchema_SkipsNilSuggestedValue(t *testing.T) {
	t.Parallel()

	schema := []OptionsFlowField{
		{Name: "upper", Description: map[string]any{"suggested_value": 50.0}},
		{Name: "lower", Description: map[string]any{"suggested_value": nil}},
		{Name: "hysteresis", Description: map[string]any{"suggested_value": 0.0}},
	}

	options := extractOptionsFromSchema(schema)

	if _, present := options["lower"]; present {
		t.Errorf("extractOptionsFromSchema should omit a field whose suggested_value is nil (JSON null), got: %v", options)
	}
	if options["upper"] != 50.0 {
		t.Errorf("upper should be 50.0, got %v", options["upper"])
	}
	if options["hysteresis"] != 0.0 {
		t.Errorf("hysteresis (a real zero value, not nil) must still be included, got %v", options["hysteresis"])
	}
}

// templateBinarySensorOptionsStep builds the options-flow step HA serves for
// a template binary_sensor: top-level state/device_id plus the expandable
// additional_options section holding availability and both delays.
func templateBinarySensorOptionsStep(lastStep *bool) *OptionsFlowResult {
	return &OptionsFlowResult{
		FlowID:   "flow-tpl",
		Type:     flowTypeForm,
		StepID:   "binary_sensor",
		LastStep: lastStep,
		DataSchema: []OptionsFlowField{
			{Name: "state", Description: map[string]any{"suggested_value": "{{ is_state('input_boolean.x','on') }}"}},
			{Name: "device_id", Description: map[string]any{"suggested_value": "dev1"}},
			{
				Name: "additional_options",
				Type: "expandable",
				Schema: []OptionsFlowField{
					{Name: "availability", Description: map[string]any{"suggested_value": "{{ true }}"}},
					{Name: "delay_on", Description: map[string]any{"suggested_value": map[string]any{"hours": 0.0, "minutes": 0.0, "seconds": 5.0}}},
					{Name: "delay_off", Description: map[string]any{"suggested_value": map[string]any{"hours": 0.0, "minutes": 3.0, "seconds": 0.0}}},
				},
			},
		},
	}
}

func flatTemplateBinarySensorOptions() map[string]any {
	return map[string]any{
		"state":        "{{ is_state('input_boolean.x','on') }}",
		"device_id":    "dev1",
		"availability": "{{ true }}",
		"delay_on":     map[string]any{"hours": 0.0, "minutes": 0.0, "seconds": 5.0},
		"delay_off":    map[string]any{"hours": 0.0, "minutes": 3.0, "seconds": 0.0},
	}
}

func TestGetConfigEntryOptions_FlattensTemplateAdditionalOptions(t *testing.T) {
	t.Parallel()

	trueVal := true
	submitCount := 0
	abortCount := 0
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
			return templateBinarySensorOptionsStep(&trueVal), nil
		},
		submitConfigEntryOptionsFlowStepFunc: func(context.Context, string, map[string]any) (*OptionsFlowResult, error) {
			submitCount++
			return &OptionsFlowResult{FlowID: "flow-tpl", Type: flowTypeCreateEntry}, nil
		},
		abortConfigEntryOptionsFlowFunc: func(context.Context, string) error {
			abortCount++
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(&mockWSOperations{}, mockREST)
	options, err := client.GetConfigEntryOptions(context.Background(), "config-tpl")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !reflect.DeepEqual(options, flatTemplateBinarySensorOptions()) {
		t.Errorf("GetConfigEntryOptions() = %v, want %v", options, flatTemplateBinarySensorOptions())
	}
	if _, found := options["additional_options"]; found {
		t.Errorf("options still carry the additional_options section key: %v", options)
	}
	if submitCount != 0 {
		t.Errorf("submit called %d times, want 0 on a last_step form", submitCount)
	}
	if abortCount != 1 {
		t.Errorf("abort called %d times, want 1", abortCount)
	}
}

// TestGetConfigEntryOptions_AdvanceSubmitsNestedSection pins that flattening
// applies only to the returned options. The submission that advances the read
// walk must stay nested exactly as HA serialized it: HA's
// _update_and_remove_omitted_optional_keys would pop a missing
// additional_options on the no-op commit, deleting availability and delays.
func TestGetConfigEntryOptions_AdvanceSubmitsNestedSection(t *testing.T) {
	t.Parallel()

	var captured map[string]any
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
			return templateBinarySensorOptionsStep(nil), nil
		},
		submitConfigEntryOptionsFlowStepFunc: func(_ context.Context, _ string, data map[string]any) (*OptionsFlowResult, error) {
			captured = data
			return &OptionsFlowResult{FlowID: "flow-tpl", Type: flowTypeCreateEntry}, nil
		},
		abortConfigEntryOptionsFlowFunc: func(context.Context, string) error { return nil },
	}

	client := NewHybridClientWithInterfaces(&mockWSOperations{}, mockREST)
	options, err := client.GetConfigEntryOptions(context.Background(), "config-tpl")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	section, ok := captured["additional_options"].(map[string]any)
	if !ok {
		t.Fatalf("submitted payload additional_options = %v (%T), want a nested map", captured["additional_options"], captured["additional_options"])
	}
	if section["availability"] != "{{ true }}" {
		t.Errorf("submitted additional_options.availability = %v, want %q", section["availability"], "{{ true }}")
	}
	if _, found := captured["availability"]; found {
		t.Errorf("submitted payload has a top-level availability; the advance submission must stay nested: %v", captured)
	}
	if !reflect.DeepEqual(options, flatTemplateBinarySensorOptions()) {
		t.Errorf("GetConfigEntryOptions() = %v, want flat %v", options, flatTemplateBinarySensorOptions())
	}
}

// TestGetConfigEntryOptions_MenuNavigationFailureAbortsInitFlow pins that a
// failed menu navigation neither panics (the deferred abort once read the
// reassigned, nil result) nor leaves the flow dangling in HA: the abort runs
// with the flow id the init call returned.
func TestGetConfigEntryOptions_MenuNavigationFailureAbortsInitFlow(t *testing.T) {
	t.Parallel()

	var abortedFlowID string
	mockWS := &mockWSOperations{
		getConfigEntryFunc: func(context.Context, string) (*ConfigEntryFull, error) {
			return nil, errors.New("ws down")
		},
	}
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{
				FlowID:      "flow-menu",
				Type:        flowTypeMenu,
				MenuOptions: []string{"sensor", "binary_sensor"},
			}, nil
		},
		abortConfigEntryOptionsFlowFunc: func(_ context.Context, flowID string) error {
			abortedFlowID = flowID
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	options, err := client.GetConfigEntryOptions(context.Background(), "config-menu")

	if err == nil || !strings.Contains(err.Error(), "ws down") {
		t.Errorf("GetConfigEntryOptions() error = %v, want the menu navigation error", err)
	}
	if options != nil {
		t.Errorf("GetConfigEntryOptions() = %v, want nil on error", options)
	}
	if abortedFlowID != "flow-menu" {
		t.Errorf("aborted flow id = %q, want %q", abortedFlowID, "flow-menu")
	}
}

// TestGetConfigEntryOptions_SubmitFailureMidWalkReturnsError pins that a
// genuine submit failure while walking the steps (transport error, HA error
// response, context expiry) is reported instead of silently returning the
// partial merge of the steps read so far - and the flow is still aborted.
func TestGetConfigEntryOptions_SubmitFailureMidWalkReturnsError(t *testing.T) {
	t.Parallel()

	var abortedFlowID string
	submits := 0
	mockWS := &mockWSOperations{}
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{
				FlowID: "flow-walk",
				Type:   flowTypeForm,
				StepID: "init",
				DataSchema: []OptionsFlowField{
					{Name: "heater", Description: map[string]any{"suggested_value": "switch.heater"}},
				},
			}, nil
		},
		submitConfigEntryOptionsFlowStepFunc: func(context.Context, string, map[string]any) (*OptionsFlowResult, error) {
			submits++
			if submits == 1 {
				return &OptionsFlowResult{
					FlowID: "flow-walk",
					Type:   flowTypeForm,
					StepID: "presets",
					DataSchema: []OptionsFlowField{
						{Name: "away_temp", Description: map[string]any{"suggested_value": 16.0}},
					},
				}, nil
			}
			return nil, context.DeadlineExceeded
		},
		abortConfigEntryOptionsFlowFunc: func(_ context.Context, flowID string) error {
			abortedFlowID = flowID
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(mockWS, mockREST)
	options, err := client.GetConfigEntryOptions(context.Background(), "config-walk")

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("GetConfigEntryOptions() error = %v, want wrapped context.DeadlineExceeded", err)
	}
	if err != nil && !strings.Contains(err.Error(), "presets") {
		t.Errorf("error %q should name the step whose submission failed", err)
	}
	if options != nil {
		t.Errorf("GetConfigEntryOptions() = %v, want nil (no silent partial result)", options)
	}
	if abortedFlowID != "flow-walk" {
		t.Errorf("aborted flow id = %q, want %q", abortedFlowID, "flow-walk")
	}
}

// TestGetConfigEntryOptions_MarksRequestsReadOnly pins that the options-flow
// navigation GetConfigEntryOptions runs purely to read (init, step submits,
// abort) is marked read-only, so a timeout there is not "outcome unknown".
func TestGetConfigEntryOptions_MarksRequestsReadOnly(t *testing.T) {
	t.Parallel()

	var initRO, submitRO, abortRO bool
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(ctx context.Context, _ string) (*OptionsFlowResult, error) {
			initRO = isReadOnlyRequest(ctx)
			return &OptionsFlowResult{
				FlowID:     "flow-ro",
				Type:       flowTypeForm,
				StepID:     "init",
				DataSchema: []OptionsFlowField{{Name: "heater", Description: map[string]any{"suggested_value": "switch.heater"}}},
			}, nil
		},
		submitConfigEntryOptionsFlowStepFunc: func(ctx context.Context, _ string, _ map[string]any) (*OptionsFlowResult, error) {
			submitRO = isReadOnlyRequest(ctx)
			return &OptionsFlowResult{FlowID: "flow-ro", Type: "create_entry"}, nil
		},
		abortConfigEntryOptionsFlowFunc: func(ctx context.Context, _ string) error {
			abortRO = isReadOnlyRequest(ctx)
			return nil
		},
	}

	client := NewHybridClientWithInterfaces(&mockWSOperations{}, mockREST)
	if _, err := client.GetConfigEntryOptions(context.Background(), "config-ro"); err != nil {
		t.Fatalf("GetConfigEntryOptions() error = %v", err)
	}
	if !initRO || !submitRO || !abortRO {
		t.Errorf("read-only marker: init=%v submit=%v abort=%v, want all true", initRO, submitRO, abortRO)
	}
}

// TestGetConfigEntryOptions_BenignWalkEndingsReturnMergedOptions pins that a
// flow which finishes on submit (create_entry or abort) is the normal end of
// the walk, not a failure.
func TestGetConfigEntryOptions_BenignWalkEndingsReturnMergedOptions(t *testing.T) {
	t.Parallel()

	for _, endType := range []string{flowTypeCreateEntry, "abort"} {
		t.Run(endType, func(t *testing.T) {
			t.Parallel()
			mockREST := &mockRESTOperations{
				initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
					return &OptionsFlowResult{
						FlowID: "flow-end",
						Type:   flowTypeForm,
						StepID: "init",
						DataSchema: []OptionsFlowField{
							{Name: "sampling_size", Description: map[string]any{"suggested_value": 20.0}},
						},
					}, nil
				},
				submitConfigEntryOptionsFlowStepFunc: func(context.Context, string, map[string]any) (*OptionsFlowResult, error) {
					return &OptionsFlowResult{FlowID: "flow-end", Type: endType}, nil
				},
				abortConfigEntryOptionsFlowFunc: func(context.Context, string) error { return nil },
			}

			client := NewHybridClientWithInterfaces(&mockWSOperations{}, mockREST)
			options, err := client.GetConfigEntryOptions(context.Background(), "config-end")

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			want := map[string]any{"sampling_size": 20.0}
			if !reflect.DeepEqual(options, want) {
				t.Errorf("GetConfigEntryOptions() = %v, want %v", options, want)
			}
		})
	}
}

// bufferingTransport reads each response body fully, then runs afterResponse,
// so a test can cancel the caller's context between two requests of one call
// without racing the body read of the response just received.
type bufferingTransport struct {
	next          http.RoundTripper
	afterResponse func(*http.Request)
}

func (b *bufferingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := b.next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	if b.afterResponse != nil {
		b.afterResponse(req)
	}
	return resp, nil
}

// TestGetConfigEntryOptions_AbortIsBounded pins #417: the deferred options-flow
// abort runs detached from the caller's ctx, so it must carry its own deadline
// (optionsFlowAbortTimeout) - a Home Assistant that never answers the abort
// DELETE must not hold the call past the tool-call budget.
func TestGetConfigEntryOptions_AbortIsBounded(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		cancelInInit bool
	}{
		{name: "live parent ctx"},
		{name: "parent ctx canceled after init", cancelInInit: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var abortSeen atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodDelete {
					abortSeen.Store(true)
					// Block until the abort request's own context ends, capped
					// so a regression fails the test instead of hanging it.
					select {
					case <-r.Context().Done():
					case <-time.After(10 * time.Second):
					}
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"flow_id":"flow-bound","type":"form","step_id":"init","last_step":true,"data_schema":[{"name":"heater","description":{"suggested_value":"switch.heater"}}]}`)
			}))
			defer server.Close()

			rest := NewRESTClientWithConfig(server.URL, "token", DefaultRESTClientConfig())
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tt.cancelInInit {
				rest.httpClient.Transport = &bufferingTransport{
					next: rest.httpClient.Transport,
					afterResponse: func(req *http.Request) {
						if req.Method == http.MethodPost {
							cancel()
						}
					},
				}
			}
			client := NewHybridClientWithInterfaces(&mockWSOperations{}, rest)

			start := time.Now()
			options, err := client.GetConfigEntryOptions(ctx, "config-bound")
			elapsed := time.Since(start)

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(options, map[string]any{"heater": "switch.heater"}) {
				t.Errorf("GetConfigEntryOptions() = %v, want heater=switch.heater", options)
			}
			if !abortSeen.Load() {
				t.Error("the abort DELETE was never received")
			}
			if limit := optionsFlowAbortTimeout + time.Second; elapsed >= limit {
				t.Errorf("GetConfigEntryOptions took %v, want < %v (abort must be bounded by optionsFlowAbortTimeout)", elapsed, limit)
			}
		})
	}
}

// TestGetConfigEntryOptions_AbortContext pins what the detached abort context
// keeps and drops: the caller's cancellation is dropped, the read-only marker
// (a context value) is kept, and a deadline is added.
func TestGetConfigEntryOptions_AbortContext(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Inspected inside the abort call: the ctx is canceled once the call returns.
	var aborted, readOnly, hasDeadline bool
	var ctxErr error
	var remaining time.Duration
	trueVal := true
	mockREST := &mockRESTOperations{
		initConfigEntryOptionsFlowFunc: func(context.Context, string) (*OptionsFlowResult, error) {
			return &OptionsFlowResult{FlowID: "flow-ctx", Type: flowTypeForm, StepID: "init", LastStep: &trueVal}, nil
		},
		abortConfigEntryOptionsFlowFunc: func(c context.Context, _ string) error {
			aborted = true
			ctxErr = c.Err()
			readOnly = isReadOnlyRequest(c)
			if deadline, ok := c.Deadline(); ok {
				hasDeadline = true
				remaining = time.Until(deadline)
			}
			return nil
		},
	}
	client := NewHybridClientWithInterfaces(&mockWSOperations{}, mockREST)

	// Cancel the caller's ctx before the call returns: the abort must still
	// run on a live context.
	cancel()
	if _, err := client.GetConfigEntryOptions(ctx, "config-ctx"); err != nil {
		// init ignores ctx in the mock, so only the abort ctx is under test.
		t.Fatalf("unexpected error: %v", err)
	}

	if !aborted {
		t.Fatal("abort was not called")
	}
	if ctxErr != nil {
		t.Errorf("abort ctx is already done (%v), want detached from the caller's cancellation", ctxErr)
	}
	if !readOnly {
		t.Error("abort ctx lost the read-only marker")
	}
	if !hasDeadline {
		t.Fatal("abort ctx has no deadline")
	}
	if remaining > optionsFlowAbortTimeout {
		t.Errorf("abort deadline is %v away, want <= %v", remaining, optionsFlowAbortTimeout)
	}
}
