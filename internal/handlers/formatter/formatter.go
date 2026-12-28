// Package formatter provides formatting utilities for MCP tool responses.
// It supports both natural language (LLM-optimized) and JSON output formats.
package formatter

import (
	"context"
	"time"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// Format represents the output format type.
type Format string

const (
	// FormatNatural produces human-readable, LLM-optimized output.
	FormatNatural Format = "natural"
	// FormatJSON produces structured JSON output (backward compatible).
	FormatJSON Format = "json"
)

// ParseFormat converts a string to Format, defaulting to FormatNatural.
func ParseFormat(s string) Format {
	switch s {
	case "json":
		return FormatJSON
	case "natural", "":
		return FormatNatural
	default:
		return FormatNatural
	}
}

// EntityListOptions configures entity list formatting.
type EntityListOptions struct {
	Verbose        bool
	IncludeSummary bool
	GroupByDomain  bool
	Limit          int
	// CompactList emits a capped per-entity list ("Name (entity_id) is state" plus brief
	// domain detail) in non-verbose, non-grouped mode. Capped at CompactListCap with an
	// overflow note. Used by query_entities to make non-verbose output actionable without
	// forcing verbose=true.
	CompactList bool
}

// HistoryOptions configures history entry formatting.
type HistoryOptions struct {
	Verbose      bool
	Limit        int
	EntityExists bool // Set to true if entity exists (via GetState), used for empty history messaging
	// BeforeRetention marks a period that ended before HA's default recorder retention began, so
	// purged states are the most likely reason for an empty history.
	BeforeRetention bool
	// HasStatistics marks an entity with long-term statistics, which outlive the recorder retention.
	HasStatistics bool
	// Location is the zone natural timestamps are shown in; nil means UTC. The output does not
	// name it, the caller has to.
	Location *time.Location
}

// RegistryOptions configures registry entry formatting.
type RegistryOptions struct {
	Verbose         bool
	IncludeDisabled bool
	Limit           int
	// EntityMap maps device_id to entities for include_entities option (type=devices only)
	EntityMap map[string][]EntityInfo
	// Devices maps device_id to its device, for entity display names (type=entities only).
	// Nil means names are built without the device.
	Devices map[string]homeassistant.DeviceRegistryEntry
}

// EntityInfo holds minimal entity information for device-entity mapping.
type EntityInfo struct {
	EntityID     string
	FriendlyName string
}

// Formatter defines the interface for formatting MCP tool responses.
type Formatter interface {
	// FormatEntity formats a single entity.
	FormatEntity(ctx context.Context, entity homeassistant.Entity) (string, error)

	// FormatEntityCompact formats a single entity without a timestamp suffix
	// (entity_id is still included). Used for non-verbose grouped entity lists.
	FormatEntityCompact(ctx context.Context, entity homeassistant.Entity) (string, error)

	// FormatEntities formats a list of entities.
	FormatEntities(ctx context.Context, entities []homeassistant.Entity, opts EntityListOptions) (string, error)

	// FormatHistory formats history entries (flat list after processing).
	FormatHistory(ctx context.Context, entityID string, entries []homeassistant.HistoryEntry, opts HistoryOptions) (string, error)

	// FormatServiceSuccess formats a successful service call response.
	FormatServiceSuccess(ctx context.Context, domain, service string, targets []string, data map[string]any) (string, error)

	// FormatError formats an error response.
	FormatError(ctx context.Context, err error) string

	// FormatServiceResponse formats a response-type service call payload.
	FormatServiceResponse(ctx context.Context, domain, service string, targets []string, response map[string]any) (string, error)
}

// RegistryFormatter defines the interface for formatting registry responses.
type RegistryFormatter interface {
	// FormatEntityRegistry formats entity registry entries.
	FormatEntityRegistry(ctx context.Context, entries []homeassistant.EntityRegistryEntry, opts RegistryOptions) (string, error)

	// FormatDeviceRegistry formats device registry entries.
	FormatDeviceRegistry(ctx context.Context, entries []homeassistant.DeviceRegistryEntry, opts RegistryOptions) (string, error)

	// FormatAreaRegistry formats area registry entries.
	FormatAreaRegistry(ctx context.Context, entries []homeassistant.AreaRegistryEntry) (string, error)

	// FormatAllRegistries formats a combined summary of all registries.
	FormatAllRegistries(ctx context.Context, entities []homeassistant.EntityRegistryEntry,
		devices []homeassistant.DeviceRegistryEntry, areas []homeassistant.AreaRegistryEntry,
		opts RegistryOptions) (string, error)
}

// TargetFormatter defines the interface for formatting target analysis responses.
type TargetFormatter interface {
	// FormatTriggers formats applicable triggers for a target.
	FormatTriggers(ctx context.Context, triggers []string) (string, error)

	// FormatConditions formats applicable conditions for a target.
	FormatConditions(ctx context.Context, conditions []string) (string, error)

	// FormatServices formats callable services for a target.
	FormatServices(ctx context.Context, services []string) (string, error)

	// FormatExtractResult formats entity extraction results.
	FormatExtractResult(ctx context.Context, result *homeassistant.ExtractFromTargetResult, opts TargetOptions) (string, error)

	// FormatAllTargetInfo formats all target analysis combined.
	FormatAllTargetInfo(ctx context.Context, triggers, conditions, services []string,
		result *homeassistant.ExtractFromTargetResult, opts TargetOptions) (string, error)
}

// TargetOptions carries the lookups the natural target formatter uses to name
// referenced devices. The zero value (nil Devices) yields bare device IDs.
// The JSON formatter ignores it.
type TargetOptions struct {
	// Devices maps device ID to its registry entry.
	Devices map[string]homeassistant.DeviceRegistryEntry
}

// New creates a new Formatter for the specified format.
func New(format Format) Formatter {
	switch format {
	case FormatJSON:
		return NewJSONFormatter()
	case FormatNatural:
		return NewNaturalFormatter()
	default:
		return NewNaturalFormatter()
	}
}

// NewRegistryFormatter creates a new RegistryFormatter for the specified format.
func NewRegistryFormatter(format Format) RegistryFormatter {
	switch format {
	case FormatJSON:
		return NewJSONRegistryFormatter()
	case FormatNatural:
		return NewNaturalRegistryFormatter()
	default:
		return NewNaturalRegistryFormatter()
	}
}

// NewTargetFormatter creates a new TargetFormatter for the specified format.
func NewTargetFormatter(format Format) TargetFormatter {
	switch format {
	case FormatJSON:
		return NewJSONTargetFormatter()
	case FormatNatural:
		return NewNaturalTargetFormatter()
	default:
		return NewNaturalTargetFormatter()
	}
}
