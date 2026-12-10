# Live prices in trader

**Trigger:** every message on `market.v1.tick.>`; `GET /api/v1/market/quotes`.
**Runs in:** trader.

trader subscribes to every tick and keeps the latest one per instrument in
memory (`quote.Cache`). Nothing is stored: after a restart, or outside trading
sessions, the list is empty until the next tick. If marketd or NATS is down,
trader keeps serving the last quotes it saw; each quote's exchange time shows
how old it is, and anything that trades on these prices must refuse stale ones.

```mermaid
sequenceDiagram
  participant N as NATS
  participant Q as quote.Cache (trader)
  participant B as Browser
  N-->>Q: market.v1.tick.<id> → keep the latest per instrument
  B->>Q: GET /api/v1/market/quotes
  Q-->>B: latest quote per instrument, with symbol
```

## Code path

1. `cmd/trader`: `serve()` → `quote.NewCache`, `ticker.Subscribe(nc, ticker.SubjectAll, quotes.Set, ...)`.
2. `ticker.Subscribe`: decodes each tick, drops invalid ones.
3. `quote.Cache`: `Set`, `All`.
4. `cmd/trader`: `registerRoutes()` → `quote` handler `list` (adds symbols from `instruments`).
5. UI `pages/quotes`.

## Data

Subscribes `market.v1.tick.>`; reads `instruments` for symbols.

## Gaps

- Empty after a trader restart until the next tick.
