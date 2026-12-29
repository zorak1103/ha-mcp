> [README](../README.md) | [Configuration](configuration.md) | [Tools](tools.md) | [Access Control](access-control.md) | [Architecture](architecture.md) | [Troubleshooting](troubleshooting.md) | [Feature Comparison](feature-comparison.md) | [Integration Tests](integration-tests.md)

# Architecture & Project Structure

## Hybrid Communication

ha-mcp uses a hybrid approach combining WebSocket and REST APIs:

- **WebSocket (primary)**: Used for most operations including state queries, service calls, helper management (via `manage_helper`/`helper_action`), and registry access
- **REST API**: Used for automation/script/scene CRUD operations, template rendering, logbook, and config validation

```
┌─────────────┐     HTTP/JSON-RPC      ┌─────────────┐
│  AI Client  │ ◄──────────────────────► │   ha-mcp    │
│  (Claude,   │                         │  MCP Server │
│   Cline)    │                         │             │
└─────────────┘                         └──────┬──────┘
                                               │
                           ┌───────────────────┴───────────────────┐
                           │                                       │
                           │ WebSocket (primary)                   │ REST API
                           │ ws://host/api/websocket               │ http://host/api/...
                           │ - State queries, service calls        │ - Automation CRUD
                           │ - Helper CRUD (manage_helper)         │ - Script CRUD
                           │ - Registry access                     │ - Scene CRUD
                           │                                       │
                           └───────────────┬───────────────────────┘
                                           │
                                    ┌──────▼──────┐
                                    │    Home     │
                                    │  Assistant  │
                                    └─────────────┘
```

## Message Flow

1. AI client sends JSON-RPC request to ha-mcp
2. ha-mcp routes to WebSocket (most operations) or REST API (automation/script/scene CRUD)
3. Home Assistant processes and responds
4. ha-mcp returns result to AI client

## API Limitations

Some Home Assistant operations have limitations:

- **Scripts**: REST API works; Home Assistant reloads the script after every write on its own, so the handlers poll `script/config` (update/patch) or the entity state (create) instead of calling `script.reload`
- **Automations/Scenes**: REST API stores config, but entity may not appear until Home Assistant restart or reload
- **Config Entry helpers**: Template, threshold, derivative, integration, and group helpers use HTTP-based Config Entry Flow (automatically handled by ha-mcp)
- **Entity/Device Registry CREATE operations**: `manage_entity` and `manage_device` support UPDATE and DELETE but not CREATE. This is by design—entities and devices are created by integrations (Zigbee, Z-Wave, MQTT, etc.), not manually. Creating registry entries without a backing integration produces orphaned entries that cause errors. UPDATE operations (renaming, area assignment, icons, device class, enable/disable) are safe as they modify metadata only. DELETE operations are essential for cleaning up stale/orphaned entries via `query_entities` health mode and `query_devices` health mode.

## Project Structure

