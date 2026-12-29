> [README](../README.md) | [Configuration](configuration.md) | [Tools](tools.md) | [Access Control](access-control.md) | [Architecture](architecture.md) | [Troubleshooting](troubleshooting.md) | [Feature Comparison](feature-comparison.md) | [Integration Tests](integration-tests.md)

# Integration Tests

This document describes how to run integration tests against a real Home Assistant instance.

## Overview

Integration tests verify that the MCP server correctly interacts with Home Assistant by:
- Creating, modifying, and deleting helpers (input_boolean, counters, timers, etc.)
- Creating and executing automations, scripts, and scenes
- Calling Home Assistant services

**Safety Guarantees:**
- All test entities use a unique prefix (`mcptest_`) to avoid conflicts with production data
- Tests never modify existing entities without the test prefix
- Pre-test and post-test cleanup ensures no test data is left behind

## Prerequisites

1. A running Home Assistant instance (version 2023.1+)
2. A long-lived access token with full API access
3. Go 1.27+ installed

## Configuration

Set the following environment variables:

```bash
export HA_INTEGRATION_TEST_URL=http://homeassistant.local:8123
export HA_INTEGRATION_TEST_TOKEN=<your-long-lived-access-token>
export HA_INTEGRATION_TEST_TIMEOUT=15m  # optional, per suite, default 15 minutes
```

Alternatively, create a `.env.integration` file:

```env
HA_INTEGRATION_TEST_URL=http://homeassistant.local:8123
HA_INTEGRATION_TEST_TOKEN=<your-long-lived-access-token>
HA_INTEGRATION_TEST_TIMEOUT=15m
```

### Creating a Long-Lived Access Token

1. Go to your Home Assistant instance
2. Click on your profile (bottom left)
3. Scroll down to "Long-Lived Access Tokens"
4. Click "Create Token"
5. Give it a name (e.g., "MCP Integration Tests")
6. Copy the token and save it securely

## Running Tests

### Run All Integration Tests

```bash
task test:integration

# or directly; go test's default -timeout of 10 minutes is too short for all suites
go test -timeout=60m -tags=integration -v ./internal/handlers/integration/...
```

### Run Specific Test Suites

```bash
# Run only counter tests
go test -tags=integration -v ./internal/handlers/integration/... -run TestCounter

# Run only automation tests
go test -tags=integration -v ./internal/handlers/integration/... -run TestAutomation

# Run a specific test
go test -tags=integration -v ./internal/handlers/integration/... -run TestCounterIntegration/TestCounterLifecycle
```

### Run with Verbose Output

```bash
go test -timeout=60m -tags=integration -v ./internal/handlers/integration/... 2>&1 | tee test-output.log
```

## Test Categories

### Helper Tests

| Test Suite                         | Operations Tested                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| ---------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `TestCounterIntegration`           | create, increment, decrement, set, reset, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `TestInputBooleanIntegration`      | create, turn_on, turn_off, toggle, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `TestInputNumberIntegration`       | create, set, increment, decrement, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `TestInputTextIntegration`         | create, set, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `TestInputSelectIntegration`       | create, select_option, set_options, select_first/last/next/previous, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| `TestInputDatetimeIntegration`     | create, set_datetime, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| `TestInputButtonIntegration`       | create, press, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `TestTimerIntegration`             | create, start, pause, cancel, finish, change, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `TestGroupIntegration`             | create, set_entities, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| `TestScheduleIntegration`          | create, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `TestThresholdIntegration`         | create, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `TestIntegralIntegration`          | create, reset, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `TestDerivativeIntegration`        | create, delete, max_sub_interval set/keep/clear (derivative and integral)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `TestUtilityMeterIntegration`      | create, calibrate, reset, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `TestMinMaxIntegration`            | create, update, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `TestStatisticsIntegration`        | create, update, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `TestTrendIntegration`             | create, update, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `TestFilterIntegration`            | create, update, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `TestTodIntegration`               | create, update, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `TestRandomIntegration`            | create random_sensor, random_binary_sensor, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `TestGenericThermostatIntegration` | create, update with presets, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `TestGenericHygrostatIntegration`  | create, update, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `TestSwitchAsXIntegration`         | create, entity_id registry resolution, delete                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| `TestTemplateHelperIntegration`    | create_sensor, create_binary_sensor, delete, delay_off round trip (flattened options, get_details)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `TestTemplateSubtypesIntegration`  | table-driven create/update/delete lifecycle, entity id resolution and availability after the update across the 15 new template subtypes (template_alarm_control_panel, template_button, template_cover, template_device_tracker, template_event, template_fan, template_image, template_light, template_lock, template_number, template_select, template_switch, template_update, template_vacuum, template_weather); template_sensor/template_binary_sensor: see above; template_light color temperature by `temperature` or `temperature_kelvin`, whichever the Home Assistant version takes; template_device_tracker location fields on update; template_event `event_type` attribute after the update |

