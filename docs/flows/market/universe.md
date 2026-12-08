# Instrument universe

**Trigger:** `GET`, `PUT` and `DELETE /api/v1/market/universe[/:instrument_id]`
and `GET /api/v1/market/instruments/search` from the Instruments page.
**Runs in:** trader (edits), marketd (reads).

## How it works

```mermaid
sequenceDiagram
  participant U as UI (Instruments page)
  participant H as universe handler (trader)
  participant D as Postgres
  participant M as marketd (ticker, history sync)
  U->>H: GET /market/instruments/search?q=rel
  H->>D: SearchInstruments (cash/index the broker lists)
  H-->>U: matches, in_universe marked
  U->>H: PUT /market/universe/:instrument_id
  H->>D: AddToUniverse (0 rows: not a listed cash/index instrument → 404)
  H-->>U: 204, page reloads the list
  M->>D: UniverseIDs (ticker: every connect; history: every run)
```

The universe is the set of instruments the app works with, chosen by an
admin on `/market/instruments`. It is app-wide, and any logged-in user may
change it, as there are no roles yet. Only cash and index instruments
(`expiry` NULL) that the market-data broker lists today can be added, so a
contract never goes stale in the list. The universe holds `instruments.id`s:
if the broker stops listing one (delisted, or a new exchange token gave the
symbol a new row), marketd skips it and the page marks it "not listed", so
the admin can remove it and add the current row.

trader and marketd share only the `universe_instruments` table: trader writes
it, and marketd reads it when the ticker connects
([live ticks](ticker.md)) and when the history sync runs
([live candles](candles.md)). There is no notification: a change applies
from the ticker's next connect (the next session, or a reconnect) and the next
history sync (16:00, 18:00 and 20:00 IST, or run from the Jobs page). An empty universe means no
ticks and no history sync.

Goals, not built: the universe is the approved list. History is kept for it,
and strategies will choose only from it. Until strategies run in engine the ticker
streams the whole universe; later, live subscriptions follow what running
strategies need, within the universe.

## Code path

**trader**

| #   | Function           | File                                                                  | What                                                                          |
| --- | ------------------ | --------------------------------------------------------------------- | ----------------------------------------------------------------------------- |
| 1   | `registerRoutes()` | [`trader/routes.go`](../../../cmd/trader/routes.go)                   | `universe.RegisterRoutes(authed, queries, zerodha.BrokerName)`.               |
| 2   | `list`             | [`universe/handler.go`](../../../internal/market/universe/handler.go) | `ListUniverse` (`listed`: still has a broker mapping) → `instrumentResponse`. |
| 3   | `search`           | [`universe/handler.go`](../../../internal/market/universe/handler.go) | `q` trimmed, 2+ characters, ILIKE wildcards escaped → `SearchInstruments`.    |
| 4   | `add`, `remove`    | [`universe/handler.go`](../../../internal/market/universe/handler.go) | `AddToUniverse` / `RemoveFromUniverse`; 0 rows → 404.                         |

**marketd**

| #   | Function         | File                                                  | What                                                      |
| --- | ---------------- | ----------------------------------------------------- | --------------------------------------------------------- |
| 5   | `newTicker()`    | [`marketd/ticker.go`](../../../cmd/marketd/ticker.go) | Passes `queries.UniverseIDs` to `ticker.Run`.             |
| 6   | `scheduleJobs()` | [`marketd/jobs.go`](../../../cmd/marketd/jobs.go)     | Passes `queries.UniverseIDs` to `candle.ScheduleHistory`. |

**UI**

| #   | Function      | File                                                                                  | What                                                                       |
| --- | ------------- | ------------------------------------------------------------------------------------- | -------------------------------------------------------------------------- |
| 7   | `Instruments` | [`instruments/instruments.ts`](../../../web/src/app/pages/instruments/instruments.ts) | Debounced autocomplete search; picking a match adds it; table with remove. |

## Data

- Table `universe_instruments` (written by trader, read by marketd); reads
  `instruments` and `broker_instruments`.

Columns and routes: [`reference.md`](../../architecture/reference.md).

## Config

None.

## Gaps

- No live re-subscribe: a change waits for the next connect or history run.
- Cash and index only; no F&O.
- No roles: any logged-in user can change it.
