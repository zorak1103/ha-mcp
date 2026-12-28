// Package handlers provides MCP tool handlers for Home Assistant operations.
package handlers

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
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
		Description: "Get all entities that an automation or script depends on. Shows triggers, conditions, and action targets.",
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

// EntityReferences contains all automations, scripts, and scenes referencing an entity.
type EntityReferences struct {
	Automations     []AutomationReference     `json:"automations,omitempty"`
	Scripts         []ScriptReference         `json:"scripts,omitempty"`
	Scenes          []SceneReference          `json:"scenes,omitempty"`
	Groups          []string                  `json:"groups,omitempty"`
	AreaReferences  []AreaReference           `json:"area_references,omitempty"`
	Dashboards      []DashboardReference      `json:"dashboards,omitempty"`
	HelperTemplates []HelperTemplateReference `json:"helper_templates,omitempty"`
	TotalReferences int                       `json:"total_references"`
	ScannedSources  []string                  `json:"scanned_sources"`
	FailedSources   []string                  `json:"failed_sources,omitempty"`
	FailedOutcomes  []ScanOutcome             `json:"-"`
}

// DashboardReference describes how a dashboard references an entity, directly
// as a card/chip "entity" field or embedded in a card's Jinja template text.
type DashboardReference struct {
	URLPath string          `json:"url_path"`
	Paths   []ReferencePath `json:"paths,omitempty"`
}

// HelperTemplateReference describes how a template-helper's Jinja template(s)
// reference an entity.
type HelperTemplateReference struct {
	EntityID string   `json:"entity_id"`
	Fields   []string `json:"fields"` // "state", "availability"
}

// AreaReference describes how an automation/script references an entity via its area.
type AreaReference struct {
	EntityID string   `json:"entity_id"`
	Alias    string   `json:"alias,omitempty"`
	Type     string   `json:"type"` // "automation" or "script"
	AreaID   string   `json:"area_id"`
	UsedIn   []string `json:"used_in"` // "trigger", "condition", "action"
}

// UsageExcerpt describes how an entity is referenced in a specific config node.
type UsageExcerpt struct {
	Section string `json:"section"` // "trigger", "condition", "action", "variables", "trigger_variables", "fields", "blueprint_input"
	Summary string `json:"summary"` // compact one-line description
}

// AutomationReference describes how an automation references an entity.
type AutomationReference struct {
	EntityID      string          `json:"entity_id"`
	Alias         string          `json:"alias,omitempty"`
	State         string          `json:"state"`
	LastTriggered string          `json:"last_triggered,omitempty"`
	UsedIn        []string        `json:"used_in"` // "trigger", "condition", "action", "variables", "trigger_variables", "blueprint_input"
	Paths         []ReferencePath `json:"paths,omitempty"`
	Excerpts      []UsageExcerpt  `json:"excerpts,omitempty"`
}

// ScriptReference describes how a script references an entity.
type ScriptReference struct {
	EntityID     string          `json:"entity_id"`
	FriendlyName string          `json:"friendly_name,omitempty"`
	UsedIn       string          `json:"used_in"` // "action" when the sequence names it, else "variables", "fields", "blueprint_input" (comma-joined)
	Paths        []ReferencePath `json:"paths,omitempty"`
	Excerpts     []UsageExcerpt  `json:"excerpts,omitempty"`
}

// SceneReference describes how a scene references an entity.
type SceneReference struct {
	EntityID     string `json:"entity_id"`
	FriendlyName string `json:"friendly_name,omitempty"`
}

// HistoryEntry represents a state change in history.
type HistoryEntry struct {
	State       string `json:"state"`
	LastChanged string `json:"last_changed"`
}

// EntityDependencies represents all dependencies of an automation or script.
type EntityDependencies struct {
	EntityID     string                `json:"entity_id"`
	FriendlyName string                `json:"friendly_name,omitempty"`
	Type         string                `json:"type"` // "automation" or "script"
	Dependencies *DependencyCategories `json:"dependencies"`
	Summary      string                `json:"summary"`

	// configMissing: HA returned no config, so empty Dependencies do not mean "none".
	configMissing bool
}

// DependencyCategories organizes dependencies by their role.
type DependencyCategories struct {
	Triggers   []DependencyEntry `json:"triggers,omitempty"`
	Conditions []DependencyEntry `json:"conditions,omitempty"`
	Actions    []DependencyEntry `json:"actions,omitempty"`
	Variables  []string          `json:"variables,omitempty"`
	Areas      []string          `json:"areas,omitempty"`
	Devices    []string          `json:"devices,omitempty"`
	Services   []string          `json:"services,omitempty"`
}

// DependencyEntry represents a single dependency.
type DependencyEntry struct {
	EntityID    string `json:"entity_id"`
	Type        string `json:"type,omitempty"`        // e.g., "state", "numeric_state", "time"
	Description string `json:"description,omitempty"` // Human-readable description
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

// analysisScan pairs a scan source name with the scan to run for it.
type analysisScan struct {
	source string
	run    func() error
}

// runAnalysisScans runs the reference scans concurrently and returns their
// outcomes in the fixed source order (automations, scripts, scenes, dashboards,
// helper_templates, areas), whatever order they finish in. Each scan writes only
// its own EntityReferences field (the area scan alone writes AreaReferences) and
// its own outcome slot, so no locking is needed.
func (h *AnalysisHandlers) runAnalysisScans(ctx context.Context, client homeassistant.Client, snapshot *AnalysisSnapshot, entityID string, refs *EntityReferences, verbose bool) []ScanOutcome {
	scans := []analysisScan{
		{"automations", func() error { return h.findAutomationReferences(ctx, client, entityID, refs, verbose) }},
		{"scripts", func() error { return h.findScriptReferences(ctx, client, entityID, refs, verbose) }},
		{"scenes", func() error { return h.findSceneReferences(ctx, client, entityID, refs) }},
		{"dashboards", func() error { return h.findDashboardReferences(ctx, client, entityID, refs) }},
		{"helper_templates", func() error { return h.findHelperTemplateReferences(ctx, client, entityID, refs) }},
		// Entity controlled via area_id in automations/scripts.
		{"areas", func() error { return h.findAreaReferencesWithSnapshot(ctx, client, snapshot, entityID, refs) }},
	}

	outcomes := make([]ScanOutcome, len(scans))
	var wg sync.WaitGroup
	for i, scan := range scans {
		outcomes[i].Source = scan.source
		wg.Go(func() { outcomes[i].Err = recoverScan(scan.source, scan.run) })
	}
	wg.Wait()
	return outcomes
}

// recoverScan runs fn and turns a panic into that source's error, so one
// failing scan neither crashes the server nor hides the other sources' results.
func recoverScan(source string, fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%s scan panicked: %v", source, r)
		}
	}()
	return fn()
}

