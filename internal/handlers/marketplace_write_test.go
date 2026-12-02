package handlers

import (
	"reflect"
	"strings"
	"testing"
)

// marketplaceWriteOK answers each given command with an empty success result.
func marketplaceWriteOK(cmds ...string) map[string]any {
	responses := make(map[string]any, len(cmds))
	for _, cmd := range cmds {
		responses[cmd] = map[string]any{}
	}
	return responses
}

func TestMarketplaceWriteActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		args     map[string]any
		wantCmd  string
		wantData map[string]any
		wantText string
	}{
		{
			name:     "install defaults",
			args:     map[string]any{"action": "install", "repository_id": "1234"},
			wantCmd:  "marketplace/repository/install",
			wantData: map[string]any{"repository": "1234", "confirm_replace_built_in": false},
			wantText: "Repository 1234 installed. Integrations take effect after a Home Assistant restart.",
		},
		{
			name:     "install with version",
			args:     map[string]any{"action": "install", "repository_id": "1234", "version": "v1.2.0"},
			wantCmd:  "marketplace/repository/install",
			wantData: map[string]any{"repository": "1234", "confirm_replace_built_in": false, "version": "v1.2.0"},
			wantText: "Repository 1234 installed (version v1.2.0). Integrations take effect after a Home Assistant restart.",
		},
		{
			name:     "install with empty version omits it",
			args:     map[string]any{"action": "install", "repository_id": "1234", "version": ""},
			wantCmd:  "marketplace/repository/install",
			wantData: map[string]any{"repository": "1234", "confirm_replace_built_in": false},
			wantText: "Repository 1234 installed. Integrations take effect after a Home Assistant restart.",
		},
		{
			name:     "install accepts numeric repository_id",
			args:     map[string]any{"action": "install", "repository_id": float64(1234)},
			wantCmd:  "marketplace/repository/install",
			wantData: map[string]any{"repository": "1234", "confirm_replace_built_in": false},
			wantText: "Repository 1234 installed. Integrations take effect after a Home Assistant restart.",
		},
		{
			name:     "uninstall",
			args:     map[string]any{"action": "uninstall", "repository_id": "1234"},
			wantCmd:  "marketplace/repository/uninstall",
			wantData: map[string]any{"repository": "1234"},
			wantText: "Repository 1234 uninstalled",
		},
		{
			name:     "add_repository",
			args:     map[string]any{"action": "add_repository", "repository": "owner/repo", "category": "theme"},
			wantCmd:  "marketplace/repositories/add",
			wantData: map[string]any{"repository": "owner/repo", "category": "theme"},
			wantText: "Custom repository owner/repo added as theme",
		},
		{
			name:     "remove_repository",
			args:     map[string]any{"action": "remove_repository", "repository_id": "1234"},
			wantCmd:  "marketplace/repositories/remove",
			wantData: map[string]any{"repository": "1234"},
			wantText: "Custom repository 1234 removed from the list (installed files are not touched; use uninstall for that)",
		},
		{
			name:     "refresh",
			args:     map[string]any{"action": "refresh", "repository_id": "1234"},
			wantCmd:  "marketplace/repository/refresh",
			wantData: map[string]any{"repository": "1234"},
			wantText: "Repository 1234 refreshed",
		},
		{
			name:     "toggle_beta on",
			args:     map[string]any{"action": "toggle_beta", "repository_id": "1234", "show_beta": true},
			wantCmd:  "marketplace/repository/beta",
			wantData: map[string]any{"repository": "1234", "show_beta": true},
			wantText: "Beta versions enabled for repository 1234",
		},
		{
			name:     "toggle_beta off",
			args:     map[string]any{"action": "toggle_beta", "repository_id": "1234", "show_beta": false},
			wantCmd:  "marketplace/repository/beta",
			wantData: map[string]any{"repository": "1234", "show_beta": false},
			wantText: "Beta versions disabled for repository 1234",
		},
		{
			name:     "set_version",
			args:     map[string]any{"action": "set_version", "repository_id": "1234", "version": "v2.0.0"},
			wantCmd:  "marketplace/repository/version",
			wantData: map[string]any{"repository": "1234", "version": "v2.0.0"},
			wantText: "Selected version of repository 1234 set to v2.0.0; run action=install to apply it",
		},
		{
			name:     "ignore",
			args:     map[string]any{"action": "ignore", "repository_id": "1234"},
			wantCmd:  "marketplace/repository/ignore",
			wantData: map[string]any{"repository": "1234"},
			wantText: "Repository 1234 ignored",
		},
		{
			name:     "acknowledge_critical",
			args:     map[string]any{"action": "acknowledge_critical", "repository": "owner/repo"},
			wantCmd:  "marketplace/critical/acknowledge",
			wantData: map[string]any{"repository": "owner/repo"},
			wantText: "Critical notice for owner/repo acknowledged",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result, m := runMarketplace(t, marketplaceWriteOK(tt.wantCmd), tt.args)
			text := resultText(t, result)
			if result.IsError {
				t.Fatalf("unexpected error result: %s", text)
			}
			want := []marketplaceCall{{cmd: tt.wantCmd, data: tt.wantData}}
			if !reflect.DeepEqual(m.calls, want) {
				t.Errorf("calls = %#v, want %#v", m.calls, want)
			}
			if text != tt.wantText {
				t.Errorf("text = %q, want %q", text, tt.wantText)
			}
		})
	}
}

