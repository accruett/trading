# Feature implementation guide

How to add a feature to this repo, step by step: which building blocks a
feature needs, in what order to build them, and when a block is worth adding.
`CLAUDE.md` has the hard rules; `docs/architecture/` and `docs/flows/` show the system as it
is. This guide is the workflow in between.

Use it by hand, or one step at a time with Claude Code, e.g.
_"Follow docs/FEATURE_GUIDE.md step 5 for the instruments feature; plan first."_
Building one block per step (and reading the diff) is the fastest way to learn
the patterns.

Steps are numbered in build order: each one only depends on steps before it.

## Contents

- [Mental model](#mental-model)
- [Step 0: decide the operations and pick the blocks](#step-0-decide-the-operations-and-pick-the-blocks)
- [Build order](#build-order)
- [Steps 1–11](#step-1-schema-migration)
- [Request flow](#request-flow)
- [Naming conventions](#naming-conventions)
- [Example feature shapes](#example-feature-shapes)
- [Trading-specific checks](#trading-specific-checks)
- [Pre-commit checklist](#pre-commit-checklist)

## Mental model

A feature is a Go package, `internal/<domain>/<feature>/`, grouped by **what it is
about**, not by role. Inside it, each layer translates data and errors into its
own vocabulary and knows nothing about the layers above it:

| Layer                  | Speaks     | Data shape                     | Errors                            |
| ---------------------- | ---------- | ------------------------------ | --------------------------------- |
| sqlc (`internal/db`)   | SQL rows   | `db.BrokerAccount` (generated) | `pgx.ErrNoRows`, driver errors    |
| Store (`store.go`)     | the domain | `Credentials`, `Summary`       | `ErrNotFound`, wrapped errors     |
| Handler (`handler.go`) | HTTP       | `summaryResponse` (JSON tags)  | status codes + `{"error": "..."}` |

If `store.go` imports `gin`, or `handler.go` imports `pgx`, a layer is leaking.

Coming from Rails:

| Rails                       | Here                                              |
| --------------------------- | ------------------------------------------------- |
| `rails g migration`         | `make migration name=...`                         |
| ActiveRecord model + scopes | SQL in `internal/db/queries/*.sql` → `make sqlc`  |
| Model / service object      | `Store` (or `Service`) in the feature package     |
| Controller                  | `handler` struct, one method per endpoint         |
| Serializer / jbuilder       | response structs with `json` tags                 |
| `routes.rb`                 | `RegisterRoutes` + one line in `registerRoutes()` |
| ActiveJob / Sidekiq         | `Schedule()` + `scheduler.Cron/Every`             |
| ActionCable / pub-sub       | NATS subjects                                     |
| `config/initializers`       | `serve()` in `cmd/*/main.go`, wired by hand       |
| Duck typing                 | small interfaces, satisfied implicitly            |

## Step 0: decide the operations and pick the blocks

Before writing code, write one line per **operation** the app needs (not per
HTTP verb), e.g. for broker accounts: _save credentials_, _list without secret_,
_get with secret (server only)_, _delete_. Then decide **which binary owns it**:

- `marketd`: market data (instruments, ticks, candles), JetStream streams.
- `trader`: users, API/UI, orders, positions, trading logic, migrations.
- The binaries never call each other: they share data through NATS and Postgres.

Then read each row left to right, top row first. Each box says when to build
that block; skip the dashed ones whose condition doesn't hold. Solid boxes
are always built.

```mermaid
%%{init: {"theme": "base", "themeVariables": {"primaryColor": "#e8eefc", "primaryTextColor": "#1a1a1a", "primaryBorderColor": "#5b7bd5", "lineColor": "#6f86a8"}}}%%
flowchart TB
    subgraph row1 [" "]
        direction LR
        s0["<b>0. Plan</b><br/>Always:<br/>list operations,<br/>pick the binary"]
        s1["<b>1. Migration</b><br/>Build if:<br/>the feature<br/>stores data"]
        s2["<b>2. sqlc queries</b><br/>Build if:<br/>the feature reads<br/>or writes the DB"]
        s3["<b>3. Hand-written pgx</b><br/>Build if:<br/>bulk insert, COPY<br/>or Timescale functions"]
        s0 --> s1 --> s2 --> s3
    end

    subgraph row2 [" "]
        direction LR
        s4["<b>4. Config</b><br/>Build if:<br/>a new setting<br/>or secret"]
        s5["<b>5. Domain + Store</b><br/>Build if:<br/>logic beyond a query,<br/>several callers,<br/>DB types to hide,<br/>or tests without a DB"]
        s6["<b>6. Handler</b><br/>Build if:<br/>the UI or an API<br/>needs it"]
        s7["<b>7. Scheduled job</b><br/>Build if:<br/>it runs on a timer"]
        s4 --> s5 --> s6 --> s7
    end

    subgraph row3 [" "]
        direction LR
        s8["<b>8. NATS subject</b><br/>Build if:<br/>data crosses between<br/>marketd and trader"]
        s9["<b>9. Wire in serve</b><br/>Always"]
        s10["<b>10. UI</b><br/>Build if:<br/>users interact<br/>with it"]
        s11["<b>11. Docs + checks</b><br/>Always:<br/>flows, reference, NOW.md,<br/>make arch, make check"]
        s8 --> s9 --> s10 --> s11
    end

    row1 --> row2 --> row3

    classDef optional stroke-dasharray: 5 5
    class s1,s2,s3,s4,s5,s6,s7,s8,s10 optional
    style row1 fill:none,stroke:none
    style row2 fill:none,stroke:none
    style row3 fill:none,stroke:none
```

## Build order

Build bottom-up: each step compiles and is testable before the next one
starts. Dashed boxes are optional (see "When" in each step).

```mermaid
%%{init: {"theme": "base", "themeVariables": {"primaryColor": "#e8eefc", "primaryTextColor": "#1a1a1a", "primaryBorderColor": "#5b7bd5", "lineColor": "#6f86a8"}}}%%
flowchart LR
    s0[0 Operations<br/>+ owning binary] --> s1[1 Migration]
    s1 --> s2[2 sqlc queries]
    s2 -.-> s3[3 Hand-written pgx]
    s2 --> s5[5 Domain + Store]
    s3 -.-> s5
    s4[4 Config] -.-> s5
    s5 --> s6[6 Handler]
    s5 -.-> s7[7 Job]
    s5 -.-> s8[8 NATS]
    s6 --> s9[9 Wire in serve]
    s7 -.-> s9
    s8 -.-> s9
    s9 --> s10[10 UI]
    s10 --> s11[11 Docs + make check]

    classDef optional stroke-dasharray: 5 5
    class s3,s4,s7,s8,s10 optional
```

Step 5 is optional too: without a Store, the handler or job uses
`*db.Queries` directly (heartbeat does this).

---

### Step 1: Schema (migration)

**When:** the feature stores anything new or changes a table.

**Files:** `internal/db/migrations/NNNNN_<name>.sql` via
`make migration name=<snake_case>`. There is one migration set for the whole
database, applied by `trader migrate`, even for tables only `marketd` uses.

**Checklist:**

- `-- +goose Up` and `-- +goose Down` sections; Down must undo Up.
- Times are `timestamptz`; sessions are UTC. Queries that group by hour or
  day pass IST explicitly (`TIMESCALEDB_GUIDE.md` §3.2); never `::date` on a
  `timestamptz`.
- A calendar day with no time of day (an instrument's expiry) is `date`, not
  `timestamptz`, so it can't shift a day between IST and UTC.
- Foreign keys to `users(id)` with `ON DELETE CASCADE` for per-user data.
- Unique constraints that encode business rules (one account per user per
  broker = `UNIQUE (user_id, broker)`), so the DB enforces them.
- Enumerations that change often (brokers, exchanges) are validated in Go,
  not with a `CHECK`, so adding a value needs no migration.
- Money and prices are `bigint` **paise** (₹1 = 100), never `numeric` or
  `float`. Name the columns for the unit: `price_paise`, `pnl_paise`.
- Time-series data (completed intraday candles): make it a Timescale
  hypertable. Daily candles (`candles_1d`, from the broker) are small: a
  plain table keyed by `date`. Live ticks are never stored (see
  [Trading-specific checks](#trading-specific-checks)).
- Never edit an applied migration; add a new one.

**Test:** `make migrate-up`, then `trader migrate status`.

**Reference:** `00004_broker_accounts.sql`, `00002_service_heartbeats.sql`.

### Step 2: Queries (sqlc)

**When:** always after step 1, unless the only access is a hot path (step 3).

**Files:** `internal/db/queries/<feature>.sql`, then `make sqlc`.
Never edit the generated `internal/db/*.go`.

**Checklist:**

- One query per operation, annotated: `-- name: GetBrokerAccount :one`
  (`:one`, `:many`, `:exec`, `:execrows` when you need "was anything affected").
- Every per-user query filters by `user_id`. Scoping lives in SQL, not in
  the caller's goodwill.
- Upserts: `INSERT ... ON CONFLICT ... DO UPDATE`.
- Select only the columns you need.

**Test:** `make sqlc-check` (generated code matches the SQL).

**Reference:** `internal/db/queries/broker_accounts.sql`.

### Step 3: Hand-written pgx (hot paths)

**When:** sqlc is too slow or can't express it: bulk inserts (`COPY`) such
as historical candles, large upserts such as the instruments list, Timescale
functions (`time_bucket`). Most features skip this step.

**Checklist:**

- Lives in the feature package, uses the same `*pgxpool.Pool`.
- `pool.CopyFrom` for bulk inserts; batch rather than row-by-row.
- Still scoped, still wrapped errors, still covered by an integration test.
- Called by the Store (step 5) or a job (step 7), like the sqlc queries.

### Step 4: Config

**When:** the feature needs a setting or a secret (Kite API base URL,
sync time, a key). Built before the Store, handler or job that reads it.

**Checklist:**

- Field on the binary's struct in `internal/config` with an `env` tag
  (`envDefault` or `required,notEmpty`).
- Placeholder in `.env.example`, no inline comments (systemd reads them as
  values). Never commit real values.
- Secret types redact themselves (see `config.SecretKey`).
- Per-user secrets (broker credentials, access tokens) go in the DB,
  encrypted with `internal/crypt`, not in config.
- Pass values into constructors (`NewStore(queries, cfg.SecretsKey.Key())`);
  feature packages don't read the environment themselves.

**Test:** `internal/config/config_test.go`.

### Step 5: Domain types + Store

**When:** add a Store if **any** of these is true, otherwise skip it and use
`*db.Queries` directly:

| Reason                     | Example                                            |
| -------------------------- | -------------------------------------------------- |
| Logic beyond a plain query | encrypt/decrypt, transactions over several queries |
| Error translation          | `pgx.ErrNoRows` → `ErrNotFound`                    |
| More than one caller       | a handler and a job, or another package            |
| DB types to hide           | ciphertext columns, internal IDs                   |

**Note:** don't declare an interface over `*db.Queries` just to test a handler
without a DB. `internal/user/auth` does this today (`sessionStore`, `userStore`),
but it is known debt, not a pattern to copy. See Naming conventions → Interfaces.

**Files:** `internal/<domain>/<feature>/store.go` (named after the type it holds).

**Checklist:**

- Package comment at the top of the package's main file.
- Sentinel errors: `var ErrNotFound = errors.New("<feature>: not found")`.
- Domain types: plain Go names (`APIKey`, not `ApiKey`), no `json` tags.
  Separate types when callers need different views (`Credentials` has the secret,
  `Summary` does not).
- Types holding secrets implement `String`, `GoString` and `LogValue` to
  redact them (see `account.Credentials`, `config.SecretKey`).
- `type Store struct` with unexported dependency fields, and a
  `NewStore(deps...) *Store` constructor. Return the concrete type.
- One method per operation; `ctx context.Context` first, `userID` next for
  per-user data. Each method: call sqlc (or the step 3 functions), apply
  rules, translate errors, wrap the rest with `fmt.Errorf("verb thing: %w", err)`,
  return domain types.
- Transactions: `pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { q := db.New(tx); ... })`.
  (The Store then needs the pool too, not only `*db.Queries`.)
- No `gin`, no HTTP status codes, no JSON.

**Test:** `store_integration_test.go` with `//go:build integration`, against
the real DB (`make up`, `make migrate-up`, `make test-integration`). Cover the
user scoping: user B must not see user A's rows.

**Reference:** `internal/broker/account/store.go`.

### Step 6: Handler + RegisterRoutes

**When:** the UI or an API client needs the feature.

**Files:** `internal/<domain>/<feature>/handler.go`.

**Checklist:**

- Hold dependencies as concrete types in named fields, not embedded:
  `type handler struct { store *Store }`, or `queries *db.Queries` when there
  is no Store. Don't add an interface just for tests (see Naming conventions →
  Interfaces).
- `RegisterRoutes(group *gin.RouterGroup, deps...)` builds the handler and
  maps routes to methods. Pass the `authed` group unless the route must work
  without a login: then take `api`.
- Routes follow resources: `GET /things`, `GET /things/:id`,
  `PUT /things/:id` (upsert), `POST /things` (create, server picks the ID),
  `DELETE /things/:id`.
- Request and response structs with `json` tags, separate from domain types.
- Each method:
  1. user from the session: `auth.CurrentUser(c).ID`, never from the request;
  2. bind and validate (`c.ShouldBindJSON`, trim, length limits) → 400;
  3. call the store with `c.Request.Context()`;
  4. map errors: known sentinels → 404/409/...; anything else →
     `_ = c.Error(err)` + 500 with a generic message;
  5. map domain → response struct, `c.JSON(...)` or `c.Status(204)`.
- A doc comment on each method with its route, e.g. `// PUT /api/v1/broker-accounts/:broker`.

**Test:** `httptest` requests through a real Gin router. Tests that need
Postgres use `//go:build integration`; test pure mapping and validation in
plain unit tests. Cover 400/404/500 paths where you can trigger them, and
assert secrets never appear in responses.

**Reference:** `internal/system/heartbeat/handler.go`. `internal/broker/account/handler.go`
shows the endpoint structure, but its `accountStore` and `fakeStore` are known
debt.

### Step 7: Scheduled job

**When:** something runs on a timer: daily instrument sync, session cleanup,
end-of-day reports.

**Files:** `internal/<domain>/<feature>/<feature>.go` or a file named after the job
(`cleanup.go`).

**Checklist:**

- `Schedule(ctx, sched *scheduler.Scheduler, deps...) error` registering via
  `sched.Cron(name, expr, fn)` (expressions are evaluated in IST) or
  `sched.Every(name, d, fn)`.
- The job function honours its `ctx` (pass it to every DB/HTTP call).
- The scheduler already prevents overlapping runs, recovers panics and logs
  each run; don't add your own locking for that.
- Make jobs idempotent: a rerun after a crash must not duplicate data
  (upserts, `ON CONFLICT DO NOTHING`).
- Market-hours logic uses `config.IST`; remember exchange holidays.
- If the first run must succeed for the service to work, run it once in
  `Schedule` and return its error (heartbeat does this).

**Test:** unit-test the job function directly with a fake; the scheduler
wrapper is already tested.

**Reference:** `internal/system/heartbeat/heartbeat.go`, `internal/user/auth/cleanup.go`.

### Step 8: NATS subject

**When:** data must cross between `marketd` and `trader` (ticks, instrument
updates, order events).

**Checklist:**

- Subject: `<domain>.v<N>.<type>[.<qualifier>...]`, most specific last, e.g.
  `market.v1.tick.NSE.INFY`. Incompatible payload changes get `v2` side by side.
- Define the payload struct and subject constant in one place both binaries
  import (a small shared package), never by copy.
- Core NATS for fire-and-forget (live ticks); JetStream when consumers must
  not miss messages (order events).
- Streams are created only by `marketd`, with `js.CreateOrUpdateStream` in its
  `serve()` right after the NATS client connects.
- Subscribers honour `ctx` and are drained on shutdown (`messaging.Close`).
- A DB write and a publish are not atomic. If an event must not be lost
  (order placed, fill), write it to the DB first and publish after commit, or
  use an outbox table that a publisher drains; consumers must tolerate
  duplicates.

**Test:** an in-process NATS server (`messaging.StartServer` +
`ConnectInProcess`) in the test.

**Reference:** `internal/messaging`, `cmd/marketd/main.go`.

### Step 9: Wire it in `cmd/`

**When:** always.

In `cmd/trader` (or `cmd/marketd`), `serve()` in `main.go` is the boot
sequence; jobs live in `jobs.go` and routes in `routes.go`. Constructing
things there is the dependency injection; there is no container.

- Construct the Store next to its use: `account.NewStore(queries, key)`.
- Jobs: one `Schedule(...)` call in `scheduleJobs()` (`cmd/*/jobs.go`);
  `serve()` calls `sched.Start()` right after it returns.
- Routes: one line in `registerRoutes()` (`cmd/trader/routes.go`), on
  `authed` unless public or the package adds its own auth per route.
- Anything with a cleanup: `defer` it right after it starts.

### Step 10: UI

**When:** users interact with the feature.

- Page under `web/src/app/pages/<feature>/`, route in `app.routes.ts`.
- API types mirror the handler's response structs (snake_case JSON).
- `make web-test`, then `make web` to embed the build.

**Reference:** `web/src/app/pages/broker-accounts/`.

### Step 11: Docs + checks

**When:** always, in the same commit.

- `docs/flows/<domain>/`: add or update the flow file (and its row in `flows/README.md`).
- `docs/architecture/reference.md`: API/UI routes, tables, NATS subjects.
- `docs/NOW.md`: status.
- `make arch` to refresh the generated sections.
- New package? Add it to the Layout block in `README.md`.
- `make fmt lint test`, `make test-integration`, then `make check`.

## Request flow

One authenticated request end to end, with the error path.

```mermaid
%%{init: {"theme": "base", "themeVariables": {"actorBkg": "#e8eefc", "actorBorder": "#5b7bd5", "actorTextColor": "#1a1a1a", "actorLineColor": "#6f86a8", "signalColor": "#6f86a8", "signalTextColor": "#6f86a8", "labelBoxBkgColor": "#e8eefc", "labelBoxBorderColor": "#5b7bd5", "labelTextColor": "#1a1a1a", "loopTextColor": "#6f86a8", "sequenceNumberColor": "#ffffff"}}}%%
sequenceDiagram
    autonumber
    participant UI as Angular UI
    participant G as Gin router
    participant MW as auth.RequireUser
    participant H as handler
    participant S as Store
    participant Q as db.Queries (sqlc)
    participant PG as Postgres

    UI->>G: PUT /api/v1/broker-accounts/zerodha {api_key, api_secret}
    G->>MW: session cookie
    MW->>PG: look up session by token hash
    alt no or expired session
        MW-->>UI: 401 {"error": ...}
    end
    MW->>H: user in gin context
    H->>H: bind + validate JSON (400 on failure)
    H->>S: Save(ctx, userID, Account)
    S->>S: encrypt secret (internal/crypt)
    S->>Q: UpsertBrokerAccount(params)
    Q->>PG: INSERT ... ON CONFLICT DO UPDATE
    PG-->>Q: ok / error
    Q-->>S: error (pgx)
    S-->>H: nil / wrapped error / ErrNotFound
    alt ErrNotFound
        H-->>UI: 404 {"error": "... not found"}
    else other error
        H->>G: c.Error(err), logged only
        H-->>UI: 500 {"error": "failed to ..."}
    else success
        H-->>UI: 204 / 200 with response struct
    end
```

## Naming conventions

- **Packages**: short, lowercase, singular, no underscores: `account`.
- **Where a package goes**: features (packages that own data, routes or jobs
  for one area of the business) live under a domain directory,
  `internal/<domain>/<feature>` (`broker/account`, `user/auth`,
  `system/heartbeat`). Shared infrastructure that features build on (`config`,
  `crypt`, `db`, `httpserver`, `logger`, `messaging`, `scheduler`, `ui`) stays
  flat at `internal/<name>`. A new domain gets its own directory with its first
  feature (e.g. `market/instruments`); don't create empty domain directories
  or wrapper directories like `platform/` or `infra/`.
- **Nested packages**: the package name is always the leaf
  directory name. Leaf names must be unique across `internal/`, so no import
  ever needs an alias. Where the leaf name alone is vague, put the context in
  identifiers (`auth.CurrentUser`), never in the package name.
- **Files**: named after what they contain (`store.go` holds `Store`,
  `handler.go` holds `handler`, `cleanup.go` holds the cleanup job). Go
  ignores file names except `_test.go` and build suffixes like `_linux.go`.
- **No stutter**: names are read with the package, so `account.Store`,
  not `account.AccountStore`; `auth.CurrentUser`.
- **Constructors**: `NewX`; just `New` when the type matches the package
  (`scheduler.New`).
- **Exported vs unexported**: capitalised names are the package's API. Keep
  handlers, interfaces and request/response structs unexported.
- **Interfaces**: use concrete types by default. Add an interface or function
  type only for a second real implementation (`ticker.Stream`: Kite and
  `Simulated`) or to keep a broker SDK out of a package (`instrument.Fetcher`).
  Never add one just for test fakes. When one is justified, the consumer defines
  it, it stays small, and it is named for the role. Return structs.
  - **Known debt, don't copy**: these exist only for test fakes:
    `account.accountStore`, `session.sessionStore`, `session.credentialStore`,
    `auth.sessionStore`, `auth.userStore` and `auth.UserLookup`. Remove them when
    you are already changing those handlers, not as a separate rewrite: about
    1,040 lines of handler tests rely on them, and `make check` doesn't run
    integration tests.
  - **Under review**: `session.Authenticator` and `session.Factory` have one
    implementation (Zerodha). They keep the Kite SDK out of `session`; keep them
    while a second broker is realistic.
  - **Small cleanups**: merge `auth.sessionStore` and `auth.userStore` (both are
    `*db.Queries`, so `routes.go` passes `queries` twice); make
    `instrument.Store` a plain `Replace` function; make `ticker.publisher` a
    plain function instead of returning a closure.
- **Type vocabulary**:

| Name      | Meaning                                                |
| --------- | ------------------------------------------------------ |
| `Store`   | persistence for one concept plus its rules             |
| `Service` | coordinates several stores and/or external APIs        |
| `Client`  | talks to an external system (Kite HTTP API, websocket) |
| `handler` | HTTP endpoints for the feature                         |

## Example feature shapes

Which blocks real and planned features use. "Planned" rows are illustrations,
not commitments.

| Feature                                                 | Binary           | 1-2 SQL                       | 3 pgx          | 4 Config        | 5 Store                                                         | 6 Handler                          | 7 Job                        | 8 NATS                                                 |
| ------------------------------------------------------- | ---------------- | ----------------------------- | -------------- | --------------- | --------------------------------------------------------------- | ---------------------------------- | ---------------------------- | ------------------------------------------------------ |
| `system/heartbeat`                                      | both             | ✓                             | —              | —               | — (queries direct)                                              | ✓                                  | ✓                            | —                                                      |
| `user/auth`                                             | trader           | ✓                             | —              | —               | — (interfaces over queries)                                     | ✓                                  | ✓ cleanup                    | —                                                      |
| `broker/account`                                        | trader           | ✓                             | —              | ✓ `SECRETS_KEY` | ✓ encryption, ErrNotFound                                       | ✓                                  | —                            | —                                                      |
| `broker/session`                                        | trader           | ✓ access token                | —              | —               | ✓ encryption, `Authenticator` interface                         | ✓ login/callback/status/disconnect | — (expiry check planned)     | — (session event planned)                              |
| `broker/zerodha`                                        | trader + marketd | —                             | —              | —               | — (implements `session.Authenticator` and `instrument.Fetcher`) | —                                  | —                            | —                                                      |
| `market/instrument`                                     | marketd          | ✓ table only (no queries yet) | ✓ COPY replace | —               | ✓ `Replace` in one tx, `Fetcher` type                           | later (search)                     | ✓ daily 08:30 IST + on start | — (event when the ticker needs it)                     |
| Live ticks → live candles (ticks done, candles planned) | marketd          | — (ticks not stored)          | —              | —               | — (in-memory candle builder)                                    | —                                  | —                            | ✓ `market.v1.tick.<token>` (done) / candle subjects    |
| `market/quote`                                          | trader           | — (not stored)                | —              | —               | — (in-memory `Cache`, no DB)                                    | ✓ `GET /market/quotes`             | —                            | ✓ subscribes `market.v1.tick.>` via `ticker.Subscribe` |

## Trading-specific checks

Questions to answer in step 0 for anything touching markets, money or orders:

- **Money and prices**: integer **paise** everywhere: `bigint` in Postgres,
  `int64` in Go, integer in JSON (the UI formats ₹ for display). Never
  `float64` or `numeric`.
  - Convert once, at the broker boundary: Kite sends rupees as floats, so
    `paise := int64(math.Round(price * 100))`, and back with `float64(p) / 100`
    only when calling Kite.
  - Name fields for the unit (`LastPricePaise`, `price_paise`) so rupees and
    paise can't be mixed silently.
  - Tick size is in paise too (₹0.05 = 5); round order prices to it.
    Quantities are `int64` units and must be a multiple of the lot size.
  - Paise fit NSE/BSE equity and F&O (tick ≥ ₹0.01). Currency derivatives
    (tick ₹0.0025) would not fit; revisit before trading them.
- **Live ticks**: never stored row by row. `marketd` reads ticks from the
  Kite websocket and builds the current candles **in memory** (per instrument,
  per timeframe: open/high/low/close/volume), publishing ticks and candle
  updates on NATS.
  - Tick handling must never block on Postgres: no DB calls on the tick path.
  - Candle boundaries use exchange time (`config.IST`) from the tick's
    exchange timestamp, not the time it arrived.
  - In-memory state is lost on restart: rebuild the current candle from
    Kite historical data, or accept a partial candle, and say which.
  - Persisting _completed_ candles (if needed) is a separate step: write
    them asynchronously, off the tick path, in batches.
- **Time**: IST market hours (09:15–15:30 for NSE equity), exchange holidays,
  pre-open; store UTC `timestamptz`, compute in `config.IST`.
- **Idempotency**: anything that places or modifies orders needs an
  idempotency key, so a retry never sends a second order. Jobs must be safe
  to rerun.
- **Broker limits**: Kite API rate limits and the daily access-token expiry;
  back off and surface failures instead of retrying in a tight loop.
- **User scoping**: every query on accounts, orders or positions filters by
  `user_id`; test that one user can't see another's data.
- **Secrets**: API secrets and access tokens are encrypted with
  `internal/crypt`, redacted in logs, never returned by the API.
- **Audit trail**: order and position changes are appended (an events table
  or a status-history table), not only overwritten, so you can explain what
  happened later.
- **Failure mode**: decide what happens if NATS, Postgres or Kite is down
  mid-operation. Fail closed: when in doubt, don't trade.
- **Risk guards**: order placement goes through checks the feature can't
  bypass (max order value/quantity, daily loss limit, a kill switch), and a
  dry-run/paper mode exists before anything sends real orders.
- **Public repo**: no strategy logic, account data or real credentials in
  commits.

## Pre-commit checklist

- [ ] Only the blocks the feature needs (step 0 chart).
- [ ] Migration added, not edited; `make sqlc` run, generated code untouched.
- [ ] Every per-user query filters by `user_id`.
- [ ] Money is integer paise (`bigint` / `int64`), converted only at the
      broker boundary; no floats in storage or logic.
- [ ] Nothing on the live-tick path touches Postgres.
- [ ] Store (if any) has no HTTP; handler has no `pgx`.
- [ ] Errors wrapped with `%w`; sentinels mapped to status codes; real errors
      only via `c.Error`.
- [ ] Secrets redacted (`String`/`GoString`/`LogValue`) and never in responses.
- [ ] Jobs honour `ctx`, are idempotent, registered in `scheduleJobs()` (before `sched.Start()`).
- [ ] Package comment and doc comments on exported symbols.
- [ ] Unit tests (fakes) + integration tests (`//go:build integration`).
- [ ] New settings in `.env.example` (placeholders only).
- [ ] `docs/flows/`, `architecture/reference.md` and `NOW.md` updated, `make arch` run, README Layout current.
- [ ] `make fmt lint test` and `make check` pass.