func countTotalReferences(refs *EntityReferences) int {
	return len(refs.Automations) +
		len(refs.Scripts) +
		len(refs.Scenes) +
		len(refs.Groups) +
		len(refs.AreaReferences) +
		len(refs.Dashboards) +
		len(refs.HelperTemplates)
}

// findAutomationReferences scans the loaded automation configs for whole entity
// IDs: triggers, conditions, actions and automationSections. The references
// found are kept when the load was interrupted (the load error is returned) or
// configs could not be read (an error naming their number and the first one is
// returned). An automation HA has no config for is skipped (isNoItemConfig).
func (h *AnalysisHandlers) findAutomationReferences(ctx context.Context, client homeassistant.Client, entityID string, refs *EntityReferences, verbose bool) error {
	automations, loadErr := h.loadAutomations(ctx, client)

	unreadable := unreadableItems{what: "config", kind: "automation"}
	for _, auto := range automations {
		if auto.Err != nil {
			if !isNoItemConfig(auto.Err) {
				unreadable.add(auto.Entity.EntityID, auto.Err)
			}
			continue
		}
		if auto.Config == nil {
			continue
		}
		if ref, found := h.automationReference(auto, entityID, verbose); found {
			refs.Automations = append(refs.Automations, ref)
		}
	}
	return cmp.Or(loadErr, unreadable.err())
}

// automationReference describes where auto's config names entityID; found is
// false when it does not.
func (h *AnalysisHandlers) automationReference(auto LoadedAutomation, entityID string, verbose bool) (ref AutomationReference, found bool) {
	usedIn, paths, excerpts := sectionReferences(automationSections(auto.Config), entityID)
	usedIn = append(h.findEntityUsageInAutomation(auto.Config, entityID), usedIn...)
	if len(usedIn) == 0 {
		return AutomationReference{}, false
	}
	ref = AutomationReference{
		EntityID:      auto.Entity.EntityID,
		Alias:         auto.Entity.FriendlyName,
		State:         auto.Entity.State,
		LastTriggered: auto.Entity.LastTriggered,
		UsedIn:        usedIn,
		Paths:         append(collectAutomationReferencePaths(auto.Config, entityID), paths...),
	}
	if verbose {
		ref.Excerpts = append(collectEntityExcerpts(auto.Config, entityID), excerpts...)
	}
	return ref, true
}

// findScriptReferences scans the loaded script configs (read via
// GetScriptConfig, not GetScript, which costs a full get_states per script) for
// whole entity IDs: the sequence and scriptSections. Interrupted loads,
// unreadable and missing configs are handled as in findAutomationReferences.
func (h *AnalysisHandlers) findScriptReferences(ctx context.Context, client homeassistant.Client, entityID string, refs *EntityReferences, verbose bool) error {
	scripts, loadErr := h.loadScripts(ctx, client)

	unreadable := unreadableItems{what: "config", kind: "script"}
	for _, script := range scripts {
		if script.Err != nil {
			if !isNoItemConfig(script.Err) {
				unreadable.add(script.Entity.EntityID, script.Err)
			}
			continue
		}
		if script.Config == nil {
			continue
		}
		if ref, found := scriptReference(script, entityID, verbose); found {
			refs.Scripts = append(refs.Scripts, ref)
		}
	}
	return cmp.Or(loadErr, unreadable.err())
}

// scriptReference describes where script's config names entityID; found is false
// when it does not. UsedIn stays "action" whenever the sequence names it; the
// other places are then only in the paths.
func scriptReference(script LoadedScript, entityID string, verbose bool) (ref ScriptReference, found bool) {
	usedIn, paths, excerpts := sectionReferences(scriptSections(script.Config), entityID)
	sequencePaths := collectSectionReferencePaths(script.Config.Sequence, "sequence", "action", entityID)
	if len(sequencePaths) > 0 {
		usedIn = []string{usedInAction}
	}
	if len(usedIn) == 0 {
		return ScriptReference{}, false
	}
	fn, _ := script.Entity.Attributes["friendly_name"].(string)
	ref = ScriptReference{
		EntityID:     script.Entity.EntityID,
		FriendlyName: fn,
		UsedIn:       strings.Join(usedIn, ", "),
		Paths:        append(sequencePaths, paths...),
	}
	if verbose {
		ref.Excerpts = append(collectSequenceExcerpts(script.Config.Sequence, entityID), excerpts...)
	}
	return ref, true
}

func (h *AnalysisHandlers) findSceneReferences(ctx context.Context, client homeassistant.Client, entityID string, refs *EntityReferences) error {
	scenes, err := client.ListScenes(ctx)
	if err != nil {
		return err
	}

	for _, scene := range scenes {
		entities, ok := scene.Attributes[attrEntityID].([]any)
		if !ok {
			continue
		}

		for _, e := range entities {
			if eStr, ok := e.(string); ok && eStr == entityID {
				fn := ""
				if name, ok := scene.Attributes["friendly_name"].(string); ok {
					fn = name
				}
				refs.Scenes = append(refs.Scenes, SceneReference{
					EntityID:     scene.EntityID,
					FriendlyName: fn,
				})
				break
			}
		}
	}
	return nil
}

// findDashboardReferences scans every dashboard (including the default one) for
// entity references, both as a direct card/chip "entity" field and embedded in
// a card's Jinja template text (e.g. an icon_color template calling
// states('entity_id')). Only whole entity IDs count (entityIDOccursIn).
// An interrupted load and unreadable configs are reported as in
// findAutomationReferences; a dashboard without a stored config has nothing to
// scan and is not unreadable.
func (h *AnalysisHandlers) findDashboardReferences(ctx context.Context, client homeassistant.Client, entityID string, refs *EntityReferences) error {
	dashboards, loadErr := h.loader.Dashboards(ctx, client)

	match := func(s string) bool { return entityIDOccursIn(s, entityID) }
	unreadable := unreadableItems{what: "config", kind: "dashboard"}
	for _, dash := range dashboards {
		if dash.Err != nil {
			if !isNoStoredDashboardConfig(dash.Err) {
				unreadable.add(cmp.Or(dash.URLPath, "default"), dash.Err)
			}
			continue
		}
		hits := scanDashboardConfig(dash.URLPath, dash.Config, match)
		if len(hits) == 0 {
			continue
		}
		paths := make([]ReferencePath, 0, len(hits))
		for _, hit := range hits {
			paths = append(paths, ReferencePath{Path: hit.Path, Context: hit.Context})
		}
		refs.Dashboards = append(refs.Dashboards, DashboardReference{URLPath: dash.URLPath, Paths: paths})
	}
	return cmp.Or(loadErr, unreadable.err())
}

