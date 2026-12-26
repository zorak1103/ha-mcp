package config

import (
	"os"
	"strings"
	"testing"
)

// writeDotEnvForTest puts a .env file into a fresh working directory and resets the one-time load.
func writeDotEnvForTest(t *testing.T, content string) {
	t.Helper()
	resetLoadEnvOnce()
	t.Cleanup(resetLoadEnvOnce)
	t.Chdir(t.TempDir())
	if err := os.WriteFile(".env", []byte(content), 0o600); err != nil {
		t.Fatalf("writing .env: %v", err)
	}
}

func TestDotEnvWithUTF8BOM(t *testing.T) {
	const bom = "\xef\xbb\xbf"
	tests := []struct {
		name    string
		content string
		env     string
		want    string
	}{
		{name: "setting on first line", content: bom + "HA_MCP_HOST=from-dotenv\n", want: "from-dotenv"},
		{name: "comment on first line", content: bom + "# comment\r\nHA_MCP_HOST=from-dotenv\r\n", want: "from-dotenv"},
		{name: "only a BOM", content: bom, want: ""},
		{name: "existing variable wins", content: bom + "HA_MCP_HOST=from-dotenv\n", env: "from-env", want: "from-env"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			unsetEnvForTest(t, "HA_MCP_HOST")
			if tt.env != "" {
				t.Setenv("HA_MCP_HOST", tt.env)
			}
			writeDotEnvForTest(t, tt.content)

			cfg, err := Load("")
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if cfg.Server.Host != tt.want {
				t.Errorf("Host = %q, want %q", cfg.Server.Host, tt.want)
			}
		})
	}
}

// An existing variable counts as set even when it is empty.
func TestDotEnvKeepsExistingEmptyVariable(t *testing.T) {
	t.Setenv("HA_MCP_HOST", "")
	writeDotEnvForTest(t, "HA_MCP_HOST=from-dotenv\n")

	if _, err := Load(""); err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got := os.Getenv("HA_MCP_HOST"); got != "" {
		t.Errorf("HA_MCP_HOST = %q, want it to stay empty", got)
	}
}

func TestDotEnvUTF16ErrorNamesEncoding(t *testing.T) {
	tests := map[string]string{
		"little endian": "\xff\xfeA\x00=\x00b\x00",
		"big endian":    "\xfe\xff\x00A\x00=\x00b",
	}

	for name, content := range tests {
		t.Run(name, func(t *testing.T) {
			writeDotEnvForTest(t, content)

			_, err := Load("")
			if err == nil {
				t.Fatal("want an error for a UTF-16 .env")
			}
			for _, want := range []string{".env", "UTF-16", "UTF-8"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error should contain %q: %v", want, err)
				}
			}
		})
	}
}

// A value the environment cannot hold must not be dropped silently, nor quoted in the error.
func TestDotEnvUnusableValueIsAnError(t *testing.T) {
	const token = "dotenv-token-0123456789"
	unsetEnvForTest(t, "HA_MCP_AUTH_TOKEN")
	writeDotEnvForTest(t, "HA_MCP_AUTH_TOKEN="+token+"\x00\n")

	_, err := Load("")
	if err == nil {
		t.Fatal("want an error for a value with a NUL byte")
	}
	if !strings.Contains(err.Error(), ".env") {
		t.Errorf("error should name the file: %v", err)
	}
	if strings.Contains(err.Error(), token) {
		t.Errorf("error contains the token: %v", err)
	}
}