### Automation, Script, Scene, and Registry Tests

| Test Suite                          | Operations Tested                                                                                                  |
| ----------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| `TestAutomationIntegration`         | create, update, toggle, trigger, delete                                                                            |
| `TestAutomationCoverageIntegration` | coverage analysis of uncovered areas and entities                                                                  |
| `TestUnmodeledKeysIntegration`      | unmodeled automation/script keys (`trigger_variables`, `max_exceeded`, `trace`) survive patch and update           |
| `TestUpdateKeptKeysIntegration`     | automation/script update names carried-over keys; automation `variables` kept, replaced, removed                   |
| `TestKeyOrderIntegration`           | create, update and patch of automations and scripts keep the document key order of `variables` and script `fields` |
| `TestScriptIntegration`             | create, update, execute, delete                                                                                    |
| `TestSceneIntegration`              | create, update, activate, delete                                                                                   |
| `TestAreaIntegration`               | create, update (with label_mode and alias_mode), delete, multiple areas, unknown-label rejection via tool dispatch |
| `TestLabelIntegration`              | create, update, delete, multiple labels, delete by exact name via tool dispatch                                    |
| `TestFloorIntegration`              | create, update (with alias_mode), delete, multiple floors                                                          |
| `TestZoneIntegration`               | create, update (partial), delete, multiple zones                                                                   |
| `TestPersonIntegration`             | create, update (partial), delete, multiple persons                                                                 |
| `TestTagIntegration`                | create, update, delete, multiple tags                                                                              |
| `TestEntityManageIntegration`       | get, update (with label_mode and alias_mode, sensor display options), delete                                       |
| `TestDeviceManageIntegration`       | get, update (label_mode; cleared fields stored as null), delete dry run, natural `get_registry` ids                |

### Advanced Feature Tests

