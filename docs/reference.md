# Reference

Names and purpose of every route, table and NATS subject. Details live with
the code: status codes in the handlers, columns in the migrations
(`internal/db/migrations`), payloads on the Go types named below.

## API routes

Wired in `registerRoutes()` (`cmd/trader/routes.go`). Errors are JSON
`{"error": "..."}`, except on `/api/v1/mcp` (the MCP SDK's own) and the OAuth
routes (RFC error codes, any origin allowed).

| Route | Auth | Package |
|---|---|---|
| `GET /healthz`, `GET /readyz` | public | `httpserver` |
| `POST /api/v1/auth/login` | public | `user/auth` |
| `POST /api/v1/auth/logout`, `GET /api/v1/auth/me` | session | `user/auth` |
| `GET /api/v1/system/status` | session | `system/heartbeat` |
| `GET /api/v1/system/logs` | session | `system/logs` |
| `GET /api/v1/system/jobs`, `POST /api/v1/system/jobs/:service/:name/run` | session | `system/jobs` |
| `GET /api/v1/market/quotes` | session | `market/quote` |
| `GET /api/v1/market/ticker` | session | `market/ticker` |
| `GET /api/v1/market/candles` | session | `market/candle` |
| `GET /api/v1/market/universe`, `PUT` / `DELETE /api/v1/market/universe/:instrument_id`, `PUT .../:instrument_id/history`, `GET /api/v1/market/instruments/search` | session | `market/universe` |
| `GET /api/v1/strategies`, `GET` / `POST /api/v1/backtests`, `GET` / `PUT` / `DELETE /api/v1/backtests/:id`, `POST .../:id/run`, `GET .../:id/trades` | session | `strategy/backtest` |
| `GET` / `POST /api/v1/strategy-runs`, `GET /api/v1/strategy-runs/:id`, `POST .../:id/stop`, `GET .../:id/trades` | session | `strategy/runs` |
| `GET /api/v1/broker-accounts`, `PUT` / `DELETE /api/v1/broker-accounts/:broker`, `PUT .../:broker/market-data` | session | `broker/account` |
| `GET /api/v1/broker-sessions`, `DELETE .../:broker`, `GET .../:broker/login`, `GET .../:broker/callback` | session | `broker/session` |
| `GET /.well-known/oauth-protected-resource/api/v1/mcp`, `GET /.well-known/oauth-authorization-server`, `POST /oauth/register`, `POST /oauth/token` | public | `user/oauth` |
| `GET` / `POST /api/v1/oauth/consent`, `GET /api/v1/oauth/connections`, `DELETE .../:client` | session | `user/oauth` |
| `POST /api/v1/ai/ask` (only with `CLAUDE_API_KEY`) | session | `ai/assistant` |
| `/api/v1/mcp` (only with `PUBLIC_URL`, like every OAuth route) | OAuth bearer token | `ai/mcpserver` |
| anything else `GET` | public | `ui` (embedded Angular) |

## UI routes

`/login` is public. `/connect` (the OAuth consent page) needs a login and sits
outside the shell. Every other page is a sidebar entry in
[`layout/nav.ts`](../web/src/app/layout/nav.ts), or is opened from one
(`app.routes.ts`); entries without a page yet open `ui/planned`. The Assistant
is a panel on every page (Ctrl+K), not a route.

| Route | Page |
|---|---|
| `/` | `pages/overview` |
| `/market/quotes` | `pages/quotes` |
| `/market/candles` | `pages/candles` |
| `/market/instruments` | `pages/instruments` |
| `/trading/runs` | `pages/strategy-runs` |
| `/trading/runs/new` (`?from=<id>` duplicates one) | `pages/strategy-runs/strategy-run-form` |
| `/trading/runs/:id` | `pages/strategy-runs/strategy-run-detail` |
| `/research/backtests` | `pages/backtests` |
| `/research/backtests/new` (`?from=<id>` duplicates one) | `pages/backtests/backtest-form` |
| `/research/backtests/:id` | `pages/backtests/backtest-detail` |
| `/research/backtests/:id/edit` | `pages/backtests/backtest-form` |
| `/observability/logs` | `pages/logs` |
| `/observability/jobs` | `pages/jobs` |
| `/observability/services` | `pages/services` |
| `/settings/brokers` | `pages/broker-accounts` |
| `/settings/apps` | `pages/connected-apps` |

## Tables

Columns are in the migration that creates each table.

```mermaid
erDiagram
  users ||--o{ user_sessions : "has"
  users ||--o{ oauth_codes : "approved"
  users ||--o{ oauth_tokens : "one per client"
  users ||--o{ broker_accounts : "one per broker"
  broker_accounts ||--o| broker_sessions : "logged in as"
  instruments ||--o{ broker_instruments : "one per broker"
  instruments ||--o| universe_instruments : "chosen into"
  instruments ||--o{ candles : "has"
  instruments ||--o{ candle_syncs : "one per timeframe"
  instruments ||--o{ backtest_trades : "traded in"
  backtests ||--o{ backtest_trades : "last run's"
  instruments ||--o{ strategy_run_trades : "traded in"
  strategy_runs ||--o{ strategy_run_trades : "made"
  users ||--o{ ai_conversations : "asked"
  ai_conversations ||--o{ ai_messages : "in seq order"
```

| Table | Holds | Migration |
|---|---|---|
| `service_heartbeats` | last seen time and version of each binary | `00002` |
| `users`, `user_sessions` | app logins and server-side sessions | `00003` |
| `broker_accounts` | broker API credentials (secret encrypted), which one streams market data | `00004` |
| `broker_sessions` | broker access tokens (encrypted) | `00005` |
| `instruments`, `broker_instruments` | our instrument ids (prices in paise) and each broker's token for them | `00006` |
| `ticker_status` | marketd's ticker state, overwritten every 15 s | `00007` |
| `candles` | OHLCV per instrument and timeframe (hypertable) | `00008` |
| `logs` | every binary's log records, kept 7 days (hypertable) | `00009` |
| `universe_instruments` | the instruments the app works with, and the day each one's candles should go back to | `00010` |
| `oauth_codes`, `oauth_tokens` | OAuth codes and tokens for MCP clients (hashes only) | `00011`, `00012` |
| `candle_syncs` | from and up to when each instrument and timeframe was synced from the broker | `00013` |
| `ai_conversations`, `ai_messages` | every Assistant conversation, one row per API message | `00014` |
| `backtests` | backtests set up by the user: strategy name, params, instruments, dates, amount per trade and slippage; changing one deletes its trades | `00015` |
| `backtest_trades` | the trades of each backtest's last finished run, one row from entry to exit; still open at the end: no exit | `00016` |
| `strategy_runs` | paper and live runs of a strategy: name, mode, params, instruments, amount per trade, slippage and limits (trades per day, total in open trades), when each was stopped and its last heartbeat from engine; settings never change | `00017`, `00019` |
| `strategy_run_trades` | the trades of each strategy run, one row from entry to exit, with the signal's time and stop; no exit while open, at most one open per run and instrument | `00018` |

## NATS subjects and streams

Server: `natsd` on `NATS_PORT` (4222), monitoring on `NATS_HTTP_PORT` (8222).
Subjects follow `<domain>.v<N>.<type>[.<qualifier>]`; only marketd creates streams.

| Subject | Kind | Publisher → subscribers | Payload |
|---|---|---|---|
| `market.v1.tick.<id>` | core NATS | marketd ticker → trader `market/quote` | `ticker.Tick` |
| `market.v1.candle.<tf>.<id>` | JetStream `SNAPSHOT` | marketd candle snapshotter → engine candle cache | `candle.Message` |
| `system.v1.log.<service>` | JetStream `LOGS` | every binary → trader `trader-log-store` | one slog JSON record |
| `system.v1.jobs.<service>.list`, `.run` | core request-reply | trader `system/jobs` → each binary's `jobs.Serve` | `system/jobs` types |

`<id>` is `instruments.id`; `<tf>` is `1m`, `5m`, `15m`, `1h` or `1d`.

| Stream | Subjects | Storage | Max age | Limits | Consumers |
|---|---|---|---|---|---|
| `SNAPSHOT` | `market.v1.candle.>` | file | 24 h | 5 messages per subject, 1 GiB | engine: ordered consumer, last per subject then live |
| `LOGS` | `system.v1.log.>` | file | 24 h | 1 GiB, oldest dropped first | `trader-log-store`: durable, explicit ack, 30 s ack wait, max 20 deliveries |
