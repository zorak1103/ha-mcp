> [README](../README.md) | [Configuration](configuration.md) | [Tools](tools.md) | [Access Control](access-control.md) | [Architecture](architecture.md) | [Troubleshooting](troubleshooting.md) | [Feature Comparison](feature-comparison.md) | [Integration Tests](integration-tests.md)

# Troubleshooting

## WebSocket Connection Issues

1. **Verify Home Assistant URL**: Ensure the URL is accessible from where ha-mcp runs
2. **Check Token**: Verify the token is valid and not expired
3. **WebSocket Support**: Ensure Home Assistant allows WebSocket connections (default enabled)
4. **Proxy Configuration**: If using a reverse proxy, ensure WebSocket upgrade is allowed
5. **Firewall**: Ensure port 8123 (HA) and 8080 (MCP) are accessible

## Connection States

ha-mcp includes automatic reconnection with exponential backoff:

- **Initial connection**: Establishes WebSocket and authenticates
- **Disconnection**: Automatic reconnect attempts (1s, 2s, 4s, ... up to 60s)
- **Health monitoring**: Periodic ping to detect connection issues

## Debug Mode

Enable debug logging for more detailed output:

```bash
# Via environment variable
export HA_MCP_LOG_LEVEL=debug
ha-mcp

# Or in config.yaml
# logging:
#   level: "debug"
```

Debug logs show:
- WebSocket connection state changes
- Message IDs and responses
- Reconnection attempts
- Authentication flow

## Common Errors

| Error                                                 | Solution                                                                                                                                                                                                                                                                                                                                          |
| ----------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `connection refused`                                  | Check if Home Assistant is running and accessible                                                                                                                                                                                                                                                                                                 |
| `401 unauthorized`                                    | Token is invalid or expired, create a new one                                                                                                                                                                                                                                                                                                     |
| `missing or invalid X-HA-MCP-Token header`            | The server uses an endpoint token (`HA_MCP_AUTH_TOKEN`); send it in the `X-HA-MCP-Token` header                                                                                                                                                                                                                                                   |
| `websocket: bad handshake`                            | Check URL format and proxy WebSocket support                                                                                                                                                                                                                                                                                                      |
| `auth_invalid`                                        | Token authentication failed, verify token                                                                                                                                                                                                                                                                                                         |
| `entity not found`                                    | Verify the entity_id exists in Home Assistant                                                                                                                                                                                                                                                                                                     |
| `connection closed`                                   | Network issue, ha-mcp will auto-reconnect                                                                                                                                                                                                                                                                                                         |
| Empty reply / `ECONNRESET` on a long tool call        | Fixed in the next release after v2026.11.1: every `tools/call` runs under a 27 s budget that covers connection setup and the handler, and tools honor it, replying with a result or a time-budget note before the 30 s write timeout. On older versions a write was probably applied: check the current state (e.g. `action=get`) before retrying |
| Reply says a service call is "still running"          | A service (e.g. `manage_update install`, a long `call_service`) outlasted the 27 s budget. The call was sent and is not stopped: Home Assistant keeps running it. Watch the update entity's `in_progress`/`update_percentage` (`get_state`), the targets' states or `get_logbook`; do not repeat the call                                         |
| `outcome unknown` after an automation or script write | Home Assistant did not confirm the write, so it may or may not have been applied. Check with `manage_automation action=get` or `manage_script action=get` before retrying; `get` shows the change only after Home Assistant has reloaded the domain, which can take several seconds, so re-check after a short wait                               |
| `had not finished reloading` warning                  | The automation or script was saved, but Home Assistant had not made the new config live within the time budget. It reloads it after every save on its own; check again shortly with `manage_automation action=get` or `manage_script action=get`                                                                                                  |
| `could not load the new config` warning               | The automation or script was saved, but Home Assistant rejected the config and it is unavailable. The Home Assistant log names the validation error; fix the config and save it again                                                                                                                                                             |
| `only reorders keys` warning                          | The automation or script was saved, but the change only reorders keys. Home Assistant ignores key order when it decides whether to replace a running automation (after a save and on `automation.reload`) or script, so the previous order keeps running until Home Assistant restarts                                                            |
