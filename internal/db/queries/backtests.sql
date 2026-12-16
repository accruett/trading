-- name: CreateBacktest :one
INSERT INTO backtests (strategy, params, instrument_ids, from_date, to_date)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: ListBacktests :many
-- Newest first, for the UI.
SELECT * FROM backtests ORDER BY id DESC;

-- name: GetBacktest :one
SELECT * FROM backtests WHERE id = $1;

-- name: DeleteBacktest :execrows
-- 0 rows means there is no such backtest.
DELETE FROM backtests WHERE id = $1;
