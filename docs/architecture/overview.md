# Overview

Two Go binaries that never call each other directly. They share only Postgres
and NATS. Packages: [`packages.md`](packages.md). Tables, subjects and routes:
[`reference.md`](reference.md). Each flow: [`../flows/`](../flows/README.md).

```mermaid
flowchart LR
  Browser["Browser<br/>Angular UI"]
  subgraph trader["cmd/trader :8080"]
    API["Gin API /api/v1<br/>+ embedded UI"]
    TJobs["scheduler jobs<br/>heartbeat, session cleanup"]
    CLI["CLI: migrate, user"]
    Quotes["quote cache<br/>(latest tick per token, in memory)"]
  end
  subgraph marketd["cmd/marketd (health :8081)"]
    NATS[("embedded NATS<br/>+ JetStream")]
    MJobs["scheduler jobs<br/>heartbeat, instruments sync,<br/>ticker status"]
    Ticker["ticker<br/>(kite: MARKETD_TICKER_USER_ID,<br/>trading sessions only; or sim)"]
  end
  PG[("Postgres 17<br/>+ TimescaleDB")]
  Kite["Zerodha Kite<br/>Connect API"]

  Browser -->|"HTTP, session cookie"| API
  API --> PG
  TJobs --> PG
  CLI -->|"owns migrations"| PG
  MJobs --> PG
  trader -.->|"NATS client (reconnects)"| NATS
  API -->|"login, callback, revoke<br/>(gokiteconnect)"| Kite
  MJobs -->|"instruments file, daily + on start<br/>(public, gokiteconnect)"| Kite
  Ticker -->|"reads API key + access token"| PG
  Kite -->|"ticks (websocket, gokiteconnect)"| Ticker
  Ticker -->|"publish market.v1.tick.#lt;token#gt;<br/>(core NATS, JSON)"| NATS
  NATS -->|"subscribe market.v1.tick.#gt;"| Quotes
  API -->|"GET /market/quotes"| Quotes
  Ticker -.->|"status in memory, saved every 15 s<br/>(ticker_status)"| MJobs
```

Start-up order (both binaries, cleanup runs in reverse): Postgres → schema
check (refuses to start with pending migrations) → NATS (trader: then the tick
subscription) → scheduler → ticker (marketd) → HTTP.
Only `marketd` creates JetStream streams. Only `trader` migrates.

## Where dependencies are wired

There is no DI container. Each binary's `serve()` in `cmd/<binary>/main.go`
creates every component (pool, `db.Queries`, NATS connection, scheduler,
caches) in start-up order and passes them by hand to constructors. To find
where something comes from, start at `serve()` and follow the argument.

| File                               | Holds                                                                               |
| ---------------------------------- | ----------------------------------------------------------------------------------- |
| `cmd/trader/main.go`               | `serve()`: pool, schema check, NATS, tick subscription, scheduler, HTTP             |
| `cmd/trader/jobs.go`               | `scheduleJobs()`: every trader job                                                  |
| `cmd/trader/routes.go`             | `registerRoutes()`: every API route group; `brokerLogins()`: broker login factories |
| `cmd/trader/migrate.go`, `user.go` | CLI: `trader migrate ...`, `trader user ...`                                        |
| `cmd/marketd/main.go`              | `serve()`: pool, schema check, embedded NATS, scheduler, ticker, health HTTP        |
| `cmd/marketd/jobs.go`              | `scheduleJobs()`: every marketd job                                                 |
| `cmd/marketd/ticker.go`            | `newTicker()`, `startTicker()`: picks kite or sim source                            |
