# Live prices in trader

**Trigger:** every message on `market.v1.tick.>`; `GET /api/v1/market/quotes`. **Runs in:** trader.

## How it works

```mermaid
sequenceDiagram
  participant N as NATS (core)
  participant S as ticker.Subscribe (trader)
  participant Q as quote.Cache
  participant H as quote handler
  participant B as Browser
  N-->>S: market.v1.tick.#lt;id#gt; (JSON Tick)
  S->>Q: Set(tick): replace the latest for that instrument id
  B->>H: GET /api/v1/market/quotes
  H->>Q: All() (copy, sorted by instrument id)
  H-->>B: 200 {"quotes": [{instrument_id, ltp_paise, volume, oi, at}]}
```

trader subscribes to every tick (`market.v1.tick.>`; marketd publishes only a
fixed instrument list) and keeps the latest `Tick` per instrument id in memory
(`market/quote`). Nothing is stored: after a trader restart the list is empty
until the next tick, and outside trading sessions it stays empty. If marketd
or NATS is down, trader keeps serving the last quotes it saw; `at` (exchange
time) shows how old each one is. Anything that trades on these prices must
check `at` and refuse stale quotes.

## Code path

**trader**

| #   | Function           | File                                                                  | What                                                                                        |
| --- | ------------------ | --------------------------------------------------------------------- | ------------------------------------------------------------------------------------------- |
| 1   | `serve()` step 2   | [`trader/main.go`](../../../cmd/trader/main.go)                       | `quotes := quote.NewCache()`, `ticker.Subscribe(nc, ticker.SubjectAll, quotes.Set, ...)`.   |
| 2   | `Subscribe`        | [`ticker/subscribe.go`](../../../internal/market/ticker/subscribe.go) | Decodes JSON, logs and drops invalid messages, calls `onTick`.                              |
| 3   | `Set`, `All`       | [`quote/cache.go`](../../../internal/market/quote/cache.go)           | `Set` keeps the latest per instrument id; `All` returns a sorted copy. Behind an `RWMutex`. |
| 4   | `registerRoutes()` | [`trader/routes.go`](../../../cmd/trader/routes.go)                   | `quote.RegisterRoutes(authed, quotes, queries)`.                                            |
| 5   | `list`             | [`quote/handler.go`](../../../internal/market/quote/handler.go)       | `InstrumentSymbols` for the cached ids, then `toResponses`: tick + symbol and segment.      |

**UI**

| #   | Function | File                                                              | What                                                                         |
| --- | -------- | ----------------------------------------------------------------- | ---------------------------------------------------------------------------- |
| 6   |          | [`quotes/quotes.ts`](../../../web/src/app/pages/quotes/quotes.ts) | `/market/quotes`: symbol, LTP, volume, OI and tick age, refreshed every 2 s. |

## Data

- Subscribes `market.v1.tick.>`. Quotes are memory only.
- Reads `instruments` (`InstrumentSymbols` in `internal/db/queries/instruments.sql`)
  on each `GET /market/quotes` for the symbol and segment.

## Config

- `NATS_URL` (NATS hosted by natsd).

## Gaps

- Empty after a trader restart until the next tick.
