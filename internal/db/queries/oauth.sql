-- name: CreateOAuthCode :exec
-- The code lives 1 minute; the database clock sets it, like created_at.
INSERT INTO oauth_codes (code_hash, client_id, user_id, redirect_uri, code_challenge, expires_at)
VALUES ($1, $2, $3, $4, $5, now() + interval '1 minute');
