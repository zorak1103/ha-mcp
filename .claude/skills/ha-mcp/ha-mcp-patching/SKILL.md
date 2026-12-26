---
name: ha-mcp-patching
description: "Use when editing an existing automation, script, scene, or dashboard with `action: patch`. Examples: \"add a trigger\", \"replace a dashboard card\", \"remove a condition\", \"change automation mode\", \"add delay to trigger\"."
---

# ha-mcp Patching (JSON Patch + Semantic Patch)

Applies to: `manage_automation`, `manage_script`, `manage_scene`, `manage_dashboard`.

## When to Patch vs. Update

- **Patch**: changing 1-3 fields, modifying array elements (triggers/conditions/actions/views), adding/removing items. Atomic — all ops succeed or none apply.
- **Update**: rewriting the whole config (major restructure, >5 field changes, or replacing the full action sequence).

## Pre-flight

<EXTREMELY-IMPORTANT>
Always call `manage_*:get` before patching. `list` does not populate the Config field. Without the full config as reference, your ops have no verified base and may target stale indexes.
</EXTREMELY-IMPORTANT>

## Standard Ops (RFC 6902 — path-based)

Use `path` as a JSON Pointer (forward-slash syntax). Mutually exclusive with `match`.

| Op        | Effect                                   | Example path                  |
| --------- | ---------------------------------------- | ----------------------------- |
| `replace` | Overwrite a field                        | `/mode`, `/alias`             |
| `add`     | Insert or append                         | `/actions/-` (append to end)  |
| `remove`  | Delete element or field                  | `/conditions/0`               |
| `test`    | Assert value (fail if mismatch)          | `/alias`                      |
| `move`    | Move element (path → to)                | `/triggers/0` → `/triggers/2` |
| `copy`    | Copy element (path → to)                | `/actions/0` → `/actions/-`   |

```json
[
  {"op": "replace", "path": "/mode", "value": "queued"},
  {"op": "add", "path": "/actions/-", "value": {"service": "notify.mobile_app", "data": {"message": "Done"}}},
  {"op": "remove", "path": "/conditions/0"}
]
```

## Semantic Ops (property-addressed)

Use when array indexes are unreliable — re-ordered, unknown position, or after a previous remove in the same call. Mutually exclusive with `path`.

| Field         | Purpose                                                                      |
| ------------- | ---------------------------------------------------------------------------- |
| `match`       | Key-value pairs identifying the target element(s) in the section             |
| `section`     | Array to search: `triggers`, `conditions`, `actions`, `sequence`, `views`, … Recurses into nested arrays/objects within it — not just the section's direct elements. |
| `field`       | Field within the matched element; omit for `remove` (deletes whole element)  |
| `match_index` | 0-based index when multiple elements match (default: first match)            |

<EXTREMELY-IMPORTANT>
`match`+`section` without `match_index` resolves to **every** matching element,
including ones nested arbitrarily deep below `section` (a `replace`/`remove` is
not scoped to the top-level array only). If your match criteria could plausibly
hit more than one element — e.g. the same `entity_id` used at both a top level
action and inside a nested `choose`/`if` block, or the same card type reused
across dashboard views — run with `dry_run: true` first and check how many
resolved paths come back before submitting for real.
</EXTREMELY-IMPORTANT>

```json
[
  {
    "op": "add",
    "match": {"entity_id": "binary_sensor.motion", "to": "on"},
    "section": "triggers",
    "field": "for",
    "value": "00:02:00"
  }
]
```

## Nested Action Structures

`section` in Semantic Ops recurses into nested arrays/objects — a `match`
inside a `choose`/`if`/`repeat` action block, or a dashboard card/chip nested several
levels below `views`, is found the same way a top-level element is; you no longer need
a `path` op just to reach it. A standard `path` op is still useful when you need to
target one specific occurrence deterministically (e.g. disambiguating without relying
on `match_index`), and the nesting shown below is easy to get wrong when writing one by hand:

| Block    | Structure                                                        | Example path                       |
| -------- | ----------------------------------------------------------------- | ----------------------------------- |
| `choose` | `conditions`/`sequence` are children **inside each choose option** | `/actions/0/choose/0/sequence/-`   |
| `choose` | `default` is a **sibling of `choose`**, not inside an option       | `/actions/0/default/-`             |
| `if`     | `then`/`else` are **siblings of `if`**, NOT nested inside it       | `/actions/0/then/-`, `/actions/0/else/-` |
| `repeat` | `sequence` is a child of `repeat`                                  | `/actions/0/repeat/sequence/-`     |

<EXTREMELY-IMPORTANT>
`then`/`else` are siblings of `if` at the same level — they are NOT inside the `if` array.
`/actions/0/if/0/then/0` is wrong; the correct path is `/actions/0/then/0`.
</EXTREMELY-IMPORTANT>

If a path op fails with "key not found", the error now reports the prefix it actually
navigated (not your full submitted path) plus a hint when the missing key is one of
`then`/`else`/`sequence`/`default` — use that prefix + `get` output to find the right sibling.

## Worked Snippets

**Replace automation mode:**
```json
[{"op": "replace", "path": "/mode", "value": "queued"}]
```

**Append a new action:**
```json
[{"op": "add", "path": "/actions/-", "value": {"service": "light.turn_on", "target": {"entity_id": "light.living_room"}}}]
```

