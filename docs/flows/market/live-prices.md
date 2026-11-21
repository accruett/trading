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
  N-->>S: market.v1.tick.#lt;token#gt; (JSON Tick)
  S->>Q: Set(tick): replace the latest for that token
  B->>H: GET /api/v1/market/quotes
  H->>Q: All() (copy, sorted by token)
  H-->>B: 200 {"quotes": [{token, ltp_paise, volume, oi, at}]}
```

trader subscribes to every tick (`market.v1.tick.>`; marketd publishes only a
fixed token list) and keeps the latest `Tick` per token in memory
(`market/quote`). Nothing is stored: after a trader restart the list is empty
until the next tick, and outside trading sessions it stays empty. If marketd
or NATS is down, trader keeps serving the last quotes it saw; `at` (exchange
time) shows how old each one is. Anything that trades on these prices must
check `at` and refuse stale quotes.

## Code path

**trader**

| #   | Function           | File                                                                  | What                                                                                      |
| --- | ------------------ | --------------------------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| 1   | `serve()` step 2   | [`trader/main.go`](../../../cmd/trader/main.go)                       | `quotes := quote.NewCache()`, `ticker.Subscribe(nc, ticker.SubjectAll, quotes.Set, ...)`. |
| 2   | `Subscribe`        | [`ticker/subscribe.go`](../../../internal/market/ticker/subscribe.go) | Decodes JSON, logs and drops invalid messages, calls `onTick`.                            |
| 3   | `Set`, `All`       | [`quote/cache.go`](../../../internal/market/quote/cache.go)           | `Set` keeps the latest per token; `All` returns a sorted copy. Behind an `RWMutex`.       |
| 4   | `registerRoutes()` | [`trader/routes.go`](../../../cmd/trader/routes.go)                   | `quote.RegisterRoutes(authed, quotes)`.                                                   |
| 5   | `list`             | [`quote/handler.go`](../../../internal/market/quote/handler.go)       | Maps `ticker.Tick` → `quoteResponse`.                                                     |

## Data

- Subscribes `market.v1.tick.>`. No tables: memory only.

## Config

- `NATS_URL` (NATS hosted by marketd).

## Gaps

- No UI page shows quotes yet.
- Empty after a trader restart until the next tick.
