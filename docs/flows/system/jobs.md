# Scheduled jobs: list and run now

**Trigger:** the Jobs page: `GET /api/v1/system/jobs`, `POST /api/v1/system/jobs/:service/:name/run`.
**Runs in:** trader (API); marketd, engine and trader answer for their own scheduler.

trader can't reach another binary's scheduler, so each binary answers for its
own over NATS request-reply, and trader asks itself the same way. A service
that doesn't answer in time is listed as unreachable with no jobs.

A job is identified by service + name, and the scheduler refuses a name
registered twice. "Run now" is gocron's `RunNow`: the API returns at once
without waiting, the cron schedule is unchanged, and a job that is already
running is not started again (409). The outcome is in the logs.

```mermaid
sequenceDiagram
  participant B as Browser
  participant T as trader API
  participant S as marketd / engine / trader scheduler
  B->>T: GET /api/v1/system/jobs
  T->>S: system.v1.jobs.<service>.list (every service at once)
  S-->>T: jobs with schedule, last and next run
  T-->>B: services + jobs
  B->>T: POST .../marketd/candle-history/run
  T->>S: system.v1.jobs.marketd.run
  S-->>T: started
  T-->>B: 202
```

## Code path

1. `cmd/<binary>`: `serve()` calls `jobs.Serve` right after the scheduler starts.
2. `jobs.Serve`: answers `.list` and `.run` from `scheduler.Jobs` / `scheduler.RunNow`.
3. `cmd/trader`: `registerRoutes()` → `jobs.RegisterRoutes`.
4. `jobs` handler `list`, `run`: asks every service in `Services` at once, maps replies to HTTP codes.
5. UI `pages/jobs`: one sortable table, polled; Run now per job.

## Data

NATS `system.v1.jobs.<service>.list` and `.run` (request-reply). No tables.

## Gaps

- `Services` is a hardcoded list; a new binary with a scheduler is added there.
- While a binary shuts down it can briefly answer as reachable with no jobs.
- A down service delays the list by the request timeout.
