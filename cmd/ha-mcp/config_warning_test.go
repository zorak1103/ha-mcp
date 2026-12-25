package main

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/spf13/cobra"

	"github.com/zorak1103/ha-mcp/internal/config"
)

// writeTestConfig creates a config file, including its directory.
func writeTestConfig(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("creating directory: %v", err)
	}
	if err := os.WriteFile(path, []byte("server:\n  read_only: true\n"), 0o600); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}

// isolateHome points the user's home directory at an empty directory and returns it.
func isolateHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return home
}

func TestIgnoredConfigFiles(t *testing.T) {
	isolateHAEnv(t)
	home := isolateHome(t)

	if got := ignoredConfigFiles(""); len(got) != 0 {
		t.Errorf("without config files: got %v, want none", got)
	}

	// A directory of that name is not a config file.
	if err := os.Mkdir("config.yaml", 0o750); err != nil {
		t.Fatalf("creating directory: %v", err)
	}
	if got := ignoredConfigFiles(""); len(got) != 0 {
		t.Errorf("with a directory named config.yaml: got %v, want none", got)
	}
	if err := os.Remove("config.yaml"); err != nil {
		t.Fatalf("removing directory: %v", err)
	}

	homeConfig := filepath.Join(home, ".config", "ha-mcp", "config.yaml")
	want := []string{"config.yaml", filepath.Join("configs", "config.yaml"), homeConfig}
	for _, path := range want {
		writeTestConfig(t, path)
	}
	if diff := cmp.Diff(want, ignoredConfigFiles("")); diff != "" {
		t.Errorf("ignored files mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string(nil), ignoredConfigFiles("other.yaml"), cmpopts.EquateEmpty()); diff != "" {
		t.Errorf("with --config nothing should be reported (-want +got):\n%s", diff)
	}
}

func TestRunConfig_WarnsAboutIgnoredConfigFile(t *testing.T) {
	isolateHAEnv(t)
	isolateHome(t)
	writeTestConfig(t, "config.yaml")

	run := func(cfgFile string) (stdout, stderr string) {
		var out, errOut bytes.Buffer
		cmd := &cobra.Command{}
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)
		app := &App{cfgFile: cfgFile}
		if err := app.runConfig(cmd, nil); err != nil {
			t.Fatalf("runConfig() error = %v", err)
		}
		return out.String(), errOut.String()
	}

	stdout, stderr := run("")
	if !strings.Contains(stderr, "config.yaml") || !strings.Contains(stderr, "--config") {
		t.Errorf("stderr should name the ignored file and --config, got: %q", stderr)
	}
	if strings.Contains(stdout, "--config") {
		t.Errorf("warning should not be part of the configuration output, got: %s", stdout)
	}

	if _, stderr = run("config.yaml"); stderr != "" {
		t.Errorf("with --config: unexpected warning %q", stderr)
	}
}

func TestSetupLogger_WarnsAboutIgnoredConfigFile(t *testing.T) {
	isolateHAEnv(t)
	isolateHome(t)
	writeTestConfig(t, "config.yaml")

	run := func(cfgFile string) string {
		logFile, err := os.Create(filepath.Join(t.TempDir(), "log"))
		if err != nil {
			t.Fatalf("creating log file: %v", err)
		}
		defer func() { _ = logFile.Close() }()
		origOut, origLogger := os.Stdout, slog.Default()
		os.Stdout = logFile
		defer func() {
			os.Stdout = origOut
			slog.SetDefault(origLogger)
		}()

		app := &App{cfgFile: cfgFile}
		app.setupLogger(&config.Config{Logging: config.LoggingConfig{Level: "info"}})

		out, err := os.ReadFile(logFile.Name())
		if err != nil {
			t.Fatalf("reading log: %v", err)
		}
		if !strings.Contains(string(out), "Starting ha-mcp server") {
			t.Fatalf("log output was not captured: %q", out)
		}
		return string(out)
	}

	if out := run(""); !strings.Contains(out, "WARN") || !strings.Contains(out, "file=config.yaml") {
		t.Errorf("log should warn about the ignored config.yaml, got: %s", out)
	}
	if out := run("config.yaml"); strings.Contains(out, "WARN") {
		t.Errorf("with --config: unexpected warning in %s", out)
	}
}

func TestConfigHelpMatchesBehavior(t *testing.T) {
	isolateHAEnv(t)

	usage := NewApp().rootCmd.PersistentFlags().Lookup("config").Usage
	if strings.Contains(usage, "default") {
		t.Errorf("--config usage claims a default file: %q", usage)
	}

	var out bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&out)
	if err := (&App{}).runInit(cmd, nil); err != nil {
		t.Fatalf("runInit() error = %v", err)
	}
	// The generated .env sets these, so editing them in config.yaml has no effect.
	for _, want := range []string{"HA_URL, HA_MCP_PORT, HA_MCP_HOST and HA_MCP_LOG_LEVEL", "'ha-mcp --config config.yaml config'", "'ha-mcp --config config.yaml'"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("next steps should contain %s, got: %s", want, out.String())
		}
	}
}
