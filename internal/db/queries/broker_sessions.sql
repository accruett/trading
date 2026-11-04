-- Every query filters by user_id through broker_accounts; callers take it from the session.

-- name: UpsertBrokerSession :execrows
-- 0 rows: the user has no account for that broker.
INSERT INTO broker_sessions (broker_account_id, account_id, account_name, access_token_enc, expires_at)
SELECT a.id, @account_id::text, @account_name::text, @access_token_enc::bytea, @expires_at::timestamptz
FROM broker_accounts a
WHERE a.user_id = @user_id AND a.broker = @broker
ON CONFLICT (broker_account_id) DO UPDATE
SET account_id = EXCLUDED.account_id,
    account_name = EXCLUDED.account_name, access_token_enc = EXCLUDED.access_token_enc,
    expires_at = EXCLUDED.expires_at, created_at = now();

-- name: ListBrokerSessionStatus :many
-- One row per saved account; s.* columns are NULL when not connected.
SELECT a.broker, s.account_id, s.account_name, s.expires_at
FROM broker_accounts a
LEFT JOIN broker_sessions s ON s.broker_account_id = a.id
WHERE a.user_id = @user_id
ORDER BY a.broker;

-- name: DeleteBrokerSession :one
-- Returns the deleted row so the caller can revoke the token at the broker.
DELETE FROM broker_sessions s
USING broker_accounts a
WHERE s.broker_account_id = a.id AND a.user_id = @user_id AND a.broker = @broker
RETURNING s.access_token_enc, s.expires_at;

-- name: GetBrokerSession :one
SELECT s.account_id, s.account_name, s.access_token_enc, s.expires_at
FROM broker_sessions s
JOIN broker_accounts a ON a.id = s.broker_account_id
WHERE a.user_id = @user_id AND a.broker = @broker;
