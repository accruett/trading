# Accruett Trading

Algorithmic trading platform for Indian markets (Zerodha Kite). Equity first,
options later; paper and live trading; backtesting on historical candles.

Built so far: infrastructure, broker login, live ticks and in-memory candles.
Next: strategies, orders and risk (in a planned `engine` binary) and
backtesting (in trader).

**Development phase:** until order management is built, the app runs only
locally and on a test server (tick and candle building tests, from 30 Nov
2026). Migrations, NATS subjects and APIs may change in place under v1, and
existing data may be dropped.

## Architecture

For the system overview, packages, flows and data, see [docs/README.md](docs/README.md) (start there after a break).

Target architecture: [fail-safe architecture](https://claude.ai/artifact/8TXHft4QtSBdwCubVW18Ch)
(owner only: the link is private and opens only for the repo owner).

Three Go binaries from one repo, plus Postgres/TimescaleDB:

```
                 ┌──────────────────────────────┐
                 │ natsd                        │
                 │  NATS + JetStream  :4222     │◀──── nats://127.0.0.1:4222 ────┐
                 │  /healthz          :8222     │                                │
                 └──────────────▲───────────────┘                                │
                                │ ticks, candles (NATS)                          │
                 ┌──────────────┴───────────────┐                                │
  Zerodha  ───▶  │ marketd                      │                                │
  (ws/REST)      │  ticks → candles (features)  │                                │
                 │  /healthz /readyz  :8081     │                                │
                 └──────────────┬───────────────┘                                │
                                │ writes market data                             │
                                ▼                                                │
                 ┌──────────────────────────────┐       ┌────────────────────────┴─────┐
                 │ Postgres 17 + TimescaleDB    │◀──────│ trader                       │
                 │ (docker container)           │       │  Gin API /api/v1 + Angular UI│
                 └──────────────────────────────┘       │  backtests (planned)         │
                                                        │  owns migrations             │
                                                        │  /healthz /readyz  :8080     │
                                                        └──────────────────────────────┘
```

- **natsd** is the NATS server with JetStream, and nothing else. It almost never
  changes; restarting it briefly drops every client (they reconnect on their own),
  so restart it only outside market hours.
- **marketd** owns all market data and creates the JetStream streams. It changes
  rarely and is deployed only outside market hours, so redeploying the trader
  never interrupts the feed. It needs natsd up to boot (stream creation).
- **trader** runs everything users touch. It starts and serves the UI even when natsd
  is down, and reconnects to NATS when it comes back (`/readyz` shows 503 meanwhile).
- The binaries communicate **only through NATS subjects and Postgres**, never directly.
- **Planned:** `engine` (strategies against its own in-memory candle cache, orders,
  risk, reconciliation) and `guardian`
  (kill switch, emergency exits), as separate binaries so a trader deploy never
  interrupts live trading.

### Flow map

Every flow end to end: marketd on the left, NATS and Postgres, trader, then the
planned engine and guardian on the right. Solid boxes are built, amber is in progress, dashed is
planned (numbers are roadmap tasks).

![Flow map: marketd and trader side by side with shared NATS and Postgres](docs/architecture/flow-map.svg)

Source: [`docs/architecture/flow-map.html`](docs/architecture/flow-map.html)
(node and edge lists at the top of its script). After editing it, regenerate
the SVG with `node docs/architecture/flow-map-export.mjs`.

### Stack

| Concern    | Choice                                                                       |
| ---------- | ---------------------------------------------------------------------------- |
| HTTP       | Gin (marketd, trader)                                                        |
| Database   | Postgres 17 + TimescaleDB 2.17, `pgx/v5` pool                                |
| Queries    | **No ORM**: sqlc generates typed Go from SQL; hand-written pgx for hot paths |
| Migrations | goose, SQL files embedded in the binaries                                    |
| Messaging  | NATS + JetStream, its own binary (natsd, embedded nats-server)               |
| Scheduling | gocron v2 wrapper (IST, no overlapping runs, panic recovery)                 |
| Logging    | `log/slog` to stdout (text in dev, JSON in prod) and as JSON to NATS (`LOGS`) |
| Config     | env vars (`caarlos0/env`), `.env` file in dev                                |
| UI         | Angular 22 + Angular Material, built and embedded into the trader binary     |

## Layout

```
cmd/natsd/main.go        NATS server binary (JetStream, monitoring /healthz)
cmd/marketd/main.go      market-data binary; serve() is the boot sequence
cmd/marketd/jobs.go      scheduleJobs(): every marketd background job
cmd/marketd/ticker.go    builds and runs the Kite ticker
cmd/trader/main.go       API/UI binary; serve() is the boot sequence
cmd/trader/jobs.go       scheduleJobs(): every trader background job
cmd/trader/routes.go     registerRoutes(): every /api/v1 route
cmd/trader/migrate.go    `trader migrate up|down|status`
cmd/trader/user.go       `trader user ...`: manage login users from the CLI
internal/                features under <domain>/<feature>, shared infrastructure flat
  broker/                everything about broker connections
    account/             per-user broker API credentials (secret encrypted) + /api/v1/broker-accounts
    session/             broker login/callback, encrypted access token, connection status + /api/v1/broker-sessions
    zerodha/             Kite Connect: login URL, callback, revoke, public instruments file (only gokiteconnect importer)
  config/                typed env config per binary, IST location
  crypt/                 encrypts small secrets at rest with SECRETS_KEY
  db/                    everything Postgres:
    migrations/          goose SQL migrations (embedded)
    queries/             SQL queries that sqlc turns into Go methods
    pool.go migrate.go   hand-written: connection pool, migrator, schema check
    db.go models.go *.sql.go   generated by `make sqlc`; never edit
  httpserver/            Gin router, middleware, /healthz /readyz, UI fallback, Run()
  logger/                slog setup: stdout + NATS sink, LOGS JetStream stream (marketd)
  market/                everything about market data
    calendar/            NSE/BSE trading days and session times (IST)
    candle/              OHLCV candles from live ticks (marketd's memory), CANDLES JetStream stream (marketd)
    instrument/          platform instruments + broker token mappings, daily sync job (marketd)
    quote/               latest price per instrument in trader's memory + /api/v1/market/quotes
    ticker/              live ticks: broker websocket → NATS (marketd), Subscribe for consumers
  messaging/             NATS: server (run by natsd), client (reconnect/drain)
  scheduler/             gocron wrapper
  system/                process health and version
    buildinfo/           version info injected via -ldflags
    heartbeat/           service_heartbeats job + /api/v1/system/status (reference feature)
    logs/                LOGS stream → logs table, kept 7 days (trader) + /api/v1/system/logs
  ui/                    serves the Angular build embedded from internal/ui/dist
  user/                  everything about app users
    auth/                login/logout, server-side sessions, RequireUser middleware, session cleanup job
web/                     Angular source
deploy/                  docker-compose (Postgres + optional pgAdmin), systemd units
docs/                    README.md (start here), architecture/, flows/
```

## Getting started

Prerequisites: Go 1.27, Node 22.22+/24.15+/26 (see `web/package.json`), Docker, `sqlc`.
golangci-lint, goose and Delve (`make debug-trader`) are run via `go run` at pinned versions, so they need no install.

```bash
cp .env.example .env          # adjust PG_PORT / DB_URL if 5432 is taken
make up                       # postgres + timescale, waits until healthy
make migrate-up
make pgadmin                  # optional: pgAdmin on http://localhost:5050, DB pre-registered

make dev                      # natsd, marketd, trader in one terminal → http://localhost:8080
make web-dev                  # optional: Angular hot reload on :4200, /api proxied to :8080
```

`make dev` runs the `Procfile` with [goreman](https://github.com/mattn/goreman)
(pinned, via `go run`). Logs are prefixed per binary and Ctrl-C stops all three.
To run one binary on its own (e.g. under `make debug-trader`), start the rest
with `make dev procs="natsd marketd"`; `make run-natsd`, `run-marketd` and
`run-trader` still run each in its own terminal. Code changes need a restart
(Ctrl-C, `make dev`).

The UI at `:8080` is whatever was last copied into `internal/ui/dist`; run
`make web` once (or use `make web-dev`) to see it. In dev mode Gin prints every
registered route at startup.

To connect Zerodha, create your own Kite Connect app (this repo ships no API
keys) at <https://developers.kite.trade>
with redirect URL `http://localhost:8080/api/v1/broker-sessions/zerodha/callback`
(your host in production), save its API key and secret under Settings → Brokers,
then click Connect. Kite access tokens expire daily at 06:00 IST.

`make help` lists every target. The ones you'll use most:

| Target                           | What it does                                                           |
| -------------------------------- | ---------------------------------------------------------------------- |
| `make migration name=add_orders` | new sequential goose migration in `internal/db/migrations`             |
| `make sqlc`                      | regenerate `internal/db` Go code from `internal/db/queries`            |
| `make fmt` / `make lint`         | golangci-lint v2 (gofmt + grouped imports / linters)                   |
| `make test`                      | Go unit tests with `-race`                                             |
| `make web-test`                  | Angular unit tests (Vitest, once); `cd web && npm test` for watch mode |
| `make test-integration`          | DB integration tests (`//go:build integration`)                        |
| `make check`                     | sqlc-check + arch-check + lint + Go and Angular tests (CI)             |
| `make security-check`            | govulncheck + npm audit + gitleaks git-history scan (needs network)    |
| `make build`                     | Angular + all binaries into `bin/` with version info                   |

## Conventions

Hard rules and code conventions are in [`CLAUDE.md`](CLAUDE.md).

## Configuration

All settings are environment variables, documented in [`.env.example`](.env.example).
In production they come from `/etc/trading/trading.env` (systemd).

## Deployment (systemd)

```bash
# once
sudo useradd --system --home /var/lib/trading --shell /usr/sbin/nologin trading
sudo mkdir -p /opt/trading/bin /etc/trading
sudo install -m 600 -o root -g root .env.example /etc/trading/trading.env   # then edit it
sudo cp deploy/systemd/*.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable natsd marketd trader

# every release (outside market hours if natsd or marketd changes)
make build
sudo install -m 755 bin/natsd bin/marketd bin/trader /opt/trading/bin/
# same user and env file as the services
sudo systemd-run --uid=trading --gid=trading -p EnvironmentFile=/etc/trading/trading.env \
  --pipe --wait /opt/trading/bin/trader migrate up
sudo systemctl restart natsd      # rarely; every client drops and reconnects
sudo systemctl restart marketd    # only when needed
sudo systemctl restart trader
```

Postgres runs from `deploy/docker-compose.yml` (or a managed instance; point `DB_URL` at it).

### Production checklist

The defaults are for local development. Before exposing a server:

- **Secrets**: set a strong `PG_PASSWORD` (and the same in `DB_URL`), and a fresh
  `SECRETS_KEY` (`openssl rand -base64 32`). Keep `/etc/trading/trading.env` mode 600.
- **HTTPS is required**: in prod the session cookies are `Secure`, so login does
  not work over plain HTTP. Put a reverse proxy (Caddy, nginx) with a TLS
  certificate in front of the trader.
- **Bind to localhost**: set `HTTP_ADDR=127.0.0.1:8080` and
  `MARKETD_HEALTH_ADDR=127.0.0.1:8081` so only the proxy reaches the apps.
  Postgres and NATS (client port and the `:8222` monitoring port) already
  listen on `127.0.0.1` only.
- **Firewall**: open only SSH (ideally limited to your IP), 80 and 443.
- **Kite redirect URL**: `https://<your-host>/api/v1/broker-sessions/zerodha/callback`.
- **Backups**: snapshot the Postgres volume or run `pg_dump` on a schedule.

Minimal Caddy example (gets and renews the certificate automatically):

```
trade.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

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
