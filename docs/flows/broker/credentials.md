# Saving broker credentials

**Trigger:** `PUT /api/v1/broker-accounts/:broker` from `/settings/brokers`. **Runs in:** trader.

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
```

Every lookup is scoped to the session's user ID, never an ID from the request.
The secret is never returned to the browser.

## Code path

**trader**

| #   | Function                 | File                                                                | What                                                                                                                                                                                  |
| --- | ------------------------ | ------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | `registerRoutes()`       | [`trader/routes.go`](../../../cmd/trader/routes.go)                 | `accounts := account.NewStore(queries, cfg.SecretsKey.Key())`, then `account.RegisterRoutes(authed, accounts)`. The same `accounts` is passed to the broker-session routes.           |
| 2   | `save`, `list`, `remove` | [`account/handler.go`](../../../internal/broker/account/handler.go) | `save`: `supportedParam` (404 for an unknown broker), trim and `validField`, then `Store.Save` with `auth.CurrentUser(c).ID`. `list`: supported brokers + saved accounts, no secrets. |
| 3   | `Save`, `Get`            | [`account/store.go`](../../../internal/broker/account/store.go)     | `Save`: `crypt.Encrypt` the secret, `UpsertBrokerAccount`. `Get` decrypts it; called by [broker connect](connect.md) and the [live ticks](../market/live-ticks.md) stream.            |
| 4   | `Credentials`            | [`account/store.go`](../../../internal/broker/account/store.go)     | Redacts the secret in `String`, `GoString` and `LogValue`.                                                                                                                            |

**UI**

| #   | Function | File                                                                                                                  | What                                                                      |
| --- | -------- | --------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------- |
| 5   |          | [`broker-accounts/broker-accounts.service.ts`](../../../web/src/app/pages/broker-accounts/broker-accounts.service.ts) | API calls.                                                                |
| 6   |          | [`broker-accounts/broker-accounts.ts`](../../../web/src/app/pages/broker-accounts/broker-accounts.ts)                 | The page: one card per supported broker, login notice.                    |
| 7   |          | [`broker-accounts/broker-card.ts`](../../../web/src/app/pages/broker-accounts/broker-card.ts)                         | One broker's card: credentials form, session state, connect / disconnect. |

## Data

- `broker_accounts`, unique per user and broker; `api_secret_enc` is ciphertext.
- Deleting an account cascades to its `broker_sessions` row.
- Queries: `internal/db/queries/broker_accounts.sql`.

## Config

- `SECRETS_KEY`: 32-byte base64 key used by `internal/crypt`. Changing it
  makes stored secrets unreadable.

## Gaps

- Only `zerodha` is supported: the list is the keys of `brokerLogins()` in `cmd/trader/routes.go`, passed to `account.RegisterRoutes`.
