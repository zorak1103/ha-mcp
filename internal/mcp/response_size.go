package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
)

// DefaultMaxJSONResponseBytes is the default size limit for format=json tool
// responses. Larger responses of read calls are rerun in format=natural.
const DefaultMaxJSONResponseBytes = 20 * 1024

// Result _meta keys for the JSON size limit.
const (
	metaKeyFormatFallback = "ha-mcp/format_fallback"
	metaKeyResponseSize   = "ha-mcp/response_size"
)

// Outcomes of classifyOversizeJSON (and oversizeNoNaturalFormat, which
// responseTooLargeForJSON sets after the rerun). Every reason except
// oversizeNone and oversizeFallback keeps the oversized JSON and tags it with
// response_size _meta.
const (
	oversizeNone           = ""
	oversizeFallback       = "fallback"
	oversizePaginated      = "paginated"
	oversizeWriteAction    = "write_action"
	oversizeReturnResponse = "return_response"
	oversizeRerunFailed    = "natural_rerun_failed"
	// oversizeNoNaturalFormat: the natural rerun returned JSON again (the
	// tool answers only in JSON), so the original JSON is kept.
	oversizeNoNaturalFormat = "no_natural_format"
)

// sizeFallbackNoteFormat is prepended to a natural rerun's first text block.
const sizeFallbackNoteFormat = "[Note: Response was too large for format=json (%d bytes, limit %d bytes).\n" +
	"Falling back to format=natural. For JSON, pass limit and follow next_cursor where the tool supports pagination, " +
	"narrow the request, or raise HA_MCP_MAX_JSON_RESPONSE_BYTES.]\n\n"

// explicitlyPaginated reports whether the caller asked for a page: a non-empty
// cursor or a positive numeric limit (the types ParsePaginationParams reads).
func explicitlyPaginated(args map[string]any) bool {
	if cursor, ok := args["cursor"].(string); ok && cursor != "" {
		return true
	}
	switch v := args["limit"].(type) {
	case float64:
		return v > 0
	case int:
		return v > 0
	}
	return false
}

// classifyOversizeJSON decides what happens to a format=json result. It
// returns oversizeNone when the result is not an oversized JSON success,
// oversizeFallback when a natural rerun is safe, and otherwise the reason the
// oversized JSON is kept as-is. The first matching rule wins.
func classifyOversizeJSON(args map[string]any, result *ToolsCallResult, limitBytes int, category ActionCategory) string {
	format, _ := args["format"].(string)
	switch {
	case limitBytes <= 0, format != formatJSON, result == nil, result.IsError:
		return oversizeNone
	case resultContentSize(result) <= limitBytes:
		return oversizeNone
	}

	if returnResponse, _ := args["return_response"].(bool); returnResponse {
		return oversizeReturnResponse
	}
	if explicitlyPaginated(args) {
		return oversizePaginated
	}
	if category != CategoryRead {
		return oversizeWriteAction
	}
	return oversizeFallback
}

// naturalRerunFailureCause returns why a natural rerun cannot replace the
// oversized JSON, or "" when the rerun succeeded. A handler error, a nil
// result and an error result all count as failures.
func naturalRerunFailureCause(result *ToolsCallResult, err error) string {
	switch {
	case err != nil:
		return err.Error()
	case result == nil:
		return "nil result"
	case result.IsError:
		return "error result"
	}
	return ""
}

// jsonBudgetContextKey is the context key of the format=json byte budget.
type jsonBudgetContextKey struct{}

// WithJSONResponseBudget returns ctx carrying the format=json byte budget n
// (the server's JSON size limit); n <= 0 means no budget. executeTool sets it
// for every call; a paginating handler shrinks its JSON page to fit it.
func WithJSONResponseBudget(ctx context.Context, n int) context.Context {
	return context.WithValue(ctx, jsonBudgetContextKey{}, max(n, 0))
}

// JSONResponseBudgetFromContext returns the format=json byte budget set by
// WithJSONResponseBudget, or 0 (no budget) when none is set.
func JSONResponseBudgetFromContext(ctx context.Context) int {
	n, _ := ctx.Value(jsonBudgetContextKey{}).(int)
	return max(n, 0)
}

// isJSONDocument reports whether result's first content block is text holding
// a JSON object or array. The leading { or [ check keeps a natural answer
// that happens to be a JSON scalar (42, true) from counting.
func isJSONDocument(result *ToolsCallResult) bool {
	if result == nil || len(result.Content) == 0 || result.Content[0].Type != "text" {
		return false
	}
	text := strings.TrimSpace(result.Content[0].Text)
	if !strings.HasPrefix(text, "{") && !strings.HasPrefix(text, "[") {
		return false
	}
	return json.Valid([]byte(text))
}

// withMeta returns a shallow copy of result whose Meta holds the existing
// entries plus key=value; result itself is not modified.
func withMeta(result *ToolsCallResult, key string, value map[string]any) *ToolsCallResult {
	out := *result
	out.Meta = make(map[string]any, len(result.Meta)+1)
	maps.Copy(out.Meta, result.Meta)
	out.Meta[key] = value
	return &out
}

// withResponseSizeMeta tags an oversized JSON result that is returned as-is.
func withResponseSizeMeta(result *ToolsCallResult, size, limitBytes int, reason string) *ToolsCallResult {
	return withMeta(result, metaKeyResponseSize, map[string]any{
		"bytes":       size,
		"limit_bytes": limitBytes,
		"over_limit":  true,
		"reason":      reason,
	})
}

// withFormatFallbackMeta tags a natural rerun that replaced an oversized JSON result.
func withFormatFallbackMeta(result *ToolsCallResult, jsonBytes, limitBytes int) *ToolsCallResult {
	return withMeta(result, metaKeyFormatFallback, map[string]any{
		"requested_format": formatJSON,
		"returned_format":  formatNatural,
		"json_bytes":       jsonBytes,
		"limit_bytes":      limitBytes,
	})
}

// prependSizeFallbackNote returns a copy of result with the size fallback note
// prepended to its first text block (or as a new leading block).
func prependSizeFallbackNote(result *ToolsCallResult, originalBytes, limitBytes int) *ToolsCallResult {
	note := fmt.Sprintf(sizeFallbackNoteFormat, originalBytes, limitBytes)
	newContent := make([]ContentBlock, len(result.Content))
	copy(newContent, result.Content)
	if len(newContent) > 0 && newContent[0].Type == "text" {
		newContent[0] = NewTextContent(note + newContent[0].Text)
	} else {
		newContent = append([]ContentBlock{NewTextContent(note)}, newContent...)
	}
	out := *result
	out.Content = newContent
	return &out
}
