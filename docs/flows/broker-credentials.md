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

1. `cmd/trader/routes.go` → `registerRoutes()`: `accounts :=
   account.NewStore(queries, cfg.SecretsKey.Key())`, then
   `account.RegisterRoutes(authed, accounts)`. The same `accounts` is passed
   to the broker-session routes.
2. `internal/broker/account/handler.go` → `save`: `supportedParam` (404 for
   an unknown broker), trim and `validField`, then `Store.Save` with
   `auth.CurrentUser(c).ID`. Also `list` (supported brokers + saved accounts,
   no secrets) and `remove`.
3. `internal/broker/account/store.go` → `Save`: `crypt.Encrypt` the secret,
   `UpsertBrokerAccount`. `Get` decrypts it; it is called by
   [broker connect](broker-connect.md) and the [live ticks](live-ticks.md) stream.
4. `Credentials` (`store.go`) redacts the secret in `String`, `GoString` and `LogValue`.
5. UI: `web/src/app/pages/broker-accounts/` (`broker-accounts.service.ts`, `broker-accounts.ts`).

## Data

- `broker_accounts`, unique per user and broker; `api_secret_enc` is ciphertext.
- Deleting an account cascades to its `broker_sessions` row.
- Queries: `internal/db/queries/broker_accounts.sql`.

## Config

- `SECRETS_KEY`: 32-byte base64 key used by `internal/crypt`. Changing it
  makes stored secrets unreadable.

## Gaps

- Only `zerodha` is supported (`supported` in `store.go`).
