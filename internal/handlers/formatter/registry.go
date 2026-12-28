package formatter

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// NaturalRegistryFormatter produces human-readable registry output.
type NaturalRegistryFormatter struct{}

// NewNaturalRegistryFormatter creates a new NaturalRegistryFormatter.
func NewNaturalRegistryFormatter() *NaturalRegistryFormatter {
	return &NaturalRegistryFormatter{}
}

// FormatEntityRegistry formats entity registry entries in natural language.
func (f *NaturalRegistryFormatter) FormatEntityRegistry(
	_ context.Context,
	entries []homeassistant.EntityRegistryEntry,
	opts RegistryOptions,
) (string, error) {
	if len(entries) == 0 {
		return MsgNoEntitiesFound, nil
	}

	var result strings.Builder

	// Count enabled vs disabled
	enabledCount := 0
	for _, e := range entries {
		if e.DisabledBy == "" {
			enabledCount++
		}
	}

	// Summary line
	fmt.Fprintf(&result, "Found %d entities (%d enabled).\n\n", len(entries), enabledCount)

	// Domain breakdown
	domainCounts := countEntitiesByDomainNatural(entries, opts.IncludeDisabled)
	if len(domainCounts) > 0 {
		result.WriteString("By Domain:\n")
		writeSortedCounts(&result, domainCounts)
		result.WriteString("\n")
	}

	if opts.Verbose {
		result.WriteString("Entities:\n")
		f.writeVerboseEntityList(&result, entries, opts)
	} else if hasListableEntity(entries, opts.IncludeDisabled) {
		result.WriteString("Entities:\n")
		writeCompactEntityList(&result, entries, opts)
	}

	return strings.TrimSuffix(result.String(), "\n"), nil
}

// EntityListCap is the most entities a natural entity list shows when the
// caller gave no explicit limit; the counts above the list cover all entries.
const EntityListCap = 200

// writeVerboseEntityList writes one detailed line per entity, stopping at
// opts.Limit.
func (f *NaturalRegistryFormatter) writeVerboseEntityList(
	result *strings.Builder,
	entries []homeassistant.EntityRegistryEntry,
	opts RegistryOptions,
) {
	limit := opts.Limit
	if limit <= 0 {
		limit = len(entries)
	}
	for i, e := range entries {
		if i >= limit {
			fmt.Fprintf(result, "... and %d more\n", len(entries)-limit)
			break
		}
		if !opts.IncludeDisabled && e.DisabledBy != "" {
			continue
		}
		f.writeEntityEntry(result, e, opts.Devices)
	}
}

// hasListableEntity reports whether any entry would be listed.
func hasListableEntity(entries []homeassistant.EntityRegistryEntry, includeDisabled bool) bool {
	return includeDisabled && len(entries) > 0 || slices.ContainsFunc(entries, func(e homeassistant.EntityRegistryEntry) bool {
		return e.DisabledBy == ""
	})
}

// writeCompactEntityList writes one "- Name (entity_id)" line per listable
// entity. Without an explicit opts.Limit it stops at EntityListCap.
func writeCompactEntityList(
	result *strings.Builder,
	entries []homeassistant.EntityRegistryEntry,
	opts RegistryOptions,
) {
	listed := 0
	for _, e := range entries {
		if !opts.IncludeDisabled && e.DisabledBy != "" {
			continue
		}
		if opts.Limit > 0 || listed < EntityListCap {
			fmt.Fprintf(result, "- %s\n", entityLabel(e, opts.Devices))
		}
		listed++
	}
	if opts.Limit <= 0 && listed > EntityListCap {
		fmt.Fprintf(result, "... and %d more: pass limit and offset (or cursor) for the rest\n", listed-EntityListCap)
	}
}

// entityLabel returns "<sanitized display name> (<entity_id>)"; the name falls
// back to the entity ID.
func entityLabel(e homeassistant.EntityRegistryEntry, devices map[string]homeassistant.DeviceRegistryEntry) string {
	var device *homeassistant.DeviceRegistryEntry
	if d, ok := devices[e.DeviceID]; ok && e.DeviceID != "" {
		device = &d
	}
	name := SanitizeDisplayName(e.DisplayName(device))
	if name == "" {
		name = e.EntityID
	}
	return fmt.Sprintf("%s (%s)", name, e.EntityID)
}

