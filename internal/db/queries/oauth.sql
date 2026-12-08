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
