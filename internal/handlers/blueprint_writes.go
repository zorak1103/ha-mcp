package handlers

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// automationBlueprintKeys and scriptBlueprintKeys are the top-level keys a write to a blueprint
// entry may add or change, besides anything inside use_blueprint: Home Assistant merges every
// top-level key of the stored entry over the blueprint's, so any other key would shadow it.
var (
	automationBlueprintKeys = []string{"alias", "description", "mode", "max"}
	scriptBlueprintKeys     = []string{"alias", "description", "mode", "max", "icon"}
)

// automationBlueprintRefusedArgs and scriptBlueprintRefusedArgs are the update arguments that
// would replace blueprint content; update refuses them on a blueprint entry.
var (
	automationBlueprintRefusedArgs = []string{"trigger", "condition", "action", "automation_action", "variables"}
	scriptBlueprintRefusedArgs     = []string{"sequence", "fields", "variables"}
)

// blueprintPatchPathHint is appended to a patch error on a blueprint entry: its patch applies to
// the stored entry, not to the expanded config get shows.
const blueprintPatchPathHint = " (this entry uses a blueprint: patch paths address its stored entry, " +
	"e.g. /alias or /use_blueprint/input/<name>, not the expanded configuration)"

// blueprintWriteViolations returns the sorted top-level keys whose change from before to after a
// blueprint entry does not allow: a key outside allowed and use_blueprint that was added or
// changed, use_blueprint removed or set to null, id removed or changed. Removing another key
// is allowed (it hands that part back to the blueprint); changes inside use_blueprint are too.
func blueprintWriteViolations(allowed []string, before, after map[string]any) []string {
	var violations []string
	for key, value := range after {
		if key == blueprintRefKey {
			if value == nil {
				violations = append(violations, key)
			}
			continue
		}
		if slices.Contains(allowed, key) {
			continue
		}
		if old, had := before[key]; !had || !reflect.DeepEqual(old, value) {
			violations = append(violations, key)
		}
	}
	for _, key := range []string{blueprintRefKey, "id"} {
		if _, had := before[key]; had {
			if _, kept := after[key]; !kept {
				violations = append(violations, key)
			}
		}
	}
	slices.Sort(violations)
	return violations
}

// presentArgs returns the names that are present in args, in the order of names.
func presentArgs(names []string, args map[string]any) []string {
	var present []string
	for _, name := range names {
		if _, ok := args[name]; ok {
			present = append(present, name)
		}
	}
	return present
}

// blueprintRefusal is the error result of a write to a blueprint entry that would change keys
// the blueprint provides (kind is "automation" or "script"); nothing was written.
//
//nolint:unparam // kind is "script" once manage_script writes blueprint entries the same way.
func blueprintRefusal(kind, displayID, path string, keys []string) *mcp.ToolsCallResult {
	return errorResult(fmt.Sprintf(
		"cannot write %s '%s': it uses blueprint %s, and this write would change %s, which the blueprint "+
			"provides - nothing was written. Change blueprint inputs with patch on /use_blueprint/input/<name>; "+
			"change the structure in the blueprint itself",
		kind, displayID, path, strings.Join(keys, ", ")))
}

// blueprintKeptNote is the success-message clause of a write to a blueprint entry.
func blueprintKeptNote(path string) string {
	return " (blueprint reference kept: " + path + ")"
}