// Error codes of rejected Home Assistant commands.
const (
	// haErrCodeConfigNotFound answers lovelace/config for a dashboard without a
	// stored config, such as the auto-generated default one.
	haErrCodeConfigNotFound = "config_not_found"
	// haErrCodeNotFound answers automation/config and script/config for an entity
	// that is not loaded, such as the restored placeholder of a leftover registry
	// entry, which get_states still lists.
	haErrCodeNotFound = "not_found"
)

// isRejectedWithCode reports whether err is a command Home Assistant rejected
// with the error code.
func isRejectedWithCode(err error, code string) bool {
	var rejected *homeassistant.CommandRejectedError
	return errors.As(err, &rejected) && rejected.Code == code
}

// isNoStoredDashboardConfig reports whether err is HA's answer that a dashboard
// has no stored config.
func isNoStoredDashboardConfig(err error) bool {
	return isRejectedWithCode(err, haErrCodeConfigNotFound)
}

// isNoItemConfig reports whether err is HA's answer that it has no config for a
// listed automation or script, so there is nothing to scan.
func isNoItemConfig(err error) bool {
	return isRejectedWithCode(err, haErrCodeNotFound)
}

// findHelperTemplateReferences scans template-helper Jinja template fields
// (state/availability, or each template subtype's own template fields) for
// entity references. Only whole entity IDs count (entityIDOccursIn).
// References found in helpers that could be read are recorded even when
// scanHelperTemplates also reports an error (some helper's options could not
// be read); that error is returned after the refs are appended.
func (h *AnalysisHandlers) findHelperTemplateReferences(ctx context.Context, client homeassistant.Client, entityID string, refs *EntityReferences) error {
	match := func(s string) bool { return entityIDOccursIn(s, entityID) }
	hits, scanErr := scanHelperTemplates(ctx, h.loader, client, match)

	fieldsByEntity := make(map[string][]string)
	var order []string
	for _, hit := range hits {
		if _, seen := fieldsByEntity[hit.ObjectID]; !seen {
			order = append(order, hit.ObjectID)
		}
		fieldsByEntity[hit.ObjectID] = append(fieldsByEntity[hit.ObjectID], hit.Context)
	}
	for _, id := range order {
		refs.HelperTemplates = append(refs.HelperTemplates, HelperTemplateReference{
			EntityID: id,
			Fields:   fieldsByEntity[id],
		})
	}
	return scanErr
}

// findGroupReferencesWithSnapshot finds groups that contain the entity using pre-fetched data.
func (h *AnalysisHandlers) findGroupReferencesWithSnapshot(snapshot *AnalysisSnapshot, entityID string, refs *EntityReferences) {
	if snapshot.AllStates == nil {
		return
	}

	for _, s := range snapshot.AllStates {
		if !strings.HasPrefix(s.EntityID, "group.") {
			continue
		}

		entities, ok := s.Attributes[attrEntityID].([]any)
		if !ok {
			continue
		}

		for _, e := range entities {
			if eStr, ok := e.(string); ok && eStr == entityID {
				refs.Groups = append(refs.Groups, s.EntityID)
				break
			}
		}
	}
}

// findAreaReferencesWithSnapshot finds automations and scripts that reference the entity's area using pre-fetched data.
func (h *AnalysisHandlers) findAreaReferencesWithSnapshot(ctx context.Context, client homeassistant.Client, snapshot *AnalysisSnapshot, entityID string, refs *EntityReferences) error {
	entityArea := snapshot.GetEntityArea(entityID)
	if entityArea == "" {
		return nil
	}

	var scanErrs []error
	if err := h.findAreaAutomationReferences(ctx, client, entityArea, refs); err != nil {
		scanErrs = append(scanErrs, err)
	}
	if err := h.findAreaScriptReferences(ctx, client, entityArea, refs); err != nil {
		scanErrs = append(scanErrs, err)
	}
	return errors.Join(scanErrs...)
}

// findAreaAutomationReferences scans the loaded automation configs for the
// entity's area. It reports every config that could not be read, as well as an
// interrupted load, alongside the references it found. An automation HA has no
// config for is skipped (isNoItemConfig).
func (h *AnalysisHandlers) findAreaAutomationReferences(ctx context.Context, client homeassistant.Client, entityArea string, refs *EntityReferences) error {
	automations, loadErr := h.loadAutomations(ctx, client)

	var scanErrs []error
	if loadErr != nil {
		scanErrs = append(scanErrs, fmt.Errorf("listing automations: %w", loadErr))
	}
	for _, auto := range automations {
		if auto.Err != nil {
			if !isNoItemConfig(auto.Err) {
				scanErrs = append(scanErrs, fmt.Errorf("getting automation %s: %w", auto.Entity.EntityID, auto.Err))
			}
			continue
		}
		if auto.Config == nil {
			continue
		}

		usedIn := h.findAreaUsageInConfig(auto.Config.Triggers, auto.Config.Conditions, auto.Config.Actions, entityArea)
		if len(usedIn) > 0 {
			refs.AreaReferences = append(refs.AreaReferences, AreaReference{
				EntityID: auto.Entity.EntityID,
				Alias:    auto.Entity.FriendlyName,
				Type:     traceDomainAutomation,
				AreaID:   entityArea,
				UsedIn:   usedIn,
			})
		}
	}
	return errors.Join(scanErrs...)
}

// findAreaScriptReferences scans the loaded script configs' sequences for the
// entity's area (the live script state has no "sequence" attribute). Like its
// automation sibling it reports configs that could not be read, as well as an
// interrupted load, alongside the references it found.
func (h *AnalysisHandlers) findAreaScriptReferences(ctx context.Context, client homeassistant.Client, entityArea string, refs *EntityReferences) error {
	scripts, loadErr := h.loadScripts(ctx, client)

	var scanErrs []error
	if loadErr != nil {
		scanErrs = append(scanErrs, fmt.Errorf("listing scripts: %w", loadErr))
	}
	for _, script := range scripts {
		if script.Err != nil {
			if !isNoItemConfig(script.Err) {
				scanErrs = append(scanErrs, fmt.Errorf("getting script %s: %w", script.Entity.EntityID, script.Err))
			}
			continue
		}
		if script.Config == nil || !h.searchAreaInSlice(script.Config.Sequence, entityArea) {
			continue
		}

		fn, _ := script.Entity.Attributes["friendly_name"].(string)
		refs.AreaReferences = append(refs.AreaReferences, AreaReference{
			EntityID: script.Entity.EntityID,
			Alias:    fn,
			Type:     traceDomainScript,
			AreaID:   entityArea,
			UsedIn:   []string{usedInAction},
		})
	}
	return errors.Join(scanErrs...)
}

