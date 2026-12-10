# Heartbeat and system status

**Trigger:** a `heartbeat` job in each binary; `GET /api/v1/system/status`.
**Runs in:** marketd, engine, trader.

Each binary upserts its row in `service_heartbeats` on a short interval, with
hostname, version and start time. The status API calls a service alive when
its row is recent. This is the reference layout for a feature package: a job
(`heartbeat.go`) plus routes (`handler.go`) on `db.Queries`.

```mermaid
sequenceDiagram
  participant S as marketd / engine / trader
  participant D as Postgres
  participant B as Browser
  S->>D: upsert service_heartbeats
  B->>D: GET /api/v1/system/status (via trader)
  D-->>B: which services are alive
```

## Code path

1. `cmd/<binary>`: `scheduleJobs()` → `heartbeat.Schedule` (one beat now, so start-up fails on a bad DB, then every `Interval`).
2. `cmd/trader`: `registerRoutes()` → `heartbeat` handler `status`.
3. UI `pages/overview` (tiles) and `pages/services` (table).

## Data

Table `service_heartbeats`, one row per service and host.

## Gaps

- Rows for old hosts are never deleted; they show as not alive.