```
ha-mcp/
├── cmd/
│   └── ha-mcp/
│       ├── client_config.go     # Builds WS/REST client configs (incl. retry) from config
│       └── main.go              # Application entry point
├── internal/
│   ├── config/
│   │   └── config.go            # Configuration handling
│   ├── homeassistant/
│   │   ├── client.go            # Client interface (~70 methods)
│   │   ├── cached_client.go     # TTL-based caching decorator
│   │   ├── client_pool.go       # Per-token client pool with LRU eviction (max 100 entries)
│   │   ├── config_entry_helpers.go # Config entry helper lifecycle and options flow dispatch
│   │   ├── entity_poller.go     # Entity state polling for post-mutation confirmation
│   │   ├── factory.go           # Client factory (creates HybridClient)
│   │   ├── field_list.go        # Field extraction and tracking utilities
│   │   ├── flow_steps.go        # Schema-driven multi-step config and options flow runner
│   │   ├── hybrid_client.go     # Hybrid client combining WS + REST
│   │   ├── partial_apply_error.go # Partial apply error type for unconsumed config flow fields
│   │   ├── rest_client.go       # REST client for automation/script/scene CRUD
│   │   ├── retry.go             # Retry logic with exponential backoff
│   │   ├── types.go             # Data types
│   │   ├── ws_client.go         # WebSocket connection management
│   │   ├── ws_client_impl.go    # WebSocket Client implementation
│   │   ├── ws_messages.go       # WebSocket message types
│   │   ├── ws_reconnect.go      # Reconnection logic
│   │   └── ws_replay.go         # Replay-safe (read-only) WS command classifier
│   ├── jsonorder/
│   │   └── order.go             # Key-order shadow tree: capture from raw JSON, order-preserving marshal
│   ├── jsonpatch/
│   │   ├── jsonpatch.go         # RFC 6902 JSON Patch implementation
│   │   ├── apply_order.go       # ApplyWithOrder: keeps a jsonorder.Order in step with each patch op
│   │   └── pointer.go           # RFC 6901 JSON Pointer navigation
│   ├── mcp/
│   │   ├── access_control.go    # Static tool/action read-write classification
│   │   ├── arg_validation.go    # Rejection of argument names absent from a tool's input schema
│   │   ├── argument_order.go    # Key order of a tool call's arguments, carried in the request context
│   │   ├── auth.go              # Optional endpoint token (X-HA-MCP-Token) middleware
│   │   ├── bind.go              # Listen address and loopback check (default-token exposure warning)
│   │   ├── build_info.go        # Running build (version, commit, date) for initialize and handler contexts
│   │   ├── origin.go            # Origin check middleware: rejects requests from foreign web pages
│   │   ├── registry.go          # Tool registry
│   │   ├── server.go            # MCP HTTP server; per-IP rate limiting middleware
│   │   ├── tool_filter.go       # ToolFilterEngine with whitelist/blacklist/category filtering
│   │   └── types.go             # MCP protocol types
│   ├── handlers/
│   │   ├── formatter/           # Output formatters (natural/json)
│   │   │   ├── formatter.go     # Formatter interfaces
│   │   │   ├── natural.go       # LLM-optimized natural language output
│   │   │   ├── json.go          # Structured JSON output
│   │   │   ├── registry.go      # Registry formatters
│   │   │   ├── target.go        # Target analysis formatters
│   │   │   ├── automations.go   # Automation list/get formatters
│   │   │   ├── scripts.go       # Script list/get formatters
│   │   │   ├── config_sections.go # Shared automation/script detail sections (action targets, device actions, variables, blueprint references)
│   │   │   ├── scenes.go        # Scene list/get formatters
│   │   │   ├── helpers.go       # Helper list/get_details formatters
│   │   │   └── helper_configuration.go # Natural "Configuration:" section for get_details
│   │   ├── integration/         # Integration tests (build tag: integration)
│   │   │   ├── helpers.go       # Test ID generation, validation
│   │   │   ├── cleanup.go       # Cleanup utilities
│   │   │   ├── teardown.go      # Post-test cleanup with retry and leftover checks
│   │   │   ├── suite_test.go    # Base test suite
│   │   │   └── *_integration_test.go  # Domain-specific tests
│   │   ├── analysis_snapshot.go # Parallel data fetching for analysis
│   │   ├── analysis_verbose.go  # Excerpt summaries for verbose entity analysis
│   │   ├── entities.go          # Entity tool handlers (get_state)
│   │   ├── entities_missing.go  # get_state registry lookup for entities without a state (e.g. disabled)
│   │   ├── analysis.go          # analyze_entity handler, tool definitions of analyze_entity and get_entity_dependencies
│   │   ├── analysis_references.go # Reference scans for analyze_entity (configs, dashboards, helper templates, groups, areas)
│   │   ├── analysis_dependencies.go # get_entity_dependencies handler and dependency extraction
│   │   ├── analysis_template_text.go # Entity IDs in the literal text of a template
│   │   ├── analysis_format.go   # Natural output of analyze_entity and get_entity_dependencies
│   │   ├── analysis_paths.go    # RFC 6901 path walker for automation/script reference locations
│   │   ├── arg_applicability.go # Mode/type selector parsing and rejection of arguments the active mode ignores
│   │   ├── array_mode.go        # Label and alias array mode (add/remove/replace)
│   │   ├── entity_id_args.go    # Strict entity ID list parsing (entity_id/entity_ids, 100-id cap)
│   │   ├── config_search.go     # Shared reference-search scanners (dashboards, template helpers)
│   │   ├── config_loader.go     # Shared per-client, in-flight-only config loads (automations/scripts/dashboards/template-helper options) for analyze_entity and find_references
│   │   ├── find_references.go   # Cross-config find_references tool (automations/scripts/scenes/dashboards/helpers)
│   │   ├── entities_consolidated.go # Consolidated query_entities tool (current/history/statistics/domains/presence/health)
│   │   ├── entities_statistics.go # Long-term statistics for query_entities (mode=statistics)
│   │   ├── entities_presence.go # Presence analysis for query_entities (mode=presence)
│   │   ├── entities_health.go   # Health mode: detect and remove dead entities (mode=health)
│   │   ├── entities_manage.go   # manage_entity tool handler (entity registry get/update/delete)
│   │   ├── entities_manage_options.go # manage_entity sensor display options (unit, precision)
│   │   ├── devices_consolidated.go # Consolidated query_devices tool (health)
│   │   ├── devices_health.go    # Device health: detect and remove problematic devices
│   │   ├── devices_manage.go    # manage_device tool handler (device registry get/update/delete)
│   │   ├── devices_delete.go    # manage_device delete: pre-flight removal check, orphan report, dry_run plan
│   │   ├── automations.go       # Consolidated manage_automation tool
│   │   ├── automations_coverage.go # Automation coverage analysis
│   │   ├── automations_blueprint.go # manage_automation update/patch on a blueprint entry (stored entry as base, keeps use_blueprint)
│   │   ├── scripts_target.go    # script_id → entity_id and scripts.yaml key (registry unique_id)
│   │   ├── scripts_blueprint.go # manage_script update/patch on a blueprint entry (stored entry as base, keeps use_blueprint)
│   │   ├── blueprint_entries.go # Stored-entry read (GetConfigFileEntry) and write guard for automations/scripts
│   │   ├── blueprint_writes.go  # Blueprint write allowlist and refusal texts
│   │   ├── helpers_consolidated.go  # manage_helper and helper_action tool definitions, dispatch, list and delete
│   │   ├── helpers_consolidated_metadata.go # Helper type registry (helperTypes) and updatable field lists
│   │   ├── helpers_consolidated_create.go # manage_helper create: entity ID resolution, icon, required fields
│   │   ├── helpers_consolidated_update.go # manage_helper update: merge with stored config, applied-field report
│   │   ├── helpers_consolidated_details.go # manage_helper get_details: detail builders per helper type
│   │   ├── helpers_consolidated_action.go # helper_action handlers (toggle, set, timer, counter, ...)
│   │   ├── helpers_consolidated_domain.go # Source entity checks and rejection of non-helper entities
│   │   ├── helpers_arg_reader.go    # Type-safe parameter parser for helper builders
│   │   ├── helpers_consolidated_builders.go # Config builders for standard helper types
│   │   ├── helpers_config_builders_extended.go # Config builders for advanced/multi-step helpers
│   │   ├── helpers_template_types.go # Template helper subtype definitions and schema tables
│   │   ├── helpers_template_location.go # Location field check for template_device_tracker (create/update)
│   │   ├── helpers_details_config.go # get_details: stored helper configuration (options flow / WS storage)
│   │   ├── scripts.go           # manage_script and call_service tools
│   │   ├── scenes.go            # Consolidated manage_scene tool
│   │   ├── patch.go             # JSON Patch handler with dry-run support
│   │   ├── patch_semantic.go    # Semantic property-based patching layer
│   │   ├── yaml_defined.go      # YAML-defined config write protection
│   │   ├── areas.go             # Consolidated manage_area tool
│   │   ├── labels.go            # Consolidated manage_label tool
│   │   ├── floors.go            # Consolidated manage_floor tool
│   │   ├── zones.go             # Consolidated manage_zone tool
│   │   ├── persons.go           # Consolidated manage_person tool
│   │   ├── tags.go              # Consolidated manage_tag tool
│   │   ├── registry.go          # Registry helper functions
│   │   ├── registry_lookup.go   # ID/name lookup of the area/floor/label/zone/tag/person tools (read vs. write rules)
│   │   ├── registry_consolidated.go # Consolidated get_registry tool
│   │   ├── media.go             # Media tool handlers
│   │   ├── lovelace.go          # Lovelace tool handler
│   │   ├── targets_consolidated.go  # Consolidated analyze_target tool
│   │   ├── services.go          # Service discovery handler
│   │   ├── system.go            # System info handler
│   │   ├── datetime.go          # Date/time handler
│   │   ├── templates.go         # Template rendering handler
│   │   ├── logbook.go           # Logbook access handler (entries/correlation modes)
│   │   ├── logbook_correlation.go # Logbook correlation analysis
│   │   ├── display_timezone.go # Instance time zone for natural timestamps
│   │   ├── system_log.go        # System log handler (manage_system_log: list/clear)
│   │   ├── repairs.go           # Repair issue handler (manage_repairs: list)
│   │   ├── repairs_text.go      # Repair issue title/description from HA translations
│   │   ├── statistics.go        # Recorder statistics handler (manage_statistics: list/validate/clear)
│   │   ├── config.go            # Configuration validation handler
│   │   ├── hacs.go              # HACS (Community Store) management handler (deprecated, HA < 2026.11)
│   │   ├── marketplace.go       # Marketplace (HA 2026.11+) handler: tool schema, dispatch, read actions
│   │   ├── marketplace_write.go # Marketplace write actions (install, uninstall, repositories, beta, version)
│   │   ├── marketplace_format.go # Marketplace natural-language output formatting
│   │   ├── marketplace_errors.go # Marketplace WebSocket error mapping to actionable messages
│   │   ├── traces.go            # Trace viewing handler (automation/script execution traces)
│   │   ├── traces_steps.go      # Executed-path rendering for manage_trace get ("Steps:" section)
│   │   ├── blueprints.go        # Blueprint management handler (list/import)
│   │   ├── updates.go           # Update management handler (list/install/skip)
│   │   ├── todos.go             # Todo list management handler (list/get_items/add/update/remove)
│   │   ├── calendars.go         # Calendar management handler (list/get_events/create_event/delete_event)
│   │   ├── cameras.go           # Camera handler (snapshot/stream)
│   │   ├── waiter.go             # Post-mutation wait utilities (state diff detection)
│   │   ├── skill.go             # get_skill tool + RegisterAllResources (7 skill:// resources)
│   │   ├── skills/              # Embedded skill markdown content + catalog (go:embed)
│   │   │   └── catalog.go       # Skill catalog; add slug here + .md file when adding a skill
│   │   └── register.go          # Handler registration
│   └── logging/
│       └── logger.go            # Structured logging
├── configs/
│   ├── config.example.yaml      # Example configuration
│   └── .env.example             # Example environment file
├── docs/
│   ├── access-control.md        # Access control & tool filtering
│   ├── architecture.md          # This file
│   ├── configuration.md         # Configuration reference
│   ├── feature-comparison.md    # ha-mcp vs official HA MCP comparison
│   ├── integration-tests.md     # Integration test documentation
│   ├── tools.md                 # Tools reference & examples
│   └── troubleshooting.md       # Troubleshooting guide
├── scripts/
│   └── check-coverage.sh        # Per-file 80% coverage enforcement
├── Dockerfile                   # Container build
├── Taskfile.yml                 # Build automation (task commands)
├── .golangci.yml               # Linter configuration
└── README.md                   # Project overview and quick start
```

