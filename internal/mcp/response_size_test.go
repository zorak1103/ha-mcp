package mcp

import (
	"context"
	"strings"
	"testing"
)

func TestJSONResponseBudgetContext(t *testing.T) {
	t.Parallel()

	if got := JSONResponseBudgetFromContext(context.Background()); got != 0 {
		t.Errorf("unset budget = %d, want 0", got)
	}
	if got := JSONResponseBudgetFromContext(WithJSONResponseBudget(context.Background(), 2048)); got != 2048 {
		t.Errorf("budget = %d, want 2048", got)
	}
	if got := JSONResponseBudgetFromContext(WithJSONResponseBudget(context.Background(), -5)); got != 0 {
		t.Errorf("negative budget = %d, want 0", got)
	}
}

func TestIsJSONDocument(t *testing.T) {
	t.Parallel()

	text := func(s string) *ToolsCallResult {
		return &ToolsCallResult{Content: []ContentBlock{NewTextContent(s)}}
	}
	tests := []struct {
		name   string
		result *ToolsCallResult
		want   bool
	}{
		{"object", text(`{"a":1}`), true},
		{"array with leading space", text("  [1,2]"), true},
		{"number", text("42"), false},
		{"string", text(`"text"`), false},
		{"note before json", text("[Note: too large]\n\n{\"a\":1}"), false},
		{"natural text", text("compact natural output"), false},
		{"empty content", &ToolsCallResult{}, false},
		{"first block not text", &ToolsCallResult{Content: []ContentBlock{{Type: "image", Text: `{"a":1}`}}}, false},
		{"nil result", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := isJSONDocument(tt.result); got != tt.want {
				t.Errorf("isJSONDocument() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestExplicitlyPaginated(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args map[string]any
		want bool
	}{
		{name: "float64 limit", args: map[string]any{"limit": float64(100)}, want: true},
		{name: "int limit", args: map[string]any{"limit": 5}, want: true},
		{name: "cursor alone is explicit", args: map[string]any{"cursor": "abc"}, want: true},
		{name: "zero limit", args: map[string]any{"limit": float64(0)}, want: false},
		{name: "negative limit", args: map[string]any{"limit": float64(-1)}, want: false},
		{name: "string limit is not explicit", args: map[string]any{"limit": "100"}, want: false},
		{name: "offset alone", args: map[string]any{"offset": float64(10)}, want: false},
		{name: "empty cursor", args: map[string]any{"cursor": ""}, want: false},
		{name: "no args", args: map[string]any{}, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := explicitlyPaginated(tt.args); got != tt.want {
				t.Errorf("explicitlyPaginated(%v) = %v, want %v", tt.args, got, tt.want)
			}
		})
	}
}

func textResult(n int) *ToolsCallResult {
	return &ToolsCallResult{Content: []ContentBlock{NewTextContent(strings.Repeat("x", n))}}
}

func TestClassifyOversizeJSON(t *testing.T) {
	t.Parallel()

	const limit = 10
	jsonArgs := map[string]any{"format": formatJSON}
	errorResult := textResult(limit + 1)
	errorResult.IsError = true

	tests := []struct {
		name     string
		args     map[string]any
		result   *ToolsCallResult
		limit    int
		category ActionCategory
		want     string
	}{
		{name: "limit 0 disables", args: jsonArgs, result: textResult(limit + 1), limit: 0, category: CategoryRead, want: oversizeNone},
		{name: "negative limit disables", args: jsonArgs, result: textResult(limit + 1), limit: -1, category: CategoryRead, want: oversizeNone},
		{name: "natural format", args: map[string]any{"format": formatNatural}, result: textResult(limit + 1), limit: limit, category: CategoryRead, want: oversizeNone},
		{name: "no format", args: map[string]any{}, result: textResult(limit + 1), limit: limit, category: CategoryRead, want: oversizeNone},
		{name: "nil result", args: jsonArgs, result: nil, limit: limit, category: CategoryRead, want: oversizeNone},
		{name: "IsError result is untouched", args: jsonArgs, result: errorResult, limit: limit, category: CategoryRead, want: oversizeNone},
		{name: "exactly limit bytes", args: jsonArgs, result: textResult(limit), limit: limit, category: CategoryRead, want: oversizeNone},
		{
			name:   "return_response",
			args:   map[string]any{"format": formatJSON, "return_response": true, "limit": float64(5)},
			result: textResult(limit + 1), limit: limit, category: CategoryRead, want: oversizeReturnResponse,
		},
		{
			name:   "paginated",
			args:   map[string]any{"format": formatJSON, "limit": float64(100)},
			result: textResult(limit + 1), limit: limit, category: CategoryRead, want: oversizePaginated,
		},
		{
			name:   "paginated + write is paginated",
			args:   map[string]any{"format": formatJSON, "cursor": "abc"},
			result: textResult(limit + 1), limit: limit, category: CategoryWrite, want: oversizePaginated,
		},
		{name: "write action", args: jsonArgs, result: textResult(limit + 1), limit: limit, category: CategoryWrite, want: oversizeWriteAction},
		{name: "read falls back", args: jsonArgs, result: textResult(limit + 1), limit: limit, category: CategoryRead, want: oversizeFallback},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := classifyOversizeJSON(tt.args, tt.result, tt.limit, tt.category)
			if got != tt.want {
				t.Errorf("classifyOversizeJSON() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWithResponseSizeMeta(t *testing.T) {
	t.Parallel()

	original := &ToolsCallResult{
		Content: []ContentBlock{NewTextContent("payload")},
		IsError: false,
		Meta:    map[string]any{"existing": "kept"},
	}

	got := withResponseSizeMeta(original, 31*1024, 20*1024, oversizePaginated)

	if got == original {
		t.Fatal("withResponseSizeMeta returned the original pointer; want a copy")
	}
	if len(original.Meta) != 1 {
		t.Errorf("original Meta mutated: %v", original.Meta)
	}
	if _, ok := original.Meta[metaKeyResponseSize]; ok {
		t.Error("original Meta gained the response_size key")
	}
	if got.Meta["existing"] != "kept" {
		t.Errorf("existing Meta key lost: %v", got.Meta)
	}
	if len(got.Content) != 1 || got.Content[0].Text != "payload" {
		t.Errorf("content changed: %+v", got.Content)
	}

	payload, ok := got.Meta[metaKeyResponseSize].(map[string]any)
	if !ok {
		t.Fatalf("Meta[%q] = %T, want map[string]any", metaKeyResponseSize, got.Meta[metaKeyResponseSize])
	}
	want := map[string]any{"bytes": 31 * 1024, "limit_bytes": 20 * 1024, "over_limit": true, "reason": oversizePaginated}
	if len(payload) != len(want) {
		t.Errorf("payload = %v, want %v", payload, want)
	}
	for k, v := range want {
		if payload[k] != v {
			t.Errorf("payload[%q] = %v (%T), want %v (%T)", k, payload[k], payload[k], v, v)
		}
	}
}

func TestWithResponseSizeMeta_NilMeta(t *testing.T) {
	t.Parallel()

	original := &ToolsCallResult{Content: []ContentBlock{NewTextContent("payload")}}
	got := withResponseSizeMeta(original, 11, 10, oversizeWriteAction)

	if original.Meta != nil {
		t.Errorf("original Meta mutated: %v", original.Meta)
	}
	if _, ok := got.Meta[metaKeyResponseSize]; !ok {
		t.Errorf("Meta[%q] missing: %v", metaKeyResponseSize, got.Meta)
	}
}

func TestPrependSizeFallbackNote(t *testing.T) {
	t.Parallel()

	t.Run("exact note on text block", func(t *testing.T) {
		t.Parallel()

		result := &ToolsCallResult{Content: []ContentBlock{NewTextContent("natural")}}
		got := prependSizeFallbackNote(result, 31*1024, 20*1024)

		wantNote := "[Note: Response was too large for format=json (31744 bytes, limit 20480 bytes).\n" +
			"Falling back to format=natural. For JSON, pass limit and follow next_cursor where the tool supports pagination, " +
			"narrow the request, or raise HA_MCP_MAX_JSON_RESPONSE_BYTES.]\n\n"
		if len(got.Content) != 1 {
			t.Fatalf("content blocks = %d, want 1", len(got.Content))
		}
		if got.Content[0].Text != wantNote+"natural" {
			t.Errorf("text = %q, want %q", got.Content[0].Text, wantNote+"natural")
		}
		if result.Content[0].Text != "natural" {
			t.Errorf("original content mutated: %q", result.Content[0].Text)
		}
	})

	t.Run("non-text first block gets a leading text block", func(t *testing.T) {
		t.Parallel()

		image := ContentBlock{Type: "image", Data: "abc", MimeType: "image/png"}
		result := &ToolsCallResult{Content: []ContentBlock{image}}
		got := prependSizeFallbackNote(result, 2048, 1024)

		if len(got.Content) != 2 {
			t.Fatalf("content blocks = %d, want 2", len(got.Content))
		}
		if got.Content[0].Type != "text" {
			t.Errorf("first block type = %q, want text", got.Content[0].Type)
		}
		if got.Content[1].Type != "image" {
			t.Errorf("second block type = %q, want image", got.Content[1].Type)
		}
	})

	t.Run("IsError is preserved", func(t *testing.T) {
		t.Parallel()

		result := &ToolsCallResult{Content: []ContentBlock{NewTextContent("x")}, IsError: true}
		got := prependSizeFallbackNote(result, 2048, 1024)
		if !got.IsError {
			t.Error("IsError lost")
		}
	})
}
