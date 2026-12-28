package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// TestHandleAnalyzeEntity_DisabledEntityFallsBackToRegistry pins #401: a disabled
// entity has no state object, but analyze_entity still analyzes it from its
// registry entry and runs every reference scan.
func TestHandleAnalyzeEntity_DisabledEntityFallsBackToRegistry(t *testing.T) {
	t.Parallel()

	const entityID = "binary_sensor.phone_android_auto"
	dashboardConfig := map[string]any{
		"views": []any{
			map[string]any{"cards": []any{map[string]any{"type": "entity", "entity": entityID}}},
		},
	}
	client := &mockAnalysisClient{
		GetStateFn: stateNotFound,
		GetStatesFn: func(context.Context) ([]homeassistant.Entity, error) {
			return []homeassistant.Entity{}, nil
		},
		GetEntityRegistryEntryFn: registryEntryOK(homeassistant.EntityRegistryEntry{
			EntityID: entityID, Platform: "mobile_app", DeviceID: "dev1", DisabledBy: "integration",
		}),
		GetDeviceRegistryFn: func(context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
			return []homeassistant.DeviceRegistryEntry{{ID: "dev1", Name: "Pixel", AreaID: "living_room"}}, nil
		},
		GetAreaRegistryFn: func(context.Context) ([]homeassistant.AreaRegistryEntry, error) {
			return []homeassistant.AreaRegistryEntry{{AreaID: "living_room", Name: "Living Room"}}, nil
		},
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			return []homeassistant.Automation{{EntityID: "automation.phone_aa", FriendlyName: "Phone AA"}}, nil
		},
		GetAutomationFn: func(context.Context, string) (*homeassistant.Automation, error) {
			return &homeassistant.Automation{
				EntityID: "automation.phone_aa",
				Config: &homeassistant.AutomationConfig{
					Triggers: []any{map[string]any{"trigger": "state", "entity_id": entityID}},
				},
			}, nil
		},
		GetLovelaceConfigFn: func(_ context.Context, urlPath string) (map[string]any, error) {
			if urlPath == "" {
				return dashboardConfig, nil
			}
			return map[string]any{}, nil
		},
	}

	result := analyzeEntityCall(t, client, entityID, formatJSON)
	if result.IsError {
		t.Fatalf("json: IsError = true, want false: %s", result.Content[0].Text)
	}
	raw := result.Content[0].Text
	if !strings.Contains(raw, `"state":""`) {
		t.Errorf("json: want %s in output, got:\n%s", `"state":""`, raw)
	}
	var analysis EntityAnalysis
	if err := json.Unmarshal([]byte(raw), &analysis); err != nil {
		t.Fatalf("decoding analysis JSON: %v\n%s", err, raw)
	}
	if analysis.NoState != "disabled by integration" {
		t.Errorf("NoState = %q, want %q", analysis.NoState, "disabled by integration")
	}
	if analysis.LastChanged != "" {
		t.Errorf("LastChanged = %q, want empty", analysis.LastChanged)
	}
	reg := analysis.Registry
	if reg == nil {
		t.Fatal("Registry = nil, want the registry entry")
	}
	if reg.DisabledBy != "integration" || reg.Platform != "mobile_app" || reg.DeviceName != "Pixel" || reg.AreaID != "living_room" {
		t.Errorf("Registry = %+v, want DisabledBy integration, Platform mobile_app, DeviceName Pixel, AreaID living_room", reg)
	}
	if analysis.References == nil {
		t.Fatal("References = nil")
	}
	if got := analysis.References.TotalReferences; got != 2 {
		t.Errorf("TotalReferences = %d, want 2 (automation trigger + dashboard card)", got)
	}
	for _, source := range []string{"automations", "scripts", "scenes", "dashboards", "helper_templates", "areas", "groups"} {
		if !slices.Contains(analysis.References.ScannedSources, source) {
			t.Errorf("ScannedSources = %v, want it to contain %q", analysis.References.ScannedSources, source)
		}
	}
	if len(analysis.References.FailedSources) != 0 {
		t.Errorf("FailedSources = %v, want empty", analysis.References.FailedSources)
	}

	natural := analyzeEntityCall(t, client, entityID, "natural")
	if natural.IsError {
		t.Fatalf("natural: IsError = true, want false: %s", natural.Content[0].Text)
	}
	text := natural.Content[0].Text
	if got, want := firstLine(text), "Pixel ("+entityID+") has no state (disabled by integration)"; got != want {
		t.Errorf("natural first line = %q, want %q", got, want)
	}
	if !slices.Contains(strings.Split(text, "\n"), "Domain: binary_sensor") {
		t.Errorf("natural: want a line %q, got:\n%s", "Domain: binary_sensor", text)
	}
	for _, want := range []string{"- Disabled by: integration", "References (2 total)"} {
		if !strings.Contains(text, want) {
			t.Errorf("natural: want %q, got:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Last changed") {
		t.Errorf("natural: want no \"Last changed\" for an entity without state, got:\n%s", text)
	}
}

// TestHandleAnalyzeEntity_NoStateUsesFreshRegistryEntry pins that the stateless
// fallback reads a fresh registry entry (the snapshot list can be stale or
// missing), falls back to the snapshot only on a transport failure, treats a
// rejected fresh lookup as "not registered", and never writes into the slice
// GetEntityRegistry handed out (CachedClient shares it).
func TestHandleAnalyzeEntity_NoStateUsesFreshRegistryEntry(t *testing.T) {
	t.Parallel()

	const entityID = "light.ceiling"
	fresh := homeassistant.EntityRegistryEntry{EntityID: entityID, Platform: "hue", AreaID: "kitchen", DisabledBy: "user"}
	newClient := func(
		list func(context.Context) ([]homeassistant.EntityRegistryEntry, error),
		entry func(context.Context, string) (*homeassistant.EntityRegistryEntry, error),
	) *mockAnalysisClient {
		return &mockAnalysisClient{
			GetStateFn: stateNotFound,
			GetStatesFn: func(context.Context) ([]homeassistant.Entity, error) {
				return []homeassistant.Entity{}, nil
			},
			GetEntityRegistryFn:      list,
			GetEntityRegistryEntryFn: entry,
			ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
				return []homeassistant.Automation{{EntityID: "automation.kitchen_lights"}}, nil
			},
			GetAutomationFn: func(context.Context, string) (*homeassistant.Automation, error) {
				return &homeassistant.Automation{
					EntityID: "automation.kitchen_lights",
					Config:   &homeassistant.AutomationConfig{Actions: areaAction("kitchen")},
				}, nil
			},
		}
	}

	tests := []struct {
		name    string
		setup   func() (client *mockAnalysisClient, check func(t *testing.T))
		wantErr string
	}{
		{
			name: "a: stale list entry is replaced in a copy",
			setup: func() (*mockAnalysisClient, func(*testing.T)) {
				stale := make([]homeassistant.EntityRegistryEntry, 1, 4)
				stale[0] = homeassistant.EntityRegistryEntry{EntityID: entityID, DisabledBy: ""}
				var entryCalls atomic.Int32
				client := newClient(
					func(context.Context) ([]homeassistant.EntityRegistryEntry, error) { return stale, nil },
					func(context.Context, string) (*homeassistant.EntityRegistryEntry, error) {
						entryCalls.Add(1)
						e := fresh
						return &e, nil
					},
				)
				return client, func(t *testing.T) {
					t.Helper()
					if got := entryCalls.Load(); got != 1 {
						t.Errorf("GetEntityRegistryEntry calls = %d, want 1", got)
					}
					if len(stale) != 1 || stale[0].DisabledBy != "" {
						t.Errorf("shared registry slice changed: len %d, stale[0] = %+v", len(stale), stale[0])
					}
					if spare := stale[:cap(stale)][1]; !reflect.DeepEqual(spare, homeassistant.EntityRegistryEntry{}) {
						t.Errorf("spare capacity of the shared registry slice written: %+v", spare)
					}
				}
			},
		},
		{
			name: "a2: list without the entity is extended in a copy",
			setup: func() (*mockAnalysisClient, func(*testing.T)) {
				other := homeassistant.EntityRegistryEntry{EntityID: "light.other", Platform: "hue"}
				shared := make([]homeassistant.EntityRegistryEntry, 1, 4)
				shared[0] = other
				client := newClient(
					func(context.Context) ([]homeassistant.EntityRegistryEntry, error) { return shared, nil },
					registryEntryOK(fresh),
				)
				return client, func(t *testing.T) {
					t.Helper()
					if len(shared) != 1 || !reflect.DeepEqual(shared[0], other) {
						t.Errorf("shared registry slice changed: len %d, shared[0] = %+v", len(shared), shared[0])
					}
					if spare := shared[:cap(shared)][1]; !reflect.DeepEqual(spare, homeassistant.EntityRegistryEntry{}) {
						t.Errorf("fresh entry appended into the shared slice's spare capacity: %+v", spare)
					}
				}
			},
		},
		{
			name: "b: registry list errors",
			setup: func() (*mockAnalysisClient, func(*testing.T)) {
				client := newClient(
					func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
						return nil, errors.New("registry list failed")
					},
					registryEntryOK(fresh),
				)
				return client, func(*testing.T) {}
			},
		},
		{
			name: "c: fresh lookup fails, snapshot entry is used",
			setup: func() (*mockAnalysisClient, func(*testing.T)) {
				client := newClient(
					registryListOf(homeassistant.EntityRegistryEntry{EntityID: entityID, DisabledBy: "user", AreaID: "kitchen"}),
					registryEntryConnectionLost,
				)
				return client, func(*testing.T) {}
			},
		},
		{
			name: "d: fresh lookup rejected, snapshot entry ignored",
			setup: func() (*mockAnalysisClient, func(*testing.T)) {
				return newClient(registryListOf(fresh), nil), func(*testing.T) {}
			},
			wantErr: "error getting entity state: entity not found: " + entityID + unreferencedSuffix,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client, check := tt.setup()
			if tt.wantErr != "" {
				result := analyzeEntityCall(t, client, entityID, formatJSON)
				if !result.IsError {
					t.Fatalf("IsError = false, want true: %s", result.Content[0].Text)
				}
				if got := result.Content[0].Text; got != tt.wantErr {
					t.Errorf("text = %q, want %q", got, tt.wantErr)
				}
				check(t)
				return
			}

			analysis := analyzeEntityJSON(context.Background(), t, NewAnalysisHandlers(), client, entityID)
			if analysis.NoState != "disabled by user" {
				t.Errorf("NoState = %q, want %q", analysis.NoState, "disabled by user")
			}
			if got := len(analysis.References.AreaReferences); got != 1 {
				t.Errorf("area references = %d (%+v), want 1", got, analysis.References.AreaReferences)
			}
			check(t)
		})
	}
}

