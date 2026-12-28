package homeassistant

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

const cmdGetStates = "get_states"

// mockWSClientSender is a mock implementation for testing wsClientImpl.
type mockWSClientSender struct {
	sendCommandFunc func(ctx context.Context, cmdType string, params map[string]any) (*WSResultMessage, error)
}

func (m *mockWSClientSender) SendCommand(ctx context.Context, cmdType string, params map[string]any) (*WSResultMessage, error) {
	if m.sendCommandFunc != nil {
		return m.sendCommandFunc(ctx, cmdType, params)
	}
	return nil, errors.New("sendCommandFunc not set")
}

// Helper to create a WSResultMessage with JSON result data.
func makeWSResultMsg(data any) *WSResultMessage {
	jsonData, _ := json.Marshal(data)
	return &WSResultMessage{
		ID:      1,
		Type:    "result",
		Success: true,
		Result:  jsonData,
	}
}

// TestDomainPrefixConstants verifies the domain prefix constants are correctly defined.
func TestDomainPrefixConstants(t *testing.T) {
	t.Parallel()

	if automationPrefix != "automation." {
		t.Errorf("automationPrefix = %q, want %q", automationPrefix, "automation.")
	}

	if scriptPrefix != "script." {
		t.Errorf("scriptPrefix = %q, want %q", scriptPrefix, "script.")
	}

	if scenePrefix != "scene." {
		t.Errorf("scenePrefix = %q, want %q", scenePrefix, "scene.")
	}
}

// TestHelperPrefixes verifies that helperPrefixes contains all expected platforms.
func TestHelperPrefixes(t *testing.T) {
	t.Parallel()

	expectedPrefixes := []string{
		"input_boolean.",
		"input_number.",
		"input_text.",
		"input_select.",
		"input_datetime.",
	}

	if len(helperPrefixes) != len(expectedPrefixes) {
		t.Errorf("helperPrefixes has %d entries, want %d", len(helperPrefixes), len(expectedPrefixes))
	}

	for i, prefix := range expectedPrefixes {
		if i < len(helperPrefixes) && helperPrefixes[i] != prefix {
			t.Errorf("helperPrefixes[%d] = %q, want %q", i, helperPrefixes[i], prefix)
		}
	}
}

func TestNewWSClientImplWithSender(t *testing.T) {
	t.Parallel()

	mock := &mockWSClientSender{}
	client := newWSClientImplWithSender(mock)

	if client == nil {
		t.Fatal("newWSClientImplWithSender returned nil")
	}
}
