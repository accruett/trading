# Instruments sync

**Trigger:** marketd start, then daily at 08:30 IST (`instruments-sync`). **Runs in:** marketd.

## How it works

```mermaid
sequenceDiagram
  participant J as instrument job (marketd)
  participant Z as zerodha.InstrumentFetcher
  participant K as Kite /instruments (public)
  participant S as instrument.Store
  participant D as Postgres
  J->>Z: on marketd start, then daily 08:30 IST
  Z->>K: GET /instruments (no API key or token)
  K-->>Z: CSV, all exchanges
  Z->>Z: Kite exchange/segment → platform segment (drop the rest); rupees → paise; expiry → date
  Z-->>J: []Instrument (empty → error, tables kept)
  J->>S: Sync(list, "zerodha")
  S->>D: one tx: upsert instruments (batch, RETURNING id)
  S->>D: DELETE broker_instruments WHERE broker
  S->>D: COPY broker_instruments with those ids
  J->>D: TokenMap.Load: broker_instruments → in-memory maps (also after a failed sync)
```

`instruments` has one row per contract with our own `id`, found or created by
its natural key `(segment, exchange_token, expiry)`, so an id never changes
and rows are never deleted: candles and later orders can reference them.
`broker_instruments` maps each broker's token onto that id and is rebuilt from
the broker's dump on every sync, so it always matches today's file (a token
Kite reassigns follows on the next sync). An instrument is tradable today
when it has a `broker_instruments` row.

Kite's codes become platform segments in `zerodha.segment`: `NSE` → `NSE_EQ`,
`NFO` → `NSE_FO`, `BSE` → `BSE_EQ`, `BFO` → `BSE_FO`, segment `INDICES` on
NSE/BSE → `NSE_INDEX`/`BSE_INDEX`. Everything else is skipped (CDS because its
₹0.0025 tick doesn't fit paise, MCX). Indices are keyed by Kite's exchange
token for now.

Two things are logged as warnings and do not stop the sync: a dump row whose
natural key repeats an earlier row is skipped (it would map one instrument
twice and break `UNIQUE (broker, instrument_id)`), and an existing row whose
`tradingsymbol` changes is reported, since for the same contract that can mean
the exchange reused the token and the id now points at a different listing.
After every run, failed or not, the job reloads `instrument.TokenMap`: the
broker token ↔ id maps the ticker uses, swapped in whole (`atomic.Pointer`)
so the tick path takes no lock. A failed first sync is logged and marketd
starts anyway with yesterday's mappings. The download gets a 1-minute timeout (gokiteconnect's
default is 7s).

## Code path

**marketd**

| #   | Function                           | File                                                                            | What                                                                                                                         |
| --- | ---------------------------------- | ------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------- |
| 1   | `scheduleJobs()`                   | [`marketd/jobs.go`](../../../cmd/marketd/jobs.go)                               | `instrument.Schedule(ctx, sched, instrument.NewStore(pool), zerodha.BrokerName, zerodha.InstrumentFetcher, tm, log)`.                       |
| 2   | `Schedule`                         | [`instrument/sync.go`](../../../internal/market/instrument/sync.go)             | Runs `refresh` + `TokenMap.Load` once now (a failure is only logged), then on cron `30 8 * * *`. `refresh` refuses an empty list (`errEmpty`). |
| 3   | `InstrumentFetcher` → `fetchInstruments` | [`zerodha/instrument.go`](../../../internal/broker/zerodha/instrument.go)       | No API key, 1-minute timeout, keeps rows `segment` maps; `toInstrument` (`toPaise`, `dateUTC`).                             |
| 4   | `Sync` → `upsert`                  | [`instrument/store.go`](../../../internal/market/instrument/store.go)           | `dedup`, then `pgx.BeginFunc` + `db.New(tx)`: sqlc `UpsertInstruments` (`:batchone`, returns id + old symbol), `DeleteBrokerInstruments`, `InsertBrokerInstruments` (`:copyfrom`). Returns `SyncResult` (duplicates, renames) for `refresh` to log. |
| 6   | `TokenMap`                         | [`instrument/tokenmap.go`](../../../internal/market/instrument/tokenmap.go)     | `Load` (sqlc `ListBrokerInstruments`) builds both maps and swaps them in; `ID(token)`, `Token(id)` for the ticker.             |
| 5   | `Instrument`, `Fetcher`            | [`instrument/instrument.go`](../../../internal/market/instrument/instrument.go) | Types. `Fetcher` is the function type that keeps `gokiteconnect` out of this package.                                        |

## Data

- Upserts `instruments` (never deletes); deletes and re-inserts the broker's
  `broker_instruments` rows, then reads them back into `TokenMap`. No NATS.

## Config

- None: the instruments file is public.

## Gaps

- Indices use Kite's exchange token as their natural key; a second broker needs
  a hand-kept index list to link to them.