// TestHandleAnalyzeEntity_ConcurrentSharedRegistry runs two stateless analyses
// over one shared registry slice with spare capacity: each must see its own
// fresh entry, and neither may write into the shared backing array (-race).
func TestHandleAnalyzeEntity_ConcurrentSharedRegistry(t *testing.T) {
	t.Parallel()

	shared := make([]homeassistant.EntityRegistryEntry, 1, 4)
	shared[0] = homeassistant.EntityRegistryEntry{EntityID: "sensor.other", Platform: "demo"}
	fresh := map[string]homeassistant.EntityRegistryEntry{
		"sensor.a": {EntityID: "sensor.a", Platform: "demo", DisabledBy: "user"},
		"sensor.b": {EntityID: "sensor.b", Platform: "demo", DisabledBy: "integration"},
	}
	client := &mockAnalysisClient{
		GetStateFn: stateNotFound,
		GetEntityRegistryFn: func(context.Context) ([]homeassistant.EntityRegistryEntry, error) {
			return shared, nil
		},
		GetEntityRegistryEntryFn: func(_ context.Context, entityID string) (*homeassistant.EntityRegistryEntry, error) {
			e, ok := fresh[entityID]
			if !ok {
				return nil, fmt.Errorf("%w: not_found - Entity not found", homeassistant.ErrCommandRejected)
			}
			return &e, nil
		},
	}

	h := NewAnalysisHandlers()
	ids := []string{"sensor.a", "sensor.b"}
	got := make([]EntityAnalysis, len(ids))
	errs := make([]error, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() {
			got[i], errs[i] = analyzeEntityJSONResult(context.Background(), h, client, id)
		})
	}
	wg.Wait()

	want := map[string]string{"sensor.a": "disabled by user", "sensor.b": "disabled by integration"}
	for i, id := range ids {
		if errs[i] != nil {
			t.Errorf("%s: %v", id, errs[i])
			continue
		}
		if got[i].NoState != want[id] {
			t.Errorf("%s: NoState = %q, want %q", id, got[i].NoState, want[id])
		}
		if got[i].Registry == nil || got[i].Registry.DisabledBy != fresh[id].DisabledBy {
			t.Errorf("%s: Registry = %+v, want DisabledBy %q", id, got[i].Registry, fresh[id].DisabledBy)
		}
	}
	if len(shared) != 1 || shared[0].EntityID != "sensor.other" {
		t.Errorf("shared registry slice changed: %+v", shared)
	}
	if spare := shared[:cap(shared)][1]; !reflect.DeepEqual(spare, homeassistant.EntityRegistryEntry{}) {
		t.Errorf("spare capacity of the shared registry slice written: %+v", spare)
	}
}

