# Instrument universe

**Trigger:** the Instruments page: `GET`, `PUT`, `DELETE /api/v1/market/universe[/:instrument_id]`,
`GET /api/v1/market/instruments/search`. **Runs in:** trader (edits), marketd (reads).

The universe is the set of instruments the app works with, chosen on
`/market/instruments`. It is app-wide. Only cash and index instruments that the
market-data broker lists today can be added. If the broker stops listing one,
marketd skips it and the page marks it "not listed".

trader and marketd share only the `universe_instruments` table. marketd reads
it when the ticker connects ([live ticks](ticker.md)) and when the history
sync runs ([candles](candles.md)); there is no notification, so a change
applies from the next connect and the next history run. An empty universe
means no ticks and no history.

Direction: strategies will choose only from the universe, and live
subscriptions will follow what running strategies need, within it.

```mermaid
sequenceDiagram
  participant U as Instruments page
  participant T as trader
  participant D as Postgres
  participant M as marketd
  U->>T: search, then PUT .../universe/:instrument_id
  T->>D: universe_instruments
  M->>D: UniverseIDs (each ticker connect, each history run)
```

## Code path

1. `cmd/trader`: `registerRoutes()` → `universe.RegisterRoutes`.
2. `universe` handler `list`, `search`, `add`, `remove`.
3. `cmd/marketd`: `newTicker()` and `scheduleJobs()` pass `queries.UniverseIDs` to the ticker and the history sync.
4. UI `pages/instruments`: autocomplete search, table with remove.

## Data

Writes `universe_instruments`; reads `instruments`, `broker_instruments`.

## Gaps

- No live re-subscribe: a change waits for the next connect or history run.
- Cash and index only; no F&O.
- Any logged-in user can change it.
