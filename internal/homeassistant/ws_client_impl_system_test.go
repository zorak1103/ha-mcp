package homeassistant

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func statStrPtr(s string) *string { return &s }
func statBoolPtr(b bool) *bool    { return &b }

// TestWSClientImpl_RecorderStatisticsCommands pins the recorder statistics
// WebSocket command names, params, and response parsing.
func TestWSClientImpl_RecorderStatisticsCommands(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		wantCmd    string
		wantParams map[string]any // subset that must be present; nil to skip
		mockResult any
		invoke     func(ctx context.Context, c *wsClientImpl) (any, error)
		verify     func(t *testing.T, gotParams map[string]any, got any)
	}{
		{
			name:    "ListStatisticIDs without filter omits statistic_type",
			wantCmd: "recorder/list_statistic_ids",
			mockResult: []StatisticMeta{{
				StatisticID:    "sensor.battery",
				Source:         "recorder",
				StatisticsUnit: statStrPtr("mV"),
				HasMean:        statBoolPtr(true),
				HasSum:         statBoolPtr(false),
			}},
			invoke: func(ctx context.Context, c *wsClientImpl) (any, error) {
				return c.ListStatisticIDs(ctx, "")
			},
			verify: func(t *testing.T, gotParams map[string]any, got any) {
				t.Helper()
				if _, exists := gotParams["statistic_type"]; exists {
					t.Errorf("params must not contain statistic_type when no filter given, got %v", gotParams)
				}
				metas, ok := got.([]StatisticMeta)
				if !ok {
					t.Fatalf("result type %T, want []StatisticMeta", got)
				}
				if len(metas) != 1 || metas[0].StatisticID != "sensor.battery" || metas[0].Source != "recorder" {
					t.Errorf("parsed metas = %+v, want one battery entry", metas)
				}
			},
		},
		{
			name:       "ListStatisticIDs forwards statistic_type filter",
			wantCmd:    "recorder/list_statistic_ids",
			wantParams: map[string]any{"statistic_type": "mean"},
			mockResult: []StatisticMeta{},
			invoke: func(ctx context.Context, c *wsClientImpl) (any, error) {
				return c.ListStatisticIDs(ctx, "mean")
			},
			verify: func(t *testing.T, _ map[string]any, got any) {
				t.Helper()
				if metas, ok := got.([]StatisticMeta); !ok || len(metas) != 0 {
					t.Errorf("result = %v, want empty slice", got)
				}
			},
		},
		{
			name:    "ValidateStatistics parses issues map",
			wantCmd: "recorder/validate_statistics",
			mockResult: map[string]any{
				"sensor.orphaned": []map[string]any{
					{"type": "no_state", "data": map[string]any{"start": "2026-01-01T00:00:00+00:00"}},
				},
			},
			invoke: func(ctx context.Context, c *wsClientImpl) (any, error) {
				return c.ValidateStatistics(ctx)
			},
			verify: func(t *testing.T, gotParams map[string]any, got any) {
				t.Helper()
				if gotParams != nil {
					t.Errorf("validate_statistics takes no params, got %v", gotParams)
				}
				issues, ok := got.(map[string][]StatisticValidationIssue)
				if !ok {
					t.Fatalf("result type %T, want map[string][]StatisticValidationIssue", got)
				}
				if len(issues) != 1 {
					t.Fatalf("got %d entries, want 1", len(issues))
				}
				list := issues["sensor.orphaned"]
				if len(list) != 1 || list[0].Type != "no_state" || list[0].Data["start"] != "2026-01-01T00:00:00+00:00" {
					t.Errorf("parsed issues = %+v, want one no_state issue", list)
				}
			},
		},
		{
			name:       "ClearStatistics sends statistic_ids",
			wantCmd:    "recorder/clear_statistics",
			mockResult: map[string]any{},
			invoke: func(ctx context.Context, c *wsClientImpl) (any, error) {
				return nil, c.ClearStatistics(ctx, []string{"sensor.a", "sensor.b"})
			},
			verify: func(t *testing.T, gotParams map[string]any, _ any) {
				t.Helper()
				raw, ok := gotParams["statistic_ids"]
				if !ok {
					t.Fatalf("params missing statistic_ids, got %v", gotParams)
				}
				ids, ok := raw.([]string)
				if !ok {
					t.Fatalf("statistic_ids type %T, want []string", raw)
				}
				if len(ids) != 2 || ids[0] != "sensor.a" || ids[1] != "sensor.b" {
					t.Errorf("statistic_ids = %v, want [sensor.a sensor.b]", ids)
				}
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

			got, err := tt.invoke(context.Background(), c)
			if err != nil {
				t.Fatalf("%s returned error: %v", tt.name, err)
			}

			if gotCmd != tt.wantCmd {
				t.Errorf("%s sent command %q, want %q", tt.name, gotCmd, tt.wantCmd)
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

			tt.verify(t, gotParams, got)
		})
	}
}

