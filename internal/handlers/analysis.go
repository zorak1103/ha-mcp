// Package handlers provides MCP tool handlers for Home Assistant operations.
package handlers

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zorak1103/ha-mcp/internal/handlers/formatter"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

const (
	usedInAction    = "action"
	triggerTypeTime = "time"
)

// AnalysisHandlers provides MCP tool handlers for entity analysis operations.
type AnalysisHandlers struct {
	// scanTimeout bounds one analyze_entity call's scan. See defaultConfigScanTimeout.
	scanTimeout time.Duration
	// loader reads the configs; concurrent calls on the same client share its loads.
	loader *ConfigLoader
	// loads, set only on the per-call copy made by forCall, hands the entity and
	// area scans of one analyze_entity call the same automation and script loads.
	loads *callLoads
}

// callLoads memoizes one analyze_entity call's automation and script loads. The
// entity scans and the area scan run in separate goroutines; without the memo the
// second of them would start a fresh load (and fetch every config again) whenever
// the first one's shared load had already finished.
type callLoads struct {
	automations func() ([]LoadedAutomation, error)
	scripts     func() ([]LoadedScript, error)
}

// forCall returns a copy of h whose automation and script loads are read at most
// once for the call, under ctx, for client.
func (h *AnalysisHandlers) forCall(ctx context.Context, client homeassistant.Client) *AnalysisHandlers {
	c := *h
	loader := h.loader
	c.loads = &callLoads{
		automations: sync.OnceValues(func() ([]LoadedAutomation, error) { return loader.Automations(ctx, client) }),
		scripts:     sync.OnceValues(func() ([]LoadedScript, error) { return loader.Scripts(ctx, client) }),
	}
	return &c
}

// loadAutomations reads the automations through the call's memo when there is one.
// The memo uses the ctx and client captured by forCall, not its arguments, so
// callers must pass the same scanCtx and client they gave forCall.
func (h *AnalysisHandlers) loadAutomations(ctx context.Context, client homeassistant.Client) ([]LoadedAutomation, error) {
	if h.loads != nil {
		return h.loads.automations()
	}
	return h.loader.Automations(ctx, client)
}

// loadScripts reads the scripts through the call's memo when there is one.
// The memo uses the ctx and client captured by forCall, not its arguments, so
// callers must pass the same scanCtx and client they gave forCall.
func (h *AnalysisHandlers) loadScripts(ctx context.Context, client homeassistant.Client) ([]LoadedScript, error) {
	if h.loads != nil {
		return h.loads.scripts()
	}
	return h.loader.Scripts(ctx, client)
}

// NewAnalysisHandlers creates a new AnalysisHandlers instance with its own ConfigLoader.
func NewAnalysisHandlers() *AnalysisHandlers {
	return NewAnalysisHandlersWithLoader(NewConfigLoader())
}

// NewAnalysisHandlersWithLoader creates an AnalysisHandlers that reads configs
// through loader, so tools given the same loader share in-flight loads.
func NewAnalysisHandlersWithLoader(loader *ConfigLoader) *AnalysisHandlers {
	return &AnalysisHandlers{scanTimeout: defaultConfigScanTimeout, loader: loader}
}

// RegisterTools registers all analysis-related tools with the registry.
func (h *AnalysisHandlers) RegisterTools(registry *mcp.Registry) {
	registry.RegisterTool(h.analyzeEntityTool(), h.handleAnalyzeEntity)
	registry.RegisterTool(h.getEntityDependenciesTool(), h.handleGetEntityDependencies)
}

