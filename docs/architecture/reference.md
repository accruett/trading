# Reference

Lookup tables: API and UI routes, database tables, NATS subjects. Update them
in the same commit as the change.

## API routes

| Route                                                                                                                                                                        | Auth                                   | Package                 |
| ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------- | ----------------------- |
| `GET /healthz`, `GET /readyz`                                                                                                                                                | public                                 | `httpserver`            |
| `POST /api/v1/auth/login`                                                                                                                                                    | public                                 | `user/auth`             |
| `POST /api/v1/auth/logout`, `GET /api/v1/auth/me`                                                                                                                            | session                                | `user/auth`             |
| `GET /api/v1/system/status`                                                                                                                                                  | session                                | `system/heartbeat`      |
| `GET /api/v1/system/logs?service=&level=&q=&before=&limit=` (newest first)                                                                                                   | session                                | `system/logs`           |
| `GET /api/v1/system/jobs` (every binary's jobs; `reachable: false` when it does not answer in 2 s)                                                                           | session                                | `system/jobs`           |
| `POST /api/v1/system/jobs/:service/:name/run` (202 started, no wait; 409 running; 404 unknown; 502 unreachable)                                                              | session                                | `system/jobs`           |
| `GET /api/v1/market/quotes`                                                                                                                                                  | session                                | `market/quote`          |
| `GET /api/v1/market/ticker`                                                                                                                                                  | session                                | `market/ticker`         |
| `GET /api/v1/market/candles?instrument_id=&timeframe=&before=&limit=` (newest first)                                                                                         | session                                | `market/candle`         |
| `GET /api/v1/market/universe`, `PUT` / `DELETE /api/v1/market/universe/:instrument_id` (app-wide, any user)                                                                  | session                                | `market/universe`       |
| `GET /api/v1/market/instruments/search?q=` (cash and index, 2+ characters, at most 50)                                                                                       | session                                | `market/universe`       |
| `GET /api/v1/broker-accounts`, `PUT` / `DELETE /api/v1/broker-accounts/:broker`                                                                                              | session                                | `broker/account`        |
| `PUT /api/v1/broker-accounts/:broker/market-data` (app-wide choice, any user)                                                                                                | session                                | `broker/account`        |
| `GET /api/v1/broker-sessions`, `DELETE /api/v1/broker-sessions/:broker`                                                                                                      | session                                | `broker/session`        |
| `GET /api/v1/broker-sessions/:broker/login`, `GET .../:broker/callback` (302 redirects)                                                                                      | session (redirects when missing)       | `broker/session`        |
| `GET /.well-known/oauth-protected-resource/api/v1/mcp`, `GET /.well-known/oauth-authorization-server` (only when `PUBLIC_URL` is set)                                        | public                                 | `user/oauth`            |
| `POST /oauth/register` (201 known client for the redirect URL; 400 `invalid_redirect_uri`; only when `PUBLIC_URL` is set)                                                    | public                                 | `user/oauth`            |
| `POST /oauth/token` (form; `grant_type=authorization_code` or `refresh_token`: 200 new pair, 400 `invalid_grant` / `unsupported_grant_type` / `invalid_request`; `no-store`) | public (code + PKCE, or refresh token) | `user/oauth`            |
| `GET /api/v1/oauth/consent?<authorize query>` (client name, or 400 why refused), `POST` same query (stores a code; returns `redirect` with code and state)                   | session                                | `user/oauth`            |
| `GET /api/v1/oauth/connections` (the user's connected apps), `DELETE /api/v1/oauth/connections/:client` (204, also when not connected); only when `PUBLIC_URL` is set        | session                                | `user/oauth`            |
| `POST /api/v1/ai/ask` (`{"question"}` → `{"answer"}`, whole answer, new conversation each time; only when `CLAUDE_API_KEY` is set)                                           | session                                | `ai/assistant`          |
| `/api/v1/mcp` (MCP, JSON-RPC over `POST`; only when `PUBLIC_URL` is set; 401 with `WWW-Authenticate: Bearer resource_metadata=...` without a valid token)                    | OAuth access token (`Bearer`)          | `ai/mcpserver`          |
| anything else `GET`                                                                                                                                                          | public                                 | `ui` (embedded Angular) |

Errors are JSON `{"error": "..."}`, except on `/api/v1/mcp`: the MCP SDK writes
its own (JSON-RPC or plain text). The OAuth routes (`/.well-known/...`, `/oauth/...`)
answer with RFC error codes (`{"error": "invalid_redirect_uri",
"error_description": "..."}`) and allow any origin (CORS, no credentials).

## UI routes (`web/`)

`/login` (public), `/connect` (behind `authGuard`, outside the shell: the
OAuth consent page, `pages/connect`) and, behind `authGuard` inside the
shell, one route per sidebar entry in
[`layout/nav.ts`](../../web/src/app/layout/nav.ts):

| Route                     | Page                                             |
| ------------------------- | ------------------------------------------------ |
| `/`                       | `pages/overview`: health, ticker, sessions       |
| `/market/quotes`          | `pages/quotes`                                   |
| `/market/candles`         | `pages/candles`: one instrument's stored candles |
| `/market/instruments`     | `pages/instruments`: the universe, search to add |
| `/observability/logs`     | `pages/logs`: filter and read stored logs        |
| `/observability/jobs`     | `pages/jobs`: every binary's jobs, run now       |
| `/observability/services` | `pages/services`                                 |
| `/settings/brokers`       | `pages/broker-accounts`                          |
| `/settings/apps`          | `pages/connected-apps`: list, disconnect         |

Every other entry (strategies, orders, positions,
backtests, kill switch, traces) has no page yet and opens `ui/planned`.

The Assistant has no route: `layout/assistant` is a panel on the right of
every shell page, opened by the floating button or Ctrl+K (⌘K) and closed by
Esc. It calls `POST /api/v1/ai/ask`.

## Tables (`internal/db/migrations`)

```mermaid
erDiagram
  users ||--o{ user_sessions : "has"
  users ||--o{ oauth_codes : "approved"
  users ||--o{ oauth_tokens : "one per client"
  users ||--o{ broker_accounts : "has (unique per broker)"
  broker_accounts ||--o| broker_sessions : "logged in as"
  instruments ||--o{ broker_instruments : "mapped by (one per broker)"
  instruments ||--o| universe_instruments : "chosen into"
  users ||--o{ ai_conversations : "asked (NULL: CLI)"
  ai_conversations ||--o{ ai_messages : "seq order"
  service_heartbeats {
    text service PK
    text instance PK
    text version
    timestamptz started_at
    timestamptz last_seen_at
  }
  instruments {
    bigint id PK "ours, never changes"
    text segment "unique with exchange_token, expiry"
    bigint exchange_token
    date expiry "NULL for cash/index"
    text tradingsymbol "display only"
    bigint tick_size_paise
    bigint lot_size
  }
  broker_instruments {
    text broker PK
    text broker_token PK
    bigint instrument_id FK "unique per broker"
    text broker_symbol
  }
  oauth_codes {
    bytea code_hash PK "sha256(code)"
    text client_id "known client, in code"
    bigint user_id FK "who approved"
    text redirect_uri "must match at /oauth/token"
    text code_challenge "PKCE S256"
    timestamptz created_at
    timestamptz expires_at "created_at + 1 min"
  }
  oauth_tokens {
    bigint user_id PK "FK users.id"
    text client_id PK "known client, in code"
    bytea access_hash "unique, sha256(access token)"
    bytea refresh_hash "unique, sha256(refresh token)"
    bytea prev_refresh_hash "unique, NULL until a refresh"
    timestamptz access_expires_at "1 hour"
    timestamptz refresh_expires_at "1 week"
    timestamptz created_at "approved"
    timestamptz refreshed_at
  }
  universe_instruments {
    bigint instrument_id PK "FK instruments.id, cash or index"
    timestamptz added_at
  }
  ticker_status {
    text instance PK
    text state "disabled, idle, streaming, retrying"
    integer tokens "subscribed on the last connect"
    timestamptz next_connect_at "NULL unless idle"
    text last_error
    timestamptz last_tick_at
    bigint session_ticks
    timestamptz updated_at
  }
  candles {
    bigint instrument_id PK "FK instruments.id"
    text timeframe PK "1m, 5m, 15m, 1h, 1d"
    timestamptz start_at PK "bar open, hypertable on it"
    bigint open_paise
    bigint high_paise
    bigint low_paise
    bigint close_paise
    bigint volume
  }
  candle_syncs {
    bigint instrument_id PK "FK instruments.id"
    text timeframe PK "1m, 5m, 15m, 1h, 1d"
    timestamptz synced_to "start of the newest candle the history sync stored"
  }
  logs {
    timestamptz logged_at "hypertable on it, kept 7 days"
    text service
    text level
    text msg
    jsonb attrs "every other key"
  }
  ai_conversations {
    bigint id PK
    bigint user_id FK "NULL: asked from the CLI"
    text provider "claude: messages in its API format"
    text error "why the last run failed"
    timestamptz created_at
  }
  ai_messages {
    bigint id PK
    bigint conversation_id FK "unique with seq"
    integer seq "order of the messages, never created_at"
    text role "user or assistant"
    jsonb content "blocks as the API sent or received them"
    text model "replies only"
    text stop_reason "replies only"
    bigint input_tokens "replies only"
    bigint output_tokens "replies only"
    timestamptz created_at
  }
```

| Migration                           | Adds                                                                                                                                                      |
| ----------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `00001_init`                        | TimescaleDB extension                                                                                                                                     |
| `00002_service_heartbeats`          | `service_heartbeats`                                                                                                                                      |
| `00003_users`                       | `users`, `user_sessions`                                                                                                                                  |
| `00004_broker_accounts`             | `broker_accounts` (secret stored encrypted)                                                                                                               |
| `00005_broker_sessions`             | `broker_sessions` (access token stored encrypted)                                                                                                         |
| `00006_instruments`                 | `instruments` with our own id (upserted daily, never deleted; prices in paise), `broker_instruments` (rebuilt per broker daily)                           |
| `00007_ticker_status`               | `ticker_status` (marketd's ticker state, overwritten every 15 s)                                                                                          |
| `00008_candles`                     | `candles` keyed by `instruments.id` (hypertable, 7-day chunks; upserted by marketd)                                                                       |
| `00009_logs`                        | `logs` (hypertable, 1-day chunks, retention policy drops chunks older than 7 days; inserted by trader)                                                    |
| `00010_broker_accounts_market_data` | `broker_accounts.market_data`: the one account marketd streams ticks from (partial unique index: at most one row true; set on the oldest Zerodha account) |
| `00011_universe`                    | `universe_instruments`: the universe, app-wide; marketd streams and syncs candles for it                                                                  |
| `00012_oauth_codes`                 | `oauth_codes`: one-time OAuth codes (hash only), valid 1 minute                                                                                           |
| `00013_oauth_tokens`                | `oauth_tokens`: one row per user + client, token hashes only                                                                                              |
| `00014_candle_syncs`                | `candle_syncs`: up to when each instrument and timeframe was synced from the broker; written by marketd                                                   |
| `00015_ai_conversations`            | `ai_conversations`, `ai_messages`: every Assistant conversation, one row per API message, for debugging; written by trader                                |

## NATS subjects and streams

Server: `natsd` on `127.0.0.1:4222` (`NATS_PORT`), monitoring `/healthz`,
`/varz`, `/jsz`, `/connz` on `127.0.0.1:8222` (`NATS_HTTP_PORT`); JetStream
files in `NATS_STORE_DIR`. Clients dial `NATS_URL`.

Subjects follow `<domain>.v<N>.<type>[.<qualifier>]`; streams are created by
`marketd` only.

| Subject                                                                                | Kind                    | Publisher                                                                                                     | Subscribers                                                                                              | Payload                                                                                                                                                       |
| -------------------------------------------------------------------------------------- | ----------------------- | ------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `market.v1.tick.<id>` (`id`: `instruments.id`)                                         | core NATS (not stored)  | marketd ticker                                                                                                | trader (`market/quote`), all instruments via `market.v1.tick.>`; marketd's builder gets ticks in process | `ticker.Tick` JSON: `instrument_id`, `ltp_paise`, `volume`, `oi`, `at` (UTC)                                                                                  |
| `market.v1.candle.<tf>.<id>` (`tf`: `1m` `5m` `15m` `1h` `1d`; `id`: `instruments.id`) | JetStream `SNAPSHOT`    | marketd candle snapshotter, every 100 ms (core publish, no ack; skipped while NATS is down)                   | engine, into its `candle.Cache`                                                                          | `candle.Message` JSON, the full candle: `tf`, `instrument_id`, `start_at`, `open_paise`, `high_paise`, `low_paise`, `close_paise`, `volume`                   |
| `system.v1.log.<service>` (`service`: `natsd` `marketd` `engine` `trader`)             | JetStream `LOGS`        | every binary, `logs.Publisher` (core publish, no ack; dropped when its queue or the reconnect buffer is full) | trader consumer `trader-log-store` (inserts into `logs`)                                                 | one slog JSON record, no trailing newline: `time` (IST, `+05:30`), `level`, `msg`, `service`, `version`, then the record's own keys (`component`, `err`, ...) |
| `system.v1.jobs.<service>.list` (`service`: `marketd` `engine` `trader`)               | core NATS request-reply | trader (`system/jobs` handler)                                                                                | each binary, `jobs.Serve` on its own scheduler                                                           | request empty; reply `{"jobs": [{"name", "schedule", "running", "last_run", "next_run"}]}` (UTC, omitted when unset)                                          |
| `system.v1.jobs.<service>.run`                                                         | core NATS request-reply | trader (`system/jobs` handler)                                                                                | each binary, `jobs.Serve` (`scheduler.RunNow`)                                                           | request `{"name"}`; reply `{}` when started, `{"not_found": true}`, `{"running": true}` or `{"error"}`                                                        |

| Stream     | Subjects             | Storage | Max age | Duplicate window   | Consumers                                                                                                                             |
| ---------- | -------------------- | ------- | ------- | ------------------ | ------------------------------------------------------------------------------------------------------------------------------------- |
| `SNAPSHOT` | `market.v1.candle.>` | file    | 24 h    | unused (no msg id) | engine: `candle.SubscribeSnapshots`, an ordered consumer (last per subject, then live); keeps 5 messages per subject, capped at 1 GiB |
| `LOGS`     | `system.v1.log.>`    | file    | 24 h    | unused (no msg id) | `trader-log-store` (durable, explicit ack, 30 s ack wait, max 20 deliveries); capped at 1 GiB, oldest records dropped first           |