// TestWSClientImpl_GetStatistics_WindowAndOrder pins that the window is sent as given and that rows
// follow the request order: cursor pagination needs the same order on every call.
func TestWSClientImpl_GetStatistics_WindowAndOrder(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 3)
	ids := []string{"sensor.d", "sensor.a", "sensor.c", "sensor.b", "sensor.a"}
	impl := newWSClientImplWithSender(&mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, params map[string]any) (*WSResultMessage, error) {
			if params["start_time"] != "2026-02-01T00:00:00Z" || params["end_time"] != "2026-02-04T00:00:00Z" {
				t.Errorf("window = %v to %v", params["start_time"], params["end_time"])
			}
			return makeWSResultMsg(map[string][]StatisticsResult{
				"sensor.a": {{Start: 1}, {Start: 2}}, "sensor.b": {{Start: 1}}, "sensor.c": {{Start: 1}}, "sensor.d": {{Start: 1}},
			}), nil
		},
	})

	for range 20 {
		stats, err := impl.GetStatistics(context.Background(), ids, "day", start, end)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		got := make([]string, 0, len(stats))
		for _, s := range stats {
			got = append(got, s.StatisticID)
		}
		if want := []string{"sensor.d", "sensor.a", "sensor.a", "sensor.c", "sensor.b"}; !slices.Equal(got, want) {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
}

func TestWSClientImpl_GetStatistics(t *testing.T) {
	t.Parallel()

	// Simulate real HA API response: statistic_id is only in map key, not in entries
	statsData := map[string][]StatisticsResult{
		"sensor.energy": {
			{Mean: float64Ptr(100.5)}, // StatisticID intentionally empty
			{Mean: float64Ptr(102.3)}, // StatisticID intentionally empty
		},
		"sensor.power": {
			{Mean: float64Ptr(50.0)}, // StatisticID intentionally empty
		},
	}

	impl := newWSClientImplWithSender(&mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "recorder/statistics_during_period" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			if params["period"] != "hour" {
				t.Errorf("period mismatch: got %v, want hour", params["period"])
			}
			return makeWSResultMsg(statsData), nil
		},
	})

	ctx := context.Background()
	stats, err := impl.GetStatistics(ctx, []string{"sensor.energy", "sensor.power"}, "hour", time.Now().Add(-24*time.Hour), time.Now())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(stats) != 3 {
		t.Errorf("got %d stats, want 3", len(stats))
	}

	// Verify that StatisticID is populated from map key
	energyCount, powerCount := 0, 0
	for _, stat := range stats {
		if stat.StatisticID == "" {
			t.Errorf("StatisticID is empty for stat with mean %v", stat.Mean)
		}
		if stat.StatisticID == "sensor.energy" {
			energyCount++
		}
		if stat.StatisticID == "sensor.power" {
			powerCount++
		}
	}

	if energyCount != 2 {
		t.Errorf("got %d energy stats, want 2", energyCount)
	}
	if powerCount != 1 {
		t.Errorf("got %d power stats, want 1", powerCount)
	}
}

func float64Ptr(v float64) *float64 {
	return &v
}

func TestWSClientImplWithSender_ClearSystemLog(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "call_service" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			if params["domain"] != "system_log" {
				t.Errorf("domain mismatch: %v", params["domain"])
			}
			if params["service"] != "clear" {
				t.Errorf("service mismatch: %v", params["service"])
			}
			if params["service_data"] != nil {
				t.Error("service_data should be nil")
			}
			return makeWSResultMsg(map[string]any{"context": map[string]any{"id": "123"}}), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	err := client.ClearSystemLog(context.Background())

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestWSClientImplWithSender_ClearSystemLog_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("unknown_command")
		},
	}

	client := newWSClientImplWithSender(mock)
	err := client.ClearSystemLog(context.Background())

	if err == nil || !strings.Contains(err.Error(), "clear system log failed") {
		t.Errorf("expected 'clear system log failed' error, got: %v", err)
	}
}