func (h *AnalysisHandlers) analyzeEntityTool() mcp.Tool {
	return mcp.Tool{
		Name:        "analyze_entity",
		Description: "Analyze an entity and find all automations, scripts, scenes, dashboards, and template-helper templates that reference it. Returns a comprehensive overview including registry metadata (platform, area, device, labels) and how the entity is controlled and used in Home Assistant. The response's references.scanned_sources field lists exactly which config types were searched, so a \"no references found\" result can be trusted. The scan stops after about 25 seconds; sources it could not finish or read completely are listed in references.failed_sources (and named in a warning in natural format), so check that field before trusting an empty result. A registered entity without a state (e.g. disabled) is analyzed from its registry entry: state is empty, no_state says why, and the reference scan still runs. An entity that is not registered either (deleted or renamed) is still scanned, so leftover references to its old ID are reported; if nothing references it, the result is a not-found error.",
		InputSchema: mcp.JSONSchema{
			Type:        "object",
			Description: "Parameters for analyzing an entity",
			Properties: map[string]mcp.JSONSchema{
				attrEntityID: {
					Type:        "string",
					Description: "The entity ID to analyze (e.g., 'light.living_room', 'sensor.temperature')",
				},
				"include_history": {
					Type:        "boolean",
					Description: "If true, include recent state history (last 24 hours). Default: false",
				},
				"format": formatParamSchema(""),
				"verbose": {
					Type:        "boolean",
					Description: "If true, include per-reference config excerpts showing how the entity is used (trigger state values, condition states, action services). Default: false",
				},
			},
			Required: []string{attrEntityID},
		},
	}
}

func (h *AnalysisHandlers) getEntityDependenciesTool() mcp.Tool {
	return mcp.Tool{
		Name:        "get_entity_dependencies",
		Description: "Get all entities that an automation or script depends on. Shows triggers, conditions, and action targets, including entities only named in a value or template (type 'reference'). 'variables' lists the entities named in variables, trigger_variables, script fields and blueprint input. 'unknown_references' lists those named only in a value that are no existing entity: deleted ones, or text with the same shape (a file or action name).",
		InputSchema: mcp.JSONSchema{
			Type:        "object",
			Description: "Parameters for getting entity dependencies",
			Properties: map[string]mcp.JSONSchema{
				attrEntityID: {
					Type:        "string",
					Description: "The automation or script entity ID (e.g., 'automation.my_automation', 'script.my_script')",
				},
				"format": formatParamSchema(""),
			},
			Required: []string{attrEntityID},
		},
	}
}

// RegistryInfo holds entity registry metadata for an entity.
type RegistryInfo struct {
	Platform      string   `json:"platform,omitempty"`
	AreaID        string   `json:"area_id,omitempty"`
	AreaName      string   `json:"area_name,omitempty"`
	DeviceID      string   `json:"device_id,omitempty"`
	DeviceName    string   `json:"device_name,omitempty"`
	Manufacturer  string   `json:"manufacturer,omitempty"`
	Model         string   `json:"model,omitempty"`
	ConfigEntryID string   `json:"config_entry_id,omitempty"`
	DisabledBy    string   `json:"disabled_by,omitempty"`
	HiddenBy      string   `json:"hidden_by,omitempty"`
	Icon          string   `json:"icon,omitempty"`
	Labels        []string `json:"labels,omitempty"`
	Aliases       []string `json:"aliases,omitempty"`
}

// EntityAnalysis represents the comprehensive analysis of an entity.
type EntityAnalysis struct {
	EntityID     string            `json:"entity_id"`
	State        string            `json:"state"`
	FriendlyName string            `json:"friendly_name,omitempty"`
	Domain       string            `json:"domain"`
	Attributes   map[string]any    `json:"attributes,omitempty"`
	LastChanged  string            `json:"last_changed,omitempty"`
	NoState      string            `json:"no_state,omitempty"`
	Registry     *RegistryInfo     `json:"registry,omitempty"`
	References   *EntityReferences `json:"references"`
	Summary      string            `json:"summary"`
	History      []HistoryEntry    `json:"history,omitempty"`
	// notFound is the state lookup's not-found error when the entity is not in
	// the entity registry either; nil for an entity that exists.
	notFound error
}

// HistoryEntry represents a state change in history.
type HistoryEntry struct {
	State       string `json:"state"`
	LastChanged string `json:"last_changed"`
}

