# Instruments sync

**Trigger:** marketd start, then a daily `instruments-sync` job before the market opens.
**Runs in:** marketd.

Downloads Kite's public instruments file (no API key) and keeps two tables:

- `instruments`: one row per contract with our own id, found or created by its
  natural key (segment, exchange token, expiry). An id never changes and rows
  are never deleted, so candles and later orders can reference them.
- `broker_instruments`: each broker's token mapped onto that id, rebuilt from
  the file on every sync. An instrument is tradable today when it has a row here.

Kite's exchange codes become our segments (`NSE_EQ`, `NSE_FO`, `BSE_EQ`,
`BSE_FO`, `NSE_INDEX`, `BSE_INDEX`); everything else is skipped. Kite lists
every NSE series as EQ, telling them apart only by a two-character suffix
(`-SG` state loans, `-N0` bonds, `-SM` SME, `-BE` trade-to-trade, ...), so
rows with one are skipped and only the EQ series is left. Of those segments,
only `NSE_EQ` and `NSE_INDEX` are synced (`keptSegments`); BSE and F&O are
left out until a feature needs them. Prices are stored in paise. After every
run, failed or not, the job reloads `instrument.TokenMap`, the token ↔ id
maps the ticker uses, swapped in whole so the tick path takes no lock. A failed first sync is logged and marketd
starts with yesterday's mappings.

```mermaid
sequenceDiagram
  participant J as instruments-sync (marketd)
  participant K as Kite /instruments
  participant D as Postgres
  J->>K: GET (public CSV)
  K-->>J: every exchange
  J->>J: keep NSE EQ series and NSE indices
  J->>D: one tx: upsert instruments, rebuild broker_instruments
  J->>D: reload TokenMap
```

## Code path

1. `cmd/marketd`: `scheduleJobs()` → `instrument.Schedule` (once now, then daily).
2. `zerodha.InstrumentFetcher`: download, map segments, skip NSE series suffixes, rupees → paise.
3. `instrument.keep`: drop segments not in `keptSegments`.
4. `instrument.Store.Sync`: dedup, then one transaction (`UpsertInstruments`, `DeleteBrokerInstruments`, `InsertBrokerInstruments`).
5. `instrument.TokenMap.Load`; `ID(token)`, `Token(id)` for the ticker.

## Data

Writes `instruments`, `broker_instruments`.

## Gaps

- An NSE EQ symbol ending in `-` and two characters would be taken for a
  series and skipped; none does today.
- Indices use Kite's exchange token as their natural key.
- A repeated natural key in the file or a changed symbol for the same token is
  only logged as a warning.
