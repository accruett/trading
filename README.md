# Accruett Trading

[![CI](https://github.com/accruett/trading/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/accruett/trading/actions/workflows/ci.yml)

Algorithmic trading platform for Indian markets on Zerodha Kite. Equity first,
options later; paper and live trading; backtesting on historical candles.
Four Go binaries, Postgres with TimescaleDB, NATS JetStream, an Angular UI,
and read-only AI tools that Claude reaches over MCP.

**Status:** live ticks, candles, broker login, backtesting, paper trading and the
AI layer (MCP + Assistant) are built. Strategies are in progress; real orders are
not built yet.

**Development phase:** until order management is built, the app runs only
locally and on a test server. Migrations, NATS subjects and APIs may change in
place under v1, and existing data may be dropped.

![Flow map: marketd, NATS and Postgres, trader, engine and guardian](docs/flow-map/flow-map.svg)

The flow map is the roadmap: solid boxes are built, amber in progress, dashed
planned. It is updated at milestones ([source](docs/flow-map/flow-map.html)).

## How it fits together

| Binary | Role |
|---|---|
| `natsd` | NATS server with JetStream; the bus every other binary connects to |
| `marketd` | Market data: broker ticker, instruments, candles |
| `engine` | Strategies, orders and risk (so far paper trading) |
| `trader` | API, embedded UI, AI layer, migrations |

They talk only through NATS and Postgres, so a trader deploy never interrupts
market data or trading. More in [docs/architecture.md](docs/architecture.md),
including the target [fail-safe design](https://accruett.github.io/trading/target/fail-safe.html).

## Built with

| Area | Package | Used for |
|---|---|---|
| HTTP | [Gin](https://github.com/gin-gonic/gin) | `/api/v1` and health endpoints |
| Database | [PostgreSQL](https://www.postgresql.org) + [TimescaleDB](https://github.com/timescale/timescaledb) | storage; candles as hypertables |
| DB driver | [pgx](https://github.com/jackc/pgx) | Postgres driver and pool |
| Queries | [sqlc](https://github.com/sqlc-dev/sqlc) | typed Go generated from SQL, no ORM |
| Migrations | [goose](https://github.com/pressly/goose) | SQL migrations embedded in the binaries |
| Messaging | [NATS server](https://github.com/nats-io/nats-server), [nats.go](https://github.com/nats-io/nats.go) | JetStream bus between the binaries |
| Broker | [gokiteconnect](https://github.com/zerodha/gokiteconnect) | Kite login, ticker websocket, historical candles |
| Scheduling | [gocron](https://github.com/go-co-op/gocron) | jobs on IST cron schedules |
| AI | [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk), [Anthropic Go SDK](https://github.com/anthropics/anthropic-sdk-go), [jsonschema-go](https://github.com/google/jsonschema-go) | MCP server, Assistant, tool input schemas |
| Config | [env](https://github.com/caarlos0/env), [godotenv](https://github.com/joho/godotenv) | env vars; `.env` in dev |
| Crypto | [x/crypto](https://pkg.go.dev/golang.org/x/crypto) | encrypting broker secrets, password hashing |
| UI | [Angular](https://github.com/angular/angular), [Angular Material](https://github.com/angular/components), [Lightweight Charts](https://github.com/tradingview/lightweight-charts), [marked](https://github.com/markedjs/marked) | web UI, candle chart, Assistant answers |
| Dev tools | [golangci-lint](https://github.com/golangci/golangci-lint), [govulncheck](https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck), [gitleaks](https://github.com/gitleaks/gitleaks), [goreman](https://github.com/mattn/goreman), [Delve](https://github.com/go-delve/delve), [Vitest](https://github.com/vitest-dev/vitest) | lint, security scans, `make dev`, debugging, UI tests |

Versions live in [`go.mod`](go.mod) and [`web/package.json`](web/package.json).

## Quick start

Needs Go, Node, Docker and `sqlc` ([versions](docs/development.md#prerequisites)).

```bash
cp .env.example .env    # adjust PG_PORT / DB_URL if 5432 is taken
make up                 # Postgres + TimescaleDB
make migrate-up
make web                # build the UI once
make dev                # all four binaries → http://localhost:8080
```

Create a login with `go run ./cmd/trader user create --email you@example.com`.
Connecting Zerodha, the Assistant, tests and every make target:
[docs/development.md](docs/development.md).

## Repository map

```
cmd/<binary>/                  one directory per binary; main.go serve() is its start-up
internal/<domain>/<feature>/   features: ai, broker, market, strategy, system, user
internal/<name>/               shared infrastructure: config, db, messaging, scheduler, ...
web/                           Angular source, embedded into trader by make web
deploy/                        docker-compose, systemd units, server scripts
docs/                          architecture, flows, reference, deployment
```

## Documentation

- [Architecture](docs/architecture.md): binaries, rules that always hold, start-up, target design
- [Flows](docs/flows/README.md): how each feature works, one file per feature
- [Reference](docs/reference.md): API and UI routes, tables, NATS subjects
- [Packages](docs/packages.md): every package and its imports (generated)
- [Development](docs/development.md): local setup, Zerodha, Assistant, tests
- [Deployment](docs/deployment.md): test server setup, releases, operating
- [CLAUDE.md](CLAUDE.md): rules and conventions for changing code

## Disclaimer

This software is provided for educational and personal use. It is **not
investment advice**. Trading involves risk of financial loss; you are solely
responsible for any orders it places and for complying with your broker's terms
and applicable regulations. It comes with no warranty (see [LICENSE](LICENSE)).

## License

[PolyForm Noncommercial 1.0.0](LICENSE): you may use, study and modify it for
any noncommercial purpose, including running it to trade your own personal
account. Selling it, offering it as a paid service, or using it in a business
requires a separate license from the author.

Security issues: see [SECURITY.md](SECURITY.md).
