# CLAUDE.md

Guidance for Claude Code in this repo. Read `README.md` for architecture, stack,
setup and deployment; this file covers the rules and workflows for changing code.

## What this is

Algorithmic trading platform for Indian markets (Zerodha Kite). Go module
`github.com/accruett/trading`, two binaries plus Postgres 17/TimescaleDB and an
Angular UI. Currently **infrastructure only**; features are built on top.

- `cmd/marketd`: hosts embedded NATS + JetStream, owns market data. Health on `:8081`.
- `cmd/trader`: Gin API (`/api/v1`) + embedded Angular UI on `:8080`, trading
  logic, owns migrations (`trader migrate up|down|status`).
- `internal/<name>`: shared infrastructure, flat (`config`, `crypt`, `db`,
  `httpserver`, `logger`, `messaging`, `scheduler`, `ui`).
- `internal/<domain>/<feature>`: features, grouped by business domain:
  `broker/account` (broker API credentials), `user/auth` (app login and
  sessions), `system/{heartbeat,buildinfo}` (process health and version).
  A new domain gets a directory with its first feature. The package name is
  the leaf directory name; leaf names are unique across `internal/`. Rules:
  `docs/FEATURE_GUIDE.md` → Naming conventions.
- `docs/`: start at `docs/README.md`. `NOW.md` (status, in progress, next),
  `architecture/` (`overview.md` system + wiring, `packages.md`,
  `reference.md` routes/tables/NATS subjects), `flows/<domain>/` (one file per
  flow, folders match `internal/<domain>`; index in `flows/README.md`).
  Keep them current: any change to a flow, route, table, NATS subject or package
  responsibility updates the matching flow file, `reference.md` and `NOW.md` in
  the same commit; `make arch` refreshes the generated sections of
  `packages.md` and `make check` fails if they are stale. The same commit
  updates the flow map in `docs/architecture/flow-map.html` (a box's status
  `plan` → `wip` → `done`, new boxes and arrows), then
  `node docs/architecture/flow-map-export.mjs` regenerates the
  `flow-map.svg` shown in `README.md`.
- `web/`: Angular source; `make web` builds it into `internal/ui/dist` for embedding.

## Hard rules

- **Public repo**: never commit secrets, API keys, `.env`, or account data.
  New settings get a placeholder in `.env.example` only.
- **Never edit generated sqlc code**: `internal/db/db.go`, `internal/db/models.go`,
  `internal/db/*.sql.go`. Change `internal/db/queries/*.sql` or migrations, then `make sqlc`.
- **Never edit an applied migration**; add a new one (`make migration name=...`).
  Fix forward; `migrate down` is refused in prod.
- Servers never migrate on start, and refuse to start with pending migrations.
- The two binaries talk **only via NATS subjects and Postgres**, never directly.
- Only `marketd` creates/updates JetStream streams (`js.CreateOrUpdateStream`
  in its `serve()` right after the NATS client connects).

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
go test -race -run TestName ./internal/<pkg>   # single test
```

Run `make fmt lint test` after Go changes; `make sqlc-check` if SQL changed.

## Adding a feature

Full step-by-step guide (which blocks a feature needs, build order, diagrams):
`docs/FEATURE_GUIDE.md`. Follow `internal/system/heartbeat` (the reference feature
package) and `internal/broker/account` (Store + handler, but don't copy its
test-only interface; see Abstractions under Code conventions):

1. **SQL**: schema change → `make migration name=<snake_case>` in
   `internal/db/migrations`; queries → `internal/db/queries/<feature>.sql`
   with sqlc annotations; then `make sqlc`. Hot paths (bulk upserts, `COPY`,
   Timescale functions) are hand-written pgx in the feature package, on the same pool.
2. **Package** `internal/<domain>/<feature>/`:
   - jobs: `Schedule(ctx, sched, queries, ...)` registering via `scheduler.Cron/Every`;
     jobs must honour their `ctx`.
   - HTTP: `RegisterRoutes(api *gin.RouterGroup, ...)` with a `handler` struct
     holding dependencies; one method per endpoint.
3. **Wire it** in `cmd/trader` (or `cmd/marketd`): jobs as one call in
   `scheduleJobs()` (`jobs.go`), routes as one line in `registerRoutes()`
   (`cmd/trader/routes.go`); other components in `serve()` (`main.go`).
4. **Docs**: in the same commit, add or update the flow file in `docs/flows/<domain>/`
   (and its row in `flows/README.md`), `docs/architecture/reference.md`
   (routes, tables, NATS subjects), `docs/NOW.md` (status) and the flow map
   (`docs/architecture/flow-map.html`, then export the SVG), then run `make arch`.
5. Config: add fields to `internal/config` (env tags via `caarlos0/env`) and
   document them in `.env.example` (no inline comments: systemd reads them as values).

## Code conventions

- **Time**: store `timestamptz` only, DB sessions are UTC; calendar days with no
  time of day (instrument expiry) are `date`. Use `config.IST` for
  market-hours logic; cron expressions are evaluated in IST. Never depend on
  the machine or session timezone: SQL that groups by hour or day passes IST
  explicitly (`time_bucket(..., 'Asia/Kolkata')` or an IST `origin`, see
  `docs/TIMESCALEDB_GUIDE.md` §3.2), never `::date` on a `timestamptz`.
  Anything a human reads (UI, CLI, logs, `make db-shell`) shows IST.
- **API**: map DB models to response structs (DB columns are not the API).
  Errors are JSON `{"error": "..."}`; attach the real error with `c.Error(err)`
  (logged, never sent to the client).
- **Transactions**: `pgx.BeginFunc` + `db.New(tx)`.
- **NATS subjects**: `<domain>.v<N>.<type>[.<qualifier>...]`; incompatible
  changes get a new version side by side.
- **Lifecycle**: `defer` each component's cleanup right after it starts so
  shutdown runs in reverse dependency order.
- **Logging**: `log/slog`, pass `*slog.Logger` explicitly; structured key/value pairs.
- **Abstractions**: use concrete types by default. Add an interface only for a
  second real implementation or to keep a broker SDK out of a package, never
  just for test fakes. Existing test-only interfaces are known debt: don't copy
  them. Details: `docs/FEATURE_GUIDE.md` → Naming conventions → Interfaces.
- **Errors**: wrap with `fmt.Errorf("...: %w", err)`; use `errors.Is/As` (errorlint).
- **Imports**: three groups: stdlib / third-party / `github.com/accruett/trading`.
- **Docs**: every package has a package comment and exported symbols are
  documented (revive enforces it).
- **Tests**: unit tests next to code; tests needing Postgres use
  `//go:build integration`.
