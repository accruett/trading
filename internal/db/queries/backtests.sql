-- name: CreateBacktest :one
INSERT INTO backtests (strategy, params, instrument_ids, from_date, to_date, amount_per_trade_paise, slippage_bps)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: ListBacktests :many
-- Newest first, for the UI.
SELECT * FROM backtests ORDER BY id DESC;

-- name: GetBacktest :one
SELECT * FROM backtests WHERE id = $1;

-- name: UpdateBacktest :one
-- Replaces every setting. The caller deletes the trades of the old ones.
UPDATE backtests
SET strategy = $2, params = $3, instrument_ids = $4, from_date = $5, to_date = $6,
  amount_per_trade_paise = $7, slippage_bps = $8
WHERE id = $1
RETURNING *;

-- name: DeleteBacktest :execrows
-- 0 rows means there is no such backtest.
DELETE FROM backtests WHERE id = $1;

-- name: InsertBacktestTrades :copyfrom
INSERT INTO backtest_trades (backtest_id, instrument_id, side, entered_at, entry_price_paise, entry_reason,
  exited_at, exit_price_paise, exit_reason, quantity)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: DeleteBacktestTrades :exec
DELETE FROM backtest_trades WHERE backtest_id = $1;

-- name: ListBacktestTrades :many
-- By entry time, with each instrument's segment and symbol, for the UI.
SELECT t.id, i.segment, i.tradingsymbol, t.side, t.entered_at, t.entry_price_paise, t.entry_reason,
  t.exited_at, t.exit_price_paise, t.exit_reason, t.quantity
FROM backtest_trades t
JOIN instruments i ON i.id = t.instrument_id
WHERE t.backtest_id = $1
ORDER BY t.entered_at, i.tradingsymbol, i.segment, t.id;
