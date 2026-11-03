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
  end
  subgraph marketd["cmd/marketd (health :8081)"]
    NATS[("embedded NATS<br/>+ JetStream")]
    MJobs["scheduler jobs<br/>heartbeat"]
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
  Kite -.->|"planned: market data"| marketd
```

Start-up order (both binaries, cleanup runs in reverse): Postgres → schema
check (refuses to start with pending migrations) → NATS → scheduler → HTTP.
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
    internal_messaging["messaging"]
    internal_scheduler["scheduler"]
    internal_system_buildinfo["system/buildinfo"]
    internal_system_heartbeat["system/heartbeat"]
    internal_ui["ui"]
    internal_user_auth["user/auth"]
  end
  cmd_marketd --> internal_config
  cmd_marketd --> internal_db
  cmd_marketd --> internal_httpserver
  cmd_marketd --> internal_logger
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
  internal_db --> internal_config
  internal_logger --> internal_config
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
- Features live under `internal/<domain>/<feature>` (`broker`, `user`,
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
  H-->>B: Set-Cookie broker_login_state_<state prefix> (5 min, Lax) + 302
  B->>K: user logs in at the broker
  K-->>B: 302 to /api/v1/broker-sessions/:broker/callback?request_token=..&status=..&state=...
  B->>H: callback + app session cookie + that login's state cookie
  alt app session gone (expired or logged out meanwhile)
    H-->>B: 302 /settings/brokers?broker=..&session=logged_out (guard → /login first)
  end
  H->>H: state matches cookie (constant time), clear that cookie
  H->>A: Get(userID)
  H->>F: Callback(callback query) → access token, expiry
  H->>S: Save(userID, session)
  S->>D: upsert broker_sessions (token encrypted, SECRETS_KEY)
  H-->>B: 302 /settings/brokers?broker=..&session=ok|failed|no_credentials|unavailable
```

`session.Factory` per broker is wired in `serve()` (`brokerLogins()`); a
supported broker without one reports `login_available: false`. Login and callback are browser navigations, so they
always answer with a redirect to the settings page (never JSON): a missing app
session gives `session=logged_out`, an unsupported broker `session=unavailable`
without `broker=`. Each login has its own state cookie, so logins in two tabs
don't clash. Status is `connected`, `expired` (rows are kept so the UI can show
it), `stale` (issued for an API key the account no longer has) or
`disconnected`. Disconnecting deletes the row and revokes the token at the
broker with the key it was issued for, best-effort; a token that can't be
decrypted is logged and the disconnect still succeeds. The token is never
returned by the API.

**Zerodha** (`internal/broker/zerodha`, the only package importing
`gokiteconnect`) implements `session.Authenticator`:

- `LoginURL`: the Kite login page with `state` in `redirect_params`; Kite
  appends it to the app's redirect URL, which must be set in the Kite developer
  console to `https://<host>/api/v1/broker-sessions/zerodha/callback`.
- `Callback`: requires `status=success` and a `request_token`, then trades the
  token for an access token (`POST /session/token`). `ExpiresAt` is the next
  06:00 IST, when Kite invalidates every access token.
- `Revoke`: `DELETE /session/token`.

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
```

| Migration | Adds |
|---|---|
| `00001_init` | TimescaleDB extension |
| `00002_service_heartbeats` | `service_heartbeats` |
| `00003_users` | `users`, `user_sessions` |
| `00004_broker_accounts` | `broker_accounts` (secret stored encrypted) |
| `00005_broker_sessions` | `broker_sessions` (access token stored encrypted) |

### NATS subjects and streams

None yet. When added, they follow `<domain>.v<N>.<type>[.<qualifier>]`, are
created by `marketd` only, and are listed here.

## 5. Status

| Area | State |
|---|---|
| Infrastructure (config, logging, DB, NATS, scheduler, HTTP, UI embed) | done |
| Users, login, sessions | done |
| Per-user broker credentials (encrypted) | done |
| Broker session management (login/callback, encrypted token, status, disconnect; broker-neutral) | done |
| Kite authenticator (`gokiteconnect`) for broker sessions | done |
| Market data in `marketd` (ticks, candles) | planned |
