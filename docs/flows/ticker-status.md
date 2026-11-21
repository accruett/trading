# Ticker status

**Trigger:** marketd job every 15 s (`ticker-status`); `GET /api/v1/market/ticker` from the home page. **Runs in:** marketd (write), trader (read).

## How it works

```mermaid
sequenceDiagram
  participant R as ticker.Run / RunAlways
  participant S as ticker.Status (memory)
  participant J as status job (marketd scheduler)
  participant D as Postgres
  participant B as Browser
  R->>S: idle(next window) / streaming() / retrying(err); tick() per tick
  J->>S: every 15 s: Snapshot()
  J->>D: upsert ticker_status (one row per marketd host)
  B->>D: GET /api/v1/market/ticker (via trader)
  D-->>B: {"ticker": {state, last_error, last_tick_at, session_ticks, alive, ...}}
```

`ticker.Status` records what the ticker is doing: `disabled` (no source
configured), `idle` until `next_connect_at`, `streaming`, or `retrying` after a
stream error (`last_error`, e.g. an expired Kite session, kept after recovery).
Each tick only updates `last_tick_at` (receive time) and `session_ticks` under a
mutex; nothing on the tick path touches Postgres. The marketd job
`ticker.ScheduleStatus` saves a snapshot on start and every 15 s; trader serves
the latest row at `GET /api/v1/market/ticker` (404 before marketd has run), with
`alive` false once the row is older than 45 s. The home page shows it, so a
missing Kite login is visible before the session opens. `streaming` with an old
`last_tick_at` means Kite is reconnecting inside the stream.

## Code path

1. `cmd/marketd/ticker.go` → `newTicker()`: always returns a
   `ticker.NewStatus(source, tokens)`, even when the ticker is off.
2. `cmd/marketd/jobs.go` → `scheduleJobs()`: `ticker.ScheduleStatus(ctx, sched,
   queries, tickerStatus)`.
3. `internal/market/ticker/status.go` → `Status`: `idle`, `streaming`,
   `retrying`, `tick` (called from `Run` / `RunAlways`), `Snapshot`.
4. `internal/market/ticker/statusjob.go` → `ScheduleStatus`: saves once now
   (fails start-up if the DB is unusable), then every `StatusInterval`;
   `statusParams` → `UpsertTickerStatus`, keyed by hostname.
5. trader: `cmd/trader/routes.go` → `ticker.RegisterRoutes(authed, queries)`;
   `internal/market/ticker/handler.go` → `status` → `GetTickerStatus` →
   `toResponse` (`alive` when updated within 45 s).
6. UI: `web/src/app/pages/home/home.ts`.

## Data

- `ticker_status`, one row per marketd host, overwritten every 15 s.
  `GetTickerStatus` returns the most recent row.
- Queries: `internal/db/queries/ticker_status.sql`.

## Config

- None of its own; `source` comes from the ticker settings in [live ticks](live-ticks.md).

## Gaps

- The home page fetches once and shows raw JSON; there is no auto-refresh.
