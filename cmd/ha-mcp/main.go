// Package main provides the entry point for the ha-mcp server.
// coverage-exempt: CLI orchestration, server lifecycle, and OS signal handling require a real process environment
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // zone database for hosts without one, such as Windows

	"github.com/spf13/cobra"

	"github.com/zorak1103/ha-mcp/configs"
	"github.com/zorak1103/ha-mcp/internal/config"
	"github.com/zorak1103/ha-mcp/internal/handlers"
	"github.com/zorak1103/ha-mcp/internal/homeassistant"
	"github.com/zorak1103/ha-mcp/internal/logging"
	"github.com/zorak1103/ha-mcp/internal/mcp"
)

// Set at build time via goreleaser ldflags (-X main.version=...).
var (
	version = "dev"
	commit  = "unknown"
	date    = "unknown"
)

// App holds the CLI application state and dependencies.
type App struct {
	cfgFile  string
	haURL    string
	haToken  string
	port     int
	host     string
	readOnly bool
	rootCmd  *cobra.Command
}

// NewApp creates a new CLI application instance with all dependencies.
func NewApp() *App {
	app := &App{}
	app.rootCmd = app.buildRootCmd()
	app.setupFlags()
	app.addCommands()
	return app
}

// buildRootCmd creates the root cobra command.
func (a *App) buildRootCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "ha-mcp",
		Short: "MCP Server for Home Assistant",
		Long: `ha-mcp is a Model Context Protocol (MCP) server that provides
AI agents like Cline and opencode with access to Home Assistant.

It exposes Home Assistant entities, automations, scripts, scenes,
and helpers through the MCP protocol over HTTP.`,
		Version:       fmt.Sprintf("%s (commit: %s, built: %s)", version, commit, date),
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE:          a.run,
	}
}

// setupFlags configures CLI flags and binds them to viper.
func (a *App) setupFlags() {
	a.rootCmd.PersistentFlags().StringVar(&a.cfgFile, "config", "", "YAML config file, e.g. config.yaml (only read when this flag is set)")
	a.rootCmd.PersistentFlags().StringVar(&a.haURL, "ha-url", "", "Home Assistant URL")
	a.rootCmd.PersistentFlags().StringVar(&a.haToken, "ha-token", "", "Home Assistant long-lived access token")
	a.rootCmd.PersistentFlags().IntVar(&a.port, "port", 0, "MCP server port")
	a.rootCmd.PersistentFlags().StringVar(&a.host, "host", "", "Address to bind to, e.g. localhost (default: all interfaces)")
	a.rootCmd.PersistentFlags().BoolVar(&a.readOnly, "read-only", false, "Enable read-only mode (blocks all write operations)")
}

// applyFlagOverrides applies non-empty CLI flag values on top of the loaded
// config, preserving the documented priority: CLI flags > ENV > .env > YAML.
func (a *App) applyFlagOverrides(cfg *config.Config) {
	if a.haURL != "" {
		cfg.HomeAssistant.URL = a.haURL
	}
	if a.haToken != "" {
		cfg.HomeAssistant.Token = a.haToken
	}
	if a.port != 0 || a.portFlagSet() {
		cfg.Server.Port = a.port
	}
	if a.host != "" {
		cfg.Server.Host = a.host
	}
	if a.readOnly {
		cfg.Server.ReadOnly = true
	}
}

// portFlagSet reports whether --port was given, so that an explicit 0 reaches validation instead of
// being taken for an omitted flag.
func (a *App) portFlagSet() bool {
	return a.rootCmd != nil && a.rootCmd.PersistentFlags().Changed("port")
}

// loadConfig loads the effective configuration, including CLI flags, without validating it.
func (a *App) loadConfig() (*config.Config, error) {
	cfg, err := config.LoadUnvalidated(a.cfgFile)
	if err != nil {
		return nil, fmt.Errorf("loading configuration: %w", err)
	}
	a.applyFlagOverrides(cfg)
	return cfg, nil
}

// validateConfig runs every configuration check that decides whether the server starts. Startup and
// `ha-mcp config` share it, so add new checks here. Call it after the flag overrides are applied.
func validateConfig(cfg *config.Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	return mcp.ValidateFilterConfig(toolFilterConfig(cfg))
}

// toolFilterConfig converts the configured tool filter for the mcp package.
func toolFilterConfig(cfg *config.Config) mcp.ToolFilterConfig {
	return mcp.ToolFilterConfig{
		Whitelist: cfg.Server.ToolFilter.Whitelist,
		Blacklist: cfg.Server.ToolFilter.Blacklist,
	}
}