func (f *NaturalRegistryFormatter) writeEntityEntry(
	result *strings.Builder,
	e homeassistant.EntityRegistryEntry,
	devices map[string]homeassistant.DeviceRegistryEntry,
) {
	result.WriteString("- " + entityLabel(e, devices))

	var details []string
	if e.Platform != "" {
		details = append(details, fmt.Sprintf("platform: %s", e.Platform))
	}
	if e.AreaID != "" {
		details = append(details, fmt.Sprintf("area: %s", e.AreaID))
	}
	if e.DisabledBy != "" {
		details = append(details, "disabled")
	}

	if len(details) > 0 {
		fmt.Fprintf(result, " [%s]", strings.Join(details, ", "))
	}
	result.WriteString("\n")
}

// FormatDeviceRegistry formats device registry entries in natural language.
func (f *NaturalRegistryFormatter) FormatDeviceRegistry(
	_ context.Context,
	entries []homeassistant.DeviceRegistryEntry,
	opts RegistryOptions,
) (string, error) {
	if len(entries) == 0 {
		return "No devices found.", nil
	}

	var result strings.Builder

	// Count enabled vs disabled
	enabledCount := 0
	for _, d := range entries {
		if d.DisabledBy == "" {
			enabledCount++
		}
	}

	// Summary line
	fmt.Fprintf(&result, "Found %d devices", len(entries))
	if enabledCount != len(entries) {
		fmt.Fprintf(&result, " (%d enabled)", enabledCount)
	}
	result.WriteString(".\n\n")

	// Manufacturer breakdown
	mfgCounts := countDevicesByManufacturerNatural(entries, opts.IncludeDisabled)
	if len(mfgCounts) > 0 {
		result.WriteString("By Manufacturer:\n")
		writeSortedCounts(&result, mfgCounts)
		result.WriteString("\n")
	}

	// Every natural device line carries the device id: verbose or EntityMap gets
	// the detailed list, otherwise one compact line per device.
	result.WriteString("Devices:\n")
	if opts.Verbose || opts.EntityMap != nil {
		f.writeVerboseDeviceList(&result, entries, opts)
	} else {
		writeCompactDeviceList(&result, entries, opts.IncludeDisabled)
	}

	return strings.TrimSuffix(result.String(), "\n"), nil
}

// UnnamedDeviceLabel names a device that has neither name_by_user nor name.
const UnnamedDeviceLabel = "Unnamed device"

// deviceLabel returns the name a device is shown by, sanitized to one line:
// name_by_user first, then name, then UnnamedDeviceLabel when there is none or
// it sanitizes to nothing.
func deviceLabel(d homeassistant.DeviceRegistryEntry) string {
	if name := SanitizeDisplayName(d.DisplayName()); name != "" {
		return name
	}
	return UnnamedDeviceLabel
}

// writeVerboseDeviceList writes one detailed line per device (plus its
// entities when an EntityMap is given), stopping at opts.Limit.
func (f *NaturalRegistryFormatter) writeVerboseDeviceList(
	result *strings.Builder,
	entries []homeassistant.DeviceRegistryEntry,
	opts RegistryOptions,
) {
	limit := opts.Limit
	if limit <= 0 {
		limit = len(entries)
	}
	for i, d := range entries {
		if i >= limit {
			fmt.Fprintf(result, "... and %d more\n", len(entries)-limit)
			break
		}
		if !opts.IncludeDisabled && d.DisabledBy != "" {
			continue
		}
		f.writeDeviceEntry(result, d, opts.EntityMap)
	}
}