// TestHandleAnalyzeEntity_RegisteredNotDisabled covers an enabled registry entry
// without a state: it is named by its registry name and no_state says the
// integration does not provide it.
func TestHandleAnalyzeEntity_RegisteredNotDisabled(t *testing.T) {
	t.Parallel()

	const entityID = "sensor.orphan"
	client := &mockAnalysisClient{
		GetStateFn: stateNotFound,
		GetEntityRegistryEntryFn: registryEntryOK(homeassistant.EntityRegistryEntry{
			EntityID: entityID, Platform: "template", Name: "Orphan",
		}),
	}

	analysis := analyzeEntityJSON(context.Background(), t, NewAnalysisHandlers(), client, entityID)
	if analysis.NoState != "not currently provided by its integration" {
		t.Errorf("NoState = %q, want %q", analysis.NoState, "not currently provided by its integration")
	}
	if analysis.FriendlyName != "Orphan" {
		t.Errorf("FriendlyName = %q, want %q", analysis.FriendlyName, "Orphan")
	}

	natural := analyzeEntityCall(t, client, entityID, "natural")
	if natural.IsError {
		t.Fatalf("natural: IsError = true, want false: %s", natural.Content[0].Text)
	}
	want := "Orphan (sensor.orphan) has no state (not currently provided by its integration)"
	if got := firstLine(natural.Content[0].Text); got != want {
		t.Errorf("natural first line = %q, want %q", got, want)
	}
}

