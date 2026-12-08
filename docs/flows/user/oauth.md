# OAuth for MCP clients

**Trigger:** an MCP client (Claude) looks up how to log in. **Runs in:**
trader, only when `PUBLIC_URL` is set.

## How it works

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

## Code path

**trader**

| #   | Function           | File                                                          | What                                                              |
| --- | ------------------ | ------------------------------------------------------------- | ----------------------------------------------------------------- |
| 1   | `registerRoutes()` | [`trader/routes.go`](../../../cmd/trader/routes.go)           | Mounts the routes when `PUBLIC_URL` is set.                       |
| 2   | `resourceMetadata` | [`oauth/handler.go`](../../../internal/user/oauth/handler.go) | Which server issues tokens for `/api/v1/mcp`.                     |
| 3   | `serverMetadata`   | [`oauth/handler.go`](../../../internal/user/oauth/handler.go) | Where to register, approve and get tokens.                        |
| 4   | `register`         | [`oauth/handler.go`](../../../internal/user/oauth/handler.go) | Known client for the redirect URL; stores nothing.                |
| 5   | `knownClients`     | [`oauth/client.go`](../../../internal/user/oauth/client.go)   | The clients and their redirect URLs; Inspector outside prod only. |

## Data

None yet.

## Config

- `PUBLIC_URL`: the base of every URL in the metadata; empty turns the routes
  off.

## Gaps

- `/connect` and `/oauth/token` are listed but not built.
- `/api/v1/mcp` does not check tokens yet.