**Add `for:` delay to a trigger matched by entity_id:**
```json
[{"op": "add", "match": {"entity_id": "binary_sensor.door"}, "section": "triggers", "field": "for", "value": "00:05:00"}]
```

**Remove a condition by match (no `field` = delete whole element):**
```json
[{"op": "remove", "match": {"condition": "state", "entity_id": "input_boolean.guest_mode"}, "section": "conditions"}]
```

**Replace a dashboard view's cards by title:**
```json
[{"op": "replace", "match": {"title": "Weather"}, "section": "views", "field": "cards", "value": []}]
```

**Bulk-replace entity_id across actions:**
```json
[{"op": "replace", "match": {"entity_id": "light.old"}, "section": "actions", "field": "entity_id", "value": "light.new"}]
```

**Replace an entity nested inside a dashboard card/chip (recursive match):**
```json
[{"op": "replace", "match": {"content": "Example", "entity": "device_tracker.example_phone"}, "section": "views", "field": "entity", "value": "device_tracker.example_phone_new"}]
```

## Dry Run

Pass `dry_run: true` to preview a patch without saving. The result is a compact diff —
each affected path with its truncated before/after value — not the entire patched config,
so it stays small even for a large dashboard.

## Atomicity & Ordering

- All operations run as a unit — first failure rolls back all changes.
- Semantic `remove` ops are automatically ordered so nested matches are removed before
  their ancestors, and siblings within the same array are removed highest-index-first —
  safe to submit multiple removes (including nested ones) without index shifting.
- For standard `path`-based removes, sort descending manually when issuing multiple removes in one call.

## Key Order (automations and scripts)

- A patch keeps the existing key order of the config, including `variables` (HA renders them
  top to bottom, so a later entry may reference an earlier one but not the reverse).
- New keys added by `add` go **last** in their object; to place one earlier, `replace` the
  whole parent object (e.g. `/variables`) with the keys in the order you need.
- A `replace` value keeps the key order you send it in.
- Re-sending identical content in a different key order is a real change and is written
  (it is how an automation sorted by an older build is repaired). Unchanged content is still
  skipped as a no-op.
- Dashboards and scenes are not covered; their key order is cosmetic.

## Blueprint Entries (automations and scripts)

An automation or script that uses a blueprint is stored as `use_blueprint` plus a few own keys; `get` shows its blueprint path and inputs, but the expanded configuration it also returns is not what a write changes.

- A patch on such an entry applies to the **stored entry**, not to the expanded config: use `/alias` or `/use_blueprint/input/<name>`, never `/triggers/0` or `/actions/0` (scripts: `/sequence/0`).
- Change a blueprint input with `{"op": "replace", "path": "/use_blueprint/input/<name>", "value": ...}`.
- Allowed top-level keys: `alias`, `description`, `mode`, `max` (scripts also `icon`), plus anything inside `use_blueprint`. Adding or changing any other top-level key is refused and nothing is written; removing an existing one is allowed. `id` may not be removed or changed, and `use_blueprint` may not be removed or set to null. To change the structure, edit the blueprint itself.
- `update` on such an entry refuses `trigger`, `condition`, `action`, `automation_action`, `variables` (scripts: `sequence`, `fields`, `variables`).

## Trigger Shapes

HA stores two trigger shapes, and `get` returns whichever one is stored, unchanged.

Legacy types (`state`, `numeric_state`, `time`, `sun`, `event`, `template`, ...) take **flat keys**.
Intent "state to on for 15 minutes":
```json
{"trigger": "state", "entity_id": "binary_sensor.washer_running", "to": "on", "for": "00:15:00"}
```

Purpose-specific triggers (e.g. `power.crossed_threshold`) take `trigger` + `target` + `options`.
Intent "fire after 15 minutes below 2 W". Copy `options` keys from an existing trigger of that type; the ones shown are illustrative.
```json
{"trigger": "power.crossed_threshold", "target": {"entity_id": "sensor.washer_power"}, "options": {"threshold": {"type": "below", "value": {"number": 2}}, "for": {"minutes": 15}}}
```

Rule: match the shape of the trigger type you are writing, not the neighbor you copied from. Adding
`options` or `target` to a legacy trigger fails with `not a valid option at 'triggers[N].options'`
(or `'triggers[N].target'`; older Home Assistant versions report the bare key `'options'`/`'target'`).
Fix: move the contents of `options` (e.g. `for`) and the `entity_id` from `target` to the trigger's top level.
The tool appends a hint to this error.

## Anti-Patterns

| Instead of…                                                                        | Do this                                                |
| ---------------------------------------------------------------------------------- | ------------------------------------------------------ |
| Full `update` to change 1-2 fields                                                 | `patch` with `replace` ops on those fields             |
| Using `path` index after a remove in the same call                                 | Use semantic `match` to address elements by property   |
| Patching without calling `get` first                                               | Always `get` first — `list` does not populate Config   |
| Using both `match` and `path` in the same op                                       | They are mutually exclusive — pick one per op          |
| Copying a purpose-specific trigger's `target`/`options` onto a state trigger       | Use flat `entity_id`/`for` for legacy types            |

## Source for Maintenance

`internal/jsonpatch/`, `internal/handlers/patch_semantic.go`, `docs/agents/tool-behaviors.md` section "JSON Patch (RFC 6902) + Semantic Patch".