func (h *AnalysisHandlers) handleAnalyzeEntity(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	entityID, ok := args[attrEntityID].(string)
	if !ok || entityID == "" {
		return &mcp.ToolsCallResult{
			Content: []mcp.ContentBlock{mcp.NewTextContent("entity_id is required")},
			IsError: true,
		}, nil
	}

	includeHistory, _ := args["include_history"].(bool)
	verbose, _ := args["verbose"].(bool)

	scanCtx, cancel := context.WithTimeout(ctx, h.scanTimeout)
	defer cancel()
	analysis, err := h.buildEntityAnalysis(scanCtx, client, entityID, includeHistory, verbose)
	if err != nil {
		return &mcp.ToolsCallResult{
			Content: []mcp.ContentBlock{mcp.NewTextContent(err.Error())},
			IsError: true,
		}, nil
	}

	format := formatter.ParseFormat(getStringArg(args, "format"))
	if format == formatter.FormatNatural {
		return successResult(h.formatAnalysisNatural(analysis, verbose)), nil
	}

	// JSON format
	output, err := json.Marshal(analysis)
	if err != nil {
		return &mcp.ToolsCallResult{
			Content: []mcp.ContentBlock{mcp.NewTextContent(fmt.Sprintf("Error formatting analysis: %v", err))},
			IsError: true,
		}, nil
	}

	return &mcp.ToolsCallResult{
		Content: []mcp.ContentBlock{mcp.NewTextContent(string(output))},
	}, nil
}

// entityPresence says where Home Assistant knows an analyzed entity from.
type entityPresence int

const (
	// presenceState: the entity has a state object.
	presenceState entityPresence = iota
	// presenceRegistryOnly: no state, but registered (e.g. disabled).
	presenceRegistryOnly
	// presenceNone: confirmed neither a state nor a registry entry.
	presenceNone
)

// resolvedEntity is the outcome of resolveAnalysisState.
type resolvedEntity struct {
	presence entityPresence
	state    *homeassistant.Entity // set for presenceState
	notFound error                 // set for presenceNone: the state lookup's error
}

// resolveAnalysisState finds out where the entity is known from. For
// presenceRegistryOnly, snapshot.EntityRegistry holds its fresh registry entry
// (or the listed one if the lookup failed); for presenceNone it holds none for
// the entity. Only the ErrEntityNotFound sentinel opens the registry fallback,
// and only an empty or rejected fresh lookup means "not registered" (a listed
// entry is stale then). Any other lookup failure falls back to the snapshot
// entry or is returned as an error, so a transport failure never reads as "does
// not exist".
func (h *AnalysisHandlers) resolveAnalysisState(ctx context.Context, snapshot *AnalysisSnapshot, client homeassistant.Client, entityID string) (resolvedEntity, error) {
	if entity := snapshot.FindEntityByID(entityID); entity != nil {
		return resolvedEntity{presence: presenceState, state: entity}, nil
	}
	state, err := client.GetState(ctx, entityID)
	if err == nil {
		return resolvedEntity{presence: presenceState, state: state}, nil
	}
	if !errors.Is(err, homeassistant.ErrEntityNotFound) {
		return resolvedEntity{}, fmt.Errorf("error getting entity state: %w", err)
	}

	entry, lookupErr := client.GetEntityRegistryEntry(ctx, entityID)
	switch {
	case lookupErr == nil && entry != nil && entry.EntityID != "":
		// The snapshot list may be stale (CachedClient) or missing; the fresh
		// entry goes into a copy so extractRegistryInfo and the area scan see it.
		snapshot.EntityRegistry = withRegistryEntry(snapshot.EntityRegistry, *entry)
		return resolvedEntity{presence: presenceRegistryOnly}, nil
	case lookupErr == nil || errors.Is(lookupErr, homeassistant.ErrCommandRejected):
		snapshot.EntityRegistry = withoutRegistryEntry(snapshot.EntityRegistry, entityID)
		return resolvedEntity{presence: presenceNone, notFound: err}, nil
	case snapshot.FindEntityRegistryEntry(entityID) != nil:
		return resolvedEntity{presence: presenceRegistryOnly}, nil
	default:
		return resolvedEntity{}, fmt.Errorf("error getting entity state: %w (registry lookup failed: %w)", err, lookupErr)
	}
}

// withRegistryEntry returns entries with entry in place of the entry of the
// same entity ID, or appended. It never writes into entries' backing array:
// CachedClient hands out its cached slice, which other calls share.
func withRegistryEntry(entries []homeassistant.EntityRegistryEntry, entry homeassistant.EntityRegistryEntry) []homeassistant.EntityRegistryEntry {
	i := slices.IndexFunc(entries, func(e homeassistant.EntityRegistryEntry) bool {
		return e.EntityID == entry.EntityID
	})
	if i < 0 {
		return append(slices.Clip(entries), entry)
	}
	out := slices.Clone(entries)
	out[i] = entry
	return out
}

