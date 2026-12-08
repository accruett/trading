# Login and an authenticated request

**Trigger:** `POST /api/v1/auth/login` from the login page, then every API call. **Runs in:** trader.

## How it works

```mermaid
sequenceDiagram
  participant B as Browser (Angular)
  participant A as user/auth (handler, RequireUser)
  participant P as password
  participant D as Postgres
  B->>A: POST /api/v1/auth/login (email, password)
  A->>D: load user
  A->>P: verify bcrypt hash
  A->>D: insert user_sessions (token hash)
  A-->>B: Set-Cookie (HttpOnly session token)
  B->>A: GET /api/v1/... + cookie
  A->>D: look up unexpired session
  A-->>B: handler runs with CurrentUser(c)
```

State-changing requests also pass `auth.CrossOrigin()` (Sec-Fetch-Site /
Origin check). `auth-session-cleanup` runs daily at 03:00 IST and deletes
expired sessions. Users are created with `trader user`, there is no sign-up.

## Code path

**trader**

| #   | Function           | File                                                              | What                                                                                                                                                                                                                       |
| --- | ------------------ | ----------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | `registerRoutes()` | [`trader/routes.go`](../../../cmd/trader/routes.go)               | The `/api/v1` group gets `auth.CrossOrigin()`; `auth.RegisterRoutes(api, queries, queries, ...)`; the `authed` group gets `auth.RequireUser(queries)` and every other feature hangs off it.                                |
| 2   | `login`            | [`auth/handler.go`](../../../internal/user/auth/handler.go)       | Lower-cases the email, `GetUserByEmail`, `CheckPassword` (`password.go`), refuses disabled users, `newToken` (`session.go`), `CreateUserSession`, `setCookie` (`session`, 7 days, HttpOnly, SameSite=Lax, Secure in prod). |
| 3   | `RequireUser`      | [`auth/middleware.go`](../../../internal/user/auth/middleware.go) | Cookie → `hashToken` → `GetSessionUser` (expired sessions and disabled users filtered in SQL) → `c.Set`; handlers read it with `auth.CurrentUser(c)`. A DB error is a 500, not a 401, so the UI keeps its user.            |
| 4   | `logout`, `me`     | [`auth/handler.go`](../../../internal/user/auth/handler.go)       | `logout`: `DeleteUserSession`, clears the cookie.                                                                                                                                                                          |
| 5   | `ScheduleCleanup`  | [`auth/cleanup.go`](../../../internal/user/auth/cleanup.go)       | Wired in `scheduleJobs()` ([`trader/jobs.go`](../../../cmd/trader/jobs.go)): `DeleteExpiredUserSessions` at 03:00 IST.                                                                                                     |

**CLI**

| #   | Function  | File                                            | What                                        |
| --- | --------- | ----------------------------------------------- | ------------------------------------------- |
| 6   | `runUser` | [`trader/user.go`](../../../cmd/trader/user.go) | Create, set password, disable/enable, list. |

**UI**

| #   | Function | File                                                | What                                                                                                                       |
| --- | -------- | --------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| 7   |          | [`core/auth/`](../../../web/src/app/core/auth/)     | `auth.service.ts` (login/me/logout), `auth.interceptor.ts` (any 401 → `/login?returnUrl=<current page>`), `auth.guard.ts`. |
| 8   |          | [`pages/login/`](../../../web/src/app/pages/login/) | The login page.                                                                                                            |

## Data

- Reads `users`; inserts, reads and deletes `user_sessions` (token hash only).
- Queries: `internal/db/queries/users.sql`. No NATS.

## Config

- `APP_ENV`: `prod` sets the cookie's Secure flag.

## Gaps

- Users are managed only from the CLI: no sign-up, password reset or user admin in the UI.
- No login rate limiting.
