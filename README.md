# Accruett Trading

Algorithmic trading platform for Indian markets (Zerodha Kite). Equity first,
options later; paper and live trading; backtesting on historical candles.

Built so far: infrastructure, broker login, live ticks and live candles (published on NATS, stored in Postgres).
Next: strategies, orders and risk (in the `engine` binary, so far only its
live candle cache) and backtesting (in trader).

**Development phase:** until order management is built, the app runs only
locally and on a test server (tick and candle building tests, from 30 Nov
2026). Migrations, NATS subjects and APIs may change in place under v1, and
existing data may be dropped.

## Architecture

For the system overview, packages, flows and data, see [docs/README.md](docs/README.md) (start there after a break).

Target architecture: [fail-safe architecture](https://claude.ai/artifact/8TXHft4QtSBdwCubVW18Ch)
and [AI layer](https://claude.ai/artifact/NAyywH5Fi1DZNt5wiLdGy2) (MCP endpoint with OAuth login connected to Claude; Assistant runs from the CLI and a chat panel in the UI (Ctrl+K))
(owner only: the links are private and open only for the repo owner).

How Claude logs in to the MCP endpoint: [OAuth 2.1 flow](docs/architecture/oauth-flow.md)
(built and planned steps marked).

Four Go binaries from one repo, plus Postgres/TimescaleDB:

```
                 ┌──────────────────────────────┐
                 │ natsd                        │
                 │  NATS + JetStream  :4222     │◀──── nats://127.0.0.1:4222 ───────────────┐
                 │  /healthz          :8222     │                                           │
                 └──────────────▲───────────────┘                                           │
                                │ ticks, candles                                            │
                 ┌──────────────┴───────────────┐       ┌──────────────────────────────┐    │
  Zerodha  ───▶  │ marketd                      │       │ engine                       │    │
  (ws/REST)      │  ticks → candles (features)  │   ┌───┤  strategies, orders (planned)├────┤
                 │  /healthz /readyz  :8081     │   │   │  /healthz /readyz  :8082     │    │
                 └──────────────┬───────────────┘   │   └──────────────────────────────┘    │
                                │ writes            │                                       │
                                ▼                   │                                       │
                 ┌──────────────────────────────┐   │   ┌──────────────────────────────┐    │
                 │ Postgres 17 + TimescaleDB    │◀──┴───┤ trader                       ├────┘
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
- **engine** will run strategies (against its own in-memory candle cache),
  orders, risk and reconciliation, apart from trader so a trader deploy never
  interrupts live trading. So far it only fills that cache from marketd's
  `SNAPSHOT` stream; it does not start until marketd has created the stream.
- The binaries communicate **only through NATS subjects and Postgres**, never directly.
- **Planned:** `guardian` (kill switch, emergency exits), as a separate binary.

### Flow map

Every flow end to end: marketd on the left, NATS and Postgres, trader, then
engine and the planned guardian on the right. Solid boxes are built, amber is in progress, dashed is
planned (numbers are roadmap tasks).

![Flow map: marketd and trader side by side with shared NATS and Postgres](docs/architecture/flow-map.svg)

Source: [`docs/architecture/flow-map.html`](docs/architecture/flow-map.html)
(node and edge lists at the top of its script). After editing it, regenerate
the SVG with `node docs/architecture/flow-map-export.mjs`.

### Stack

| Concern    | Choice                                                                       |
| ---------- | ---------------------------------------------------------------------------- |
| HTTP       | Gin (marketd, engine, trader)                                                |
| Database   | Postgres 17 + TimescaleDB 2.17, `pgx/v5` pool                                |
| Queries    | **No ORM**: sqlc generates typed Go from SQL; hand-written pgx for hot paths |
| Migrations | goose, SQL files embedded in the binaries                                    |
| Messaging  | NATS + JetStream, its own binary (natsd, embedded nats-server)               |
| Scheduling | gocron v2 wrapper (IST, no overlapping runs, panic recovery)                 |
| Logging    | `log/slog` to stdout (text in dev, JSON in prod) and as JSON to NATS (`LOGS`) |
| AI         | official MCP Go SDK (MCP server), Anthropic Go SDK v2 (Assistant)            |
| Config     | env vars (`caarlos0/env`), `.env` file in dev                                |
| UI         | Angular 22 + Material, marked (answers), embedded in trader                  |

## Layout

```
cmd/natsd/main.go        NATS server binary (JetStream, monitoring /healthz)
cmd/marketd/main.go      market-data binary; serve() is the boot sequence
cmd/marketd/jobs.go      scheduleJobs(): every marketd background job
cmd/marketd/ticker.go    builds and runs the Kite ticker
cmd/engine/main.go       engine binary; serve() is the boot sequence
cmd/engine/jobs.go       scheduleJobs(): every engine background job
cmd/trader/main.go       API/UI binary; serve() is the boot sequence
cmd/trader/jobs.go       scheduleJobs(): every trader background job
cmd/trader/routes.go     registerRoutes(): every /api/v1 route
cmd/trader/migrate.go    `trader migrate up|down|status`
cmd/trader/user.go       `trader user ...`: manage login users from the CLI
cmd/trader/ask.go        `trader ask "question"`: ask the Assistant from the CLI
cmd/trader/eval.go       `trader eval [case...]`: run Assistant eval cases
internal/                features under <domain>/<feature>, shared infrastructure flat
  ai/                    read-only AI: tools, MCP server, Assistant
    assistant/           Provider interface (one agent loop per AI provider), saves every conversation
    claude/              Assistant on Claude (only Anthropic SDK importer)
    eval/                Assistant evals: fixed tool results per case, checks the run
    mcpserver/           serves the tools over MCP at /api/v1/mcp
    tools/               read-only tools for AI models, no MCP or provider code
  broker/                everything about broker connections
    account/             per-user broker API credentials (secret encrypted) + /api/v1/broker-accounts
    session/             broker login/callback, encrypted access token, connection status + /api/v1/broker-sessions
    zerodha/             Kite Connect: login URL, callback, revoke, public instruments file, ticker, historical candles (only gokiteconnect importer)
  config/                typed env config per binary, IST location
  crypt/                 encrypts small secrets at rest with SECRETS_KEY
  db/                    everything Postgres:
    migrations/          goose SQL migrations (embedded)
    queries/             SQL queries that sqlc turns into Go methods
    pool.go migrate.go   hand-written: connection pool, migrator, schema check
    db.go models.go *.sql.go   generated by `make sqlc`; never edit
  httpserver/            Gin router, middleware, /healthz /readyz, UI fallback, Run()
  logger/                slog setup: stdout + JSON to a given writer (logs.Publisher)
  market/                everything about market data
    calendar/            NSE/BSE trading days and session times (IST)
    candle/              OHLCV candles from live ticks, published every 100 ms, upserted every second; daily broker history sync (marketd)
    instrument/          platform instruments + broker token mappings, daily sync job (marketd)
    quote/               latest price per instrument in trader's memory + /api/v1/market/quotes
    ticker/              live ticks: broker websocket → NATS (marketd), Subscribe for consumers
  messaging/             NATS: server (run by natsd), client (reconnect/drain)
  scheduler/             gocron wrapper
  system/                process health and version
    buildinfo/           version info injected via -ldflags
    heartbeat/           service_heartbeats job + /api/v1/system/status (reference feature)
    logs/                every binary → LOGS stream (marketd creates it) → logs table, kept 7 days (trader) + /api/v1/system/logs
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

make dev                      # natsd, marketd, engine, trader in one terminal → http://localhost:8080
make web-dev                  # optional: Angular hot reload on :4200, /api proxied to :8080
```

`make dev` runs the `Procfile` with [goreman](https://github.com/mattn/goreman)
(pinned, via `go run`). Logs are prefixed per binary and Ctrl-C stops all four.
To run one binary on its own (e.g. under `make debug-trader`), start the rest
with `make dev procs="natsd marketd"`; `make run-natsd`, `run-marketd`,
`run-engine` and `run-trader` still run each in its own terminal. Code changes need a restart
(Ctrl-C, `make dev`).

The UI at `:8080` is whatever was last copied into `internal/ui/dist`; run
`make web` once (or use `make web-dev`) to see it. In dev mode Gin prints every
registered route at startup.

To connect Zerodha, create your own Kite Connect app (this repo ships no API
keys) at <https://developers.kite.trade> on the paid Connect plan (the free
Personal plan has no live or historical market data)
with redirect URL `http://localhost:8080/api/v1/broker-sessions/zerodha/callback`
(your host in production), save its API key and secret under Settings → Brokers,
then click Connect. Kite access tokens expire daily at 06:00 IST.

To try the Assistant, put an Anthropic API key in `CLAUDE_API_KEY` in `.env`
(not `ANTHROPIC_API_KEY`) and ask from the CLI; it uses the same read-only
tools as MCP, and API calls are billed per token:

```bash
go run ./cmd/trader ask "is my feed up?"
```

In the UI, press Ctrl+K (⌘K) or the round button bottom-right to ask in a
panel on any page; it calls `POST /api/v1/ai/ask` (`{"question": "..."}`). Every conversation is saved in `ai_conversations`
and `ai_messages` (read them with `make db-shell`).

`make eval` runs the Assistant against the fixed scenarios in
`internal/ai/eval/cases/` (each tool's result is frozen in the case; no
database connection, though `.env` still needs `DB_URL`) and checks which tools it called; `make eval
case=feed-stale-market-hours` runs one. It calls the model, so it costs a
little each run.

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

## Deployment

One Ubuntu 24.04 server runs everything: the four binaries as systemd
services, Postgres in Docker and Caddy in front for HTTPS. Releases are built
on your machine (`make build`: static binaries, UI embedded in trader) and
copied over SSH; the server needs no Go or Node.

```
your machine                         server
make deploy host=… ──rsync──▶ ~/trading-release/ ──release.sh──▶ /opt/trading/bin/
                                                                 /etc/systemd/system/*.service
Caddy :443 ──▶ trader 127.0.0.1:8080        env: /etc/trading/trading.env (mode 600)
Postgres (docker) 127.0.0.1:5432            data: /var/lib/trading (NATS), docker volume (Postgres)
```

Both automated steps run with `make` from your machine: `make server-setup` runs
`deploy/setup.sh` once per server, and `make deploy` runs `deploy/release.sh`
for every release. Each copies its script to the server with `rsync` and runs
it with `sudo` over `ssh`.

`deploy/release.sh` runs on the server as root: it applies migrations with
the new trader (`trader migrate up`), installs the binaries of the services
being restarted and the systemd units, restarts those services and checks
that they stay up.

### First-time server setup

Once per server. `<host>` is the server's SSH name (an entry in your
`~/.ssh/config`, or `user@ip`, with sudo rights); `trade.example.com` stands
for your domain. First:

- **DNS**: point an A record for the domain at the server's IP.
- **Cloud firewall**: most providers also filter traffic before it reaches the
  server (security group, firewall rules), often allowing only SSH. Allow
  inbound TCP 80 and 443 there. Without it the site just keeps loading and
  Caddy cannot get its certificate.

Then use option A, or option B to do the same by hand.

#### Option A: make, from your machine

Needs SSH login with your key and a user with sudo rights on the server.
Once, from your machine:

```bash
ls ~/.ssh/id_ed25519.pub || ssh-keygen -t ed25519   # create a key if you have none
ssh-copy-id ubuntu@203.0.113.10                     # adds it to the server's ~/.ssh/authorized_keys
ssh ubuntu@203.0.113.10                             # should log in without the server password
```

`ssh-copy-id` asks for the server password one last time. Then an entry in
`~/.ssh/config` gives the server a short name to use as `host=`:

```
Host trading-test
    HostName 203.0.113.10
    User ubuntu
```

First create the env file on the server: option B step 3. Then:

```bash
make server-setup host=<host> domain=trade.example.com   # steps 1, 2, 4-6 below
make deploy host=<host>                                  # step 7
make server-user host=<host> email=you@example.com       # step 8
```

`server-setup` copies `deploy/setup.sh` (and the files it needs) to the
server and runs it with sudo. It stops if `/etc/trading/trading.env` is
missing, and never writes it: the secrets in it are created on the server and
never leave it. Running it again is safe: everything else is brought back to
the state below. The binaries check the settings when they start.

#### Option B: by hand, on the server

1. **Packages and firewall** (if SSH listens on another port, allow that port instead of 22):

   ```bash
   sudo apt update && sudo apt install -y docker.io docker-compose-v2 caddy rsync
   sudo ufw allow 22/tcp && sudo ufw allow 80,443/tcp && sudo ufw enable
   ```

2. **User and directories**:

   ```bash
   sudo useradd --system --home /var/lib/trading --shell /usr/sbin/nologin trading
   sudo mkdir -p /opt/trading/bin /etc/trading
   ```

3. **Config**: from your machine,
   `scp .env.example deploy/docker-compose.yml deploy/trader-cli <host>:`, then on the server:

   ```bash
   sudo install -D -m 600 .env.example /etc/trading/trading.env
   sudo nano /etc/trading/trading.env
   ```

   Change these (the env file overrides the defaults in the systemd units):

   | Setting                  | Server value                                                     |
   | ------------------------ | ---------------------------------------------------------------- |
   | `APP_ENV`                | `prod` (Secure cookies, so login needs HTTPS)                    |
   | `LOG_LEVEL`              | `info`                                                           |
   | `LOG_FORMAT`             | `json`                                                           |
   | `PG_PASSWORD`            | strong password: `openssl rand -hex 24`                          |
   | `PG_PORT`                | `5432`                                                           |
   | `DB_URL`                 | `postgres://trading:<PG_PASSWORD>@localhost:5432/trading?sslmode=disable` |
   | `NATS_STORE_DIR`         | `/var/lib/trading/nats`                                          |
   | `HTTP_ADDR`              | `127.0.0.1:8080` (only Caddy reaches it)                         |
   | `PUBLIC_URL`             | `https://trade.example.com` (your domain, no path; for [Claude](#connect-claude)) |
   | `MARKETD_HEALTH_ADDR`    | `127.0.0.1:8081`                                                 |
   | `ENGINE_HEALTH_ADDR`     | `127.0.0.1:8082`                                                 |
   | `SECRETS_KEY`            | fresh key: `openssl rand -base64 32` (never reuse the dev one)   |
   | `CLAUDE_API_KEY`         | your Anthropic API key, for [the Assistant](#the-assistant)      |

4. **Postgres** (also rerun after `deploy/docker-compose.yml` changes; copy it again first):

   ```bash
   sudo install -m 644 docker-compose.yml /opt/trading/docker-compose.yml
   sudo docker compose --env-file /etc/trading/trading.env -f /opt/trading/docker-compose.yml up -d --wait
   ```

5. **Caddy**: replace `/etc/caddy/Caddyfile` with the lines below, then
   `sudo systemctl reload caddy`. Caddy gets and renews the TLS certificate
   on its own.

   ```
   trade.example.com {
       reverse_proxy 127.0.0.1:8080
   }
   ```

6. **Admin command helper**: `sudo install -m 755 trader-cli /usr/local/bin/`.
   `sudo trader-cli <command>` runs a trader command as the `trading` user
   with the service env (see `deploy/trader-cli`).

7. **First release**: from your machine, `make deploy host=<host>` (see below).
   Each service a release installs is also enabled to start on boot.

8. **App user**: on the server, `sudo trader-cli user create --email you@example.com`
   (asks for the password), then log in at `https://trade.example.com`.

### Every release

From your machine, on a clean checkout of what you want to ship:

```bash
make deploy host=<host>                     # all four services
make deploy host=<host> services=trader     # UI/API only
make deploy host=<host> services="marketd trader"
```

It asks for your sudo password once on the server. Migrations always run
first; if they fail, nothing is installed. Then only the binaries of the
services in `services` are installed and restarted, and each must still be
running 15 s later, or the release reports failure.

During market hours deploy only `services=trader`, and only when the release
has no new migration: a migration changes the schema under the running
marketd. Restart natsd and marketd outside market hours: a natsd restart drops
every client for a moment and a marketd restart pauses ticks (forming candles
are restored from Postgres).

### Start candle building

1. Create a Kite Connect app (paid Connect plan, for live and historical
   data) at <https://developers.kite.trade> with redirect
   URL `https://trade.example.com/api/v1/broker-sessions/zerodha/callback`
   (one app per redirect URL, so use a separate app from your local one).
2. In the UI: Settings → Brokers, save its API key and secret, then Connect.
   The first account saved in the app streams the live ticks (badge "Market
   data"); with several users, "Use for market data" on another user's card
   switches it at the ticker's next reconnect.
3. Kite tokens expire daily at 06:00 IST: click Connect again each trading day
   before 09:10. marketd picks up the new session without a restart.
4. Candle history (up to 10 years of 1d, 60 days of 1m) loads at the daily
   sync (16:00, 18:00 and 20:00 IST), which also replaces the day's tick-built
   candles with Kite's. To load it sooner, run `candle-history` on the Jobs
   page.

Check it during market hours:

```bash
curl -s 127.0.0.1:8081/readyz                     # marketd ready
curl -s 127.0.0.1:8082/readyz                     # engine ready
journalctl -u marketd -f                          # ticker connect, errors
sudo docker exec -it -e PGTZ=Asia/Kolkata trading-pg psql -U trading -d trading \
  -c "select timeframe, count(*), max(start_at) from candles group by 1 order by 1"
```

### Connect Claude

Claude (web or desktop) can ask trader questions through its MCP endpoint,
such as "is my feed up?". The tools only read. Their answers go to Anthropic.

1. `PUBLIC_URL` in `/etc/trading/trading.env` must be your domain (option B
   step 3). On a server set up earlier, with either option, add or change it with
   `sudo nano /etc/trading/trading.env`, then deploy the current release
   (`make deploy host=<host>`, see [Every release](#every-release)). Check it:

   ```bash
   curl -s https://trade.example.com/.well-known/oauth-authorization-server   # JSON with your domain in every URL
   curl -si -X POST https://trade.example.com/api/v1/mcp | head -1            # 401: a token is needed
   ```

2. In Claude's settings, add a custom connector with the URL
   `https://trade.example.com/api/v1/mcp`. Leave the client ID and secret
   empty.
3. Click Connect, log in to trader if asked, and approve.
4. Turn the connector on in a chat and ask "is my feed up?".

To disconnect it: Settings → Connected apps in the UI. On the server,
`sudo trader-cli user set-password --email you@example.com` (or `disable`)
disconnects every app of that user.

### The Assistant

The UI's Assistant (Ctrl+K on any page) needs an Anthropic API key in
`/etc/trading/trading.env`; without it trader logs
`assistant off: CLAUDE_API_KEY not set` at start and the panel answers
"not found". Add `CLAUDE_API_KEY=...` (and `CLAUDE_MODEL=...` for a model
other than the default) with `sudo nano /etc/trading/trading.env`, then
`sudo systemctl restart trader`. API calls are billed per token.

### Operating

```bash
systemctl status natsd marketd engine trader      # running? since when?
journalctl -u trader -f                           # follow logs (also: natsd, marketd, engine)
journalctl -u marketd --since "09:00" -p warning  # warnings and errors only
/opt/trading/bin/trader version                   # deployed version and commit
sudo trader-cli migrate status
sudo docker exec -it -e PGTZ=Asia/Kolkata trading-pg psql -U trading -d trading
```

Rollback: check out the previous commit and `make deploy` it.

Reset the database (development phase, after a migration was edited in place;
`migrate down` is refused when `APP_ENV=prod`). This deletes all data,
including users and broker keys:

```bash
sudo systemctl stop trader engine marketd
sudo docker compose --env-file /etc/trading/trading.env -f /opt/trading/docker-compose.yml down -v
sudo docker compose --env-file /etc/trading/trading.env -f /opt/trading/docker-compose.yml up -d --wait
# then from your machine: make deploy host=<host>, and redo step 8 and "Start candle building"
```

### Before real money

The test server only builds ticks and candles. Before it trades:

- **SSH**: key-only login (`PasswordAuthentication no`), ideally limited to your IP.
- **Backups**: `pg_dump` on a schedule, copied off the server.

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
