package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/spf13/viper"
)

// envSetting is one setting with its documented variable and two distinct valid values.
type envSetting struct {
	key        string
	env        string
	documented string
	generic    string
}

// genericName returns the variable name viper's AutomaticEnv would derive from the key.
func (s envSetting) genericName() string {
	return strings.ToUpper(strings.ReplaceAll(s.key, ".", "_"))
}

func envSettings() []envSetting {
	return []envSetting{
		{"homeassistant.url", "HA_URL", "http://documented:8123", "http://generic:8123"},
		{"homeassistant.token", "HA_TOKEN", "documented-token", "generic-token"},
		{"homeassistant.rest.rate_limit", "HA_REST_RATE_LIMIT", "11", "12"},
		{"homeassistant.rest.rate_burst", "HA_REST_RATE_BURST", "11", "12"},
		{"homeassistant.rest.max_retries", "HA_REST_MAX_RETRIES", "4", "2"},
		{"homeassistant.rest.retry_initial_delay_ms", "HA_REST_RETRY_INITIAL_DELAY_MS", "110", "120"},
		{"homeassistant.rest.retry_max_delay_ms", "HA_REST_RETRY_MAX_DELAY_MS", "5100", "5200"},
		{"homeassistant.websocket.max_retries", "HA_WS_MAX_RETRIES", "4", "2"},
		{"homeassistant.websocket.retry_initial_delay_ms", "HA_WS_RETRY_INITIAL_DELAY_MS", "110", "120"},
		{"homeassistant.websocket.retry_max_delay_ms", "HA_WS_RETRY_MAX_DELAY_MS", "5100", "5200"},
		{"homeassistant.cache.enabled", "HA_CACHE_ENABLED", "true", "false"},
		{"homeassistant.cache.services_ttl_min", "HA_CACHE_SERVICES_TTL_MIN", "11", "12"},
		{"homeassistant.cache.config_ttl_min", "HA_CACHE_CONFIG_TTL_MIN", "11", "12"},
		{"homeassistant.cache.entity_reg_ttl_min", "HA_CACHE_ENTITY_REG_TTL_MIN", "11", "12"},
		{"homeassistant.cache.device_reg_ttl_min", "HA_CACHE_DEVICE_REG_TTL_MIN", "11", "12"},
		{"homeassistant.cache.area_reg_ttl_min", "HA_CACHE_AREA_REG_TTL_MIN", "11", "12"},
		{"homeassistant.wait.wait_timeout_ms", "HA_WAIT_TIMEOUT_MS", "5100", "5200"},
		{"homeassistant.wait.wait_poll_interval_ms", "HA_WAIT_POLL_INTERVAL_MS", "110", "120"},
		{"server.port", "HA_MCP_PORT", "8081", "9999"},
		{"server.host", "HA_MCP_HOST", "127.0.0.1", "0.0.0.0"},
		{"server.allowed_origins", "HA_MCP_ALLOWED_ORIGINS", "https://documented.example", "https://generic.example"},
		{"server.auth_token", "HA_MCP_AUTH_TOKEN", "documented-token-0123456789", "generic-token-0123456789"},
		{"server.read_only", "HA_MCP_READ_ONLY", "true", "false"},
		{"server.max_json_response_bytes", "HA_MCP_MAX_JSON_RESPONSE_BYTES", "20481", "20482"},
		{"server.tool_filter.whitelist", "HA_MCP_TOOL_FILTER_WHITELIST", "get_state", "nothing"},
		{"server.tool_filter.blacklist", "HA_MCP_TOOL_FILTER_BLACKLIST", "call_service", "nothing"},
		{"logging.level", "HA_MCP_LOG_LEVEL", "WARN", "DEBUG"},
	}
}

// envLoaders returns the viper instance behind each config loader.
func envLoaders() map[string]func() (*viper.Viper, error) {
	return map[string]func() (*viper.Viper, error){
		"Load": func() (*viper.Viper, error) { return setupViper("") },
		"LoadWithViper": func() (*viper.Viper, error) {
			v := viper.New()
			_, err := LoadWithViper(v, "")
			return v, err
		},
	}
}

// Only the documented variables may have an effect: a generic SERVER_READ_ONLY in the environment
// must not switch off read-only mode or change any other setting.
func TestEnvNames_OnlyDocumentedVariablesApply(t *testing.T) {
	settings := envSettings()
	keys := make([]string, 0, len(settings))
	t.Chdir(t.TempDir()) // no .env file
	resetLoadEnvOnce()
	for _, s := range settings {
		keys = append(keys, s.key)
		t.Setenv(s.env, "") // viper treats an empty variable as unset
		t.Setenv(s.genericName(), "")
	}
	slices.Sort(keys)

	for loaderName, load := range envLoaders() {
		mustLoad := func(t *testing.T) *viper.Viper {
			t.Helper()
			v, err := load()
			if err != nil {
				t.Fatalf("loading config: %v", err)
			}
			return v
		}

		defaults := mustLoad(t)
		// A new key with a default or binding has to be added to envSettings, or this test would not cover it.
		if diff := cmp.Diff(slices.Sorted(slices.Values(defaults.AllKeys())), keys); diff != "" {
			t.Fatalf("envSettings does not match the config keys (-config +test):\n%s", diff)
		}

		for _, s := range settings {
			t.Run(loaderName+"/"+s.key, func(t *testing.T) {
				want := defaults.Get(s.key) // read first: viper looks up the environment on every Get
				t.Setenv(s.genericName(), s.generic)
				if diff := cmp.Diff(want, mustLoad(t).Get(s.key)); diff != "" {
					t.Errorf("%s has an effect (-default +got):\n%s", s.genericName(), diff)
				}

				t.Setenv(s.env, s.documented)
				if got := mustLoad(t).Get(s.key); got != s.documented {
					t.Errorf("with %s and %s set: got %v, want %q", s.env, s.genericName(), got, s.documented)
				}
			})
		}
	}
}
