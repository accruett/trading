# Scheduled jobs: list and run now

**Trigger:** the Jobs page (`/observability/jobs`): `GET /api/v1/system/jobs` and `POST /api/v1/system/jobs/:service/:name/run`. **Runs in:** trader (API), marketd, engine and trader (answer for their own scheduler).

## How it works

```mermaid
sequenceDiagram
  participant B as Browser
  participant T as trader API
  participant N as NATS
  participant S as marketd / engine / trader scheduler
  B->>T: GET /api/v1/system/jobs
  loop each service, all at once
    T->>N: request system.v1.jobs.<service>.list (2 s)
    N->>S: list
    S-->>T: jobs with schedule, last and next run
  end
  T-->>B: services with reachable + jobs
  B->>T: POST /api/v1/system/jobs/marketd/candle-history/run
  T->>N: request system.v1.jobs.marketd.run {"name"}
  N->>S: RunNow
  S-->>T: started
  T-->>B: 202
```

Trader cannot reach another binary's scheduler directly, so each binary
answers for its own over NATS request-reply; trader asks itself the same way.
A service that does not answer (down, or NATS down) is listed with
`reachable: false` and no jobs.

A job is identified by service + name; names are unique, and the scheduler
refuses a name registered twice. A job that also runs on start is one job
registered with `CronOnStart`, so its start-up run and later runs never
overlap.

"Run now" is gocron's `RunNow`: the run starts on the scheduler's own
goroutine with the scheduler's context, the API returns 202 without waiting,
and the cron schedule is unchanged. A job that is already running is not
started again: the API returns 409 and nothing is queued. The list shows
`running` per job. The job's outcome is in the logs (`job failed` /
`job panicked`).

## Code path

**marketd, engine and trader (answer)**

| #   | Function         | File                                                                                               | What                                                                                                           |
| --- | ---------------- | -------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------- |
| 1   | `serve()`        | [`marketd/main.go`](../../../cmd/marketd/main.go), [`engine/main.go`](../../../cmd/engine/main.go), [`trader/main.go`](../../../cmd/trader/main.go) | `jobs.Serve(nc, "<service>", sched, log)` right after `sched.Start()`.                                         |
| 2   | `Serve`          | [`jobs/jobs.go`](../../../internal/system/jobs/jobs.go)                                            | Subscribes `system.v1.jobs.<service>.list` and `.run`; replies JSON.                                           |
| 3   | `Jobs`, `RunNow` | [`scheduler/scheduler.go`](../../../internal/scheduler/scheduler.go)                               | Lists gocron jobs (schedule text kept as the job's tag, running flag per name); starts one now unless running. |

**trader (API)**

| #   | Function           | File                                                          | What                                                                                     |
| --- | ------------------ | ------------------------------------------------------------- | ---------------------------------------------------------------------------------------- |
| 4   | `registerRoutes()` | [`trader/routes.go`](../../../cmd/trader/routes.go)           | `jobs.RegisterRoutes(authed, nc)`.                                                       |
| 5   | `list`, `run`      | [`jobs/handler.go`](../../../internal/system/jobs/handler.go) | One request per service in `Services`, sent at once, 2 s timeout; maps replies to 200/202/404/409/502. |

**UI**

| #   | Function      | File                                                                                                                                 | What                                                                                                                                                                                                                                      |
| --- | ------------- | ------------------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 6   | `Jobs`, `run` | [`jobs/jobs.ts`](../../../web/src/app/pages/jobs/jobs.ts), [`jobs/jobs.service.ts`](../../../web/src/app/pages/jobs/jobs.service.ts) | One sortable table of every service's jobs, polled every 5 s (reloaded at once after a run); unreachable services named above it. Run now is disabled while the job runs and for 5 s after a start; a failed refresh keeps the last list. |

## Data

NATS subjects `system.v1.jobs.<service>.list` and `system.v1.jobs.<service>.run`
(request-reply, not stored). No tables.

## Config

None.

## Gaps

- `Services` is a hardcoded list; a new binary with a scheduler is added there.
- While a binary shuts down it can briefly answer as reachable with no jobs
  (the scheduler stops before the NATS subscriptions drain).
- A malformed run request to a binary comes back as 500, not 400 (trader is
  the only sender, so it does not happen today).
- A down service delays the list by up to 2 s.
