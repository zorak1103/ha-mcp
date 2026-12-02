package handlers

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestStoredEntry_BlueprintRef(t *testing.T) {
	t.Parallel()

	const ref = `{"path":"homeassistant/motion_light.yaml","input":{"motion_entity":"binary_sensor.hall"}}`

	tests := []struct {
		name    string
		entry   storedEntry
		wantRef string
		wantOK  bool
	}{
		{
			name:    "found with reference",
			entry:   storedEntry{Raw: json.RawMessage(`{"id":"a","use_blueprint":` + ref + `}`), Found: true},
			wantRef: ref,
			wantOK:  true,
		},
		{
			name:  "null reference",
			entry: storedEntry{Raw: json.RawMessage(`{"id":"a","use_blueprint":null}`), Found: true},
		},
		{
			name:  "no key",
			entry: storedEntry{Raw: json.RawMessage(`{"id":"a","alias":"x"}`), Found: true},
		},
		{
			name:  "not found",
			entry: storedEntry{Raw: json.RawMessage(`{"use_blueprint":` + ref + `}`), Found: false},
		},
		{
			name:  "read error",
			entry: storedEntry{Raw: json.RawMessage(`{"use_blueprint":` + ref + `}`), Found: true, Err: errors.New("boom")},
		},
		{
			name:  "invalid json",
			entry: storedEntry{Raw: json.RawMessage(`{"use_blueprint":`), Found: true},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := tt.entry.blueprintRef()
			if ok != tt.wantOK {
				t.Fatalf("blueprintRef() ok = %v, want %v", ok, tt.wantOK)
			}
			if string(got) != tt.wantRef {
				t.Errorf("blueprintRef() = %q, want %q", got, tt.wantRef)
			}
		})
	}
}

func TestBlueprintPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ref  string
		want string
	}{
		{"path present", `{"path":"a/b.yaml","input":{}}`, "a/b.yaml"},
		{"no path", `{"input":{}}`, "(no path)"},
		{"path not a string", `{"path":5}`, "(no path)"},
		{"not an object", `"a/b.yaml"`, "(no path)"},
		{"invalid", `{`, "(no path)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := blueprintPath(json.RawMessage(tt.ref)); got != tt.want {
				t.Errorf("blueprintPath() = %q, want %q", got, tt.want)
			}
		})
	}
}
