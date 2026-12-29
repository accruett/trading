# Flows

How each feature works, one file per feature package. Folders match
`internal/<domain>`.

- **ai/**: [MCP server](ai/mcp.md) (`ai/mcpserver`, `ai/tools`),
  [Assistant](ai/assistant.md) (`ai/assistant`, `ai/claude`),
  [Assistant evals](ai/eval.md) (`ai/eval`)
- **user/**: [login](user/login.md) (`user/auth`),
  [OAuth for MCP clients](user/oauth.md) (`user/oauth`)
- **broker/**: [broker credentials](broker/credentials.md) (`broker/account`),
  [connecting a broker account](broker/connect.md) (`broker/session`)
- **market/**: [instruments sync](market/instruments-sync.md) (`market/instrument`),
  [instrument universe](market/universe.md) (`market/universe`),
  [live ticks](market/ticker.md) (`market/ticker`),
  [live prices](market/live-prices.md) (`market/quote`),
  [candles](market/candles.md) (`market/candle`)
- **strategy/**: [strategies](strategy/strategy.md) (`strategy`, `strategy/catalog`),
  [backtests](strategy/backtest.md) (`strategy/backtest`),
  [strategy runs](strategy/runs.md) (`strategy/runs`)
- **system/**: [heartbeat and status](system/heartbeat.md) (`system/heartbeat`),
  [logs](system/logs.md) (`system/logs`),
  [scheduled jobs](system/jobs.md) (`system/jobs`)

## Template

Keep a flow file short: what a reader needs to find their way in the code.
Values that live in code (intervals, limits, columns, payloads) stay in code.

````markdown
# <Feature>

**Trigger:** route, job or NATS subject. **Runs in:** binary.

One or two paragraphs: what it does and why it is built this way.

```mermaid
sequenceDiagram
  ...
```

## Code path

1. `cmd/<binary>`: `serve()` / `scheduleJobs()` / `registerRoutes()` wires it.
2. `<package>.<Func>`: what it does, in a few words.

## Data

Tables and NATS subjects it reads and writes (names only; see
[reference.md](../../reference.md)).

## Gaps

What is not done yet or known to be rough.
````
