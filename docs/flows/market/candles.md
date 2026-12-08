# Live candles

**Trigger:** every tick the marketd ticker receives, in process (builder);
every 100 ms (snapshotter: publish; save every second); on start and daily at 08:00 IST (session job);
daily at 08:00 IST in engine (cache refresh);
once on start, before the ticker (restore); daily at 16:00, 18:00 and 20:00 IST or "Run now"
on the jobs page (history sync); a `GET /api/v1/market/candles`
(reading).
**Runs in:** marketd; cache in engine; reading in trader.

## How it works

```mermaid
sequenceDiagram
  participant R as ticker.streamSession (marketd)
  participant B as candle.Builder
  participant N as NATS
  participant S as candle.RunSnapshotter
  participant D as Postgres candles
  D->>B: on start: Restore(now), the session's forming candles
  R->>B: onTick = BuildFromTick(tick), id already mapped
  B->>B: drop if outside the session or its bucket is already closed
  B->>B: new bucket: move the previous candle to closed
  B->>B: update the forming candle for 1m, 5m, 15m, 1h, 1d
  R->>N: then publish market.v1.tick.#lt;id#gt;
  loop every 100 ms
    S->>B: snapshot(now)
    B->>B: close candles whose bucket ended 2 s or more ago
    B-->>S: closed (each once) + forming (copies)
    S->>N: publish market.v1.candle.#lt;tf#gt;.#lt;id#gt; (stream SNAPSHOT)
    S->>S: add closed to pending
    opt every 10th snapshot (1 s)
      S->>D: UpsertCandles, pending + forming in one batch
      S->>S: saved: clear pending
    end
  end
```

### Building

marketd builds 1m, 5m, 15m, 1h and 1d candles from every tick and keeps the
forming ones in memory. The ticker hands each tick to the builder directly,
before publishing it, so candles keep building while NATS is down, and ticks
from any other publisher on `market.v1.tick.>` never reach the builder.

