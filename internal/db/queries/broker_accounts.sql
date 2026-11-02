-- Every query filters by user_id, which callers take from the session.

-- name: UpsertBrokerAccount :exec
INSERT INTO broker_accounts (user_id, broker, api_key, api_secret_enc)
VALUES (@user_id, @broker, @api_key, @api_secret_enc)
ON CONFLICT (user_id, broker) DO UPDATE
SET api_key        = EXCLUDED.api_key,
    api_secret_enc = EXCLUDED.api_secret_enc,
    updated_at     = now();

-- name: GetBrokerAccount :one
SELECT broker, api_key, api_secret_enc
FROM broker_accounts
WHERE user_id = @user_id AND broker = @broker;

-- name: ListBrokerAccounts :many
SELECT broker, api_key, updated_at
FROM broker_accounts
WHERE user_id = @user_id
ORDER BY broker;

-- name: DeleteBrokerAccount :execrows
DELETE FROM broker_accounts
WHERE user_id = @user_id AND broker = @broker;
