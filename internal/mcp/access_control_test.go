package mcp

import (
	"testing"
)

// TestAccessControlMapCompleteness verifies that all expected tools are classified.
func TestAccessControlMapCompleteness(t *testing.T) {
	t.Parallel()

	// Expected tools count based on AGENTS.md documentation
	expectedTools := []string{
		// State and query
		"get_state",
		"query_entities",
		"query_devices",
		"get_entity_dependencies",
		"analyze_entity",
		"find_references",
		"analyze_target",
		"get_registry",
		"get_logbook",
		"get_datetime",
		"get_system_info",

		// Service operations
		"list_services",
		"call_service",

		// Manageable objects
		"manage_automation",
		"manage_script",
		"manage_scene",
		"manage_helper",
		"helper_action",
		"manage_entity",
		"manage_device",
		"manage_area",
		"manage_label",
		"manage_floor",
		"manage_zone",
		"manage_person",
		"manage_tag",
		"manage_dashboard",
		"manage_config_entry",
		"manage_hacs",
		"manage_marketplace",
		"manage_trace",
		"manage_blueprint",
		"manage_update",
		"manage_todo",
		"manage_calendar",
		"manage_camera",
		"manage_system_log",
		"manage_repairs",
		"manage_statistics",

		// Media and rendering
		"browse_media",
		"sign_media_path",
		"render_template",
		"validate_config",

		// Skill guidance (tool-only client fallback)
		"get_skill",
	}

	accessMap := buildAccessControlMap()

	if len(accessMap) != len(expectedTools) {
		t.Errorf("Access control map has %d tools, expected %d", len(accessMap), len(expectedTools))
	}

	for _, toolName := range expectedTools {
		if _, exists := accessMap[toolName]; !exists {
			t.Errorf("Tool %q is missing from access control map", toolName)
		}
	}
}

// TestPureReadTools verifies that pure read tools are correctly classified.
func TestPureReadTools(t *testing.T) {
	t.Parallel()

	accessMap := buildAccessControlMap()

	pureReadTools := []string{
		"get_state",
		"get_entity_dependencies",
		"analyze_entity",
		"find_references",
		"get_datetime",
		"get_system_info",
		"list_services",
		"browse_media",
		"sign_media_path",
		"validate_config",
		"render_template",
		"get_skill",
	}

	for _, toolName := range pureReadTools {
		classification, exists := accessMap[toolName]
		if !exists {
			t.Errorf("Tool %q not found in access control map", toolName)
			continue
		}

		if classification.ParamName != "" {
			t.Errorf("Tool %q should have empty ParamName, got %q", toolName, classification.ParamName)
		}

		if classification.PureCategory != CategoryRead {
			t.Errorf("Tool %q should be CategoryRead, got %q", toolName, classification.PureCategory)
		}

		if len(classification.Actions) != 0 {
			t.Errorf("Tool %q should have empty Actions map, got %d entries", toolName, len(classification.Actions))
		}
	}
}

func TestManageStatisticsClassification(t *testing.T) {
	t.Parallel()

	accessMap := buildAccessControlMap()

	cls, ok := accessMap["manage_statistics"]
	if !ok {
		t.Fatal("manage_statistics not found in access control map")
	}

	if cls.ParamName != "action" {
		t.Errorf("ParamName = %q, want %q", cls.ParamName, "action")
	}

	readActions := []string{"list", "validate"}
	for _, action := range readActions {
		if got := cls.Actions[action]; got != CategoryRead {
			t.Errorf("action %q classified as %q, want %q", action, got, CategoryRead)
		}
	}
	if got := cls.Actions["clear"]; got != CategoryWrite {
		t.Errorf("action clear classified as %q, want %q", got, CategoryWrite)
	}
	if len(cls.Actions) != 3 {
		t.Errorf("classification has %d actions, want 3", len(cls.Actions))
	}
}

// TestPureWriteTools verifies that pure write tools are correctly classified.
func TestPureWriteTools(t *testing.T) {
	t.Parallel()

	accessMap := buildAccessControlMap()

	pureWriteTools := []string{
		"call_service",
		"helper_action",
	}

	for _, toolName := range pureWriteTools {
		classification, exists := accessMap[toolName]
		if !exists {
			t.Errorf("Tool %q not found in access control map", toolName)
			continue
		}

		if classification.PureCategory != CategoryWrite {
			t.Errorf("Tool %q should be CategoryWrite, got %q", toolName, classification.PureCategory)
		}
	}
}

