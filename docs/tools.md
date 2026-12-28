> [README](../README.md) | [Configuration](configuration.md) | [Tools](tools.md) | [Access Control](access-control.md) | [Architecture](architecture.md) | [Troubleshooting](troubleshooting.md) | [Feature Comparison](feature-comparison.md) | [Integration Tests](integration-tests.md)

# Tools Reference

All MCP requests are sent to:

```
POST http://localhost:8080/
Content-Type: application/json
Authorization: Bearer <your-ha-access-token>
```

If the server uses an [endpoint token](configuration.md#endpoint-authentication), also send `X-HA-MCP-Token: <your-endpoint-token>`.

## Available Tools

### Entity Tools

| Tool                      | Description                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| ------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `query_entities`          | Consolidated entity queries (mode: current, history, statistics, domains, presence, health; format: natural/json; group_by: domain, area_id, device_class, integration; health: multi-category filter for unavailable/unknown/disabled/orphaned/stale entities; history: `entity_id` or `entity_ids` (up to 100, one section per entity in request order, `state`/`limit` applied per entity; `attribute` reports one attribute's changes instead of state rows); statistics: `start_time`/`end_time` or `hours`, default last 24 hours). Non-verbose `mode=current` renders `Name (entity_id) is state` per entity plus brief domain detail, capped at 50 per list (or per group when `group_by` is set); `verbose=true` adds a "Changed X ago" timestamp, or use pagination for more. |
| `query_devices`           | Device health check (mode: health; format: natural/json; categories: disabled, orphaned_config_entry, config_entry_error, no_entities, no_config_entries, all_unavailable, diagnostic_only, duplicate_name; manufacturer filter); outages of ≥ 3 devices of one config entry or behind one parent device (e.g. a Zigbee2MQTT bridge) are reported once; all_unavailable names the automations/scripts that use the device; devices are named name_by_user first, else name                                                                                                                                                                                                                                       |
| `get_state`               | Get state of a specific entity (format: natural/json); a disabled entity reads 'disabled (by X), no state' (json batch: `registry_only`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `analyze_entity`          | Analyze entity usage in automations, scripts, scenes, dashboards, and template-helper templates; includes registry metadata (platform, area, device, labels, aliases), RFC 6901 JSON Pointer paths to each reference location (e.g. `/sequence/0/target/entity_id  (action: automation.turn_off)`), and a `scanned_sources` list so a "no references" result can be trusted (format: natural/json); also works for disabled entities (`no_state`; named by device + entity name, as HA does) and reports leftover references to a deleted or renamed ID                                                                                                                                                          |
| `get_entity_dependencies` | Find all entities an automation/script depends on (format: natural/json); `unknown_references` marks values shaped like an entity ID that no entity has                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `find_references`         | Server-side search for a string/entity_id across automations, scripts, scenes, dashboards, and template-helper templates in one call (required `search`: entity_id or text, matched as a substring by default, `match_mode` exact for exact values only; types filter; format: natural/json)                                                                                                                                                                                                                                                                                                                                                                                                                     |

### Registry Tools

| Tool                  | Description                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| --------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `get_registry`        | Query registries (type: entities, devices, areas, all; format: natural/json; natural lists Name (id) lines, entity lists stop at 200 in type=all and in type=entities without limit, page with limit/offset/cursor)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `manage_area`         | Consolidated area management (actions: list, get, create, update, delete; update supports label_mode/alias_mode: add/remove/replace; get supports include_entities/include_automations; format: natural/json for list/get). `labels` must be an array of existing `label_id` strings - a non-array value or a non-string element is rejected outright, and an unknown id is rejected rather than silently dropped.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `manage_label`        | Consolidated label management (actions: list, get, create, update, delete; format: natural/json for list/get)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `manage_floor`        | Consolidated floor management (actions: list, get, create, update, delete; update supports alias_mode: add/remove/replace; format: natural/json for list/get)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `manage_zone`         | Consolidated zone management (actions: list, get, create, update, delete; format: natural/json for list/get)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `manage_person`       | Consolidated person management (actions: list, get, create, update, delete; format: natural/json for list/get)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `manage_tag`          | Consolidated tag management (actions: list, get, create, update, delete; format: natural/json for list/get)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `manage_entity`       | Entity registry management (actions: get, update, delete; update fields: name, icon, area_id, disabled_by, hidden_by, labels, aliases, new_entity_id, unit_of_measurement, display_precision; update supports label_mode/alias_mode: add/remove/replace; format: natural/json). **Friendly-name hierarchy:** registry `name` > automation `alias` > auto-slug. `name=""`/`icon=""`/`area_id=""` clear the override (stored as null); a cleared name shows the alias again. `labels` must be an array of existing `label_id` strings - a non-array value or a non-string element is rejected outright, and an unknown id is rejected rather than silently dropped. `get` natural output adds a `Display name` line (the name HA shows: device + entity name) after the user-set `Name`, and a `Sensor options` line. `unit_of_measurement` (display unit) and `display_precision` (0-6) apply to `sensor.*` only; `""` clears each.                                     |
| `manage_device`       | Device registry management (actions: get, update, delete; update fields: name_by_user, area_id, disabled_by, labels; update supports label_mode: add/remove/replace; format: natural/json). `labels` must be an array of existing `label_id` strings - a non-array value or a non-string element is rejected outright, and an unknown id is rejected rather than silently dropped. An empty string clears `name_by_user` / `area_id` (sent to HA as null). `delete` checks every config entry before removing any; a refusal names a way forward (`manage_config_entry` delete when the device is the only one of its config entry), and a successful delete lists entities HA kept without a device (`orphaned_entities` in JSON). `dry_run: true` (delete only, strict boolean) previews removability, config entries and the entities that would be removed or kept without changing anything; it is still the `delete` action for read-only mode and tool filters. |
| `manage_config_entry` | Consolidated config entry management (actions: list, get, delete; list: optional domain filter; get: requires entry_id; delete: requires entry_id, removes the entry and its devices/entities; format: natural/json)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |

**Registry identifiers:** `area_id`, `floor_id`, `label_id`, `zone_id`, `tag_id` and `person_id` of the matching `manage_*` tool accept the exact ID or a name (case-insensitive). `get` prefers an exact name and otherwise takes the first partial match. `update`/`delete` need the full name of exactly one item; a fragment or a shared name is refused with candidates.

### Automation Tools

| Tool                | Description                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `manage_automation` | Consolidated automation management (actions: list, get, create, update, delete, toggle, trigger, coverage, patch (RFC 6902 JSON Patch + semantic patch), schema; format: natural/json for list/get/coverage/trigger). `trigger` (`automation_id` or `entity_id`, optional `skip_condition`, default true as in HA) runs the automation now and returns the new run's `run_id`, `state` and `script_execution`; a run HA rejected (mode `single` busy, failed conditions) is reported as rejected, not as run, and an unknown automation is an error. `toggle`/`trigger` take an exact entity_id, object id or config id (no alias); an unresolvable id is an error naming close alias matches. `update`/`patch`/`delete` take an exact entity_id, object id, config id or a friendly name equal to exactly one automation's (case-insensitive); a name fragment is refused with its candidates and a friendly name shared by several automations is refused listing them all, so nothing is written to a guess. The call runs concurrently with the trace lookup because HA's `automation.trigger` blocks until the run ends; if no new trace shows up within the wait timeout the result is a success with a warning pointing to `manage_trace action=get automation_id=<id>`. Needs write access. `create`/`update` accept a top-level `variables` object (on `update` it replaces the whole block; `{}` or `null` removes it; omitted keeps it). `update` is a merge and appends `(kept from previous config: ...)` naming the top-level keys it carried over. Trigger shapes: legacy types (state, numeric_state, ...) take flat keys, purpose-specific triggers (e.g. `power.crossed_threshold`) take `trigger`/`target`/`options`; `get` returns the stored shape, and a legacy trigger written with target/options gets a hint. Natural `get` lists top-level `variables`, every action target and the blueprint path and inputs of every blueprint automation (from the stored entry when HA expanded it). `update`/`patch` on a blueprint automation start from the stored entry and keep `use_blueprint`: adding or changing any top-level key other than `alias`, `description`, `mode` and `max` is refused and nothing is written (removing an existing one is allowed; `id` may not be removed or changed, `use_blueprint` may not be removed or set to null; anything inside `use_blueprint` can change), and `update` refuses the `trigger`, `condition`, `action`, `automation_action` and `variables` arguments; change blueprint inputs with a patch on `/use_blueprint/input/<name>`; patch paths address the stored entry, not the expanded configuration. Non-verbose natural `list` counts unavailable automations separately (`, N unavailable` in the summary) and lists them in an `Unavailable` section; every automation is named with its ID, the enabled ones outside "Recently triggered" in an `Other enabled` (or `Enabled`) section capped at 50 with a note counting the rest. Natural `get` renders device triggers, conditions and actions as `device trigger|condition|action (domain, type, subtype, device_id, entity_id)`; condition steps in action lists read `condition: ...` with their entity and values. |

**Flexible ID Lookup**: The `automation_id` parameter accepts multiple formats:
- Entity ID: `automation.morning_lights`
- Config ID (UUID): `abc123-def456-...`
- Alias or friendly name: `morning lights` (`get`: case-insensitive partial match; `update`/`patch`/`delete`: the full friendly name of exactly one automation, case-insensitive, a fragment or a shared name is refused with candidates; not for `toggle`/`trigger`, which need an exact entity_id or config id)

`entity_id` (`automation.<id>`) is accepted as an alias of `automation_id` on every single-item action; on `list` it stays the referenced-entity filter. Given together, `automation_id` and `entity_id` must name the same automation (each matched by entity id, object id or config id, never by alias, e.g. config id `x_wake_0630` with `automation.x_wake_06_30`); otherwise the call is refused naming what each resolved to.

**Semantic Patch**: The `patch` action supports property-based addressing instead of numeric JSON Pointer indices. Use `match` + `section` + `field` to target elements by their properties:
```json
{
  "op": "add",
  "match": {"entity_id": "binary_sensor.door", "to": "off"},
  "section": "triggers",
  "field": "for",
  "value": "00:05:00"
}
```
- `match`: key-value pairs identifying the target element(s)
- `section`: array to search — `triggers`, `conditions`, `actions`
- `field`: field within matched element(s) to modify (omit for `remove` to delete the whole element)
- `match_index`: optional 0-based index to select a specific match when multiple elements match

`section` recurses into nested arrays/objects within it — a `match` inside a
nested `choose`/`if`/`repeat` action block is found the same way a top-level element is. A
standard JSON Pointer `path` op is still useful for pinpointing one specific occurrence
deterministically, and the nesting is easy to get wrong by hand: `then`/`else` are
**siblings of `if`**, not nested inside it. Use `/actions/0/then/0`, not
`/actions/0/if/0/then/0`. See the `ha-mcp-patching` skill ("Nested Action Structures") for
the full `choose`/`if`/`repeat` path reference. `dry_run: true` returns a compact diff of
affected paths (not the full config).

**Key Parameters (create/update):**

| Parameter    | Type    | Required | Description                                                                                     |
| ------------ | ------- | -------- | ----------------------------------------------------------------------------------------------- |
| alias        | string  | Yes      | Human-readable automation name (used to derive entity_id)                                       |
| mode         | string  | No       | Run mode: `single` (default), `restart`, `queued`, `parallel`                                   |
| max          | integer | No       | Concurrent run limit (min 1, HA default 10). Only applies when mode is `parallel` or `queued`. |

### Helper Tools

ha-mcp provides comprehensive support for all 41 Home Assistant helper types through two consolidated tools.

| Tool            | Description                                                                                                                |
| --------------- | -------------------------------------------------------------------------------------------------------------------------- |
| `manage_helper` | List, create, update, delete, or get details for any helper type (format: natural/json) |
| `helper_action` | Execute runtime actions (toggle, set, increment, start, etc.)                                                              |

#### manage_helper

Universal tool for helper lifecycle management:

| Action        | Description                                                                                                                                                                               |
| ------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `list`        | List all helpers with optional format (natural/json) and verbose mode                                                                                                                     |
| `create`      | Create a new helper (requires `type`, `id`, `name`)                                                                                                                                       |
| `update`      | Update an existing helper (requires `entity_id`); icon works on all types, other fields vary by type                                                                                      |
| `delete`      | Delete an existing helper (requires `entity_id`)                                                                                                                                          |
| `get_details` | Get detailed configuration for any helper type, including a `configuration` block with every stored option/storage field not shown elsewhere (requires `entity_id`; format: natural/json) |

**Supported helper types (41 total):**
- **Input helpers:** `input_boolean`, `input_number`, `input_text`, `input_select`, `input_datetime`, `input_button`
- **Stateful helpers:** `counter`, `timer`, `schedule`
- **Entity grouping:** `group`
- **Template helpers (17 subtypes):** `template_sensor`, `template_binary_sensor`, `template_alarm_control_panel`, `template_button`, `template_cover`, `template_device_tracker`, `template_event`, `template_fan`, `template_image`, `template_light`, `template_lock`, `template_number`, `template_select`, `template_switch`, `template_update`, `template_vacuum`, `template_weather`
- **Advanced helpers:** `threshold`, `derivative`, `integral` (`derivative` and `integral` accept `max_sub_interval`, e.g. `"00:01:00"`, to recalculate while the source is silent; `"none"` removes it)
- **Utility helpers:** `utility_meter`, `min_max`, `statistics`, `trend`, `filter`
- **Random generators:** `random_sensor`, `random_binary_sensor`
- **Time-based:** `tod` (Time of Day)
- **Climate/Environment:** `generic_thermostat`, `generic_hygrostat`
- **Entity converters:** `switch_as_x`

**ID Parameter Behavior:**
- For WebSocket helpers (`input_*`, `counter`, `timer`, `schedule`): The `id` parameter controls the entity ID (e.g., `id="test_bool"` creates `input_boolean.test_bool`), while `name` sets the display name
- For Config Entry Flow helpers (`threshold`, `derivative`, `integral`, `group`, `template_*`, `utility_meter`, `min_max`, `statistics`, `trend`, `random_*`, `filter`, `tod`, `generic_thermostat`, `generic_hygrostat`): Entity ID is derived from `name` (Home Assistant limitation). `switch_as_x` is the exception — HA derives its entity_id from the wrapped source switch, not from `name`; `manage_helper create` resolves the real id via the entity registry instead of predicting it.

#### helper_action

Universal tool for runtime helper operations:

| Action            | Applicable To                                     | Description                     |
| ----------------- | ------------------------------------------------- | ------------------------------- |
| `toggle`          | input_boolean                                     | Toggle on/off                   |
| `set`             | input_number, input_text, input_datetime, counter | Set value                       |
| `increment`       | counter                                           | Increment by step               |
| `decrement`       | counter                                           | Decrement by step               |
| `reset`           | counter, integral                                 | Reset to initial/zero           |
| `calibrate`       | utility_meter                                     | Calibrate utility meter         |
| `start`           | timer                                             | Start timer (optional duration) |
| `pause`           | timer                                             | Pause running timer             |
| `cancel`          | timer                                             | Cancel timer                    |
| `finish`          | timer                                             | Finish immediately              |
| `change`          | timer                                             | Change duration while running   |
| `press`           | input_button                                      | Press/trigger button            |
| `select`          | input_select                                      | Select an option                |
| `set_options`     | input_select                                      | Update available options        |
| `reload`          | schedule, group                                   | Reload from configuration       |
| `add_entities`    | group                                             | Add entities to group           |
| `remove_entities` | group                                             | Remove entities from group      |

### Script Tools

| Tool            | Description                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| --------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `manage_script` | Consolidated script management (actions: list, get, create, update, delete, execute, patch (RFC 6902 JSON Patch + semantic patch); format: natural/json for list/get). `create` is refused when `scripts.yaml` already has the `script_id` as a key (it would overwrite that script), `execute` when the script does not exist, is not loaded or is unavailable. Natural `get` lists top-level `variables`, every action target and the blueprint path and inputs of every blueprint script (from the stored entry when HA expanded it). `update`/`patch` on a blueprint script start from the stored entry and keep `use_blueprint`: adding or changing any top-level key other than `alias`, `description`, `mode`, `max` and `icon` is refused and nothing is written (removing an existing one is allowed; `id` may not be removed or changed, `use_blueprint` may not be removed or set to null; anything inside `use_blueprint` can change), and `update` refuses the `sequence`, `fields` and `variables` arguments; change blueprint inputs with a patch on `/use_blueprint/input/<name>`; patch paths address the stored entry, not the expanded configuration. Condition steps read `condition: ...` with their entity and values; device conditions as `device condition (...)`. |

**Flexible ID Lookup**: For `get`, `update`, and `patch`, the `script_id` parameter accepts multiple formats:
- Entity ID: `script.morning_routine`
- Key in `scripts.yaml` (the entity's `unique_id`): `morning_routine`. It differs from the entity ID once the entity was renamed.
- Alias or friendly name: `morning routine` (case-insensitive partial match). `update`/`patch` refuse with an "ambiguous" error listing candidates if the identifier matches more than one script — use the exact entity_id in that case.

`delete` and `execute` accept an entity_id or the `scripts.yaml` key; neither matches aliases or friendly names.

`update`, `patch` and `delete` write the entry the entity registry names for the script, so renamed scripts work. For these actions and `execute`, a bare id that is the entity of one script and the key of another is refused as "ambiguous": use the full entity_id. A `patch` with `dry_run` says when the real run would be refused because the script is not in `scripts.yaml`. `create` names the new script's entity_id when Home Assistant did not assign `script.<script_id>` (it appends a suffix such as `_2` when another script has that entity_id).

**Key Parameters (create/update):**

| Parameter    | Type    | Required | Description                                                                                     |
| ------------ | ------- | -------- | ----------------------------------------------------------------------------------------------- |
| alias        | string  | Yes      | Human-readable script name (used to derive entity_id)                                          |
| mode         | string  | No       | Run mode: `single` (default), `restart`, `queued`, `parallel`                                   |
| max          | integer | No       | Concurrent run limit (min 1, HA default 10). Only applies when mode is `parallel` or `queued`. |

### Scene Tools

| Tool           | Description                                                                                                             |
| -------------- | ----------------------------------------------------------------------------------------------------------------------- |
| `manage_scene` | Consolidated scene management (actions: list, get, create, update, delete, activate, patch (RFC 6902 JSON Patch + semantic patch); format: natural/json for list/get). `update` is a partial update — it reads the stored config first and only overwrites fields you pass; `entities`, if passed, replaces the whole entity map (use `patch` for a single-entity edit) |

**Flexible ID Lookup**: The `scene_id` parameter accepts multiple formats for all actions:
- Entity ID: `scene.movie_time`
- Friendly name: `movie time` (case-insensitive partial match). `update`/`patch` refuse with an "ambiguous" error listing candidates if the identifier matches more than one scene — use the exact entity_id in that case.

`update` skips the write (and the reload it would trigger) when the merged config is identical to the stored one.

### Media Tools

| Tool              | Description                                |
| ----------------- | ------------------------------------------ |
| `browse_media`    | Browse media sources and libraries         |
| `sign_media_path` | Sign a media path for authenticated access |

`sign_media_path` is classified as a read tool, so it stays available under `read_only` and `*:read` filters. To keep it from minting long-lived or broad token-free URLs there, it enforces two limits and rejects anything else with an error before contacting Home Assistant:

- `expires` must be a whole number from 1 to 300 seconds (default: 30).
- `path` must start with `/api/camera_proxy/` or `/media/`. Absolute URLs, `..` traversal (also percent-encoded), backslashes, control characters and `#` fragments are rejected; a query string such as `?width=640` is allowed.

### Dashboard Tools

| Tool               | Description                                                                        |
| ------------------ | ---------------------------------------------------------------------------------- |
| `manage_dashboard` | Manage Lovelace dashboards - list, get, create, update, delete, save configuration, patch (JSON Patch + semantic patch, e.g. match views by `title`), find (search a string/entity_id across all views and nested cards without fetching the whole config) |

### Template Tools

| Tool              | Description                                                 |
| ----------------- | ----------------------------------------------------------- |
| `render_template` | Render a Jinja2 template using current Home Assistant state |

### Logbook Tools

| Tool          | Description                                                                                       |
| ------------- | ------------------------------------------------------------------------------------------------- |
| `get_logbook` | Get logbook entries (mode: entries, correlation; format: natural/json) with cause-effect analysis |

`get_logbook` parameters:

| Parameter                                | Modes       | Notes                                                                                                         |
| ---------------------------------------- | ----------- | ------------------------------------------------------------------------------------------------------------- |
| `mode`                                   | both        | `entries` (default) or `correlation`; any other value, or a non-string, is an error                           |
| `start_time` / `end_time` / `hours`      | both        | ISO 8601 times (Home Assistant time zone without an offset), or `hours` to look back; default: last 24 h      |
| `entity_id`                              | entries     | Filter by a single entity; exclusive with `entity_ids`                                                        |
| `entity_ids`                             | both        | Entries: filter to these entities (max 100, deduplicated). Correlation: required. Exclusive with `entity_id`  |
| `limit` / `cursor` / `offset`            | entries     | Pagination; a cursor is bound to the time range and the (order-independent) entity set it was issued for      |
| `max_time_delta_seconds`                 | correlation | Maximum gap in seconds for grouping correlated events (default 60)                                            |
| `format`                                 | correlation | `natural` (default) or `json` for the correlation report; entries output is always JSON (value is ignored)    |

`time_range` (both modes) and the group times of the natural correlation report are in the Home Assistant instance's time zone, which `time_range` names: `2026-12-25 13:05 to 2026-12-25 14:05 (Europe/Berlin)`. A time in this form can be passed back as `start_time` or `end_time`. In the hour that repeats when the clocks go back, a time without an offset or abbreviation means the first pass for `start_time` and the second for `end_time`, so the window covers both.

In correlation mode a failed logbook fetch for one entity is reported in a trailing `WARNING` block while the other entities are still analyzed; if every fetch fails the call is an error.

Correlation groups need events from at least 2 distinct entities, so correlation mode needs at least 2 `entity_ids`. With only one (after deduplication), the report has no groups and carries a hint pointing to `mode=entries`: a `hint` field in `json`, and a closing hint sentence in place of the "No correlated events found" text in `natural`.

### Configuration Tools

| Tool              | Description                                                  |
| ----------------- | ------------------------------------------------------------ |
| `validate_config` | Validate Home Assistant configuration.yaml for syntax errors |

### Target Tools

| Tool             | Description                                                                                                                                                                   |
| ---------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `analyze_target` | Analyze targets for automation capabilities (info: triggers, conditions, services, entities, all; format: natural/json; natural lists referenced devices as Name (device_id)) |

### Service Tools

| Tool            | Description                                                                                                                                                                                                                                                                                                                                                                        |
| --------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `call_service`  | Call any Home Assistant service; `target` (HA-standard, e.g. `{"entity_id": "light.kitchen"}`) is merged into `data` and wins on a clash; response-type services via `return_response` (format: natural/json); a service that outlasts the 27 s tool-call budget answers "still running" (not stopped) with the current state of the given `entity_id` targets instead of an error |
| `list_services` | List all available services with descriptions (optional domain filter)                                                                                                                                                                                                                                                                                                             |

### System Tools

| Tool              | Description                                                                                                                                             |
| ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `get_system_info` | Get Home Assistant system configuration (version, timezone, units, etc.) and the running ha-mcp build (`mcp_server`: name, version, commit, build date) |
| `get_datetime`    | Get current date/time in Home Assistant's configured timezone (optional timezone override)                                                              |

### Marketplace Tools

> **Note**: The Marketplace is built into Home Assistant 2026.11+ (Settings → Marketplace) and replaces HACS there. On earlier versions use the HACS tools below.

| Tool                 | Description                                                                                                                                                                                                                                                        |
| -------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `manage_marketplace` | Manage the Home Assistant Marketplace (actions: info, list, get, releases, release_notes, critical, install, uninstall, add_repository, remove_repository, refresh, toggle_beta, set_version, ignore, acknowledge_critical; format: natural/json for read actions) |

**Key Features:**
- **Read actions**: `info`, `list`, `get`, `releases`, `release_notes`, `critical`. `list` sends `category` to Home Assistant; `search`, `installed_only` and `pending_update` are applied client-side
- **Write actions**: `install`, `uninstall`, `add_repository`, `remove_repository`, `refresh`, `toggle_beta`, `set_version`, `ignore`, `acknowledge_critical`
- **Gates the tool never bypasses**: `install` and `add_repository` need the Marketplace warning accepted in the UI (Settings → Marketplace); `add_repository` also needs a GitHub connection. The tool never accepts the warning or connects GitHub itself
- **Replacing built-in integrations**: installing a repository that replaces a built-in integration fails with `replaces_built_in` until re-run with `confirm_replace_built_in=true`. Set it only after the user has agreed to the replacement
- **No Smart Wait**: every Marketplace write command answers only after the work is done, so there is no state to poll
- **Output format**: `format=json` is supported for the read actions

### HACS Tools

> **Note**: Deprecated, for Home Assistant before 2026.11 only: HACS (Home Assistant Community Store) is an optional third-party add-on and these tools only work if HACS is installed. On Home Assistant 2026.11+ HACS is replaced by the Marketplace; use `manage_marketplace`.

| Tool          | Description                                                                                                                                                                                                 |
| ------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `manage_hacs` | Manage HACS repositories (actions: info, list, get, releases, release_notes, critical, download, uninstall, add_repository, remove_repository, refresh, toggle_beta; format: natural/json for read actions) |

**Key Features:**
- **Repository Management**: List installed repositories, check for updates, download/uninstall
- **Custom Repositories**: Add and remove custom GitHub repositories
- **Beta Versions**: Toggle beta version visibility per repository
- **Release Information**: Get release notes and available versions
- **Filters**: Filter by category (integration, plugin, theme, python_script, appdaemon, netdaemon), installed status, or pending updates

### Trace and Blueprint Tools

| Tool               | Description                                                                                          |
| ------------------ | ---------------------------------------------------------------------------------------------------- |
| `manage_trace`     | View automation and script execution traces (actions: list, get, debug; format: natural/json). `list`, `get` and `debug` take `automation_id` (entity id, object id or config id, no alias; an unknown id is an error naming close alias matches) or `entity_id`; `list` then filters to that item, and `debug` takes only automations. `automation_id` and `entity_id` together are accepted when they name the same automation (e.g. a config id and its real entity id), otherwise refused naming what each resolved to. `get` derives `domain` from the prefix (an explicit `domain` must agree) and defaults `run_id` to the newest run — the natural output then starts with `Run ID: <id> (latest)` and json adds `selected_run_id`. Natural `get` ends with a `Steps:` section: one line per executed step in order with its path, type, alias and result (branch taken, condition result with the compared state, called service, wait/delay outcome), changed variables, child run ids and errors; 100 steps per call plus later steps with an error. When steps are left out, the output names the `run_id` and `offset` to continue with; `offset` skips that many recorded steps (natural only, json always holds every step). While a run is still executing, offsets can shift between calls because Home Assistant drops old loop steps, so read again from offset 0 once it has stopped; the output says so. `include_config=false` (get, json) leaves out the stored `config`. Arguments an action does not read (`run_id`, `include_config` and `offset` outside get, `hours` outside debug, `wait` outside list, `domain` on debug) are rejected. `list` supports optional `wait=true` to poll until traces appear — useful immediately after triggering an automation (HA records traces asynchronously). If `entity_id` can't be resolved to HA's internal trace key (`list`/`get`), the response carries a distinct warning instead of the generic "not available yet" message, since retrying or `wait=true` won't help in that case. |
| `manage_blueprint` | Manage blueprints for automations and scripts (actions: list, import; format: natural/json). `import` requires an `https://` URL pointing to a public host — non-https schemes, private/loopback IPs, and link-local addresses (e.g. `169.254.x.x`) are rejected. |

Example of the natural `get` steps (paths are relative to the step they are indented under, option numbers are 0-based as in the path):

```text
Steps:
action/0 if → else
action/1 variables: batt=81, ts_before=2026-12-25T07:51:43+00:00
action/2 choose → default
  choose/0 → false
    conditions/0 state → false
      entity_id/0 light.desk → false (state=off, wanted_state=on)
```

The logbook section of the natural `manage_trace` `debug` report shows date and time in the Home Assistant instance's time zone, which it names once (`Times in Europe/Berlin.`). `format=json` keeps the raw times.

### Update Tools

| Tool            | Description                                                                                                                                                                                                                             |
| --------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `manage_update` | Manage system and add-on updates (actions: list, release_notes, install, skip; pending_only filter; format: natural/json); an install that outlasts the 27 s tool-call budget answers "still running" with the update entity's progress |

Natural `list` output says `Up to date` only for an update entity in state `off`; `unavailable` and `unknown` are shown as they are. With `pending_only=true` it counts the entities in those two states in a closing note, since a pending update could be missing there; `format=json` stays the plain list.

### Todo Tools

| Tool          | Description                                                                                                                               |
| ------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| `manage_todo` | Manage todo and shopping lists (actions: list, get_items, add_item, update_item, remove_item; status_filter; format: natural/json)      |

### Calendar Tools

| Tool               | Description                                                                                                                           |
| ------------------ | ------------------------------------------------------------------------------------------------------------------------------------- |
| `manage_calendar`  | Manage calendars and events (actions: list, get_events, create_event, delete_event; supports date and datetime formats)              |

### Camera Tools

| Tool             | Description                                                                                      |
| ---------------- | ------------------------------------------------------------------------------------------------ |
| `manage_camera`  | Access camera snapshots and streams (actions: snapshot returns image, stream returns URL)        |

### System Log Tools

| Tool                 | Description                                                                                                                                                                           |
| -------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `manage_system_log`  | Read or clear the Home Assistant system log ring buffer (actions: list, clear). Supports level/integration/limit/include_exception/format filters. Uses `system_log/list` WebSocket command. |

**Actions:**

| Action  | Access | Description                                          | Key params                                              |
| ------- | ------ | ---------------------------------------------------- | ------------------------------------------------------- |
| `list`  | read   | Fetch recent WARNING/ERROR entries (~50 max by default) | `level`, `integration`, `limit`, `include_exception`, `format` |
| `clear` | write  | Empty the in-memory ring buffer                      | —                                                       |

### Repair Tools

| Tool             | Description                                                                                                                                                                                    |
| ---------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `manage_repairs` | List Home Assistant repair issues (Settings > Repairs) with readable title and description in the instance's language (action: list; read-only). Uses `repairs/list_issues` WebSocket command. |

**Actions:**

| Action | Access | Description                                              | Key params                                                               |
| ------ | ------ | -------------------------------------------------------- | ------------------------------------------------------------------------ |
| `list` | read   | List open repair issues, most severe first, newest first | `domain`, `severity`, `include_ignored`, `include_description`, `format` |

`domain` matches the reporting integration or the one the issue is about. Ignored issues are only counted unless `include_ignored=true`. If the texts cannot be loaded, the issues are still listed with their translation keys and a note. Home Assistant leaves out issues whose config entry is disabled, so an issue that is no longer listed is not always fixed.

### Statistics Tools

| Tool                 | Description                                                                                                                                    |
| -------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------- |
| `manage_statistics`  | List, validate, or clear recorder long-term statistics (orphaned statistic ids after entity removal). Uses `recorder/list_statistic_ids`, `recorder/validate_statistics`, and `recorder/clear_statistics` WebSocket commands. |

**Actions:**

| Action     | Access | Description                                                                             | Key params                              |
| ---------- | ------ | --------------------------------------------------------------------------------------- | ---------------------------------------- |
| `list`     | read   | Enumerate known statistic ids incl. orphaned ones (Developer Tools → Statistics basis) | `statistic_type` (mean/sum), `limit` (default 100, 0 = unlimited, capped at 1000), `offset`, `cursor`, `format` |
| `validate` | read   | Validation issue list per statistic id; issue type `no_state` = orphaned statistic     | `limit` (default 100, 0 = unlimited, capped at 1000), `offset`, `cursor`, `format` |
| `clear`    | write  | Permanently remove statistics data + metadata for the given ids                        | `statistic_ids` (required array), `dry_run` |

Note: `clear` is a write action but is **not** matched by a `manage_*:delete` tool-filter pattern (the action name is `clear`, not `delete`) — block it explicitly via `manage_statistics:clear` if a filter policy needs to exclude it. `clear` cross-checks requested ids against the recorder's known ids and reports which were actually cleared vs. skipped as not present; pass `dry_run: true` to preview that split without purging anything. `dry_run` must be a real boolean — a stringified `"true"` is rejected rather than silently treated as `false`, since it is the only thing standing between a preview and an irreversible purge. An id that doesn't match HA's statistic_id shape no longer hard-fails the whole `clear` call by itself: it is reported back as "not a recognizable statistic id (skipped)" alongside ids the recorder doesn't know, as long as at least one requested id is well-formed.

`list`/`validate` responses include `next_cursor` when more results exist beyond the current page (JSON format); pass it back as `cursor` on the next call to page through a large result set. `limit=0` (unlimited) is not explicit pagination: an unlimited `format=json` read over the size limit falls back to natural (see [JSON size fallback](#json-size-fallback)).

### Guidance Tools

| Tool        | Actions    | Description                                                                                                                                                                                  |
| ----------- | ---------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `get_skill` | list, read | Retrieve embedded skill guidance topics. `action=list` shows all available skills; `action=read` with `skill=<slug>` fetches full guidance. Fallback for tool-only clients; resource-aware clients use `skill://ha-mcp/*` resources. |

## Guidance Resources (`skill://`)

ha-mcp exposes 7 embedded guidance documents as MCP resources under the `skill://ha-mcp/` URI prefix.
Resource-aware clients (Claude Desktop, Cline, etc.) can discover them via `resources/list` and fetch with `resources/read`.
Tool-only clients (claude.ai web) can use `get_skill` instead.

| URI                                    | Topic                | Covers                                                      |
| -------------------------------------- | -------------------- | ----------------------------------------------------------- |
| `skill://ha-mcp/format-selection`      | Format Selection     | When to use natural vs. json format                         |
| `skill://ha-mcp/automation-patterns`   | Automation Patterns  | Modes, trigger IDs, motion+timer, conditions vs. templates  |
| `skill://ha-mcp/template-resilience`   | Template Resilience  | has_value() guards, unavailable handling, render_template   |
| `skill://ha-mcp/helper-selection`      | Helper Selection     | 41-type decision matrix; id vs. name rules                  |
| `skill://ha-mcp/dashboard-safety`      | Dashboard Safety     | Backup-first, truncation risk, patch workflow               |
| `skill://ha-mcp/entity-renaming`       | Entity Renaming      | Safe rename workflow, slugify traps, area/label modes       |
| `skill://ha-mcp/debugging-workflow`    | Debugging Workflow   | Logbook correlation, trace inspection, system log triage    |

## Output Formats

Most tools support two output formats via the `format` parameter:

- **`natural` (default)**: LLM-optimized natural language output for better readability and reduced token usage
  - Example: `"Living Room Light is on at 80% brightness. Changed 2h ago."`

- **`json`**: Structured JSON output for programmatic access. Read and list actions return one compact JSON document (no indentation, no prose before or after it) as the first text block, so it parses as-is; a warning about a degraded success (e.g. a dashboard created without its default layout, a `call_service` state change not confirmed in time) follows as a separate `WARNING: ...` text block. Most write actions answer in text whatever the format. Every tool's `format` description names the size limit below.
  - Example: `{"entity_id":"light.living_room","state":"on","attributes":{"brightness":204,...}}`

**Tools with format support**: `analyze_entity`, `analyze_target`, `call_service` (with `format=json` an ordinary call reports confirmed state changes as a `state_changes` field, `[{"entity_id", "old_state", "new_state"}]`; response-type payloads are complete in JSON; natural output is bounded with an overflow note), `find_references`, `get_entity_dependencies`, `get_logbook`, `get_registry`, `get_state`, `manage_area`, `manage_automation`, `manage_blueprint`, `manage_calendar`, `manage_camera`, `manage_config_entry`, `manage_dashboard`, `manage_device`, `manage_entity`, `manage_floor`, `manage_hacs`, `manage_helper`, `manage_label`, `manage_marketplace`, `manage_person`, `manage_repairs`, `manage_scene`, `manage_script`, `manage_statistics`, `manage_system_log`, `manage_tag`, `manage_todo`, `manage_trace`, `manage_update`, `manage_zone`, `query_devices`, `query_entities`

### JSON size fallback

A `format=json` response larger than `HA_MCP_MAX_JSON_RESPONSE_BYTES` (default 20480 bytes, `0` disables the check) is handled by the server, so a large JSON read does not flood the client's context:

- **Unpaginated read**: the server reruns the call in `format=natural` and prepends a note starting `[Note: Response was too large for format=json ...]`. The result carries `_meta["ha-mcp/format_fallback"]` (`requested_format`, `returned_format`, `json_bytes`, `limit_bytes`).
- **`limit>0` or `cursor`**: always returns JSON, since the caller asked for a page. The page shrinks to the items that fit the limit (`count` can be below `limit`, `has_more: true`); follow `next_cursor`, which keeps the requested `limit`. Only a single item larger than the limit is returned oversized (reason `paginated`). `offset` alone does not count; pass an explicit `limit` with `offset` to keep JSON.
- **Writes and `return_response`**: never rerun, because a rerun would repeat side effects. The oversized JSON is returned as-is.
- **Oversized JSON that is kept** (paginated, write, `return_response`, a failed natural rerun, or a read with no natural format) carries `_meta["ha-mcp/response_size"]` with `bytes`, `limit_bytes`, `over_limit` and `reason` (`paginated`, `write_action`, `return_response`, `natural_rerun_failed` or `no_natural_format`).
- **JSON-only reads**: a read that only answers in JSON (e.g. `manage_dashboard get`) keeps its JSON, tagged `no_natural_format`.
- Responses of exactly the limit or less, and error results, are never touched.

## Argument validation

The server checks every tool call's argument names and values against the tool's input schema, and the multi-mode tools additionally check that each argument applies to the selected mode. A bad call fails with an error result (`isError: true`) instead of silently dropping the argument:

- **Unknown argument names** are rejected with an error that lists the valid names, e.g. `unknown argument(s) "entity_idz" for tool "get_logbook"; valid arguments: cursor, end_time, entity_id, ...`. At most 10 offending names are echoed, each cut to 64 characters.
- **Arguments of another mode or type** are rejected, e.g. `argument(s) not applicable to mode=correlation: limit (only for mode=entries).`. This applies to `get_logbook` (`mode`), `query_entities` (`mode`) and `get_registry` (`type`). The `mode`/`type` selector itself must be a valid string; an unknown or non-string value is an error.
- **Absent placeholders**: `null`, `""` and `[]` count as "not supplied" and are never rejected. `0` and `false` are real values, so a client that sends typed defaults (`limit: 0`, `include_disabled: false`) to a mode that ignores them is rejected - omit the argument instead.
- **`format` and `verbose`** are output options and are never rejected as inapplicable to the active mode. Like any other argument, `format` must still be one of its listed values (`natural` or `json`).
- **Wrong-typed or out-of-enum values** are rejected before the handler runs, naming the argument, what it must be and what was received, e.g. `invalid argument(s) for tool "get_logbook": argument "limit" must be an integer, got string "many"` or `argument "mode" must be one of: entries, correlation; got "bogus"`. Only what cannot be coerced is rejected: a numeric string for an `integer`/`number`, a number for a `string` and `yes`/`no`/`on`/`off`/`1`/`0` for a `boolean` are not rejected by the server (a handler that reads the value with a plain type assertion may still ignore it), and `null`, `""` and `[]` count as not supplied. Up to 10 violations are listed, and received strings are cut to 64 characters. Array elements, object contents and ranges are not checked by the server; each handler validates what it reads and returns its own error. A few arguments that take several shapes (`manage_helper`'s `initial` and `window_size`, the template helper action arguments and `analyze_target`'s four target lists) are not type-checked centrally. `analyze_target` accepts a bare string for `entity_id`, `device_id`, `area_id` and `label_id` and treats it as a one-element list; a non-string element or a non-boolean `expand_group` is an error.

Pagination: `query_entities` (modes `current`, `statistics`), `get_registry` (types `entities`, `devices`), `get_logbook` (mode `entries`), `manage_automation` (`list`) and `manage_statistics` (`list`, `validate`) accept `offset` (number of results to skip) as an alternative to `cursor`. With `format=json`, `limit>0` or `cursor` always returns JSON; `offset` alone does not count as explicit pagination, so pass an explicit `limit` with `offset` to keep JSON (see [JSON size fallback](#json-size-fallback)). `get_registry` `type=devices` natural output lists every device as Name (device_id) (name_by_user first); narrow with `area_id`/`manufacturer`/`model` or `limit`. Natural entity lists show `Name (entity_id)` and stop at 200 entries in `type=all` and in `type=entities` without a `limit` (followed by an `... and N more` line); counts always cover all entries, so page with `limit` and `offset` (or `cursor`) for the rest.

## Example Requests

### Query All Entity States

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "tools/call",
  "params": {
    "name": "query_entities",
    "arguments": {
      "mode": "current"
    }
  }
}
```

### Get Single Entity State

```json
{
  "jsonrpc": "2.0",
  "id": 2,
  "method": "tools/call",
  "params": {
    "name": "get_state",
    "arguments": {
      "entity_id": "light.living_room"
    }
  }
}
```

### Query Registry

```json
{
  "jsonrpc": "2.0",
  "id": 3,
  "method": "tools/call",
  "params": {
    "name": "get_registry",
    "arguments": {
      "type": "entities",
      "domain": "light"
    }
  }
}
```

### Browse Media

```json
{
  "jsonrpc": "2.0",
  "id": 4,
  "method": "tools/call",
  "params": {
    "name": "browse_media",
    "arguments": {
      "media_content_id": "media-source://media_source"
    }
  }
}
```

### Get Statistics

```json
{
  "jsonrpc": "2.0",
  "id": 5,
  "method": "tools/call",
  "params": {
    "name": "query_entities",
    "arguments": {
      "mode": "statistics",
      "statistic_ids": ["sensor.temperature", "sensor.humidity"],
      "period": "day",
      "start_time": "2026-02-01T00:00:00Z",
      "end_time": "2026-03-01T00:00:00Z"
    }
  }
}
```

- The time range takes the same arguments as `mode=history`: `start_time`/`end_time` (RFC 3339) or `hours` (a positive number). Without them it is the last 24 hours, so set a range for `period` `day`, `week` or `month`. A range whose start is not before its end is refused.
- Long-term statistics outlive the recorder history (`purge_keep_days`, default 10 days). `period=5minute` data does not: it is purged with the history.
- Natural output names the range in the Home Assistant instance's time zone and lists requested ids without data in it. Without `limit` it shows the newest 50 rows per id and says how many are hidden; with `limit` it shows the whole page.
- `format=json` with `limit` or `cursor` returns `{"items", "time_range", "pagination"}`; without them it is a plain array of rows.
- A `cursor` is only valid with the same ids, period and time arguments. Page with `start_time` and `end_time`: a relative range (`hours` or the default) moves on between two calls, which can shift the rows. Rows follow the order of `statistic_ids`.
- Every element of `statistic_ids` must be a non-empty string; an invalid one is refused and named.

### Unavailable and Unknown States

Natural output of `get_state` and `query_entities` shows `unavailable` and `unknown` as they are (`is unavailable`, `is unknown`) for every domain, and list summaries count the two separately.

### Get History for Several Entities

`entity_ids` is the multi-entity alternative to `entity_id` (supplying both is an error). The output has one section per entity in request order; `state` and `limit` apply to each entity separately. With `format=json` the result is one JSON document: a single entity returns one `{"entity_id", "entries", "total_count", "not_found"}` object, several entities return an array of these objects. `total_count` is the entity's row count after `state` and before the `limit` cut (always present); `not_found: true` appears only for an entity Home Assistant does not know.

```json
{
  "jsonrpc": "2.0",
  "id": 6,
  "method": "tools/call",
  "params": {
    "name": "query_entities",
    "arguments": {
      "mode": "history",
      "entity_ids": ["climate.bedroom", "sensor.bedroom_temperature"],
      "hours": 6
    }
  }
}
```

Natural history output shows times in the Home Assistant instance's time zone and names it once in the first line (`Times in Europe/Berlin.`); if the zone cannot be read, times are in UTC and labeled so. A time in the hour that repeats when the clocks go back carries its abbreviation (`02:30 CEST`, `02:30 CET`), also in `get_logbook`. `format=json` timestamps carry their offset (`verbose=true` returns raw rows with Unix seconds in `lc`/`lu`).

### Get Attribute Changes

The state column never shows an attribute-only change (a thermostat's `preset_mode` flipping while the state stays `heat`). `attribute=<name>` reports that attribute's changes instead of state rows: the value at the start of the range, then one `old → new` row per change, stamped with the time the change was written (not the last state change).

- It asks HA for every state update, so it works for any domain. Without it HA keeps attribute-only updates only for `climate`, `device_tracker`, `humidifier`, `thermostat` and `water_heater`.
- `limit` counts changes (default 50, newest kept, with a "Showing N of M" notice). A truncated list drops the start row; its first change carries the value before it as `old`.
- `format=json` returns one JSON document: a `{"entity_id", "changes", "total_count", "not_found", "attribute_missing"}` object for one entity, an array of these objects for several. `changes` holds `{"at", "start", "old", "new"}` rows, `total_count` counts the changes without the start row before the `limit` cut, `not_found: true` marks an unknown entity and `attribute_missing: true` an entity whose rows never carry the attribute; `old`/`new` are omitted when the attribute was absent, maps and lists are rendered as compact JSON cut to 80 characters.
- An attribute that never appears in the range is reported as a note, not an error. It may not exist on the entity, or HA's recorder may not store it: integrations exclude some attributes from history (an `input_number`'s `min`/`max`/`step`/`mode`, a climate's `preset_modes`/`hvac_modes`), and those can never be reported. `attribute` cannot be combined with `state`.
- The logbook cannot answer this: HA's logbook only records changes of the state value, so `get_logbook` never lists attribute-only changes.

```json
{
  "jsonrpc": "2.0",
  "id": 7,
  "method": "tools/call",
  "params": {
    "name": "query_entities",
    "arguments": {
      "mode": "history",
      "entity_id": "climate.bedroom",
      "attribute": "preset_mode",
      "hours": 24
    }
  }
}
```

### Call a Service

Regular service calls can target entities through `data`. For HA response-type services, set `return_response` to `true`; the JSON result contains the complete service payload, while natural output is bounded with an overflow note, and no state-change polling runs.

```json
{
  "jsonrpc": "2.0",
  "id": 6,
  "method": "tools/call",
  "params": {
    "name": "call_service",
    "arguments": {
      "domain": "weather",
      "service": "get_forecasts",
      "data": {
        "entity_id": "weather.home",
        "type": "daily"
      },
      "return_response": true,
      "format": "json"
    }
  }
}
```

For a regular mutation, omit `return_response` (or set it to `false`):

```json
{
  "jsonrpc": "2.0",
  "id": 7,
  "method": "tools/call",
  "params": {
    "name": "call_service",
    "arguments": {
      "domain": "light",
      "service": "turn_on",
      "data": {
        "entity_id": "light.living_room",
        "brightness": 255
      }
    }
  }
}
```

### Create an Automation

```json
{
  "jsonrpc": "2.0",
  "id": 7,
  "method": "tools/call",
  "params": {
    "name": "manage_automation",
    "arguments": {
      "action": "create",
      "alias": "Turn on lights at sunset",
      "trigger": [
        {
          "platform": "sun",
          "event": "sunset"
        }
      ],
      "automation_action": [
        {
          "service": "light.turn_on",
          "target": {
            "entity_id": "light.living_room"
          }
        }
      ]
    }
  }
}
```
