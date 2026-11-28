# Candle stream in marketd

**Trigger:** marketd start (stream, consumer); every message on
`market.v1.tick.>` (builder). **Runs in:** marketd.

## How it works

```mermaid
sequenceDiagram
  participant N as NATS (core)
  participant S as ticker.Subscribe (marketd)
  participant B as candle.Builder (no cache)
  participant P as candle.Publish
  participant J as JetStream CANDLES
  participant C as candle.Consume
  participant D as Postgres candles
  N-->>S: market.v1.tick.#lt;id#gt; (JSON Tick)
  S->>B: BuildFromTick(tick)
  B->>B: same as trader's builder, nothing kept
  Note over B,P: not linked yet: nothing calls Publish
  P->>J: market.v1.candle.#lt;tf#gt;.#lt;id#gt; (JSON Message, msg id tf-id-start)
  J-->>C: durable consumer marketd-candle-store
  C->>C: decode (bad JSON: Term)
  C->>D: UpsertCandle (tf, instrument_id, start_at)
  C->>C: Ack (save failed: Nak, redelivered)
```

marketd runs the same `candle.Builder` as trader (see
[live candles](live-candles.md)) with a nil cache, so the candles it builds
are not kept anywhere yet.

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
| 1   | `serve()` step 2       | [`marketd/main.go`](../../../cmd/marketd/main.go)                 | Builder with no cache, today's session, tick subscription; stream; consumer (stopped on shutdown). |
| 2   | `BuildFromTick`        | [`candle/builder.go`](../../../internal/market/candle/builder.go) | Same as trader; skips the cache when it is nil.                                                    |
| 3   | `CreateOrUpdateStream` | [`candle/stream.go`](../../../internal/market/candle/stream.go)   | The `CANDLES` stream config; `subject(tf, id)`.                                                 |
| 4   | `Publish`              | [`candle/publish.go`](../../../internal/market/candle/publish.go) | Marshals `Message` (`tf` + candle), publishes with the dedup message id. No callers yet.           |
| 5   | `Consume`              | [`candle/consume.go`](../../../internal/market/candle/consume.go) | Creates the durable consumer, decodes, saves, acks.                                                |
| 6   | `save`                 | [`candle/store.go`](../../../internal/market/candle/store.go)     | `UpsertCandle` (`queries/candles.sql`): inserts the bar or overwrites it.                          |

## Data

- Subscribes `market.v1.tick.>`.
- JetStream stream `CANDLES` (`market.v1.candle.<tf>.<id>`), consumer
  `marketd-candle-store`.
- Table `candles` (hypertable on `start_at`), upserted per message.

## Config

- `NATS_URL`. JetStream files live with natsd (`NATS_STORE_DIR`).

## Gaps

- The builder is not linked to `Publish`: the stream stays empty.
- The session is set only at start, as in trader.
