# Heartbeat and system status

**Trigger:** each binary every 15 s (`heartbeat`); `GET /api/v1/system/status` from the overview and services pages. **Runs in:** marketd, engine, trader.

## How it works

```mermaid
sequenceDiagram
  participant T as trader / marketd / engine
  participant D as Postgres
  participant B as Browser
  T->>D: every Interval: upsert service_heartbeats (last_seen_at)
  B->>D: GET /api/v1/system/status (via trader)
  D-->>B: which services are alive
```

## Code path

**trader, marketd and engine**

| #   | Function         | File                                                                                               | What                                                                                                                                                    |
| --- | ---------------- | -------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | `scheduleJobs()` | [`trader/jobs.go`](../../../cmd/trader/jobs.go), [`marketd/jobs.go`](../../../cmd/marketd/jobs.go), [`engine/jobs.go`](../../../cmd/engine/jobs.go) | `heartbeat.Schedule(ctx, sched, queries, "<service>")`.                                                                                                 |
| 2   | `Schedule`       | [`heartbeat/heartbeat.go`](../../../internal/system/heartbeat/heartbeat.go)                        | One beat now (start-up fails if the DB is unusable), then every `Interval` (15 s); `UpsertHeartbeat` with hostname, `buildinfo.Version` and start time. |

**trader (reads)**

| #   | Function           | File                                                                    | What                                                                      |
| --- | ------------------ | ----------------------------------------------------------------------- | ------------------------------------------------------------------------- |
| 3   | `registerRoutes()` | [`trader/routes.go`](../../../cmd/trader/routes.go)                     | `heartbeat.RegisterRoutes(authed, queries)`.                              |
| 4   | `status`           | [`heartbeat/handler.go`](../../../internal/system/heartbeat/handler.go) | `ListHeartbeats`, `alive` when seen within 45 s, plus version and commit. |

**UI**

| #   | Function | File                                                                                                                                                 | What                                                                                          |
| --- | -------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------- |
| 5   |          | [`overview/overview.ts`](../../../web/src/app/pages/overview/overview.ts), [`services/services.ts`](../../../web/src/app/pages/services/services.ts) | Service tiles on the overview; a table on `/observability/services`. Both refresh every 15 s. |

The reference feature package: a job (`heartbeat.go`) plus routes
(`handler.go`) on `db.Queries`.

## Data

- `service_heartbeats`, one row per service and host.
- Queries: `internal/db/queries/heartbeats.sql`.

## Config

- None. Version and commit come from `-ldflags` (`internal/system/buildinfo`).

## Gaps

- Rows for old hosts are never deleted; they show as not alive.
