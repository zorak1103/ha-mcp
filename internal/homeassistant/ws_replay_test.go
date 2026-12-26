package homeassistant

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestIsReplaySafeWSCommand(t *testing.T) {
	t.Parallel()

	safe := []string{
		"get_states",
		"history/history_during_period",
		"automation/config",
		"script/config",
		"config/entity_registry/get",
		"media_source/browse_media",
		"lovelace/config",
		"recorder/statistics_during_period",
		"recorder/list_statistic_ids",
		"recorder/validate_statistics",
		"get_triggers_for_target",
		"get_conditions_for_target",
		"get_services_for_target",
		"extract_from_target",
		"config_entries/get",
		"config_entries/get_single",
		"hacs/info",
		"hacs/repository/info",
		"hacs/repository/releases",
		"hacs/repository/release_notes",
		"trace/get",
		"update/release_notes",
		"config/entity_registry/list",
		"config/device_registry/list",
		"config/area_registry/list",
		"config/label_registry/list",
		"config/floor_registry/list",
		"zone/list",
		"person/list",
		"tag/list",
		"lovelace/dashboards/list",
		"system_log/list",
		"repairs/list_issues",
		"frontend/get_translations",
		"hacs/repositories/list",
		"hacs/critical/list",
		"marketplace/info",
		"marketplace/repository/info",
		"marketplace/repository/releases",
		"marketplace/repositories/list",
		"marketplace/critical/list",
		"input_boolean/list",
	}
	unsafe := []string{
		"call_service",
		"input_boolean/create",
		"input_boolean/update",
		"input_boolean/delete",
		"config/entity_registry/update",
		"config/entity_registry/remove",
		"config/device_registry/update",
		"config/device_registry/remove_config_entry",
		"config/area_registry/create",
		"config/area_registry/update",
		"config/area_registry/delete",
		"config/label_registry/create",
		"config/label_registry/update",
		"config/label_registry/delete",
		"config/floor_registry/create",
		"config/floor_registry/update",
		"config/floor_registry/delete",
		"zone/create",
		"zone/update",
		"zone/delete",
		"person/create",
		"person/update",
		"person/delete",
		"tag/create",
		"tag/update",
		"tag/delete",
		"lovelace/config/save",
		"lovelace/dashboards/create",
		"lovelace/dashboards/update",
		"lovelace/dashboards/delete",
		"recorder/clear_statistics",
		"hacs/repository/download",
		"hacs/repository/remove",
		"hacs/repositories/add",
		"hacs/repositories/remove",
		"hacs/repository/refresh",
		"hacs/repository/beta",
		"marketplace/repository/install",
		"marketplace/repository/uninstall",
		"marketplace/repositories/add",
		"blueprint/import",
		"auth/sign_path",
		"camera/stream",
		"test/echo",
		"",
		"unknown/thing",
		"list",
	}

	for _, msgType := range safe {
		t.Run("safe/"+msgType, func(t *testing.T) {
			t.Parallel()
			if !isReplaySafeWSCommand(msgType) {
				t.Errorf("isReplaySafeWSCommand(%q) = false, want true", msgType)
			}
		})
	}
	for _, msgType := range unsafe {
		t.Run("unsafe/"+msgType, func(t *testing.T) {
			t.Parallel()
			if isReplaySafeWSCommand(msgType) {
				t.Errorf("isReplaySafeWSCommand(%q) = true, want false", msgType)
			}
		})
	}
}

func TestWSRetryPredicate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		msgType string
		err     error
		want    bool
	}{
		{"not sent write", "call_service", newNotSentError(errors.New("not connected")), true},
		{"not sent read", "get_states", newNotSentError(errors.New("not connected")), true},
		{"not sent connection lost write", "call_service", newNotSentError(errConnectionLost), true},
		{"not sent connection lost read", "get_states", newNotSentError(errConnectionLost), true},
		{"connection lost write", "call_service", errConnectionLost, false},
		{"connection lost read", "get_states", errConnectionLost, true},
		{"transient message write", "call_service", errors.New("command failed: unknown_error - connection refused"), false},
		{"transient message read", "get_states", errors.New("command failed: unknown_error - connection refused"), true},
		{"canceled write", "call_service", context.Canceled, false},
		{"canceled read", "get_states", context.Canceled, false},
		{"nil write", "call_service", nil, false},
		{"nil read", "get_states", nil, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := wsRetryPredicate(tt.msgType)(tt.err); got != tt.want {
				t.Errorf("wsRetryPredicate(%q)(%v) = %v, want %v", tt.msgType, tt.err, got, tt.want)
			}
		})
	}
}

func TestMarkOutcomeUnknown(t *testing.T) {
	t.Parallel()

	failed := errors.New("command failed: x - y")

	t.Run("nil", func(t *testing.T) {
		t.Parallel()
		if got := markOutcomeUnknown("call_service", nil); got != nil {
			t.Errorf("got %v, want nil", got)
		}
	})

	tagged := []struct {
		name string
		err  error
		also error
	}{
		{"sent request timeout", newSentError(ErrRequestTimeout), ErrRequestTimeout},
		{"sent ctx deadline", newSentError(context.DeadlineExceeded), context.DeadlineExceeded},
		{"sent connection lost", newSentError(errConnectionLost), errConnectionLost},
		{"sent wrapped connection lost", newSentError(fmt.Errorf("outer: %w", errConnectionLost)), errConnectionLost},
	}
	for _, tt := range tagged {
		t.Run("write "+tt.name+" is tagged", func(t *testing.T) {
			t.Parallel()
			got := markOutcomeUnknown("call_service", tt.err)
			if !errors.Is(got, ErrOutcomeUnknown) {
				t.Errorf("got %v, want ErrOutcomeUnknown", got)
			}
			if !errors.Is(got, tt.also) {
				t.Errorf("got %v, want %v preserved", got, tt.also)
			}
		})
	}

	unchanged := []struct {
		name    string
		msgType string
		err     error
	}{
		{"not sent write", "call_service", newNotSentError(errConnectionLost)},
		{"read connection lost", "get_states", newSentError(errConnectionLost)},
		{"read sent request timeout", "get_states", newSentError(ErrRequestTimeout)},
		{"bare request timeout (not marked sent)", "call_service", ErrRequestTimeout},
		// A bare value can only come from before the send: sendAttempt wraps
		// every post-send failure in sentError.
		{"write bare connection lost", "call_service", errConnectionLost},
		{"write command failed", "call_service", failed},
	}
	for _, tt := range unchanged {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := markOutcomeUnknown(tt.msgType, tt.err)
			if got != tt.err { //nolint:errorlint // identity check is the point
				t.Errorf("got %v, want %v unchanged", got, tt.err)
			}
			if errors.Is(got, ErrOutcomeUnknown) {
				t.Errorf("got %v, must not be ErrOutcomeUnknown", got)
			}
		})
	}
}
