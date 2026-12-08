# OAuth 2.1 flow (MCP connector)

How Claude gets a token for trader's MCP endpoint (`/api/v1/mcp`), end to
end. Each phase is marked **built** or **planned**; when a phase is built,
its details move into [`flows/user/oauth.md`](../flows/user/oauth.md) (code
path, data) and [`reference.md`](reference.md) (routes, tables), and the mark
here changes. Decisions behind it: OAuth 2.1 with PKCE, exact redirect URLs,
hashed opaque tokens, a known-clients list in code, no OAuth library.

## Sequence

```mermaid
sequenceDiagram
  autonumber
  participant C as Claude (Anthropic's servers)
  participant B as Browser (the user)
  participant UI as /connect (Angular)
  participant T as trader (user/oauth)
  participant D as Postgres
  participant M as /api/v1/mcp

  rect rgba(128,128,128,0.08)
  Note over C,M: Discovery [built]
  C->>M: POST /api/v1/mcp, no token
  M-->>C: 401, WWW-Authenticate: resource_metadata URL
  end

  rect rgba(40,160,90,0.12)
  Note over C,T: Discovery and registration [built]
  C->>T: GET /.well-known/oauth-protected-resource/api/v1/mcp
  T-->>C: resource, authorization server = PUBLIC_URL
  C->>T: GET /.well-known/oauth-authorization-server
  T-->>C: /connect, /oauth/token, /oauth/register, S256 only
  C->>T: POST /oauth/register {redirect_uris}
  T-->>C: 201 client_id of the known client (nothing stored)
  end

  rect rgba(128,128,128,0.08)
  Note over C,D: Approval [built]
  Note over C: makes a secret code_verifier,<br/>sends only its SHA-256 (code_challenge)
  C->>B: open /connect?client_id&redirect_uri&code_challenge&state
  B->>UI: /connect?...
  Note over UI: authGuard: not logged in →<br/>/login?returnUrl=/connect?... → back
  UI->>T: GET /api/v1/oauth/consent?... (session cookie)
  T->>T: check(): known client, exact redirect URL,<br/>response_type=code, S256 challenge
  T-->>UI: client name, or why the request is refused
  UI->>B: "Approve access for Claude?" (or the error, no redirect)
  B->>T: POST /api/v1/oauth/consent (session cookie)
  T->>T: check() again: the POST is its own request
  T->>D: INSERT oauth_codes (hash only, 1 min,<br/>columns in reference.md)
  T-->>UI: redirect URL with code and state
  UI->>B: go to redirect URL
  B->>C: claude.ai callback ?code&state
  end

  rect rgba(128,128,128,0.08)
  Note over C,D: Tokens [built]
  C->>T: POST /oauth/token (code, code_verifier, redirect_uri)
  T->>D: DELETE oauth_codes RETURNING (works once)
  T->>T: not expired, same client and redirect_uri,<br/>sha256(code_verifier) = code_challenge
  T->>D: upsert oauth_tokens (one row per user + client,<br/>hashes only, columns in reference.md)
  T-->>C: access_token, refresh_token, expires_in 3600
  end

  rect rgba(128,128,128,0.08)
  Note over C,M: Using MCP [built]
  C->>M: POST /api/v1/mcp, Authorization: Bearer access
  M->>D: sha256(token) → oauth_tokens row, not expired, user enabled
  M-->>C: tool result, run as that user
  end

  rect rgba(128,128,128,0.08)
  Note over C,D: Refresh [built]
  C->>T: POST /oauth/token (grant_type=refresh_token, client_id)
  T->>D: one UPDATE: same client, not expired → new pair,<br/>old refresh hash kept as prev_refresh_hash, expiries renewed
  T-->>C: new access_token and refresh_token
  Note over T,D: the replaced refresh token used again<br/>(after 10 s) → row deleted, Claude must reconnect
  end
```

## Around the flow

- `trader user set-password` and `disable` also delete the user's tokens and
  pending codes. [built]
- A daily cleanup job removes expired codes and tokens. [built]
- Settings → Connected apps: a disconnect button per client deletes that
  client's tokens and pending codes. [built]

## What each defence stops

| Defence                           | Stops                                                                   |
| --------------------------------- | ----------------------------------------------------------------------- |
| Exact redirect URL match          | a code sent to an attacker's URL                                        |
| Consent click                     | an attacker connecting their own Claude account through a link you open |
| PKCE (`S256`)                     | an intercepted code being redeemed without the verifier                 |
| Codes work once and last 1 minute | replay of a leaked code                                                 |
| Only SHA-256 hashes stored        | a database leak giving working codes or tokens                          |
| Refresh rotation and reuse check  | a stolen refresh token staying useful                                   |
| Tokens work only on `/api/v1/mcp` | a token reaching the rest of the API                                    |
