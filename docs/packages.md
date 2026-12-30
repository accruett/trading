# Packages

The two `GENERATED` sections are rewritten by `make arch` (`make check` fails
if they are stale); the rest is hand-written.

Arrows mean "imports", between feature packages only
(`internal/<domain>/[<group>/]<feature>`). How the binaries wire them together:
[architecture.md](architecture.md#where-things-are-wired).

<!-- BEGIN GENERATED:graph -->
```mermaid
flowchart LR
  subgraph ai
    internal_ai_assistant["ai/assistant"]
    internal_ai_claude["ai/claude"]
    internal_ai_eval["ai/eval"]
    internal_ai_mcpserver["ai/mcpserver"]
    internal_ai_tools["ai/tools"]
  end
  subgraph broker
    internal_broker_account["broker/account"]
    internal_broker_session["broker/session"]
    internal_broker_zerodha["broker/zerodha"]
  end
  subgraph market
    internal_market_calendar["market/calendar"]
    internal_market_candle["market/candle"]
    internal_market_instrument["market/instrument"]
    internal_market_quote["market/quote"]
    internal_market_ticker["market/ticker"]
    internal_market_universe["market/universe"]
  end
  subgraph strategy
    internal_strategy_backtest["strategy/backtest"]
    internal_strategy_catalog["strategy/catalog"]
    internal_strategy_collection_macross["strategy/collection/macross"]
    internal_strategy_indicator["strategy/indicator"]
    internal_strategy_runs["strategy/runs"]
  end
  subgraph system
    internal_system_buildinfo["system/buildinfo"]
    internal_system_heartbeat["system/heartbeat"]
    internal_system_jobs["system/jobs"]
    internal_system_logs["system/logs"]
  end
  subgraph user
    internal_user_auth["user/auth"]
    internal_user_oauth["user/oauth"]
  end
  internal_ai_assistant --> internal_user_auth
  internal_ai_claude --> internal_ai_assistant
  internal_ai_claude --> internal_ai_tools
  internal_ai_eval --> internal_ai_assistant
  internal_ai_eval --> internal_ai_tools
  internal_ai_mcpserver --> internal_ai_tools
  internal_ai_mcpserver --> internal_system_buildinfo
  internal_ai_mcpserver --> internal_user_oauth
  internal_ai_tools --> internal_market_candle
  internal_ai_tools --> internal_market_ticker
  internal_ai_tools --> internal_system_heartbeat
  internal_ai_tools --> internal_system_logs
  internal_broker_account --> internal_user_auth
  internal_broker_session --> internal_broker_account
  internal_broker_session --> internal_user_auth
  internal_broker_zerodha --> internal_broker_account
  internal_broker_zerodha --> internal_broker_session
  internal_broker_zerodha --> internal_market_candle
  internal_broker_zerodha --> internal_market_instrument
  internal_broker_zerodha --> internal_market_ticker
  internal_market_candle --> internal_market_calendar
  internal_market_candle --> internal_market_instrument
  internal_market_candle --> internal_market_ticker
  internal_market_quote --> internal_market_ticker
  internal_market_ticker --> internal_market_calendar
  internal_market_ticker --> internal_market_instrument
  internal_market_universe --> internal_market_calendar
  internal_market_universe --> internal_market_candle
  internal_strategy_backtest --> internal_market_calendar
  internal_strategy_backtest --> internal_market_candle
  internal_strategy_catalog --> internal_strategy_collection_macross
  internal_strategy_collection_macross --> internal_market_candle
  internal_strategy_collection_macross --> internal_strategy_indicator
  internal_strategy_indicator --> internal_market_candle
  internal_strategy_runs --> internal_market_calendar
  internal_strategy_runs --> internal_market_candle
  internal_system_heartbeat --> internal_system_buildinfo
  internal_user_oauth --> internal_user_auth
```

Not drawn: `cmd/*` (wires everything) and the shared infrastructure every
feature may use: `config`, `crypt`, `db`, `httpserver`, `logger`, `messaging`, `scheduler`, `strategy`, `ui`.
<!-- END GENERATED:graph -->

<!-- BEGIN GENERATED:table -->
| Package | What it does |
|---|---|
| **Commands** | |
| `cmd/engine` | Will run strategies, orders, risk and reconciliation. |
| `cmd/marketd` | Owns market data. |
| `cmd/natsd` | Runs the NATS server (with JetStream) that every other binary connects to. |
| `cmd/trader` | Serves the API and UI and owns migrations. |
| **ai** | |
| `ai/assistant` | Answers a user's questions through an AI provider that runs the agent loop with the read-only tools. |
| `ai/claude` | Runs the Assistant on Claude through the Anthropic SDK. |
| `ai/eval` | Runs the Assistant against fixed scenarios and checks its answers. |
| `ai/mcpserver` | Serves the AI tools over MCP (streamable HTTP). |
| `ai/tools` | Holds the read-only tools an AI model can call. |
| **broker** | |
| `broker/account` | Stores each user's broker API credentials, secret encrypted, and which account the app uses for market data. |
| `broker/session` | Connects a user's broker account: login, encrypted access token, status and logout. |
| `broker/zerodha` | Implements login, instruments, the live ticker and historical candles for Kite Connect; it is the only package that imports gokiteconnect. |
| **market** | |
| `market/calendar` | Knows NSE/BSE trading days and session times (IST), including holidays and special sessions such as Muhurat trading. |
| `market/candle` | Builds OHLCV candles from live ticks, publishes them to the SNAPSHOT stream every 100 ms and upserts them into the candles table every second, overwrites them with the broker's historical candles daily, and serves the stored ones to the UI. |
| `market/instrument` | Keeps the platform's instruments in Postgres: one row per contract with our own id, and each broker's token mapped onto it, synced daily from the broker's Fetcher. |
| `market/quote` | Keeps each instrument's latest tick in trader's memory (not stored: empty after a restart). |
| `market/ticker` | Streams live broker ticks onto NATS during trading sessions (marketd) and decodes them for consumers (Subscribe, trader). |
| `market/universe` | Serves the API for the universe: the cash and index instruments the app works with, chosen by an admin. |
| **strategy** | |
| `strategy/backtest` | Serves the API for backtests: it lists the strategies one can use, saves a backtest's settings (strategy, params, instruments and days) and runs it, which replays the stored 1m candles to the strategy minute by minute and saves its trades. |
| `strategy/catalog` | Lists the strategies a user can pick. |
| `strategy/collection/macross` | The sample strategy: it enters when a fast simple moving average crosses a slow one and exits when it is on the other side again. |
| `strategy/indicator` | Computes technical indicators from candles. |
| `strategy/runs` | Serves the API for strategy runs, a strategy with its settings that trades live market data on paper or with real orders, and keeps the active ones going in engine. |
| **system** | |
| `system/buildinfo` | Holds version metadata injected at build time via -ldflags. |
| `system/heartbeat` | Records in service_heartbeats that each binary is alive. |
| `system/jobs` | Lists every binary's scheduled jobs and runs one on demand. |
| `system/logs` | Carries every binary's log records end to end: each binary publishes them to the LOGS stream (publish.go), trader stores them in the logs table, where they are kept 7 days (consume.go), and serves them to the UI (handler.go). |
| **user** | |
| `user/auth` | Handles user login, server-side sessions and the RequireUser middleware. |
| `user/oauth` | Lets known apps (Claude) call the MCP endpoint for a user who approved them: OAuth 2.1 on top of the app login. |
| **Infrastructure** | |
| `config` | Loads typed config from env vars (and .env in dev). |
| `crypt` | Encrypts small secrets at rest with a 32-byte key (secretbox; stored as nonce \|\| ciphertext). |
| `db` | Everything Postgres: pool, migrations and sqlc queries. |
| `httpserver` | Builds the Gin router marketd, engine and trader use (middleware, /healthz, /readyz, UI fallback) and runs it with graceful shutdown. |
| `logger` | Builds the process-wide slog logger: every record goes to stdout and, as JSON, to a second writer (logs.Publisher). |
| `messaging` | Wraps NATS: the server and the client connection used by all binaries. |
| `scheduler` | Wraps gocron v2: IST, no overlapping runs, logging and panic recovery. |
| `strategy` | Defines what a trading strategy is: it reads candles and gives entry and exit signals; its caller says which positions are open. |
| `ui` | Serves the Angular build that `make web` copies into dist/. |
<!-- END GENERATED:table -->
