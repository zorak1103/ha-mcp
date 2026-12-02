package formatter

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

func TestNaturalScriptFormatter_FormatList(t *testing.T) {
	ctx := context.Background()
	f := NewNaturalScriptFormatter()

	scripts := []homeassistant.Script{
		{
			EntityID:      "script.morning_routine",
			State:         "off",
			FriendlyName:  "Morning Routine",
			LastTriggered: time.Now().Add(-1 * time.Hour).Format(time.RFC3339),
			Config: &homeassistant.ScriptConfig{
				Mode:     "single",
				Sequence: []any{map[string]any{"service": "light.turn_on"}, map[string]any{"service": "scene.turn_on"}},
			},
		},
		{
			EntityID:      "script.bedtime",
			State:         "off",
			FriendlyName:  "Bedtime",
			LastTriggered: time.Now().Add(-24 * time.Hour).Format(time.RFC3339),
			Config: &homeassistant.ScriptConfig{
				Mode:     "queued",
				Sequence: []any{map[string]any{"service": "light.turn_off"}},
			},
		},
		{
			EntityID:     "script.quick_clean",
			State:        "off",
			FriendlyName: "Quick Clean",
			Config: &homeassistant.ScriptConfig{
				Mode:     "parallel",
				Sequence: []any{map[string]any{"service": "vacuum.start"}},
			},
		},
	}

	opts := ScriptListOptions{}
	result, err := f.FormatList(ctx, scripts, opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify summary line
	if !strings.Contains(result, "3 scripts") {
		t.Errorf("expected '3 scripts' in output, got: %s", result)
	}

	// Verify mode breakdown
	if !strings.Contains(result, "By mode:") {
		t.Errorf("expected 'By mode:' in output, got: %s", result)
	}

	// Verify script names
	if !strings.Contains(result, "Morning Routine") {
		t.Errorf("expected 'Morning Routine' in output, got: %s", result)
	}

	// Verify bare entity IDs are shown so entities sharing a display name
	// (e.g. an orphan "_2" duplicate) remain distinguishable
	for _, wantID := range []string{"[morning_routine]", "[bedtime]", "[quick_clean]"} {
		if !strings.Contains(result, wantID) {
			t.Errorf("expected %q in output, got: %s", wantID, result)
		}
	}
}

func TestNaturalScriptFormatter_FormatList_DistinguishesDuplicateAlias(t *testing.T) {
	ctx := context.Background()
	f := NewNaturalScriptFormatter()

	// Regression test: an orphan "_2" duplicate entity (created by the
	// now-fixed write-path bug) shares its FriendlyName with the original
	// script. The list output must still let a reader tell them apart via
	// entity ID.
	scripts := []homeassistant.Script{
		{
			EntityID:      "script.boiler_off",
			State:         "off",
			FriendlyName:  "Boiler Off",
			LastTriggered: time.Now().Add(-21 * time.Hour).Format(time.RFC3339),
			Config: &homeassistant.ScriptConfig{
				Mode:     "single",
				Sequence: []any{map[string]any{"service": "switch.turn_off"}},
			},
		},
		{
			EntityID:     "script.boiler_off_2",
			State:        "off",
			FriendlyName: "Boiler Off",
			Config: &homeassistant.ScriptConfig{
				Mode:     "single",
				Sequence: []any{map[string]any{"service": "switch.turn_off"}},
			},
		},
	}

	result, err := f.FormatList(ctx, scripts, ScriptListOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !strings.Contains(result, "[boiler_off]") {
		t.Errorf("expected '[boiler_off]' in output, got: %s", result)
	}
	if !strings.Contains(result, "[boiler_off_2]") {
		t.Errorf("expected '[boiler_off_2]' in output, got: %s", result)
	}
}

func TestNaturalScriptFormatter_FormatList_Empty(t *testing.T) {
	ctx := context.Background()
	f := NewNaturalScriptFormatter()

	result, err := f.FormatList(ctx, nil, ScriptListOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result != MsgNoScriptsFound {
		t.Errorf("expected '%s', got: %s", MsgNoScriptsFound, result)
	}
}

func TestNaturalScriptFormatter_FormatList_Verbose(t *testing.T) {
	ctx := context.Background()
	f := NewNaturalScriptFormatter()

	scripts := []homeassistant.Script{
		{
			EntityID:     "script.test",
			State:        "off",
			FriendlyName: "Test Script",
			Config: &homeassistant.ScriptConfig{
				Mode:     "single",
				Sequence: []any{map[string]any{"service": "light.turn_on"}, map[string]any{"delay": "00:00:05"}},
			},
		},
	}

	opts := ScriptListOptions{Verbose: true}
	result, err := f.FormatList(ctx, scripts, opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verbose should include step count
	if !strings.Contains(result, "step") {
		t.Errorf("verbose output should mention steps, got: %s", result)
	}
}

func TestNaturalScriptFormatter_FormatDetail(t *testing.T) {
	ctx := context.Background()
	f := NewNaturalScriptFormatter()

	script := homeassistant.Script{
		EntityID:      "script.morning_routine",
		State:         "off",
		FriendlyName:  "Morning Routine",
		LastTriggered: time.Now().Add(-5 * time.Minute).Format(time.RFC3339),
		Config: &homeassistant.ScriptConfig{
			Alias:       "Morning Routine",
			Description: "Starts the morning activities",
			Mode:        "single",
			Icon:        "mdi:weather-sunny",
			Sequence: []any{
				map[string]any{"service": "light.turn_on", "target": map[string]any{"entity_id": "light.bedroom"}},
				map[string]any{"delay": "00:00:30"},
				map[string]any{"service": "media_player.play_media", "target": map[string]any{"entity_id": "media_player.speaker"}},
			},
		},
	}

	result, err := f.FormatDetail(ctx, script)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify header
	if !strings.Contains(result, "Morning Routine") {
		t.Errorf("expected 'Morning Routine' in output, got: %s", result)
	}

	// Verify mode
	if !strings.Contains(result, "single") {
		t.Errorf("expected mode 'single' in output, got: %s", result)
	}

	// Verify sequence steps
	if !strings.Contains(result, "Sequence") {
		t.Errorf("expected 'Sequence' section in output, got: %s", result)
	}
	if !strings.Contains(result, "light.turn_on") {
		t.Errorf("expected 'light.turn_on' in output, got: %s", result)
	}
}

func TestNaturalScriptFormatter_ModernActionKey(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	f := NewNaturalScriptFormatter()

	script := homeassistant.Script{
		EntityID:     "script.dishwasher_on",
		State:        "off",
		FriendlyName: "Dishwasher On",
		Config: &homeassistant.ScriptConfig{
			Alias: "Dishwasher On",
			Sequence: []any{
				map[string]any{
					"action": "script.turn_on",
					"target": map[string]any{"entity_id": "script.kitchen_dishwasher_on"},
				},
				map[string]any{
					"action": "homeassistant.reload_config_entry",
				},
			},
		},
	}

	result, err := f.FormatDetail(ctx, script)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !strings.Contains(result, "script.turn_on") {
		t.Errorf("expected 'script.turn_on' in output, got: %s", result)
	}
	if !strings.Contains(result, "script.kitchen_dishwasher_on") {
		t.Errorf("expected target 'script.kitchen_dishwasher_on' in output, got: %s", result)
	}
	if !strings.Contains(result, "homeassistant.reload_config_entry") {
		t.Errorf("expected 'homeassistant.reload_config_entry' in output, got: %s", result)
	}
}

// TestNaturalScriptFormatter_FullTargetsAndDeviceAction pins that script steps
// list every action target (target block and legacy top-level entity_id) and
// render device actions with their device_id (#404).
func TestNaturalScriptFormatter_FullTargetsAndDeviceAction(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	f := NewNaturalScriptFormatter()

	script := homeassistant.Script{
		EntityID:     "script.targets",
		State:        "off",
		FriendlyName: "Targets",
		Config: &homeassistant.ScriptConfig{
			Alias: "Targets",
			Sequence: []any{
				map[string]any{
					"action": "light.turn_on",
					"target": map[string]any{
						"entity_id": []any{"light.a", "light.b"},
						"area_id":   "kitchen",
					},
				},
				map[string]any{
					"service":   "light.turn_off",
					"entity_id": "light.c",
				},
				map[string]any{
					"device_id": "d1",
					"domain":    "light",
					"type":      "turn_off",
				},
			},
		},
	}

	result, err := f.FormatDetail(ctx, script)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	for _, want := range []string{
		"1. light.turn_on: light.a, light.b; area_id: kitchen\n",
		"2. light.turn_off: light.c\n",
	} {
		if !strings.Contains(result, want) {
			t.Errorf("expected %q in output, got: %s", want, result)
		}
	}
	// The last step ends the output: FormatDetail trims the final newline (pinned by
	// TestNaturalScriptFormatter_FormatDetail_Golden), so it is checked as the suffix.
	const lastStep = "\n3. device action (domain: light, type: turn_off, device_id: d1)"
	if !strings.HasSuffix(result, lastStep) {
		t.Errorf("expected output to end with %q, got: %s", lastStep, result)
	}
	if strings.Contains(result, "more)") {
		t.Errorf("targets must not collapse into \"more)\", got: %s", result)
	}
}

// TestNaturalScriptFormatter_ConditionSteps pins script condition steps (#432): they
// render through the shared condition renderer, with entity and values, behind a
// "condition: " prefix; device conditions read "device condition (...)".
func TestNaturalScriptFormatter_ConditionSteps(t *testing.T) {
	t.Parallel()

	f := NewNaturalScriptFormatter()
	script := homeassistant.Script{
		EntityID:     "script.conds",
		State:        "off",
		FriendlyName: "Conds",
		Config: &homeassistant.ScriptConfig{
			Alias: "Conds",
			Sequence: []any{
				map[string]any{"condition": "state", "entity_id": "light.a", "state": "on"},
				map[string]any{"condition": "device", "device_id": "d1", "domain": "light", "type": "is_on", "entity_id": "e1"},
			},
		},
	}

	result, err := f.FormatDetail(context.Background(), script)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := "1. condition: state: light.a = on\n"; !strings.Contains(result, want) {
		t.Errorf("expected %q in output, got: %s", want, result)
	}
	const lastStep = "\n2. condition: device condition (domain: light, type: is_on, device_id: d1, entity_id: e1)"
	if !strings.HasSuffix(result, lastStep) {
		t.Errorf("expected output to end with %q, got: %s", lastStep, result)
	}
}

func TestJSONScriptFormatter_FormatList(t *testing.T) {
	ctx := context.Background()
	f := NewJSONScriptFormatter()

	scripts := []homeassistant.Script{
		{
			EntityID:     "script.test",
			State:        "off",
			FriendlyName: "Test",
		},
	}

	result, err := f.FormatList(ctx, scripts, ScriptListOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should be valid JSON
	var parsed []map[string]any
	if err := json.Unmarshal([]byte(result), &parsed); err != nil {
		t.Errorf("expected valid JSON array, got error: %v", err)
	}

	if len(parsed) != 1 {
		t.Errorf("expected 1 item in JSON, got: %d", len(parsed))
	}
}

func TestJSONScriptFormatter_FormatList_Empty(t *testing.T) {
	ctx := context.Background()
	f := NewJSONScriptFormatter()

	result, err := f.FormatList(ctx, nil, ScriptListOptions{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result != "[]" {
		t.Errorf("expected '[]', got: %s", result)
	}
}

func TestJSONScriptFormatter_FormatDetail(t *testing.T) {
	ctx := context.Background()
	f := NewJSONScriptFormatter()

	script := homeassistant.Script{
		EntityID:     "script.test",
		State:        "off",
		FriendlyName: "Test",
		Config: &homeassistant.ScriptConfig{
			Mode: "single",
		},
	}

	result, err := f.FormatDetail(ctx, script)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should be valid JSON
	var parsed map[string]any
	if err := json.Unmarshal([]byte(result), &parsed); err != nil {
		t.Errorf("expected valid JSON object, got error: %v", err)
	}

	if parsed["entity_id"] != "script.test" {
		t.Errorf("expected entity_id 'script.test', got: %v", parsed["entity_id"])
	}
}

func TestNewScriptFormatter(t *testing.T) {
	natural := NewScriptFormatter(FormatNatural)
	if _, ok := natural.(*NaturalScriptFormatter); !ok {
		t.Errorf("expected NaturalScriptFormatter for natural format")
	}

	jsonFmt := NewScriptFormatter(FormatJSON)
	if _, ok := jsonFmt.(*JSONScriptFormatter); !ok {
		t.Errorf("expected JSONScriptFormatter for json format")
	}

	defaultFmt := NewScriptFormatter("")
	if _, ok := defaultFmt.(*NaturalScriptFormatter); !ok {
		t.Errorf("expected NaturalScriptFormatter for empty format")
	}
}

func TestNaturalScriptFormatter_FormatDetail_Max(t *testing.T) {
	ctx := context.Background()
	f := NewNaturalScriptFormatter()

	t.Run("max shown for parallel mode", func(t *testing.T) {
		script := homeassistant.Script{
			EntityID: "script.parallel_test",
			State:    "on",
			Config: &homeassistant.ScriptConfig{
				Alias:    "Parallel Test",
				Mode:     "parallel",
				Max:      3,
				Sequence: []any{},
			},
		}
		result, err := f.FormatDetail(ctx, script)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(result, "(max: 3)") {
			t.Errorf("expected '(max: 3)' in output, got: %s", result)
		}
	})

	t.Run("max not shown when zero", func(t *testing.T) {
		script := homeassistant.Script{
			EntityID: "script.single_test",
			State:    "on",
			Config: &homeassistant.ScriptConfig{
				Alias:    "Single Test",
				Mode:     "single",
				Sequence: []any{},
			},
		}
		result, err := f.FormatDetail(ctx, script)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if strings.Contains(result, "max:") || strings.Contains(result, "(max") {
			t.Errorf("expected no max in output for zero Max, got: %s", result)
		}
	})
}

// TestNaturalScriptFormatter_FormatDetail_Golden is a guard: it pins today's natural script
// detail output byte for byte, so later sections (targets, variables, blueprints) cannot
// shift the plain parts.
func TestNaturalScriptFormatter_FormatDetail_Golden(t *testing.T) {
	t.Parallel()

	f := &NaturalScriptFormatter{now: goldenNow}
	script := homeassistant.Script{
		EntityID:      "script.bedtime",
		State:         "off",
		FriendlyName:  "Bedtime",
		LastTriggered: goldenNow.Add(-5 * time.Minute).Format(time.RFC3339),
		Config: &homeassistant.ScriptConfig{
			Alias:       "Bedtime",
			Description: "Dim and wait",
			Icon:        "mdi:bed",
			Sequence: []any{
				map[string]any{"action": "light.turn_off", "target": map[string]any{"entity_id": "light.bedroom"}},
				map[string]any{"delay": "00:00:30"},
			},
		},
	}

	got, err := f.FormatDetail(context.Background(), script)
	if err != nil {
		t.Fatalf("FormatDetail() error = %v", err)
	}

	want := "Script: Bedtime\n" +
		"Mode: single | Last run: 5 mins ago\n" +
		"Icon: mdi:bed\n" +
		"\n" +
		"Dim and wait\n" +
		"\n" +
		"Sequence (2 steps):\n" +
		"1. light.turn_off: light.bedroom\n" +
		"2. delay: 00:00:30"
	if got != want {
		t.Errorf("FormatDetail() =\n%s\nwant:\n%s", got, want)
	}
}

// TestNaturalScriptFormatter_FormatDetail_Variables pins the Variables section of the
// natural script detail (#404): top-level variables with exact values, printed before the
// Sequence section, which is still printed.
func TestNaturalScriptFormatter_FormatDetail_Variables(t *testing.T) {
	t.Parallel()

	raw := `{"alias":"Vars script","variables":{"room":"kitchen","level":50,"flag":"true"},"sequence":[{"action":"light.turn_on","target":{"entity_id":"light.kitchen"}},{"delay":"00:00:05"}]}`
	var cfg homeassistant.ScriptConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("decoding fixture: %v", err)
	}

	f := &NaturalScriptFormatter{now: goldenNow}
	got, err := f.FormatDetail(context.Background(), homeassistant.Script{
		EntityID: "script.vars_script", State: "off", Config: &cfg,
	})
	if err != nil {
		t.Fatalf("FormatDetail() error = %v", err)
	}

	wantSection := "Variables (3):\n" +
		"- room: kitchen\n" +
		"- level: 50\n" +
		"- flag: \"true\"\n"
	varsAt := strings.Index(got, wantSection)
	if varsAt < 0 {
		t.Fatalf("FormatDetail() missing Variables section\n%s\nwant section:\n%s", got, wantSection)
	}
	seqAt := strings.Index(got, "Sequence (")
	if seqAt < 0 {
		t.Fatalf("FormatDetail() missing Sequence section\n%s", got)
	}
	if seqAt < varsAt {
		t.Errorf("Variables section must come before Sequence\n%s", got)
	}
	if !strings.Contains(got, "1. light.turn_on: light.kitchen") {
		t.Errorf("FormatDetail() missing first sequence step\n%s", got)
	}
}

// TestNaturalScriptFormatter_FormatDetail_Blueprint pins the Blueprint section of the
// natural script detail (#404, D2): a use_blueprint reference Home Assistant could not
// expand renders its path and inputs and replaces the empty Sequence section with
// msgScriptBlueprintNotExpanded.
func TestNaturalScriptFormatter_FormatDetail_Blueprint(t *testing.T) {
	t.Parallel()

	raw := `{"alias":"s","use_blueprint":{"path":"homeassistant/confirmable_notification.yaml","input":{"notify_device":"d1"}},"sequence":[]}`
	var cfg homeassistant.ScriptConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("decoding fixture: %v", err)
	}

	f := &NaturalScriptFormatter{now: goldenNow}
	got, err := f.FormatDetail(context.Background(), homeassistant.Script{
		EntityID: "script.s", State: "off", Config: &cfg,
	})
	if err != nil {
		t.Fatalf("FormatDetail() error = %v", err)
	}

	from := 0
	for _, want := range []string{
		"Blueprint: homeassistant/confirmable_notification.yaml\n",
		"- notify_device: d1\n",
		msgScriptBlueprintNotExpanded,
	} {
		at := strings.Index(got[from:], want)
		if at < 0 {
			t.Fatalf("FormatDetail() missing %q after offset %d\n%s", want, from, got)
		}
		from += at + len(want)
	}
	if strings.Contains(got, "Sequence: (empty)") {
		t.Errorf("output must not contain %q\n%s", "Sequence: (empty)", got)
	}
}

// TestNaturalScriptDetail_StoredBlueprint pins #427 for scripts: the stored reference shows
// before the expanded Sequence section.
func TestNaturalScriptDetail_StoredBlueprint(t *testing.T) {
	t.Parallel()

	var cfg homeassistant.ScriptConfig
	raw := `{"alias":"s","sequence":[{"action":"light.turn_on","target":{"entity_id":"light.a"}}]}`
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("decoding fixture: %v", err)
	}
	f := &NaturalScriptFormatter{now: goldenNow}
	got, err := f.FormatDetail(context.Background(), homeassistant.Script{
		EntityID: "script.s", State: "off", Config: &cfg,
		UseBlueprint: json.RawMessage(`{"path":"homeassistant/confirmable_notification.yaml","input":{"notify_device":"d1"}}`),
	})
	if err != nil {
		t.Fatalf("FormatDetail() error = %v", err)
	}

	assertInOrder(t, got, "Blueprint: homeassistant/confirmable_notification.yaml\n", "Blueprint inputs (1):", "Sequence (")
	if strings.Contains(got, msgScriptBlueprintNotExpanded) {
		t.Errorf("output must not contain the not-expanded message\n%s", got)
	}
}

// TestJSONScriptDetail_UseBlueprintField pins the top-level use_blueprint member of the JSON
// script detail.
func TestJSONScriptDetail_UseBlueprintField(t *testing.T) {
	t.Parallel()

	const ref = `{"path":"homeassistant/confirmable_notification.yaml","input":{"notify_device":"d1"}}`
	got, err := (&JSONScriptFormatter{}).FormatDetail(context.Background(), homeassistant.Script{
		EntityID: "script.s", UseBlueprint: json.RawMessage(ref),
	})
	if err != nil {
		t.Fatalf("FormatDetail() error = %v", err)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal([]byte(got), &decoded); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, got)
	}
	if string(decoded["use_blueprint"]) != ref {
		t.Errorf("use_blueprint = %s, want %s", decoded["use_blueprint"], ref)
	}
}
