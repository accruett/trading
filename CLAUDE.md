# CLAUDE.md

Guidance for Claude Code in this repo. Read `README.md` for architecture, stack,
setup and deployment; this file covers the rules and workflows for changing code.

## What this is

Algorithmic trading platform for Indian markets (Zerodha Kite). Go module
`github.com/accruett/trading`, four binaries plus Postgres 17/TimescaleDB and an
Angular UI. Built: infrastructure, broker login, live ticks, in-memory candles,
AI tools over MCP, the Assistant from the CLI (`trader ask`).

- `cmd/natsd`: the NATS + JetStream server (`:4222`) every binary connects to;
  health is the server's own `/healthz` on `:8222`. No app logic.
- `cmd/marketd`: owns market data. Health on `:8081`.
- `cmd/engine`: will own strategies, orders, risk and reconciliation; so far
  only its live candle cache. Health on `:8082`.
- `cmd/trader`: Gin API (`/api/v1`) + embedded Angular UI on `:8080`, owns
  migrations (`trader migrate up|down|status`); backtests will run here.
- Planned, not built: `cmd/guardian` (kill switch, emergency exits). Trading
  logic goes into engine and guardian, never into trader, so trader deploys never interrupt live
  trading.
- `internal/<name>`: shared infrastructure, flat (`config`, `crypt`, `db`,
  `httpserver`, `logger`, `messaging`, `scheduler`, `ui`).
- `internal/<domain>/<feature>`: features, grouped by business domain:
  `broker/account` (broker API credentials), `user/auth` (app login and
  sessions), `system/{heartbeat,buildinfo}` (process health and version),
  `ai/{tools,mcpserver}` (read-only AI tools, served over MCP),
  `ai/{assistant,claude}` (the Assistant: saved conversations, provider
  interface; the Claude agent loop, only Anthropic SDK importer).
  A new domain gets a directory with its first feature. The package name is
  the leaf directory name; leaf names are unique across `internal/`.
- `docs/`: start at `docs/README.md`. `architecture/` (`overview.md` system +
  wiring, `packages.md`, `reference.md` routes/tables/NATS subjects),
  `flows/<domain>/` (one file per feature package, folders match
  `internal/<domain>`; index in `flows/README.md`). Write each fact once:
  columns, payloads and stream settings only in `reference.md`.
  Keep them current: any change to a flow, route, table, NATS subject or package
  responsibility updates the matching flow file and `reference.md` in the
  same commit; `make arch` refreshes the generated sections of
  `packages.md` and `make check` fails if they are stale. The same commit
  updates the flow map in `docs/architecture/flow-map.html` (a box's status
  `plan` → `wip` → `done`, new boxes and arrows), then
  `node docs/architecture/flow-map-export.mjs` regenerates the
  `flow-map.svg` shown in `README.md`.
- `web/`: Angular source; `make web` builds it into `internal/ui/dist` for embedding.

## Development phase (until order management)

The app stays in development mode until order management is built. Until then
there is no production data to protect:

- **Migrations may be edited in place** when needed; no fix-forward migration
  just to change something not yet shipped. After editing one, reset the
  database (`migrate down` then `up`, or recreate it) instead of patching data.
- **Everything stays under v1**: NATS subjects, API routes (`/api/v1`) and
  streams change in place; no v2 side by side.
- **Existing data can be dropped**: no backfills or compatibility code for old
  rows or messages.
- **Deployment**: local, plus a test server from 2026-11-30 for tick and
  candle building tests only. Its data is disposable.

The rules below marked *(after order management)* apply once order management
lands; this section is removed then.

## Hard rules

- **Public repo**: never commit secrets, API keys, `.env`, or account data.
  New settings get a placeholder in `.env.example` only.
- **Never edit generated sqlc code**: `internal/db/db.go`, `internal/db/models.go`,
  `internal/db/*.sql.go`. Change `internal/db/queries/*.sql` or migrations, then `make sqlc`.
