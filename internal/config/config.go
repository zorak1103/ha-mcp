// Package config provides configuration loading for the ha-mcp server.
// Configuration is loaded in order: YAML file → .env file → ENV vars → CLI flags.
package config

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/joho/godotenv"
	"github.com/spf13/viper"
)

var (
	loadEnvOnce sync.Once
	errDotEnv   error // result of the one-time .env load, reported by every loader
)

// Byte order marks a text editor or shell can write at the start of a file.
const (
	bomUTF8    = "\xef\xbb\xbf"
	bomUTF16LE = "\xff\xfe"
	bomUTF16BE = "\xfe\xff"
)

// loadDotEnv loads .env file if it exists (does not override existing env vars).
// The file is read once; a broken file is an error, because ignoring it would drop settings such
// as the endpoint token and the bind address and start an open server.
func loadDotEnv() error {
	loadEnvOnce.Do(func() {
		errDotEnv = nil
		dotEnvSearchPaths := []string{".env", "configs/.env"}
		for _, f := range dotEnvSearchPaths {
			if info, err := os.Stat(f); err == nil && !info.IsDir() {
				errDotEnv = readDotEnv(f)
				return
			}
		}
	})
	return errDotEnv
}

// readDotEnv loads one .env file without overriding existing environment variables.
// Errors never quote file content, which can contain a token.
func readDotEnv(path string) error {
	content, err := os.ReadFile(path) //nolint:gosec // path comes from the fixed search list in loadDotEnv
	if err != nil {
		return fmt.Errorf("reading %s: %w", path, err)
	}
	if bytes.HasPrefix(content, []byte(bomUTF16LE)) || bytes.HasPrefix(content, []byte(bomUTF16BE)) {
		return fmt.Errorf("parsing %s: file is encoded as UTF-16, save it as UTF-8", path)
	}

	// godotenv does not skip a byte order mark, which Windows PowerShell 5.1 writes for UTF-8.
	vars, err := godotenv.UnmarshalBytes(bytes.TrimPrefix(content, []byte(bomUTF8)))
	if err != nil {
		// Not wrapped: godotenv quotes the offending line.
		return fmt.Errorf("parsing %s: syntax error, expected KEY=value lines, comments starting with # and closed quotes", path)
	}
	for key, value := range vars {
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("applying %s: a variable has an invalid name or value: %w", path, err)
		}
	}
	return nil
}

// mustBindEnv binds an environment variable to a config key, panicking on error.
// This is safe because viper.BindEnv only fails if the key is empty, which is a programming error.
func mustBindEnv(v *viper.Viper, key string, envVars ...string) {
	if err := v.BindEnv(append([]string{key}, envVars...)...); err != nil {
		panic(fmt.Sprintf("failed to bind env var for key %s: %v", key, err))
	}
}

// envKeyReplacer maps config keys to the variable names AutomaticEnv looks up. AutomaticEnv wins
// over BindEnv, so without the explicit pairs a generic SERVER_HOST in the environment would
// override HA_MCP_HOST and the config file, and expose a server configured for loopback.
func envKeyReplacer() *strings.Replacer {
	return strings.NewReplacer(
		"SERVER.HOST", "HA_MCP_HOST",
		"SERVER.ALLOWED_ORIGINS", "HA_MCP_ALLOWED_ORIGINS",
		"SERVER.AUTH_TOKEN", "HA_MCP_AUTH_TOKEN",
		".", "_",
	)
}

// Config holds all configuration for the ha-mcp server.
type Config struct {
	HomeAssistant HomeAssistantConfig `mapstructure:"homeassistant"`
	Server        ServerConfig        `mapstructure:"server"`
	Logging       LoggingConfig       `mapstructure:"logging"`
}

// LoggingConfig holds logging settings.
type LoggingConfig struct {
	Level string `mapstructure:"level"`
}

