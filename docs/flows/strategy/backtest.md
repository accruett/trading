# Backtests

**Trigger:** the Backtests pages: `GET`, `POST /api/v1/backtests`, `GET`,
`DELETE /api/v1/backtests/:id`, `POST /api/v1/backtests/:id/run`,
`GET /api/v1/strategies`. **Runs in:** trader.

A backtest is a strategy name, its params, instruments from the
[universe](../market/universe.md) and a range of days. A backtest never touches
live trading, so it runs in trader, not in engine. A saved backtest is never changed, so it always shows the settings it
was created with; Duplicate opens the form with them and saves a new row.

There is no strategies table: the [strategy registry](strategy.md), built in
trader, is the list. The form draws its inputs from the fields each strategy
declares. On save, trader builds the strategy once and drops it, so the
strategy's own checks refuse bad params and their message reaches the form.
The param names must be exactly the declared fields.

```mermaid
sequenceDiagram
  participant U as Backtest form
  participant T as trader
  participant D as Postgres
  U->>T: GET /strategies (names and fields), GET /market/universe
  U->>T: POST /backtests
  T->>T: Registry.BuildStrategy checks name and params
  T->>D: UniverseIDs, then insert into backtests
```

## Code path

1. `cmd/trader`: `registerRoutes()` → `newStrategyRegistry()`, `backtest.RegisterRoutes`.
2. `backtest` handler `listStrategies`, `list`, `create`, `get`, `remove`, `run`;
   `parseCreate` holds the checks that need no database. `run` loads the row,
   calls `execute` and answers when it has finished; a second run of the same
   backtest meanwhile gets 409. Leaving the page cancels the run.
3. `execute` builds the strategy with an empty candle cache; `warmUpCache` then
   loads the candles the strategy asks for, per timeframe and instrument
   (`ListCandlesBefore`), only from before 00:00 IST on the first day.
4. UI `pages/backtests`: the list; `backtest-form` creates and duplicates,
   `backtest-detail` shows one; `params.ts` turns saved params into labels.

## Data

Reads and writes `backtests`; reads `universe_instruments` and `candles`.

## Gaps

- `execute` only loads the candles before the first day into the cache; it does
  not run the strategy yet. The Run button answers "not built yet" and there
  are no results.
- Jumping through browser history from one backtest straight to another keeps
  showing the first; the page reads its id once.
- Stopping trader does not cancel a running backtest: shutdown waits for it up
  to the HTTP server's limit.
- An instrument removed from the universe later shows as its id.
- Any logged-in user sees and deletes every backtest.
