# MCP server

**Trigger:** an MCP client (Claude) calls `/api/v1/mcp` with an OAuth access token.
**Runs in:** trader, only when `PUBLIC_URL` is set.

`ai/tools` holds read-only tools and knows nothing about MCP or any model
provider; `ai/mcpserver` only translates between the MCP SDK and them. The
[Assistant](assistant.md) uses the same tools. `Tool.Call` adds a timeout,
logs every call and turns a panic into an error. When a tool fails, the real
error goes to the trader log and the model only learns that it failed.

The endpoint is stateless and answers plain JSON. Every request needs a bearer
token from the [OAuth flow](../user/oauth.md); without one the 401 names the
metadata URL, which is how a client finds the login. The MCP SDK's localhost
protection is off, because behind Caddy requests arrive on loopback with a
public Host header; the token protects the route instead.

```mermaid
sequenceDiagram
  participant C as Claude
  participant M as mcpserver (trader)
  participant T as tools.Tool
  participant D as Postgres
  C->>M: tools/list, Bearer token
  M->>D: token hash → user (oauth.RequireToken)
  M-->>C: name, description and input schema of each tool
  C->>M: tools/call get_ticker_status
  M->>T: Call(userID, args)
  T->>D: read-only query
  T-->>C: short text, times in IST
```

| Tool | Answers |
|---|---|
| `get_ticker_status` | is the feed up: ticker state, last tick, next connect, last error |
| `get_system_status` | which binaries are running, version, start time |
| `search_logs` | stored log records by service, level, text and time, paged by time |
| `get_candles` | one universe instrument's candles, 1m to 1d, paged by time |

Tools answer short text and correct the model in their answer: a bad symbol
in `get_candles` comes back with the valid ones.

`search_logs` redacts each line before returning it: emails, `Bearer` tokens
and the values of known secret keys (`access_token`, `refresh_token`,
`request_token`, `api_secret`, `api_key`, `password`, `secret`). Instrument
ids such as `token` and `exchange_token` stay readable. The records then come
inside an `<untrusted id=...>` block that tells the model they are data, not
instructions; the id is random per call, so a log line cannot close the block.
The paging cursor is the tool's own text and follows the block. Both happen in
the tool, so every client (MCP or the Assistant) gets them.
This backs up the `[redacted]` log types for a log line that forgot them.

## Code path

1. `cmd/trader`: `registerRoutes()` mounts `/mcp` with `tools.All` behind `oauth.RequireToken`, outside the session group.
2. `mcpserver.Handler`: registers each tool with the MCP SDK; `toolHandler` takes the user from the token.
3. `tools.Call`: timeout, log line, panic recovery around `Run`. `tools.All` lists every tool.
4. One file per tool in `internal/ai/tools`.

## Data

Reads `ticker_status`, `service_heartbeats`, `logs`, `candles` and the
instrument tables; `oauth_tokens` and `users` for the token check.

## Gaps

- Tools read with trader's own database role, not a read-only one.