- **Never edit an applied migration** *(after order management)*; add a new
  one (`make migration name=...`). Fix forward; `migrate down` is refused in prod.
- Servers never migrate on start, and refuse to start with pending migrations.
- The binaries talk **only via NATS subjects and Postgres**, never directly.
- Only `marketd` creates/updates JetStream streams (`js.CreateOrUpdateStream`
  in its `serve()` right after the NATS client connects); natsd only hosts them.

## Commands

```bash
make test              # Go unit tests, -race
make lint              # golangci-lint v2 (run via go run, pinned)
make fmt               # gofmt + goimports grouping
make sqlc              # regenerate internal/db from queries + migrations
make arch              # regenerate the generated parts of docs/architecture/packages.md
make check             # sqlc-check + arch-check + lint + Go tests + Angular tests (CI)
make up                # start local Postgres (docker compose, needs .env)
make migrate-up        # apply migrations
make test-integration  # //go:build integration tests; needs `make up` + migrated DB
make web-test          # Angular unit tests (Vitest)
make security-check    # govulncheck + npm audit + gitleaks history scan (needs network)
go test -race -run TestName ./internal/<pkg>   # single test
```

Run `make fmt lint test` after Go changes; `make sqlc-check` if SQL changed.

## Wiring and config

- Jobs are registered in `scheduleJobs()` (`cmd/<binary>/jobs.go`), routes in
  `registerRoutes()` (`cmd/trader/routes.go`), everything else in `serve()`
  (`main.go`).
- New config fields go in `internal/config` (env tags via `caarlos0/env`) and
  get a placeholder in `.env.example` (no inline comments: systemd reads them
  as values).

## Code conventions

- **Time**: store `timestamptz` only, DB sessions are UTC; calendar days with no
  time of day (instrument expiry) are `date`. Use `config.IST` for
  market-hours logic; cron expressions are evaluated in IST. Never depend on
  the machine or session timezone: SQL that groups by hour or day passes IST
  explicitly (`time_bucket(..., 'Asia/Kolkata')` or an IST `origin`), never
  `::date` on a `timestamptz`.
  Anything a human reads (UI, CLI, logs, `make db-shell`) shows IST.
- **API**: map DB models to response structs (DB columns are not the API).
  Errors are JSON `{"error": "..."}`; attach the real error with `c.Error(err)`
  (logged, never sent to the client).
- **Transactions**: `pgx.BeginFunc` + `db.New(tx)`.
- **SQL**: queries go in `internal/db/queries/*.sql` → `make sqlc`, bulk loads
  included (`:copyfrom`, `:batchone`). Only what sqlc can't express (dynamic
  tables, Timescale functions) is hand-written pgx in the owning feature
  package, on the same pool.
- **Jobs**: register through `scheduler.Cron/CronOnStart/Every/Once`; honour the job `ctx`.
  Job names are unique within each binary (one name, one job): the UI runs a
  job by service + name, and the scheduler refuses a name registered twice.
  A job that also runs on start uses `CronOnStart`, not a second job.
- **NATS subjects**: `<domain>.v<N>.<type>[.<qualifier>...]`; incompatible
  changes get a new version side by side *(after order management; until
  then change v1 in place)*.
- **Lifecycle**: `defer` each component's cleanup right after it starts so
  shutdown runs in reverse dependency order.
- **Logging**: `log/slog`, pass `*slog.Logger` explicitly; structured key/value pairs.
- **Abstractions**: use concrete types by default. Add an interface only for a
  second real implementation or to keep a broker or AI provider SDK out of a
  package, never just for test fakes. Existing test-only interfaces are known
  debt: don't copy them.
- **Errors**: wrap with `fmt.Errorf("...: %w", err)`; use `errors.Is/As` (errorlint).
- **Imports**: three groups: stdlib / third-party / `github.com/accruett/trading`.
- **Docs**: every package has a package comment and exported symbols are
  documented (revive enforces it).
- **Tests**: unit tests next to code; tests needing Postgres use
  `//go:build integration`.
