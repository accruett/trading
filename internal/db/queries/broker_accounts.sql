-- Every query filters by user_id, which callers take from the session, except
-- the market-data ones: that choice is app-wide.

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
SELECT broker, api_key, market_data, updated_at
FROM broker_accounts
WHERE user_id = @user_id
ORDER BY broker;

-- name: DeleteBrokerAccount :execrows
DELETE FROM broker_accounts
WHERE user_id = @user_id AND broker = @broker;

-- name: ClaimMarketDataAccount :exec
-- Flags the account when no account is flagged yet. Two concurrent claims can
-- both see none; the loser gets a unique violation on the partial index.
UPDATE broker_accounts a SET market_data = true
WHERE a.user_id = @user_id AND a.broker = @broker
  AND NOT EXISTS (SELECT 1 FROM broker_accounts f WHERE f.market_data);

-- name: ClearMarketDataAccount :exec
UPDATE broker_accounts SET market_data = false WHERE market_data;

-- name: SetMarketDataAccount :execrows
-- 0 rows: the user has no account for that broker.
UPDATE broker_accounts SET market_data = true
WHERE user_id = @user_id AND broker = @broker;

-- name: GetMarketDataUserID :one
SELECT user_id FROM broker_accounts WHERE market_data AND broker = @broker;
