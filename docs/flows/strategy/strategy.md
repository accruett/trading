# Strategies

**Trigger:** running a [backtest](backtest.md) or an active [run](runs.md). **Runs in:** trader, which also
lists the strategies and checks their params. Engine builds the strategies of
the active runs and calls `In` every second, taking its signals as paper trades.

Package `strategy` defines what a strategy is and what it can say. A strategy
says only when to enter and when to exit an instrument: a `Signal` with an
`Action` (`Enter` or `Exit`), a `Side` (`Long` or `Short`), the protective stop
on an entry, and a reason. Sizing, risk checks and orders happen outside it.
A strategy never places orders, reads the clock itself or touches the
database, so the same code can run in backtests, paper trading and live
trading.

A strategy may be called at any time and is given the current time, so the
newest candle of a series may still be forming; `candle.Forming` tells. A
strategy that acts on closed candles only skips a forming one rather than
always dropping the newest: a closed candle stays the newest until the next
tick, which for the session's last candle is the next day. Such a strategy also
decides itself when to act: `candle.ClosesAt` tells whether a candle of its
timeframe ends at the current minute.

Each call of `In` and `Out` also gets the strategy's own trades (`strategy.Trade`),
oldest first: the open ones, whatever their day, and those closed today. They come
from whoever runs it, so a strategy keeps no record of its own and knows its trades
after a restart. To tell whether it already acted on a candle, it compares the time of
the signal (`SignalAt`): the entry may fill in a later candle.

A strategy is registered by name with a `Definition`: a `Factory` that builds
it from params (JSON), instrument ids and a candle cache, and the `Field`s
describing those params. The UI draws its form from the fields, so a new
strategy needs no UI code. Instruments are never part of the params: whoever
runs a strategy needs them without knowing the strategy.

A built strategy also says how many closed candles it needs per timeframe
before its first signal (`GetBackdatedCandleCount`), so whoever runs it can
fill the cache first. It depends on the params, so it is not in the `Definition`.

## Code path

1. `strategy.Registry`: the strategies by name; `BuildStrategy` builds one and
   refuses params whose names are not exactly its fields, `Names` and
   `Fields` describe them. `catalog.NewRegistry` fills it: the one list of
   strategies, used by trader and engine. A new strategy is registered there.
2. `strategy.Signal`: an entry or exit intent for one instrument; prices in paise.
3. `indicator.SMA`: the simple moving average at every candle with a full
   window behind it, oldest first; `Length+k-1` candles give `k` values.
4. `macross.Definition`: the sample strategy's factory and form fields.
   `macross.NewStrategy` builds it; `Params.Validate`
   rejects a fast length below 1, a slow length not longer than fast, a
   direction other than Long or Short, an unknown source, and a stop outside
   1 to 50 percent.
5. `macross.Strategy.In` and `Out`: the sample strategy's entries and exits.
   `In` returns an `Enter` signal for each instrument whose fast SMA crossed the
   slow one in `Params.Direction` on the newest closed candle, with a stop
   `Params.StopPercent` away from the newest close, a forming candle's too. It leaves out a cross that one of
   its trades, open or closed, already came from (`entered`). `Out` returns an `Exit`
   signal for each open trade whose instrument crossed the other way. Both use `crossed`, which finds a cross only in
   the minute a candle of the run's timeframe closes (`candle.ClosesAt`). It reads
   `max(Fast, Slow)+2` candles from the cache in one call and skips a forming
   newest one.

## Gaps

- The stop of `macross` is measured from the close at the signal, not from the price
  the entry fills at, and is not rounded to the tick size. It takes whole percents only.
- Within the minute the candle closes, `Out` returns the same cross on every call, and
  `In` does until a trade comes from it.
- Called in the first 2 seconds after a close, `macross` may act on a candle that late
  ticks still change, as marketd closes it only then.
- `In` and `Out` give a cross only in that minute. A caller that misses it gets
  no signal until the next cross.
- An instrument without a trade for a whole candle keeps its last closed candle as
  the newest, so an old cross is given again at the next close, by `In` only if no
  trade came from it.
- Only a backtest calls `Out`: engine calls only `In`, so its trades stay open.
