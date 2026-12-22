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

-- name: InsertBacktestEntries :copyfrom
INSERT INTO backtest_entries (backtest_id, instrument_id, side, entered_at, price_paise, reason)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: DeleteBacktestEntries :exec
DELETE FROM backtest_entries WHERE backtest_id = $1;

-- name: ListBacktestEntries :many
-- Oldest first, with each instrument's segment and symbol, for the UI.
SELECT e.id, i.segment, i.tradingsymbol, e.side, e.entered_at, e.price_paise, e.reason
FROM backtest_entries e
JOIN instruments i ON i.id = e.instrument_id
WHERE e.backtest_id = $1
ORDER BY e.entered_at, i.tradingsymbol, i.segment, e.id;
