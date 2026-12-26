package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func TestAuthTokenSources(t *testing.T) {
	const yamlToken, envToken = "yaml-token-0123456789", "env-token-0123456789"
	tests := []struct {
		name string
		yaml string
		env  string
		want string
	}{
		{name: "off by default", yaml: "", env: "", want: ""},
		{name: "yaml", yaml: yamlToken, env: "", want: yamlToken},
		{name: "env", yaml: "", env: envToken, want: envToken},
		{name: "env over yaml", yaml: yamlToken, env: envToken, want: envToken},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearEnvVars()
			t.Chdir(t.TempDir())
			t.Setenv("HA_MCP_AUTH_TOKEN", tt.env)
			content := "server:\n  auth_token: \"" + tt.yaml + "\"\n"
			if err := os.WriteFile("config.yaml", []byte(content), 0o600); err != nil {
				t.Fatalf("writing config: %v", err)
			}

			cfg, err := Load("config.yaml")
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if cfg.Server.AuthToken != tt.want {
				t.Errorf("Load() AuthToken = %q, want %q", cfg.Server.AuthToken, tt.want)
			}
			cfg, err = LoadWithViper(viper.New(), "config.yaml")
			if err != nil {
				t.Fatalf("LoadWithViper() error = %v", err)
			}
			if cfg.Server.AuthToken != tt.want {
				t.Errorf("LoadWithViper() AuthToken = %q, want %q", cfg.Server.AuthToken, tt.want)
			}
		})
	}
}

// unsetEnvForTest removes a variable and restores its old value after the test. godotenv does not
// override existing variables, even empty ones.
func unsetEnvForTest(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatalf("unsetting %s: %v", name, err)
		}
	}
}

func TestAuthTokenFromDotEnv(t *testing.T) {
	const token = "dotenv-token-0123456789"
	for _, path := range []string{".env", filepath.Join("configs", ".env")} {
		t.Run(path, func(t *testing.T) {
			unsetEnvForTest(t, "HA_MCP_AUTH_TOKEN")
			resetLoadEnvOnce()
			t.Cleanup(resetLoadEnvOnce)
			t.Chdir(t.TempDir())
			if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
				t.Fatalf("creating directory: %v", err)
			}
			if err := os.WriteFile(path, []byte("HA_MCP_AUTH_TOKEN="+token+"\n"), 0o600); err != nil {
				t.Fatalf("writing %s: %v", path, err)
			}

			cfg, err := Load("")
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if cfg.Server.AuthToken != token {
				t.Errorf("AuthToken = %q, want %q", cfg.Server.AuthToken, token)
			}
		})
	}
}

// A broken .env must stop the server: ignoring the file would drop the endpoint token and the
// bind address and start an open server.
func TestBrokenDotEnvIsAnError(t *testing.T) {
	const token = "dotenv-token-0123456789"
	contents := map[string]string{
		"stray text":         "HA_MCP_AUTH_TOKEN=" + token + "\nthis is not a setting\n",
		"unterminated quote": "HA_MCP_AUTH_TOKEN=\"" + token + "\n",
	}
	loaders := map[string]func() (*Config, error){
		"Load":            func() (*Config, error) { return Load("") },
		"LoadWithViper":   func() (*Config, error) { return LoadWithViper(viper.New(), "") },
		"LoadUnvalidated": func() (*Config, error) { return LoadUnvalidated("") },
	}

	for contentName, content := range contents {
		for loaderName, load := range loaders {
			t.Run(contentName+"/"+loaderName, func(t *testing.T) {
				unsetEnvForTest(t, "HA_MCP_AUTH_TOKEN")
				resetLoadEnvOnce()
				t.Cleanup(resetLoadEnvOnce)
				t.Chdir(t.TempDir())
				if err := os.WriteFile(".env", []byte(content), 0o600); err != nil {
					t.Fatalf("writing .env: %v", err)
				}

				// The file is read once per process, but every load must report the problem.
				for i := range 2 {
					_, err := load()
					if err == nil {
						t.Fatalf("load %d: want an error for a broken .env", i+1)
					}
					if !strings.Contains(err.Error(), ".env") {
						t.Errorf("load %d: error should name the file: %v", i+1, err)
					}
					if strings.Contains(err.Error(), token) {
						t.Errorf("load %d: error contains the token: %v", i+1, err)
					}
				}
			})
		}
	}
}

func TestValidateAuthToken(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		token   string
		wantErr bool
	}{
		{name: "off", token: "", wantErr: false},
		{name: "16 characters", token: "0123456789abcdef", wantErr: false},
		{name: "15 characters", token: "0123456789abcde", wantErr: true},
		{name: "blank", token: strings.Repeat(" ", 20), wantErr: true},
		{name: "leading space", token: " 0123456789abcdef", wantErr: true},
		{name: "inner space", token: "0123456789 abcdef", wantErr: true},
		{name: "trailing newline", token: "0123456789abcdef\n", wantErr: true},
		{name: "non-ASCII", token: "0123456789abcdefü", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := &Config{
				HomeAssistant: HomeAssistantConfig{URL: "http://test.local:8123"},
				Server:        ServerConfig{Port: 8080, AuthToken: tt.token},
			}
			err := cfg.Validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
			if token := strings.TrimSpace(tt.token); err != nil && token != "" && strings.Contains(err.Error(), token) {
				t.Errorf("error contains the token: %v", err)
			}
		})
	}
}

func TestMaskedConfig_HidesAuthToken(t *testing.T) {
	t.Parallel()

	cfg := &Config{Server: ServerConfig{AuthToken: "0123456789abcdef"}}
	if got := cfg.MaskedConfig().Server.AuthToken; got != "****" {
		t.Errorf("masked AuthToken = %q, want ****", got)
	}
	if cfg.Server.AuthToken != "0123456789abcdef" {
		t.Error("MaskedConfig() changed the original")
	}
	if got := (&Config{}).MaskedConfig().Server.AuthToken; got != "" {
		t.Errorf("masked empty AuthToken = %q, want empty", got)
	}
}