// findAreaUsageInConfig searches for area usage in automation config.
func (h *AnalysisHandlers) findAreaUsageInConfig(triggers, conditions, actions []any, areaID string) []string {
	var usedIn []string

	if h.searchAreaInSlice(triggers, areaID) {
		usedIn = append(usedIn, "trigger")
	}
	if h.searchAreaInSlice(conditions, areaID) {
		usedIn = append(usedIn, "condition")
	}
	if h.searchAreaInSlice(actions, areaID) {
		usedIn = append(usedIn, usedInAction)
	}

	return usedIn
}

// searchAreaInSlice recursively searches for an area_id in a config slice.
func (h *AnalysisHandlers) searchAreaInSlice(items []any, areaID string) bool {
	for _, item := range items {
		if h.searchAreaInValue(item, areaID) {
			return true
		}
	}
	return false
}

// searchAreaInValue recursively searches for an area_id in any config value.
// It delegates to specialized functions based on the value type.
func (h *AnalysisHandlers) searchAreaInValue(val any, areaID string) bool {
	if val == nil {
		return false
	}

	switch v := val.(type) {
	case string:
		return v == areaID
	case []any:
		return h.searchAreaInSlice(v, areaID)
	case map[string]any:
		return h.searchAreaInMap(v, areaID)
	default:
		return false
	}
}

// searchAreaInMap searches for an area_id in a map structure.
func (h *AnalysisHandlers) searchAreaInMap(m map[string]any, areaID string) bool {
	// Check direct area_id field
	if h.matchAreaIDField(m["area_id"], areaID) {
		return true
	}

	// Check target.area_id
	if target, ok := m["target"].(map[string]any); ok {
		if h.matchAreaIDField(target["area_id"], areaID) {
			return true
		}
	}

	// Recursively search nested structures
	for _, subval := range m {
		if h.searchAreaInValue(subval, areaID) {
			return true
		}
	}
	return false
}

