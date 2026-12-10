# Live ticks and ticker status

**Trigger:** each trading session from `market/calendar` (ticks); a
`ticker-status` job and `GET /api/v1/market/ticker` (status).
**Runs in:** marketd (ticks, status write), trader (status read).

## Live ticks

The ticker is connected only during a trading session (holidays, weekends and
special sessions such as Muhurat come from `market/calendar`), from shortly
before pre-open to shortly after the close. Between sessions it sleeps.

It streams from the app's market-data account (see
[credentials](../broker/credentials.md)), with the session that account's
user created by [connecting](../broker/connect.md). On every connect attempt it
reads the account, the session and the [universe](universe.md) again, so a new
Kite login after the daily 06:00 IST reset, another account or a changed
universe is picked up without restarting marketd. A failed attempt (no
session, expired token, broker gave up reconnecting) is retried a minute later.

Ticks carry our `instruments.id`, never a broker token: the ticker subscribes
with Kite's tokens from `instrument.TokenMap` and maps each tick back to our id.
Every tick goes first to marketd's [candle builder](candles.md), in process,
then onto core NATS as `market.v1.tick.<id>`. Ticks are not stored. A broker
stream only connects and converts to `Tick`; publishing is the ticker's job, so
a new broker implements `ticker.Stream` and nothing else.

```mermaid
sequenceDiagram
  participant R as ticker.Run (marketd)
  participant D as Postgres
  participant K as Kite websocket
  participant N as NATS
  R->>R: sleep until the session window opens
  R->>D: account, session, universe
  R->>K: connect, subscribe (full mode)
  K-->>R: ticks
  R->>R: Kite token → our id; candle builder
  R->>N: market.v1.tick.<id>
  Note over R,K: window closes: disconnect, wait for the next session
```

## Ticker status

`ticker.Status` records in memory what the ticker is doing: `idle` until the
next connect, `streaming`, or `retrying` with the last error. Each tick only
updates the last tick time and a counter; nothing on the tick path touches
Postgres. A marketd job saves a snapshot to `ticker_status` on a short
interval, and trader serves the latest row to the overview page, so a missing
Kite login shows before the session opens. `streaming` with an old last tick
means Kite is reconnecting inside the stream.

## Code path

1. `cmd/marketd`: `newTicker()` builds the Kite stream and `ticker.Status`; `startTicker()` runs `ticker.Run`.
2. `ticker.Run` → `streamSession` → `streamOnce` (ids → Kite tokens, call the stream, retry on error).
3. `zerodha.Ticker`: market-data credentials, kiteticker connect, `toTick`.
4. `ticker` `publisher` → NATS; `ticker.Subscribe` for consumers ([live prices](live-prices.md)).
5. `cmd/marketd`: `scheduleJobs()` → `ticker.ScheduleStatus` → `UpsertTickerStatus`.
6. `cmd/trader`: `registerRoutes()` → `ticker` handler `status`; UI `pages/overview`.

## Data

Reads `broker_accounts`, `broker_sessions`, `universe_instruments`; uses
`TokenMap` from [instruments sync](instruments-sync.md). Publishes
`market.v1.tick.<id>`. Writes `ticker_status`.

## Gaps

- Streams one Kite session only; no backup account.
- A changed account or universe takes effect at the next reconnect.
- One connection streams at most 3000 instruments (Kite's limit): past that,
  the lowest 3000 ids are subscribed and the rest skipped with a warning; the
  status still counts them all.
- The NSE holiday list in `internal/market/calendar/holidays.go` needs next
  year's dates each December.
