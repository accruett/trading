# MCP server

**Trigger:** an MCP client calls `/api/v1/mcp`. **Runs in:** trader, only when
`APP_ENV` is not `prod`.

## How it works

```mermaid
sequenceDiagram
  participant C as MCP client
  participant M as mcpserver (trader)
  participant T as tools.Tool
  participant D as Postgres
  C->>M: POST /api/v1/mcp tools/list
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

The endpoint is stateless (no MCP sessions) and answers with plain JSON.

| Tool                | Answers                                                               |
| ------------------- | --------------------------------------------------------------------- |
| `get_ticker_status` | is marketd running, ticker state, last tick, next connect, last error |

## Code path

**trader**

| #   | Function           | File                                                                    | What                                                           |
| --- | ------------------ | ----------------------------------------------------------------------- | -------------------------------------------------------------- |
| 1   | `registerRoutes()` | [`trader/routes.go`](../../../cmd/trader/routes.go)                     | Lists the tools and mounts `/mcp`, outside the login group.    |
| 2   | `Handler`          | [`mcpserver/mcpserver.go`](../../../internal/ai/mcpserver/mcpserver.go) | Registers each tool with the MCP SDK.                          |
| 3   | `toolHandler`      | [`mcpserver/mcpserver.go`](../../../internal/ai/mcpserver/mcpserver.go) | MCP call → `Tool.Call` → text result.                          |
| 4   | `Call`             | [`tools/tools.go`](../../../internal/ai/tools/tools.go)                 | Timeout and log line around `Run`.                             |
| 5   | `TickerStatus`     | [`tools/ticker_status.go`](../../../internal/ai/tools/ticker_status.go) | `get_ticker_status`: `GetTickerStatus` → `formatTickerStatus`. |

## Data

- Reads `ticker_status` (written by marketd, see [ticker](../market/ticker.md)).

## Config

- `APP_ENV`: the route does not exist in `prod`.

## Gaps

- No login: anyone who can reach trader's port can call the tools, and the
  user id is always 0.
- Tools read with trader's own database role, not a read-only one.
