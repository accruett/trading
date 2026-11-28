# Candle stream in marketd

**Trigger:** marketd start (stream, consumer); every tick the marketd ticker
receives, in process (builder). **Runs in:** marketd.

## How it works

```mermaid
sequenceDiagram
  participant R as ticker.streamSession (marketd)
  participant B as candle.Builder
  participant P as candle.Publish
  participant J as JetStream CANDLES
  participant C as candle.Consume
  participant D as Postgres candles
  R->>B: onTick = BuildFromTick(tick)
  B->>B: updates the forming candles in memory
  Note over B,P: not linked yet: nothing calls Publish
  P->>J: market.v1.candle.#lt;tf#gt;.#lt;id#gt; (JSON Message, msg id tf-id-start)
  J-->>C: durable consumer marketd-candle-store
  C->>C: decode (bad JSON: Term)
  C->>D: UpsertCandle (tf, instrument_id, start_at)
  C->>C: Ack (save failed: Nak, redelivered)
```

marketd's `candle.Builder` (see [live candles](live-candles.md)) is fed by
the ticker in process and keeps its forming candles in memory; none of them
reach the stream yet.

At start, marketd creates (or updates) the `CANDLES` stream: file storage,
subjects `market.v1.candle.>`, messages kept 24 h. `Publish` sets the message
id to `<tf>-<id>-<start unix>`; the stream drops a second message with the
same id inside its 59 s duplicate window, so a retried publish of a candle is
stored once. A forming candle published again within the window with the same
id is dropped too.

The durable consumer `marketd-candle-store` (explicit ack, 30 s ack wait, up to
10 deliveries) decodes each message, upserts it into `candles` and acks it. The
row key is instrument id (`instruments.id`), timeframe and bar start, so a redelivered or
re-published candle overwrites its row instead of adding one. A message that is
not valid JSON is logged and terminated (not redelivered). A failed save is
logged and nak'd, so JetStream redelivers it, up to 10 deliveries in all.

## Code path

**marketd**

| #   | Function               | File                                                              | What                                                                                               |
| --- | ---------------------- | ----------------------------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| 1   | `serve()` step 2       | [`marketd/main.go`](../../../cmd/marketd/main.go)                 | Builder, today's session (fed by the ticker, step 3); stream; consumer (stopped on shutdown).      |
| 2   | `BuildFromTick`        | [`candle/builder.go`](../../../internal/market/candle/builder.go) | See [live candles](live-candles.md).                                                               |
| 3   | `CreateOrUpdateStream` | [`candle/stream.go`](../../../internal/market/candle/stream.go)   | The `CANDLES` stream config; `subject(tf, id)`.                                                 |
| 4   | `Publish`              | [`candle/publish.go`](../../../internal/market/candle/publish.go) | Marshals `Message` (`tf` + candle), publishes with the dedup message id. No callers yet.           |
| 5   | `Consume`              | [`candle/consume.go`](../../../internal/market/candle/consume.go) | Creates the durable consumer, decodes, saves, acks.                                                |
| 6   | `save`                 | [`candle/store.go`](../../../internal/market/candle/store.go)     | `UpsertCandle` (`queries/candles.sql`): inserts the bar or overwrites it.                          |

## Data

- JetStream stream `CANDLES` (`market.v1.candle.<tf>.<id>`), consumer
  `marketd-candle-store`.
- Table `candles` (hypertable on `start_at`), upserted per message.

## Config

- `NATS_URL`. JetStream files live with natsd (`NATS_STORE_DIR`).

## Gaps

- The builder is not linked to `Publish`: the stream stays empty.
- The session is set only at start (see [live candles](live-candles.md)).
