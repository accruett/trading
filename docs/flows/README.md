# Flows

One file per flow: how a request, job or tick moves through the packages, from
trigger to stored data. Grouped by domain: every flow lives in
`flows/<domain>/<flow>.md`, where `<domain>` matches `internal/<domain>`
(`broker`, `market`, `user`, `system`). A new domain gets a folder with its
first flow. This page is the only index, one table per folder; folders have no
README.

## user/

| Flow                                                | Trigger                   | Runs in |
| --------------------------------------------------- | ------------------------- | ------- |
| [Login and an authenticated request](user/login.md) | `POST /api/v1/auth/login` | trader  |

## broker/

| Flow                                               | Trigger                                     | Runs in |
| -------------------------------------------------- | ------------------------------------------- | ------- |
| [Saving broker credentials](broker/credentials.md) | `PUT /api/v1/broker-accounts/:broker`       | trader  |
| [Connecting a broker account](broker/connect.md)   | `GET /api/v1/broker-sessions/:broker/login` | trader  |

## market/

| Flow                                                | Trigger                                 | Runs in          |
| --------------------------------------------------- | --------------------------------------- | ---------------- |
| [Instruments sync](market/instruments-sync.md)      | marketd start + daily 08:30 IST         | marketd          |
| [Live ticks](market/live-ticks.md)                  | trading session window                  | marketd          |
| [Ticker status](market/ticker-status.md)            | every 15 s                              | marketd → trader |
| [Live prices in trader](market/live-prices.md)      | NATS `market.v1.tick.>`                 | trader           |
| [Live candles in marketd](market/live-candles.md)   | ticker, in process                      | marketd          |
| [Candle stream in marketd](market/candle-stream.md) | marketd start + ticker, in process      | marketd          |

## system/

| Flow                                               | Trigger    | Runs in |
| -------------------------------------------------- | ---------- | ------- |
| [Heartbeat and system status](system/heartbeat.md) | every 15 s | both    |
| [Logs: publish, store and read](system/logs.md)    | every slog record; `GET /api/v1/system/logs` | all three (publish); trader (store, API) |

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

Tables read / written, NATS subjects published / subscribed.

## Config

Env vars it uses.

## Gaps

What is not done yet or known to be rough.
```
