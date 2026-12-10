# Saving broker credentials

**Trigger:** `PUT /api/v1/broker-accounts/:broker` (and `.../market-data`) from Settings → Brokers.
**Runs in:** trader.

Each user saves their own broker API key and secret. The secret is encrypted
with `SECRETS_KEY` before it is stored and is never returned to the browser.
Every lookup is scoped to the session's user, never an id from the request.

One account in the whole app is the market-data account: the one the
[live ticker](../market/ticker.md) streams from. The first account saved gets
it, so a single-user install never has to choose; "Use for market data" moves
it to another account.

```mermaid
sequenceDiagram
  participant B as Browser
  participant S as account.Store
  participant D as Postgres
  B->>S: PUT /api/v1/broker-accounts/:broker (key, secret)
  S->>S: encrypt secret
  S->>D: upsert broker_accounts, claim market data if none has it
  B->>S: PUT .../:broker/market-data
  S->>D: one tx: move market_data to this account
```

## Code path

1. `cmd/trader`: `registerRoutes()` → `account.NewStore`, `account.RegisterRoutes`; the same store goes to the [broker session](connect.md) routes.
2. `account` handler `save`, `list`, `remove`, `useForMarketData`.
3. `account.Store`: `Save` (encrypt, upsert, claim market data), `Get` (decrypt), `SetMarketData`, `MarketDataUser`.
4. UI `pages/broker-accounts`: one card per supported broker.

## Data

Table `broker_accounts` (deleting one cascades to its `broker_sessions` row).

## Gaps

- Deleting the market-data account picks no replacement: the ticker waits
  until another account is chosen.
- Changing `SECRETS_KEY` makes stored secrets unreadable.