// HomeAssistantConfig holds Home Assistant connection settings.
type HomeAssistantConfig struct {
	URL       string          `mapstructure:"url"`
	Token     string          `mapstructure:"token"`
	REST      RESTConfig      `mapstructure:"rest"`
	WebSocket WebSocketConfig `mapstructure:"websocket"`
	Cache     CacheConfig     `mapstructure:"cache"`
	Wait      WaitConfig      `mapstructure:"wait"`
}

// WaitConfig holds settings for post-mutation entity state polling.
type WaitConfig struct {
	// WaitTimeoutMs is the maximum time to wait for entity state changes in milliseconds (default: 5000)
	WaitTimeoutMs int `mapstructure:"wait_timeout_ms"`
	// WaitPollIntervalMs is the polling interval for state change checks in milliseconds (default: 100)
	WaitPollIntervalMs int `mapstructure:"wait_poll_interval_ms"`
}

// CacheConfig holds settings for caching static Home Assistant data.
type CacheConfig struct {
	// Enabled enables caching for static data (default: false)
	Enabled bool `mapstructure:"enabled"`
	// ServicesTTLMin is the TTL for services cache in minutes (default: 60)
	ServicesTTLMin int `mapstructure:"services_ttl_min"`
	// ConfigTTLMin is the TTL for system config cache in minutes (default: 30)
	ConfigTTLMin int `mapstructure:"config_ttl_min"`
	// EntityRegTTLMin is the TTL for entity registry cache in minutes (default: 10)
	EntityRegTTLMin int `mapstructure:"entity_reg_ttl_min"`
	// DeviceRegTTLMin is the TTL for device registry cache in minutes (default: 10)
	DeviceRegTTLMin int `mapstructure:"device_reg_ttl_min"`
	// AreaRegTTLMin is the TTL for area registry cache in minutes (default: 30)
	AreaRegTTLMin int `mapstructure:"area_reg_ttl_min"`
}

// RESTConfig holds REST API client settings.
type RESTConfig struct {
	// RateLimit is the number of requests per second (0 = unlimited, default: 10)
	RateLimit float64 `mapstructure:"rate_limit"`
	// RateBurst is the maximum burst size for rate limiting (default: 5)
	RateBurst int `mapstructure:"rate_burst"`
	// MaxRetries is the maximum number of retry attempts (default: 3)
	MaxRetries int `mapstructure:"max_retries"`
	// RetryInitialDelayMs is the initial delay between retries in milliseconds (default: 100)
	RetryInitialDelayMs int `mapstructure:"retry_initial_delay_ms"`
	// RetryMaxDelayMs is the maximum delay between retries in milliseconds (default: 5000)
	RetryMaxDelayMs int `mapstructure:"retry_max_delay_ms"`
}

// WebSocketConfig holds WebSocket client settings.
type WebSocketConfig struct {
	// MaxRetries is the maximum number of retry attempts (default: 3)
	MaxRetries int `mapstructure:"max_retries"`
	// RetryInitialDelayMs is the initial delay between retries in milliseconds (default: 100)
	RetryInitialDelayMs int `mapstructure:"retry_initial_delay_ms"`
	// RetryMaxDelayMs is the maximum delay between retries in milliseconds (default: 5000)
	RetryMaxDelayMs int `mapstructure:"retry_max_delay_ms"`
}

// ToolFilterConfig holds tool filtering settings for access control.
type ToolFilterConfig struct {
	Whitelist []string `mapstructure:"whitelist"`
	Blacklist []string `mapstructure:"blacklist"`
}

// ServerConfig holds MCP server settings.
type ServerConfig struct {
	Port int `mapstructure:"port"`
	// Host is the address the MCP endpoint binds to (default: "" = all interfaces).
	Host string `mapstructure:"host"`
	// AllowedOrigins lists the browser origins accepted besides loopback ones, e.g. "https://app.example.com".
	AllowedOrigins []string `mapstructure:"allowed_origins"`
	// AuthToken is the shared secret clients must send in the X-HA-MCP-Token header (default: "" = off).
	AuthToken string `mapstructure:"auth_token"`

	ReadOnly   bool             `mapstructure:"read_only"`
	ToolFilter ToolFilterConfig `mapstructure:"tool_filter"`
	// MaxJSONResponseBytes is the format=json response size in bytes above which unpaginated
	// reads fall back to natural format (default: 20480, 0 disables the fallback).
	MaxJSONResponseBytes int `mapstructure:"max_json_response_bytes"`
}

