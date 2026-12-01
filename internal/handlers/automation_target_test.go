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

	fixtureListing := func(context.Context) ([]homeassistant.Automation, error) { return resolverFixture(), nil }
	failingListing := func(context.Context) ([]homeassistant.Automation, error) { return nil, errors.New("boom") }

	tests := []struct {
		name       string
		hint       string
		args       map[string]any
		listing    func(context.Context) ([]homeassistant.Automation, error) // nil: listing is a test failure
		wantTarget string
		wantErr    string // exact error text
		wantErrHas string // error text must contain this (list errors carry client detail)
	}{
		{name: "automation_id bare", hint: "HINT", args: map[string]any{"automation_id": "morning"}, wantTarget: "morning"},
		{name: "automation_id prefixed", hint: "HINT", args: map[string]any{"automation_id": "automation.morning"}, wantTarget: "automation.morning"},
		{name: "automation_id alias with dot", hint: "HINT", args: map[string]any{"automation_id": "Heating v2.0"}, wantTarget: "Heating v2.0"},
		{name: "entity_id only", hint: "HINT", args: map[string]any{"entity_id": "automation.morning"}, wantTarget: "automation.morning"},
		{name: "bare id and matching entity_id", hint: "HINT", args: map[string]any{"automation_id": "morning", "entity_id": "automation.morning"}, wantTarget: "morning"},
		{name: "prefixed id and matching entity_id", hint: "HINT", args: map[string]any{"automation_id": "automation.morning", "entity_id": "automation.morning"}, wantTarget: "automation.morning"},
		{name: "slug equals another config id", hint: "HINT", args: map[string]any{"automation_id": "shared", "entity_id": "automation.shared"}, wantTarget: "shared"},
		{
			name: "conflicting ids", hint: "HINT", listing: fixtureListing,
			args:    map[string]any{"automation_id": "Morning routine", "entity_id": "automation.morning"},
			wantErr: "automation_id \"Morning routine\" (no automation) conflicts with entity_id \"automation.morning\" (no automation): pass only one of them",
		},
		{
			name: "config id and real entity_id", hint: "HINT", listing: fixtureListing,
			args:       map[string]any{"automation_id": "x_wake_0630", "entity_id": "automation.x_wake_06_30"},
			wantTarget: "automation.x_wake_06_30",
		},
		{
			name: "list failure", hint: "HINT", listing: failingListing,
			args:       map[string]any{"automation_id": "x_wake_0630", "entity_id": "automation.x_wake_06_30"},
			wantErrHas: "boom",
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
			listing := tt.listing
			if listing == nil {
				listing = func(context.Context) ([]homeassistant.Automation, error) {
					t.Error("unexpected listing")
					return nil, errors.New("unexpected listing")
				}
			}
			client := &UniversalMockClient{ListAutomationsFn: listing}
			target, errResult := resolveAutomationTarget(context.Background(), client, "get", tt.hint, tt.args)
			if tt.wantErr != "" || tt.wantErrHas != "" {
				if errResult == nil {
					t.Fatalf("expected error %q%q, got target %q", tt.wantErr, tt.wantErrHas, target)
				}
				if !errResult.IsError {
					t.Error("expected IsError to be true")
				}
				got := errResult.Content[0].Text
				if tt.wantErr != "" && got != tt.wantErr {
					t.Errorf("error text = %q, want %q", got, tt.wantErr)
				}
				if !strings.Contains(got, tt.wantErrHas) {
					t.Errorf("error text = %q, want it to contain %q", got, tt.wantErrHas)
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

// writeResolverFixture is the automation list the strict write resolver tests run against: a
// friendly name that is a prefix of another, two automations whose friendly names differ only in
// case, and a friendly name equal to another automation's entity slug.
func writeResolverFixture() []homeassistant.Automation {
	return []homeassistant.Automation{
		{EntityID: "automation.wake_up", FriendlyName: "Wake Up", ConfigID: "1001"},
		{EntityID: "automation.wake_up_weekend", FriendlyName: "Wake Up Weekend", ConfigID: "1002"},
		{EntityID: "automation.dup_a", FriendlyName: "Night", ConfigID: "1003"},
		{EntityID: "automation.dup_b", FriendlyName: "night", ConfigID: "1004"},
		{EntityID: "automation.other", FriendlyName: "wake_up", ConfigID: "1005"},
	}
}

// writeResolverClient lists writeResolverFixture and records every GetAutomation argument. A
// GetAutomation call answers with the listed config id of the slug it was asked for; getErr, when
// set, is returned instead.
func writeResolverClient(listErr, getErr error, gets *[]string) *UniversalMockClient {
	return &UniversalMockClient{
		ListAutomationsFn: func(ctx context.Context) ([]homeassistant.Automation, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if listErr != nil {
				return nil, listErr
			}
			return writeResolverFixture(), nil
		},
		GetAutomationFn: func(_ context.Context, id string) (*homeassistant.Automation, error) {
			*gets = append(*gets, id)
			if getErr != nil {
				return nil, getErr
			}
			for _, a := range writeResolverFixture() {
				if a.EntityID == automationEntityPrefix+id {
					return &homeassistant.Automation{
						EntityID: a.EntityID,
						Config:   &homeassistant.AutomationConfig{ID: a.ConfigID},
					}, nil
				}
			}
			return nil, errors.New("unexpected GetAutomation slug " + id)
		},
	}
}

// The resolver must not write into the automation the client returned: a client (or cache) may
// share that value, and parallel calls would race on it.
func TestResolveAutomationForWrite_DoesNotMutateClientResult(t *testing.T) {
	t.Parallel()

	shared := &homeassistant.Automation{Config: &homeassistant.AutomationConfig{}}
	client := &UniversalMockClient{
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) { return writeResolverFixture(), nil },
		GetAutomationFn:   func(context.Context, string) (*homeassistant.Automation, error) { return shared, nil },
	}
	got, err := resolveAutomationForWrite(context.Background(), client, "automation.wake_up")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.EntityID != "automation.wake_up" || got.ConfigID != "1001" {
		t.Errorf("result = (%q, %q), want (automation.wake_up, 1001)", got.EntityID, got.ConfigID)
	}
	if shared.EntityID != "" || shared.ConfigID != "" {
		t.Errorf("client result was mutated to (%q, %q)", shared.EntityID, shared.ConfigID)
	}
}

func TestResolveAutomationForWrite(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		input      string
		listErr    error
		getErr     error
		canceled   bool
		wantEntity string
		wantGets   []string
		wantIs     error
		wantNotIs  error
		wantMsg    []string
	}{
		{name: "entity_id", input: "automation.wake_up", wantEntity: "automation.wake_up", wantGets: []string{"wake_up"}},
		{name: "entity_id case-insensitive", input: "automation.Wake_Up", wantEntity: "automation.wake_up", wantGets: []string{"wake_up"}},
		{name: "config id", input: "1002", wantEntity: "automation.wake_up_weekend", wantGets: []string{"wake_up_weekend"}},
		{name: "slug beats friendly name", input: "wake_up", wantEntity: "automation.wake_up", wantGets: []string{"wake_up"}},
		{name: "unique exact friendly name", input: "wake up weekend", wantEntity: "automation.wake_up_weekend", wantGets: []string{"wake_up_weekend"}},
		{
			name: "partial name refused", input: "wake", wantIs: errAutomationNotFound,
			wantMsg: []string{"did you mean automation.wake_up, automation.wake_up_weekend, automation.other"},
		},
		{
			name: "ambiguous exact name refused", input: "NIGHT", wantIs: errAmbiguousAutomationMatch,
			wantMsg: []string{"Night (automation.dup_a)", "night (automation.dup_b)", "use the exact entity_id"},
		},
		{name: "list error", input: "automation.wake_up", listErr: errors.New("boom"), wantNotIs: errAutomationNotFound, wantMsg: []string{"boom"}},
		{name: "canceled context", input: "automation.wake_up", canceled: true, wantIs: context.Canceled, wantNotIs: errAutomationNotFound},
		{
			name: "config fetch fails", input: "automation.wake_up", getErr: errors.New("fetch failed"),
			wantGets: []string{"wake_up"}, wantMsg: []string{"automation.wake_up", "fetch failed"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			if tt.canceled {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			var gets []string
			got, err := resolveAutomationForWrite(ctx, writeResolverClient(tt.listErr, tt.getErr, &gets), tt.input)

			if !slices.Equal(gets, tt.wantGets) {
				t.Errorf("GetAutomation calls = %v, want %v", gets, tt.wantGets)
			}
			if tt.wantEntity != "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if got == nil || got.EntityID != tt.wantEntity {
					t.Fatalf("automation = %+v, want entity %s", got, tt.wantEntity)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected an error, got %+v", got)
			}
			if got != nil {
				t.Errorf("automation = %+v, want nil on error", got)
			}
			if tt.wantIs != nil && !errors.Is(err, tt.wantIs) {
				t.Errorf("err = %v, want errors.Is %v", err, tt.wantIs)
			}
			if tt.wantNotIs != nil && errors.Is(err, tt.wantNotIs) {
				t.Errorf("err = %v, must not be %v", err, tt.wantNotIs)
			}
			for _, want := range tt.wantMsg {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("message %q does not contain %q", err.Error(), want)
				}
			}
		})
	}
}

func TestMatchAutomationPair(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		automationID string
		entityID     string
		wantTarget   string
		wantErr      string
	}{
		{name: "config id and real entity id", automationID: "x_wake_0630", entityID: "automation.x_wake_06_30", wantTarget: "automation.x_wake_06_30"},
		{name: "prefixed config id and real entity id", automationID: "automation.x_wake_0630", entityID: "automation.x_wake_06_30", wantTarget: "automation.x_wake_06_30"},
		{name: "entity id differing only in case", automationID: "x_wake_0630", entityID: "automation.X_Wake_06_30", wantTarget: "automation.x_wake_06_30"},
		{
			name: "two different automations", automationID: "c1", entityID: "automation.other",
			wantErr: `(automation.shared) conflicts with entity_id "automation.other" (automation.other)`,
		},
		{
			name: "friendly name never counts", automationID: "X wake 06:30", entityID: "automation.x_wake_06_30",
			wantErr: `automation_id "X wake 06:30" (no automation)`,
		},
		{
			name: "entity id names nothing", automationID: "x_wake_0630", entityID: "automation.gone",
			wantErr: `entity_id "automation.gone" (no automation)`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := matchAutomationPair(resolverFixture(), tt.automationID, tt.entityID)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if got != tt.wantTarget {
					t.Errorf("target = %q, want %q", got, tt.wantTarget)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected an error, got target %q", got)
			}
			if got != "" {
				t.Errorf("target = %q, want empty on error", got)
			}
			if !errors.Is(err, errAutomationPairConflict) {
				t.Errorf("err = %v, want errAutomationPairConflict", err)
			}
			msg := err.Error()
			if !strings.Contains(msg, tt.wantErr) {
				t.Errorf("message %q does not contain %q", msg, tt.wantErr)
			}
			if !strings.HasSuffix(msg, ": pass only one of them") {
				t.Errorf("message %q must end with \": pass only one of them\"", msg)
			}
		})
	}
}

func TestResolveAutomationPair(t *testing.T) {
	t.Parallel()

	t.Run("same automation", func(t *testing.T) {
		t.Parallel()
		client := &UniversalMockClient{ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			return resolverFixture(), nil
		}}
		got, err := resolveAutomationPair(context.Background(), client, "x_wake_0630", "automation.x_wake_06_30")
		if err != nil || got != "automation.x_wake_06_30" {
			t.Errorf("got (%q, %v), want (automation.x_wake_06_30, nil)", got, err)
		}
	})

	t.Run("list failure is not a conflict", func(t *testing.T) {
		t.Parallel()
		client := &UniversalMockClient{ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			return nil, errors.New("boom")
		}}
		got, err := resolveAutomationPair(context.Background(), client, "x_wake_0630", "automation.x_wake_06_30")
		if err == nil {
			t.Fatalf("expected an error, got target %q", got)
		}
		msg := err.Error()
		if !strings.Contains(msg, "boom") || !strings.Contains(msg, "cannot check automation_id") {
			t.Errorf("message %q must name the list error and the unchecked pair", msg)
		}
		if errors.Is(err, errAutomationPairConflict) {
			t.Errorf("err = %v must not be errAutomationPairConflict", err)
		}
	})
}
