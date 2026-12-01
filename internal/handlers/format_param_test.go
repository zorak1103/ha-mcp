package handlers

import (
	"slices"
	"testing"
)

func TestFormatParamSchema(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		note string
		want string
	}{
		{name: "no note", note: "", want: formatParamDescription},
		{
			name: "with note",
			note: "Snapshot always returns image content.",
			want: formatParamDescription + " Snapshot always returns image content.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := formatParamSchema(tt.note)
			if got.Description != tt.want {
				t.Errorf("Description = %q, want %q", got.Description, tt.want)
			}
			if got.Type != "string" || got.Default != "natural" || !slices.Equal(got.Enum, []string{"natural", "json"}) {
				t.Errorf("schema = %+v, want type string, default natural, enum [natural json]", got)
			}
		})
	}
}