func TestMarketplaceInstallConfirmFlag(t *testing.T) {
	t.Parallel()

	const cmd = "marketplace/repository/install"

	tests := []struct {
		name string
		args map[string]any
		want bool
	}{
		{"absent is sent as false", map[string]any{"action": "install", "repository_id": "1234"}, false},
		{"explicit false", map[string]any{"action": "install", "repository_id": "1234", "confirm_replace_built_in": false}, false},
		{"explicit true", map[string]any{"action": "install", "repository_id": "1234", "confirm_replace_built_in": true}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result, m := runMarketplace(t, marketplaceWriteOK(cmd), tt.args)
			if result.IsError {
				t.Fatalf("unexpected error result: %s", resultText(t, result))
			}
			if len(m.calls) != 1 {
				t.Fatalf("calls = %v, want exactly one", m.calls)
			}
			got, present := m.calls[0].data["confirm_replace_built_in"]
			if !present || got != tt.want {
				t.Errorf("confirm_replace_built_in = %v (present=%v), want %v", got, present, tt.want)
			}
		})
	}

	t.Run("non-boolean flag is rejected without sending", func(t *testing.T) {
		t.Parallel()

		result, m := runMarketplace(t, marketplaceWriteOK(cmd), map[string]any{
			"action": "install", "repository_id": "1234", "confirm_replace_built_in": "yes",
		})
		if !result.IsError || !strings.Contains(resultText(t, result), "confirm_replace_built_in") {
			t.Errorf("want confirm_replace_built_in type error, got %q", resultText(t, result))
		}
		if len(m.calls) != 0 {
			t.Errorf("no command must be sent, got %v", m.calls)
		}
	})
}

// runMarketplaceFailing makes every command fail with wantErr and returns the error text and the recorded calls.
func runMarketplaceFailing(t *testing.T, wantErr string, args map[string]any) (text string, m *marketplaceMock) {
	t.Helper()

	m = &marketplaceMock{responses: map[string]any{}, failWith: wantErr}
	result := runMarketplaceWith(t, m, args)
	if !result.IsError {
		t.Fatalf("want error result, got %q", resultText(t, result))
	}
	return resultText(t, result), m
}

func TestMarketplaceInstallReplacesBuiltIn(t *testing.T) {
	t.Parallel()

	text, m := runMarketplaceFailing(t, "command failed: replaces_built_in - would replace the built-in integration", map[string]any{
		"action": "install", "repository_id": "1234",
	})
	if !strings.Contains(text, "confirm_replace_built_in=true") {
		t.Errorf("error %q does not name confirm_replace_built_in=true", text)
	}
	if len(m.calls) != 1 {
		t.Errorf("install must not be retried, calls = %v", m.calls)
	}
}

func TestMarketplaceWriteWarningNotAccepted(t *testing.T) {
	t.Parallel()

	text, m := runMarketplaceFailing(t, "command failed: warning_not_accepted - accept the warning first", map[string]any{
		"action": "install", "repository_id": "1234",
	})
	if !strings.Contains(text, "Settings → Marketplace") {
		t.Errorf("error %q does not point to Settings → Marketplace", text)
	}
	for _, c := range m.calls {
		if c.cmd == "marketplace/warning/accept" || c.cmd == "marketplace/github/connect" {
			t.Errorf("forbidden command sent: %s", c.cmd)
		}
	}
	if len(m.calls) != 1 || m.calls[0].cmd != "marketplace/repository/install" {
		t.Errorf("calls = %v, want only the install command", m.calls)
	}
}

func TestMarketplaceWriteErrorsGoThroughMapper(t *testing.T) {
	t.Parallel()

	cases := map[string]map[string]any{
		"uninstall":            {"action": "uninstall", "repository_id": "1"},
		"add_repository":       {"action": "add_repository", "repository": "o/r", "category": "theme"},
		"remove_repository":    {"action": "remove_repository", "repository_id": "1"},
		"refresh":              {"action": "refresh", "repository_id": "1"},
		"toggle_beta":          {"action": "toggle_beta", "repository_id": "1", "show_beta": true},
		"set_version":          {"action": "set_version", "repository_id": "1", "version": "v1"},
		"ignore":               {"action": "ignore", "repository_id": "1"},
		"acknowledge_critical": {"action": "acknowledge_critical", "repository": "o/r"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			text, _ := runMarketplaceFailing(t, "command failed: repository_not_found - nope", args)
			if !strings.Contains(text, "use action=list") {
				t.Errorf("error %q was not mapped by marketplaceErrorResult", text)
			}
		})
	}
}

