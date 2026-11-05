# Architecture

The one-page picture of what is built. Read this to get your bearings; read
`README.md` for setup and deployment and `CLAUDE.md` for the rules.

**Keeping it current:** the two `GENERATED` sections are rewritten by
`make arch` (and `make check` fails if they are stale). Everything else is
hand-written, so update it in the same commit when you change a flow, a NATS
subject, a table, an API route or what a package is responsible for.

Contents: [1 System](#1-system) · [2 Packages](#2-packages) ·
[3 Flows](#3-flows) · [4 Data and messaging](#4-data-and-messaging) ·
[5 Status](#5-status)

## 1. System

Two Go binaries that never call each other directly. They share only Postgres
and NATS.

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

## 2. Packages

Arrows mean "imports". `cmd/*` wires everything; `internal/*` is one package
per concern.

<!-- BEGIN GENERATED:graph -->
```mermaid
flowchart LR
  subgraph cmd
    cmd_marketd["cmd/marketd"]
    cmd_trader["cmd/trader"]
  end
  subgraph internal
    internal_broker_account["broker/account"]
    internal_broker_session["broker/session"]
    internal_broker_zerodha["broker/zerodha"]
    internal_config["config"]
    internal_crypt["crypt"]
    internal_db["db"]
    internal_httpserver["httpserver"]
    internal_logger["logger"]
    internal_market_calendar["market/calendar"]
    internal_market_instrument["market/instrument"]
    internal_market_quote["market/quote"]
    internal_market_ticker["market/ticker"]
    internal_messaging["messaging"]
    internal_scheduler["scheduler"]
    internal_system_buildinfo["system/buildinfo"]
    internal_system_heartbeat["system/heartbeat"]
    internal_ui["ui"]
    internal_user_auth["user/auth"]
  end
  cmd_marketd --> internal_broker_account
  cmd_marketd --> internal_broker_session
  cmd_marketd --> internal_broker_zerodha
  cmd_marketd --> internal_config
  cmd_marketd --> internal_db
  cmd_marketd --> internal_httpserver
  cmd_marketd --> internal_logger
  cmd_marketd --> internal_market_instrument
  cmd_marketd --> internal_market_ticker
  cmd_marketd --> internal_messaging
  cmd_marketd --> internal_scheduler
  cmd_marketd --> internal_system_buildinfo
  cmd_marketd --> internal_system_heartbeat
  cmd_trader --> internal_broker_account
  cmd_trader --> internal_broker_session
  cmd_trader --> internal_broker_zerodha
  cmd_trader --> internal_config
  cmd_trader --> internal_db
  cmd_trader --> internal_httpserver
  cmd_trader --> internal_logger
  cmd_trader --> internal_market_quote
  cmd_trader --> internal_market_ticker
  cmd_trader --> internal_messaging
  cmd_trader --> internal_scheduler
  cmd_trader --> internal_system_buildinfo
  cmd_trader --> internal_system_heartbeat
  cmd_trader --> internal_ui
  cmd_trader --> internal_user_auth
  internal_broker_account --> internal_crypt
  internal_broker_account --> internal_db
  internal_broker_account --> internal_user_auth
  internal_broker_session --> internal_broker_account
  internal_broker_session --> internal_crypt
  internal_broker_session --> internal_db
  internal_broker_session --> internal_user_auth
  internal_broker_zerodha --> internal_broker_account
  internal_broker_zerodha --> internal_broker_session
  internal_broker_zerodha --> internal_config
  internal_broker_zerodha --> internal_market_instrument
  internal_broker_zerodha --> internal_market_ticker
  internal_db --> internal_config
  internal_logger --> internal_config
  internal_market_calendar --> internal_config
  internal_market_instrument --> internal_scheduler
  internal_market_quote --> internal_market_ticker
  internal_market_ticker --> internal_config
  internal_market_ticker --> internal_db
  internal_market_ticker --> internal_market_calendar
  internal_market_ticker --> internal_scheduler
  internal_messaging --> internal_config
  internal_scheduler --> internal_config
  internal_system_heartbeat --> internal_db
  internal_system_heartbeat --> internal_scheduler
  internal_system_heartbeat --> internal_system_buildinfo
  internal_user_auth --> internal_db
  internal_user_auth --> internal_scheduler
```
<!-- END GENERATED:graph -->

<!-- BEGIN GENERATED:table -->
| Package | What it does |
|---|---|
| `cmd/marketd` | Command marketd hosts the embedded NATS server and owns market data: ticks, candle building and historical sync. |
| `cmd/trader` | Command trader serves the API and the embedded UI, runs trading logic and owns database migrations. |
| `internal/broker/account` | Package account stores each user's broker API credentials. |
| `internal/broker/session` | Package session connects a user's broker account: the broker login redirect and callback, the encrypted access token, connection status and logout. |
| `internal/broker/zerodha` | Package zerodha is the Zerodha Kite Connect integration. |
| `internal/config` | Package config loads typed configuration from environment variables (and an optional .env file for local development). |
| `internal/crypt` | Package crypt locks small secrets (broker tokens) with a 32-byte key before they are stored. |
| `internal/db` | Package db is everything Postgres: the connection pool, migrations (migrations/*.sql) and the typed queries that sqlc generates from queries/*.sql. |
| `internal/httpserver` | Package httpserver builds the Gin router both binaries use (middleware, /healthz, /readyz, UI fallback) and runs it with graceful shutdown. |
| `internal/logger` | Package logger builds the process-wide slog logger. |
| `internal/market/calendar` | Package calendar knows NSE/BSE trading days and session times (IST): weekends, exchange holidays and special sessions such as Muhurat trading. |
| `internal/market/instrument` | Package instrument keeps today's tradable instruments (stocks, indices, futures, options) in Postgres. |
| `internal/market/quote` | Package quote keeps the latest live price of each instrument in trader's memory, fed by tick messages from NATS (see market/ticker.Subscribe). |
| `internal/market/ticker` | Package ticker streams live ticks from the broker's websocket and publishes them on core NATS. |
| `internal/messaging` | Package messaging wraps NATS: the server embedded in marketd and the client connection used by both binaries. |
| `internal/scheduler` | Package scheduler wraps gocron v2 with the conventions every job in the system follows: IST timezone, no overlapping runs, logging, panic recovery and context cancellation on shutdown. |
| `internal/system/buildinfo` | Package buildinfo holds version metadata injected at build time via -ldflags. |
| `internal/system/heartbeat` | Package heartbeat records that a process is alive in service_heartbeats, so each binary (and the UI) can see whether the other one is running. |
| `internal/ui` | Package ui serves the Angular app embedded into the trader binary at build time. |
| `internal/user/auth` | Package auth handles user login, server-side sessions and the RequireUser middleware. |
<!-- END GENERATED:table -->

Hand-written notes the generator cannot know:

- `internal/db` also holds sqlc output (`*.sql.go`, `models.go`, `db.go`).
  Never edit those; change `queries/*.sql` or add a migration, then `make sqlc`.
- `internal/system/heartbeat` is the reference layout for a new feature package.
- Features live under `internal/<domain>/<feature>` (`broker`, `market`, `user`,
  `system`); shared infrastructure stays flat at `internal/<name>`.

## 3. Flows

### Login and an authenticated request

```mermaid
sequenceDiagram
  participant B as Browser (Angular)
  participant A as user/auth (handler, RequireUser)
  participant P as password
  participant D as Postgres
  B->>A: POST /api/v1/auth/login (email, password)
  A->>D: load user
  A->>P: verify bcrypt hash
  A->>D: insert user_sessions (token hash)
  A-->>B: Set-Cookie (HttpOnly session token)
  B->>A: GET /api/v1/... + cookie
  A->>D: look up unexpired session
  A-->>B: handler runs with CurrentUser(c)
```

State-changing requests also pass `auth.CrossOrigin()` (Sec-Fetch-Site /
Origin check). `auth-session-cleanup` runs daily at 03:00 IST and deletes
expired sessions. Users are created with `trader user`, there is no sign-up.

### Saving broker credentials

```mermaid
sequenceDiagram
  participant B as Browser (/settings/brokers)
  participant H as account handler
  participant S as account.Store
  participant C as crypt
  participant D as Postgres
  B->>H: PUT /api/v1/broker-accounts/:broker (api_key, api_secret)
  H->>S: Save(userID from session, ...)
  S->>C: encrypt api_secret (SECRETS_KEY)
  S->>D: upsert broker_accounts (secret as ciphertext)
```

Every lookup is scoped to the session's user ID, never an ID from the request.
The secret is never returned to the browser.

### Connecting a broker account

```mermaid
sequenceDiagram
  participant B as Browser (/settings/brokers)
  participant H as session handler
  participant A as account.Store
  participant F as Authenticator (zerodha, per user)
  participant K as Broker login page (Kite)
  participant S as session.Store
  participant D as Postgres
  B->>H: GET /api/v1/broker-sessions/:broker/login
  H->>A: Get(userID) → api_key, api_secret
  H->>F: Factory(creds).LoginURL(state)
  H-->>B: Set-Cookie broker_login_state (5 min, Lax) + 302
  B->>K: user logs in at the broker
  K-->>B: 302 to /api/v1/broker-sessions/:broker/callback?request_token=..&status=..&state=...
  B->>H: callback + app session cookie + state cookie
  H->>H: state matches cookie (constant time), clear that cookie
  H->>A: Get(userID)
  H->>F: Callback(callback query) → access token, expiry
  H->>S: Save(userID, session)
  S->>D: upsert broker_sessions (token encrypted, SECRETS_KEY)
  H-->>B: 302 /settings/brokers?broker=..&session=ok|failed|no_credentials|unavailable
```

`session.Factory` per broker is wired in `brokerLogins()` (`cmd/trader/routes.go`);
only brokers with a factory can log in, others get `session=unavailable`. All
routes sit behind `auth.RequireUser` like the rest of the API, so without an
app session login and callback answer a JSON 401. There is one state cookie,
so a second login started in another tab replaces the first. Status is
`connected`, `expired` (rows are kept so the UI can show it) or
`disconnected`. Disconnecting deletes the row and revokes the token at the
broker, best-effort. The token is never returned by the API.

**Zerodha** (`internal/broker/zerodha`, the only package importing
`gokiteconnect`) implements `session.Authenticator`:

- `LoginURL`: the Kite login page with `state` in `redirect_params`; Kite
  appends it to the app's redirect URL, which must be set in the Kite developer
  console to `https://<host>/api/v1/broker-sessions/zerodha/callback`.
- `Callback`: requires `status=success` and a `request_token`, then trades the
  token for an access token (`POST /session/token`). `ExpiresAt` is the next
  06:00 IST, when Kite invalidates every access token.
- `Revoke`: `DELETE /session/token`.

### Instruments sync

```mermaid
sequenceDiagram
  participant J as instrument job (marketd)
  participant Z as zerodha.Instruments
  participant K as Kite /instruments (public)
  participant S as instrument.Store
  participant D as Postgres
  J->>Z: on marketd start, then daily 08:30 IST
  Z->>K: GET /instruments (no API key or token)
  K-->>Z: CSV, all exchanges
  Z->>Z: keep NSE, BSE, NFO, BFO; rupees → paise; expiry → date
  Z-->>J: []Instrument (empty → error, table kept)
  J->>S: Replace(list)
  S->>D: one tx: DELETE instruments + COPY new rows
```

The table mirrors today's file: expired contracts disappear on the next sync,
so nothing may hold a foreign key to `instruments`. A failed first sync is
logged and marketd starts anyway with yesterday's rows. CDS is skipped because
its ₹0.0025 tick doesn't fit paise. The download gets a 1-minute timeout
(gokiteconnect's default is 7s).

### Live ticks

```mermaid
sequenceDiagram
  participant R as ticker.Run (marketd goroutine)
  participant Z as zerodha.Ticker (ticker.Stream)
  participant D as Postgres
  participant C as market/calendar
  participant K as Kite websocket
  participant N as NATS (core)
  R->>C: NextSession(now)
  C-->>R: session: window = pre-open − 5 min … close + 15 min
  R->>R: sleep until the window opens (at once if started mid-session)
  R->>Z: stream(ctx ending at window close, tokens, onTick)
  Z->>D: broker_accounts (API key) + broker_sessions (token) for MARKETD_TICKER_USER_ID
  Z->>K: connect; on every connect: subscribe tokens, full mode
  K-->>Z: binary ticks
  Z-->>R: onTick(Tick): rupees → paise, exchange time in UTC
  R->>N: publish market.v1.tick.#lt;token#gt; (JSON Tick, fire-and-forget)
  Z-->>R: error (no/expired session, or 10 reconnects failed)
  R->>R: wait 1 min, call stream again with fresh credentials (until window close)
  Note over R,K: window closes: ctx deadline disconnects; loop to the next session
```

The ticker runs only when `MARKETD_TICKER_USER_ID` (an app `users.id`) is set. It
reads the session the user created through the broker login flow, so after
Kite's 06:00 IST token reset a new login from the UI is picked up on the next
attempt without restarting marketd. Instrument tokens are a fixed list in
`cmd/marketd` until subscriptions come from the `instruments` table. It is
connected only during a trading session from `market/calendar` (holidays,
weekends and special sessions such as Muhurat included): from 5 min before
pre-open to 15 min after the close. Between sessions it sleeps; with no
upcoming session (next year's holiday list missing) it logs an error and checks
again hourly.

Every tick is published by `ticker.RunAlways` as JSON `ticker.Tick` on core
NATS, subject `market.v1.tick.<token>` (see NATS subjects below). Broker
streams only connect and convert to `Tick`; publishing is the ticker's job, so
a new broker implements `ticker.Stream` and nothing else. Ticks are not stored.
Consumers receive them with `ticker.Subscribe` (decodes JSON, drops invalid
messages).

With `MARKETD_TICKER_SOURCE=sim`, `ticker.Simulated` replaces `zerodha.Ticker`
and `ticker.RunAlways` replaces `ticker.Run`: made-up ticks every second for the
same tokens around the clock, with no Kite account, session or user id. Prices
random-walk (at most 0.05% or one tick per tick, on the 5-paise grid) from a
start derived from the token; volume grows through the day and resets at IST
midnight, and is 0 for index tokens as on Kite; OI is 0. It is for development without a
Kite Connect subscription and is refused when `APP_ENV=prod`.

### Ticker status

```mermaid
sequenceDiagram
  participant R as ticker.Run / RunAlways
  participant S as ticker.Status (memory)
  participant J as status job (marketd scheduler)
  participant D as Postgres
  participant B as Browser
  R->>S: idle(next window) / streaming() / retrying(err); tick() per tick
  J->>S: every 15 s: Snapshot()
  J->>D: upsert ticker_status (one row per marketd host)
  B->>D: GET /api/v1/market/ticker (via trader)
  D-->>B: {"ticker": {state, last_error, last_tick_at, session_ticks, alive, ...}}
```

`ticker.Status` records what the ticker is doing: `disabled` (no source
configured), `idle` until `next_connect_at`, `streaming`, or `retrying` after a
stream error (`last_error`, e.g. an expired Kite session, kept after recovery).
Each tick only updates `last_tick_at` (receive time) and `session_ticks` under a
mutex; nothing on the tick path touches Postgres. The marketd job
`ticker.ScheduleStatus` saves a snapshot on start and every 15 s; trader serves
the latest row at `GET /api/v1/market/ticker` (404 before marketd has run), with
`alive` false once the row is older than 45 s. The home page shows it, so a
missing Kite login is visible before the session opens. `streaming` with an old
`last_tick_at` means Kite is reconnecting inside the stream.

### Live prices in trader

```mermaid
sequenceDiagram
  participant N as NATS (core)
  participant S as ticker.Subscribe (trader)
  participant Q as quote.Cache
  participant H as quote handler
  participant B as Browser
  N-->>S: market.v1.tick.#lt;token#gt; (JSON Tick)
  S->>Q: Set(tick): replace the latest for that token
  B->>H: GET /api/v1/market/quotes
  H->>Q: All() (copy, sorted by token)
  H-->>B: 200 {"quotes": [{token, ltp_paise, volume, oi, at}]}
```

trader subscribes to every tick (`market.v1.tick.>`; marketd publishes only a
fixed token list) and keeps the latest `Tick` per token in memory
(`market/quote`). Nothing is stored: after a trader restart the list is empty
until the next tick, and outside trading sessions it stays empty. If marketd
or NATS is down, trader keeps serving the last quotes it saw; `at` (exchange
time) shows how old each one is. Anything that trades on these prices must
check `at` and refuse stale quotes.

### Heartbeat and system status

```mermaid
sequenceDiagram
  participant T as trader / marketd
  participant D as Postgres
  participant B as Browser
  T->>D: every Interval: upsert service_heartbeats (last_seen_at)
  B->>D: GET /api/v1/system/status (via trader)
  D-->>B: which services are alive
```

### API routes

| Route | Auth | Package |
|---|---|---|
| `GET /healthz`, `GET /readyz` | public | `httpserver` |
| `POST /api/v1/auth/login` | public | `user/auth` |
| `POST /api/v1/auth/logout`, `GET /api/v1/auth/me` | session | `user/auth` |
| `GET /api/v1/system/status` | session | `system/heartbeat` |
| `GET /api/v1/market/quotes` | session | `market/quote` |
| `GET /api/v1/market/ticker` | session | `market/ticker` |
| `GET /api/v1/broker-accounts`, `PUT` / `DELETE /api/v1/broker-accounts/:broker` | session | `broker/account` |
| `GET /api/v1/broker-sessions`, `DELETE /api/v1/broker-sessions/:broker` | session | `broker/session` |
| `GET /api/v1/broker-sessions/:broker/login`, `GET .../:broker/callback` (302 redirects) | session (redirects when missing) | `broker/session` |
| anything else `GET` | public | `ui` (embedded Angular) |

### UI routes (`web/`)

`/login` (public) and, behind `authGuard` inside the shell: `/` (home) and
`/settings/brokers`.

## 4. Data and messaging

### Tables (`internal/db/migrations`)

```mermaid
erDiagram
  users ||--o{ user_sessions : "has"
  users ||--o{ broker_accounts : "has (unique per broker)"
  broker_accounts ||--o| broker_sessions : "logged in as"
  service_heartbeats {
    text service PK
    text instance PK
    text version
    timestamptz started_at
    timestamptz last_seen_at
  }
  instruments {
    bigint instrument_token PK
    text exchange "unique with tradingsymbol"
    text tradingsymbol
    date expiry "NULL for cash/index"
    bigint tick_size_paise
    bigint lot_size
    timestamptz synced_at
  }
  ticker_status {
    text instance PK
    text source "kite, sim, off"
    text state "disabled, idle, streaming, retrying"
    integer tokens
    timestamptz next_connect_at "NULL unless idle"
    text last_error
    timestamptz last_tick_at
    bigint session_ticks
    timestamptz updated_at
  }
```

| Migration | Adds |
|---|---|
| `00001_init` | TimescaleDB extension |
| `00002_service_heartbeats` | `service_heartbeats` |
| `00003_users` | `users`, `user_sessions` |
| `00004_broker_accounts` | `broker_accounts` (secret stored encrypted) |
| `00005_broker_sessions` | `broker_sessions` (access token stored encrypted) |
| `00006_instruments` | `instruments` (replaced daily by marketd; prices in paise) |
| `00007_ticker_status` | `ticker_status` (marketd's ticker state, overwritten every 15 s) |

### NATS subjects and streams

Subjects follow `<domain>.v<N>.<type>[.<qualifier>]`; streams are created by
`marketd` only.

| Subject | Kind | Publisher | Subscribers | Payload |
|---|---|---|---|---|
| `market.v1.tick.<token>` | core NATS (not stored) | marketd ticker | trader (`market/quote`, all tokens via `market.v1.tick.>`); candle builder planned | `ticker.Tick` JSON: `token`, `ltp_paise`, `volume`, `oi`, `at` (UTC) |

No JetStream streams yet.

## 5. Status

| Area | State |
|---|---|
| Infrastructure (config, logging, DB, NATS, scheduler, HTTP, UI embed) | done |
| Users, login, sessions | done |
| Per-user broker credentials (encrypted) | done |
| Broker session management (login/callback, encrypted token, status, disconnect; broker-neutral) | done |
| Kite authenticator (`gokiteconnect`) for broker sessions | done |
| Instruments sync in `marketd` (NSE/BSE/NFO/BFO, daily + on start) | done |
| Trading calendar (`market/calendar`: NSE holidays, session phases; drives the ticker window; 2027 holiday list to add when NSE publishes it in December) | done |
| Live ticks in `marketd` (`market/ticker` + `zerodha.Ticker`, one user's session, fixed token list, connected during trading sessions only, published on NATS; `MARKETD_TICKER_SOURCE=sim` for made-up ticks in dev) | done |
| Ticks to NATS (`market.v1.tick.<token>`, core NATS, JSON) | done |
| Live prices in trader (`market/quote`: latest tick per token in memory, `GET /api/v1/market/quotes`) | done |
| Ticker status (`ticker_status`, saved every 15 s by marketd; `GET /api/v1/market/ticker`; home page) | done |
| Candle building | planned |
