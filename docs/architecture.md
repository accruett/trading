# Architecture

Four Go binaries from one repo, plus Postgres 17 with TimescaleDB. They talk
**only through NATS subjects and Postgres**, never directly. Every package:
[packages.md](packages.md). Tables, subjects and routes: [reference.md](reference.md).
How each feature works: [flows/](flows/README.md).

```
                 ┌──────────────────────────────┐
                 │ natsd                        │
                 │  NATS + JetStream  :4222     │◀──── nats://127.0.0.1:4222 ───────────────┐
                 │  /healthz          :8222     │                                           │
                 └──────────────▲───────────────┘                                           │
                                │ ticks, candles                                            │
                 ┌──────────────┴───────────────┐       ┌──────────────────────────────┐    │
  Zerodha  ───▶  │ marketd                      │       │ engine                       │    │
  (ws/REST)      │  ticks → candles (features)  │   ┌───┤  strategy runs (paper trades)├────┤
                 │  /healthz /readyz  :8081     │   │   │  /healthz /readyz  :8082     │    │
                 └──────────────┬───────────────┘   │   └──────────────────────────────┘    │
                                │ writes            │                                       │
                                ▼                   │                                       │
                 ┌──────────────────────────────┐   │   ┌──────────────────────────────┐    │
                 │ Postgres 17 + TimescaleDB    │◀──┴───┤ trader                       ├────┘
                 │ (docker container)           │       │  Gin API /api/v1 + Angular UI│
                 └──────────────────────────────┘       │  backtests                   │
                                                        │  owns migrations             │
                                                        │  /healthz /readyz  :8080     │
                                                        └──────────────────────────────┘
```

| Binary | Owns | Deploy |
|---|---|---|
| `natsd` | NATS server with JetStream (`:4222`, health `:8222`). No app logic. | Rarely, outside market hours: a restart drops every client for a moment (they reconnect). |
| `marketd` | All market data: broker ticker, instruments, candles. The only binary that creates JetStream streams, so it needs natsd up to boot. | Outside market hours, so a trader deploy never interrupts the feed. |
| `engine` | Trading. It keeps the live candle cache and a goroutine for each active [strategy run](flows/strategy/runs.md), which opens and closes its paper trades. Planned: real orders, risk and reconciliation. Needs natsd and the `SNAPSHOT` stream. | Outside market hours. |
| `trader` | Everything users touch: `/api/v1`, the embedded UI, the AI layer, migrations, backtests. Starts without natsd and reconnects (`/readyz` is 503 meanwhile). | Any time, if the release has no migration. |
| `guardian` | Planned: kill switch and emergency exits. | |

## Rules that always hold

- The binaries share only NATS and Postgres; no binary calls another.
- Only `marketd` creates or updates JetStream streams (in its `serve()`).
- Only `trader` migrates (`trader migrate up|down|status`). Servers never
  migrate on start and refuse to start with pending migrations.
- Trading logic goes into engine and guardian, never into trader, so a trader
  deploy never interrupts live trading.
- Features live in `internal/<domain>/<feature>`, or in a group directory
  `internal/<domain>/<group>/<feature>` when a domain has many features of one
  kind (strategies in `internal/strategy/collection`); shared infrastructure
  stays flat in `internal/<name>`. `internal/system/heartbeat` is the reference layout
  for a new feature package.
- `internal/db` holds sqlc output (`db.go`, `models.go`, `*.sql.go`): never
  edited by hand; change `queries/*.sql` or add a migration, then `make sqlc`.

## Start-up

marketd, engine and trader start in this order, and shut down in reverse:
Postgres → schema check → NATS → the binary's own components → scheduler →
ticker (marketd only) → HTTP. Each binary's `serve()` is the exact list.
natsd only starts the NATS server, connects to itself to publish its own log
records, and waits for shutdown.

## Engine candle cache

engine keeps the candles its strategies read
in memory and never builds them: marketd stays the only candle builder.
At start it loads the stored candles the active strategy runs need from Postgres,
and later those of each new run before it starts.
engine does not ask marketd for a snapshot. It reads the latest candle per
instrument and timeframe, then every update, from the `SNAPSHOT` stream, which
marketd publishes (see [live candles](flows/market/candles.md)).

Planned, not built: Postgres as the fallback for the latest candles when NATS
is down.

## Where things are wired

There is no DI container. Each binary's `serve()` in `cmd/<binary>/main.go`
creates every component (pool, `db.Queries`, NATS connection, scheduler,
caches) in start-up order and passes them by hand to constructors. To find
where something comes from, start at `serve()` and follow the argument.

| File                               | Holds                                                                                                            |
| ---------------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| `cmd/trader/main.go`               | `serve()`: start-up, in order                                                                                    |
| `cmd/trader/jobs.go`               | `scheduleJobs()`: every trader job                                                                               |
| `cmd/trader/routes.go`             | `registerRoutes()`: every API route group; `brokerLogins()`: broker login factories                              |
| `cmd/trader/migrate.go`, `user.go` | CLI: `trader migrate ...`, `trader user ...`                                                                     |
| `cmd/trader/ask.go`                | CLI: `trader ask "question"`; `newProvider()`: the Assistant's provider (Claude)                                 |
| `cmd/trader/eval.go`               | CLI: `trader eval [case...]`: Assistant eval cases against the configured model                                  |
| `cmd/marketd/main.go`              | `serve()`: start-up, in order                                                                                    |
| `cmd/engine/main.go`               | `serve()`: start-up, in order                                                                                    |
| `cmd/engine/jobs.go`               | `scheduleJobs()`: every engine job                                                                               |
| `cmd/natsd/main.go`                | `run()`: NATS server, in-process client for the log sink, stop on signal                                         |
| `cmd/marketd/jobs.go`              | `scheduleJobs()`: every marketd job                                                                              |
| `cmd/marketd/ticker.go`            | `newTicker()`, `startTicker()`: Kite ticker (off without a user id)                                              |

## Direction

The target design, written before it is built:

- [Fail-safe architecture](https://accruett.github.io/trading/target/fail-safe.html):
  every failure falls back to "no new entries, open positions stay protected";
  leases with epoch fencing on the order insert, protective stops resting at the
  broker, and a small guardian. One instance of each binary first.
- [AI layer](https://accruett.github.io/trading/target/ai-layer.html): read-only
  AI tools served over MCP (OAuth 2.1) and used by the Assistant. AI can read
  and explain, never trade.

Sources: [`target/fail-safe.html`](target/fail-safe.html), [`target/ai-layer.html`](target/ai-layer.html).
