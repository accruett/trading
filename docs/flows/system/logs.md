# Log records to NATS

**Trigger:** every slog record at or above `LOG_LEVEL`. **Runs in:** natsd,
marketd and trader.

## How it works

```mermaid
sequenceDiagram
  participant C as code (log.Info ...)
  participant H as slog MultiHandler
  participant O as stdout / journald
  participant Q as NATSSink queue
  participant G as sink goroutine
  participant J as JetStream LOGS
  C->>H: record
  H->>O: LOG_FORMAT (text or JSON)
  H->>Q: JSON line (dropped if the queue is full)
  Note over Q,G: from Attach(nc) on
  G->>J: core publish system.v1.log.#lt;service#gt;
```

`logger.New` builds two handlers behind one `slog.MultiHandler`: stdout in
`LOG_FORMAT`, and a JSON handler writing into the `NATSSink`. The NATS side
is always JSON, whatever `LOG_FORMAT` is, because that is what will be stored.
Both use the same level and IST timestamps, and both carry `service` and
`version`.

The logger exists before NATS is connected, so the sink starts as a queue
(4096 records). Records logged before `Attach` wait there and are published
once the binary connects. `Write` never blocks and never fails: a full queue
drops the record, which is still on stdout.

`Attach(nc)` starts one goroutine that publishes queued records with core
NATS (no ack). While NATS is reconnecting, the client keeps them in its
reconnect buffer; when that is full, `Publish` fails and the record is dropped.
The goroutine never logs its own errors, which would queue another record.
Because publishing happens off the logging goroutine, natsd can publish its
own records over an in-process connection to itself without the server ever
waiting on its own connection.

On shutdown, the stop function from `Attach` publishes what is still queued
and returns; it is deferred after `messaging.Close(nc)`, so it runs first and
the drain flushes those records. Records logged after that (the last cleanup
lines) are on stdout only.

marketd creates the `LOGS` stream at start, with the other streams: subjects
`system.v1.log.>`, file storage, 24 h, capped at 1 GiB (oldest dropped first).
Until marketd has created it, published records have no stream and are lost;
natsd's start-up records are the usual case.

## Code path

**natsd, marketd and trader**

| #   | Function               | File                                                                                                                                                       | What                                                                                                  |
| --- | ---------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| 1   | `run()`                | [`natsd/main.go`](../../../cmd/natsd/main.go), [`marketd/main.go`](../../../cmd/marketd/main.go), [`trader/main.go`](../../../cmd/trader/main.go)          | `logger.New(cfg.Log, "<service>", version)` returns the logger and its sink.                         |
| 2   | `New`                  | [`logger/logger.go`](../../../internal/logger/logger.go)                                                                                                   | stdout handler + JSON handler on the sink, in one `slog.MultiHandler`.                                |
| 3   | `NATSSink.Write`       | [`logger/nats.go`](../../../internal/logger/nats.go)                                                                                                       | Copies the record (no trailing newline) into the queue, or drops it.                                  |
| 4   | `run()` / `serve()`    | [`natsd/main.go`](../../../cmd/natsd/main.go) (in-process client), [`marketd/main.go`](../../../cmd/marketd/main.go), [`trader/main.go`](../../../cmd/trader/main.go) | `logSink.Attach(nc)` right after connecting; `defer stopLogs()`. trader's `migrate` and `user` never attach. |
| 5   | `NATSSink.Attach`      | [`logger/nats.go`](../../../internal/logger/nats.go)                                                                                                       | Goroutine: `nc.Publish(system.v1.log.<service>, record)`; stop drains the queue.                      |

**marketd**

| #   | Function               | File                                                     | What                                       |
| --- | ---------------------- | -------------------------------------------------------- | ------------------------------------------ |
| 6   | `serve()` step 2       | [`marketd/main.go`](../../../cmd/marketd/main.go)        | `logger.CreateOrUpdateStream` after `CANDLES`. |
| 7   | `CreateOrUpdateStream` | [`logger/nats.go`](../../../internal/logger/nats.go)     | The `LOGS` stream config.                  |

## Data

- Publishes `system.v1.log.<service>` (core NATS), stored in JetStream stream
  `LOGS`.

## Config

- `LOG_LEVEL`, `LOG_FORMAT` (stdout only; NATS is always JSON), `NATS_URL`.

## Gaps

- Nothing reads the stream yet: records are kept 24 h and then dropped.
- Dropped records are not counted anywhere.
