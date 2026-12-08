# MCP server

**Trigger:** an MCP client calls `/api/v1/mcp` with an OAuth access token.
**Runs in:** trader, only when `PUBLIC_URL` is set.

## How it works

```mermaid
sequenceDiagram
  participant C as MCP client
  participant M as mcpserver (trader)
  participant T as tools.Tool
  participant D as Postgres
  C->>M: POST /api/v1/mcp, no token
  M-->>C: 401, WWW-Authenticate: resource_metadata (starts the OAuth login)
  C->>M: POST /api/v1/mcp tools/list, Authorization: Bearer
  M->>D: GetOAuthAccessUser (oauth.RequireToken)
  M-->>C: name, description and input schema of each tool
  C->>M: POST /api/v1/mcp tools/call get_ticker_status
  M->>T: Call(userID, args), 10 s timeout
  T->>D: GetTickerStatus
  D-->>T: ticker_status row
  T-->>M: short text, times in IST
  M-->>C: text result (or isError, without the cause)
```

`ai/tools` holds the tools and knows nothing about MCP; `ai/mcpserver` only
translates between the two. Tools are read-only. `Tool.Call` logs every call
with the tool name and user id. When a tool fails, the real error goes to the
trader log and the model only learns that it failed. `Call` also turns a panic
into an error: the MCP SDK runs tools on its own goroutine, where gin's
recovery cannot catch it.

The endpoint is stateless (no MCP sessions) and answers with plain JSON. The
MCP SDK's localhost protection is off (`DisableLocalhostProtection`): it
refuses a loopback connection with a public Host header, which is how Caddy's
requests arrive. The access token protects the route instead.

Every request needs `Authorization: Bearer <access token>` from the
[OAuth flow](../user/oauth.md): `oauth.RequireToken` (the MCP SDK's
`RequireBearerToken` with our verifier) looks the token's hash up in
`oauth_tokens`; unknown, expired or a disabled user's token is a 401 whose
`WWW-Authenticate` names the metadata URL, which is how a client finds the
login. A database error is a 500 with a generic text (logged), so the client
keeps its tokens. The route sits on `/api/v1` but outside the session group:
it takes a token, not the cookie, and only this route accepts tokens.
`CrossOrigin()` still applies, so a browser cannot call it from another
origin; MCP Inspector connects through its proxy.

| Tool                | Answers                                                               |
| ------------------- | --------------------------------------------------------------------- |
| `get_ticker_status` | is marketd running, ticker state, last tick, next connect, last error |
| `search_logs`       | stored log records by service, level, text, time; up to 500 a page    |
| `get_system_status` | are marketd, engine and trader running, version, start time           |
| `get_candles`       | one universe instrument's candles, 1m to 1d; up to 500 a page         |

`search_logs` pages by time: a full page (`limit`, default 100, or 100 kB) ends with
`more: call again with before=<time>`, the time of its oldest record. A page
number would shift as new records arrive. A record with the very same
microsecond as the page's last one is skipped. Lines over 1000 bytes (stack traces)
are cut unless `limit` is 5 or less; the search itself sees the whole record.

`get_candles` finds the instrument by symbol among the universe's listed ones.
An unknown symbol is answered with the valid ones, and a symbol on both
exchanges with the two to choose from (`NSE_EQ:RELIANCE`), so the model
corrects its own call. Rows are CSV in rupees, newest first, paged with
`before` like the logs. A candle still being built has status `forming`, by
the same rule as on the [Candles page](../market/candles.md#reading).

## Code path

**trader**

| #  | Function           | File                                                                    | What                                                                                 |
| -- | ------------------ | ----------------------------------------------------------------------- | ------------------------------------------------------------------------------------ |
| 1  | `registerRoutes()` | [`trader/routes.go`](../../../cmd/trader/routes.go)                     | Mounts `/mcp` with `tools.All` behind `oauth.RequireToken`, outside the login group. |
| 1a | `RequireToken`     | [`oauth/bearer.go`](../../../internal/user/oauth/bearer.go)             | Bearer token → `GetOAuthAccessUser` → `TokenInfo` with the user.                     |
| 2  | `Handler`          | [`mcpserver/mcpserver.go`](../../../internal/ai/mcpserver/mcpserver.go) | Registers each tool with the MCP SDK.                                                |
| 3  | `toolHandler`      | [`mcpserver/mcpserver.go`](../../../internal/ai/mcpserver/mcpserver.go) | MCP call, user from the token (`oauth.UserID`) → `Tool.Call` → text result.          |
| 4  | `Call`             | [`tools/tools.go`](../../../internal/ai/tools/tools.go)                 | Timeout and log line around `Run`. `All` is the list of every tool.                  |
| 5  | `TickerStatus`     | [`tools/ticker_status.go`](../../../internal/ai/tools/ticker_status.go) | `get_ticker_status`: `GetTickerStatus` → `formatTickerStatus`.                       |
| 6  | `SearchLogs`       | [`tools/search_logs.go`](../../../internal/ai/tools/search_logs.go)     | `search_logs`: `ListLogs` → one line per record. Bad arguments come back as text.    |
| 7  | `SystemStatus`     | [`tools/system_status.go`](../../../internal/ai/tools/system_status.go) | `get_system_status`: `ListHeartbeats` → `formatSystemStatus`.                        |
| 8  | `Candles`          | [`tools/candles.go`](../../../internal/ai/tools/candles.go)             | `get_candles`: `ListUniverse` → `findInstrument` → `ListCandles` → `formatCandles`.  |

## Data

- Reads `ticker_status` (written by marketd, see [ticker](../market/ticker.md)).
- Reads `logs` (`search_logs`).
- Reads `service_heartbeats` (`get_system_status`).
- Reads `universe_instruments`, `instruments`, `broker_instruments` and
  `candles` (`get_candles`).
- Reads `oauth_tokens` and `users` (token check).

## Config

- `PUBLIC_URL`: the route exists only when it is set; it is also the base
  of the metadata URL in the 401.

## Gaps

- Tools read with trader's own database role, not a read-only one.