// setupViper creates and configures a new viper instance with defaults and environment bindings.
// This is the common setup used by all config loading functions.
//
//nolint:funlen // Configuration setup requires many defaults and bindings.
func setupViper(configFile string) (*viper.Viper, error) {
	if err := loadDotEnv(); err != nil {
		return nil, err
	}

	v := viper.New()

	// Set defaults
	v.SetDefault("homeassistant.url", "http://homeassistant.local:8123")
	v.SetDefault("homeassistant.token", "")
	v.SetDefault("homeassistant.rest.rate_limit", 10.0)
	v.SetDefault("homeassistant.rest.rate_burst", 5)
	v.SetDefault("homeassistant.rest.max_retries", 3)
	v.SetDefault("homeassistant.rest.retry_initial_delay_ms", 100)
	v.SetDefault("homeassistant.rest.retry_max_delay_ms", 5000)
	v.SetDefault("homeassistant.websocket.max_retries", 3)
	v.SetDefault("homeassistant.websocket.retry_initial_delay_ms", 100)
	v.SetDefault("homeassistant.websocket.retry_max_delay_ms", 5000)
	v.SetDefault("homeassistant.cache.enabled", false)
	v.SetDefault("homeassistant.cache.services_ttl_min", 60)
	v.SetDefault("homeassistant.cache.config_ttl_min", 30)
	v.SetDefault("homeassistant.cache.entity_reg_ttl_min", 10)
	v.SetDefault("homeassistant.cache.device_reg_ttl_min", 10)
	v.SetDefault("homeassistant.cache.area_reg_ttl_min", 30)
	v.SetDefault("homeassistant.wait.wait_timeout_ms", 5000)
	v.SetDefault("homeassistant.wait.wait_poll_interval_ms", 100)
	v.SetDefault("server.port", 8080)
	v.SetDefault("server.host", "")
	v.SetDefault("server.allowed_origins", []string{})
	v.SetDefault("server.auth_token", "")
	v.SetDefault("server.read_only", false)
	v.SetDefault("server.max_json_response_bytes", 20480)
	v.SetDefault("server.tool_filter.whitelist", []string{})
	v.SetDefault("server.tool_filter.blacklist", []string{})
	v.SetDefault("logging.level", "INFO")

	// Load from config file if specified
	if configFile != "" {
		v.SetConfigFile(configFile)
		if err := v.ReadInConfig(); err != nil {
			return nil, fmt.Errorf("reading config file: %w", err)
		}
	}

	// Enable environment variable overrides
	v.SetEnvPrefix("")
	v.SetEnvKeyReplacer(envKeyReplacer())
	v.AutomaticEnv()

	// Bind specific env vars to config keys
	mustBindEnv(v, "homeassistant.url", "HA_URL")
	mustBindEnv(v, "homeassistant.token", "HA_TOKEN")
	mustBindEnv(v, "homeassistant.rest.rate_limit", "HA_REST_RATE_LIMIT")
	mustBindEnv(v, "homeassistant.rest.rate_burst", "HA_REST_RATE_BURST")
	mustBindEnv(v, "homeassistant.rest.max_retries", "HA_REST_MAX_RETRIES")
	mustBindEnv(v, "homeassistant.rest.retry_initial_delay_ms", "HA_REST_RETRY_INITIAL_DELAY_MS")
	mustBindEnv(v, "homeassistant.rest.retry_max_delay_ms", "HA_REST_RETRY_MAX_DELAY_MS")
	mustBindEnv(v, "homeassistant.websocket.max_retries", "HA_WS_MAX_RETRIES")
	mustBindEnv(v, "homeassistant.websocket.retry_initial_delay_ms", "HA_WS_RETRY_INITIAL_DELAY_MS")
	mustBindEnv(v, "homeassistant.websocket.retry_max_delay_ms", "HA_WS_RETRY_MAX_DELAY_MS")
	mustBindEnv(v, "homeassistant.cache.enabled", "HA_CACHE_ENABLED")
	mustBindEnv(v, "homeassistant.cache.services_ttl_min", "HA_CACHE_SERVICES_TTL_MIN")
	mustBindEnv(v, "homeassistant.cache.config_ttl_min", "HA_CACHE_CONFIG_TTL_MIN")
	mustBindEnv(v, "homeassistant.cache.entity_reg_ttl_min", "HA_CACHE_ENTITY_REG_TTL_MIN")
	mustBindEnv(v, "homeassistant.cache.device_reg_ttl_min", "HA_CACHE_DEVICE_REG_TTL_MIN")
	mustBindEnv(v, "homeassistant.cache.area_reg_ttl_min", "HA_CACHE_AREA_REG_TTL_MIN")
	mustBindEnv(v, "homeassistant.wait.wait_timeout_ms", "HA_WAIT_TIMEOUT_MS")
	mustBindEnv(v, "homeassistant.wait.wait_poll_interval_ms", "HA_WAIT_POLL_INTERVAL_MS")
	mustBindEnv(v, "server.port", "HA_MCP_PORT")
	mustBindEnv(v, "server.host", "HA_MCP_HOST")
	mustBindEnv(v, "server.allowed_origins", "HA_MCP_ALLOWED_ORIGINS")
	mustBindEnv(v, "server.auth_token", "HA_MCP_AUTH_TOKEN")
	mustBindEnv(v, "server.read_only", "HA_MCP_READ_ONLY")
	mustBindEnv(v, "server.max_json_response_bytes", "HA_MCP_MAX_JSON_RESPONSE_BYTES")
	mustBindEnv(v, "server.tool_filter.whitelist", "HA_MCP_TOOL_FILTER_WHITELIST")
	mustBindEnv(v, "server.tool_filter.blacklist", "HA_MCP_TOOL_FILTER_BLACKLIST")
	mustBindEnv(v, "logging.level", "HA_MCP_LOG_LEVEL")

	return v, nil
}

