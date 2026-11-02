-- name: CreateUser :one
INSERT INTO users (email, name, password_hash) VALUES ($1, $2, $3)
RETURNING id;

-- name: GetUserByEmail :one
SELECT id, email, name, password_hash, disabled_at, created_at, updated_at
FROM users WHERE email = $1;

-- name: ListUsers :many
SELECT id, email, name, disabled_at, created_at
FROM users ORDER BY id;

-- name: SetUserPassword :exec
UPDATE users SET password_hash = $2, updated_at = now() WHERE id = $1;

-- name: SetUserDisabled :exec
UPDATE users
SET disabled_at = CASE WHEN @disabled::boolean THEN COALESCE(disabled_at, now()) ELSE NULL END,
    updated_at  = now()
WHERE id = @id;

-- name: CreateUserSession :exec
INSERT INTO user_sessions (token_hash, user_id, expires_at, ip, user_agent)
VALUES ($1, $2, $3, $4, $5);

-- name: DeleteUserSession :exec
DELETE FROM user_sessions WHERE token_hash = $1;

-- name: DeleteUserSessionsForUser :exec
DELETE FROM user_sessions WHERE user_id = $1;

-- name: DeleteExpiredUserSessions :execrows
DELETE FROM user_sessions WHERE expires_at <= now();

-- name: GetSessionUser :one
SELECT u.id, u.email, u.name
FROM user_sessions s JOIN users u ON u.id = s.user_id
WHERE s.token_hash = $1 AND s.expires_at > now() AND u.disabled_at IS NULL;