// withoutRegistryEntry returns a copy of entries without the entry of entityID.
// Like withRegistryEntry it never writes into entries' backing array.
func withoutRegistryEntry(entries []homeassistant.EntityRegistryEntry, entityID string) []homeassistant.EntityRegistryEntry {
	return slices.DeleteFunc(slices.Clone(entries), func(e homeassistant.EntityRegistryEntry) bool {
		return e.EntityID == entityID
	})
}

// newEntityAnalysis resolves the entity's state and fills the analysis header
// from it, or, for a registered entity without a state, from its registry entry.
// An entity known from neither gets a header with only its ID and notFound set.
func (h *AnalysisHandlers) newEntityAnalysis(ctx context.Context, snapshot *AnalysisSnapshot, client homeassistant.Client, entityID string) (*EntityAnalysis, error) {
	resolved, err := h.resolveAnalysisState(ctx, snapshot, client, entityID)
	if err != nil {
		return nil, err
	}

	domain, _, _ := strings.Cut(entityID, ".")
	analysis := &EntityAnalysis{
		EntityID:   entityID,
		Domain:     domain,
		References: &EntityReferences{},
	}
	switch resolved.presence {
	case presenceState:
		state := resolved.state
		if fn, ok := state.Attributes["friendly_name"].(string); ok {
			analysis.FriendlyName = fn
		}
		analysis.State = state.State
		analysis.Attributes = state.Attributes
		analysis.LastChanged = state.LastChanged.Format(time.RFC3339)
		refreshRegistryEntry(ctx, snapshot, client, entityID)
	case presenceRegistryOnly:
		if entry := snapshot.FindEntityRegistryEntry(entityID); entry != nil {
			analysis.FriendlyName = snapshot.EntityDisplayName(entry)
			analysis.NoState = noStateReason(entry)
		}
	case presenceNone:
		analysis.NoState = "not in the entity registry"
		analysis.notFound = resolved.notFound
	}
	analysis.Registry = h.extractRegistryInfo(snapshot, entityID)
	return analysis, nil
}

// refreshRegistryEntry puts the entity's single registry entry into the snapshot:
// Home Assistant's registry list has no aliases. The entity has a state, so a
// failed lookup is no error; the snapshot keeps what the list had.
func refreshRegistryEntry(ctx context.Context, snapshot *AnalysisSnapshot, client homeassistant.Client, entityID string) {
	entry, err := client.GetEntityRegistryEntry(ctx, entityID)
	if err != nil || entry == nil || entry.EntityID == "" {
		return
	}
	snapshot.EntityRegistry = withRegistryEntry(snapshot.EntityRegistry, *entry)
}

// noStateReason says why a registered entity has no state.
func noStateReason(entry *homeassistant.EntityRegistryEntry) string {
	if entry.DisabledBy != "" {
		return "disabled by " + entry.DisabledBy
	}
	return "not currently provided by its integration"
}

// deletedEntityHint explains a report about an entity that is not in the entity
// registry; it returns "" for an entity that exists.
func deletedEntityHint(analysis *EntityAnalysis) string {
	switch {
	case analysis.notFound == nil:
		return ""
	case analysis.References.TotalReferences == 0:
		return "The entity was probably deleted or renamed."
	default:
		return "The entity was probably deleted or renamed; the references listed are leftovers."
	}
}

// unreferencedEntityError is the answer for an ID that has neither a state, a
// registry entry nor any reference found. It claims that nothing references the
// ID only when every source was scanned.
func unreferencedEntityError(notFound error, refs *EntityReferences) error {
	scanned := cmp.Or(strings.Join(refs.ScannedSources, ", "), "none")
	const typoHint = "Check the entity ID for a typo."
	if len(refs.FailedOutcomes) > 0 {
		return fmt.Errorf("error getting entity state: %w\nThe search for references is incomplete (scanned: %s).\n%s\n%s",
			notFound, scanned, formatScanFailureWarning(refs.FailedOutcomes), typoHint)
	}
	return fmt.Errorf("error getting entity state: %w\nNo references found either (scanned: %s).\n%s", notFound, scanned, typoHint)
}

