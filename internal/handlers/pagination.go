package handlers

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/zorak1103/ha-mcp/internal/mcp"
)

const (
	// DefaultMaxLimit is the maximum allowed limit for pagination.
	DefaultMaxLimit = 1000
	// NoLimit indicates no limit is applied (backwards compatible).
	NoLimit = 0
)

// PaginationParams holds pagination parameters extracted from tool args.
type PaginationParams struct {
	Limit       int
	Offset      int
	Cursor      string
	FiltersHash string
}

// CursorData holds the cursor structure for pagination.
type CursorData struct {
	Offset      int    `json:"offset"`
	Limit       int    `json:"limit"`
	FiltersHash string `json:"hash"`
}

// PaginationMetadata contains pagination response metadata.
type PaginationMetadata struct {
	Total      int     `json:"total"`
	Count      int     `json:"count"`
	Offset     int     `json:"offset"`
	Limit      int     `json:"limit"`
	HasMore    bool    `json:"has_more"`
	NextCursor *string `json:"next_cursor,omitempty"`
}

// PaginatedResponse wraps items with pagination metadata.
type PaginatedResponse[T any] struct {
	Items      []T                `json:"items"`
	Pagination PaginationMetadata `json:"pagination"`
}

// paginationOffsetSchema returns the schema for the "offset" argument that
// ParsePaginationParams reads, for every tool that paginates through it.
func paginationOffsetSchema() mcp.JSONSchema {
	return mcp.JSONSchema{
		Type:        "integer",
		Description: "Number of results to skip before the first returned item (alternative to cursor)",
	}
}

// ParsePaginationParams extracts pagination parameters from tool arguments.
// If cursor is provided, it decodes the cursor and validates the filters hash.
// filtersForHash should be a map of the current filter values to detect filter changes.
func ParsePaginationParams(args, filtersForHash map[string]any) (PaginationParams, error) {
	params := PaginationParams{}

	// Extract cursor if present
	if cursor, ok := args["cursor"].(string); ok && cursor != "" {
		params.Cursor = cursor
		decoded, err := DecodeCursor(cursor)
		if err != nil {
			return params, fmt.Errorf("invalid cursor: %w", err)
		}
		params.Offset = decoded.Offset
		params.Limit = decoded.Limit
		params.FiltersHash = decoded.FiltersHash

		// Validate filters hash if filters were provided
		if filtersForHash != nil {
			currentHash := ComputeFiltersHash(filtersForHash)
			if currentHash != params.FiltersHash {
				return params, fmt.Errorf("cursor invalid: filters have changed since cursor was created")
			}
		}
		return params, nil
	}

	// Extract limit using type switch
	switch v := args["limit"].(type) {
	case float64:
		params.Limit = int(v)
	case int:
		params.Limit = v
	}

	// Enforce max limit
	if params.Limit > DefaultMaxLimit {
		params.Limit = DefaultMaxLimit
	}

	// Extract offset using type switch
	switch v := args["offset"].(type) {
	case float64:
		params.Offset = int(v)
	case int:
		params.Offset = v
	}

	// Ensure non-negative values
	if params.Offset < 0 {
		params.Offset = 0
	}
	if params.Limit < 0 {
		params.Limit = NoLimit
	}

	// Compute filters hash for cursor creation
	if filtersForHash != nil {
		params.FiltersHash = ComputeFiltersHash(filtersForHash)
	}

	return params, nil
}

// DecodeCursor decodes a base64-encoded cursor string.
func DecodeCursor(cursor string) (*CursorData, error) {
	decoded, err := base64.URLEncoding.DecodeString(cursor)
	if err != nil {
		return nil, fmt.Errorf("failed to decode cursor: %w", err)
	}

	var data CursorData
	if err := json.Unmarshal(decoded, &data); err != nil {
		return nil, fmt.Errorf("failed to unmarshal cursor: %w", err)
	}

	return &data, nil
}

// EncodeCursor creates a base64-encoded cursor string.
func EncodeCursor(offset, limit int, filtersHash string) string {
	data := CursorData{
		Offset:      offset,
		Limit:       limit,
		FiltersHash: filtersHash,
	}

	jsonBytes, _ := json.Marshal(data)
	return base64.URLEncoding.EncodeToString(jsonBytes)
}

