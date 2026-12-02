package handlers

import "github.com/zorak1103/ha-mcp/internal/mcp"

// formatParamDescription is the shared description of every tool's format parameter. It names
// the server's JSON size limit (internal/mcp/response_size.go) so a client that only reads the
// tool schema learns about the natural fallback before hitting it.
const formatParamDescription = "Output format: 'natural' (default) for LLM-optimized text, 'json' for one compact JSON document " +
	"on read and list actions (most write actions answer in text). JSON larger than the server limit " +
	"HA_MCP_MAX_JSON_RESPONSE_BYTES (default 20480 bytes) is returned as natural, unless paginated with " +
	"limit/cursor where the tool supports it: a JSON page then holds as many items as fit (count can be below " +
	"limit); follow next_cursor."

// formatParamSchema returns the format parameter shared by every tool; a non-empty note adds a
// tool-specific fact (e.g. an action that ignores the format) after the shared text.
func formatParamSchema(note string) mcp.JSONSchema {
	description := formatParamDescription
	if note != "" {
		description += " " + note
	}
	return mcp.JSONSchema{
		Type:        "string",
		Enum:        []string{formatNatural, formatJSON},
		Default:     formatNatural,
		Description: description,
	}
}