## Development

### Prerequisites

- Go 1.27+
- golangci-lint v2
- [Task](https://taskfile.dev/#/installation) (build automation)
- Docker (for container builds)

### Build Commands

```bash
# List all available tasks
task --list

# Build binary
task build

# Run unit tests
task test

# Run linter
task lint

# Format check / auto-fix
task fmt
task fmt:fix

# Vulnerability check
task vulncheck

# Tests with race detector and per-file 80% coverage enforcement
task test:coverage
```

### Integration Tests

Integration tests verify the MCP server against a real Home Assistant instance. They are isolated using a unique `mcptest_` prefix for all created entities.

**Prerequisites:**
- Running Home Assistant instance (version 2023.1+)
- Long-lived access token with full API access

**Configuration:**
```bash
export HA_INTEGRATION_TEST_URL=http://homeassistant.local:8123
export HA_INTEGRATION_TEST_TOKEN=<your-long-lived-access-token>
export HA_INTEGRATION_TEST_TIMEOUT=15m  # optional, per suite (default 15m)
```

**Running integration tests:**
```bash
# Run all integration tests
task test:integration

# Run specific test suite directly
go test -tags=integration -v ./internal/handlers/integration/... -run TestCounterIntegration
```

**Safety guarantees:**
- All test entities use `mcptest_` prefix to avoid conflicts
- Pre-test cleanup removes leftover entities from previous runs
- Post-test verification ensures no test data remains
- Tests are skipped automatically if environment variables are not set

See [docs/integration-tests.md](integration-tests.md) for detailed documentation.
