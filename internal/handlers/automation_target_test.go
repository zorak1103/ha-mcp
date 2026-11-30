package handlers

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

func TestResolveAutomationTarget(t *testing.T) {
	t.Parallel()

	const notAutomation = "entity_id \"light.kitchen\" is not an automation: action=get takes the automation as automation_id or entity_id 'automation.<id>'"
	const required = "automation_id is required for get action (or pass entity_id 'automation.<id>')"

	tests := []struct {
		name       string
		hint       string
		args       map[string]any
		wantTarget string
		wantErr    string
	}{
		{name: "automation_id bare", hint: "HINT", args: map[string]any{"automation_id": "morning"}, wantTarget: "morning"},
		{name: "automation_id prefixed", hint: "HINT", args: map[string]any{"automation_id": "automation.morning"}, wantTarget: "automation.morning"},
		{name: "automation_id alias with dot", hint: "HINT", args: map[string]any{"automation_id": "Heating v2.0"}, wantTarget: "Heating v2.0"},
		{name: "entity_id only", hint: "HINT", args: map[string]any{"entity_id": "automation.morning"}, wantTarget: "automation.morning"},
		{name: "bare id and matching entity_id", hint: "HINT", args: map[string]any{"automation_id": "morning", "entity_id": "automation.morning"}, wantTarget: "morning"},
		{name: "prefixed id and matching entity_id", hint: "HINT", args: map[string]any{"automation_id": "automation.morning", "entity_id": "automation.morning"}, wantTarget: "automation.morning"},
		{
			name: "conflicting ids", hint: "HINT",
			args:    map[string]any{"automation_id": "Morning routine", "entity_id": "automation.morning"},
			wantErr: "automation_id \"Morning routine\" conflicts with entity_id \"automation.morning\": pass only one of them",
		},
		{name: "entity_id not an automation", hint: "HINT", args: map[string]any{"entity_id": "light.kitchen"}, wantErr: notAutomation},
		{name: "prefix check before conflict check", hint: "HINT", args: map[string]any{"automation_id": "morning", "entity_id": "light.kitchen"}, wantErr: notAutomation},
		{name: "numeric automation_id", hint: "HINT", args: map[string]any{"automation_id": float64(17)}, wantErr: "automation_id must be a string, got float64"},
		{name: "type errors come first", hint: "HINT", args: map[string]any{"automation_id": float64(17), "entity_id": "automation.x"}, wantErr: "automation_id must be a string, got float64"},
		{name: "boolean entity_id", hint: "HINT", args: map[string]any{"entity_id": true}, wantErr: "entity_id must be a string, got bool"},
		{name: "nothing given", hint: "HINT", args: map[string]any{}, wantErr: required + ". HINT"},
		{name: "placeholders only", hint: "HINT", args: map[string]any{"automation_id": "", "entity_id": nil}, wantErr: required + ". HINT"},
		{name: "empty hint", hint: "", args: map[string]any{}, wantErr: required},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			target, errResult := resolveAutomationTarget("get", tt.hint, tt.args)
			if tt.wantErr != "" {
				if errResult == nil {
					t.Fatalf("expected error %q, got target %q", tt.wantErr, target)
				}
				if !errResult.IsError {
					t.Error("expected IsError to be true")
				}
				if got := errResult.Content[0].Text; got != tt.wantErr {
					t.Errorf("error text = %q, want %q", got, tt.wantErr)
				}
				if target != "" {
					t.Errorf("target = %q, want empty on error", target)
				}
				return
			}
			if errResult != nil {
				t.Fatalf("unexpected error: %s", errResult.Content[0].Text)
			}
			if target != tt.wantTarget {
				t.Errorf("target = %q, want %q", target, tt.wantTarget)
			}
		})
	}
}

// resolverFixture is the automation list the exact-match resolver tests run against: one
// automation whose config id slugifies differently from its entity id, an entity slug that
// collides with another automation's config id, and a YAML automation without an id.
func resolverFixture() []homeassistant.Automation {
	return []homeassistant.Automation{
		{EntityID: "automation.x_wake_06_30", ConfigID: "x_wake_0630", FriendlyName: "X wake 06:30"},
		{EntityID: "automation.shared", ConfigID: "c1"},
		{EntityID: "automation.other", ConfigID: "shared"},
		{EntityID: "automation.yaml_only", ConfigID: ""},
	}
}

