# Connecting a broker account

**Trigger:** the Connect button on Settings → Brokers: `GET /api/v1/broker-sessions/:broker/login`.
**Runs in:** trader.

The user logs in at the broker and comes back with a request token, which
trader trades for an access token and stores encrypted in `broker_sessions`.
A random `state` in a short-lived cookie ties the callback to the login that
started it. marketd's [live ticker](../market/ticker.md) reads the session.

`session.Authenticator` is the broker-neutral contract; `internal/broker/zerodha`
implements it and is the only package that imports gokiteconnect. Kite
invalidates every access token at 06:00 IST, so the session's expiry is the
next 06:00 IST. Disconnecting deletes the row and revokes the token at the
broker, best-effort.

```mermaid
sequenceDiagram
  participant B as Browser
  participant H as session handler
  participant K as Kite login page
  participant D as Postgres
  B->>H: GET .../:broker/login
  H-->>B: state cookie + 302 to Kite (state in redirect params)
  B->>K: user logs in
  K-->>B: 302 to .../:broker/callback?request_token&state
  B->>H: callback
  H->>H: state matches cookie
  H->>K: request token → access token
  H->>D: upsert broker_sessions (token encrypted)
  H-->>B: 302 /settings/brokers?session=ok|failed|...
```

## Code path

1. `cmd/trader`: `registerRoutes()` → `session.RegisterRoutes` with `brokerLogins()` (one factory per broker).
2. `session` handler `login`: credentials from `account.Store`, `Authenticator.LoginURL(state)`.
3. `session` handler `callback`: checks state, `Authenticator.Callback`, `session.Store.Save` (encrypt, upsert).
4. `zerodha.LoginURL`, `zerodha.Callback`, `zerodha.Revoke`.
5. `session` handler `list` (connected / expired / disconnected), `disconnect`.

## Data

Reads `broker_accounts`; writes `broker_sessions`. The redirect URL set in the
Kite developer console is `https://<host>/api/v1/broker-sessions/zerodha/callback`.

## Gaps

- Someone has to click Connect every trading day; nothing warns when the
  session has expired.
- One state cookie: a login started in another tab replaces the first.