| Test Suite                               | Operations Tested                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| ---------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `TestDashboardIntegration`               | create, get, update, save_config, delete, find across nested views and cards                                                                                                                                                                                                                                                                                                                                                                                                                |
| `TestCallServiceIntegration`             | response-type service call through `s.CallTool` (`return_response: true`, JSON payload) and rejection when the flag is omitted                                                                                                                                                                                                                                                                                                                                                              |
| `TestCallServiceTargetIntegration`       | automation.trigger (`target`/`data`), script.toggle, script by object id: succeed, name the entity, no `state change not confirmed` warning (`CallServiceTargetTestSuite`)                                                                                                                                                                                                                                                                                                                  |
| `TestCallServiceStillRunningIntegration` | call_service of a delayed script by object id under a 6 s deadline (`s.CallToolWithin`): a success result with `still_running`, the script keeps running (`CallServiceStillRunningTestSuite`); `manage_update install` is not run live (it would install real updates)                                                                                                                                                                                                                      |
| `TestTodoIntegration`                    | list, get_items, add_item, update_item (status), remove_item (full CRUD with status filtering)                                                                                                                                                                                                                                                                                                                                                                                              |
| `TestCalendarIntegration`                | list, get_events, create_event (datetime + all-day), delete_event (with writable calendar detection)                                                                                                                                                                                                                                                                                                                                                                                        |
| `TestTraceIntegration`                   | list automation and script traces, list filtered by entity_id (unique_id-based item_id resolution), get newest run by bare `automation_id`, list filtered by `automation_id` (with `domain`), debug by `entity_id`, `manage_trace debug` last_triggered, executed steps and `include_config=false` on get, list/get/debug by a config id whose slug differs from the entity id plus matching and conflicting `automation_id`/`entity_id` pairs (`TestTraceByConfigIDWithDifferentSlug`)     |
| `TestUpdateBlueprintIntegration`         | list updates (pending filter), release_notes, list blueprints (automation/script)                                                                                                                                                                                                                                                                                                                                                                                                           |
| `TestBlueprintIntegration`               | list automation and script blueprints (`blueprint/list`)                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `TestCameraIntegration`                  | list cameras, stream (HLS URL via manage_camera), get_snapshot (binary image data)                                                                                                                                                                                                                                                                                                                                                                                                          |
| `TestSignMediaPathToolDispatch`          | sign_media_path via tool dispatch: camera_proxy and media paths, default/min/max expires (authSig claims verify path and lifetime), rejects bad expires and paths                                                                                                                                                                                                                                                                                                                           |
| `TestSystemLogIntegration`               | GetSystemLog (list), ClearSystemLog (clear + verify empty)                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| `TestRepairsIntegration`                 | ListRepairIssues, GetTranslations (issue texts of `homeassistant`), manage_repairs list in both formats via tool dispatch (read-only, passes without open issues)                                                                                                                                                                                                                                                                                                                           |
| `TestManageStatisticsIntegration`        | ListStatisticIDs (list, mean/sum filters), ValidateStatistics, ClearStatistics, lifecycle (create statistics-recording sensor → appears in list_statistic_ids → clear); `manage_statistics` via tool dispatch: list (smoke), unknown action rejection, validate (smoke), clear without ids/malformed id rejected, clear with a well-formed unknown id (no error)                                                                                                                            |
| `TestConfigEntriesIntegration`           | list, list (filter by domain), get, get (not found), delete (via manage_config_entry tool dispatch, verifies entity + config entry are gone), options discovery                                                                                                                                                                                                                                                                                                                             |
| `TestMarketplaceIntegration`             | info, list (+ filters), get, releases, release_notes (not-installed error), toggle_beta round-trip (restores the beta flag; needs the Marketplace warning accepted and an installed repository), install/uninstall (opt-in via `HA_INTEGRATION_TEST_MARKETPLACE_REPO_ID`), manage_hacs deprecation pointer; `MarketplaceIntegrationTestSuite` skips on HA < 2026.11                                                                                                                         |
| `TestDatetimeIntegration`                | get_datetime with configured Home Assistant timezone                                                                                                                                                                                                                                                                                                                                                                                                                                        |

**Documented Exception (unit tests only):**

| Tool        | Scope           | Reason                                                                                                                                     |
| ----------- | --------------- | ------------------------------------------------------------------------------------------------------------------------------------------ |
| `get_skill` | Unit tests only | No HA interaction — content is embedded markdown; integration test not technically applicable (documented exception per AGENTS.md policy). |

**Note:** Read-only tests (traces, updates, blueprints, cameras) verify API integration and response parsing. They skip gracefully if no entities exist or features are unavailable.

### Handler-Dispatch (Tool-Level) Tests

Every test above calls `homeassistant.Client` methods directly, verifying the client library talks to real HA correctly - but bypassing the MCP tool's argument-parsing/handler layer entirely. A prior bug where `manage_helper` update failed with `unknown_command` for config-entry helpers lived in that bypassed layer and had no test coverage as a result.

`*_tool_dispatch_integration_test.go` files close this gap: they use `s.CallTool(name, args)` (added to `IntegrationTestSuite` in `suite_test.go`) to dispatch through the real registry + handler layer - the same path a real MCP client exercises - while reusing the existing suites' proven fixture-creation and cleanup code for setup/teardown. `CallTool` also fails the test when `args` contains a name the tool's input schema does not declare, exactly as the server would reject it.

