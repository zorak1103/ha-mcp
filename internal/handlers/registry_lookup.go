package handlers

import (
	"errors"
	"fmt"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/homeassistant"
)

// maxRegistryHints caps the "did you mean" candidates a refused registry write names.
const maxRegistryHints = 5

// errRegistryItemNotFound marks a registryLookup failure where no item matched the input.
var errRegistryItemNotFound = errors.New("not found")

// errAmbiguousRegistryItem marks a findForWrite failure where the input equals the name of
// more than one item.
var errAmbiguousRegistryItem = errors.New("ambiguous")

// registryLookup finds an entry of one registry type by the ID or name a caller passed.
type registryLookup[T any] struct {
	kind string // names the type in error texts, e.g. "label"; its argument is kind + "_id"
	id   func(*T) string
	name func(*T) string
}

var (
	areaLookup = registryLookup[homeassistant.AreaRegistryEntry]{
		kind: "area",
		id:   func(e *homeassistant.AreaRegistryEntry) string { return e.AreaID },
		name: func(e *homeassistant.AreaRegistryEntry) string { return e.Name },
	}
	floorLookup = registryLookup[homeassistant.FloorRegistryEntry]{
		kind: "floor",
		id:   func(e *homeassistant.FloorRegistryEntry) string { return e.FloorID },
		name: func(e *homeassistant.FloorRegistryEntry) string { return e.Name },
	}
	labelLookup = registryLookup[homeassistant.LabelRegistryEntry]{
		kind: "label",
		id:   func(e *homeassistant.LabelRegistryEntry) string { return e.LabelID },
		name: func(e *homeassistant.LabelRegistryEntry) string { return e.Name },
	}
	zoneLookup = registryLookup[homeassistant.ZoneRegistryEntry]{
		kind: "zone",
		id:   func(e *homeassistant.ZoneRegistryEntry) string { return e.ID },
		name: func(e *homeassistant.ZoneRegistryEntry) string { return e.Name },
	}
	tagLookup = registryLookup[homeassistant.TagRegistryEntry]{
		kind: "tag",
		id:   func(e *homeassistant.TagRegistryEntry) string { return e.TagID },
		name: func(e *homeassistant.TagRegistryEntry) string { return e.Name },
	}
	personLookup = registryLookup[homeassistant.PersonRegistryEntry]{
		kind: "person",
		id:   func(e *homeassistant.PersonRegistryEntry) string { return e.ID },
		name: func(e *homeassistant.PersonRegistryEntry) string { return e.Name },
	}
)

// findForRead returns the entry a read shows: exact ID, else the first entry with exactly that
// name, else the first whose name contains input (names case-insensitive). Never use it to pick
// the target of a write, see findForWrite.
func (l registryLookup[T]) findForRead(entries []T, input string) (*T, error) {
	if entry := l.byID(entries, input); entry != nil {
		return entry, nil
	}
	if named := l.byName(entries, input); len(named) > 0 {
		return named[0], nil
	}
	if partial := l.byPartialName(entries, input); len(partial) > 0 {
		return partial[0], nil
	}
	return nil, l.notFoundError(input, nil)
}

// findForWrite returns the entry an update or delete targets: exact ID, else the full name of
// exactly one entry (case-insensitive). A name fragment or a name several entries share is
// refused with the candidates, since a write must not land on a guess (issue #510).
func (l registryLookup[T]) findForWrite(entries []T, input string) (*T, error) {
	if entry := l.byID(entries, input); entry != nil {
		return entry, nil
	}
	named := l.byName(entries, input)
	switch len(named) {
	case 0:
		return nil, l.notFoundError(input, l.byPartialName(entries, input))
	case 1:
		return named[0], nil
	default:
		return nil, fmt.Errorf("%w %s name: %q matches %d %ss: %s - use the exact %s_id",
			errAmbiguousRegistryItem, l.kind, input, len(named), l.kind, l.describe(named), l.kind)
	}
}

func (l registryLookup[T]) byID(entries []T, input string) *T {
	for i := range entries {
		if l.id(&entries[i]) == input {
			return &entries[i]
		}
	}
	return nil
}

func (l registryLookup[T]) byName(entries []T, input string) []*T {
	var matches []*T
	for i := range entries {
		if strings.EqualFold(l.name(&entries[i]), input) {
			matches = append(matches, &entries[i])
		}
	}
	return matches
}

func (l registryLookup[T]) byPartialName(entries []T, input string) []*T {
	needle := strings.ToLower(input)
	var matches []*T
	for i := range entries {
		if strings.Contains(strings.ToLower(l.name(&entries[i])), needle) {
			matches = append(matches, &entries[i])
		}
	}
	return matches
}

// notFoundError names up to maxRegistryHints of the hints as candidates.
func (l registryLookup[T]) notFoundError(input string, hints []*T) error {
	suffix := ""
	if len(hints) > 0 {
		shown := hints[:min(len(hints), maxRegistryHints)]
		suffix = "; did you mean " + l.describe(shown)
		if more := len(hints) - len(shown); more > 0 {
			suffix += fmt.Sprintf(" or %d more", more)
		}
		suffix += "? Pass the exact ID or full name"
	}
	return fmt.Errorf("%s %w: %s (tried as %s_id and name)%s", l.kind, errRegistryItemNotFound, input, l.kind, suffix)
}

func (l registryLookup[T]) describe(entries []*T) string {
	parts := make([]string, len(entries))
	for i, entry := range entries {
		parts[i] = fmt.Sprintf("%s (%s)", l.name(entry), l.id(entry))
	}
	return strings.Join(parts, ", ")
}
