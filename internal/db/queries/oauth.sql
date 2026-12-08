-- name: CreateOAuthCode :exec
-- The code lives 1 minute; the database clock sets it, like created_at.
INSERT INTO oauth_codes (code_hash, client_id, user_id, redirect_uri, code_challenge, expires_at)
VALUES ($1, $2, $3, $4, $5, now() + interval '1 minute');

-- name: TakeOAuthCode :one
-- Deletes and returns the code in one step, so it works once even when two
-- requests race. live is checked against the database clock.
DELETE FROM oauth_codes WHERE code_hash = $1
RETURNING client_id, user_id, redirect_uri, code_challenge, (expires_at > now())::boolean AS live;

-- name: UpsertOAuthTokens :exec
-- A new approval replaces the user's tokens for that client. The lifetimes
-- (1 hour, 1 week) match accessTTL and the docs.
INSERT INTO oauth_tokens (user_id, client_id, access_hash, refresh_hash, access_expires_at, refresh_expires_at)
VALUES ($1, $2, $3, $4, now() + interval '1 hour', now() + interval '7 days')
ON CONFLICT (user_id, client_id) DO UPDATE SET
  access_hash        = EXCLUDED.access_hash,
  refresh_hash       = EXCLUDED.refresh_hash,
  prev_refresh_hash  = NULL,
  access_expires_at  = EXCLUDED.access_expires_at,
  refresh_expires_at = EXCLUDED.refresh_expires_at,
  created_at         = now(),
  refreshed_at       = now();

-- name: RotateOAuthTokens :one
-- Replaces both hashes in place and keeps the old refresh hash, in one
-- statement: of two requests with the same token, only one matches.
UPDATE oauth_tokens SET
  prev_refresh_hash  = refresh_hash,
  refresh_hash       = @new_refresh_hash,
  access_hash        = @new_access_hash,
  access_expires_at  = now() + interval '1 hour',
  refresh_expires_at = now() + interval '7 days',
  refreshed_at       = now()
WHERE refresh_hash = @refresh_hash AND client_id = @client_id AND refresh_expires_at > now()
RETURNING user_id;

-- name: DeleteOAuthTokensByPrevRefresh :execrows
-- A replaced refresh token came back: someone else has a copy. Revoke all.
-- Not within 10 s of the rotation: that is the same client sending two
-- refreshes at once (its other request got the new pair).
DELETE FROM oauth_tokens
WHERE prev_refresh_hash = $1 AND refreshed_at < now() - interval '10 seconds';

-- name: GetOAuthAccessUser :one
-- The user behind an access token: unexpired, and the user not disabled.
SELECT t.user_id, t.access_expires_at
FROM oauth_tokens t JOIN users u ON u.id = t.user_id
WHERE t.access_hash = $1 AND t.access_expires_at > now() AND u.disabled_at IS NULL;

-- name: DeleteOAuthForUser :exec
-- Disconnects all of the user's clients. Pending codes too: one could still
-- be swapped for new tokens.
WITH codes AS (DELETE FROM oauth_codes WHERE oauth_codes.user_id = @user_id)
DELETE FROM oauth_tokens WHERE oauth_tokens.user_id = @user_id;

-- name: DeleteExpiredOAuth :exec
-- A token row lives as long as its refresh token; the access token is shorter.
WITH codes AS (DELETE FROM oauth_codes WHERE oauth_codes.expires_at <= now())
DELETE FROM oauth_tokens WHERE oauth_tokens.refresh_expires_at <= now();

-- name: ListOAuthConnections :many
-- The clients that can still use or refresh the user's tokens.
SELECT client_id, created_at
FROM oauth_tokens
WHERE user_id = $1 AND refresh_expires_at > now()
ORDER BY client_id;

-- name: DeleteOAuthConnection :exec
-- Like DeleteOAuthForUser, for one client.
WITH codes AS (
  DELETE FROM oauth_codes WHERE oauth_codes.user_id = @user_id AND oauth_codes.client_id = @client_id
)
DELETE FROM oauth_tokens WHERE oauth_tokens.user_id = @user_id AND oauth_tokens.client_id = @client_id;