func TestWSClientImplWithSender_ListRepairIssues(t *testing.T) {
	t.Parallel()

	const response = `{"issues": [
		{
			"domain": "homeassistant", "issue_id": "id_1", "issue_domain": "mqtt", "severity": "error",
			"created": "2026-12-20T08:14:02+00:00", "is_fixable": true, "ignored": true,
			"dismissed_version": "2026.12.3", "breaks_in_ha_version": "2027.1",
			"learn_more_url": "https://example.com", "translation_key": "key_1",
			"translation_placeholders": {"entity": "sensor.x", "count": 3, "nothing": null}
		},
		{
			"domain": "demo", "issue_id": "id_2", "issue_domain": null, "severity": null,
			"created": "2026-12-21T08:14:02+00:00", "is_fixable": null, "ignored": false,
			"dismissed_version": null, "breaks_in_ha_version": null, "learn_more_url": null,
			"translation_key": null, "translation_placeholders": null
		}
	]}`
	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "repairs/list_issues" {
				t.Errorf("command = %q, want repairs/list_issues", cmdType)
			}
			if params != nil {
				t.Errorf("params = %v, want nil", params)
			}
			return &WSResultMessage{Success: true, Result: json.RawMessage(response)}, nil
		},
	}

	got, err := newWSClientImplWithSender(mock).ListRepairIssues(context.Background())
	if err != nil {
		t.Fatalf("ListRepairIssues() error = %v", err)
	}
	want := []RepairIssue{
		{
			Domain: "homeassistant", IssueID: "id_1", IssueDomain: "mqtt", Severity: "error",
			Created: "2026-12-20T08:14:02+00:00", IsFixable: true, Ignored: true,
			DismissedVersion: "2026.12.3", BreaksInHAVersion: "2027.1",
			LearnMoreURL: "https://example.com", TranslationKey: "key_1",
			TranslationPlaceholders: map[string]any{"entity": "sensor.x", "count": float64(3), "nothing": nil},
		},
		{Domain: "demo", IssueID: "id_2", Created: "2026-12-21T08:14:02+00:00"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ListRepairIssues() = %+v, want %+v", got, want)
	}
}

// Home Assistant does not validate what an integration passes, so a wrongly typed field must cost
// neither the issue nor the rest of the list.
func TestWSClientImplWithSender_ListRepairIssues_WrongTypes(t *testing.T) {
	t.Parallel()

	const response = `{"issues": [
		{"domain": "demo", "issue_id": "good", "severity": "error", "created": "2026-12-20T08:14:02+00:00"},
		{
			"domain": "demo", "issue_id": 12345678, "issue_domain": ["mqtt"], "severity": 5, "created": 17,
			"is_fixable": "yes", "ignored": true, "breaks_in_ha_version": 2027.1, "learn_more_url": {},
			"translation_key": false, "translation_placeholders": ["a"]
		}
	]}`
	mock := &mockWSClientSender{
		sendCommandFunc: func(context.Context, string, map[string]any) (*WSResultMessage, error) {
			return &WSResultMessage{Success: true, Result: json.RawMessage(response)}, nil
		},
	}

	got, err := newWSClientImplWithSender(mock).ListRepairIssues(context.Background())
	if err != nil {
		t.Fatalf("ListRepairIssues() error = %v", err)
	}
	want := []RepairIssue{
		{Domain: "demo", IssueID: "good", Severity: "error", Created: "2026-12-20T08:14:02+00:00"},
		{Domain: "demo", IssueID: "12345678", Severity: "5", Created: "17", Ignored: true, BreaksInHAVersion: "2027.1"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ListRepairIssues() = %+v, want %+v", got, want)
	}
}

func TestWSClientImplWithSender_ListRepairIssues_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(context.Context, string, map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("unknown_command")
		},
	}

	_, err := newWSClientImplWithSender(mock).ListRepairIssues(context.Background())
	if err == nil || !strings.Contains(err.Error(), "list repair issues failed") {
		t.Errorf("error = %v, want it to contain 'list repair issues failed'", err)
	}
}

func TestWSClientImplWithSender_GetTranslations(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "frontend/get_translations" {
				t.Errorf("command = %q, want frontend/get_translations", cmdType)
			}
			want := map[string]any{
				"language":    "de",
				"category":    "issues",
				"integration": []string{"homeassistant", "my_integration"},
			}
			if !reflect.DeepEqual(params, want) {
				t.Errorf("params = %v, want %v", params, want)
			}
			return makeWSResultMsg(map[string]any{"resources": map[string]any{"a": "text", "b": 5, "c": nil}}), nil
		},
	}

	got, err := newWSClientImplWithSender(mock).GetTranslations(
		context.Background(), "de", "issues", []string{"homeassistant", "my_integration"})
	if err != nil {
		t.Fatalf("GetTranslations() error = %v", err)
	}
	if want := map[string]string{"a": "text"}; !reflect.DeepEqual(got, want) {
		t.Errorf("GetTranslations() = %v, want %v", got, want)
	}
}