// addCommands adds subcommands to the root command.
func (a *App) addCommands() {
	a.rootCmd.AddCommand(a.buildConfigCmd())
	a.rootCmd.AddCommand(a.buildInitCmd())
}

// buildConfigCmd creates the config subcommand that displays the effective configuration.
func (a *App) buildConfigCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "config",
		Short: "Display the effective configuration",
		Long: `Display the effective configuration with sensitive data masked.

This command shows the configuration that would be used if the server were started,
including values from the config file, environment variables, and CLI flags.
Sensitive data like tokens are masked for security.`,
		Args: cobra.NoArgs,
		RunE: a.runConfig,
	}
}

// buildInitCmd creates the init subcommand that creates configuration files.
func (a *App) buildInitCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "Initialize configuration files",
		Long: `Create configuration files in the current directory.

This command creates:
  - config.yaml: YAML configuration file
  - .env: Environment variables file

If files already exist, they will not be overwritten unless --force is specified.`,
		Args: cobra.NoArgs,
		RunE: a.runInit,
	}
}

// runInit creates configuration files from embedded templates.
func (a *App) runInit(cmd *cobra.Command, _ []string) error {
	created := 0

	// Create config.yaml
	wasCreated, err := a.writeConfigFile(cmd, "config.yaml", configs.ConfigYAML)
	if err != nil {
		return err
	}
	if wasCreated {
		created++
	}

	// Create .env
	wasCreated, err = a.writeConfigFile(cmd, ".env", configs.EnvExample)
	if err != nil {
		return err
	}
	if wasCreated {
		created++
	}

	if created == 0 {
		cmd.Println("All configuration files already exist. Nothing to do.")
		return nil
	}

	cmd.Printf("Created %d configuration file(s) in current directory.\n", created)
	cmd.Println("\nNext steps:")
	cmd.Println("  1. Edit config.yaml or .env with your Home Assistant settings")
	cmd.Println("     .env overrides config.yaml: change HA_URL, HA_MCP_PORT, HA_MCP_HOST and HA_MCP_LOG_LEVEL")
	cmd.Println("     in .env, or remove them there to use the values from config.yaml")
	cmd.Println("  2. Run 'ha-mcp --config config.yaml config' to verify your configuration")
	cmd.Println("  3. Run 'ha-mcp --config config.yaml' to start the server")

	return nil
}

// writeConfigFile writes content to a file if it doesn't already exist.
// Returns true if the file was created, false if it was skipped.
func (a *App) writeConfigFile(cmd *cobra.Command, filename string, content []byte) (bool, error) {
	if _, err := os.Stat(filename); err == nil {
		cmd.Printf("Skipping %s (already exists)\n", filename)
		return false, nil
	}

	if err := os.WriteFile(filename, content, 0o600); err != nil {
		return false, fmt.Errorf("writing %s: %w", filename, err)
	}

	cmd.Printf("Created %s\n", filename)
	return true, nil
}

// runConfig loads and displays the effective configuration with masked sensitive data.
func (a *App) runConfig(cmd *cobra.Command, _ []string) error {
	cfg, err := a.loadConfig()
	if err != nil {
		return err
	}

	for _, file := range ignoredConfigFiles(a.cfgFile) {
		cmd.PrintErrf("Warning: %s is not loaded, its settings have no effect. Use --config %s to load it, or delete it if you don't need it.\n", file, file)
	}

	// Only a warning: an invalid configuration must still be displayed.
	if err := validateConfig(cfg); err != nil {
		cmd.PrintErrf("Warning: the server will not start with this configuration: %v\n", err)
	}

	// Get masked version for output
	masked := cfg.MaskedConfig()

	// Output in human-readable format
	cmd.Println("Effective Configuration")
	cmd.Println("=======================")
	cmd.Println()
	cmd.Println("Home Assistant:")
	cmd.Printf("  URL:        %s\n", masked.HomeAssistant.URL)
	cmd.Printf("  Token:      %s\n", masked.HomeAssistant.Token)
	cmd.Println()
	cmd.Println("  REST API:")
	cmd.Printf("    Rate Limit: %.1f req/s\n", masked.HomeAssistant.REST.RateLimit)
	cmd.Printf("    Rate Burst: %d\n", masked.HomeAssistant.REST.RateBurst)
	cmd.Printf("    Max Retries: %d\n", masked.HomeAssistant.REST.MaxRetries)
	cmd.Printf("    Retry Initial Delay: %d ms\n", masked.HomeAssistant.REST.RetryInitialDelayMs)
	cmd.Printf("    Retry Max Delay: %d ms\n", masked.HomeAssistant.REST.RetryMaxDelayMs)
	cmd.Println()
	cmd.Println("  WebSocket:")
	cmd.Printf("    Max Retries: %d\n", masked.HomeAssistant.WebSocket.MaxRetries)
	cmd.Printf("    Retry Initial Delay: %d ms\n", masked.HomeAssistant.WebSocket.RetryInitialDelayMs)
	cmd.Printf("    Retry Max Delay: %d ms\n", masked.HomeAssistant.WebSocket.RetryMaxDelayMs)
	cmd.Println()
	cmd.Println("Server:")
	cmd.Printf("  Host:       %s\n", displayHost(masked.Server.Host))
	cmd.Printf("  Port:       %d\n", masked.Server.Port)
	cmd.Printf("  Auth Token: %s\n", displayAuthToken(masked.Server.AuthToken))
	cmd.Println()
	cmd.Println("Logging:")
	cmd.Printf("  Level:      %s\n", masked.Logging.Level)

	return nil
}

