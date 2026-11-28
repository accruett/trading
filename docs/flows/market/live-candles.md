# Live candles in marketd

**Trigger:** every tick the marketd ticker receives (in process, not via NATS). **Runs in:** marketd.

## How it works

```mermaid
sequenceDiagram
  participant R as ticker.streamSession (marketd)
  participant B as candle.Builder
  participant N as NATS (core)
  R->>B: onTick = BuildFromTick(tick), id already mapped
  B->>B: drop if outside the session
  B->>B: update the forming candle for 1m, 5m, 15m, 1h, 1d
  R->>N: then publish market.v1.tick.#lt;id#gt;
```

marketd builds 1m, 5m, 15m, 1h and 1d candles from every tick and keeps the
forming ones in memory. The ticker hands each tick to the builder directly,
before publishing it, so candles keep building while NATS is down, and ticks
from any other publisher on `market.v1.tick.>` never reach the builder.

Buckets count from the session open, so 1h candles start at 09:15, 10:15, …
and the last one of the day is 15 minutes long. Ticks before the open or
at/after the close are dropped. Volume is the change in the tick's day-total
volume; the first tick of an instrument in a session adds 0. A late tick
(older than the instrument's current candle) is skipped for that timeframe but
still updates the longer ones it falls in.

The candles are not published or stored yet: see
[candle stream](candle-stream.md). marketd passes no `candle.Cache` to the
builder (nil); strategies will run in engine and keep their own cache, filled
from the stream.

The session comes from `calendar.SessionOn` once, at marketd start. With no
session (weekend, holiday) every tick is dropped.

## Code path

**marketd**

| #   | Function         | File                                                                  | What                                                                         |
| --- | ---------------- | --------------------------------------------------------------------- | ---------------------------------------------------------------------------- |
| 1   | `serve()` step 2–3 | [`marketd/main.go`](../../../cmd/marketd/main.go)                   | Creates the Builder (no cache), sets today's session, passes `BuildFromTick` to `newTicker` as `onTick`. |
| 2   | `streamSession`  | [`ticker/ticker.go`](../../../internal/market/ticker/ticker.go)       | Maps the broker token to the instrument id, calls `onTick`, then publishes.  |
| 3   | `BuildFromTick`  | [`candle/builder.go`](../../../internal/market/candle/builder.go)     | Session check, volume delta, bucket per timeframe, updates OHLC.             |
| 4   | `Set`, `Last`    | [`candle/candle.go`](../../../internal/market/candle/candle.go)       | `candle.Cache`: not used by marketd (the builder gets nil).                  |

## Data

- No NATS subscription, no tables: fed in process by the ticker, memory only.

## Config

- None of its own; ticks only arrive when the ticker runs (`MARKETD_TICKER_USER_ID`).

## Gaps

- The session is set only at start: a marketd running past midnight drops the
  next day's ticks until it restarts.
- Not persisted: empty after a marketd restart.
- The 1d candle is built from ticks, not the official daily close.
- Nothing reads the candles yet.
