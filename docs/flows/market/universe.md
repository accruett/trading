# Instrument universe

**Trigger:** the Instruments page: `GET`, `PUT`, `DELETE /api/v1/market/universe[/:instrument_id]`,
`PUT /api/v1/market/universe/:instrument_id/history`,
`GET /api/v1/market/instruments/search`. **Runs in:** trader (edits), marketd (reads).

The universe is the set of instruments the app works with, chosen on
`/market/instruments`. It is app-wide. Only instruments the market-data broker
lists today can be added, which the [instruments sync](instruments-sync.md)
limits to NSE EQ-series stocks and NSE indices. If the broker stops listing one,
marketd skips it and the page marks it "not listed".

trader and marketd share only the `universe_instruments` table. marketd reads
it when the ticker connects ([live ticks](ticker.md)) and when the history
sync runs ([candles](candles.md)); there is no notification, so a change
applies from the next connect and the next history run. An empty universe
means no ticks and no history.

The page can also set the day an instrument's candles go back to (`history_from`, 1 January
2021 at the earliest, where the holiday lists start) and then starts the
[`candle-history` job](../system/jobs.md), which fetches the older candles.
Beside it the page shows the first stored 1m candle, which is later for a stock listed since.

A [backtest](../strategy/backtest.md) or a [strategy run](../strategy/runs.md) can only
be saved with stocks from the universe.
Direction: live subscriptions will follow what the running strategies need, within it.

```mermaid
sequenceDiagram
  participant U as Instruments page
  participant T as trader
  participant D as Postgres
  participant M as marketd
  U->>T: search, then PUT .../universe/:instrument_id
  T->>D: universe_instruments
  M->>D: UniverseIDs (each ticker connect), UniverseHistory (each history run)
```

## Code path

1. `cmd/trader`: `registerRoutes()` → `universe.RegisterRoutes`.
2. `universe` handler `list`, `search`, `add`, `setHistoryFrom`, `remove`.
3. `cmd/marketd`: `newTicker()` and `scheduleJobs()` pass `queries.UniverseIDs` to the ticker and `queries.UniverseHistory` to the history sync.
4. UI `pages/instruments`: autocomplete search, table with remove and the start day of the candles.

## Data

Writes `universe_instruments`; reads `instruments`, `broker_instruments`, `candles`.

## Gaps

- The day an instrument's candles go back to can be changed but not cleared. When marketd is
  down the day is saved, and fetched from at the next history run.
- No live re-subscribe: a change waits for the next connect or history run.
- NSE EQ series and indices only; no BSE, no F&O.
- A stock NSE moves out of the EQ series (to BE, say) is listed under a new
  suffixed symbol the sync skips, so it shows "not listed" and can't be
  added again.
- Any logged-in user can change it.
