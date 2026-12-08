# OAuth for MCP clients

**Trigger:** an MCP client (Claude) looks up how to log in; the user
approves it; the client swaps the code for tokens. **Runs in:** trader, only when `PUBLIC_URL` is set.

## How it works

The whole login, built and planned steps: [OAuth 2.1 flow](../../architecture/oauth-flow.md).

```mermaid
sequenceDiagram
  participant C as MCP client
  participant O as oauth (trader)
  C->>O: GET /.well-known/oauth-protected-resource/api/v1/mcp
  O-->>C: resource, authorization server = PUBLIC_URL
  C->>O: GET /.well-known/oauth-authorization-server
  O-->>C: connect, token and register URLs, S256 only
  C->>O: POST /oauth/register {redirect_uris}
  O-->>C: 201 client_id of the known client with that redirect URL
  participant U as user's browser
  participant D as Postgres
  Note over U: /connect page (authGuard: login first)
  U->>O: GET /api/v1/oauth/consent?query (session)
  O-->>U: client name, or 400 why refused
  U->>O: POST /api/v1/oauth/consent?same query (session)
  O->>D: INSERT oauth_codes (sha256(code), 1 min)
  O-->>U: redirect URL with code and state
  C->>O: POST /oauth/token (code, code_verifier, client_id, redirect_uri)
  O->>D: DELETE oauth_codes RETURNING (works once)
  O->>D: upsert oauth_tokens (hashes)
  O-->>C: access_token (1 h), refresh_token
  C->>O: POST /oauth/token (grant_type=refresh_token, client_id)
  O->>D: UPDATE oauth_tokens: rotate hashes, keep the old refresh hash
  O-->>C: new access_token and refresh_token
  Note over O,D: no match → was it the previous refresh token?<br/>then DELETE the row (stolen copy)
```

Both documents are built from `PUBLIC_URL`, so they name the URL browsers
and Claude use, not trader's listen address. The routes sit on the root
router: clients look for `/.well-known` at the root of the domain, and an
unregistered path would get the UI's HTML.

The server metadata is written by hand (`gin.H`): the MCP SDK's struct adds an
empty `jwks_uri`. Clients are public (no secret); PKCE with `S256` stands in
for it.

Clients are a list in code (`knownClients`): Claude, plus MCP Inspector
outside prod to test the login locally. Registration stores nothing: it
returns the known client that owns the first redirect URL it recognises
(matched exactly), or 400 `invalid_redirect_uri`. Any other app is refused.
A client may own several redirect URLs: Claude's on claude.ai and claude.com.

Every OAuth route allows any origin (`allowAnyOrigin`, no credentials) and
answers the `OPTIONS` preflight, so browser-based clients such as MCP
Inspector can call it. None of them reads the session cookie.

Consent is two requests with the same query, both behind the session and
both running `check()`: known client, a redirect URL of that client (exact),
`response_type=code`, an `S256` challenge of 43 characters. The GET tells
the page which app asks; the POST stores a fresh code (hash only, the user
from the session, expiry set by the database clock) and returns the
client's redirect URL with `code` and `state` added. A refused request is
never redirected: the error goes to the page. The POST is under `/api/v1`,
so `CrossOrigin()` and the `SameSite=Lax` cookie keep other sites from
approving for the user.