// TestHandleAnalyzeEntity_NotInStatesNorRegistryStaysNotFound is the C2 control:
// an id that has no state, is not registered and is referenced nowhere is a
// not-found error that names the scanned sources, the same in both formats.
func TestHandleAnalyzeEntity_NotInStatesNorRegistryStaysNotFound(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{
		GetStateFn:          stateNotFound,
		GetEntityRegistryFn: registryListOf(),
	}

	for _, format := range []string{formatJSON, "natural"} {
		result := analyzeEntityCall(t, client, "sensor.ghost", format)
		if !result.IsError {
			t.Fatalf("%s: IsError = false, want true: %s", format, result.Content[0].Text)
		}
		if got, want := result.Content[0].Text, "error getting entity state: entity not found: sensor.ghost"+unreferencedSuffix; got != want {
			t.Errorf("%s: text = %q, want %q", format, got, want)
		}
	}
}

// TestHandleAnalyzeEntity_DeletedEntityReportsLeftoverReferences pins that an id
// without a state and without a registry entry is still scanned, and that the
// report says its references are leftovers.
func TestHandleAnalyzeEntity_DeletedEntityReportsLeftoverReferences(t *testing.T) {
	t.Parallel()

	const entityID = "sensor.gone"
	lookups := map[string]func(context.Context, string) (*homeassistant.EntityRegistryEntry, error){
		"lookup rejected":    nil, // the mock's default
		"lookup empty entry": registryEntryOK(homeassistant.EntityRegistryEntry{}),
	}
	for name, lookup := range lookups {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			client := deletedEntityClient(entityID)
			client.GetEntityRegistryEntryFn = lookup

			analysis := analyzeEntityJSON(context.Background(), t, NewAnalysisHandlers(), client, entityID)
			if want := "not in the entity registry"; analysis.NoState != want {
				t.Errorf("NoState = %q, want %q", analysis.NoState, want)
			}
			if analysis.Registry != nil {
				t.Errorf("Registry = %+v, want none", analysis.Registry)
			}
			refs := analysis.References
			if refs.TotalReferences != 3 || len(refs.Automations) != 1 || len(refs.HelperTemplates) != 1 || !slices.Equal(refs.Groups, []string{"group.leftover"}) {
				t.Errorf("References = %+v, want one automation, one helper template and group.leftover", refs)
			}
			const hint = "The entity was probably deleted or renamed; the references listed are leftovers."
			if !strings.Contains(analysis.Summary, hint) {
				t.Errorf("Summary = %q, want it to contain %q", analysis.Summary, hint)
			}

			natural := analyzeEntityCall(t, client, entityID, "natural")
			text := natural.Content[0].Text
			if natural.IsError {
				t.Fatalf("natural: IsError = true, want false: %s", text)
			}
			if got, want := firstLine(text), "sensor.gone has no state (not in the entity registry)"; got != want {
				t.Errorf("natural first line = %q, want %q", got, want)
			}
			for _, want := range []string{hint, "References (3 total)", "Leftover", "sensor.leftover_helper", "group.leftover"} {
				if !strings.Contains(text, want) {
					t.Errorf("natural: want %q, got:\n%s", want, text)
				}
			}
		})
	}
}