// matchAreaIDField checks if an area_id field (string or []any) matches the target areaID.
func (h *AnalysisHandlers) matchAreaIDField(field any, areaID string) bool {
	if field == nil {
		return false
	}

	switch v := field.(type) {
	case string:
		return v == areaID
	case []any:
		for _, item := range v {
			if str, ok := item.(string); ok && str == areaID {
				return true
			}
		}
	}
	return false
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

func (h *AnalysisHandlers) handleGetEntityDependencies(ctx context.Context, client homeassistant.Client, args map[string]any) (*mcp.ToolsCallResult, error) {
	entityID, ok := args[attrEntityID].(string)
	if !ok || entityID == "" {
		return &mcp.ToolsCallResult{
			Content: []mcp.ContentBlock{mcp.NewTextContent("entity_id is required")},
			IsError: true,
		}, nil
	}

	var deps *EntityDependencies
	var err error

	switch {
	case strings.HasPrefix(entityID, "automation."):
		deps, err = h.getAutomationDependencies(ctx, client, entityID)
	case strings.HasPrefix(entityID, "script."):
		deps, err = h.getScriptDependencies(ctx, client, entityID)
	default:
		return &mcp.ToolsCallResult{
			Content: []mcp.ContentBlock{mcp.NewTextContent("entity_id must be an automation or script (e.g., 'automation.my_automation' or 'script.my_script')")},
			IsError: true,
		}, nil
	}

	if err != nil {
		return &mcp.ToolsCallResult{
			Content: []mcp.ContentBlock{mcp.NewTextContent(fmt.Sprintf("Error getting dependencies: %v", err))},
			IsError: true,
		}, nil
	}

	format := formatter.ParseFormat(getStringArg(args, "format"))
	if format == formatter.FormatNatural {
		return successResult(h.formatDependenciesNatural(deps)), nil
	}

	// JSON format
	output, err := json.Marshal(deps)
	if err != nil {
		return &mcp.ToolsCallResult{
			Content: []mcp.ContentBlock{mcp.NewTextContent(fmt.Sprintf("Error formatting dependencies: %v", err))},
			IsError: true,
		}, nil
	}

	return &mcp.ToolsCallResult{
		Content: []mcp.ContentBlock{mcp.NewTextContent(string(output))},
	}, nil
}

func (h *AnalysisHandlers) getAutomationDependencies(ctx context.Context, client homeassistant.Client, entityID string) (*EntityDependencies, error) {
	automationID := strings.TrimPrefix(entityID, "automation.")
	automation, err := client.GetAutomation(ctx, automationID)
	if err != nil {
		return nil, err
	}

	name := automation.FriendlyName
	if name == "" && automation.Config != nil {
		name = automation.Config.Alias
	}

	deps := &EntityDependencies{
		EntityID:     entityID,
		FriendlyName: name,
		Type:         "automation",
		Dependencies: &DependencyCategories{},
	}

	if automation.Config == nil {
		deps.configMissing = true
		deps.Summary = "Automation configuration not available"
		return deps, nil
	}

	// Extract triggers
	deps.Dependencies.Triggers = h.extractDependenciesFromSlice(automation.Config.Triggers, "trigger")

	// Extract conditions
	deps.Dependencies.Conditions = h.extractDependenciesFromSlice(automation.Config.Conditions, "condition")

	// Extract actions
	deps.Dependencies.Actions = h.extractDependenciesFromSlice(automation.Config.Actions, usedInAction)

	// Extract services used
	deps.Dependencies.Services = h.extractServicesFromSlice(automation.Config.Actions)

	// Extract areas and devices; triggers and conditions can use them without an entity_id
	all := slices.Concat(automation.Config.Triggers, automation.Config.Conditions, automation.Config.Actions)
	deps.Dependencies.Areas = h.extractAreasFromSlice(all)
	deps.Dependencies.Devices = h.extractDevicesFromSlice(all)

	// Generate summary
	deps.Summary = h.generateDependencySummary(deps)

	return deps, nil
}

func (h *AnalysisHandlers) getScriptDependencies(ctx context.Context, client homeassistant.Client, entityID string) (*EntityDependencies, error) {
	scriptID := strings.TrimPrefix(entityID, "script.")
	state, err := client.GetState(ctx, "script."+scriptID)
	if err != nil {
		return nil, err
	}

	friendlyName := ""
	if fn, ok := state.Attributes["friendly_name"].(string); ok {
		friendlyName = fn
	}

	deps := &EntityDependencies{
		EntityID:     entityID,
		FriendlyName: friendlyName,
		Type:         "script",
		Dependencies: &DependencyCategories{},
	}

	// The state has no "sequence" attribute; only the stored config does.
	cfg, err := client.GetScriptConfig(ctx, entityID)
	if err != nil {
		return nil, err
	}
	if cfg == nil {
		deps.configMissing = true
		deps.Summary = "Script configuration not available"
		return deps, nil
	}

	// Scripts only have actions (sequence)
	deps.Dependencies.Actions = h.extractDependenciesFromSlice(cfg.Sequence, usedInAction)
	deps.Dependencies.Services = h.extractServicesFromSlice(cfg.Sequence)
	deps.Dependencies.Areas = h.extractAreasFromSlice(cfg.Sequence)
	deps.Dependencies.Devices = h.extractDevicesFromSlice(cfg.Sequence)

	deps.Summary = h.generateDependencySummary(deps)

	return deps, nil
}

// findEntityUsageInAutomation determines where an entity is used in an automation.
func (h *AnalysisHandlers) findEntityUsageInAutomation(config *homeassistant.AutomationConfig, entityID string) []string {
	var usedIn []string

	if referencesEntity(config.Triggers, entityID) {
		usedIn = append(usedIn, "trigger")
	}
	if referencesEntity(config.Conditions, entityID) {
		usedIn = append(usedIn, "condition")
	}
	if referencesEntity(config.Actions, entityID) {
		usedIn = append(usedIn, usedInAction)
	}

	return usedIn
}

// extractDependenciesFromSlice extracts entity dependencies from a config slice.
func (h *AnalysisHandlers) extractDependenciesFromSlice(items []any, _ string) []DependencyEntry {
	seen := make(map[string]DependencyEntry)

	for _, item := range items {
		h.extractDependenciesRecursive(item, seen)
	}

	return h.dependenciesToSortedSlice(seen)
}

// dependenciesToSortedSlice converts a dependency map to a sorted slice.
func (h *AnalysisHandlers) dependenciesToSortedSlice(seen map[string]DependencyEntry) []DependencyEntry {
	result := make([]DependencyEntry, 0, len(seen))
	for _, dep := range seen {
		result = append(result, dep)
	}
	slices.SortFunc(result, func(a, b DependencyEntry) int {
		return cmp.Compare(a.EntityID, b.EntityID)
	})
	return result
}

// extractDependenciesRecursive traverses a value recursively and extracts dependencies.
func (h *AnalysisHandlers) extractDependenciesRecursive(val any, seen map[string]DependencyEntry) {
	if val == nil {
		return
	}

	switch v := val.(type) {
	case []any:
		h.extractDependenciesFromSliceRecursive(v, seen)
	case map[string]any:
		h.extractDependenciesFromMap(v, seen)
	}
}

// extractDependenciesFromSliceRecursive processes a slice of items recursively.
func (h *AnalysisHandlers) extractDependenciesFromSliceRecursive(items []any, seen map[string]DependencyEntry) {
	for _, item := range items {
		h.extractDependenciesRecursive(item, seen)
	}
}

// extractDependenciesFromMap extracts dependencies from a map structure.
func (h *AnalysisHandlers) extractDependenciesFromMap(m map[string]any, seen map[string]DependencyEntry) {
	h.extractDirectEntityDependency(m, seen)
	h.extractTargetEntityDependency(m, seen)
	h.recurseIntoNestedStructures(m, seen)
}

// extractDirectEntityDependency adds every entity of the map's (string or list)
// entity_id as a dependency; an entity already in seen keeps its first entry.
func (h *AnalysisHandlers) extractDirectEntityDependency(m map[string]any, seen map[string]DependencyEntry) {
	entityIDs := h.extractEntityIDs(m)
	if len(entityIDs) == 0 {
		return
	}

	triggerType := h.extractTriggerType(m)
	description := h.generateTriggerDescription(m, triggerType)
	for _, entityID := range entityIDs {
		if _, exists := seen[entityID]; exists {
			continue
		}
		seen[entityID] = DependencyEntry{
			EntityID:    entityID,
			Type:        triggerType,
			Description: description,
		}
	}
}

// extractTargetEntityDependency adds every entity of the target field's (string or
// list) entity_id as a dependency; an entity already in seen keeps its first entry.
func (h *AnalysisHandlers) extractTargetEntityDependency(m map[string]any, seen map[string]DependencyEntry) {
	target, ok := m["target"].(map[string]any)
	if !ok {
		return
	}

	for _, entityID := range h.extractEntityIDs(target) {
		if _, exists := seen[entityID]; exists {
			continue
		}
		seen[entityID] = DependencyEntry{
			EntityID:    entityID,
			Type:        "target",
			Description: "Action target",
		}
	}
}

// recurseIntoNestedStructures recurses into nested structures for dependency extraction,
// in sorted key order: an entity keeps its first entry, so the order must be stable.
func (h *AnalysisHandlers) recurseIntoNestedStructures(m map[string]any, seen map[string]DependencyEntry) {
	for _, key := range slices.Sorted(maps.Keys(m)) {
		if h.shouldRecurseIntoKey(key) {
			h.extractDependenciesRecursive(m[key], seen)
		}
	}
}

// shouldRecurseIntoKey determines if a key should be recursively searched for dependencies.
func (h *AnalysisHandlers) shouldRecurseIntoKey(key string) bool {
	recursiveKeys := map[string]bool{
		"data":               true,
		"choose":             true,
		"sequence":           true,
		targetInfoConditions: true,
		"then":               true,
		"else":               true,
		"default":            true,
		"repeat":             true,
		"while":              true,
		"until":              true,
		"parallel":           true,
		"if":                 true,
		"wait_for_trigger":   true,
		"and":                true,
		"or":                 true,
		"not":                true,
	}
	return recursiveKeys[key]
}

// extractEntityIDs returns the entity IDs of the map's entity_id, which HA accepts
// as a string or a list (see formatter.StringList). HA's cv.comp_entity_ids also accepts a
// comma-separated string ("light.a, light.b"), so every item is split on ",", each part
// trimmed of spaces and empty parts dropped, keeping the order. HA splits only a bare
// string (a list item with a comma fails its validation); splitting list items as well is
// harmless leniency for configs HA would reject anyway.
func (h *AnalysisHandlers) extractEntityIDs(m map[string]any) []string {
	var ids []string
	for _, item := range formatter.StringList(m[attrEntityID]) {
		ids = append(ids, splitEntityIDString(item)...)
	}
	return ids
}

func (h *AnalysisHandlers) extractTriggerType(m map[string]any) string {
	if t, ok := m["trigger"].(string); ok {
		return t
	}
	if t, ok := m["platform"].(string); ok {
		return t
	}
	if _, ok := m["condition"]; ok {
		return excerptConditionState
	}
	if _, ok := m["action"].(string); ok {
		return usedInAction
	}
	if _, ok := m["service"].(string); ok {
		return "service_call"
	}
	return ""
}

// quotedAlternatives renders a string-or-list state field (see formatter.StringList)
// with each item formatted by format (e.g. "'%s'" or "%q") and the items joined by
// formatter.StateListSep (HA matches any one of them); a field without usable items
// renders as "".
func quotedAlternatives(v any, format string) string {
	items := formatter.StringList(v)
	quoted := make([]string, len(items))
	for i, item := range items {
		quoted[i] = fmt.Sprintf(format, item)
	}
	return strings.Join(quoted, formatter.StateListSep)
}

func (h *AnalysisHandlers) generateTriggerDescription(m map[string]any, triggerType string) string {
	switch triggerType {
	case excerptTriggerState:
		to := quotedAlternatives(m["to"], "'%s'")
		from := quotedAlternatives(m["from"], "'%s'")
		if from != "" && to != "" {
			return fmt.Sprintf("State change from %s to %s", from, to)
		} else if to != "" {
			return fmt.Sprintf("State changes to %s", to)
		}
		if formatter.StateChangesOnly(m) {
			return "State trigger (" + formatter.StateChangesOnlyLabel + ")"
		}
		return "State trigger"
	case excerptTriggerNumericState:
		if above, ok := m["above"]; ok {
			return fmt.Sprintf("Numeric state above %v", above)
		}
		if below, ok := m["below"]; ok {
			return fmt.Sprintf("Numeric state below %v", below)
		}
		return "Numeric state trigger"
	case triggerTypeTime:
		if at, ok := m["at"].(string); ok {
			return fmt.Sprintf("At time %s", at)
		}
		return "Time trigger"
	case "condition":
		if condType, ok := m["condition"].(string); ok {
			return fmt.Sprintf("%s condition", condType)
		}
		return "Condition"
	default:
		return ""
	}
}

func (h *AnalysisHandlers) extractServicesFromSlice(items []any) []string {
	seen := make(map[string]bool)
	for _, item := range items {
		h.extractServicesRecursive(item, seen)
	}

	result := make([]string, 0, len(seen))
	for svc := range seen {
		result = append(result, svc)
	}
	slices.Sort(result)
	return result
}

func (h *AnalysisHandlers) extractServicesRecursive(val any, seen map[string]bool) {
	if val == nil {
		return
	}

	switch v := val.(type) {
	case []any:
		for _, item := range v {
			h.extractServicesRecursive(item, seen)
		}
	case map[string]any:
		// Check for service or action key
		if svc, ok := v["service"].(string); ok {
			seen[svc] = true
		}
		if action, ok := v["action"].(string); ok {
			seen[action] = true
		}

		// Recurse
		for _, subval := range v {
			h.extractServicesRecursive(subval, seen)
		}
	}
}

func (h *AnalysisHandlers) extractAreasFromSlice(items []any) []string {
	seen := make(map[string]bool)
	for _, item := range items {
		h.extractAreasRecursive(item, seen)
	}

	result := make([]string, 0, len(seen))
	for area := range seen {
		result = append(result, area)
	}
	slices.Sort(result)
	return result
}

func (h *AnalysisHandlers) extractAreasRecursive(val any, seen map[string]bool) {
	if val == nil {
		return
	}

	switch v := val.(type) {
	case []any:
		for _, item := range v {
			h.extractAreasRecursive(item, seen)
		}
	case map[string]any:
		// Check for area_id
		if areaID, ok := v["area_id"].(string); ok {
			seen[areaID] = true
		}
		if areaIDs, ok := v["area_id"].([]any); ok {
			for _, a := range areaIDs {
				if aStr, ok := a.(string); ok {
					seen[aStr] = true
				}
			}
		}
		// Check target.area_id
		if target, ok := v["target"].(map[string]any); ok {
			if areaID, ok := target["area_id"].(string); ok {
				seen[areaID] = true
			}
		}

		// Recurse
		for _, subval := range v {
			h.extractAreasRecursive(subval, seen)
		}
	}
}

func (h *AnalysisHandlers) extractDevicesFromSlice(items []any) []string {
	seen := make(map[string]bool)
	for _, item := range items {
		h.extractDevicesRecursive(item, seen)
	}

	result := make([]string, 0, len(seen))
	for device := range seen {
		result = append(result, device)
	}
	slices.Sort(result)
	return result
}

func (h *AnalysisHandlers) extractDevicesRecursive(val any, seen map[string]bool) {
	if val == nil {
		return
	}

	switch v := val.(type) {
	case []any:
		for _, item := range v {
			h.extractDevicesRecursive(item, seen)
		}
	case map[string]any:
		// Check for device_id
		if deviceID, ok := v["device_id"].(string); ok {
			seen[deviceID] = true
		}
		if deviceIDs, ok := v["device_id"].([]any); ok {
			for _, d := range deviceIDs {
				if dStr, ok := d.(string); ok {
					seen[dStr] = true
				}
			}
		}
		// Check target.device_id
		if target, ok := v["target"].(map[string]any); ok {
			if deviceID, ok := target["device_id"].(string); ok {
				seen[deviceID] = true
			}
		}

		// Recurse
		for _, subval := range v {
			h.extractDevicesRecursive(subval, seen)
		}
	}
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

// formatRegistry formats the registry section for natural language output.
func (h *AnalysisHandlers) formatRegistry(parts []string, reg *RegistryInfo) []string {
	parts = append(parts, "\nRegistry:")
	if reg.Platform != "" {
		parts = append(parts, fmt.Sprintf("- Platform: %s", reg.Platform))
	}
	if reg.AreaName != "" {
		parts = append(parts, fmt.Sprintf("- Area: %s (%s)", reg.AreaName, reg.AreaID))
	} else if reg.AreaID != "" {
		parts = append(parts, fmt.Sprintf("- Area: %s", reg.AreaID))
	}
	parts = h.formatDeviceDetails(parts, reg)
	if len(reg.Labels) > 0 {
		parts = append(parts, fmt.Sprintf("- Labels: %s", strings.Join(reg.Labels, ", ")))
	}
	if len(reg.Aliases) > 0 {
		parts = append(parts, fmt.Sprintf("- Aliases: %s", strings.Join(reg.Aliases, ", ")))
	}
	if reg.DisabledBy != "" {
		parts = append(parts, fmt.Sprintf("- Disabled by: %s", reg.DisabledBy))
	}
	if reg.HiddenBy != "" {
		parts = append(parts, fmt.Sprintf("- Hidden by: %s", reg.HiddenBy))
	}
	return parts
}

// formatDeviceDetails formats the device line: name, manufacturer and model,
// then the device id in parentheses (the id alone when nothing else is known).
func (h *AnalysisHandlers) formatDeviceDetails(parts []string, reg *RegistryInfo) []string {
	if reg.DeviceName == "" && reg.Manufacturer == "" && reg.Model == "" && reg.DeviceID == "" {
		return parts
	}
	device := reg.DeviceName
	if reg.Manufacturer != "" || reg.Model != "" {
		extra := strings.TrimSpace(reg.Manufacturer + " " + reg.Model)
		if extra != "" && device != "" {
			device = fmt.Sprintf("%s [%s]", device, extra)
		} else if extra != "" {
			device = extra
		}
	}
	if reg.DeviceID != "" {
		if device == "" {
			device = reg.DeviceID
		} else {
			device = fmt.Sprintf("%s (%s)", device, reg.DeviceID)
		}
	}
	return append(parts, fmt.Sprintf("- Device: %s", device))
}

func (h *AnalysisHandlers) generateEntitySummary(analysis *EntityAnalysis) string {
	var parts []string

	// Entity info
	name := analysis.EntityID
	if analysis.FriendlyName != "" {
		name = analysis.FriendlyName
	}
	status := "is currently " + analysis.State
	if analysis.NoState != "" {
		status = "has no state (" + analysis.NoState + ")"
	}
	parts = append(parts, fmt.Sprintf("'%s' (%s) %s.", name, analysis.Domain, status))
	if hint := deletedEntityHint(analysis); hint != "" {
		parts = append(parts, hint)
	}

	// References
	if analysis.References.TotalReferences == 0 {
		parts = append(parts, fmt.Sprintf(
			"No references found (scanned: %s).",
			strings.Join(analysis.References.ScannedSources, ", "),
		))
	} else {
		refParts := []string{}
		if len(analysis.References.Automations) > 0 {
			refParts = append(refParts, fmt.Sprintf("%d automation(s)", len(analysis.References.Automations)))
		}
		if len(analysis.References.Scripts) > 0 {
			refParts = append(refParts, fmt.Sprintf("%d script(s)", len(analysis.References.Scripts)))
		}
		if len(analysis.References.Scenes) > 0 {
			refParts = append(refParts, fmt.Sprintf("%d scene(s)", len(analysis.References.Scenes)))
		}
		if len(analysis.References.Groups) > 0 {
			refParts = append(refParts, fmt.Sprintf("%d group(s)", len(analysis.References.Groups)))
		}
		if len(analysis.References.Dashboards) > 0 {
			refParts = append(refParts, fmt.Sprintf("%d dashboard(s)", len(analysis.References.Dashboards)))
		}
		if len(analysis.References.HelperTemplates) > 0 {
			refParts = append(refParts, fmt.Sprintf("%d helper template(s)", len(analysis.References.HelperTemplates)))
		}
		parts = append(parts, fmt.Sprintf("Referenced by %s.", strings.Join(refParts, ", ")))
	}

	if len(analysis.References.FailedSources) > 0 {
		parts = append(parts, formatScanFailureWarning(analysis.References.FailedOutcomes))
	}

	// Automation details
	for _, auto := range analysis.References.Automations {
		usedInStr := strings.Join(auto.UsedIn, ", ")
		autoName := auto.Alias
		if autoName == "" {
			autoName = auto.EntityID
		}
		parts = append(parts, fmt.Sprintf("- Automation '%s' uses it in: %s", autoName, usedInStr))
	}

	return strings.Join(parts, " ")
}

func (h *AnalysisHandlers) generateDependencySummary(deps *EntityDependencies) string {
	var parts []string

	name := deps.EntityID
	if deps.FriendlyName != "" {
		name = deps.FriendlyName
	}
	parts = append(parts, fmt.Sprintf("'%s' (%s) dependencies:", name, deps.Type))

	if len(deps.Dependencies.Triggers) > 0 {
		parts = append(parts, fmt.Sprintf("- %d trigger entity/entities", len(deps.Dependencies.Triggers)))
	}
	if len(deps.Dependencies.Conditions) > 0 {
		parts = append(parts, fmt.Sprintf("- %d condition entity/entities", len(deps.Dependencies.Conditions)))
	}
	if len(deps.Dependencies.Actions) > 0 {
		parts = append(parts, fmt.Sprintf("- %d action target(s)", len(deps.Dependencies.Actions)))
	}
	if len(deps.Dependencies.Services) > 0 {
		parts = append(parts, fmt.Sprintf("- Services: %s", strings.Join(deps.Dependencies.Services, ", ")))
	}
	if len(deps.Dependencies.Areas) > 0 {
		parts = append(parts, fmt.Sprintf("- Areas: %s", strings.Join(deps.Dependencies.Areas, ", ")))
	}
	if len(deps.Dependencies.Devices) > 0 {
		parts = append(parts, fmt.Sprintf("- Devices: %s", strings.Join(deps.Dependencies.Devices, ", ")))
	}

	return strings.Join(parts, " ")
}

// formatAnalysisNatural formats an EntityAnalysis in natural language.
func (h *AnalysisHandlers) formatAnalysisNatural(analysis *EntityAnalysis, verbose bool) string {
	var parts []string

	// Entity info with friendly name
	name := analysis.FriendlyName
	if name == "" {
		name = analysis.EntityID
	}
	if analysis.NoState != "" {
		parts = append(parts,
			fmt.Sprintf("%s has no state (%s)", formatter.FormatNameWithID(name, analysis.EntityID), analysis.NoState),
			fmt.Sprintf("Domain: %s", analysis.Domain),
		)
	} else {
		parts = append(parts,
			fmt.Sprintf("%s is %s", formatter.FormatNameWithID(name, analysis.EntityID), analysis.State),
			fmt.Sprintf("Domain: %s | Last changed: %s", analysis.Domain, analysis.LastChanged),
		)
	}

	if hint := deletedEntityHint(analysis); hint != "" {
		parts = append(parts, hint)
	}

	// Registry metadata
	if analysis.Registry != nil {
		parts = h.formatRegistry(parts, analysis.Registry)
	}

	// References section
	if analysis.References.TotalReferences == 0 {
		parts = append(parts, fmt.Sprintf(
			"\nNo references found (scanned: %s).",
			strings.Join(analysis.References.ScannedSources, ", "),
		))
	} else {
		parts = h.formatReferences(parts, analysis.References, verbose)
	}

	if len(analysis.References.FailedSources) > 0 {
		parts = append(parts, formatScanFailureWarning(analysis.References.FailedOutcomes))
	}

	// History
	if len(analysis.History) > 0 {
		parts = h.formatHistory(parts, analysis.History)
	}

	return strings.Join(parts, "\n")
}

func (h *AnalysisHandlers) formatReferences(parts []string, refs *EntityReferences, verbose bool) []string {
	parts = append(parts, fmt.Sprintf("\nReferences (%d total):", refs.TotalReferences))
	parts = h.formatAutomationRefs(parts, refs.Automations, verbose)
	parts = h.formatScriptRefs(parts, refs.Scripts, verbose)

	// Scenes
	if len(refs.Scenes) > 0 {
		parts = append(parts, fmt.Sprintf("- %d scenes:", len(refs.Scenes)))
		for _, scene := range refs.Scenes {
			parts = append(parts, fmt.Sprintf("  • %s", scene.EntityID))
		}
	}

	// Groups
	if len(refs.Groups) > 0 {
		parts = append(parts, fmt.Sprintf("- %d groups:", len(refs.Groups)))
		for _, group := range refs.Groups {
			parts = append(parts, fmt.Sprintf("  • %s", group))
		}
	}

	// Area references
	if len(refs.AreaReferences) > 0 {
		parts = append(parts, fmt.Sprintf("- Area references: %d", len(refs.AreaReferences)))
	}

	// Dashboards
	if len(refs.Dashboards) > 0 {
		parts = append(parts, fmt.Sprintf("- %d dashboard(s):", len(refs.Dashboards)))
		for _, dash := range refs.Dashboards {
			label := dash.URLPath
			if label == "" {
				label = "default"
			}
			parts = append(parts, fmt.Sprintf("  • %s (%d location(s))", label, len(dash.Paths)))
		}
	}

	// Helper templates
	if len(refs.HelperTemplates) > 0 {
		parts = append(parts, fmt.Sprintf("- %d helper template(s):", len(refs.HelperTemplates)))
		for _, ht := range refs.HelperTemplates {
			parts = append(parts, fmt.Sprintf("  • %s (%s)", ht.EntityID, strings.Join(ht.Fields, ", ")))
		}
	}

	return parts
}

func (h *AnalysisHandlers) formatAutomationRefs(parts []string, autos []AutomationReference, verbose bool) []string {
	if len(autos) == 0 {
		return parts
	}
	parts = append(parts, fmt.Sprintf("- %d automations:", len(autos)))
	for _, auto := range autos {
		name := auto.Alias
		if name == "" {
			name = auto.EntityID
		}
		parts = append(parts, fmt.Sprintf("  • %s (%s, %s)", name, auto.State, strings.Join(auto.UsedIn, "+")))
		for _, rp := range auto.Paths {
			parts = append(parts, formatReferencePath(rp))
		}
		if verbose {
			for _, ex := range auto.Excerpts {
				parts = append(parts, fmt.Sprintf("    %s: %s", ex.Section, ex.Summary))
			}
		}
	}
	return parts
}

func (h *AnalysisHandlers) formatScriptRefs(parts []string, scripts []ScriptReference, verbose bool) []string {
	if len(scripts) == 0 {
		return parts
	}
	parts = append(parts, fmt.Sprintf("- %d scripts:", len(scripts)))
	for _, script := range scripts {
		name := script.FriendlyName
		if name == "" {
			name = script.EntityID
		}
		parts = append(parts, fmt.Sprintf("  • %s (%s)", name, script.UsedIn))
		for _, rp := range script.Paths {
			parts = append(parts, formatReferencePath(rp))
		}
		if verbose {
			for _, ex := range script.Excerpts {
				parts = append(parts, fmt.Sprintf("    %s: %s", ex.Section, ex.Summary))
			}
		}
	}
	return parts
}

// formatReferencePath formats a single ReferencePath as an indented line.
func formatReferencePath(rp ReferencePath) string {
	if rp.Context != "" {
		return fmt.Sprintf("    %s  (%s)", rp.Path, rp.Context)
	}
	return fmt.Sprintf("    %s", rp.Path)
}

func (h *AnalysisHandlers) formatHistory(parts []string, history []HistoryEntry) []string {
	totalCount := len(history)
	parts = append(parts, fmt.Sprintf("\nHistory (last 24h): %d state changes", totalCount))

	// Show up to 10 most recent changes
	const maxEntries = 10
	showCount := totalCount
	if showCount > maxEntries {
		showCount = maxEntries
	}

	// Start from the end to show newest entries first
	startIdx := totalCount - showCount
	for i := startIdx; i < totalCount; i++ {
		entry := history[i]
		parts = append(parts, fmt.Sprintf("- State: %s at %s", entry.State, entry.LastChanged))
	}

	// Add truncation message if we're showing a subset
	if totalCount > maxEntries {
		parts = append(parts, fmt.Sprintf("(Showing %d of %d changes)", showCount, totalCount))
	}

	return parts
}

// formatDependenciesNatural formats EntityDependencies in natural language.
func (h *AnalysisHandlers) formatDependenciesNatural(deps *EntityDependencies) string {
	var parts []string

	// Entity info
	name := deps.FriendlyName
	if name == "" {
		name = deps.EntityID
	}
	parts = append(parts, fmt.Sprintf("%s (%s) - %s", deps.EntityID, name, deps.Type))

	if deps.configMissing {
		parts = append(parts, "\n"+deps.Summary)
		return strings.Join(parts, "\n")
	}

	// Dependencies section
	d := deps.Dependencies
	totalDeps := len(d.Triggers) + len(d.Conditions) + len(d.Actions)
	if totalDeps+len(d.Services)+len(d.Areas)+len(d.Devices) == 0 {
		parts = append(parts, "\nNo entity dependencies found.")
		return strings.Join(parts, "\n")
	}

	parts = append(parts, "\nDependencies:")
	parts = appendDependencyEntries(parts, "Triggers", d.Triggers)
	parts = appendDependencyEntries(parts, "Conditions", d.Conditions)
	parts = appendDependencyEntries(parts, "Actions", d.Actions)
	parts = appendDependencyNames(parts, "Services", d.Services)
	parts = appendDependencyNames(parts, "Areas", d.Areas)
	parts = appendDependencyNames(parts, "Devices", d.Devices)

	// Summary
	if totalDeps > 0 {
		parts = append(parts, fmt.Sprintf("\nSummary: Uses %d entities across triggers, conditions, and actions.", totalDeps))
	}

	return strings.Join(parts, "\n")
}

// appendDependencyEntries appends a line with the count and entity IDs of entries, if any.
func appendDependencyEntries(parts []string, label string, entries []DependencyEntry) []string {
	if len(entries) == 0 {
		return parts
	}
	ids := make([]string, len(entries))
	for i, e := range entries {
		ids[i] = e.EntityID
	}
	return append(parts, fmt.Sprintf("- %s (%d): %s", label, len(ids), strings.Join(ids, ", ")))
}

// appendDependencyNames appends a line listing names, if any.
func appendDependencyNames(parts []string, label string, names []string) []string {
	if len(names) == 0 {
		return parts
	}
	return append(parts, fmt.Sprintf("- %s: %s", label, strings.Join(names, ", ")))
}

// RegisterAnalysisTools registers all analysis-related tools with the registry.
func RegisterAnalysisTools(registry *mcp.Registry, loader *ConfigLoader) {
	h := NewAnalysisHandlersWithLoader(loader)
	h.RegisterTools(registry)
}
