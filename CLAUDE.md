# CLAUDE.md

Guidance for Claude Code in this repo. `README.md` and `docs/` cover
architecture, setup and deployment; this file covers the rules and workflows
for changing code.

## What this is

Algorithmic trading platform for Indian markets (Zerodha Kite). Go module
`github.com/accruett/trading`, four binaries plus Postgres 17/TimescaleDB and an
Angular UI. What each binary owns and the rules between them:
`docs/architecture.md`; every package: `docs/packages.md` (generated).

- `cmd/<binary>`: `natsd` (NATS server, no app logic), `marketd` (market
  data), `engine` (strategies, orders, risk; so far its candle cache),
  `trader` (API + UI on `:8080`, AI layer, migrations). Planned: `guardian`.
  Trading logic goes into engine and guardian, never into trader, so trader
  deploys never interrupt live trading.
- `internal/<name>`: shared infrastructure, flat (`config`, `db`, `messaging`, ...).
- `internal/<domain>/<feature>`: features, grouped by business domain. A new
  domain gets a directory with its first feature. The package name is the leaf
  directory name; leaf names are unique across `internal/`.
  A domain's core types may live in the domain directory itself, as package
  `<domain>` (`internal/strategy`), when its features all build on them.
  Many features of one kind share a group directory,
  `internal/<domain>/<group>/<feature>` (`internal/strategy/collection/macross`).
- `docs/`: index in `docs/README.md`. Write each fact once and link to it.
  A commit updates a doc only when it changes a fact that doc states:
  how a feature works or a known gap → its `docs/flows/<domain>/<feature>.md`
  (a new feature package gets a new flow file and a line in `flows/README.md`);
  a new or removed route, table, NATS subject or stream → its line in
  `docs/reference.md` (columns live in migrations, payloads on the Go struct
  that carries them); what a package does → its package comment, then
  `make arch` (`make check` fails if `docs/packages.md` is stale);
  a binary, boundary or rule that always holds → `docs/architecture.md`;
  deploy steps → `docs/deployment.md` (keep Option A and B in sync);
  setup or make targets → `docs/development.md`.
  Refactors, renames and fixes that change none of these touch no docs.
  The repo is public: every link must work for any reader.
  The flow map (`docs/flow-map/`) is the owner's roadmap: never part of a
  feature commit; the owner updates it at milestones, then `make flowmap`.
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
make arch              # regenerate the generated parts of docs/packages.md
make check             # sqlc-check + arch-check + lint + Go tests + Angular tests (CI adds the UI build and integration tests)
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

- **Time**: store `timestamptz` only, never plain `timestamp`; calendar days with
  no time of day (instrument expiry) are `date`. Reads are IST by default:
  `internal/config` sets `time.Local` and `db.Connect` the session timezone,
  whatever the machine's timezone. Don't convert to UTC before storing.
  Still UTC in Go: `date` columns (midnight UTC) and times parsed from text
  ending in `Z`. So code that needs an hour, weekday or date converts with
  `.In(config.IST)` first; the start of a day, also a `date`'s, is
  `calendar.DayStart(t)`.
  Migrations and other direct sessions run in UTC: there use
  `AT TIME ZONE 'Asia/Kolkata'` before taking a date.
  Compare times with `Equal`, never `==`. `time_bucket` ignores the session timezone:
  pass it `'Asia/Kolkata'` or an IST `origin`. Cron expressions are evaluated in IST.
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
