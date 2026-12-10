# OAuth for MCP clients

**Trigger:** an MCP client (Claude) connects to `/api/v1/mcp`.
**Runs in:** trader, only when `PUBLIC_URL` is set.

How Claude gets a token for the [MCP endpoint](../ai/mcp.md): OAuth 2.1 with
PKCE on top of the normal app login, with no OAuth library. Clients are a list
in code (`knownClients`): Claude, plus MCP Inspector outside prod. Registration
stores nothing; it returns the known client that owns the redirect URL
(matched exactly) and refuses any other. Tokens are random strings stored as
SHA-256 hashes, one row per user and client.

The metadata documents are built from `PUBLIC_URL` and sit on the root router,
because clients look for `/.well-known` at the root of the domain. Every OAuth
route allows any origin (no credentials), so browser-based clients work too.

```mermaid
sequenceDiagram
  participant C as Claude
  participant B as Browser (the user)
  participant T as trader
  participant D as Postgres
  C->>T: POST /api/v1/mcp, no token
  T-->>C: 401 → resource metadata
  C->>T: GET /.well-known/... (both documents)
  C->>T: POST /oauth/register {redirect_uris}
  T-->>C: client_id of the known client
  C->>B: open /connect?client_id&redirect_uri&code_challenge&state
  B->>T: GET /api/v1/oauth/consent (login first if needed)
  T-->>B: "Approve access for Claude?"
  B->>T: POST /api/v1/oauth/consent
  T->>D: oauth_codes (hash, 1 minute)
  T-->>B: redirect to Claude with code
  C->>T: POST /oauth/token (code, code_verifier)
  T->>D: take the code (works once), store token hashes
  T-->>C: access token, refresh token
  C->>T: POST /api/v1/mcp, Bearer access token
  T-->>C: tool result, run as that user
```

Refresh rotates both tokens in one `UPDATE` and remembers the previous
refresh token's hash. When that previous token comes back later (someone else
has a copy), the connection is deleted and the client must reconnect; a second
refresh within a few seconds is treated as the same client racing itself.

`trader user set-password` and `disable` disconnect all of the user's clients;
Settings → Connected apps disconnects one. A daily cleanup job deletes expired
codes and tokens.

## What each defence stops

| Defence | Stops |
|---|---|
| Exact redirect URL match | a code sent to an attacker's URL |
| Consent click | an attacker connecting their own Claude through a link you open |
| PKCE (`S256`) | an intercepted code being redeemed without the verifier |
| Codes work once and last 1 minute | replay of a leaked code |
| Only SHA-256 hashes stored | a database leak giving working codes or tokens |
| Refresh rotation and reuse check | a stolen refresh token staying useful |
| Tokens work only on `/api/v1/mcp` | a token reaching the rest of the API |

## Code path

1. `cmd/trader`: `registerRoutes()` mounts the routes when `PUBLIC_URL` is set; `scheduleJobs()` → `oauth.ScheduleCleanup`.
2. `oauth` handler `resourceMetadata`, `serverMetadata`, `register` (`knownClients`).
3. `oauth` handler `consent` and `approve`, both run `check()` (known client, exact redirect URL, S256 challenge).
4. `oauth` handler `token` → `swapCode` (take code, PKCE check, store hashes) or `refresh` (rotate, reuse check).
5. `oauth.RequireToken`: wraps `/api/v1/mcp`, bearer token → user.
6. `oauth` handler `connections`, `disconnect`.
7. UI `pages/connect` (consent) and `pages/connected-apps`.

## Data

Tables `oauth_codes`, `oauth_tokens`, `users`.

## Gaps

- Cancel on `/connect` goes home without telling the client, which waits
  until it times out.
- A refused request with a valid client and redirect URL shows the error on
  the page instead of sending `error=invalid_request` back to the client.
