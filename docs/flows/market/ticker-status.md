# Ticker status

**Trigger:** marketd job every 15 s (`ticker-status`); `GET /api/v1/market/ticker` from the overview page. **Runs in:** marketd (write), trader (read).

## How it works

```mermaid
sequenceDiagram
  participant R as ticker.Run
  participant S as ticker.Status (memory)
  participant J as status job (marketd)
  participant D as Postgres
  participant T as trader
  participant B as Browser
  R->>S: idle(next) / streaming() / retrying(err)
  R->>S: tick(now), per tick (no I/O)
  loop on start, then every 15 s
    J->>S: Snapshot()
    S-->>J: StatusSnapshot
    J->>D: UpsertTickerStatus (row per marketd host)
  end
  B->>T: GET /api/v1/market/ticker
  T->>D: GetTickerStatus (latest row)
  D-->>T: ticker_status row
  alt no row yet
    T-->>B: 404 {"error": ...}
  else
    T-->>B: {"ticker": {state, last_tick_at, alive, ...}}
  end
```

`ticker.Status` records what the ticker is doing: `disabled` (no
`MARKETD_TICKER_USER_ID`), `idle` until `next_connect_at`, `streaming`, or `retrying` after a
stream error (`last_error`, e.g. an expired Kite session, kept after recovery).
Each tick only updates `last_tick_at` (receive time) and `session_ticks` under a
mutex; nothing on the tick path touches Postgres. The marketd job
`ticker.ScheduleStatus` saves a snapshot on start and every 15 s; trader serves
the latest row at `GET /api/v1/market/ticker` (404 before marketd has run), with
`alive` false once the row is older than 45 s. The overview shows it, so a
missing Kite login is visible before the session opens. `streaming` with an old
`last_tick_at` means Kite is reconnecting inside the stream.

## Code path

**marketd (writes)**

| #   | Function         | File                                                                  | What                                                                                                                                      |
| --- | ---------------- | --------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | `newTicker()`    | [`marketd/ticker.go`](../../../cmd/marketd/ticker.go)                 | Always returns a `ticker.NewStatus(tokens)`, even when the ticker is off.                                                                 |
| 2   | `scheduleJobs()` | [`marketd/jobs.go`](../../../cmd/marketd/jobs.go)                     | Calls `ticker.ScheduleStatus(ctx, sched, queries, tickerStatus)`.                                                                         |
| 3   | `Status`         | [`ticker/status.go`](../../../internal/market/ticker/status.go)       | `idle`, `streaming`, `retrying`, `tick` (called from `Run`), `Snapshot`.                                                                  |
| 4   | `ScheduleStatus` | [`ticker/statusjob.go`](../../../internal/market/ticker/statusjob.go) | Saves once (start-up fails if the DB is unusable), then every `StatusInterval`; `statusParams` → `UpsertTickerStatus`, keyed by hostname. |

**trader (reads)**

| #   | Function           | File                                                              | What                                                                 |
| --- | ------------------ | ----------------------------------------------------------------- | -------------------------------------------------------------------- |
| 5   | `registerRoutes()` | [`trader/routes.go`](../../../cmd/trader/routes.go)               | `ticker.RegisterRoutes(authed, queries)`.                            |
| 6   | `status`           | [`ticker/handler.go`](../../../internal/market/ticker/handler.go) | `GetTickerStatus` → `toResponse` (`alive` when updated within 45 s). |

**UI**

| #   | Function | File                                                                      | What                                               |
| --- | -------- | ------------------------------------------------------------------------- | -------------------------------------------------- |
| 7   |          | [`overview/overview.ts`](../../../web/src/app/pages/overview/overview.ts) | Ticker card on the overview, refreshed every 15 s. |

## Data

- `ticker_status`, one row per marketd host, overwritten every 15 s.
  `GetTickerStatus` returns the most recent row.
- Queries: `internal/db/queries/ticker_status.sql`.

## Config

- None of its own; the ticker is on when `MARKETD_TICKER_USER_ID` is set (see [live ticks](live-ticks.md)).

## Gaps

- None.
