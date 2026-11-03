-- Every query filters by user_id through broker_accounts; callers take it from the session.

-- name: UpsertBrokerSession :execrows
-- 0 rows: no account for that broker, or its api_key changed since login started.
INSERT INTO broker_sessions (broker_account_id, api_key, account_id, account_name, access_token_enc, expires_at)
SELECT a.id, a.api_key, @account_id::text, @account_name::text, @access_token_enc::bytea, @expires_at::timestamptz
FROM broker_accounts a
WHERE a.user_id = @user_id AND a.broker = @broker AND a.api_key = @api_key
ON CONFLICT (broker_account_id) DO UPDATE
SET api_key = EXCLUDED.api_key, account_id = EXCLUDED.account_id,
    account_name = EXCLUDED.account_name, access_token_enc = EXCLUDED.access_token_enc,
    expires_at = EXCLUDED.expires_at, created_at = now();

-- name: ListBrokerSessionStatus :many
-- One row per saved account; s.* columns are NULL when not connected.
-- stale: the session was issued for an API key the account no longer has.
SELECT a.broker, s.account_id, s.account_name, s.expires_at,
       COALESCE(s.api_key <> a.api_key, false)::boolean AS stale
FROM broker_accounts a
LEFT JOIN broker_sessions s ON s.broker_account_id = a.id
WHERE a.user_id = @user_id
ORDER BY a.broker;

-- name: DeleteBrokerSession :one
-- Returns the deleted row so the caller can revoke the token at the broker.
DELETE FROM broker_sessions s
USING broker_accounts a
WHERE s.broker_account_id = a.id AND a.user_id = @user_id AND a.broker = @broker
RETURNING s.api_key, s.access_token_enc, s.expires_at;