// writeCompactDeviceList writes one "- Name (device_id)" line per device, with
// a "[disabled]" marker when disabled devices are included. It has no cap: the
// handler has already paginated the entries.
func writeCompactDeviceList(
	result *strings.Builder,
	entries []homeassistant.DeviceRegistryEntry,
	includeDisabled bool,
) {
	for _, d := range entries {
		if d.DisabledBy != "" && !includeDisabled {
			continue
		}
		fmt.Fprintf(result, "- %s (%s)", deviceLabel(d), d.ID)
		if d.DisabledBy != "" {
			result.WriteString(" [disabled]")
		}
		result.WriteString("\n")
	}
}

func (f *NaturalRegistryFormatter) writeDeviceEntry(result *strings.Builder, d homeassistant.DeviceRegistryEntry, entityMap map[string][]EntityInfo) {
	fmt.Fprintf(result, "- %s (%s)", deviceLabel(d), d.ID)

	var details []string
	if d.NameByUser != "" && d.Name != "" && d.Name != d.NameByUser {
		details = append(details, "default name: "+d.Name)
	}
	if d.Manufacturer != "" {
		details = append(details, d.Manufacturer)
	}
	if d.Model.String() != "" {
		details = append(details, d.Model.String())
	}
	if d.AreaID != "" {
		details = append(details, fmt.Sprintf("area: %s", d.AreaID))
	}
	if d.DisabledBy != "" {
		details = append(details, "disabled")
	}

	if len(details) > 0 {
		fmt.Fprintf(result, " [%s]", strings.Join(details, ", "))
	}
	result.WriteString("\n")

	// Show entities if EntityMap is provided
	if entityMap != nil {
		if entities, ok := entityMap[d.ID]; ok && len(entities) > 0 {
			fmt.Fprintf(result, "  Entities (%d):\n", len(entities))
			for _, entity := range entities {
				displayName := entity.EntityID
				if entity.FriendlyName != "" {
					displayName = fmt.Sprintf("%s (%s)", SanitizeDisplayName(entity.FriendlyName), entity.EntityID)
				}
				fmt.Fprintf(result, "  - %s\n", displayName)
			}
		}
	}
}

// FormatAreaRegistry formats area registry entries in natural language.
func (f *NaturalRegistryFormatter) FormatAreaRegistry(
	_ context.Context,
	entries []homeassistant.AreaRegistryEntry,
) (string, error) {
	if len(entries) == 0 {
		return "No areas found.", nil
	}

	var result strings.Builder

	fmt.Fprintf(&result, "Found %d areas:\n", len(entries))

	for _, a := range entries {
		fmt.Fprintf(&result, "- %s (%s)\n", a.Name, a.AreaID)
	}

	return strings.TrimSuffix(result.String(), "\n"), nil
}

// FormatAllRegistries formats a combined summary of all registries.
func (f *NaturalRegistryFormatter) FormatAllRegistries(
	_ context.Context,
	entities []homeassistant.EntityRegistryEntry,
	devices []homeassistant.DeviceRegistryEntry,
	areas []homeassistant.AreaRegistryEntry,
	opts RegistryOptions,
) (string, error) {
	var result strings.Builder
	WriteEntitiesSummary(&result, entities, opts.Devices, opts.IncludeDisabled)
	WriteDevicesSummary(&result, devices, opts.IncludeDisabled)
	WriteAreasSummary(&result, areas)
	return strings.TrimSuffix(result.String(), "\n"), nil
}

// WriteEntitiesSummary writes the "## Entities" section of a type=all summary:
// total, per-domain counts (both over all entries) and one
// "- Name (entity_id)" line per listable entity in entity ID order, capped at
// EntityListCap. devices (may be nil) supplies device names for the labels.
func WriteEntitiesSummary(
	out *strings.Builder,
	entities []homeassistant.EntityRegistryEntry,
	devices map[string]homeassistant.DeviceRegistryEntry,
	includeDisabled bool,
) {
	out.WriteString("## Entities\n\n")
	writeTotalLine(out, len(entities), countEnabled(entities, func(e homeassistant.EntityRegistryEntry) bool {
		return e.DisabledBy == ""
	}), includeDisabled)

	if counts := countEntitiesByDomainNatural(entities, includeDisabled); len(counts) > 0 {
		out.WriteString("By domain:\n")
		writeSortedCounts(out, counts)
		out.WriteString("\n")
	}

	listable := make([]homeassistant.EntityRegistryEntry, 0, len(entities))
	for _, e := range entities {
		if includeDisabled || e.DisabledBy == "" {
			listable = append(listable, e)
		}
	}
	if len(listable) == 0 {
		return
	}
	slices.SortStableFunc(listable, func(a, b homeassistant.EntityRegistryEntry) int {
		return cmp.Compare(a.EntityID, b.EntityID)
	})

	out.WriteString("Entities:\n")
	for _, e := range listable[:min(len(listable), EntityListCap)] {
		fmt.Fprintf(out, "- %s\n", entityLabel(e, devices))
	}
	if more := len(listable) - EntityListCap; more > 0 {
		fmt.Fprintf(out, "... and %d more: use get_registry type=entities with limit/cursor\n", more)
	}
	out.WriteString("\n")
}

