package handlers

import (
	"slices"
	"testing"
)

// TestManageHelper_TodHasNoOffsetArguments pins that manage_helper does not offer offsets for tod
// helpers: Home Assistant's config and options flow only takes after_time and before_time.
func TestManageHelper_TodHasNoOffsetArguments(t *testing.T) {
	t.Parallel()

	properties := NewConsolidatedHelperHandlers().manageHelperTool().InputSchema.Properties
	for _, arg := range []string{"after_offset", "before_offset"} {
		if _, declared := properties[arg]; declared {
			t.Errorf("manage_helper declares %q, which no Home Assistant flow accepts", arg)
		}
		if slices.Contains(helperTypes[platformTod].optionalFields, arg) {
			t.Errorf("tod metadata lists %q as an optional field", arg)
		}
	}
}