func TestMatchAutomationEntityID(t *testing.T) {
	t.Parallel()

	manyA := []homeassistant.Automation{
		{EntityID: "automation.a1", FriendlyName: "Alpha"},
		{EntityID: "automation.b1", FriendlyName: "Bravo"},
		{EntityID: "automation.c1", FriendlyName: "Charlie"},
		{EntityID: "automation.d1", FriendlyName: "Delta"},
		{EntityID: "automation.e1", FriendlyName: "Echo alarm"},
	}

	tests := []struct {
		name        string
		automations []homeassistant.Automation
		input       string
		wantEntity  string
		wantHints   []string
	}{
		{name: "full entity id", input: "automation.x_wake_06_30", wantEntity: "automation.x_wake_06_30"},
		{name: "bare slug", input: "x_wake_06_30", wantEntity: "automation.x_wake_06_30"},
		{name: "config id with differing slug", input: "x_wake_0630", wantEntity: "automation.x_wake_06_30"},
		{name: "prefixed config id", input: "automation.x_wake_0630", wantEntity: "automation.x_wake_06_30"},
		{name: "entity id beats colliding config id", input: "shared", wantEntity: "automation.shared"},
		{name: "yaml automation by slug", input: "yaml_only", wantEntity: "automation.yaml_only"},
		// HA lowercases entity ids in service calls, so a mixed-case entity id names the same entity.
		{name: "mixed-case entity id", input: "automation.X_Wake_06_30", wantEntity: "automation.x_wake_06_30"},
		{name: "mixed-case bare slug", input: "X_WAKE_06_30", wantEntity: "automation.x_wake_06_30"},
		{name: "config id stays case-sensitive", input: "X_WAKE_0630"},
		{name: "unknown never matches empty config id", input: "nope"},
		{name: "exact alias is only a hint", input: "X wake 06:30", wantHints: []string{"automation.x_wake_06_30"}},
		{name: "partial alias is only a hint", input: "wake", wantHints: []string{"automation.x_wake_06_30"}},
		{
			name: "hints capped at three in list order", automations: manyA, input: "a",
			wantHints: []string{"automation.a1", "automation.b1", "automation.c1"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			automations := tt.automations
			if automations == nil {
				automations = resolverFixture()
			}
			gotEntity, gotHints := matchAutomationEntityID(automations, tt.input)
			if gotEntity != tt.wantEntity {
				t.Errorf("entityID = %q, want %q", gotEntity, tt.wantEntity)
			}
			if !slices.Equal(gotHints, tt.wantHints) {
				t.Errorf("hints = %v, want %v", gotHints, tt.wantHints)
			}
		})
	}
}

func TestResolveAutomationEntityID(t *testing.T) {
	t.Parallel()

	listing := func(context.Context) ([]homeassistant.Automation, error) { return resolverFixture(), nil }

	t.Run("config id with differing slug", func(t *testing.T) {
		t.Parallel()
		got, err := resolveAutomationEntityID(context.Background(), &UniversalMockClient{ListAutomationsFn: listing}, "x_wake_0630")
		if err != nil || got != "automation.x_wake_06_30" {
			t.Errorf("got (%q, %v), want (automation.x_wake_06_30, nil)", got, err)
		}
	})

	t.Run("unknown input without hint", func(t *testing.T) {
		t.Parallel()
		_, err := resolveAutomationEntityID(context.Background(), &UniversalMockClient{ListAutomationsFn: listing}, "nope")
		if !errors.Is(err, errAutomationNotFound) {
			t.Fatalf("err = %v, want errAutomationNotFound", err)
		}
		msg := err.Error()
		if !strings.Contains(msg, "nope") || !strings.Contains(msg, "entity_id and config id") {
			t.Errorf("message %q must name the input and what it was matched against", msg)
		}
		if strings.Contains(msg, "did you mean") {
			t.Errorf("message %q must not carry a hint", msg)
		}
	})

	t.Run("unknown input with hint", func(t *testing.T) {
		t.Parallel()
		_, err := resolveAutomationEntityID(context.Background(), &UniversalMockClient{ListAutomationsFn: listing}, "wake")
		if !errors.Is(err, errAutomationNotFound) || !strings.Contains(err.Error(), "did you mean automation.x_wake_06_30") {
			t.Errorf("err = %v, want not-found with a hint naming automation.x_wake_06_30", err)
		}
	})

	t.Run("list failure is not not-found", func(t *testing.T) {
		t.Parallel()
		client := &UniversalMockClient{ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			return nil, errors.New("boom")
		}}
		_, err := resolveAutomationEntityID(context.Background(), client, "x_wake_0630")
		if err == nil || !strings.Contains(err.Error(), "boom") || errors.Is(err, errAutomationNotFound) {
			t.Errorf("err = %v, want the list error and not errAutomationNotFound", err)
		}
	})

	t.Run("canceled context is not not-found", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		client := &UniversalMockClient{ListAutomationsFn: func(ctx context.Context) ([]homeassistant.Automation, error) {
			return nil, ctx.Err()
		}}
		_, err := resolveAutomationEntityID(ctx, client, "x_wake_0630")
		if !errors.Is(err, context.Canceled) || errors.Is(err, errAutomationNotFound) {
			t.Errorf("err = %v, want context.Canceled and not errAutomationNotFound", err)
		}
	})
}
