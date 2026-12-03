# Live ticks and ticker status

**Trigger:** each trading session window from `market/calendar` (ticks);
marketd job every 15 s (`ticker-status`) and `GET /api/v1/market/ticker` from
the overview page (status). **Runs in:** marketd (ticks, status write), trader
(status read).

## How it works

### Live ticks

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
  R->>D: UniverseIDs (on every attempt)
  R->>M: Token(id) for each universe instrument id
  R->>Z: stream(ctx ending at window close, Kite tokens, onTick)
  Z->>D: broker_accounts (market_data account: API key) + broker_sessions (token)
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

The ticker streams from the app's market-data account: the `broker_accounts`
row with `market_data` set, chosen on `/settings/brokers` (the first account
saved gets it; see [credentials](../broker/credentials.md)). On every attempt
it reads which account that is and the session its user created through the
broker login flow, so a new login after Kite's 06:00 IST token reset, or a
different account chosen in the UI, is picked up on the next attempt without
restarting marketd. With no account chosen the attempt fails and retries. The
instruments are the [universe](universe.md) (`universe_instruments`), read
again on every attempt, so one added or removed in the UI applies from the
next connect. With an empty universe (or none of it listed by the broker) the
attempt does not connect: the status says so and it checks again a minute
later. Ticks carry our `instruments.id`, never a broker token: the ticker
subscribes with the broker's tokens from `instrument.TokenMap` (looked up
again on every attempt, so the 08:30 sync is used) and maps each tick's token
back to the id before publishing. It is connected only during a trading
session from `market/calendar` (holidays, weekends and special sessions such
as Muhurat included): from 5 min before pre-open to 15 min after the close.
Between sessions it sleeps; with no upcoming session (next year's holiday list
missing) it logs an error and checks again hourly.

Every tick is first handed to `Run`'s `onTick` (marketd's candle builder, in
process, see [live candles](candles.md)) and then published by
`ticker.streamSession` as JSON `ticker.Tick` on core NATS, subject
`market.v1.tick.<id>`. Broker streams only connect and convert to `Tick`
(leaving the id to the ticker); publishing is the ticker's job, so a new broker
implements `ticker.Stream` and nothing else. Ticks are not stored. Consumers
receive them with `ticker.Subscribe` (decodes JSON, drops invalid messages).

### Ticker status

```mermaid
sequenceDiagram
  participant R as ticker.Run
  participant S as ticker.Status (memory)
  participant J as status job (marketd)
  participant D as Postgres
  participant T as trader
  participant B as Browser
  R->>S: idle(next) / streaming() / retrying(err)
  R->>S: tick(now), per tick (no I/O)
  loop on start, then every 15 s
    J->>S: Snapshot()
    S-->>J: StatusSnapshot
    J->>D: UpsertTickerStatus (row per marketd host)
  end
  B->>T: GET /api/v1/market/ticker
  T->>D: GetTickerStatus (latest row)
  D-->>T: ticker_status row
  alt no row yet
    T-->>B: 404 {"error": ...}
  else
    T-->>B: {"ticker": {state, last_tick_at, alive, ...}}
  end
```

`ticker.Status` records what the ticker is doing: `disabled` (`Run` not
started yet), `idle` until `next_connect_at`, `streaming`, or
`retrying` after a stream error (`last_error`, e.g. an expired Kite session,
kept after recovery). Each tick only updates `last_tick_at` (receive time) and
`session_ticks` under a mutex; nothing on the tick path touches Postgres. The
marketd job `ticker.ScheduleStatus` saves a snapshot on start and every 15 s;
trader serves the latest row at `GET /api/v1/market/ticker` (404 before marketd
has run), with `alive` false once the row is older than 45 s. The overview
shows it, so a missing Kite login is visible before the session opens; it
shows `last_error` only while `retrying`.
`streaming` with an old `last_tick_at` means Kite is reconnecting inside the
stream.

## Code path

**marketd**

