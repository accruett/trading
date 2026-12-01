# Saving broker credentials

**Trigger:** `PUT /api/v1/broker-accounts/:broker` (and `.../:broker/market-data`) from `/settings/brokers`. **Runs in:** trader.

## How it works

```mermaid
sequenceDiagram
  participant B as Browser (/settings/brokers)
  participant H as account handler
  participant S as account.Store
  participant C as crypt
  participant D as Postgres
  B->>H: PUT /api/v1/broker-accounts/:broker (api_key, api_secret)
  H->>S: Save(userID from session, ...)
  S->>C: encrypt api_secret (SECRETS_KEY)
  S->>D: upsert broker_accounts (secret as ciphertext)
  S->>D: claim market_data if no account has it
  B->>H: PUT /api/v1/broker-accounts/:broker/market-data
  H->>S: SetMarketData(userID from session, broker)
  S->>D: one tx: clear market_data everywhere, set it on this account
```

Every lookup is scoped to the session's user ID, never an ID from the request.
The secret is never returned to the browser.

One account in the whole app is the market-data account (`market_data`),
the one the [live ticks](../market/ticker.md) stream from. The first account
saved gets it, so a single-user install never has to choose; any logged-in
user can move it to their own account with "Use for market data" (no roles
yet). Two first saves at the same moment: one wins, the other's unique
violation is ignored.

## Code path

**trader**

| #   | Function                                         | File                                                                | What                                                                                                                                                                                                                                                                          |
| --- | ------------------------------------------------ | ------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | `registerRoutes()`                               | [`trader/routes.go`](../../../cmd/trader/routes.go)                 | `accounts := account.NewStore(pool, cfg.SecretsKey.Key())`, then `account.RegisterRoutes(authed, accounts)`. The same `accounts` is passed to the broker-session routes.                                                                                                      |
| 2   | `save`, `list`, `remove`, `useForMarketData`     | [`account/handler.go`](../../../internal/broker/account/handler.go) | `save`: `supportedParam` (404 for an unknown broker), trim and `validField`, then `Store.Save` with `auth.CurrentUser(c).ID`. `list`: supported brokers + saved accounts (with `market_data`), no secrets. `useForMarketData`: `Store.SetMarketData`, 404 without an account. |
| 3   | `Save`, `Get`, `SetMarketData`, `MarketDataUser` | [`account/store.go`](../../../internal/broker/account/store.go)     | `Save`: `crypt.Encrypt` the secret, `UpsertBrokerAccount`, then `ClaimMarketDataAccount`. `Get` decrypts it; called by [broker connect](connect.md) and the [live ticks](../market/ticker.md) stream, which finds its user with `MarketDataUser`.                             |
| 4   | `Credentials`                                    | [`account/store.go`](../../../internal/broker/account/store.go)     | Redacts the secret in `String`, `GoString` and `LogValue`.                                                                                                                                                                                                                    |

**UI**

| #   | Function | File                                                                                                                  | What                                                                                                                  |
| --- | -------- | --------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| 5   |          | [`broker-accounts/broker-accounts.service.ts`](../../../web/src/app/pages/broker-accounts/broker-accounts.service.ts) | API calls.                                                                                                            |
| 6   |          | [`broker-accounts/broker-accounts.ts`](../../../web/src/app/pages/broker-accounts/broker-accounts.ts)                 | The page: one card per supported broker, login notice.                                                                |
| 7   |          | [`broker-accounts/broker-card.ts`](../../../web/src/app/pages/broker-accounts/broker-card.ts)                         | One broker's card: credentials form, market-data badge or "Use for market data", session state, connect / disconnect. |

## Data

- `broker_accounts`, unique per user and broker; `api_secret_enc` is ciphertext;
  `market_data` true on at most one row (partial unique index).
- Deleting the market-data account picks no replacement: the ticker retries
  until another account is chosen.
- Deleting an account cascades to its `broker_sessions` row.
- Queries: `internal/db/queries/broker_accounts.sql`.

## Config

- `SECRETS_KEY`: 32-byte base64 key used by `internal/crypt`. Changing it
  makes stored secrets unreadable.

## Gaps

- Only `zerodha` is supported: the list is the keys of `brokerLogins()` in `cmd/trader/routes.go`, passed to `account.RegisterRoutes`.
