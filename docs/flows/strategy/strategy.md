# Strategies

**Trigger:** none yet. **Runs in:** nothing yet.

Package `strategy` defines what a strategy is and what it can say. A strategy
says only when to enter and when to exit an instrument: a `Signal` with an
`Action` (`Enter` or `Exit`), a `Side` (`Long` or `Short`), the protective stop
on an entry, and a reason. Sizing, risk checks and orders happen outside it.
A strategy never places orders, reads the clock or touches the database, so
the same code can run in backtests, paper trading and live trading.

## Code path

1. `strategy.Strategy`: the strategy type, no methods yet.
2. `strategy.Signal`: an entry or exit intent for one instrument; prices in paise.

## Gaps

No strategy is implemented, and nothing runs one yet: no runner, backtest or
engine wiring.
