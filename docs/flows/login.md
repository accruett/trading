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

1. `cmd/trader/routes.go` → `registerRoutes()`: the `/api/v1` group gets
   `auth.CrossOrigin()`; `auth.RegisterRoutes(api, queries, queries, ...)`; the
   `authed` group gets `auth.RequireUser(queries)` and every other feature hangs off it.
2. `internal/user/auth/handler.go` → `login`: lower-case the email,
   `GetUserByEmail`, `CheckPassword` (`password.go`), refuse disabled users,
   `newToken` (`session.go`), `CreateUserSession`, `setCookie` (`session`,
   7 days, HttpOnly, SameSite=Lax, Secure in prod).
3. `internal/user/auth/middleware.go` → `RequireUser`: cookie → `hashToken` →
   `GetSessionUser` (expired sessions and disabled users filtered in SQL) →
   `c.Set`; handlers read it with `auth.CurrentUser(c)`. A DB error is a 500,
   not a 401, so the UI keeps its user.
4. `handler.go` → `logout` (`DeleteUserSession`, clear cookie), `me`.
5. `internal/user/auth/cleanup.go` → `ScheduleCleanup`, wired in
   `cmd/trader/jobs.go` → `scheduleJobs()`: `DeleteExpiredUserSessions` at 03:00 IST.
6. CLI: `cmd/trader/user.go` → `runUser`: create, set password, disable/enable, list.
7. UI: `web/src/app/core/auth/` (`auth.service.ts` login/me/logout,
   `auth.interceptor.ts`, `auth.guard.ts`), page `web/src/app/pages/login/`.

## Data

- Reads `users`; inserts, reads and deletes `user_sessions` (token hash only).
- Queries: `internal/db/queries/users.sql`. No NATS.

## Config

- `APP_ENV`: `prod` sets the cookie's Secure flag.

## Gaps

- Users are managed only from the CLI: no sign-up, password reset or user admin in the UI.
- No login rate limiting.