// TestManagedToolsActions verifies action-based tools have correct read/write classification.
func TestManagedToolsActions(t *testing.T) {
	t.Parallel()

	accessMap := buildAccessControlMap()

	tests := []struct {
		tool         string
		paramName    string
		readActions  []string
		writeActions []string
	}{
		{
			tool:         "manage_automation",
			paramName:    "action",
			readActions:  []string{"list", "get", "coverage", "schema"},
			writeActions: []string{"create", "update", "delete", "toggle", "patch"},
		},
		{
			tool:         "manage_script",
			paramName:    "action",
			readActions:  []string{"list", "get"},
			writeActions: []string{"create", "update", "delete", "execute"},
		},
		{
			tool:         "manage_scene",
			paramName:    "action",
			readActions:  []string{"list", "get"},
			writeActions: []string{"create", "update", "delete", "activate"},
		},
		{
			tool:         "manage_helper",
			paramName:    "action",
			readActions:  []string{"list", "get_details"},
			writeActions: []string{"create", "update", "delete"},
		},
		{
			tool:         "manage_area",
			paramName:    "action",
			readActions:  []string{"list", "get"},
			writeActions: []string{"create", "update", "delete"},
		},
		{
			tool:         "manage_label",
			paramName:    "action",
			readActions:  []string{"list", "get"},
			writeActions: []string{"create", "update", "delete"},
		},
		{
			tool:         "manage_floor",
			paramName:    "action",
			readActions:  []string{"list", "get"},
			writeActions: []string{"create", "update", "delete"},
		},
		{
			tool:         "manage_zone",
			paramName:    "action",
			readActions:  []string{"list", "get"},
			writeActions: []string{"create", "update", "delete"},
		},
		{
			tool:         "manage_person",
			paramName:    "action",
			readActions:  []string{"list", "get"},
			writeActions: []string{"create", "update", "delete"},
		},
		{
			tool:         "manage_tag",
			paramName:    "action",
			readActions:  []string{"list", "get"},
			writeActions: []string{"create", "update", "delete"},
		},
		{
			tool:         "manage_entity",
			paramName:    "action",
			readActions:  []string{"get"},
			writeActions: []string{"update", "delete"},
		},
		{
			tool:         "manage_device",
			paramName:    "action",
			readActions:  []string{"get"},
			writeActions: []string{"update", "delete"},
		},
		{
			tool:         "manage_dashboard",
			paramName:    "action",
			readActions:  []string{"list", "get", "find"},
			writeActions: []string{"create", "update", "delete", "save_config", "patch"},
		},
		{
			tool:         "manage_config_entry",
			paramName:    "action",
			readActions:  []string{"list", "get"},
			writeActions: []string{},
		},
		{
			tool:         "manage_system_log",
			paramName:    "action",
			readActions:  []string{"list"},
			writeActions: []string{"clear"},
		},
		{
			tool:         "manage_repairs",
			paramName:    "action",
			readActions:  []string{"list"},
			writeActions: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.tool, func(t *testing.T) {
			classification, exists := accessMap[tt.tool]
			if !exists {
				t.Fatalf("Tool %q not found in access control map", tt.tool)
			}

			if classification.ParamName != tt.paramName {
				t.Errorf("ParamName = %q, want %q", classification.ParamName, tt.paramName)
			}

			// Verify read actions
			for _, action := range tt.readActions {
				category, exists := classification.Actions[action]
				if !exists {
					t.Errorf("Action %q not found in tool %q", action, tt.tool)
					continue
				}
				if category != CategoryRead {
					t.Errorf("Action %q should be CategoryRead, got %q", action, category)
				}
			}

			// Verify write actions
			for _, action := range tt.writeActions {
				category, exists := classification.Actions[action]
				if !exists {
					t.Errorf("Action %q not found in tool %q", action, tt.tool)
					continue
				}
				if category != CategoryWrite {
					t.Errorf("Action %q should be CategoryWrite, got %q", action, category)
				}
			}
		})
	}
}

// TestHACSActions verifies HACS tool has correct action classification.
func TestHACSActions(t *testing.T) {
	t.Parallel()

	accessMap := buildAccessControlMap()
	classification := accessMap["manage_hacs"]

	if classification.ParamName != "action" {
		t.Errorf("ParamName = %q, want %q", classification.ParamName, "action")
	}

	readActions := []string{"info", "list", "get", "releases", "release_notes", "critical"}
	writeActions := []string{"download", "uninstall", "add_repository", "remove_repository", "refresh", "toggle_beta"}

	for _, action := range readActions {
		if classification.Actions[action] != CategoryRead {
			t.Errorf("HACS action %q should be CategoryRead, got %q", action, classification.Actions[action])
		}
	}

	for _, action := range writeActions {
		if classification.Actions[action] != CategoryWrite {
			t.Errorf("HACS action %q should be CategoryWrite, got %q", action, classification.Actions[action])
		}
	}
}

