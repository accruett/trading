# Heartbeat and system status

**Trigger:** each binary every 15 s (`heartbeat`); `GET /api/v1/system/status` from the home page. **Runs in:** both.

## How it works

```mermaid
sequenceDiagram
  participant T as trader / marketd
  participant D as Postgres
  participant B as Browser
  T->>D: every Interval: upsert service_heartbeats (last_seen_at)
  B->>D: GET /api/v1/system/status (via trader)
  D-->>B: which services are alive
```

## Code path

1. `cmd/trader/jobs.go` and `cmd/marketd/jobs.go` → `scheduleJobs()`:
   `heartbeat.Schedule(ctx, sched, queries, "<service>")`.
2. `internal/system/heartbeat/heartbeat.go` → `Schedule`: one beat now (fails
   start-up if the DB is unusable), then every `Interval` (15 s);
   `UpsertHeartbeat` with hostname, `buildinfo.Version` and start time.
3. `cmd/trader/routes.go` → `heartbeat.RegisterRoutes(authed, queries)`;
   `internal/system/heartbeat/handler.go` → `status`: `ListHeartbeats`,
   `alive` when seen within 45 s, plus version and commit.
4. UI: `web/src/app/pages/home/home.ts`.

This is the reference feature package: a job (`heartbeat.go`) plus routes
(`handler.go`) on `db.Queries`.

## Data

- `service_heartbeats`, one row per service and host.
- Queries: `internal/db/queries/heartbeats.sql`.

## Config

- None. Version and commit come from `-ldflags` (`internal/system/buildinfo`).

## Gaps

- Rows for old hosts are never deleted; they show as not alive.