func TestWSClientImplWithSender_GetTranslations_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(context.Context, string, map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("unknown_command")
		},
	}

	_, err := newWSClientImplWithSender(mock).GetTranslations(context.Background(), "en", "issues", nil)
	if err == nil || !strings.Contains(err.Error(), "get translations failed") {
		t.Errorf("error = %v, want it to contain 'get translations failed'", err)
	}
}

func TestWSClientImplWithSender_GetStatistics(t *testing.T) {
	t.Parallel()

	// Simulate real HA API response: statistic_id is only in map key, not in entries
	statsData := map[string][]StatisticsResult{
		"sensor.energy": {{Mean: float64Ptr(100.5)}}, // StatisticID intentionally empty
	}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "recorder/statistics_during_period" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			if params["period"] != "hour" {
				t.Errorf("period mismatch: %v", params["period"])
			}
			return makeWSResultMsg(statsData), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	stats, err := client.GetStatistics(context.Background(), []string{"sensor.energy"}, "hour", time.Now().Add(-24*time.Hour), time.Now())

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(stats) != 1 {
		t.Errorf("got %d stats, want 1", len(stats))
	}
	// Verify StatisticID was populated from map key
	if stats[0].StatisticID != "sensor.energy" {
		t.Errorf("got StatisticID %q, want sensor.energy", stats[0].StatisticID)
	}
}

func TestWSClientImplWithSender_GetTriggersForTarget(t *testing.T) {
	t.Parallel()

	triggers := []string{"trigger1", "trigger2"}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "get_triggers_for_target" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			if params["target"] == nil {
				t.Error("target should be set")
			}
			return makeWSResultMsg(triggers), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	result, err := client.GetTriggersForTarget(context.Background(), Target{EntityID: []string{"light.test"}}, nil)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 2 {
		t.Errorf("got %d triggers, want 2", len(result))
	}
}

func TestWSClientImplWithSender_GetConditionsForTarget(t *testing.T) {
	t.Parallel()

	conditions := []string{"condition1"}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			if cmdType != "get_conditions_for_target" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			return makeWSResultMsg(conditions), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	result, err := client.GetConditionsForTarget(context.Background(), Target{}, nil)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 {
		t.Errorf("got %d conditions, want 1", len(result))
	}
}

func TestWSClientImplWithSender_GetServicesForTarget(t *testing.T) {
	t.Parallel()

	services := []string{"light.turn_on", "light.turn_off"}

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, _ map[string]any) (*WSResultMessage, error) {
			if cmdType != "get_services_for_target" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			return makeWSResultMsg(services), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	result, err := client.GetServicesForTarget(context.Background(), Target{}, nil)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 2 {
		t.Errorf("got %d services, want 2", len(result))
	}
}

func TestWSClientImplWithSender_ExtractFromTarget(t *testing.T) {
	t.Parallel()

	extractResult := ExtractFromTargetResult{
		ReferencedEntities: []string{"light.test"},
		ReferencedDevices:  []string{"device1"},
	}

	expandGroup := true
	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "extract_from_target" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			if params["expand_group"] != true {
				t.Errorf("expand_group mismatch: %v", params["expand_group"])
			}
			return makeWSResultMsg(extractResult), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	result, err := client.ExtractFromTarget(context.Background(), Target{EntityID: []string{"light.test"}}, &expandGroup)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.ReferencedEntities) != 1 {
		t.Errorf("got %d entities, want 1", len(result.ReferencedEntities))
	}
}

