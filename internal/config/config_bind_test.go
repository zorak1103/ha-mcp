package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/spf13/viper"
)

// viper's AutomaticEnv would otherwise let the generic SERVER_HOST override both the documented
// variable and the config file, and so expose a server configured for loopback.
func TestServerBindSettings_IgnoreGenericEnvNames(t *testing.T) {
	clearEnvVars()
	t.Chdir(t.TempDir())
	t.Setenv("SERVER_HOST", "0.0.0.0")
	t.Setenv("SERVER_ALLOWED_ORIGINS", "https://evil.example")
	t.Setenv("HA_MCP_HOST", "")
	t.Setenv("HA_MCP_ALLOWED_ORIGINS", "")
	t.Setenv("SERVER_AUTH_TOKEN", "generic-token-0123456789")
	t.Setenv("HA_MCP_AUTH_TOKEN", "")
	if err := os.WriteFile("config.yaml", []byte("server:\n  host: localhost\n"), 0o600); err != nil {
		t.Fatalf("writing config: %v", err)
	}

	check := func(t *testing.T, cfg *Config, err error, wantHost string) {
		t.Helper()
		if err != nil {
			t.Fatalf("loading config: %v", err)
		}
		if cfg.Server.Host != wantHost {
			t.Errorf("Host = %q, want %q", cfg.Server.Host, wantHost)
		}
		if len(cfg.Server.AllowedOrigins) != 0 {
			t.Errorf("AllowedOrigins = %v, want none", cfg.Server.AllowedOrigins)
		}
		if cfg.Server.AuthToken != "" {
			t.Error("AuthToken was taken from the generic variable")
		}
	}

	cfg, err := Load("config.yaml")
	check(t, cfg, err, "localhost")
	cfg, err = LoadWithViper(viper.New(), "config.yaml")
	check(t, cfg, err, "localhost")

	t.Setenv("HA_MCP_HOST", "127.0.0.1")
	cfg, err = Load("config.yaml")
	check(t, cfg, err, "127.0.0.1")
}

func TestServerBindSettings(t *testing.T) {
	const yamlContent = `server:
  host: "localhost"
  allowed_origins:
    - "https://yaml.example.com"
`
	tests := []struct {
		name        string
		yaml        string
		hostEnv     string
		originsEnv  string
		wantHost    string
		wantOrigins []string
	}{
		{name: "unset"},
		{
			name: "yaml", yaml: yamlContent,
			wantHost: "localhost", wantOrigins: []string{"https://yaml.example.com"},
		},
		{
			name: "env", hostEnv: "127.0.0.1", originsEnv: "https://a.example.com,https://b.example.com",
			wantHost: "127.0.0.1", wantOrigins: []string{"https://a.example.com", "https://b.example.com"},
		},
		{
			name: "env over yaml", yaml: yamlContent, hostEnv: "0.0.0.0", originsEnv: "https://env.example.com",
			wantHost: "0.0.0.0", wantOrigins: []string{"https://env.example.com"},
		},
	}

	loaders := map[string]func(string) (*Config, error){
		"Load":          Load,
		"LoadWithViper": func(f string) (*Config, error) { return LoadWithViper(viper.New(), f) },
	}

	for _, tt := range tests {
		for loaderName, load := range loaders {
			t.Run(tt.name+"/"+loaderName, func(t *testing.T) {
				clearEnvVars()
				resetLoadEnvOnce()
				t.Chdir(t.TempDir())
				t.Setenv("HA_MCP_HOST", tt.hostEnv)
				t.Setenv("HA_MCP_ALLOWED_ORIGINS", tt.originsEnv)

				configFile := ""
				if tt.yaml != "" {
					configFile = filepath.Join(t.TempDir(), "config.yaml")
					if err := os.WriteFile(configFile, []byte(tt.yaml), 0o600); err != nil {
						t.Fatalf("writing config: %v", err)
					}
				}

				cfg, err := load(configFile)
				if err != nil {
					t.Fatalf("loading config: %v", err)
				}
				if cfg.Server.Host != tt.wantHost {
					t.Errorf("Host = %q, want %q", cfg.Server.Host, tt.wantHost)
				}
				if diff := cmp.Diff(tt.wantOrigins, cfg.Server.AllowedOrigins, cmpopts.EquateEmpty()); diff != "" {
					t.Errorf("AllowedOrigins mismatch (-want +got):\n%s", diff)
				}
			})
		}
	}
}
