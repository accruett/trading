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
```

Both documents are built from `PUBLIC_URL`, so they name the URL browsers
and Claude use, not trader's listen address. The routes sit on the root
router: clients look for `/.well-known` at the root of the domain, and an
unregistered path would get the UI's HTML.

The server metadata is written by hand (`gin.H`): the MCP SDK's struct adds an
empty `jwks_uri`. Clients are public (no secret); PKCE with `S256` stands in
for it.

## Code path

**trader**

| #   | Function           | File                                                      | What                                          |
| --- | ------------------ | --------------------------------------------------------- | --------------------------------------------- |
| 1   | `registerRoutes()` | [`trader/routes.go`](../../../cmd/trader/routes.go)       | Mounts the routes when `PUBLIC_URL` is set.   |
| 2   | `resourceMetadata` | [`oauth/oauth.go`](../../../internal/user/oauth/oauth.go) | Which server issues tokens for `/api/v1/mcp`. |
| 3   | `serverMetadata`   | [`oauth/oauth.go`](../../../internal/user/oauth/oauth.go) | Where to register, approve and get tokens.    |

## Data

None yet.

## Config

- `PUBLIC_URL`: the base of every URL in the metadata; empty turns the routes
  off.

## Gaps

- `/connect`, `/oauth/token` and `/oauth/register` are listed but not built.
- `/api/v1/mcp` does not check tokens yet.