func TestWSClientImplWithSender_GetStatistics_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("statistics error")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetStatistics(context.Background(), []string{"sensor.test"}, "hour", time.Now().Add(-24*time.Hour), time.Now())

	if err == nil || !strings.Contains(err.Error(), "get statistics failed") {
		t.Errorf("expected get statistics failed error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetStatistics_UnmarshalError(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return &WSResultMessage{Success: true, Result: []byte("invalid")}, nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetStatistics(context.Background(), []string{"sensor.test"}, "hour", time.Now().Add(-24*time.Hour), time.Now())

	if err == nil || !strings.Contains(err.Error(), "failed to unmarshal") {
		t.Errorf("expected unmarshal error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetTriggersForTarget_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("target error")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetTriggersForTarget(context.Background(), Target{}, nil)

	if err == nil || !strings.Contains(err.Error(), "get_triggers_for_target failed") {
		t.Errorf("expected get_triggers_for_target failed error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetTriggersForTarget_UnmarshalError(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return &WSResultMessage{Success: true, Result: []byte("invalid")}, nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetTriggersForTarget(context.Background(), Target{}, nil)

	if err == nil || !strings.Contains(err.Error(), "failed to unmarshal") {
		t.Errorf("expected unmarshal error, got: %v", err)
	}
}

func TestWSClientImplWithSender_ExtractFromTarget_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("extract error")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.ExtractFromTarget(context.Background(), Target{}, nil)

	if err == nil || !strings.Contains(err.Error(), "extract_from_target failed") {
		t.Errorf("expected extract_from_target failed error, got: %v", err)
	}
}

func TestWSClientImplWithSender_ExtractFromTarget_UnmarshalError(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return &WSResultMessage{Success: true, Result: []byte("invalid")}, nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.ExtractFromTarget(context.Background(), Target{}, nil)

	if err == nil || !strings.Contains(err.Error(), "failed to unmarshal") {
		t.Errorf("expected unmarshal error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetTriggersForTarget_WithExpandGroup(t *testing.T) {
	t.Parallel()

	triggers := []string{"state_trigger", "time_trigger"}
	expandGroup := false

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
			if cmdType != "get_triggers_for_target" {
				t.Errorf("unexpected command: %s", cmdType)
			}
			if params["expand_group"] != false {
				t.Errorf("expand_group should be false: %v", params["expand_group"])
			}
			return makeWSResultMsg(triggers), nil
		},
	}

	client := newWSClientImplWithSender(mock)
	result, err := client.GetTriggersForTarget(context.Background(), Target{EntityID: []string{"light.test"}}, &expandGroup)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 2 {
		t.Errorf("expected 2 triggers, got %d", len(result))
	}
}

func TestWSClientImplWithSender_GetConditionsForTarget_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("conditions error")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetConditionsForTarget(context.Background(), Target{}, nil)

	if err == nil || !strings.Contains(err.Error(), "get_conditions_for_target failed") {
		t.Errorf("expected get_conditions_for_target failed error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetConditionsForTarget_UnmarshalError(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return &WSResultMessage{Success: true, Result: []byte("invalid")}, nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetConditionsForTarget(context.Background(), Target{}, nil)

	if err == nil || !strings.Contains(err.Error(), "failed to unmarshal") {
		t.Errorf("expected unmarshal error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetServicesForTarget_Error(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return nil, errors.New("services error")
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetServicesForTarget(context.Background(), Target{}, nil)

	if err == nil || !strings.Contains(err.Error(), "get_services_for_target failed") {
		t.Errorf("expected get_services_for_target failed error, got: %v", err)
	}
}

func TestWSClientImplWithSender_GetServicesForTarget_UnmarshalError(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{
		sendCommandFunc: func(_ context.Context, _ string, _ map[string]any) (*WSResultMessage, error) {
			return &WSResultMessage{Success: true, Result: []byte("invalid")}, nil
		},
	}

	client := newWSClientImplWithSender(mock)
	_, err := client.GetServicesForTarget(context.Background(), Target{}, nil)

	if err == nil || !strings.Contains(err.Error(), "failed to unmarshal") {
		t.Errorf("expected unmarshal error, got: %v", err)
	}
}

func TestWSClientImpl_ValidateStatistics_NonStringData(t *testing.T) {
	t.Parallel()

	rawJSON := `{"sensor.power": [{"type": "units_changed", "data": {"number_units": 2, "valid": true, "unit_list": ["W", "kW"]}}]}`
	var issues map[string][]StatisticValidationIssue
	err := json.Unmarshal([]byte(rawJSON), &issues)
	if err != nil {
		t.Fatalf("failed to unmarshal non-string issue data: %v", err)
	}
	if len(issues["sensor.power"]) != 1 {
		t.Fatalf("expected 1 issue, got %d", len(issues["sensor.power"]))
	}
	if issues["sensor.power"][0].Data["number_units"] != float64(2) {
		t.Errorf("number_units = %v, want 2", issues["sensor.power"][0].Data["number_units"])
	}
}