| Test Suite                           | Tool                | Action(s) tested via CallTool                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| ------------------------------------ | ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `TestToolDispatchHarness`            | `get_state`         | Read-only smoke test proving the harness reaches the real client                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `TestTemplateHelperToolDispatch`     | `manage_helper`     | update (template_sensor) - direct regression test for the config-entry helper update `unknown_command` bug                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `TestThresholdToolDispatch`          | `manage_helper`     | update (threshold)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `TestInputNumberToolDispatch`        | `manage_helper`     | update (input_number, WS helper)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `TestGroupToolDispatch`              | `manage_helper`     | delete (group)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `TestGroupDomainsToolDispatch`       | `manage_helper`     | update, delete (config-entry group in light/cover/fan/lock/switch)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `TestMinMaxToolDispatchIntegration`  | `manage_helper`     | update (min_max calculation type and entity inputs)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `TestFilterToolDispatchIntegration`  | `manage_helper`     | update (filter window size and entity inputs)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `TestHelperPartialUpdateIntegration` | `manage_helper`     | update (partial field update merging current helper storage configuration)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `TestHelperSourceDomainIntegration`  | `manage_helper`     | create and update (source entity domain and device_class preflight validation; generic_hygrostat device_class kept)                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `TestGetDetailsRemediation`          | `manage_helper`     | get_details (siren/valve switch_as_x wrappers, template_light, group_type:light collision, statistics `max_age`/`sampling_size` via the `configuration` block) - regression coverage for the natural-format get_details fix's adversarial-review remediation                                                                                                                                                                                                                                                                                                       |
| `TestAutomationToolDispatch`         | `manage_automation` | update, patch (incl. wrong-trigger-shape hint), trigger (`TestManageAutomationTrigger`: skip_condition both ways, run_id to `manage_trace get`, unknown automation), get by entity_id alias, get reports the real state and alias (disabled automation, also in `get_entity_dependencies`), natural get lists every action target, get shows the stored blueprint reference, update/patch keep use_blueprint, update with trigger refused, update/patch/delete refuse an alias fragment (`TestWritesRefusePartialAliasMatch`; delete by exact friendly name works) |
| `TestScriptToolDispatch`             | `manage_script`     | update, execute passes `variables` to the script, natural get lists every action target, get shows the blueprint, blueprint update/patch keep use_blueprint, create refused with the wrong-trigger-shape hint for `wait_for_trigger`, `get_entity_dependencies` lists the stored sequence's entities and services, also inside nested steps, as scene.apply map keys, in snapshot_entities and in variables, plus areas and devices, a renamed script is patched and deleted by its registry key, create refused for an existing key, execute by registry key and refused for an unknown script, create names a suffixed entity_id |
| `TestSceneToolDispatch`              | `manage_scene`      | update, patch                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `TestFindReferencesToolDispatch`     | `find_references`   | search across script (steps, scene.apply map key, variables) + dashboard references                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `TestDashboardFindToolDispatch`      | `manage_dashboard`  | find (deeply nested card)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `TestDashboardPatchToolDispatch`     | `manage_dashboard`  | patch (views, cards, and chips)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `TestPersonToolDispatch`             | `manage_person`     | list - regression test for the person WS command-prefix and response-shape fixes                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `TestZoneToolDispatch`               | `manage_zone`       | list - regression test for the zone WS command-prefix fix                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `TestLogbookToolDispatch`            | `get_logbook`       | entries with `entity_ids` returns only the requested entities (verifies HA's comma-separated `entity` filter); `time_range` names the instance's time zone and its times can be passed back as `start_time`/`end_time` for the same window                                                                                                                                                                                                                                                                                                                         |
| `TestDisabledEntityToolDispatch`     | `analyze_entity`    | disabled input_boolean: reference scan and `no_state`/registry; deleted input_boolean: leftover automation reference; `get_state` single text and batch json `registry_only`; missing-id controls                                                                                                                                                                                                                                                                                                                                                                  |
| `TestQueryEntitiesHistory`           | `query_entities`    | history with `entity_ids` returns one section per entity in request order (json and natural), `entity_id` returns one section object with `total_count`, `entity_id` + `entity_ids` rejected, unknown entity noted on its own; `attribute=friendly_name` on an input_number reports the start value and each rename (attribute-only change) as old → new (json and natural, json as one `{entity_id, changes, total_count}` object), an absent attribute is a note, `attribute` + `state` rejected; natural times are in the instance's zone and name it; statistics: rows lie in the requested `start_time`/`end_time` window, an empty statistic id is rejected |
| `TestJSONPageBudget`                 | `get_registry`      | entities (json) under a small byte budget: every page is valid JSON within the budget, `next_cursor` covers all entities without repeats                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `TestDeviceQueryToolDispatch`        | `query_devices`     | health with the three new categories `all_unavailable`, `diagnostic_only`, `duplicate_name` (natural + json shape: entities, RFC 3339 `unavailable_since`, duplicates), unknown category rejected                                                                                                                                                                                                                                                                                                                                                                  |
| `TestParallelToolCalls`              | multiple            | 24 concurrent read-only calls (get_state, get_registry, find_references, manage_automation list) - regression guard for #294 (no id_reuse / not connected)                                                                                                                                                                                                                                                                                                                                                                                                         |

Writing these tests uncovered and fixed three further, previously-unknown bugs in the config-entry helper update path (all unreachable until the config-entry helper update routing fix let update calls reach Home Assistant's Options Flow submission for the first time) - see `docs/agents/helpers-gotchas.md` for `buildConfigEntryUpdateConfig`'s `entity_id` leak, `addExtendedConfigEntryFields`'s `device_class` leak (now the rule that update never defaults an omitted field), and `extractOptionsFromSchema`'s nil `suggested_value` propagation.

`TestFindReferencesToolDispatch` uncovered a further pre-existing bug found only by testing against real Home Assistant: `analyze_entity`'s script-reference lookup (and the equivalent new `find_references` scanner) read `sequence` from a script entity's *state attributes* (via `ListScripts`), but real Home Assistant does not expose `sequence` as a state attribute - only `current`, `friendly_name`, `last_triggered`, `mode`. Every script reference lookup was silently returning zero results. Unit tests never caught this because their mocks set `sequence` directly on `Attributes`. Fixed by fetching the full config via `GetScript` per script, mirroring how `findAutomationReferences` already used `GetAutomation` (`internal/handlers/analysis_references.go`'s `findScriptReferences`, `internal/handlers/find_references.go`'s `scanScriptsForReferences`).

## Test Entity Naming Convention

All test entities follow the pattern:

```
mcptest_<8-char-uuid>_<descriptive-name>
```

Example entity IDs:
- `counter.mcptest_a1b2c3d4_counter_test`
- `input_boolean.mcptest_e5f6g7h8_auto_target`
- `automation.mcptest_i9j0k1l2_automation`

This convention ensures:
1. Test entities are easily identifiable
2. No conflicts with production entities
3. Safe cleanup after test runs

## Cleanup

Tests automatically clean up after themselves using:

1. **Pre-test cleanup**: Removes any leftover test entities from previous runs
2. **Per-test cleanup**: Uses `t.Cleanup()` to ensure cleanup even on test failure
3. **Post-suite verification**: Validates no test entities remain after all tests. Cleanup and verification are retried (up to 90 seconds) to outlast a short connection drop; if entities remain or the check itself keeps failing, the suite fails

If you need to manually clean test entities (e.g., after a crashed test run):

```bash
# Use the HA API or UI to find and delete entities starting with mcptest_
```

## Troubleshooting

### Tests are skipped

If all tests show as skipped, check that the environment variables are set:

```bash
echo $HA_INTEGRATION_TEST_URL
echo $HA_INTEGRATION_TEST_TOKEN
```

### Connection errors

- Verify the Home Assistant URL is accessible
- Check that the token has not expired
- Ensure no firewall is blocking the connection

### Timeout errors

Two limits apply:

- **Per suite**: `HA_INTEGRATION_TEST_TIMEOUT` (default 15 minutes). When it is used up, the remaining tests of that suite fail with `context deadline exceeded`.
- **Whole run**: `go test -timeout` (60 minutes in `task test:integration`, 10 minutes if not given). Each suite stops two minutes before this limit, so its cleanup can still remove the test entities. Suites that would start later fail with `no time left before the go test -timeout`.

Increase the limit that was hit:

```bash
export HA_INTEGRATION_TEST_TIMEOUT=30m
go test -timeout=90m -tags=integration -v ./internal/handlers/integration/...
```

### Entity creation failures

- Check Home Assistant logs for errors
- Verify the token has sufficient permissions
- Ensure Home Assistant is not in safe mode

## CI/CD Integration

To run integration tests in CI/CD:

```yaml
# GitHub Actions example
integration-tests:
  runs-on: ubuntu-latest
  if: github.event_name == 'workflow_dispatch'  # Manual trigger only
  steps:
    - uses: actions/checkout@v4
    - uses: actions/setup-go@v5
      with:
        go-version-file: go.mod
    - name: Run Integration Tests
      env:
        HA_INTEGRATION_TEST_URL: ${{ secrets.HA_TEST_URL }}
        HA_INTEGRATION_TEST_TOKEN: ${{ secrets.HA_TEST_TOKEN }}
      run: go test -timeout=60m -tags=integration -v ./internal/handlers/integration/...
```

**Important:** Integration tests should not run on every commit. Use manual triggers or schedule them for off-peak hours to avoid overwhelming your Home Assistant instance.
