package handlers

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// automationStateOff is the state of a turned-off automation.
const automationStateOff = "off"

// DeviceReference is an automation or script that uses a device.
type DeviceReference struct {
	Type  string `json:"type"`            // "automation" or "script"
	ID    string `json:"id"`              // entity ID of the automation or script
	State string `json:"state,omitempty"` // automations only; "off" still depends on the device
}

// forEachSearchedString calls visit for every string value in a decoded JSON tree and
// every map key shaped like an entity ID (scene.apply's entities map), the strings
// collectMatchPaths matches. Unlike it, one walk serves all candidate devices.
func forEachSearchedString(node any, visit func(string)) {
	switch v := node.(type) {
	case string:
		visit(v)
	case map[string]any:
		for key, child := range v {
			if entityIDPattern.MatchString(key) {
				visit(key)
			}
			forEachSearchedString(child, visit)
		}
	case []any:
		for _, child := range v {
			forEachSearchedString(child, visit)
		}
	}
}

// deviceRefCollector matches the strings of a config against the candidate devices.
type deviceRefCollector struct {
	candidates map[string][]string // device ID -> its registry entity IDs
	found      map[string]map[DeviceReference]bool
}

func (c *deviceRefCollector) scan(ref DeviceReference, sections []configSection) {
	for _, section := range sections {
		forEachSearchedString(section.value, func(s string) {
			for deviceID, entityIDs := range c.candidates {
				if c.found[deviceID][ref] || !stringReferencesDevice(s, deviceID, entityIDs) {
					continue
				}
				if c.found[deviceID] == nil {
					c.found[deviceID] = make(map[DeviceReference]bool)
				}
				c.found[deviceID][ref] = true
			}
		})
	}
}

// stringReferencesDevice matches a device ID as a substring (32 hex characters, also
// inside templates like device_entities('<id>')) and entity IDs as whole words.
func stringReferencesDevice(s, deviceID string, entityIDs []string) bool {
	if strings.Contains(s, deviceID) {
		return true
	}
	return slices.ContainsFunc(entityIDs, func(id string) bool { return entityIDOccursIn(s, id) })
}

func (c *deviceRefCollector) result() map[string][]DeviceReference {
	refs := make(map[string][]DeviceReference, len(c.found))
	for deviceID, set := range c.found {
		list := make([]DeviceReference, 0, len(set))
		for ref := range set {
			list = append(list, ref)
		}
		slices.SortFunc(list, func(a, b DeviceReference) int {
			return cmp.Or(strings.Compare(a.Type, b.Type), strings.Compare(a.ID, b.ID))
		})
		refs[deviceID] = list
	}
	return refs
}

// scanDeviceReferences loads all automation and script configs once (in parallel,
// through the shared loader) and records which of them use each candidate device.
// A source whose listing or any single config failed is unchecked (automation
// before script); scanErr joins every such error. Configs read before an error
// are still scanned.
func (h *DeviceQueryHandlers) scanDeviceReferences(
	ctx context.Context,
	client homeassistant.Client,
	candidates map[string][]string,
) (refs map[string][]DeviceReference, unchecked []string, scanErr error) {
	var automations []LoadedAutomation
	var scripts []LoadedScript
	var automationErr, scriptErr error
	var wg sync.WaitGroup
	wg.Go(func() { automations, automationErr = h.loader.Automations(ctx, client) })
	wg.Go(func() { scripts, scriptErr = h.loader.Scripts(ctx, client) })
	wg.Wait()

	c := &deviceRefCollector{candidates: candidates, found: make(map[string]map[DeviceReference]bool)}
	var errs []error

	automationErrs := scanAutomationRefs(c, automations, automationErr)
	if len(automationErrs) > 0 {
		unchecked = append(unchecked, configSourceAutomation)
		errs = append(errs, automationErrs...)
	}
	scriptErrs := scanScriptRefs(c, scripts, scriptErr)
	if len(scriptErrs) > 0 {
		unchecked = append(unchecked, configSourceScript)
		errs = append(errs, scriptErrs...)
	}
	return c.result(), unchecked, errors.Join(errs...)
}

func scanAutomationRefs(c *deviceRefCollector, automations []LoadedAutomation, loadErr error) []error {
	var errs []error
	if loadErr != nil {
		errs = append(errs, fmt.Errorf("listing automations: %w", loadErr))
	}
	for _, a := range automations {
		if a.Err != nil {
			errs = append(errs, fmt.Errorf("getting automation %s: %w", a.Entity.EntityID, a.Err))
			continue
		}
		if a.Config == nil {
			continue
		}
		ref := DeviceReference{Type: configSourceAutomation, ID: a.Entity.EntityID, State: a.Entity.State}
		c.scan(ref, searchedAutomationSections(a.Config))
	}
	return errs
}

func scanScriptRefs(c *deviceRefCollector, scripts []LoadedScript, loadErr error) []error {
	var errs []error
	if loadErr != nil {
		errs = append(errs, fmt.Errorf("listing scripts: %w", loadErr))
	}
	for _, s := range scripts {
		if s.Err != nil {
			errs = append(errs, fmt.Errorf("getting script %s: %w", s.Entity.EntityID, s.Err))
			continue
		}
		if s.Config == nil {
			continue
		}
		c.scan(DeviceReference{Type: configSourceScript, ID: s.Entity.EntityID}, searchedScriptSections(s.Config))
	}
	return errs
}

// attachDeviceReferences runs the in-use scan for the all_unavailable issues, if
// any, and fills their referenced_by and details. It returns the unchecked sources
// and the warning to show ("" when the scan was complete or did not run).
func (h *DeviceQueryHandlers) attachDeviceReferences(
	ctx context.Context,
	client homeassistant.Client,
	issues []DeviceHealthIssue,
	in *deviceHealthInput,
) (unchecked []string, warning string) {
	candidates := make(map[string][]string)
	for _, issue := range issues {
		if issue.Category != deviceCategoryAllUnavailable {
			continue
		}
		ids := make([]string, 0, len(in.entitiesByDevice[issue.DeviceID]))
		for _, entity := range in.entitiesByDevice[issue.DeviceID] {
			ids = append(ids, entity.EntityID)
		}
		candidates[issue.DeviceID] = ids
	}
	if len(candidates) == 0 {
		return nil, ""
	}

	refs, unchecked, scanErr := h.scanDeviceReferences(ctx, client, candidates)
	for i := range issues {
		found := refs[issues[i].DeviceID]
		if issues[i].Category != deviceCategoryAllUnavailable || len(found) == 0 {
			continue
		}
		issues[i].ReferencedBy = found
		issues[i].Details += "; used by: " + formatIDList(referenceLabels(found))
	}
	if len(unchecked) > 0 {
		warning = fmt.Sprintf("in-use check incomplete (%s): %v; referenced_by may be missing entries",
			strings.Join(unchecked, ", "), scanErr)
	}
	return unchecked, warning
}

// referenceLabels renders references as "automation.a (off)" / "script.b".
func referenceLabels(refs []DeviceReference) []string {
	labels := make([]string, 0, len(refs))
	for _, ref := range refs {
		if ref.State == automationStateOff {
			labels = append(labels, ref.ID+" (off)")
			continue
		}
		labels = append(labels, ref.ID)
	}
	return labels
}
