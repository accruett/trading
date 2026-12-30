# Backtests

**Trigger:** the Backtests pages: `GET`, `POST /api/v1/backtests`, `GET`, `PUT`,
`DELETE /api/v1/backtests/:id`, `POST /api/v1/backtests/:id/run`, `GET /api/v1/backtests/:id/trades`,
`GET /api/v1/strategies`. **Runs in:** trader.

A backtest is a strategy name, its params, instruments from the
[universe](../market/universe.md) (stocks only: an index cannot be bought), a range of days, an amount per trade and a slippage. A backtest never touches
live trading, so it runs in trader, not in engine. Edit saves new settings over the old ones and deletes
the trades of the last run, so the trades shown always belong to the settings shown; Duplicate opens the form with them
and saves a new row, which keeps the old results.

There is no strategies table: the [strategy registry](strategy.md), shared with
engine, is the list. The form draws its inputs from the fields each strategy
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
  T->>D: TradableUniverseIDs, then insert into backtests
```

## Code path

1. `cmd/trader`: `registerRoutes()` → `catalog.NewRegistry()`, `backtest.RegisterRoutes`.
2. `backtest` handler `listStrategies`, `list`, `create`, `update`, `get`, `remove`, `run`,
   `listTrades`, which adds each closed trade's charges (`chargesPaise`: brokerage,
   taxes and fees, as intraday when it closed the day it opened, else as delivery) and its P&L after them,
   and the run's stats (`newStats`): total P&L and charges, win rate, average win and loss, and maximum drawdown, the
   biggest fall of the running P&L from its highest point;
   `readSettings` checks what `create` and `update` save; `parseSettings` holds the checks that need no database. `run` loads the row,
   calls `execute` and answers when it has finished; a second run of the same
   backtest meanwhile gets 409, and so does an update. Leaving the page cancels the run.
   When the user can act on the reason a run stopped (`errCannotRun`), the
   answer is 422 with that reason; any other failure is only logged.
3. `execute` builds the strategy with an empty candle cache, checking its params
   as on save: a strategy may have gained one since. `candle.Cache.WarmUp` then
   loads the candles the strategy asks for, per timeframe and instrument
   (`ListCandlesBefore`), only from before 00:00 IST on the first day.
4. For each trading day in `market/calendar`,
   `execute` loads the 1m candles of every instrument (`ListCandlesBetween`).
   Each minute it adds that minute's candles to the timeframes the strategy
   asked for (`candle.Cache.AddMinute`), then calls `Out` and `In` with the minute's end
   as the time and the [trades](strategy.md) that are open or closed that day, so a bigger candle forms as it does live and nothing later is
   visible. A trading day on which an instrument has no 1m candle or which the
   [history sync](../market/candles.md) has not reached for it (`checkDay`), a 1m candle without an open
   price, or a year without a holiday list, stops the run with an error.
5. A signal fills at the open of the instrument's next 1m candle, a price the
   strategy had not seen: an entry opens a `trade` there, for as many whole shares as the
   amount per trade buys, an exit closes it. An entry is skipped when the amount does
   not buy one share. Every fill, a stop's too, is worse than that market price by the
   slippage: a buy pays more, a sell gets less. A signal
   for an instrument that is not trading waits for that candle; an exit waits over days if
   need be, an entry only within its day.
   No trade opens in the last 15 minutes of a session (`strategy.SquareOffBefore`): entry signals
   given then are dropped, and so are those still waiting. Shorts still open then are bought back at their last price, as NSE
   and BSE allow a cash short only within the day.
   An instrument has at most one open trade, and a long stays open overnight: an entry
   while one is open and not exiting, and an exit for the other side, are ignored.
   A trade also closes in the first 1m candle whose low (long) or high (short)
   reaches the stop its entry carried, the candle it entered on included: at the stop,
   or at the candle's open if the price had already jumped past it. The strategy
   sees the trade as closed from its next call on. After the last day, `saveTrades` replaces
   the backtest's saved trades in one transaction, those still open without an exit, so a run that fails or is
   cancelled leaves the previous ones.
6. After the day's last minute, `setOfficialDay` replaces the built 1d candle
   with the stored one: later days see the official close, that day saw the
   last trade.
7. UI `pages/backtests`: the list; `backtest-form` creates, edits and duplicates,
   then opens `backtest-detail`, which starts the run at once after Save & run (`RUN_ON_OPEN`);
   `backtest-detail` shows one with its trades, both loaded again after a run;
   `params.ts` turns saved params into labels.

## Data

Reads and writes `backtests` and `backtest_trades`; deleting a backtest also
deletes its trades. Reads `instruments`, `universe_instruments`, `candles` and `candle_syncs`.

## Gaps

- Charges are the broker's current rates, fixed in code, whatever the day of the trade.
  A stock sold after a night and bought again the same day still pays delivery charges in
  full, though part may count as intraday.
- Slippage is the same for every instrument and
  trade size.
- Every trade gets the full amount, however many are open: nothing limits the money
  a run uses at once.
- An entry skipped because the amount does not buy one share leaves no trace.
- The stats count closed trades only: those still open are left out, and a trade that
  dips and recovers does not show in the drawdown.
- The page loads every trade at once, without paging.
- Stored candles from before a stock split or bonus issue may keep their old
  prices, so a trade held across one shows a false profit or loss.
- An entry that fills past its own stop, after an overnight gap for example, closes
  at once and loses only the slippage.
- An entry without a stop runs unprotected, without a warning.
- A waiting entry is not cancelled when the strategy's reason for it is gone, as
  it is not among the trades the strategy is given. It matters for instruments that trade rarely, and only within the day.
- An exit signal at the end of the last day has no candle to fill at, so its trade
  shows as open.
- `macross` never enters on 1d candles: it acts only when a candle closes, and a day
  closes after the last entry is allowed. On 1h it misses the crosses of the last two
  candles.
- The first history sync goes back 60 days for 1m, so a run cannot start earlier unless the
  instrument's `history_from` in the [universe](../market/universe.md) is.
- A day whose only sync ran before the close counts as synced, so minutes marketd
  missed after it go unnoticed.
- An instrument with no trades for a whole day, a suspended stock for example, stops the run.
- Deleting a backtest while it runs is allowed; the run then usually fails when it
  saves its trades.
- Stopping trader does not cancel a running backtest: shutdown waits for it up
  to the HTTP server's limit.
- An instrument removed from the universe later shows as its id.
- Any logged-in user sees and deletes every backtest.