Buckets count from the session open, so 1h candles start at 09:15, 10:15, …
and the last one of the day is 15 minutes long. The 1d candle starts at
00:00 IST of the session's date, as Kite's day candles do, so the broker's
day candle can replace ours in place; it still ends at the close. Ticks before the open or
at/after the close are dropped. Volume is the change in the tick's day-total
volume; the first tick of an instrument in a session adds 0. A late tick
(older than the instrument's current candle) is skipped for that timeframe but
still updates the longer ones it falls in.

The `candle-session` job sets the session from `calendar.SessionOn` on
marketd start (before the ticker starts) and daily at 08:00 IST, before any
session's pre-open, so a marketd that runs for days builds every day's
candles. On a day with no session (weekend, holiday) the builder keeps the
previous one, whose window has passed, so every tick is dropped. The builder
keeps no candle cache; engine has its own (see [Caching](#caching-engine)).

### Closing

A candle closes in one of two ways, whichever comes first:

- **Rollover:** a tick for a newer bucket of the same instrument moves the
  old candle, with every tick it got, to the builder's closed list.
- **Time:** each snapshot closes every candle whose bucket ended at least
  2 s (`closeGrace`) before now, so an instrument that stops trading still
  gets its candle closed. A bucket never ends after the session close: the
  15:15 1h candle and the 1d candle both end at 15:30.

The grace exists because Kite tick timestamps are whole exchange seconds and
arrive a little after the fact: a tick stamped 09:15:59 that arrives at
09:16:00.5 still lands in the 09:15 candle. Once a bucket is closed by time,
the builder drops any later tick for it in that timeframe instead of starting
a new one-tick candle.

### Publishing

`RunSnapshotter` runs in its own goroutine. Every 100 ms it takes a snapshot:
the candles closed since the last one (each handed out once) and copies of
the forming ones. It publishes each as a full candle, closed ones first, on
its timeframe and instrument's subject. A closed candle and the next forming
one share a subject, so the `SNAPSHOT` stream keeps the last 5 messages of
each: a subscriber has about 400 ms to read a closed candle before newer
forming ones push it out. One that is further behind (slow or disconnected)
can miss it and keep an older version; Postgres has the final one.

Publishing does not wait for acks. While NATS is down nothing is published
or buffered, and the first snapshot after the reconnect carries the current
candles; saving goes on.

`SubscribeSnapshots` gives a subscriber the last candle of every subject,
then updates as they come.

### Caching (engine)

On start engine subscribes with `SubscribeSnapshots` and puts every candle
into its `candle.Cache`, in memory: per timeframe and instrument, oldest
first. A candle with the same start as the last one replaces it, a newer one
is appended, an older one is ignored. So the cache starts with the latest
candle of each and grows while engine runs. If the stream does not exist
(marketd never ran) or NATS is down, engine refuses to start; after a
reconnect it carries on by itself.

The `candle-cache-refresh` job clears the cache daily at 08:00 IST, before
any session's pre-open, so it holds one session's candles. It does not run on
start.

### Storing

Every 10th snapshot (once a second) the snapshotter upserts the closed
candles not saved yet (`pending`) and the current forming ones into `candles`
in one batch, keyed by instrument id, timeframe and bar start, so a forming
candle overwrites its row each second until it closes; a row whose values
have not changed is left untouched (no new row version). Postgres runs the
batch as one transaction. If it fails or takes over 2 s, the error is logged
and `pending` is kept for the next save. Publishing waits while a save runs.

### Restoring after a restart

On start, after the session is set and before the ticker starts, marketd calls
`Restore`: it reads the current session's rows from `candles` (from 00:00 IST,
so the 1d row is included) and makes each
one whose bucket has not closed yet (same `closeGrace` cutoff as a snapshot) a
forming candle again. The next ticks extend it like any candle: the stored open
stays, high and low only widen, close is the latest tick, and volume adds to the
stored one (the first tick after the restart only sets the baseline). So a
restart never makes a stored candle worse. Rows of buckets that closed before
the restart are not loaded and stay as stored. If the read fails, marketd
refuses to start, since an empty builder would overwrite the stored rows.

### History sync

Kite's historical API is the source of truth for stored candles. The
`candle-history` job runs daily at 16:00 IST, after the close, again at 18:00
and 20:00 in case that run failed (no retries within a run), and on demand
from the [jobs](../system/jobs.md) page. It does not run on start, so a
restart never re-syncs. For each instrument in the
[universe](universe.md) (read at the start of every run) and timeframe it
fetches from 00:00 IST on the day of the newest candle an earlier sync stored
(`candle_syncs`) up to now, and upserts Kite's candles over ours. So the 16:00 run overwrites
today's tick-built candles (and yesterday's again), the next run after downtime
fills the missed days, and a pair never synced gets the look-back: 1m 60
days, 5m and 15m 1 year, 1h 2 years, 1d 10 years. The newest stored candle
would be the wrong start: live ticks write candles too, so a failed sync
followed by a live day would leave the days before it unsynced. To download
history again, delete the `candle_syncs` rows; deleting only `candles` is not
enough.

Kite's `day` candles start at 00:00 IST, like ours, so they replace our row.
Run mid-session, the sync fills the buckets that closed while marketd
was down; the buckets still forming are the builder's (restored, plus new
ticks), and its snapshots overwrite Kite's rows for them until the 16:00
run. The fetcher splits each range into requests Kite accepts (1m: 60 days,
5m: 100, 15m: 200, 1h: 400, 1d: 2000) and sends at most about 3 a second.

A request Kite rejects (`InputException`, e.g. a token it has no history
for) is logged and skipped. Any other failure (no Kite session, no
historical plan) stops the run, and the scheduler logs it. Each instrument and timeframe is written as soon as it is fetched,
and `candle_syncs` is saved right after, so a pair that failed, was
rejected or got no candles is fetched from the same day again.

On shutdown the ticker stops first, then the snapshotter publishes and saves
once more (5 s timeout), then NATS and the pool close.

### Reading

