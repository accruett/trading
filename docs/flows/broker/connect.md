# Connecting a broker account

**Trigger:** `GET /api/v1/broker-sessions/:broker/login` (Connect button on `/settings/brokers`). **Runs in:** trader.

## How it works

```mermaid
sequenceDiagram
  participant B as Browser (/settings/brokers)
  participant H as session handler
  participant A as account.Store
  participant F as Authenticator (zerodha, per user)
  participant K as Broker login page (Kite)
  participant S as session.Store
  participant D as Postgres
  B->>H: GET /api/v1/broker-sessions/:broker/login
  H->>A: Get(userID) → api_key, api_secret
  H->>F: Factory(creds).LoginURL(state)
  H-->>B: Set-Cookie broker_login_state (5 min, Lax) + 302
  B->>K: user logs in at the broker
  K-->>B: 302 to /api/v1/broker-sessions/:broker/callback?request_token=..&status=..&state=...
  B->>H: callback + app session cookie + state cookie
  H->>H: state matches cookie (constant time), clear that cookie
  H->>A: Get(userID)
  H->>F: Callback(callback query) → access token, expiry
  H->>S: Save(userID, session)
  S->>D: upsert broker_sessions (token encrypted, SECRETS_KEY)
  H-->>B: 302 /settings/brokers?broker=..&session=ok|failed|no_credentials|unavailable
```

`session.Factory` per broker is wired in `brokerLogins()` (`cmd/trader/routes.go`);
only brokers with a factory can log in, others get `session=unavailable`. All
routes sit behind `auth.RequireUser` like the rest of the API, so without an
app session login and callback answer a JSON 401. There is one state cookie,
so a second login started in another tab replaces the first. Status is
`connected`, `expired` (rows are kept so the UI can show it) or
`disconnected`. Disconnecting deletes the row and revokes the token at the
broker, best-effort. The token is never returned by the API.

**Zerodha** (`internal/broker/zerodha`, the only package importing
`gokiteconnect`) implements `session.Authenticator`:

- `LoginURL`: the Kite login page with `state` in `redirect_params`; Kite
  appends it to the app's redirect URL, which must be set in the Kite developer
  console to `https://<host>/api/v1/broker-sessions/zerodha/callback`.
- `Callback`: requires `status=success` and a `request_token`, then trades the
  token for an access token (`POST /session/token`). `ExpiresAt` is the next
  06:00 IST, when Kite invalidates every access token.
- `Revoke`: `DELETE /session/token`.

## Code path

**trader**

| #   | Function                   | File                                                                | What                                                                                                                                                                                            |
| --- | -------------------------- | ------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | `registerRoutes()`         | [`trader/routes.go`](../../../cmd/trader/routes.go)                 | `sessions := session.NewStore(...)`, then `session.RegisterRoutes(authed, sessions, accounts, brokerLogins(), cfg.IsProd(), time.Now)`. `brokerLogins()` maps `zerodha.Broker` → `zerodha.New`. |
| 2   | `login`                    | [`session/handler.go`](../../../internal/broker/session/handler.go) | `authenticator()` (factory for the broker + `account.Store.Get`), `newState`, `setStateCookie`, 302 to `Authenticator.LoginURL(state)`.                                                         |
| 3   | `LoginURL`                 | [`zerodha/zerodha.go`](../../../internal/broker/zerodha/zerodha.go) | Kite login URL carrying `state`.                                                                                                                                                                |
| 4   | `callback`                 | [`session/handler.go`](../../../internal/broker/session/handler.go) | Compares and clears the state cookie, `authenticator()`, `Authenticator.Callback`, `Store.Save`, then `redirectResult`.                                                                         |
| 5   | `Callback`                 | [`zerodha/zerodha.go`](../../../internal/broker/zerodha/zerodha.go) | Checks `status` and `request_token`, `GenerateSession`, `expiresAt` (next 06:00 IST).                                                                                                           |
| 6   | `Save`                     | [`session/store.go`](../../../internal/broker/session/store.go)     | `crypt.Encrypt` the token, `UpsertBrokerSession` (0 rows means the user has no account for that broker).                                                                                        |
| 7   | `list`, `disconnect`       | [`session/handler.go`](../../../internal/broker/session/handler.go) | `list`: state `connected` / `expired` / `disconnected`, worked out at request time. `disconnect`: `Store.Delete`, then `revoke` → `zerodha.Revoke` if the token has not expired.                |
| 8   | `Authenticator`, `Factory` | [`session/session.go`](../../../internal/broker/session/session.go) | Broker-neutral contract. A new broker implements them and adds one line to `brokerLogins()`.                                                                                                    |

## Data

- Reads `broker_accounts`; writes `broker_sessions` (one row per account,
  `access_token_enc` is ciphertext).
- Queries: `internal/db/queries/broker_sessions.sql`.
- The session is read by marketd's [live ticks](../market/live-ticks.md) stream.

## Config

- `SECRETS_KEY` (token encryption), `APP_ENV` (`prod` sets Secure cookies).
- Kite developer console: redirect URL
  `https://<host>/api/v1/broker-sessions/zerodha/callback`.

## Gaps

- Kite tokens die at 06:00 IST, so someone has to log in from the UI every
  trading day. Nothing warns when the session has expired.
- One state cookie: a second login started in another tab replaces the first.
