# Strategy runs

**Trigger:** the Strategy runs pages: `GET`, `POST /api/v1/strategy-runs`,
`GET /api/v1/strategy-runs/:id`, `POST /api/v1/strategy-runs/:id/stop`,
`GET /api/v1/strategy-runs/:id/trades`.
**Runs in:** trader, which saves the runs, and engine, which keeps a goroutine going
for each active one, opens and closes paper trades by its strategy's signals, and
closes those that reach their stop and the shorts still open at 15:15.

A strategy run is a strategy name, its params, instruments from the
[universe](../market/universe.md) (stocks only), an amount per trade, a slippage,
two limits (see [Paper trades](#paper-trades)) and a mode: `paper` (simulated fills) or `live` (real orders). Only `paper` is
accepted until order management is built.

A run is active from the moment it is created until it is stopped, and its
settings never change: its trades must always belong to them, and unlike a
[backtest](backtest.md) it cannot be repeated. To change a setting, stop the run
and Duplicate it. Stopping is final.

## Status

In engine each active run has its own goroutine, day and night. It writes
`last_heartbeat_at` when it starts and every 15 seconds after. That write also
tells it when the user has stopped the run: it then matches no row, and the
goroutine ends. So a stop takes up to 15 seconds to reach engine.

The status is not stored; the API works it out on every read:

| Status | When |
|---|---|
| `stopped` | `stopped_at` is set |
| `starting` | no heartbeat yet: engine has not picked the run up, or is down |
| `running` | the last heartbeat is less than 45 seconds old |
| `not_responding` | it is older: engine is down, or the run hangs |

The `strategy-runs` job looks for active runs without a goroutine every 15 seconds
and starts them: new runs, and runs whose goroutine panicked. Before it starts one it
adds the stored candles its strategy needs to engine's
[cache](../market/candles.md#engine-cache); if they cannot be read, it logs an error, goes
on with the other runs and tries again the next time. A panic is logged and ends only its own run.

A run whose strategy cannot be built (it is not in this build, or the params no longer
fit) is logged as an error and left out, when engine starts and each time the job runs,
until it is stopped. The other runs go on.

## Paper trades

An entry signal opens a trade at once, at the close of the instrument's newest 1m
candle in engine's cache, made worse by the run's slippage, for as many whole
shares as the amount per trade buys. The trade keeps the time of the signal and
its stop. An entry is refused, with the reason in the log:

- in the last 15 minutes of the session, as in a [backtest](backtest.md)
- when the newest 1m candle started 2 minutes ago or more, or there is none
- when the amount does not buy one share
- when the run already opened `max_trades_per_day` trades today, those closed since included
- when the open trades, whatever their day, and the new one together cost more than
  `max_total_amount_paise` at their entry prices; the trade is not made smaller to fit

The last two are logged at debug level only, as a run at its limit can refuse the same
signal every second. The strategy is not told, so its entry can still open later, once a
closed trade has freed enough money.

A run has at most one open trade per instrument. A unique index in Postgres
makes sure of it, also after a restart; a signal for an instrument with an open
trade is ignored without a log line.

An exit signal closes the instrument's open trade on that side, at a price worked out
the same way, in the last 15 minutes too. Without a recent price it is refused, with the
reason in the log, and the trade stays open until the strategy gives the signal again.
Each second the exits go before the entries, so one call can close a trade and open the next.

Before it calls the strategy, engine closes each open trade whose stop is reached, with the
reason `stop loss`: a long when the close of the newest 1m candle is at or below its stop, a
short when it is at or above it. The trade fills at that close plus slippage, which may be
past the stop. The strategy then sees the trade as closed and decides whether to enter again.
Without a recent price the stop is not checked.

After the stops, still before the strategy, engine buys back the open shorts in the last 15
minutes of the session (`strategy.SquareOffBefore`), with the reason `square-off`, at a price
worked out the same way. A short without a recent price is tried again every second. One still
open the next day, as engine was down or the stock did not trade, is bought back at the first
price of that day.

Stopping a run leaves its open trades as they are: no trade of a stopped run opens or
closes, which the queries check, so it holds from the moment of the stop.

The run keeps its open trades and those closed today in memory and passes them to the
strategy on each call. It loads them from Postgres when it starts, so they survive a
restart of engine; if that fails, the run ends and the `strategy-runs` job starts it again.

Each query of a run gets 2 seconds, so a Postgres that hangs cannot block the loop. A trade
write that fails may still have been saved, so the run does nothing more in that call and
loads its trades again at the start of the next one. Until that works it does not trade or
check stops. It also loads them again after each heartbeat, as Postgres may save a write that
timed out only after the first load.

## Code path

1. `cmd/trader`: `registerRoutes()` → `runs.RegisterRoutes`, with the same
   [strategy registry](strategy.md) as backtests.
2. `runs` handler `list`, `create`, `get`, `stop`, `listTrades`, which adds each
   closed trade's charges and P&L (`strategy.PnLPaise`, the same as in a [backtest](backtest.md)) and their
   totals (`newTotals`). `parseRequest` holds the checks
   of `create` that need no database; it builds the strategy once and drops it, so
   the strategy's own checks refuse bad params.
3. `cmd/engine`: `serve()` → `runs.LoadActive` builds the strategy of every active
   run on engine's candle cache and logs each run.
   `runs.CandlesNeeded` then says how many stored candles all of them need together,
   which fill the [cache](../market/candles.md#engine-cache) before live candles do.
4. `serve()` → `runs.Manager.Start` for each loaded run; `scheduleJobs()` →
   `runs.Schedule` starts the later ones, which it loads with `LoadActive` too, and
   registers `candle-cache-refresh`. The two jobs never run at the same time, so a refresh
   cannot drop the candles just loaded for a new run.
   `Manager.run` loads the run's trades (`ListCurrentStrategyRunTrades`) and is its loop:
   `beat` is its heartbeat, `callStrategy` runs `checkStops`
   and `squareOff`, then calls `Out` and `In`, every second during market hours. `exit`,
   `checkStops` and `squareOff` close a trade with `closeTrade` (`CloseStrategyRunTrade`), and `enter` opens one
   (`CreateStrategyRunTrade`) and adds it to the run's. The strategy
   decides whether to act on a call. On shutdown `Manager.Stop` ends every run and waits
   for it.
5. UI `pages/strategy-runs`: the list, polled for the status, with Stop and Duplicate;
   `strategy-run-detail` shows one run's settings, status, totals and trades, newest first, and
   polls them; `strategy-run-form` creates a run. All three take the strategies and their fields
   from `GET /api/v1/strategies`.

## Data

Reads and writes `strategy_runs`; an active run is a row without `stopped_at`.
Writes `strategy_run_trades`; an open trade is a row without `exited_at`.
Reads `instruments`, `universe_instruments` and `candles`.

## Gaps

- A short that engine could not square off stays open overnight and closes at the next day's
  price; a real one would have been closed by the broker the day before.
- Stops look at the price once a second, so a move past the stop and back between two looks is
  missed. The backtest does not miss it, as it uses the candle's high and low, and it fills at
  the stop itself unless the candle opened past it.
- The page of a run shows no P&L for its open trades.
- It loads every trade at once, without paging.
- A backtest has no such limits, so a run that reaches one differs from its backtest.
- An entry refused for another reason than a limit, or a refused exit, is logged again on every
  call that returns its signal, so up to every second.
- The last call is just before the close, so a strategy that acts when a candle closes does
  not act on the session's last one: `macross` never enters on 1d candles.
- A run whose strategy panics on every call shows as running, as each new start writes a
  heartbeat first; only the log shows the panics.
- A run whose strategy cannot be built shows as starting or not responding; only the log
  says why. Its open trades get no stop checks, exits or square-off until it can be built again.
- A run that hangs shows as not responding, but only an engine restart ends it.
- The form leaves out stocks the broker no longer lists, as they get no live prices, but
  the API accepts them, and a stock can be delisted while a run is active.
- A run cannot be deleted.
- Two active runs may have the same settings.
- An instrument removed from the universe later shows as its id.
- Any logged-in user sees and stops every run.
