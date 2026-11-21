# Packages

The two `GENERATED` sections are rewritten by `make arch` (`make check` fails
if they are stale); the rest is hand-written.

Arrows mean "imports", between feature packages only
(`internal/<domain>/<feature>`). How the binaries wire them together:
[`overview.md`](overview.md).

<!-- BEGIN GENERATED:graph -->

```mermaid
flowchart LR
  subgraph broker
    internal_broker_account["broker/account"]
    internal_broker_session["broker/session"]
    internal_broker_zerodha["broker/zerodha"]
  end
  subgraph market
    internal_market_calendar["market/calendar"]
    internal_market_instrument["market/instrument"]
    internal_market_quote["market/quote"]
    internal_market_ticker["market/ticker"]
  end
  subgraph system
    internal_system_buildinfo["system/buildinfo"]
    internal_system_heartbeat["system/heartbeat"]
  end
  subgraph user
    internal_user_auth["user/auth"]
  end
  internal_broker_account --> internal_user_auth
  internal_broker_session --> internal_broker_account
  internal_broker_session --> internal_user_auth
  internal_broker_zerodha --> internal_broker_account
  internal_broker_zerodha --> internal_broker_session
  internal_broker_zerodha --> internal_market_instrument
  internal_broker_zerodha --> internal_market_ticker
  internal_market_quote --> internal_market_ticker
  internal_market_ticker --> internal_market_calendar
  internal_system_heartbeat --> internal_system_buildinfo
```

Not drawn: `cmd/*` (wires everything) and the shared infrastructure every
feature may use: `config`, `crypt`, `db`, `httpserver`, `logger`, `messaging`, `scheduler`, `ui`.

<!-- END GENERATED:graph -->

<!-- BEGIN GENERATED:table -->

| Package             | What it does                                                                                                                                                           |
| ------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Commands**        |                                                                                                                                                                        |
| `cmd/marketd`       | Hosts the embedded NATS server and owns market data: ticks, candle building and historical sync.                                                                       |
| `cmd/trader`        | Serves the API and the embedded UI, runs trading logic and owns database migrations.                                                                                   |
| **broker**          |                                                                                                                                                                        |
| `broker/account`    | Stores each user's broker API credentials.                                                                                                                             |
| `broker/session`    | Connects a user's broker account: the broker login redirect and callback, the encrypted access token, connection status and logout.                                    |
| `broker/zerodha`    | The Zerodha Kite Connect integration.                                                                                                                                  |
| **market**          |                                                                                                                                                                        |
| `market/calendar`   | Knows NSE/BSE trading days and session times (IST): weekends, exchange holidays and special sessions such as Muhurat trading.                                          |
| `market/instrument` | Keeps today's tradable instruments (stocks, indices, futures, options) in Postgres.                                                                                    |
| `market/quote`      | Keeps the latest live price of each instrument in trader's memory, fed by tick messages from NATS (see market/ticker.Subscribe).                                       |
| `market/ticker`     | Streams live ticks from the broker's websocket and publishes them on core NATS.                                                                                        |
| **system**          |                                                                                                                                                                        |
| `system/buildinfo`  | Holds version metadata injected at build time via -ldflags.                                                                                                            |
| `system/heartbeat`  | Records that a process is alive in service_heartbeats, so each binary (and the UI) can see whether the other one is running.                                           |
| **user**            |                                                                                                                                                                        |
| `user/auth`         | Handles user login, server-side sessions and the RequireUser middleware.                                                                                               |
| **Infrastructure**  |                                                                                                                                                                        |
| `config`            | Loads typed configuration from environment variables (and an optional .env file for local development).                                                                |
| `crypt`             | Locks small secrets (broker tokens) with a 32-byte key before they are stored.                                                                                         |
| `db`                | Everything Postgres: the connection pool, migrations (migrations/_.sql) and the typed queries that sqlc generates from queries/_.sql.                                  |
| `httpserver`        | Builds the Gin router both binaries use (middleware, /healthz, /readyz, UI fallback) and runs it with graceful shutdown.                                               |
| `logger`            | Builds the process-wide slog logger.                                                                                                                                   |
| `messaging`         | Wraps NATS: the server embedded in marketd and the client connection used by both binaries.                                                                            |
| `scheduler`         | Wraps gocron v2 with the conventions every job in the system follows: IST timezone, no overlapping runs, logging, panic recovery and context cancellation on shutdown. |
| `ui`                | Serves the Angular app embedded into the trader binary at build time.                                                                                                  |

<!-- END GENERATED:table -->

Hand-written notes the generator cannot know:

- `internal/db` also holds sqlc output (`*.sql.go`, `models.go`, `db.go`).
  Never edit those; change `queries/*.sql` or add a migration, then `make sqlc`.
- `internal/system/heartbeat` is the reference layout for a new feature package.
- Features live under `internal/<domain>/<feature>` (`broker`, `market`, `user`,
  `system`); shared infrastructure stays flat at `internal/<name>`.
