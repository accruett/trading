# Strategy runs

**Trigger:** the Strategy runs pages: `GET`, `POST /api/v1/strategy-runs`,
`GET /api/v1/strategy-runs/:id`, `POST /api/v1/strategy-runs/:id/stop`.
**Runs in:** trader, which saves the runs, and engine, which keeps a goroutine going
for each active one and logs its strategy's entry signals, but does not trade them yet.

A strategy run is a strategy name, its params, instruments from the
[universe](../market/universe.md) (stocks only), an amount per trade, a slippage
and a mode: `paper` (simulated fills) or `live` (real orders). Only `paper` is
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
and starts them: new runs, and runs whose goroutine panicked. A panic is logged
and ends only its own run.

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
4. `serve()` → `runs.Manager.Start` for each loaded run; `scheduleJobs()` →
   `runs.Schedule` starts the later ones, which it loads with `LoadActive` too.
   `Manager.run` is the loop of one run: `beat` is its heartbeat, `callStrategy` calls
   `In` every second during market hours. The strategy decides whether to act on a call. On shutdown `Manager.Stop` ends every run and waits for it.
5. UI `pages/strategy-runs`: the list, polled for the status, with Stop and Duplicate;
   `strategy-run-form` creates a run. Both take the strategies and their fields
   from `GET /api/v1/strategies`.

## Data

Reads and writes `strategy_runs`; an active run is a row without `stopped_at`.
Reads `instruments` and `universe_instruments`.

## Gaps

- Entry signals are only logged, once for every call that returns them, so runs make no
  trades. Engine does not call `Out` yet.
- A run created while engine is up starts without stored candles in the cache, and the
  morning refresh drops the live ones its strategy gathered, as it reloads only for the runs
  active when engine started. So it may never give a signal until engine is restarted.
- The last call is just before the close, so a strategy that acts when a candle closes does
  not act on the session's last one: `macross` gives no signal on 1d candles.
- A run whose strategy panics on every call shows as running, as each new start writes a
  heartbeat first; only the log shows the panics.
- One active run whose strategy cannot be built keeps the `strategy-runs` job from starting
  any other, until it is stopped.
- A run that hangs shows as not responding, but only an engine restart ends it.
- The form leaves out stocks the broker no longer lists, as they get no live prices, but
  the API accepts them, and a stock can be delisted while a run is active.
- A run cannot be deleted.
- Two active runs may have the same settings.
- An instrument removed from the universe later shows as its id.
- Any logged-in user sees and stops every run.