// ComputeFiltersHash computes a hash of the filter values for consistency checking.
func ComputeFiltersHash(filters map[string]any) string {
	if len(filters) == 0 {
		return ""
	}

	// Sort keys for deterministic hashing
	keys := make([]string, 0, len(filters))
	for k := range filters {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	// Build ordered representation
	ordered := make([]any, 0, len(filters)*2)
	for _, k := range keys {
		ordered = append(ordered, k, filters[k])
	}

	jsonBytes, _ := json.Marshal(ordered)
	hash := sha256.Sum256(jsonBytes)
	return hex.EncodeToString(hash[:8]) // Use first 8 bytes for shorter hash
}

// ApplyPagination applies pagination to a slice of items.
// Returns a PaginatedResponse with the paginated items and metadata.
// If limit is 0 (NoLimit), returns all items.
func ApplyPagination[T any](items []T, params PaginationParams) PaginatedResponse[T] {
	total := len(items)

	// No limit means return all items
	if params.Limit == NoLimit {
		return PaginatedResponse[T]{
			Items: items,
			Pagination: PaginationMetadata{
				Total:   total,
				Count:   total,
				Offset:  0,
				Limit:   0,
				HasMore: false,
			},
		}
	}

	// Apply offset
	start := params.Offset
	if start > total {
		start = total
	}

	// Apply limit
	end := start + params.Limit
	if end > total {
		end = total
	}

	paginatedItems := items[start:end]
	hasMore := end < total

	var nextCursor *string
	if hasMore {
		cursor := EncodeCursor(end, params.Limit, params.FiltersHash)
		nextCursor = &cursor
	}

	return PaginatedResponse[T]{
		Items: paginatedItems,
		Pagination: PaginationMetadata{
			Total:      total,
			Count:      len(paginatedItems),
			Offset:     start,
			Limit:      params.Limit,
			HasMore:    hasMore,
			NextCursor: nextCursor,
		},
	}
}

// BuildPaginationSummary creates a human-readable summary of pagination state.
func BuildPaginationSummary(meta PaginationMetadata, itemType string) string {
	if meta.Limit == 0 {
		return fmt.Sprintf("Found %d %s", meta.Total, itemType)
	}

	summary := fmt.Sprintf("Showing %d of %d %s", meta.Count, meta.Total, itemType)
	if meta.HasMore {
		summary += fmt.Sprintf(" (offset %d, limit %d, more available)", meta.Offset, meta.Limit)
	}
	return summary
}

// ApplyBudgetedPagination applies ApplyPagination and renders the page with
// render, returning the page and its rendered bytes. When budget > 0, the call
// pages (params.Limit > 0) and the rendering exceeds budget, the page shrinks
// to the largest item count whose rendering fits; one item is returned even
// when it alone exceeds budget. A shrunk page keeps the requested limit, has
// has_more set and a next_cursor that continues at offset+count.
//
// render runs once per probed page size, so it must be pure: it must not call
// Home Assistant.
func ApplyBudgetedPagination[T any](items []T, params PaginationParams, budget int, render func(PaginatedResponse[T]) ([]byte, error)) (PaginatedResponse[T], []byte, error) {
	page := ApplyPagination(items, params)
	out, err := render(page)
	if err != nil || budget <= 0 || params.Limit == NoLimit || len(out) <= budget || page.Pagination.Count <= 1 {
		return page, out, err
	}

	// k = 1 is the floor even when it does not fit; search the largest
	// fitting k in [2, Count-1] only when one item fits.
	best := shrinkPage(page, 1, params)
	bestOut, err := render(best)
	if err != nil || len(bestOut) > budget {
		return best, bestOut, err
	}
	lo, hi := 2, page.Pagination.Count-1
	for lo <= hi {
		mid := lo + (hi-lo)/2
		candidate := shrinkPage(page, mid, params)
		candidateOut, err := render(candidate)
		if err != nil {
			return candidate, candidateOut, err
		}
		if len(candidateOut) <= budget {
			best, bestOut = candidate, candidateOut
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	return best, bestOut, nil
}

// shrinkPage returns page cut to its first k items (0 < k < Count). The
// cursor continues at the first item left out with the requested limit;
// Total, Offset and Limit are unchanged.
func shrinkPage[T any](page PaginatedResponse[T], k int, params PaginationParams) PaginatedResponse[T] {
	cursor := EncodeCursor(page.Pagination.Offset+k, params.Limit, params.FiltersHash)
	meta := page.Pagination
	meta.Count = k
	meta.HasMore = true
	meta.NextCursor = &cursor
	return PaginatedResponse[T]{Items: page.Items[:k], Pagination: meta}
}
