# Overview

Four Go binaries today, `natsd`, `marketd`, `engine` and `trader`, with
`guardian` planned. `engine` runs only its start-up so far (Postgres, NATS,
heartbeat, jobs, health). `natsd` hosts NATS + JetStream; the others are clients of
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
Only `marketd` creates JetStream streams (so it needs natsd up to boot; trader
does not). Only `trader` migrates.

## Planned: engine candle cache

Not built; the direction only. engine keeps the candles its strategies read
in memory and never builds them: marketd stays the only candle builder.
engine does not ask marketd for a snapshot. It reads the latest candle per
instrument and timeframe, then every update, from its own JetStream stream that
keeps only the last message per subject. Each message is the full candle,
not a change. Older closed bars come from Postgres. When NATS is down, engine
falls back to Postgres for the latest candles, a few seconds behind; how it
handles that delay is open.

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
| `cmd/marketd/main.go`              | `serve()`: start-up, in order                                                                                    |
| `cmd/engine/main.go`               | `serve()`: start-up, in order                                                                                    |
| `cmd/engine/jobs.go`               | `scheduleJobs()`: every engine job                                                                               |
| `cmd/natsd/main.go`                | `run()`: NATS server, in-process client for the log sink, stop on signal                                         |
| `cmd/marketd/jobs.go`              | `scheduleJobs()`: every marketd job                                                                              |
| `cmd/marketd/ticker.go`            | `newTicker()`, `startTicker()`: Kite ticker (off without a user id)                                              |
