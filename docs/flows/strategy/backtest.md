# Backtests

**Trigger:** the Backtests pages: `GET`, `POST /api/v1/backtests`, `GET`,
`DELETE /api/v1/backtests/:id`, `POST /api/v1/backtests/:id/run`, `GET /api/v1/backtests/:id/entries`,
`GET /api/v1/strategies`. **Runs in:** trader.

A backtest is a strategy name, its params, instruments from the
[universe](../market/universe.md) and a range of days. A backtest never touches
live trading, so it runs in trader, not in engine. A saved backtest is never changed, so it always shows the settings it
was created with; Duplicate opens the form with them and saves a new row.

There is no strategies table: the [strategy registry](strategy.md), built in
trader, is the list. The form draws its inputs from the fields each strategy
declares. On save, trader builds the strategy once and drops it, so the
strategy's own checks refuse bad params and their message reaches the form.
The param names must be exactly the declared fields, and the last day must be
before today, so a run never replays an unfinished session.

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
2. `backtest` handler `listStrategies`, `list`, `create`, `get`, `remove`, `run`,
   `listEntries`;
   `parseCreate` holds the checks that need no database. `run` loads the row,
   calls `execute` and answers when it has finished; a second run of the same
   backtest meanwhile gets 409. Leaving the page cancels the run.
   When the user can act on the reason a run stopped (`errCannotRun`), the
   answer is 422 with that reason; any other failure is only logged.
3. `execute` builds the strategy with an empty candle cache, checking its params
   as on save: a strategy may have gained one since. `warmUpCache` then
   loads the candles the strategy asks for, per timeframe and instrument
   (`ListCandlesBefore`), only from before 00:00 IST on the first day.
4. For each trading day in `market/calendar`,
   `execute` loads the 1m candles of every instrument (`ListCandlesBetween`).
   Each minute it adds that minute's candles to the timeframes the strategy
   asked for (`candle.Cache.AddMinute`), then calls `In` with the minute's end
   as the time, so a bigger candle forms as it does live and nothing later is
   visible. A trading day without any 1m candle, or a year without a
   holiday list, stops the run with an error.
5. Each entry signal is kept with the time of that call and the instrument's
   newest 1m close of the day as its price; one for an instrument that has not
   traded yet that day is dropped. After the last day, `saveEntries` replaces
   the backtest's saved entries in one transaction, so a run that fails or is
   cancelled leaves the previous ones.
6. After the day's last minute, `setOfficialDay` replaces the built 1d candle
   with the stored one: later days see the official close, that day saw the
   last trade.
7. UI `pages/backtests`: the list; `backtest-form` creates and duplicates,
   `backtest-detail` shows one with its entries, loaded again after a run;
   `params.ts` turns saved params into labels.

## Data

Reads and writes `backtests` and `backtest_entries`; deleting a backtest also
deletes its entries. Reads `instruments`, `universe_instruments` and `candles`.

## Gaps

- A run never asks the strategy for exits, so there is no profit or loss.
- The page loads every entry at once, without paging.
- The sample strategy repeats a signal every minute until its next candle
  closes, and each repeat is saved as an entry.
- An entry at the session's last minute is saved at that price, though it could
  not be traded any more. On 1d candles every cross is first seen then.
- A day on which only some instruments have 1m candles runs without a warning.
  The first history sync goes back 60 days for 1m, so older days have none.
- Deleting a backtest while it runs is allowed; the run then usually fails when it
  saves its entries.
- Jumping through browser history from one backtest straight to another keeps
  showing the first; the page reads its id once.
- Stopping trader does not cancel a running backtest: shutdown waits for it up
  to the HTTP server's limit.
- An instrument removed from the universe later shows as its id.
- Any logged-in user sees and deletes every backtest.
