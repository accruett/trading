# Live candles in marketd

**Trigger:** every message on `market.v1.tick.>`. **Runs in:** marketd.

## How it works

```mermaid
sequenceDiagram
  participant N as NATS (core)
  participant S as ticker.Subscribe (marketd)
  participant B as candle.Builder
  participant C as candle.Cache
  participant X as Strategy (later)
  N-->>S: market.v1.tick.#lt;id#gt; (JSON Tick)
  S->>B: BuildFromTick(tick)
  B->>B: drop if outside the session
  B->>C: Set(candle, timeframe) for 1m, 5m, 15m, 1h, 1d
  X->>C: Last(timeframe, instrument id, n) (copy, oldest first)
```

marketd builds 1m, 5m, 15m, 1h and 1d candles from every tick and keeps them in
memory. Buckets count from the session open, so 1h candles start at 09:15,
10:15, … and the last one of the day is 15 minutes long. Ticks before the open
or at/after the close are dropped. Volume is the change in the tick's
day-total volume; the first tick of an instrument in a session adds 0. A late tick
(older than the instrument's current candle) is skipped for that timeframe but
still updates the longer ones it falls in. The last candle returned by `Last`
may still be forming.

The cache is not published or stored yet: see
[candle stream](candle-stream.md).

The session comes from `calendar.SessionOn` once, at marketd start. With no
session (weekend, holiday) every tick is dropped.

## Code path

**marketd**

| #   | Function         | File                                                                  | What                                                                         |
| --- | ---------------- | --------------------------------------------------------------------- | ---------------------------------------------------------------------------- |
| 1   | `serve()` step 2 | [`marketd/main.go`](../../../cmd/marketd/main.go)                     | Creates the Cache and Builder, sets today's session, subscribes the Builder. |
| 2   | `Subscribe`      | [`ticker/subscribe.go`](../../../internal/market/ticker/subscribe.go) | Decodes JSON, logs and drops invalid messages, calls `onTick`.               |
| 3   | `BuildFromTick`  | [`candle/builder.go`](../../../internal/market/candle/builder.go)     | Session check, volume delta, bucket per timeframe, updates OHLC.             |
| 4   | `Set`, `Last`    | [`candle/candle.go`](../../../internal/market/candle/candle.go)       | Stores candles per timeframe and instrument id; `Last` returns a copy.               |

## Data

- Subscribes `market.v1.tick.>`. No tables: memory only.

## Config

- `NATS_URL` (NATS hosted by natsd).

## Gaps

- The session is set only at start: a marketd running past midnight drops the
  next day's ticks until it restarts.
- Not persisted: empty after a marketd restart.
- The 1d candle is built from ticks, not the official daily close.
- Nothing reads the cache yet.
