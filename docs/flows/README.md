# Flows

One file per feature package: how its requests, jobs or ticks move through
the code, from trigger to stored data. Files live in `flows/<domain>/`, where
`<domain>` matches `internal/<domain>`; a package with several triggers (a job
and a route, say) gets one section per trigger in the same file. A new domain
gets a folder with its first flow. This page is the only index; folders have
no README. Trigger and binary are in each file's header, not repeated here.

- **ai/**: [MCP server](ai/mcp.md) (`ai/mcpserver`, `ai/tools`),
  [Assistant](ai/assistant.md) (`ai/assistant`, `ai/claude`),
  [Assistant evals](ai/eval.md) (`ai/eval`)
- **user/**: [login and an authenticated request](user/login.md) (`user/auth`),
  [OAuth for MCP clients](user/oauth.md) (`user/oauth`)
- **broker/**: [saving broker credentials](broker/credentials.md)
  (`broker/account`), [connecting a broker account](broker/connect.md)
  (`broker/session`)
- **market/**: [instruments sync](market/instruments-sync.md)
  (`market/instrument`), [live ticks and ticker status](market/ticker.md)
  (`market/ticker`), [live prices in trader](market/live-prices.md)
  (`market/quote`), [live candles](market/candles.md)
  (`market/candle`), [instrument universe](market/universe.md)
  (`market/universe`)
- **system/**: [heartbeat and system status](system/heartbeat.md)
  (`system/heartbeat`), [logs: publish, store and read](system/logs.md)
  (`system/logs`), [scheduled jobs: list and run now](system/jobs.md)
  (`system/jobs`)

## Template for a new flow file

```markdown
# <Flow name>

**Trigger:** route, job schedule or NATS subject. **Runs in:** trader / marketd.

## How it works

One mermaid sequence diagram, then the notes a diagram cannot show.

## Code path

One table per binary (and UI / CLI) under a bold heading; step numbers carry on
across tables. Link text is `<binary|package|folder>/<file>`, the link the full
path relative to `docs/flows/<domain>/`, no line anchors.

**trader**

| # | Function | File | What |
| --- | ------------------ | -----------------------------------------------------------------------
| 1 | `registerRoutes()` | [`trader/routes.go`](../../../cmd/trader/routes.go) | where it is wired |
| 2 | `<func>` | [`<feature>/<file>.go`](../../../internal/<domain>/<feature>/<file>.go) | what it does |

## Data

Names of the tables read / written and NATS subjects published / subscribed.
Columns, payloads and stream settings live in `architecture/reference.md`
only.

## Config

Env vars it uses.

## Gaps

What is not done yet or known to be rough.
```