// TestHandleAnalyzeEntity_DeletedEntityIgnoresStaleRegistryEntry pins that the
// stale list entry of an unregistered entity gives neither a registry block, a
// name nor area references, and that the shared list is not written to.
func TestHandleAnalyzeEntity_DeletedEntityIgnoresStaleRegistryEntry(t *testing.T) {
	t.Parallel()

	const entityID = "light.gone"
	shared := []homeassistant.EntityRegistryEntry{
		{EntityID: entityID, Platform: "hue", Name: "Old name", AreaID: "kitchen"},
		{EntityID: "light.other", Platform: "hue"},
	}
	before := slices.Clone(shared)
	configs := map[string]*homeassistant.AutomationConfig{
		"area":   {Actions: areaAction("kitchen")},
		"direct": {Actions: entityAction(entityID)},
	}
	client := &mockAnalysisClient{
		GetStateFn:          stateNotFound,
		GetEntityRegistryFn: registryListOf(shared...),
		ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
			return []homeassistant.Automation{{EntityID: "automation.area"}, {EntityID: "automation.direct"}}, nil
		},
		GetAutomationFn: func(_ context.Context, id string) (*homeassistant.Automation, error) {
			id = strings.TrimPrefix(id, "automation.")
			return &homeassistant.Automation{EntityID: "automation." + id, Config: configs[id]}, nil
		},
	}

	analysis := analyzeEntityJSON(context.Background(), t, NewAnalysisHandlers(), client, entityID)
	if analysis.Registry != nil || analysis.FriendlyName != "" {
		t.Errorf("Registry = %+v, FriendlyName = %q, want none from the stale entry", analysis.Registry, analysis.FriendlyName)
	}
	refs := analysis.References
	if len(refs.AreaReferences) != 0 {
		t.Errorf("AreaReferences = %+v, want none", refs.AreaReferences)
	}
	if len(refs.Automations) != 1 || refs.Automations[0].EntityID != "automation.direct" {
		t.Errorf("Automations = %+v, want only automation.direct", refs.Automations)
	}
	if !reflect.DeepEqual(shared, before) {
		t.Errorf("shared registry slice changed: %+v, want %+v", shared, before)
	}
}

