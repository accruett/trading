# Instruments sync

**Trigger:** marketd start, then daily at 08:30 IST (`instruments-sync`). **Runs in:** marketd.

## How it works

```mermaid
sequenceDiagram
  participant J as instrument job (marketd)
  participant Z as zerodha.Instruments
  participant K as Kite /instruments (public)
  participant S as instrument.Store
  participant D as Postgres
  J->>Z: on marketd start, then daily 08:30 IST
  Z->>K: GET /instruments (no API key or token)
  K-->>Z: CSV, all exchanges
  Z->>Z: keep NSE, BSE, NFO, BFO; rupees → paise; expiry → date
  Z-->>J: []Instrument (empty → error, table kept)
  J->>S: Replace(list)
  S->>D: one tx: DELETE instruments + COPY new rows
```

The table mirrors today's file: expired contracts disappear on the next sync,
so nothing may hold a foreign key to `instruments`. A failed first sync is
logged and marketd starts anyway with yesterday's rows. CDS is skipped because
its ₹0.0025 tick doesn't fit paise. The download gets a 1-minute timeout
(gokiteconnect's default is 7s).

## Code path

**marketd**

| #   | Function                           | File                                                                            | What                                                                                                                         |
| --- | ---------------------------------- | ------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------- |
| 1   | `scheduleJobs()`                   | [`marketd/jobs.go`](../../../cmd/marketd/jobs.go)                               | `instrument.Schedule(ctx, sched, instrument.NewStore(pool), zerodha.Instruments, log)`.                                      |
| 2   | `Schedule`                         | [`instrument/sync.go`](../../../internal/market/instrument/sync.go)             | Runs `refresh` once now (a failure is only logged), then on cron `30 8 * * *`. `refresh` refuses an empty list (`errEmpty`). |
| 3   | `Instruments` → `fetchInstruments` | [`zerodha/instrument.go`](../../../internal/broker/zerodha/instrument.go)       | No API key, 1-minute timeout, keeps NSE/BSE/NFO/BFO; `toInstrument` (`toPaise`, `dateUTC`).                                  |
| 4   | `Replace`                          | [`instrument/store.go`](../../../internal/market/instrument/store.go)           | `pgx.BeginFunc`, `DELETE` + `CopyFrom`. Hand-written pgx, not sqlc (bulk load).                                              |
| 5   | `Instrument`, `Fetcher`            | [`instrument/instrument.go`](../../../internal/market/instrument/instrument.go) | Types. `Fetcher` is the function type that keeps `gokiteconnect` out of this package.                                        |

## Data

- Replaces all of `instruments` each run. No NATS.

## Config

- None: the instruments file is public.

## Gaps

- Nothing reads `instruments` yet.