// Load loads configuration from YAML file, environment variables, and CLI flags.
// Priority: CLI flags > ENV vars > .env file > YAML file > defaults.
// The configFile parameter is the path to the YAML config file (can be empty).
func Load(configFile string) (*Config, error) {
	v, err := setupViper(configFile)
	if err != nil {
		return nil, err
	}

	// Unmarshal into struct
	cfg := &Config{}
	if err := v.Unmarshal(cfg); err != nil {
		return nil, fmt.Errorf("unmarshaling config: %w", err)
	}

	// Validate required fields
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

// BindFlags binds cobra flags to viper configuration.
// Call this after parsing flags but before Load().
func BindFlags(v *viper.Viper, haURL, haToken string, port int) {
	if haURL != "" {
		v.Set("homeassistant.url", haURL)
	}
	if haToken != "" {
		v.Set("homeassistant.token", haToken)
	}
	if port != 0 {
		v.Set("server.port", port)
	}
}

// LoadWithViper loads configuration using a pre-configured viper instance.
// This allows CLI flags to be bound before loading.
//
//nolint:funlen // Configuration loading requires many defaults and bindings.
func LoadWithViper(v *viper.Viper, configFile string) (*Config, error) {
	if err := loadDotEnv(); err != nil {
		return nil, err
	}

	// Set defaults
	v.SetDefault("homeassistant.url", "http://homeassistant.local:8123")
	v.SetDefault("homeassistant.token", "")
	v.SetDefault("homeassistant.rest.rate_limit", 10.0)
	v.SetDefault("homeassistant.rest.rate_burst", 5)
	v.SetDefault("homeassistant.rest.max_retries", 3)
	v.SetDefault("homeassistant.rest.retry_initial_delay_ms", 100)
	v.SetDefault("homeassistant.rest.retry_max_delay_ms", 5000)
	v.SetDefault("homeassistant.websocket.max_retries", 3)
	v.SetDefault("homeassistant.websocket.retry_initial_delay_ms", 100)
	v.SetDefault("homeassistant.websocket.retry_max_delay_ms", 5000)
	v.SetDefault("homeassistant.cache.enabled", false)
	v.SetDefault("homeassistant.cache.services_ttl_min", 60)
	v.SetDefault("homeassistant.cache.config_ttl_min", 30)
	v.SetDefault("homeassistant.cache.entity_reg_ttl_min", 10)
	v.SetDefault("homeassistant.cache.device_reg_ttl_min", 10)
	v.SetDefault("homeassistant.cache.area_reg_ttl_min", 30)
	v.SetDefault("homeassistant.wait.wait_timeout_ms", 5000)
	v.SetDefault("homeassistant.wait.wait_poll_interval_ms", 100)
	v.SetDefault("server.port", 8080)
	v.SetDefault("server.host", "")
	v.SetDefault("server.allowed_origins", []string{})
	v.SetDefault("server.auth_token", "")
	v.SetDefault("server.read_only", false)
	v.SetDefault("server.max_json_response_bytes", 20480)
	v.SetDefault("server.tool_filter.whitelist", []string{})
	v.SetDefault("server.tool_filter.blacklist", []string{})
	v.SetDefault("logging.level", "INFO")

	// Load from config file if specified
	if configFile != "" {
		v.SetConfigFile(configFile)
		if err := v.ReadInConfig(); err != nil {
			return nil, fmt.Errorf("reading config file: %w", err)
		}
	}

	// Enable environment variable overrides
	v.SetEnvPrefix("")
	v.SetEnvKeyReplacer(envKeyReplacer())
	v.AutomaticEnv()

	// Bind specific env vars to config keys
	mustBindEnv(v, "homeassistant.url", "HA_URL")
	mustBindEnv(v, "homeassistant.token", "HA_TOKEN")
	mustBindEnv(v, "homeassistant.rest.rate_limit", "HA_REST_RATE_LIMIT")
	mustBindEnv(v, "homeassistant.rest.rate_burst", "HA_REST_RATE_BURST")
	mustBindEnv(v, "homeassistant.rest.max_retries", "HA_REST_MAX_RETRIES")
	mustBindEnv(v, "homeassistant.rest.retry_initial_delay_ms", "HA_REST_RETRY_INITIAL_DELAY_MS")
	mustBindEnv(v, "homeassistant.rest.retry_max_delay_ms", "HA_REST_RETRY_MAX_DELAY_MS")
	mustBindEnv(v, "homeassistant.websocket.max_retries", "HA_WS_MAX_RETRIES")
	mustBindEnv(v, "homeassistant.websocket.retry_initial_delay_ms", "HA_WS_RETRY_INITIAL_DELAY_MS")
	mustBindEnv(v, "homeassistant.websocket.retry_max_delay_ms", "HA_WS_RETRY_MAX_DELAY_MS")
	mustBindEnv(v, "homeassistant.cache.enabled", "HA_CACHE_ENABLED")
	mustBindEnv(v, "homeassistant.cache.services_ttl_min", "HA_CACHE_SERVICES_TTL_MIN")
	mustBindEnv(v, "homeassistant.cache.config_ttl_min", "HA_CACHE_CONFIG_TTL_MIN")
	mustBindEnv(v, "homeassistant.cache.entity_reg_ttl_min", "HA_CACHE_ENTITY_REG_TTL_MIN")
	mustBindEnv(v, "homeassistant.cache.device_reg_ttl_min", "HA_CACHE_DEVICE_REG_TTL_MIN")
	mustBindEnv(v, "homeassistant.cache.area_reg_ttl_min", "HA_CACHE_AREA_REG_TTL_MIN")
	mustBindEnv(v, "homeassistant.wait.wait_timeout_ms", "HA_WAIT_TIMEOUT_MS")
	mustBindEnv(v, "homeassistant.wait.wait_poll_interval_ms", "HA_WAIT_POLL_INTERVAL_MS")
	mustBindEnv(v, "server.port", "HA_MCP_PORT")
	mustBindEnv(v, "server.host", "HA_MCP_HOST")
	mustBindEnv(v, "server.allowed_origins", "HA_MCP_ALLOWED_ORIGINS")
	mustBindEnv(v, "server.auth_token", "HA_MCP_AUTH_TOKEN")
	mustBindEnv(v, "server.read_only", "HA_MCP_READ_ONLY")
	mustBindEnv(v, "server.max_json_response_bytes", "HA_MCP_MAX_JSON_RESPONSE_BYTES")
	mustBindEnv(v, "server.tool_filter.whitelist", "HA_MCP_TOOL_FILTER_WHITELIST")
	mustBindEnv(v, "server.tool_filter.blacklist", "HA_MCP_TOOL_FILTER_BLACKLIST")
	mustBindEnv(v, "logging.level", "HA_MCP_LOG_LEVEL")

	// Unmarshal into struct
	cfg := &Config{}
	if err := v.Unmarshal(cfg); err != nil {
		return nil, fmt.Errorf("unmarshaling config: %w", err)
	}

	// Validate required fields
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

// LoadForDisplay loads configuration without validation, for display purposes.
// This allows showing the effective configuration even if required fields are missing.
func LoadForDisplay(configFile string) (*Config, error) {
	v, err := setupViper(configFile)
	if err != nil {
		return nil, err
	}

	// Unmarshal into struct
	cfg := &Config{}
	if err := v.Unmarshal(cfg); err != nil {
		return nil, fmt.Errorf("unmarshaling config: %w", err)
	}

	// Skip validation for display purposes
	return cfg, nil
}

// MaskedConfig returns a copy of the config with sensitive data masked.
func (c *Config) MaskedConfig() Config {
	masked := *c
	if masked.HomeAssistant.Token != "" {
		masked.HomeAssistant.Token = maskToken(masked.HomeAssistant.Token)
	}
	if masked.Server.AuthToken != "" {
		// Fully hidden: maskToken would show half of a token of the minimum length.
		masked.Server.AuthToken = "****"
	}
	return masked
}

// maskToken masks a token, showing only the first 4 and last 4 characters.
func maskToken(token string) string {
	if len(token) <= 8 {
		return "****"
	}
	return token[:4] + "****" + token[len(token)-4:]
}

// minAuthTokenLength keeps the endpoint token out of reach of guessing.
const minAuthTokenLength = 16

// validateAuthToken rejects endpoint tokens that are too weak or that clients cannot send in an
// HTTP header. The error never contains the token.
func validateAuthToken(token string) error {
	if token == "" {
		return nil
	}
	if len(token) < minAuthTokenLength {
		return fmt.Errorf("server.auth_token must have at least %d characters", minAuthTokenLength)
	}
	for _, r := range token {
		if r <= ' ' || r > '~' {
			return fmt.Errorf("server.auth_token must contain only printable ASCII characters without spaces")
		}
	}
	return nil
}

// Validate checks that all required configuration is present and usable. Load calls it;
// LoadForDisplay does not.
func (c *Config) Validate() error {
	if c.HomeAssistant.URL == "" {
		return fmt.Errorf("homeassistant.url is required")
	}
	// Token is optional - can come from request header via Authorization: Bearer <token>
	// When not configured, clients must provide token in each request
	if c.Server.Port <= 0 || c.Server.Port > 65535 {
		return fmt.Errorf("server.port must be between 1 and 65535")
	}
	if err := validateAuthToken(c.Server.AuthToken); err != nil {
		return err
	}
	if c.Server.MaxJSONResponseBytes < 0 {
		return fmt.Errorf("server.max_json_response_bytes must be >= 0 (0 disables the JSON size fallback)")
	}
	// Whitelist and blacklist cannot both be non-empty
	if len(c.Server.ToolFilter.Whitelist) > 0 && len(c.Server.ToolFilter.Blacklist) > 0 {
		return fmt.Errorf("server.tool_filter: cannot specify both whitelist and blacklist")
	}
	return nil
}