// WriteDevicesSummary writes the "## Devices" section of a type=all summary:
// total, per-manufacturer counts and the compact "- Name (device_id)" list.
func WriteDevicesSummary(out *strings.Builder, devices []homeassistant.DeviceRegistryEntry, includeDisabled bool) {
	out.WriteString("## Devices\n\n")
	writeTotalLine(out, len(devices), countEnabled(devices, func(d homeassistant.DeviceRegistryEntry) bool {
		return d.DisabledBy == ""
	}), includeDisabled)

	if counts := countDevicesByManufacturerNatural(devices, includeDisabled); len(counts) > 0 {
		out.WriteString("By manufacturer:\n")
		writeSortedCounts(out, counts)
		out.WriteString("\n")
	}

	var list strings.Builder
	writeCompactDeviceList(&list, devices, includeDisabled)
	if list.Len() > 0 {
		out.WriteString("Devices:\n")
		out.WriteString(list.String())
		out.WriteString("\n")
	}
}

// WriteAreasSummary writes the "## Areas" section of a type=all summary.
func WriteAreasSummary(out *strings.Builder, areas []homeassistant.AreaRegistryEntry) {
	fmt.Fprintf(out, "## Areas\n\nTotal: %d\n\n", len(areas))
	for _, a := range areas {
		fmt.Fprintf(out, "- %s (%s)\n", a.Name, a.AreaID)
	}
}

// writeTotalLine writes "Total: N" plus "(enabled: M)" unless disabled
// entries are included, followed by a blank line.
func writeTotalLine(out *strings.Builder, total, enabled int, includeDisabled bool) {
	fmt.Fprintf(out, "Total: %d", total)
	if !includeDisabled {
		fmt.Fprintf(out, " (enabled: %d)", enabled)
	}
	out.WriteString("\n\n")
}

func countEnabled[T any](entries []T, enabled func(T) bool) int {
	n := 0
	for _, e := range entries {
		if enabled(e) {
			n++
		}
	}
	return n
}

// Helper functions for natural formatter

func countEntitiesByDomainNatural(entries []homeassistant.EntityRegistryEntry, includeDisabled bool) map[string]int {
	counts := make(map[string]int)
	for _, e := range entries {
		if !includeDisabled && e.DisabledBy != "" {
			continue
		}
		domain := ExtractDomain(e.EntityID)
		counts[domain]++
	}
	return counts
}

func countDevicesByManufacturerNatural(entries []homeassistant.DeviceRegistryEntry, includeDisabled bool) map[string]int {
	counts := make(map[string]int)
	for _, d := range entries {
		if !includeDisabled && d.DisabledBy != "" {
			continue
		}
		mfg := d.Manufacturer
		if mfg == "" {
			mfg = "(unknown)"
		}
		counts[mfg]++
	}
	return counts
}

func writeSortedCounts(result *strings.Builder, counts map[string]int) {
	// Sort by count descending, then name ascending
	type kv struct {
		Key   string
		Value int
	}
	var sorted []kv
	for k, v := range counts {
		sorted = append(sorted, kv{k, v})
	}
	slices.SortFunc(sorted, func(a, b kv) int {
		return cmp.Or(
			cmp.Compare(b.Value, a.Value),
			cmp.Compare(a.Key, b.Key),
		)
	})

	for _, kv := range sorted {
		fmt.Fprintf(result, "- %s: %d\n", kv.Key, kv.Value)
	}
}