func TestMarketplaceWriteMissingArgs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		args    map[string]any
		wantErr string
	}{
		{"install", map[string]any{"action": "install"}, "repository_id parameter is required"},
		{"uninstall", map[string]any{"action": "uninstall"}, "repository_id parameter is required"},
		{"remove_repository", map[string]any{"action": "remove_repository"}, "repository_id parameter is required"},
		{"refresh", map[string]any{"action": "refresh"}, "repository_id parameter is required"},
		{"toggle_beta without repository_id", map[string]any{"action": "toggle_beta", "show_beta": true}, "repository_id parameter is required"},
		{"toggle_beta without show_beta", map[string]any{"action": "toggle_beta", "repository_id": "1234"}, "show_beta parameter is required"},
		{"set_version without repository_id", map[string]any{"action": "set_version", "version": "v1"}, "repository_id parameter is required"},
		{"set_version without version", map[string]any{"action": "set_version", "repository_id": "1234"}, "version parameter is required"},
		{"set_version with empty version", map[string]any{"action": "set_version", "repository_id": "1234", "version": ""}, "version parameter is required"},
		{"ignore", map[string]any{"action": "ignore"}, "repository_id parameter is required"},
		{"add_repository without repository", map[string]any{"action": "add_repository", "category": "theme"}, "repository parameter is required"},
		{"add_repository without category", map[string]any{"action": "add_repository", "repository": "owner/repo"}, "category parameter is required"},
		{"acknowledge_critical", map[string]any{"action": "acknowledge_critical"}, "repository parameter is required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result, m := runMarketplace(t, nil, tt.args)
			if !result.IsError || resultText(t, result) != tt.wantErr {
				t.Errorf("got %q (isError=%v), want %q", resultText(t, result), result.IsError, tt.wantErr)
			}
			if len(m.calls) != 0 {
				t.Errorf("no command must be sent, got %v", m.calls)
			}
		})
	}

	t.Run("toggle_beta with non-boolean show_beta", func(t *testing.T) {
		t.Parallel()

		result, m := runMarketplace(t, nil, map[string]any{"action": "toggle_beta", "repository_id": "1234", "show_beta": "true"})
		if !result.IsError || !strings.Contains(resultText(t, result), "show_beta") {
			t.Errorf("want show_beta type error, got %q", resultText(t, result))
		}
		if len(m.calls) != 0 {
			t.Errorf("no command must be sent, got %v", m.calls)
		}
	})
}

func TestMarketplaceWriteNonStringArgs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		args    map[string]any
		wantKey string
	}{
		{"install with numeric version", map[string]any{"action": "install", "repository_id": "1234", "version": float64(2)}, "version"},
		{"install with boolean version", map[string]any{"action": "install", "repository_id": "1234", "version": true}, "version"},
		{"set_version with numeric version", map[string]any{"action": "set_version", "repository_id": "1234", "version": float64(2)}, "version"},
		{"add_repository with numeric repository", map[string]any{"action": "add_repository", "repository": float64(1), "category": "theme"}, "repository"},
		{"add_repository with numeric category", map[string]any{"action": "add_repository", "repository": "owner/repo", "category": float64(1)}, "category"},
		{"acknowledge_critical with numeric repository", map[string]any{"action": "acknowledge_critical", "repository": float64(1)}, "repository"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result, m := runMarketplace(t, nil, tt.args)
			text := resultText(t, result)
			if !result.IsError || !strings.Contains(text, "invalid "+tt.wantKey+" ") || !strings.Contains(text, "must be a string") {
				t.Errorf("want %s type error, got %q (isError=%v)", tt.wantKey, text, result.IsError)
			}
			if strings.Contains(text, "parameter is required") {
				t.Errorf("type error must not read as a missing argument: %q", text)
			}
			if len(m.calls) != 0 {
				t.Errorf("no command must be sent, got %v", m.calls)
			}
		})
	}

	t.Run("install with null version is treated as absent", func(t *testing.T) {
		t.Parallel()

		result, m := runMarketplace(t, marketplaceWriteOK("marketplace/repository/install"),
			map[string]any{"action": "install", "repository_id": "1234", "version": nil})
		if result.IsError {
			t.Fatalf("unexpected error result: %s", resultText(t, result))
		}
		want := []marketplaceCall{{cmd: "marketplace/repository/install", data: map[string]any{"repository": "1234", "confirm_replace_built_in": false}}}
		if !reflect.DeepEqual(m.calls, want) {
			t.Errorf("calls = %#v, want %#v", m.calls, want)
		}
	})
}
