# Live ticks

**Trigger:** each trading session window from `market/calendar` (kite), or always (sim). **Runs in:** marketd.

## How it works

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
NATS, subject `market.v1.tick.<token>` (see `../architecture/reference.md`). Broker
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

## Code path

**marketd**

| #   | Function                           | File                                                                                                     | What                                                                                                                                                                                                                                |
| --- | ---------------------------------- | -------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | `serve()` step 3 → `newTicker()`   | [`marketd/main.go`](../../../cmd/marketd/main.go), [`marketd/ticker.go`](../../../cmd/marketd/ticker.go) | Picks `sim`, `kite` (when `MARKETD_TICKER_USER_ID` is set) or off; builds the `ticker.Status` and a `run` func around `ticker.Run` (kite) or `ticker.RunAlways` (sim).                                                              |
| 2   | `serve()` step 5 → `startTicker()` | [`marketd/ticker.go`](../../../cmd/marketd/ticker.go)                                                    | Runs `run` in a goroutine with its own cancel. The stop is deferred so it runs before NATS drains.                                                                                                                                  |
| 3   | `Run`                              | [`ticker/ticker.go`](../../../internal/market/ticker/ticker.go)                                          | `window()` → `calendar.NextSession` ([`calendar/calendar.go`](../../../internal/market/calendar/calendar.go)), sleeps until the window opens, then `RunAlways` with a deadline at the window's end.                                 |
| 4   | `RunAlways`                        | [`ticker/ticker.go`](../../../internal/market/ticker/ticker.go)                                          | Wraps `publisher` + `Status.tick` into `onTick`, calls the `Stream`, waits 1 minute and calls it again on error.                                                                                                                    |
| 5   | `Ticker`                           | [`zerodha/ticker.go`](../../../internal/broker/zerodha/ticker.go)                                        | The `ticker.Stream`: `tickerCredentials` (`account.Store.Get` + `session.Store.Get`, refuses an expired session), `kiteticker` with `OnConnect` (subscribe, full mode) and `OnTick` → `toTick`. Returns after 10 failed reconnects. |
| 6   | `publisher`                        | [`ticker/publish.go`](../../../internal/market/ticker/publish.go)                                        | JSON → `nc.Publish(Subject(token))`.                                                                                                                                                                                                |
| 7   | `Simulated`                        | [`ticker/sim.go`](../../../internal/market/ticker/sim.go)                                                | Dev source.                                                                                                                                                                                                                         |
| 8   | `Subscribe`                        | [`ticker/subscribe.go`](../../../internal/market/ticker/subscribe.go)                                    | Used by consumers (see [live prices](live-prices.md)).                                                                                                                                                                              |

## Data

- Reads `broker_accounts` + `broker_sessions` for one user (kite only).
- Publishes `market.v1.tick.<token>` (core NATS, JSON `ticker.Tick`).
- Writes no table on the tick path; status goes through [ticker status](ticker-status.md).

## Config

- `MARKETD_TICKER_SOURCE` (`kite` | `sim`; `sim` refused in prod),
  `MARKETD_TICKER_USER_ID` (0 = ticker off), `SECRETS_KEY`, `NATS_HOST`, `NATS_PORT`.

## Gaps

- Ticks are not stored, and candle building is planned (`NATS_GUIDE.md` Part 4).
- Streams one user's Kite session only.
- `internal/market/calendar/holidays.go` needs the 2027 list when NSE
  publishes it in December.
