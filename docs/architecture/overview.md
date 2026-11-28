# Overview

Three Go binaries today, `natsd`, `marketd` and `trader`, with `engine` and
`guardian` planned. `natsd` hosts NATS + JetStream; the others are clients of
it. They never call each other directly and share only Postgres and NATS.
Packages: [`packages.md`](packages.md). Tables, subjects and routes:
[`reference.md`](reference.md). Each flow: [`../flows/`](../flows/README.md).

The picture of every flow is the [flow map](flow-map.svg).

natsd starts the NATS server, connects to itself in-process (only to publish
its own log records) and waits for shutdown; nothing else.

Start-up order (marketd and trader, cleanup runs in reverse): Postgres → schema
check (refuses to start with pending migrations) → NATS (the log sink is
attached; trader then the tick subscription and the log store; marketd the
`CANDLES` and `LOGS` streams and the candle consumer, while its candle builder
is fed by the ticker in process) →
scheduler → ticker (marketd) → HTTP.
Only `marketd` creates JetStream streams (so it needs natsd up to boot; trader
does not). Only `trader` migrates.

## Where dependencies are wired

There is no DI container. Each binary's `serve()` in `cmd/<binary>/main.go`
creates every component (pool, `db.Queries`, NATS connection, scheduler,
caches) in start-up order and passes them by hand to constructors. To find
where something comes from, start at `serve()` and follow the argument.

| File                               | Holds                                                                                                            |
| ---------------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| `cmd/trader/main.go`               | `serve()`: pool, schema check, NATS + log sink, tick subscription, log store, scheduler, HTTP                    |
| `cmd/trader/jobs.go`               | `scheduleJobs()`: every trader job                                                                               |
| `cmd/trader/routes.go`             | `registerRoutes()`: every API route group; `brokerLogins()`: broker login factories                              |
| `cmd/trader/migrate.go`, `user.go` | CLI: `trader migrate ...`, `trader user ...`                                                                     |
| `cmd/marketd/main.go`              | `serve()`: pool, schema check, NATS + log sink, candle builder (fed by the ticker), streams + consumer, scheduler, ticker, health HTTP |
| `cmd/natsd/main.go`                | `run()`: NATS server with JetStream and monitoring (`/healthz`), in-process client for the log sink, stop on signal |
| `cmd/marketd/jobs.go`              | `scheduleJobs()`: every marketd job                                                                              |
| `cmd/marketd/ticker.go`            | `newTicker()`, `startTicker()`: Kite ticker (off without a user id)                                              |
