# Review guidelines

Write findings in English. This is a public MCP server that controls real homes.

## Focus on

- Writes that hit the wrong object, or change more than was asked.
- Patches must be atomic: if one operation fails, nothing is modified.
- Bypasses of read-only mode, tool filters or the endpoint token.
- Tokens or secrets in logs, errors or tool output.
- Tool output that misleads an LLM: unavailable shown as off, silent truncation, times without a
  timezone.
- New mutations that do not invalidate the matching cache.
- Startup, `ha-mcp config` and the docs disagree.

## Do not report

- Style, function length, repeated strings, coverage: CI checks these.
- Smart Wait timeouts that only add a warning: intended.
- `/health` without a token: intended.
- Refactoring wishes, or edge cases without a concrete trigger.

## Severity

- High: wrong device or config changed, access control bypassed, secret leaked.
- Medium: wrong or misleading tool result.
- Low: docs and wording.