func (h *AnalysisHandlers) buildEntityAnalysis(ctx context.Context, client homeassistant.Client, entityID string, includeHistory, verbose bool) (*EntityAnalysis, error) {
	// Create snapshot of all required data in parallel for better performance
	snapshot := CreateAnalysisSnapshot(ctx, client)

	analysis, err := h.newEntityAnalysis(ctx, snapshot, client, entityID)
	if err != nil {
		return nil, err
	}

	// Find all references. Groups come from the pre-existing AnalysisSnapshot,
	// while area references are tracked as an independent scan outcome.
	outcomes := h.forCall(ctx, client).runAnalysisScans(ctx, client, snapshot, entityID, analysis.References, verbose)
	h.findGroupReferencesWithSnapshot(snapshot, entityID, analysis.References)

	// Groups are read from the state list, so they are unscanned without it.
	outcomes = append(outcomes, ScanOutcome{Source: "groups", Err: snapshot.StatesErr})

	scanned, failed := splitScanOutcomes(outcomes)
	analysis.References.ScannedSources = scanned
	analysis.References.FailedSources = failed
	analysis.References.FailedOutcomes = scanFailures(outcomes)

	// Calculate total references
	analysis.References.TotalReferences = countTotalReferences(analysis.References)

	// Include history if requested
	if includeHistory {
		analysis.History = h.getEntityHistory(ctx, client, entityID)
	}

	if analysis.notFound != nil && analysis.References.TotalReferences == 0 && len(analysis.History) == 0 {
		return nil, unreferencedEntityError(analysis.notFound, analysis.References)
	}

	analysis.Summary = h.generateEntitySummary(analysis)

	return analysis, nil
}

func (h *AnalysisHandlers) getEntityHistory(ctx context.Context, client homeassistant.Client, entityID string) []HistoryEntry {
	endTime := time.Now()
	startTime := endTime.Add(-24 * time.Hour)
	historyData, err := client.GetHistory(ctx, []string{entityID}, startTime, endTime, homeassistant.HistoryOptions{})
	if err != nil || len(historyData[entityID]) == 0 {
		return nil
	}

	var history []HistoryEntry
	for _, entry := range historyData[entityID] {
		if len(history) >= 20 {
			break
		}
		history = append(history, HistoryEntry{
			State:       entry.State,
			LastChanged: entry.LastChangedTime().Format(time.RFC3339),
		})
	}
	return history
}

// extractRegistryInfo builds a RegistryInfo from the snapshot for a given entityID.
// Returns nil if the entity is not found in the entity registry.
func (h *AnalysisHandlers) extractRegistryInfo(snapshot *AnalysisSnapshot, entityID string) *RegistryInfo {
	entry := snapshot.FindEntityRegistryEntry(entityID)
	if entry == nil {
		return nil
	}

	reg := &RegistryInfo{
		Platform:      entry.Platform,
		DeviceID:      entry.DeviceID,
		ConfigEntryID: entry.ConfigEntryID,
		DisabledBy:    entry.DisabledBy,
		HiddenBy:      entry.HiddenBy,
		Icon:          entry.Icon,
		Labels:        entry.Labels,
		Aliases:       namedAliases(entry.Aliases),
	}

	// Resolve area: entity area takes precedence, then device area
	areaID := snapshot.GetEntityArea(entityID)
	if areaID != "" {
		reg.AreaID = areaID
		if area := snapshot.FindAreaByID(areaID); area != nil {
			reg.AreaName = area.Name
		}
	}

	// Resolve device details
	if entry.DeviceID != "" {
		if device := snapshot.FindDeviceByID(entry.DeviceID); device != nil {
			reg.DeviceName = device.DisplayName()
			reg.Manufacturer = device.Manufacturer
			reg.Model = string(device.Model)
		}
	}

	return reg
}

// RegisterAnalysisTools registers all analysis-related tools with the registry.
func RegisterAnalysisTools(registry *mcp.Registry, loader *ConfigLoader) {
	h := NewAnalysisHandlersWithLoader(loader)
	h.RegisterTools(registry)
}