// TestMarketplaceActions verifies the Marketplace tool has correct action classification.
func TestMarketplaceActions(t *testing.T) {
	t.Parallel()

	accessMap := buildAccessControlMap()
	classification := accessMap["manage_marketplace"]

	if classification.ParamName != "action" {
		t.Errorf("ParamName = %q, want %q", classification.ParamName, "action")
	}

	readActions := []string{"info", "list", "get", "releases", "release_notes", "critical"}
	writeActions := []string{
		"install", "uninstall", "add_repository", "remove_repository", "refresh",
		"toggle_beta", "set_version", "ignore", "acknowledge_critical",
	}

	for _, action := range readActions {
		if classification.Actions[action] != CategoryRead {
			t.Errorf("Marketplace action %q should be CategoryRead, got %q", action, classification.Actions[action])
		}
	}
	for _, action := range writeActions {
		if classification.Actions[action] != CategoryWrite {
			t.Errorf("Marketplace action %q should be CategoryWrite, got %q", action, classification.Actions[action])
		}
	}
	if got, want := len(classification.Actions), len(readActions)+len(writeActions); got != want {
		t.Errorf("classified %d actions, want %d", got, want)
	}
}

// TestRegistryTypesActions verifies registry tools have correct type classification.
func TestRegistryTypesActions(t *testing.T) {
	t.Parallel()

	accessMap := buildAccessControlMap()
	classification := accessMap["get_registry"]

	if classification.ParamName != "type" {
		t.Errorf("ParamName = %q, want %q", classification.ParamName, "type")
	}

	types := []string{"entities", "devices", "areas", "all"}
	for _, typeVal := range types {
		if classification.Actions[typeVal] != CategoryRead {
			t.Errorf("Registry type %q should be CategoryRead, got %q", typeVal, classification.Actions[typeVal])
		}
	}
}

// TestAnalyzeTargetInfo verifies analyze_target has correct info classification.
func TestAnalyzeTargetInfo(t *testing.T) {
	t.Parallel()

	accessMap := buildAccessControlMap()
	classification := accessMap["analyze_target"]

	if classification.ParamName != "info" {
		t.Errorf("ParamName = %q, want %q", classification.ParamName, "info")
	}

	infoTypes := []string{"triggers", "conditions", "services", "entities", "all"}
	for _, info := range infoTypes {
		if classification.Actions[info] != CategoryRead {
			t.Errorf("Target info %q should be CategoryRead, got %q", info, classification.Actions[info])
		}
	}
}

// TestQueryEntityModes verifies query_entities modes are all read-only.
func TestQueryEntityModes(t *testing.T) {
	t.Parallel()

	accessMap := buildAccessControlMap()
	classification := accessMap["query_entities"]

	if classification.ParamName != "mode" {
		t.Errorf("ParamName = %q, want %q", classification.ParamName, "mode")
	}

	readModes := []string{"current", "history", "statistics", "domains", "presence", "health"}
	for _, mode := range readModes {
		if classification.Actions[mode] != CategoryRead {
			t.Errorf("Mode %q should be CategoryRead, got %q", mode, classification.Actions[mode])
		}
	}

	if len(classification.SubActions) != 0 {
		t.Errorf("query_entities should have no SubActions, got %d", len(classification.SubActions))
	}
}

// TestQueryDeviceModes verifies query_devices modes are all read-only.
func TestQueryDeviceModes(t *testing.T) {
	t.Parallel()

	accessMap := buildAccessControlMap()
	classification := accessMap["query_devices"]

	if classification.ParamName != "mode" {
		t.Errorf("ParamName = %q, want %q", classification.ParamName, "mode")
	}

	if classification.Actions["health"] != CategoryRead {
		t.Errorf("Mode %q should be CategoryRead, got %q", "health", classification.Actions["health"])
	}

	if len(classification.SubActions) != 0 {
		t.Errorf("query_devices should have no SubActions, got %d", len(classification.SubActions))
	}
}

// TestLogbookModes verifies get_logbook modes.
func TestLogbookModes(t *testing.T) {
	t.Parallel()

	accessMap := buildAccessControlMap()
	classification := accessMap["get_logbook"]

	if classification.ParamName != "mode" {
		t.Errorf("ParamName = %q, want %q", classification.ParamName, "mode")
	}

	modes := []string{"entries", "correlation"}
	for _, mode := range modes {
		if classification.Actions[mode] != CategoryRead {
			t.Errorf("Logbook mode %q should be CategoryRead, got %q", mode, classification.Actions[mode])
		}
	}
}