// TestHandleAnalyzeEntity_UnreferencedWithFailedSource pins that an incomplete
// scan never reads as "nothing references the entity".
func TestHandleAnalyzeEntity_UnreferencedWithFailedSource(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		client *mockAnalysisClient
		failed ScanOutcome
	}{
		{
			name: "scenes",
			client: &mockAnalysisClient{ListScenesFn: func(context.Context) ([]homeassistant.Entity, error) {
				return nil, errors.New("scenes unavailable")
			}},
			failed: ScanOutcome{Source: "scenes", Err: errors.New("scenes unavailable")},
		},
		{
			name: "groups, read from the state list",
			client: &mockAnalysisClient{GetStatesFn: func(context.Context) ([]homeassistant.Entity, error) {
				return nil, errors.New("states unavailable")
			}},
			failed: ScanOutcome{Source: "groups", Err: errors.New("states unavailable")},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tt.client.GetStateFn = stateNotFound
			for _, format := range []string{formatJSON, "natural"} {
				result := analyzeEntityCall(t, tt.client, "sensor.ghost", format)
				text := result.Content[0].Text
				if !result.IsError {
					t.Fatalf("%s: IsError = false, want true: %s", format, text)
				}
				if want := "error getting entity state: entity not found: sensor.ghost"; firstLine(text) != want {
					t.Errorf("%s: first line = %q, want %q", format, firstLine(text), want)
				}
				if want := formatScanFailureWarning([]ScanOutcome{tt.failed}); !strings.Contains(text, want) {
					t.Errorf("%s: want %q, got:\n%s", format, want, text)
				}
				if strings.Contains(text, "No references found either") {
					t.Errorf("%s: an incomplete scan must not claim there are no references, got:\n%s", format, text)
				}
			}
		})
	}
}

// TestHandleAnalyzeEntity_UnreferencedWithHistoryIsReported pins that recorded
// history proves the entity existed, so it is reported without any reference;
// include_history without history stays the not-found error.
func TestHandleAnalyzeEntity_UnreferencedWithHistoryIsReported(t *testing.T) {
	t.Parallel()

	const entityID = "sensor.gone"
	withHistory := &mockAnalysisClient{
		GetStateFn: stateNotFound,
		GetHistoryFn: func(context.Context, []string, time.Time, time.Time, homeassistant.HistoryOptions) (map[string][]homeassistant.HistoryEntry, error) {
			return map[string][]homeassistant.HistoryEntry{entityID: {{State: "21", LastChanged: 1700000000}}}, nil
		},
	}
	for _, format := range []string{formatJSON, "natural"} {
		args := map[string]any{attrEntityID: entityID, "format": format, "include_history": true}

		result, err := NewAnalysisHandlers().handleAnalyzeEntity(context.Background(), withHistory, args)
		if err != nil {
			t.Fatalf("%s: error = %v", format, err)
		}
		text := result.Content[0].Text
		if result.IsError {
			t.Fatalf("%s: IsError = true, want false: %s", format, text)
		}
		for _, want := range []string{"not in the entity registry", "The entity was probably deleted or renamed.", "No references found"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: want %q, got:\n%s", format, want, text)
			}
		}
		if strings.Contains(text, "leftovers") {
			t.Errorf("%s: no references are listed, so none can be leftovers, got:\n%s", format, text)
		}

		empty, err := NewAnalysisHandlers().handleAnalyzeEntity(context.Background(), &mockAnalysisClient{GetStateFn: stateNotFound}, args)
		if err != nil {
			t.Fatalf("%s: empty history: error = %v", format, err)
		}
		if !empty.IsError {
			t.Errorf("%s: empty history: IsError = false, want true: %s", format, empty.Content[0].Text)
		}
	}
}

