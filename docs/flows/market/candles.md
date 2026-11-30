# Live candles and the candle stream

**Trigger:** every tick the marketd ticker receives, in process (builder);
marketd start (stream, consumer). **Runs in:** marketd.

## How it works

```mermaid
sequenceDiagram
  participant R as ticker.streamSession (marketd)
  participant B as candle.Builder
  participant N as NATS (core)
  participant P as candle.Publish
  participant J as JetStream CANDLES
  participant C as candle.Consume
  participant D as Postgres candles
  R->>B: onTick = BuildFromTick(tick), id already mapped
  B->>B: drop if outside the session
  B->>B: update the forming candle for 1m, 5m, 15m, 1h, 1d
  R->>N: then publish market.v1.tick.#lt;id#gt;
  Note over B,P: not linked yet: nothing calls Publish
  P->>J: market.v1.candle.#lt;tf#gt;.#lt;id#gt; (JSON Message, msg id tf-id-start)
  J-->>C: durable consumer marketd-candle-store
  C->>C: decode (bad JSON: Term)
  C->>D: UpsertCandle (tf, instrument_id, start_at)
  C->>C: Ack (save failed: Nak, redelivered)
```

### Building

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

The session comes from `calendar.SessionOn` once, at marketd start. With no
session (weekend, holiday) every tick is dropped. marketd passes no
`candle.Cache` to the builder (nil); strategies will run in engine against
engine's own candle cache (planned, see
[`overview.md`](../../architecture/overview.md#planned-engine-candle-cache)).

### Stream and store

None of the forming candles reach the stream yet. At start, marketd creates
(or updates) the `CANDLES` stream (settings in
[`reference.md`](../../architecture/reference.md)). `Publish` sets the message
id to `<tf>-<id>-<start unix>`; the stream drops a second message with the same
id inside its duplicate window, so a retried publish of a candle is stored
once. A forming candle published again within the window with the same id is
dropped too.

The durable consumer `marketd-candle-store` decodes each message, upserts it
into `candles` and acks it. The row key is instrument id (`instruments.id`),
timeframe and bar start, so a redelivered or re-published candle overwrites its
row instead of adding one. A message that is not valid JSON is logged and
terminated (not redelivered). A failed save is logged and nak'd, so JetStream
redelivers it, up to the consumer's max deliveries.

## Code path

**marketd**

| #   | Function               | File                                                              | What                                                                                                      |
| --- | ---------------------- | ----------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------- |
| 1   | `serve()` step 2–3     | [`marketd/main.go`](../../../cmd/marketd/main.go)                 | Creates the Builder (no cache), sets today's session, passes `BuildFromTick` to `newTicker` as `onTick`; creates the stream and starts the consumer (stopped on shutdown). |
| 2   | `streamSession`        | [`ticker/ticker.go`](../../../internal/market/ticker/ticker.go)   | Maps the broker token to the instrument id, calls `onTick`, then publishes.                               |
| 3   | `BuildFromTick`        | [`candle/builder.go`](../../../internal/market/candle/builder.go) | Session check, volume delta, bucket per timeframe, updates OHLC.                                          |
| 4   | `Set`, `Last`          | [`candle/candle.go`](../../../internal/market/candle/candle.go)   | `candle.Cache`: not used by marketd (the builder gets nil).                                               |
| 5   | `CreateOrUpdateStream` | [`candle/stream.go`](../../../internal/market/candle/stream.go)   | The `CANDLES` stream config; `subject(tf, id)`.                                                           |
| 6   | `Publish`              | [`candle/publish.go`](../../../internal/market/candle/publish.go) | Marshals `Message` (`tf` + candle), publishes with the dedup message id. No callers yet.                  |
| 7   | `Consume`              | [`candle/consume.go`](../../../internal/market/candle/consume.go) | Creates the durable consumer, decodes, saves, acks.                                                       |
| 8   | `save`                 | [`candle/store.go`](../../../internal/market/candle/store.go)     | `UpsertCandle` (`queries/candles.sql`): inserts the bar or overwrites it.                                 |

## Data

- Builder: no NATS subscription, no tables; fed in process by the ticker,
  memory only.
- Stream `CANDLES`, consumer `marketd-candle-store`; table `candles` (see
  [`reference.md`](../../architecture/reference.md)).

## Config

- `NATS_URL`; ticks only arrive when the ticker runs (`MARKETD_TICKER_USER_ID`).

## Gaps

- The builder is not linked to `Publish`: the stream stays empty and nothing
  reads the candles yet.
- The session is set only at start: a marketd running past midnight drops the
  next day's ticks until it restarts.
- Forming candles are not persisted: empty after a marketd restart.
- The 1d candle is built from ticks, not the official daily close.