// displayHost renders the bind address for humans; empty means all interfaces.
func displayHost(host string) string {
	if host == "" {
		return "(all interfaces)"
	}
	return host
}

// displayAuthToken renders the already masked endpoint token.
func displayAuthToken(masked string) string {
	if masked == "" {
		return "(not set)"
	}
	return masked
}

// Execute runs the CLI application.
func (a *App) Execute() error {
	return a.rootCmd.Execute()
}

func main() {
	app := NewApp()
	if err := app.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run executes the main server logic.
func (a *App) run(_ *cobra.Command, _ []string) error {
	cfg, err := a.loadConfig()
	if err != nil {
		return err
	}
	if err = validateConfig(cfg); err != nil {
		return fmt.Errorf("invalid configuration: %w\n\nfix your config and restart, or run 'ha-mcp config' to inspect the effective configuration", err)
	}

	logger := a.setupLogger(cfg)
	ctx, cancel := a.setupGracefulShutdown(logger)
	defer cancel()

	// Create client pool (always required for per-request auth)
	clientPool := newClientPool(cfg, logger)
	defer func() {
		logger.Info("Closing client pool...")
		if closeErr := clientPool.Close(); closeErr != nil {
			logger.Error("Error closing client pool", "error", closeErr)
		}
	}()

	// Create default client only if token is configured (optional, for backwards compatibility)
	var defaultClient homeassistant.Client
	if cfg.HomeAssistant.Token != "" {
		logger.Info("Creating default HA client from configured token...")
		defaultClient, err = a.initHomeAssistantClient(ctx, cfg, logger)
		if err != nil {
			logger.Warn("Could not create default HA client, per-request auth only", "error", err)
		} else {
			defer a.closeHomeAssistantClient(defaultClient, logger)
		}
	} else {
		logger.Info("No default token configured - clients must provide Authorization header")
	}

	mcpServer := a.initMCPServer(clientPool, defaultClient, cfg, logger)
	serverErr := a.startMCPServer(mcpServer, logger, cancel)

	<-ctx.Done()
	select {
	case err = <-serverErr:
		return err
	default: // stopped by a signal
	}
	logger.Info("Shutdown complete")

	return nil
}

// setupLogger configures and returns a logger based on the configuration.
func (a *App) setupLogger(cfg *config.Config) *logging.Logger {
	logLevel, err := logging.ParseLevel(cfg.Logging.Level)
	if err != nil {
		log.Printf("Warning: invalid log level %q, using INFO", cfg.Logging.Level)
		logLevel = logging.LevelInfo
	}

	logger := logging.New(logLevel)
	logging.SetDefault(logger)

	logger.Info("Starting ha-mcp server", "host", displayHost(cfg.Server.Host), "port", cfg.Server.Port)
	logger.Info("Home Assistant URL", "url", cfg.HomeAssistant.URL)
	logger.Info("Log level", "level", logging.LevelString(logLevel))

	authEnabled := cfg.Server.AuthToken != ""
	logger.Info("Endpoint authentication", "enabled", authEnabled)
	if !authEnabled && mcp.DefaultTokenExposed(cfg.Server.Host, cfg.HomeAssistant.Token) {
		logger.Warn("Anyone who can reach this port can control Home Assistant: a default token is configured and the server is not bound to loopback. " +
			"Set HA_MCP_AUTH_TOKEN, bind to localhost (HA_MCP_HOST; in Docker publish with -p 127.0.0.1:8080:8080), or remove the default token")
	}

	if logLevel <= logging.LevelTrace {
		logger.Warn("TRACE log level active: payload summaries only (method, keys, size); not intended for production use")
	}

	for _, file := range ignoredConfigFiles(a.cfgFile) {
		logger.Warn("Config file found but not loaded: its settings, including read_only and tool_filter, have no effect. Start with --config to load it, or delete it if you don't need it", "file", file)
	}

	return logger
}

// setupGracefulShutdown configures signal handling for graceful shutdown.
func (a *App) setupGracefulShutdown(logger *logging.Logger) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background()) //nolint:gosec // G118: cancel is called in goroutine on signal and returned to caller

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		sig := <-sigChan
		logger.Info("Received signal, shutting down...", "signal", sig)
		cancel()
	}()

	return ctx, cancel
}