The `/connect` page (Angular, outside the shell) passes its query on
unchanged and shows only what the server returns: the app's name and the
logged-in email, or the error. Approve sends the browser to the returned URL
with `window.location.assign` (the client's callback, another site); the
button stays disabled so a double click cannot issue a second code. Without a
session, `authGuard` sends the user to `/login?returnUrl=/connect?...` first.

`/oauth/token` (`grant_type=authorization_code`, form-encoded, CORS like
the other OAuth routes, `Cache-Control: no-store`) takes the code first and
checks it after, so even a failed check uses it up: a guessed or stolen code
gets one try, and two racing requests cannot both get it. Then it must be
live by the database clock, belong to the same `client_id` and
`redirect_uri`, and `base64url(sha256(code_verifier))` must equal the stored
challenge (PKCE, constant-time compare). Every failure is
`invalid_grant`, without saying which check failed. A body it cannot read (JSON instead of a form, any of the five fields
missing) is `invalid_request`, answered before the code is taken, so it is
not used up. Tokens are two fresh
secrets; only their hashes are stored, in the one row per user and client
(a new approval replaces it). If storing fails after the code was taken,
the user approves again.

A refresh (`grant_type=refresh_token` with `refresh_token` and
`client_id`) is one `UPDATE` matching the refresh hash, the client and an
unexpired refresh token: it stores a new pair, keeps the old refresh hash
as `prev_refresh_hash`, and renews both expiries (1 week without use, then
the user reconnects). Postgres locks the row, so of two requests with the
same token only one matches. When nothing matches, the token is checked
against `prev_refresh_hash`: a replaced refresh token coming back means
someone else has a copy, so the row is deleted (logged through `c.Error`)
and the client must reconnect. Not within 10 s of the rotation, though: that is
the same client sending two refreshes at once, and its other request has the
new pair. A client retrying a refresh whose answer it lost after that costs
one reconnect. Only the last replaced token is remembered: one two
rotations old just gets `invalid_grant`. Another client's
token, an unknown one or an expired one only gets `invalid_grant`.

`trader user set-password` and `disable` disconnect all of the user's clients
(`DeleteOAuthForUser`: tokens and pending codes), in the same transaction as
the change to the user. After `enable` the user approves each client again.
Settings → Connected apps lists the user's clients and disconnects one
(`DeleteOAuthConnection`, the same for a single client).

`oauth-cleanup` runs daily at 03:00 IST, also without `PUBLIC_URL`, and
deletes expired codes and the token rows whose refresh token has expired.

## Code path

**trader**

| #   | Function           | File                                                              | What                                                                                                             |
| --- | ------------------ | ----------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| 1   | `registerRoutes()` | [`trader/routes.go`](../../../cmd/trader/routes.go)               | Mounts the routes when `PUBLIC_URL` is set.                                                                      |
| 2   | `resourceMetadata` | [`oauth/handler.go`](../../../internal/user/oauth/handler.go)     | Which server issues tokens for `/api/v1/mcp`.                                                                    |
| 3   | `serverMetadata`   | [`oauth/handler.go`](../../../internal/user/oauth/handler.go)     | Where to register, approve and get tokens.                                                                       |
| 4   | `register`         | [`oauth/handler.go`](../../../internal/user/oauth/handler.go)     | Known client for the redirect URL; stores nothing.                                                               |
| 5   | `knownClients`     | [`oauth/client.go`](../../../internal/user/oauth/client.go)       | The clients and their redirect URLs; Inspector outside prod only.                                                |
| 6   | `consent`          | [`oauth/handler.go`](../../../internal/user/oauth/handler.go)     | `check()` → client name for the page.                                                                            |
| 7   | `check`            | [`oauth/authorize.go`](../../../internal/user/oauth/authorize.go) | The authorize request rules.                                                                                     |
| 8   | `approve`          | [`oauth/handler.go`](../../../internal/user/oauth/handler.go)     | `check()` → `newSecret` → `CreateOAuthCode` → `redirectWithCode`.                                                |
| 9   | `token`            | [`oauth/handler.go`](../../../internal/user/oauth/handler.go)     | Switch on `grant_type`.                                                                                          |
| 9a  | `swapCode`         | [`oauth/handler.go`](../../../internal/user/oauth/handler.go)     | `TakeOAuthCode` → checks → `newSecret` ×2 → `UpsertOAuthTokens` → `writeTokens`.                                 |
| 9b  | `refresh`          | [`oauth/handler.go`](../../../internal/user/oauth/handler.go)     | `RotateOAuthTokens`; no match → `refreshRefused`: `DeleteOAuthTokensByPrevRefresh`.                              |
| 10  | `pkceMatches`      | [`oauth/token.go`](../../../internal/user/oauth/token.go)         | S256: verifier hashes to the stored challenge.                                                                   |
| 10a | `RequireToken`     | [`oauth/bearer.go`](../../../internal/user/oauth/bearer.go)       | Wraps `/api/v1/mcp`: bearer token → `GetOAuthAccessUser` → user in `TokenInfo` (see [MCP server](../ai/mcp.md)). |
| 10b | `ScheduleCleanup`  | [`oauth/cleanup.go`](../../../internal/user/oauth/cleanup.go)     | Wired in `scheduleJobs()` ([`trader/jobs.go`](../../../cmd/trader/jobs.go)): `DeleteExpiredOAuth`.               |
| 10c | `connections`      | [`oauth/handler.go`](../../../internal/user/oauth/handler.go)     | `ListOAuthConnections` → names from `knownClients`.                                                              |
| 10d | `disconnect`       | [`oauth/handler.go`](../../../internal/user/oauth/handler.go)     | `DeleteOAuthConnection`.                                                                                         |

**UI**

| #   | Function         | File                                                                                        | What                                                                   |
| --- | ---------------- | ------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------- |
| 11  | `Connect`        | [`pages/connect/connect.ts`](../../../web/src/app/pages/connect/connect.ts)                 | Checks the request on open; Approve → POST → `window.location.assign`. |
| 12  | `ConnectService` | [`pages/connect/connect.service.ts`](../../../web/src/app/pages/connect/connect.service.ts) | GET and POST `/api/v1/oauth/consent` with the page's query.            |
| 13  | `ConnectedApps`  | [`pages/connected-apps/connected-apps.ts`](../../../web/src/app/pages/connected-apps/connected-apps.ts) | List and Disconnect; a 404 means `PUBLIC_URL` is not set.              |

## Data

- Writes `oauth_codes` (approve); deletes them (token).
- Reads `oauth_tokens` and `users` on every MCP request (`RequireToken`).
- Writes `oauth_tokens` (token: upsert on a code, update on a refresh,
  delete on a reused refresh token).
- Deletes the user's `oauth_codes` and `oauth_tokens` on
  `trader user set-password` and `disable`, one client's on disconnect;
  `oauth-cleanup` deletes expired rows.

## Config

- `PUBLIC_URL`: the base of every URL in the metadata; empty turns the routes
  off. Scheme and host only, and `https` when `APP_ENV=prod`: with anything
  else every trader command fails, `migrate` and `user` included.

## Gaps

- Cancel on `/connect` goes home without telling the client
  (`error=access_denied`); the client waits until it times out.
- A refused request with a valid client and redirect URL (wrong
  `response_type`, no `S256` challenge) shows the error on the page instead
  of sending `error=invalid_request` back to the client.
