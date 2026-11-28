# Live ticks

**Trigger:** each trading session window from `market/calendar`. **Runs in:** marketd.

## How it works

```mermaid
sequenceDiagram
  participant R as ticker.Run (marketd goroutine)
  participant Z as zerodha.Ticker (ticker.Stream)
  participant M as instrument.TokenMap
  participant D as Postgres
  participant C as market/calendar
  participant K as Kite websocket
  participant N as NATS (core)
  R->>C: NextSession(now)
  C-->>R: session: window = pre-open − 5 min … close + 15 min
  R->>R: sleep until the window opens (at once if started mid-session)
  R->>M: Token(id) for each subscribed instrument id
  R->>Z: stream(ctx ending at window close, Kite tokens, onTick)
  Z->>D: broker_accounts (API key) + broker_sessions (token) for MARKETD_TICKER_USER_ID
  Z->>K: connect; on every connect: subscribe tokens, full mode
  K-->>Z: binary ticks
  Z-->>R: onTick(Kite token, Tick): rupees → paise, exchange time in UTC
  R->>M: ID(Kite token) → Tick.InstrumentID (unmapped: dropped)
  R->>R: onTick(tick): marketd's candle builder, in process
  R->>N: publish market.v1.tick.#lt;id#gt; (JSON Tick, fire-and-forget)
  Z-->>R: error (no/expired session, or 10 reconnects failed)
  R->>R: wait 1 min, call stream again with fresh credentials (until window close)
  Note over R,K: window closes: ctx deadline disconnects; loop to the next session
```

The ticker runs only when `MARKETD_TICKER_USER_ID` (an app `users.id`) is set. It
reads the session the user created through the broker login flow, so after
Kite's 06:00 IST token reset a new login from the UI is picked up on the next
attempt without restarting marketd. The instruments are a fixed list of
`<segment>:<tradingsymbol>` keys in `cmd/marketd` (`tickerInstruments`),
resolved to platform ids once when the ticker starts (only instruments the
broker lists today, so an old row with a reused symbol is never picked), until strategies choose
their instruments. Ticks carry our `instruments.id`, never a broker token: the
ticker subscribes with the broker's tokens from `instrument.TokenMap` (looked
up again on every attempt, so the 08:30 sync is used) and maps each tick's
token back to the id before publishing. It is
connected only during a trading session from `market/calendar` (holidays,
weekends and special sessions such as Muhurat included): from 5 min before
pre-open to 15 min after the close. Between sessions it sleeps; with no
upcoming session (next year's holiday list missing) it logs an error and checks
again hourly.

Every tick is first handed to `Run`'s `onTick` (marketd's candle builder, in
process, see [live candles](live-candles.md)) and then published by
`ticker.streamSession` as JSON `ticker.Tick` on core NATS, subject
`market.v1.tick.<id>` (see `../architecture/reference.md`). Broker streams
only connect and convert to `Tick` (leaving the id to the ticker); publishing
is the ticker's job, so a new broker implements `ticker.Stream` and nothing
else. Ticks are not stored.
Consumers receive them with `ticker.Subscribe` (decodes JSON, drops invalid
messages).

## Code path

**marketd**

| #   | Function                           | File                                                                                                     | What                                                                                                                                                                                                                                |
| --- | ---------------------------------- | -------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | `serve()` step 3 → `newTicker()`   | [`marketd/main.go`](../../../cmd/marketd/main.go), [`marketd/ticker.go`](../../../cmd/marketd/ticker.go) | Kite when `MARKETD_TICKER_USER_ID` is set, else off; builds the `ticker.Status` and a `run` func that resolves `tickerInstruments` to ids (sqlc `InstrumentIDsByKey`) and calls `ticker.Run`.                                                                                                               |
| 2   | `serve()` step 5 → `startTicker()` | [`marketd/ticker.go`](../../../cmd/marketd/ticker.go)                                                    | Runs `run` in a goroutine with its own cancel. The stop is deferred so it runs before NATS drains.                                                                                                                                  |
| 3   | `Run`                              | [`ticker/ticker.go`](../../../internal/market/ticker/ticker.go)                                          | `window()` → `calendar.NextSession` ([`calendar/calendar.go`](../../../internal/market/calendar/calendar.go)), sleeps until the window opens, then `streamSession` with a deadline at the window's end.                                 |
| 4   | `streamSession`                    | [`ticker/ticker.go`](../../../internal/market/ticker/ticker.go)                                          | `brokerTokens` (ids → Kite tokens via `TokenMap.Token`), wraps `TokenMap.ID` + `Status.tick` + `onTick` + `publisher` into the `Stream`'s callback, calls the `Stream`, waits 1 minute and calls it again on error.                                                                                                                    |
| 5   | `Ticker`                           | [`zerodha/ticker.go`](../../../internal/broker/zerodha/ticker.go)                                        | The `ticker.Stream`: `tickerCredentials` (`account.Store.Get` + `session.Store.Get`, refuses an expired session), `kiteticker` with `OnConnect` (subscribe, full mode) and `OnTick` → `toTick`, passing the Kite token as a string. Returns after 10 failed reconnects. |
| 6   | `publisher`                        | [`ticker/publish.go`](../../../internal/market/ticker/publish.go)                                        | JSON → `nc.Publish(subject(id))`.                                                                                                                                                                                                |
| 7   | `Subscribe`                        | [`ticker/subscribe.go`](../../../internal/market/ticker/subscribe.go)                                    | Used by other binaries (see [live prices](live-prices.md)).                                                                                                                                                                           |

## Data

- Reads `broker_accounts` + `broker_sessions` for one user; `instruments` once at start (symbols → ids).
- Uses `instrument.TokenMap` (loaded from `broker_instruments` by [instruments sync](instruments-sync.md)).
- Publishes `market.v1.tick.<id>` (core NATS, JSON `ticker.Tick`).
- Writes no table on the tick path; status goes through [ticker status](ticker-status.md).

## Config

- `MARKETD_TICKER_USER_ID` (0 = ticker off), `SECRETS_KEY`, `NATS_URL`.

## Gaps

- Ticks are not stored.
- Streams one user's Kite session only.
- `internal/market/calendar/holidays.go` needs the 2027 list when NSE
  publishes it in December.