// JSONRegistryFormatter produces JSON output for registry data.
type JSONRegistryFormatter struct{}

// NewJSONRegistryFormatter creates a new JSONRegistryFormatter.
func NewJSONRegistryFormatter() *JSONRegistryFormatter {
	return &JSONRegistryFormatter{}
}

// withoutEntityOptions returns a copy of entries without their per-domain
// options, which almost every entity carries and only manage_entity get shows.
func withoutEntityOptions(entries []homeassistant.EntityRegistryEntry) []homeassistant.EntityRegistryEntry {
	out := make([]homeassistant.EntityRegistryEntry, len(entries))
	for i := range entries {
		out[i] = entries[i]
		out[i].Options = nil
	}
	return out
}

// FormatEntityRegistry formats entity registry entries as JSON.
func (f *JSONRegistryFormatter) FormatEntityRegistry(
	_ context.Context,
	entries []homeassistant.EntityRegistryEntry,
	_ RegistryOptions,
) (string, error) {
	if entries == nil {
		entries = []homeassistant.EntityRegistryEntry{}
	}
	data, err := json.Marshal(withoutEntityOptions(entries))
	if err != nil {
		return "", fmt.Errorf("failed to marshal entity registry: %w", err)
	}
	return string(data), nil
}

// FormatDeviceRegistry formats device registry entries as JSON.
func (f *JSONRegistryFormatter) FormatDeviceRegistry(
	_ context.Context,
	entries []homeassistant.DeviceRegistryEntry,
	opts RegistryOptions,
) (string, error) {
	if entries == nil {
		entries = []homeassistant.DeviceRegistryEntry{}
	}

	// If EntityMap is provided, augment devices with entity information
	if opts.EntityMap != nil {
		type deviceWithEntities struct {
			homeassistant.DeviceRegistryEntry
			Entities []EntityInfo `json:"entities,omitempty"`
		}

		augmented := make([]deviceWithEntities, len(entries))
		for i, entry := range entries {
			augmented[i] = deviceWithEntities{
				DeviceRegistryEntry: entry,
				Entities:            opts.EntityMap[entry.ID],
			}
		}

		data, err := json.Marshal(augmented)
		if err != nil {
			return "", fmt.Errorf("failed to marshal device registry: %w", err)
		}
		return string(data), nil
	}

	// Default: just marshal the entries
	data, err := json.Marshal(entries)
	if err != nil {
		return "", fmt.Errorf("failed to marshal device registry: %w", err)
	}
	return string(data), nil
}

// FormatAreaRegistry formats area registry entries as JSON.
func (f *JSONRegistryFormatter) FormatAreaRegistry(
	_ context.Context,
	entries []homeassistant.AreaRegistryEntry,
) (string, error) {
	if entries == nil {
		entries = []homeassistant.AreaRegistryEntry{}
	}
	data, err := json.Marshal(entries)
	if err != nil {
		return "", fmt.Errorf("failed to marshal area registry: %w", err)
	}
	return string(data), nil
}

// FormatAllRegistries formats all registries as combined JSON.
func (f *JSONRegistryFormatter) FormatAllRegistries(
	_ context.Context,
	entities []homeassistant.EntityRegistryEntry,
	devices []homeassistant.DeviceRegistryEntry,
	areas []homeassistant.AreaRegistryEntry,
	_ RegistryOptions,
) (string, error) {
	if entities == nil {
		entities = []homeassistant.EntityRegistryEntry{}
	}
	if devices == nil {
		devices = []homeassistant.DeviceRegistryEntry{}
	}
	if areas == nil {
		areas = []homeassistant.AreaRegistryEntry{}
	}

	combined := map[string]any{
		"entities": withoutEntityOptions(entities),
		"devices":  devices,
		"areas":    areas,
	}

	data, err := json.Marshal(combined)
	if err != nil {
		return "", fmt.Errorf("failed to marshal combined registry: %w", err)
	}
	return string(data), nil
}
