# Login and an authenticated request

**Trigger:** `POST /api/v1/auth/login` from the login page, then every API call.
**Runs in:** trader.

Server-side sessions: login stores a random token's hash in `user_sessions`
and sets the token as an HttpOnly cookie. `RequireUser` looks the session up
on every request; handlers get the user from `auth.CurrentUser(c)`. A database
error is a 500, not a 401, so the UI keeps its user. State-changing requests
also pass a cross-origin check. Login is rate limited per client IP, in
memory: 5 attempts at once, then one every 12 s; over that it answers 429.
Users are created from the CLI; there is no sign-up.

```mermaid
sequenceDiagram
  participant B as Browser
  participant A as user/auth
  participant D as Postgres
  B->>A: POST /api/v1/auth/login (email, password)
  A->>D: load user, check bcrypt hash
  A->>D: insert user_sessions (token hash)
  A-->>B: Set-Cookie session (HttpOnly)
  B->>A: GET /api/v1/... + cookie
  A->>D: unexpired session, enabled user
  A-->>B: handler runs as that user
```

## Code path

1. `cmd/trader`: `registerRoutes()`: `/api/v1` gets `auth.CrossOrigin()`; the `authed` group gets `auth.RequireUser`, and every other feature hangs off it.
2. `auth` handler `login` (behind `loginLimiter`), `logout`, `me`.
3. `auth.RequireUser`: cookie → token hash → `GetSessionUser`.
4. `cmd/trader`: `scheduleJobs()` → `auth.ScheduleCleanup` deletes expired sessions daily.
5. `cmd/trader`: `trader user ...` creates users, sets passwords, disables them.
6. UI `core/auth` (service, interceptor: any 401 → login, guard) and `pages/login`.

## Data

Tables `users`, `user_sessions`.

## Gaps

- Users are managed only from the CLI: no password reset or user admin in the UI.