// initHomeAssistantClient creates and connects the Home Assistant WebSocket client.
func (a *App) initHomeAssistantClient(
	ctx context.Context,
	cfg *config.Config,
	logger *logging.Logger,
) (homeassistant.Client, error) {
	logger.Info("Connecting to Home Assistant WebSocket API...")

	haClient, err := homeassistant.NewClientWithOptions(
		ctx, cfg.HomeAssistant.URL, cfg.HomeAssistant.Token,
		buildClientOptions(cfg, logger),
	)
	if err != nil {
		return nil, fmt.Errorf("connecting to Home Assistant: %w", err)
	}

	logger.Info("Connected to Home Assistant WebSocket API")

	return haClient, nil
}

// closeHomeAssistantClient gracefully closes the Home Assistant WebSocket connection.
func (a *App) closeHomeAssistantClient(client homeassistant.Client, logger *logging.Logger) {
	logger.Info("Closing Home Assistant WebSocket connection...")

	if err := homeassistant.CloseClient(client); err != nil {
		logger.Error("Error closing Home Assistant client", "error", err)
	}
}

// initMCPServer creates and configures the MCP server with all registered tools.
// cfg must have passed validateConfig, which rejects unknown tool filter entries.
func (a *App) initMCPServer(
	clientPool *homeassistant.ClientPool,
	defaultClient homeassistant.Client,
	cfg *config.Config,
	logger *logging.Logger,
) *mcp.Server {
	registry := mcp.NewRegistry()
	handlers.RegisterAllTools(registry)
	handlers.RegisterAllResources(registry)

	logger.Info("Registered MCP tools", "count", registry.ToolCount())
	logger.Info("Registered MCP resources", "count", registry.ResourceCount())
	registry.LogRegisteredTools(logger)

	filter := mcp.NewToolFilterEngine(toolFilterConfig(cfg), cfg.Server.ReadOnly)

	if filter.IsEnabled() {
		removed := filter.ApplyToRegistry(registry)
		logger.Info("Tool filter applied",
			"removed", removed,
			"remaining", registry.ToolCount(),
			"read_only", cfg.Server.ReadOnly)
	}

	server := mcp.NewServer(clientPool, defaultClient, registry, cfg.Server.Port, logger)
	server.SetBuildInfo(mcp.BuildInfo{Version: version, Commit: commit, Date: date})
	server.SetHost(cfg.Server.Host)
	server.SetAllowedOrigins(cfg.Server.AllowedOrigins)
	server.SetAuthToken(cfg.Server.AuthToken)
	server.SetToolFilter(filter)
	server.SetWaitConfig(mcp.WaitConfig{
		Timeout:      time.Duration(cfg.HomeAssistant.Wait.WaitTimeoutMs) * time.Millisecond,
		PollInterval: time.Duration(cfg.HomeAssistant.Wait.WaitPollIntervalMs) * time.Millisecond,
	})
	server.SetMaxJSONResponseBytes(cfg.Server.MaxJSONResponseBytes)

	return server
}

// startMCPServer starts the MCP server in a goroutine. If the server fails, its error is on the
// returned channel before cancel is called.
func (a *App) startMCPServer(server *mcp.Server, logger *logging.Logger, cancel context.CancelFunc) <-chan error {
	serverErr := make(chan error, 1)
	go func() {
		if err := server.Start(); err != nil {
			logger.Error("MCP server error", "error", err)
			serverErr <- err
			cancel()
		}
	}()
	return serverErr
}
