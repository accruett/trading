# Logs: publish, store and read

**Trigger:** every slog record at or above `LOG_LEVEL`; the logs page.
**Runs in:** every binary (publish); trader (store and API).

Every binary logs to stdout and, as JSON, to the `LOGS` stream. trader stores
the stream in the `logs` table, kept 7 days, and the logs page searches it.

Publishing never blocks logging. The logger exists before NATS is connected,
so `logs.Publisher` starts as a bounded queue; records wait there until
`Attach(nc)` starts a goroutine that publishes them (core NATS, no ack). A
full queue or reconnect buffer drops the record, which is still on stdout.
Publishing off the logging goroutine is also what lets natsd publish its own
records over an in-process connection to itself.

Storing never stops trader from starting: `logs.Start` runs in the background
and retries while natsd or the stream is missing. It reads with a durable
consumer in batches, inserts each batch with one COPY and then acks; a failed
insert is not acked, so the batch is redelivered. While trader is down the
stream keeps the records and the consumer resumes where it stopped.

```mermaid
sequenceDiagram
  participant C as any binary
  participant J as JetStream LOGS
  participant S as trader logs.Start
  participant D as Postgres logs
  participant B as Browser
  C->>C: slog → stdout + Publisher queue
  C->>J: system.v1.log.<service>
  J-->>S: durable consumer, batch
  S->>D: COPY, then ack
  B->>D: GET /api/v1/system/logs (via trader)
```

## Code path

1. `cmd/<binary>`: `logs.NewPublisher`, then `logger.New` (stdout + JSON on the publisher).
2. `cmd/<binary>`: `serve()` calls `Publisher.Attach(nc)` after connecting; its stop drains the queue on shutdown.
3. `cmd/marketd`: `serve()` → `logs.CreateOrUpdateStream`.
4. `cmd/trader`: `serve()` → `logs.Start` → `run` → `storeBatch` (`InsertLogs`, `:copyfrom`).
5. `cmd/trader`: `registerRoutes()` → `logs` handler `list` (`ListLogs`, filters: service, level, text, before).
6. UI `pages/logs`: filters, polled; times in IST.

## Data

NATS `system.v1.log.<service>` in stream `LOGS`, consumer `trader-log-store`.
Table `logs` (hypertable, retention drops chunks after 7 days).

## Gaps

- The page shows the newest 500 matches; there is no paging.
- A text search scans back through all 7 days and can be slow.
- Dropped records are not counted.
- One record Postgres refuses (a NUL character) fails its whole batch until
  the redelivery limit drops it.
- Records logged before marketd creates `LOGS` (natsd's start-up) are lost.
