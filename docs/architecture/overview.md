# Overview

Four Go binaries today, `natsd`, `marketd`, `engine` and `trader`, with
`guardian` planned. `engine` so far only keeps its live candle cache. `natsd` hosts NATS + JetStream; the others are clients of
it. They never call each other directly and share only Postgres and NATS.
Packages: [`packages.md`](packages.md). Tables, subjects and routes:
[`reference.md`](reference.md). Each flow: [`../flows/`](../flows/README.md).

The picture of every flow is the [flow map](flow-map.svg).

natsd starts the NATS server, connects to itself in-process (only to publish
its own log records) and waits for shutdown; nothing else.

Start-up order (marketd, engine and trader, cleanup runs in reverse): Postgres → schema
check (refuses to start with pending migrations) → NATS → the binary's own
components → scheduler → ticker (marketd) → HTTP. What each binary creates,
in order, is its `serve()`; each flow file says where its part is wired.
Only `marketd` creates JetStream streams (so it needs natsd up to boot; engine
needs natsd and the `SNAPSHOT` stream; trader needs neither). Only `trader` migrates.

## Engine candle cache

engine keeps the candles its strategies read
in memory and never builds them: marketd stays the only candle builder.
engine does not ask marketd for a snapshot. It reads the latest candle per
instrument and timeframe, then every update, from the `SNAPSHOT` stream, which
marketd publishes (see [live candles](../flows/market/candles.md)).

Planned, not built: older closed bars from Postgres, and Postgres as the
fallback for the latest candles when NATS is down.

## Where dependencies are wired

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
