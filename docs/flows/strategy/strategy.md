# Strategies

**Trigger:** running a [backtest](backtest.md). **Runs in:** trader, which also
lists the strategies and checks their params; not in engine yet.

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
tick, which for the session's last candle is the next day.

A strategy is registered by name with a `Definition`: a `Factory` that builds
it from params (JSON), instrument ids and a candle cache, and the `Field`s
describing those params. The UI draws its form from the fields, so a new
strategy needs no UI code. Instruments are never part of the params: whoever
runs a strategy needs them without knowing the strategy.

A built strategy also says how many closed candles it needs per timeframe
before its first signal (`GetBackdatedCandleCount`), so whoever runs it can
fill the cache first. It depends on the params, so it is not in the `Definition`.

## Code path

1. `strategy.Registry`: the strategies by name; `BuildStrategy` builds one, `Names` and
   `Fields` describe them.
2. `strategy.Signal`: an entry or exit intent for one instrument; prices in paise.
3. `indicator.SMA`: the simple moving average at every candle with a full
   window behind it, oldest first; `Length+k-1` candles give `k` values.
4. `macross.Definition`: the sample strategy's factory and form fields.
   `macross.NewStrategy` builds it; `Params.Validate`
   rejects a fast length below 1, a slow length not longer than fast, a
   direction other than Long or Short, and an unknown source.
5. `macross.Strategy.In`: the sample strategy's entries. It reads
   `max(Fast, Slow)+2` candles per instrument from the candle cache it was
   built with in one call, skips a forming newest candle, and returns the instruments
   whose fast SMA crossed the slow one on the newest closed candle in
   `Params.Direction`.

## Gaps

- `macross.Strategy.Out` (exits) is empty, and `In` returns instrument ids, not
  `Signal`s.
- `In` returns the same cross on every call until the next candle closes.
- Only a backtest runs a strategy, and it drops the entries: there is no runner
  or engine wiring yet.