| #   | Function                           | File                                                                                                     | What                                                                                                                                                                                                                                                                         |
| --- | ---------------------------------- | -------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | `serve()` step 3 → `newTicker()`   | [`marketd/main.go`](../../../cmd/marketd/main.go), [`marketd/ticker.go`](../../../cmd/marketd/ticker.go) | Kite stream for the market-data account (`zerodha.Ticker`); builds the `ticker.Status` (`ticker.NewStatus`) and a `run` func that calls `ticker.Run` with `queries.UniverseIDs` as its `ticker.IDs`.                                                                         |
| 2   | `serve()` step 5 → `startTicker()` | [`marketd/ticker.go`](../../../cmd/marketd/ticker.go)                                                    | Runs `run` in a goroutine with its own cancel. The stop is deferred so it runs before NATS drains.                                                                                                                                                                           |
| 3   | `Run`                              | [`ticker/ticker.go`](../../../internal/market/ticker/ticker.go)                                          | `window()` → `calendar.NextSession` ([`calendar/calendar.go`](../../../internal/market/calendar/calendar.go)), sleeps until the window opens, then `streamSession` with a deadline at the window's end.                                                                      |
| 4   | `streamSession`                    | [`ticker/ticker.go`](../../../internal/market/ticker/ticker.go)                                          | Wraps `TokenMap.ID` + `Status.tick` + `onTick` + `publisher` into the `Stream`'s callback; `streamOnce` loads the ids, `brokerTokens` (ids → Kite tokens via `TokenMap.Token`), calls the `Stream` (none to subscribe to: no call); waits 1 minute and tries again on error. |
| 5   | `Ticker`                           | [`zerodha/ticker.go`](../../../internal/broker/zerodha/ticker.go)                                        | The `ticker.Stream`: `marketDataCredentials` (`account.Store.Get` + `session.Store.Get`, refuses an expired session), `kiteticker` with `OnConnect` (subscribe, full mode) and `OnTick` → `toTick`, passing the Kite token as a string. Returns after 10 failed reconnects.  |
| 6   | `publisher`                        | [`ticker/publish.go`](../../../internal/market/ticker/publish.go)                                        | JSON → `nc.Publish(subject(id))`.                                                                                                                                                                                                                                            |
| 7   | `Subscribe`                        | [`ticker/subscribe.go`](../../../internal/market/ticker/subscribe.go)                                    | Used by other binaries (see [live prices](live-prices.md)).                                                                                                                                                                                                                  |
| 8   | `Status`                           | [`ticker/status.go`](../../../internal/market/ticker/status.go)                                          | `idle`, `streaming`, `retrying`, `tick` (called from `Run`), `Snapshot`.                                                                                                                                                                                                     |
| 9   | `scheduleJobs()`                   | [`marketd/jobs.go`](../../../cmd/marketd/jobs.go)                                                        | Calls `ticker.ScheduleStatus(ctx, sched, queries, tickerStatus)`.                                                                                                                                                                                                            |
| 10  | `ScheduleStatus`                   | [`ticker/statusjob.go`](../../../internal/market/ticker/statusjob.go)                                    | Saves once (start-up fails if the DB is unusable), then every `StatusInterval`; `statusParams` → `UpsertTickerStatus`, keyed by hostname.                                                                                                                                    |

**trader**

| #   | Function           | File                                                              | What                                                                 |
| --- | ------------------ | ----------------------------------------------------------------- | -------------------------------------------------------------------- |
| 11  | `registerRoutes()` | [`trader/routes.go`](../../../cmd/trader/routes.go)               | `ticker.RegisterRoutes(authed, queries)`.                            |
| 12  | `status`           | [`ticker/handler.go`](../../../internal/market/ticker/handler.go) | `GetTickerStatus` → `toResponse` (`alive` when updated within 45 s). |

**UI**

| #   | Function | File                                                                      | What                                               |
| --- | -------- | ------------------------------------------------------------------------- | -------------------------------------------------- |
| 13  |          | [`overview/overview.ts`](../../../web/src/app/pages/overview/overview.ts) | Ticker card on the overview, refreshed every 15 s. |

## Data

- Reads `broker_accounts` + `broker_sessions` for one user and
  `universe_instruments` on every attempt.
- Uses `instrument.TokenMap` (loaded from `broker_instruments` by
  [instruments sync](instruments-sync.md)).
- Publishes `market.v1.tick.<id>`. Writes no table on the tick path.
- `ticker_status`: one row per marketd host, overwritten every 15 s;
  `GetTickerStatus` returns the most recent row.

Columns, subjects and routes: [`reference.md`](../../architecture/reference.md).

## Config

- `SECRETS_KEY`, `NATS_URL`. The account is chosen in the UI, not in config.

## Gaps

- Ticks are not stored.
- Streams one Kite session only; no backup account.
- Switching the market-data account (or deleting it), or changing the
  universe, takes effect at the next reconnect: a running connection keeps
  streaming the old account and instruments.
- `internal/market/calendar/holidays.go` needs the 2027 list when NSE
  publishes it in December.
