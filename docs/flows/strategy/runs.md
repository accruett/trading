# Strategy runs

**Trigger:** the Strategy runs pages: `GET`, `POST /api/v1/strategy-runs`,
`GET /api/v1/strategy-runs/:id`, `POST /api/v1/strategy-runs/:id/stop`.
**Runs in:** trader, which saves the runs, and engine, which loads the active ones
when it starts but does not trade them yet.

A strategy run is a strategy name, its params, instruments from the
[universe](../market/universe.md) (stocks only), an amount per trade, a slippage
and a mode: `paper` (simulated fills) or `live` (real orders). Only `paper` is
accepted until order management is built.

A run is active from the moment it is created until it is stopped, and its
settings never change: its trades must always belong to them, and unlike a
[backtest](backtest.md) it cannot be repeated. To change a setting, stop the run
and Duplicate it. Stopping is final.

## Code path

1. `cmd/trader`: `registerRoutes()` → `runs.RegisterRoutes`, with the same
   [strategy registry](strategy.md) as backtests.
2. `runs` handler `list`, `create`, `get`, `stop`. `parseRequest` holds the checks
   of `create` that need no database; it builds the strategy once and drops it, so
   the strategy's own checks refuse bad params.
3. `cmd/engine`: `serve()` → `runs.LoadActive` builds the strategy of every active
   run on engine's candle cache and logs each run. If one cannot be built (its
   strategy is not in this build, or its params no longer fit), engine refuses to
   start and names the run; stop that run in the UI and start engine again.
   `runs.CandlesNeeded` then says how many stored candles all of them need together,
   which fill the [cache](../market/candles.md#engine-cache) before live candles do.
4. UI `pages/strategy-runs`: the list, with Stop and Duplicate;
   `strategy-run-form` creates a run. Both take the strategies and their fields
   from `GET /api/v1/strategies`.

## Data

Reads and writes `strategy_runs`; an active run is a row without `stopped_at`.
Reads `instruments` and `universe_instruments`.

## Gaps

- Engine loads the active runs but never calls their strategies, so they make no trades.
- Engine reads the runs only when it starts: one created or stopped later is noticed at
  the next restart.
- The form leaves out stocks the broker no longer lists, as they get no live prices, but
  the API accepts them, and a stock can be delisted while a run is active.
- A run cannot be deleted.
- Two active runs may have the same settings.
- An instrument removed from the universe later shows as its id.
- Any logged-in user sees and stops every run.
