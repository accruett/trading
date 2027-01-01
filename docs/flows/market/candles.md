# Candles

**Trigger:** every tick in marketd (building); a snapshot loop (publishing and
saving); the `candle-session`, `candle-history` and engine's
`candle-cache-refresh` jobs; `GET /api/v1/market/candles` (reading).
**Runs in:** marketd (build, store, history); engine (cache); trader (read).

Only marketd builds and stores candles; strategies and the UI read the same
bars, and Kite's historical candles overwrite ours after the close. A
[backtest](../strategy/backtest.md) rebuilds bigger candles from the stored 1m
ones, in memory only and with the same buckets.

```mermaid
sequenceDiagram
  participant T as ticker (marketd)
  participant B as candle.Builder
  participant S as snapshotter
  participant N as NATS SNAPSHOT
  participant D as Postgres candles
  participant E as engine cache
  D->>B: on start: restore the session's forming candles
  T->>B: every tick, in process
  loop short interval
    S->>B: snapshot: newly closed + changed forming (all on save)
    S->>N: publish full candles
    S->>D: upsert (less often)
  end
  N-->>E: last per subject, then live
```

## Building

The ticker hands each tick to the builder before publishing it, so candles
keep building while NATS is down. The builder keeps the forming 1m, 5m, 15m,
1h and 1d candles in memory. Buckets count from the session open (so the last
1h candle of the day is short); the 1d candle starts at 00:00 IST like Kite's,
so the broker's day candle can replace ours in place. Volume is the change in
the tick's day-total volume.

A candle closes on rollover (a tick for a newer bucket) or by time, a short
grace after its bucket ends: Kite stamps ticks in whole seconds and they arrive
a little late. Once a bucket is closed, later ticks for it are dropped.

The `candle-session` job sets the session from `market/calendar` on start and
each morning, so a marketd that runs for days builds every day's candles.

## Publishing and storing

The snapshotter publishes every newly closed candle once and each forming
candle that a tick changed since the last snapshot, always the full candle.
The snapshot before each save is a full one: it publishes every forming
candle, changed or not, so a lost message is fixed within a second. The
`SNAPSHOT` stream keeps the last few messages per subject. Publishing does
not wait for acks; while NATS is down nothing is published, and saving goes
on.

Less often, from that full snapshot, it upserts the closed candles not saved
yet and the forming ones into `candles`, keyed by instrument, timeframe and
start; a forming candle overwrites its row until it closes. A failed save
keeps the pending candles for the next one. On shutdown it publishes and
saves once more.

## Restoring after a restart

On start, before the ticker, the builder reads the current session's rows and
makes each one whose bucket is still open a forming candle again; new ticks
extend it, so a restart never makes a stored candle worse. If the read fails,
marketd refuses to start, since an empty builder would overwrite stored rows.

## History sync

Kite's historical API is the source of truth for stored candles. The
`candle-history` job runs a few times after the close (a later run covers a
failed one) and from the [jobs](../system/jobs.md) page, never on start. For
each [universe](universe.md) instrument and timeframe it fetches from the day
of the last sync (`candle_syncs`) up to now and overwrites ours. A pair never
synced gets a look-back of up to 10 years, depending on the timeframe. When the
instrument's `history_from` in the universe is earlier than what was synced so far,
the next run fetches from that day again, for each timeframe that does not go back to it,
or from the usual day if Kite rejects that. To
download history again, delete the `candle_syncs` rows.

A request Kite rejects (no history for that token) is logged and skipped; any
other failure stops the run. Each pair is written and its sync saved as soon as
it is fetched.

## Engine cache

engine subscribes to `SNAPSHOT` and keeps every candle in memory per timeframe
and instrument; it never asks marketd for anything. Before it subscribes it
warms the cache up from Postgres, today's candles included: for the instruments
of the active [strategy runs](../strategy/runs.md), as many candles per timeframe
as the neediest run asks for. A run created later gets its stored candles the same
way just before it starts: the older ones go in front of the live ones, which stay
as they are. Every other instrument and timeframe starts with the
latest candle of its subject. Candles the stream still holds from an earlier day
are dropped, as the stored ones are corrected by the history sync.
`candle-cache-refresh` replaces the cache each morning with freshly loaded stored
candles for the runs active at that moment; if they cannot be read, the cache keeps the ones it has. engine refuses to
start without the stream.

## Reading

trader serves stored candles of one instrument and timeframe, newest first,
paged with `before`. It reads only Postgres, so it is at most one save behind
marketd. Each candle says whether it is still forming. The Candles page shows
them as a chart (TradingView Lightweight Charts, IST) or a table.

## Code path

1. `cmd/marketd`: `serve()` creates the stream and the builder, restores, starts the snapshotter, passes `BuildFromTick` to the ticker; `scheduleJobs()` → `candle.ScheduleSession`, `candle.ScheduleHistory`.
2. `candle.Builder`: `BuildFromTick`, `snapshot`, `Restore`.
3. `candle.RunSnapshotter` → `publishSnapshot`, `upsertAll` (`UpsertCandles`).
4. `candle` history: `syncHistory` with `zerodha.History` (splits ranges per Kite's limits, rate-limited).
5. `cmd/engine`: `serve()` → `candle.Cache.WarmUp`, then `candle.SubscribeSnapshots` into the cache; `scheduleJobs()` → `runs.Schedule`, whose jobs call `WarmUp` for a new run and `Cache.Refresh` each morning.
6. `cmd/trader`: `registerRoutes()` → `candle` handler `list`; UI `pages/candles`.

## Data

Stream `SNAPSHOT`; tables `candles` and `candle_syncs`; reads `universe_instruments`. Ticks and history both
need a live Kite session on the paid Connect plan.

## Gaps

- Candles missed while engine was disconnected stay incomplete in its cache until
  the next refresh or restart.
- When engine starts during market hours, a candle that closes between the warm-up and
  the subscription can keep its last saved values, up to a second old, or be missing.
- A history sync that finishes after the morning refresh does not reach the cache: run
  `candle-cache-refresh` from the Jobs page after it, before the market opens.
- Candles that close while NATS is down are never published, only saved.
- Ticks missed while marketd is down are lost until the history sync.
- Until the day's history sync, the 1d close is the last trade, not the
  official close. A new install or a newly added instrument has no history
  until the next run.
- The Candles page loads once per filter change; a forming candle doesn't move
  until the page reloads.
- That Kite has settled the day's candles by the first history run is assumed,
  not verified.