trader serves the stored candles of one instrument and timeframe, newest
first, to the Candles page (`/market/candles`): `before` pages back, `limit`
caps the rows (default 200, at most 1000). It reads only Postgres, so it
shows what marketd last flushed, at most a second behind. Each candle says
whether it is `forming`: its bucket belongs to today's session (from
`calendar.SessionOn`) and has not ended, with the same bucket ends as the
builder (the last 1h and the 1d candle end at the close). The page picks an
instrument from the universe and a timeframe, loads 500 candles once per
change (no refresh), and shows them as a chart (the default: candlesticks
with volume, drawn with TradingView Lightweight Charts, times in IST) or as a
table with each close's change against the older candle. The chart closes
time gaps: a missing candle shows only as a skipped time label.

## Code path

**marketd**

| #   | Function                                        | File                                                                | What                                                                                                                                                                                                                                              |
| --- | ----------------------------------------------- | ------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | `serve()` step 2–3                              | [`marketd/main.go`](../../../cmd/marketd/main.go)                   | Creates the `SNAPSHOT` stream and the Builder, starts the snapshotter (stop deferred before the ticker's), passes `BuildFromTick` to `newTicker` as `onTick`.                                                                                                    |
| 2   | `scheduleJobs()`                                | [`marketd/jobs.go`](../../../cmd/marketd/jobs.go)                   | Calls `candle.ScheduleSession(sched, candleBuilder, log)`, then `candle.ScheduleHistory` with `zerodha.History` and `queries.UniverseIDs`.                                                                                                        |
| 3   | `ScheduleSession`, `setSession`                 | [`candle/schedule.go`](../../../internal/market/candle/schedule.go) | Sets today's session now, then registers `candle-session` at 08:00 IST; keeps the previous session on a day without one.                                                                                                                          |
| 4   | `serve()` after step 4                          | [`marketd/main.go`](../../../cmd/marketd/main.go)                   | Calls `candleBuilder.Restore` once the session is set, before the ticker starts; an error stops the boot.                                                                                                                                         |
| 5   | `Restore`, `seed`                               | [`candle/restore.go`](../../../internal/market/candle/restore.go)   | `ListSessionCandles` (`queries/candles.sql`), then makes every row whose bucket is still open a forming candle.                                                                                                                                   |
| 6   | `startSnapshotter`                              | [`marketd/main.go`](../../../cmd/marketd/main.go)                   | Runs `RunSnapshotter` in a goroutine on a context that ignores shutdown; stop cancels it and waits for the final flush.                                                                                                                           |
| 7   | `streamSession`                                 | [`ticker/ticker.go`](../../../internal/market/ticker/ticker.go)     | Maps the broker token to the instrument id, calls `onTick`, then publishes.                                                                                                                                                                       |
| 8   | `BuildFromTick`                                 | [`candle/builder.go`](../../../internal/market/candle/builder.go)   | Session check, volume delta, bucket per timeframe, drops ticks for closed buckets, closes on rollover, updates OHLC.                                                                                                                              |
| 9   | `snapshot`                                      | [`candle/builder.go`](../../../internal/market/candle/builder.go)   | Closes candles by time, hands out closed (once) + forming.                                                                                                                                                   |
| 10  | `RunSnapshotter`                                | [`candle/snapshot.go`](../../../internal/market/candle/snapshot.go) | 100 ms loop: snapshot, publish; every 10th also saves; both once more when its context ends.                                                                                                                                                                |
| 11  | `upsertAll`                                     | [`candle/store.go`](../../../internal/market/candle/store.go)       | `UpsertCandles` (`queries/candles.sql`, `:batchexec`): inserts each bar or overwrites it, skipping bars whose values are unchanged.                                                                                                               |
| 12  | `ScheduleHistory`, `syncHistory`, `historyFrom` | [`candle/history.go`](../../../internal/market/candle/history.go)   | Registers `candle-history` with `sched.Cron` at 16:00, 18:00 and 20:00 IST (not on start); loads the universe ids, then per instrument and timeframe: `GetCandleSync` (`queries/candles.sql`), fetch (skip on `ErrHistoryRejected`), `upsertAll`, `SaveCandleSync`. |
| 13  | `History`, `historyFetcher`, `chunks`           | [`zerodha/history.go`](../../../internal/broker/zerodha/history.go) | `candle.HistoryFetcher` over `GetHistoricalData` with `marketDataCredentials`: IST request times, ranges split per Kite's limit, requests 350 ms apart, rupees to paise; `InputException` wrapped as `candle.ErrHistoryRejected`.                 |
| 14  | `Set`, `Last`                                   | [`candle/cache.go`](../../../internal/market/candle/cache.go)       | `candle.Cache`, filled in `serve()` step 3 of [`engine/main.go`](../../../cmd/engine/main.go).                                                                                                                                                                                         |
| 15  | `publishSnapshot`, `SubscribeSnapshots` | [`candle/stream.go`](../../../internal/market/candle/stream.go) | The `SNAPSHOT` stream: its declaration, publisher and subscriber. |
| 16  | `ScheduleCacheRefresh`, `Clear` | [`candle/schedule.go`](../../../internal/market/candle/schedule.go), [`candle/cache.go`](../../../internal/market/candle/cache.go) | engine's `candle-cache-refresh` job, registered in [`engine/jobs.go`](../../../cmd/engine/jobs.go): clears the cache at 08:00 IST. |

**trader**

| #   | Function                    | File                                                              | What                                                                                                                            |
| --- | --------------------------- | ----------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| 1   | `registerRoutes()`          | [`trader/routes.go`](../../../cmd/trader/routes.go)               | Calls `candle.RegisterRoutes` on the logged-in group.                                                                           |
| 2   | `list`, `parseParams`       | [`candle/handler.go`](../../../internal/market/candle/handler.go) | Validates the query, `ListCandles` (`queries/candles.sql`), maps rows to the response.                                          |
| 3   | `Forming`, `bucketEnd`      | [`candle/handler.go`](../../../internal/market/candle/handler.go) | Today's session from `calendar.SessionOn`, then the builder's bucket end.                                                       |
| 4   | `Candles`, `CandlesService` | [`pages/candles`](../../../web/src/app/pages/candles/candles.ts)  | Universe picker (`GET /market/universe`), timeframe, Up to (IST); one request per change; `toRows` formats and adds the change. |

## Data

- Builder: no NATS subscription; fed in process by the ticker, memory only.
- Stream `SNAPSHOT`, published by the snapshotter.
- Table `candles`, written by the snapshotter and the history sync, and
  `candle_syncs`, by the history sync only (see
  [`reference.md`](../../architecture/reference.md)).

## Config

- Ticks only arrive while the market-data account has a live Kite session
  (see [ticker](ticker.md)); the history sync needs one too, and the paid
  Kite Connect plan (the free Personal plan has no historical data).

## Gaps

- Nothing reads engine's cache yet.
- engine's cache has no history: a restart leaves only the latest candle of
  each timeframe and instrument, and bars that close while it is disconnected
  stay incomplete or missing. The 16:00 history sync does not reach it.
- An engine that starts between 08:00 and the open loads the previous
  session's last candles again: the stream keeps them for 24 h.
- "Run now" on `candle-cache-refresh` during a session drops the day's closed
  candles from the cache; only the forming ones come back.
- Every snapshot publishes every forming candle, changed or not.
- Candles that close while NATS is down are never published, only saved.
- The Candles page loads once per filter change: a forming candle does not
  move until the filters change or the page reloads. A candle marketd
  stopped updating (marketd down mid-bucket) still shows as forming until
  its bucket ends.
- Ticks missed while marketd is down are lost: a restored candle lacks their
  price extremes and volume, a bucket that ends during the downtime keeps its
  last flushed row, and a bucket entirely inside the downtime has no row.
- A tick that arrives after its 1m bucket closed is dropped for 1m but still
  counts toward 5m–1d, so 1m volumes can sum to slightly less than 5m's.
- Closed candles of a failed final flush on shutdown are lost.
- Until the 16:00 history sync, today's candles are tick-built, so the 1d
  close is the last trade, not the official close.
- A fresh install, or a restart after downtime, has no history until the
  16:00 run or a "Run now" on the jobs page.
- An instrument added to the universe gets its look-back at the next run
  (16:00, 18:00, 20:00 IST or "Run now"), not at once.
- 16:00 IST is assumed to be after Kite settles the day's candles; not
  verified.