// TestHandleAnalyzeEntity_TransportFailureDoesNotScan pins that only a confirmed
// "no state and not registered" is scanned; an unanswered lookup is an error.
func TestHandleAnalyzeEntity_TransportFailureDoesNotScan(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		state func(context.Context, string) (*homeassistant.Entity, error)
	}{
		{"state lookup fails", func(context.Context, string) (*homeassistant.Entity, error) {
			return nil, errors.New("connection lost")
		}},
		{"registry lookup fails", stateNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var scans atomic.Int32
			client := &mockAnalysisClient{
				GetStateFn:               tt.state,
				GetEntityRegistryEntryFn: registryEntryConnectionLost,
				ListAutomationsFn: func(context.Context) ([]homeassistant.Automation, error) {
					scans.Add(1)
					return nil, nil
				},
			}
			result := analyzeEntityCall(t, client, "sensor.ghost", formatJSON)
			if !result.IsError || !strings.Contains(result.Content[0].Text, "connection lost") {
				t.Errorf("IsError = %v, text = %q, want an error naming the lost connection", result.IsError, result.Content[0].Text)
			}
			if got := scans.Load(); got != 0 {
				t.Errorf("automation scans = %d, want 0", got)
			}
		})
	}
}

// TestHandleAnalyzeEntity_RegistryTransportErrorIsNamed pins that a failed fresh
// registry lookup is named, so a transport failure never reads as "does not exist".
func TestHandleAnalyzeEntity_RegistryTransportErrorIsNamed(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{
		GetStateFn:               stateNotFound,
		GetEntityRegistryFn:      registryListOf(),
		GetEntityRegistryEntryFn: registryEntryConnectionLost,
	}

	result := analyzeEntityCall(t, client, "sensor.ghost", formatJSON)
	if !result.IsError {
		t.Fatalf("IsError = false, want true: %s", result.Content[0].Text)
	}
	text := result.Content[0].Text
	if !strings.HasPrefix(text, "error getting entity state: entity not found: sensor.ghost") {
		t.Errorf("text = %q, want it to start with the not-found text", text)
	}
	if !strings.Contains(text, "registry lookup failed: connection lost") {
		t.Errorf("text = %q, want it to contain %q", text, "registry lookup failed: connection lost")
	}
}

// TestHandleAnalyzeEntity_StateTransportErrorDoesNotFallBack guards that only the
// ErrEntityNotFound sentinel opens the registry fallback.
func TestHandleAnalyzeEntity_StateTransportErrorDoesNotFallBack(t *testing.T) {
	t.Parallel()

	client := &mockAnalysisClient{
		GetStateFn: func(context.Context, string) (*homeassistant.Entity, error) {
			return nil, errors.New("connection lost")
		},
		GetEntityRegistryEntryFn: func(context.Context, string) (*homeassistant.EntityRegistryEntry, error) {
			t.Errorf("GetEntityRegistryEntry must not be called after a non-sentinel GetState error")
			return nil, errors.New("unexpected GetEntityRegistryEntry")
		},
	}

	result := analyzeEntityCall(t, client, "sensor.x", formatJSON)
	if !result.IsError {
		t.Fatalf("IsError = false, want true: %s", result.Content[0].Text)
	}
	if got, want := result.Content[0].Text, "error getting entity state: connection lost"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
}

