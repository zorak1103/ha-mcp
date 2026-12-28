package handlers

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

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