// subActionFixture is a synthetic classification with a nested sub-action layout.
// No production tool declares SubActions today, so sub-action handling is pinned against
// this fixture (modeled on the query_entities mode=health action=remove example).
func subActionFixture() map[string]ToolClassification {
	return map[string]ToolClassification{
		"query_fixture": {
			ParamName: "mode",
			Actions:   map[string]ActionCategory{"current": CategoryRead, "health": CategoryRead},
			SubActions: map[string]map[string]ActionCategory{
				"health": {"list": CategoryRead, "remove": CategoryWrite},
			},
		},
		"pure_unset": {},
	}
}

// TestClassifyCall verifies the per-call read/write classification.
func TestClassifyCall(t *testing.T) {
	t.Parallel()

	accessMap := buildAccessControlMap()
	fixture := subActionFixture()

	tests := []struct {
		name      string
		accessMap map[string]ToolClassification
		toolName  string
		args      map[string]any
		want      ActionCategory
	}{
		{"pure read tool", accessMap, "get_state", map[string]any{}, CategoryRead},
		{"pure write tool", accessMap, "call_service", map[string]any{}, CategoryWrite},
		{"read action", accessMap, "manage_automation", map[string]any{"action": "get"}, CategoryRead},
		{"write action", accessMap, "manage_automation", map[string]any{"action": "update"}, CategoryWrite},
		{"read type", accessMap, "get_registry", map[string]any{"type": "all"}, CategoryRead},
		{"missing param, all actions read", accessMap, "get_registry", map[string]any{}, CategoryRead},
		{"read mode", accessMap, "query_entities", map[string]any{"mode": "health"}, CategoryRead},
		{"missing action on tool with a write action", accessMap, "manage_automation", map[string]any{}, CategoryWrite},
		{"empty action on tool with a write action", accessMap, "manage_automation", map[string]any{"action": ""}, CategoryWrite},
		{"unmapped action", accessMap, "manage_automation", map[string]any{"action": "bogus"}, CategoryWrite},
		{"non-string action", accessMap, "manage_automation", map[string]any{"action": 42}, CategoryWrite},
		{"unknown tool", accessMap, "no_such_tool", map[string]any{}, CategoryWrite},
		{"pure tool without category", fixture, "pure_unset", map[string]any{}, CategoryWrite},
		{"read sub-action", fixture, "query_fixture", map[string]any{"mode": "health", "action": "list"}, CategoryRead},
		{"write sub-action", fixture, "query_fixture", map[string]any{"mode": "health", "action": "remove"}, CategoryWrite},
		{"invalid sub-action falls back to mode", fixture, "query_fixture", map[string]any{"mode": "health", "action": "bogus"}, CategoryRead},
		{"missing mode, sub-action is write", fixture, "query_fixture", map[string]any{}, CategoryWrite},
		{"missing action, no actions mapped", map[string]ToolClassification{"empty_tool": {ParamName: "action"}}, "empty_tool", map[string]any{}, CategoryWrite},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := classifyCall(tt.accessMap, tt.toolName, tt.args); got != tt.want {
				t.Errorf("classifyCall(%q, %v) = %q, want %q", tt.toolName, tt.args, got, tt.want)
			}
		})
	}
}

// TestResolveActionKey verifies the action key and category resolved for a call.
func TestResolveActionKey(t *testing.T) {
	t.Parallel()

	c := subActionFixture()["query_fixture"]

	tests := []struct {
		name         string
		args         map[string]any
		wantKey      string
		wantCategory ActionCategory
		wantKnown    bool
	}{
		{"missing param", map[string]any{}, "", "", false},
		{"non-string param", map[string]any{"mode": 1}, "", "", false},
		{"plain mode", map[string]any{"mode": "current"}, "current", CategoryRead, true},
		{"sub-action", map[string]any{"mode": "health", "action": "remove"}, "health:remove", CategoryWrite, true},
		{"invalid sub-action", map[string]any{"mode": "health", "action": "bogus"}, "health", CategoryRead, true},
		{"non-string sub-action", map[string]any{"mode": "health", "action": 7}, "health", CategoryRead, true},
		{"unmapped mode", map[string]any{"mode": "bogus"}, "bogus", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			key, category, known := resolveActionKey(c, tt.args)
			if key != tt.wantKey || category != tt.wantCategory || known != tt.wantKnown {
				t.Errorf("resolveActionKey(%v) = (%q, %q, %v), want (%q, %q, %v)",
					tt.args, key, category, known, tt.wantKey, tt.wantCategory, tt.wantKnown)
			}
		})
	}
}