// TestHandleAnalyzeEntity_WithStateHasNoNoStateKey guards that an entity with a
// state keeps today's JSON shape (no "no_state" key).
func TestHandleAnalyzeEntity_WithStateHasNoNoStateKey(t *testing.T) {
	t.Parallel()

	result := analyzeEntityCall(t, &mockAnalysisClient{}, "light.kitchen", formatJSON)
	if result.IsError {
		t.Fatalf("IsError = true, want false: %s", result.Content[0].Text)
	}
	if raw := result.Content[0].Text; strings.Contains(raw, `"no_state"`) {
		t.Errorf("json output contains \"no_state\" for an entity with a state:\n%s", raw)
	}
}

// TestHandleAnalyzeEntity_NoStateDisplayName pins #434: a stateless entity is
// named the way HA names it (device name + entity name), not by its bare id.
func TestHandleAnalyzeEntity_NoStateDisplayName(t *testing.T) {
	t.Parallel()

	hen := func(b bool) *bool { return &b }
	kitchen := []homeassistant.DeviceRegistryEntry{{ID: "dev1", Name: "Kitchen Sensor"}}
	tests := []struct {
		name    string
		entry   homeassistant.EntityRegistryEntry
		devices []homeassistant.DeviceRegistryEntry
		want    string // JSON friendly_name; "" = no friendly_name key
	}{
		{
			name:    "device + original name",
			entry:   homeassistant.EntityRegistryEntry{EntityID: "sensor.fridge_temp", DeviceID: "dev1", OriginalName: "Temperature", DisabledBy: "integration"},
			devices: kitchen,
			want:    "Kitchen Sensor Temperature",
		},
		{
			name:    "legacy user name is the full name",
			entry:   homeassistant.EntityRegistryEntry{EntityID: "sensor.fridge_temp", DeviceID: "dev1", OriginalName: "Temperature", DisabledBy: "integration", HasEntityName: hen(true), Name: "Fridge"},
			devices: kitchen,
			want:    "Fridge",
		},
		{
			name:  "no names, no device",
			entry: homeassistant.EntityRegistryEntry{EntityID: "sensor.x", DisabledBy: "user"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client := &mockAnalysisClient{
				GetStateFn: stateNotFound,
				GetStatesFn: func(context.Context) ([]homeassistant.Entity, error) {
					return []homeassistant.Entity{}, nil
				},
				GetEntityRegistryEntryFn: registryEntryOK(tt.entry),
				GetDeviceRegistryFn: func(context.Context) ([]homeassistant.DeviceRegistryEntry, error) {
					return tt.devices, nil
				},
			}
			entityID := tt.entry.EntityID

			result := analyzeEntityCall(t, client, entityID, formatJSON)
			if result.IsError {
				t.Fatalf("json: IsError = true: %s", result.Content[0].Text)
			}
			var raw map[string]any
			if err := json.Unmarshal([]byte(result.Content[0].Text), &raw); err != nil {
				t.Fatalf("decoding analysis JSON: %v", err)
			}
			got, present := raw["friendly_name"]
			if tt.want == "" {
				if present {
					t.Errorf("friendly_name = %v, want no friendly_name key", got)
				}
			} else if got != tt.want {
				t.Errorf("friendly_name = %v, want %q", got, tt.want)
			}

			natural := analyzeEntityCall(t, client, entityID, "natural")
			if natural.IsError {
				t.Fatalf("natural: IsError = true: %s", natural.Content[0].Text)
			}
			text := natural.Content[0].Text
			if tt.want == "" {
				if line := firstLine(text); !strings.HasPrefix(line, entityID+" ") {
					t.Errorf("natural first line = %q, want it to start with %q", line, entityID)
				}
			} else if !strings.Contains(text, tt.want) {
				t.Errorf("natural: want %q, got:\n%s", tt.want, text)
			}
		})
	}
}
