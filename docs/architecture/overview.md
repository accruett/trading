# Overview

Two Go binaries today, `marketd` and `trader`, with `engine` and `guardian`
planned. They never call each other directly and share only Postgres and NATS.
Packages: [`packages.md`](packages.md). Tables, subjects and routes:
[`reference.md`](reference.md). Each flow: [`../flows/`](../flows/README.md).

The picture of every flow is the [flow map](flow-map.svg).

Start-up order (both binaries, cleanup runs in reverse): Postgres → schema
check (refuses to start with pending migrations) → NATS (then the tick
subscriptions; marketd also the `CANDLES` stream and its consumer) →
scheduler → ticker (marketd) → HTTP.
Only `marketd` creates JetStream streams. Only `trader` migrates.

## Where dependencies are wired

There is no DI container. Each binary's `serve()` in `cmd/<binary>/main.go`
creates every component (pool, `db.Queries`, NATS connection, scheduler,
caches) in start-up order and passes them by hand to constructors. To find
where something comes from, start at `serve()` and follow the argument.

| File                               | Holds                                                                                                            |
| ---------------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| `cmd/trader/main.go`               | `serve()`: pool, schema check, NATS, tick subscription, scheduler, HTTP                                          |
| `cmd/trader/jobs.go`               | `scheduleJobs()`: every trader job                                                                               |
| `cmd/trader/routes.go`             | `registerRoutes()`: every API route group; `brokerLogins()`: broker login factories                              |
| `cmd/trader/migrate.go`, `user.go` | CLI: `trader migrate ...`, `trader user ...`                                                                     |
| `cmd/marketd/main.go`              | `serve()`: pool, schema check, embedded NATS, candle builder + stream + consumer, scheduler, ticker, health HTTP |
| `cmd/marketd/jobs.go`              | `scheduleJobs()`: every marketd job                                                                              |
| `cmd/marketd/ticker.go`            | `newTicker()`, `startTicker()`: Kite ticker (off without a user id)                                              |
