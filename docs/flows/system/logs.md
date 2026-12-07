# Logs: publish, store and read

**Trigger:** every slog record at or above `LOG_LEVEL`; `GET
/api/v1/system/logs` from the logs page. **Runs in:** natsd, marketd, engine and
trader (publish); trader (store, API).

## How it works

```mermaid
sequenceDiagram
  participant C as code (log.Info ...)
  participant H as slog MultiHandler
  participant O as stdout / journald
  participant Q as logs.Publisher queue
  participant G as publisher goroutine
  participant J as JetStream LOGS
  C->>H: record
  H->>O: LOG_FORMAT (text or JSON)
  H->>Q: JSON line (dropped if the queue is full)
  Note over Q,G: from Attach(nc) on
  G->>J: core publish system.v1.log.#lt;service#gt;
  participant S as logs.Start (trader)
  participant D as Postgres logs
  J-->>S: durable consumer trader-log-store, fetch up to 500
  S->>S: decode (bad record: Term)
  S->>D: InsertLogs (one COPY per batch)
  S->>S: Ack each (insert failed: no ack, redelivered after 30 s)
```

Each binary creates its `logs.Publisher` and passes it to `logger.New`, which
builds two handlers behind one `slog.MultiHandler`: stdout in `LOG_FORMAT`,
and a JSON handler writing into the publisher. The NATS side
is always JSON, whatever `LOG_FORMAT` is, because that is what will be stored.
Both use the same level and IST timestamps, and both carry `service` and
`version`.

The logger exists before NATS is connected, so the publisher starts as a queue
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

marketd creates the `LOGS` stream at start, with the other streams (settings
in [`reference.md`](../../architecture/reference.md)). Until marketd has created it, published records have no stream and are lost;
natsd's start-up records are the usual case.

trader's `logs.Start` runs in the background, so a missing natsd or `LOGS`
stream never stops trader from starting: it logs a warning and retries every
10 s. It creates (or updates) the durable consumer `trader-log-store`
(explicit ack, 30 s ack wait, up to 20 deliveries) and fetches up to 500
records at a time; a fetch returns when it has 500 or after 2 s, so a record
reaches the table within about 2 s. Each record's `time`, `service`, `level`
and `msg` get their own columns; every other key (`version`, `component`,
`err`, ...) goes to `attrs` (jsonb). A record that is not one is logged and
terminated. The batch is inserted with one COPY and then every record is
acked. A failed insert is logged and not acked, so its records come back
after 30 s; after 20 deliveries they are dropped. While trader is down the
stream keeps 24 h of records, and the consumer resumes where it stopped.

`logs` is a hypertable on `logged_at` with 1-day chunks; TimescaleDB's
retention job drops chunks older than 7 days.

The logs page (`/observability/logs`) asks `GET /api/v1/system/logs` for the
500 newest records matching its filters and asks again 5 s after each answer
(a slow search is never cancelled by the next refresh), or at once when a
filter changes. A failed refresh shows its error above the last records that
loaded. The Service filter lists natsd, marketd, trader, engine and any other service
in the rows. Filters, all optional: `service` (exact), `level` (the
minimum: `info` shows INFO, WARN and ERROR; the page starts at `info`, the
API at `debug`, which is every record; empty is `debug`), `q` (text in
`msg` or in `attrs` written as `key=value key=value`, as the page shows them,
ignoring case), `before` (RFC 3339, exclusive; the page's Up to field is IST
and includes the whole second typed, so setting it to the oldest time shown
repeats a few records rather than skipping any) and
`limit` (1 to 1000, default 200). A bad filter is a 400 with `{"error": ...}`.
Records come newest first; the page shows times in IST and attrs as
`key=value`, leaving out `version`.

## Code path

**natsd, marketd, engine and trader**

