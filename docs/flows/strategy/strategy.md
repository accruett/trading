# Strategies

**Trigger:** none yet. **Runs in:** nothing yet.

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

## Code path

1. `strategy.Strategy`: the strategy type, no methods yet.
2. `strategy.Signal`: an entry or exit intent for one instrument; prices in paise.
3. `indicator.SMA`: the simple moving average at every candle with a full
   window behind it, oldest first; `Length+k-1` candles give `k` values.
4. `macross.NewStrategy`: builds the sample strategy; `Params.Validate`
   rejects a fast length below 1, a slow length not longer than fast, and a
   direction other than Long or Short.
5. `macross.Strategy.In`: the sample strategy's entries. It reads
   `max(Fast, Slow)+2` candles per instrument from the engine's candle cache
   in one call, skips a forming newest candle, and returns the instruments
   whose fast SMA crossed the slow one on the newest closed candle in
   `Params.Direction`.

## Gaps

- `macross.Strategy.Out` (exits) is empty, and `In` returns instrument ids, not
  `Signal`s.
- `In` returns the same cross on every call until the next candle closes.
- Nothing runs a strategy yet: no runner, backtest or engine wiring.