| #   | Function            | File                                                                                                                                                                  | What                                                                                                              |
| --- | ------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------- |
| 1   | `run()`             | [`natsd/main.go`](../../../cmd/natsd/main.go), [`marketd/main.go`](../../../cmd/marketd/main.go), [`engine/main.go`](../../../cmd/engine/main.go), [`trader/main.go`](../../../cmd/trader/main.go)                     | `logs.NewPublisher("<service>")`, then `logger.New(cfg.Log, "<service>", version, publisher)`.                    |
| 2   | `New`               | [`logger/logger.go`](../../../internal/logger/logger.go)                                                                                                              | stdout handler + JSON handler on the publisher, in one `slog.MultiHandler`.                                       |
| 3   | `Publisher.Write`   | [`logs/publish.go`](../../../internal/system/logs/publish.go)                                                                                                         | Copies the record (no trailing newline) into the queue, or drops it.                                              |
| 4   | `run()` / `serve()` | [`natsd/main.go`](../../../cmd/natsd/main.go) (in-process client), [`marketd/main.go`](../../../cmd/marketd/main.go), [`engine/main.go`](../../../cmd/engine/main.go), [`trader/main.go`](../../../cmd/trader/main.go) | `logPublisher.Attach(nc)` right after connecting; `defer stopLogs()`. trader's `migrate` and `user` never attach. |
| 5   | `Publisher.Attach`  | [`logs/publish.go`](../../../internal/system/logs/publish.go)                                                                                                         | Goroutine: `nc.Publish(system.v1.log.<service>, record)`; stop drains the queue.                                  |

**marketd**

| #   | Function               | File                                                          | What                         |
| --- | ---------------------- | ------------------------------------------------------------- | ---------------------------- |
| 6   | `serve()` step 2       | [`marketd/main.go`](../../../cmd/marketd/main.go)             | `logs.CreateOrUpdateStream`. |
| 7   | `CreateOrUpdateStream` | [`logs/publish.go`](../../../internal/system/logs/publish.go) | The `LOGS` stream config.    |

**trader (store)**

| #   | Function     | File                                                          | What                                                                       |
| --- | ------------ | ------------------------------------------------------------- | -------------------------------------------------------------------------- |
| 8   | `serve()`    | [`trader/main.go`](../../../cmd/trader/main.go)               | `logs.Start(ctx, js, queries, log)` after NATS; `defer stopLogStore()`.    |
| 9   | `Start`      | [`logs/consume.go`](../../../internal/system/logs/consume.go) | Background loop: `run`, and on error a warning and a 10 s wait.            |
| 10  | `run`        | [`logs/consume.go`](../../../internal/system/logs/consume.go) | Creates the consumer, then fetches batches until a fetch fails.            |
| 11  | `storeBatch` | [`logs/consume.go`](../../../internal/system/logs/consume.go) | `decode` each record, `InsertLogs` (`queries/logs.sql`, `:copyfrom`), ack. |

**trader (read) and UI**

| #   | Function           | File                                                                            | What                                                                                           |
| --- | ------------------ | ------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------- |
| 12  | `registerRoutes()` | [`trader/routes.go`](../../../cmd/trader/routes.go)                             | `logs.RegisterRoutes(authed, queries)`.                                                        |
| 13  | `list`             | [`logs/handler.go`](../../../internal/system/logs/handler.go)                   | `parseFilters`, then `ListLogs` (`queries/logs.sql`); maps rows to `logResponse`.              |
| 14  | `Logs`             | [`pages/logs/logs.ts`](../../../web/src/app/pages/logs/logs.ts)                 | Filter signals → `pollWith` (`ui/poll.ts`) every 5 s; rows formatted for display.              |
| 15  | `LogsService.list` | [`pages/logs/logs.service.ts`](../../../web/src/app/pages/logs/logs.service.ts) | Builds the query string, leaving out empty filters; a `background()` call, so no progress bar. |

## Data

- Publishes `system.v1.log.<service>` (core NATS), stored in JetStream stream
  `LOGS`, consumer `trader-log-store`.
- Table `logs`, inserted in batches; read newest first by `ListLogs`.

## Config

- `LOG_LEVEL`, `LOG_FORMAT` (stdout only; NATS is always JSON), `NATS_URL`.

## Gaps

- The page shows at most 500 records; there is no paging. Set Up to to look
  further back; more than 500 records in one second can't all be reached.
- A search or level filter scans backwards from the newest record until it
  has enough rows; a rare match over 7 days of records can be slow (no index
  beyond time).
- Dropped records are not counted anywhere.
- One record Postgres refuses (a NUL character in `msg` or `attrs`) fails its
  whole batch, which is dropped after 20 deliveries.
- A record key that repeats `version` (goose's migration logs do) keeps only
  the last value in `attrs`.
