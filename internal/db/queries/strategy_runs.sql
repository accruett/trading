-- name: CreateStrategyRun :one
INSERT INTO strategy_runs (strategy, mode, params, instrument_ids, amount_per_trade_paise, slippage_bps)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: ListStrategyRuns :many
-- Newest first, for the UI.
SELECT * FROM strategy_runs ORDER BY id DESC;

-- name: ListActiveStrategyRuns :many
-- The runs the engine should be running, oldest first.
SELECT * FROM strategy_runs WHERE stopped_at IS NULL ORDER BY id;

-- name: GetStrategyRun :one
SELECT * FROM strategy_runs WHERE id = $1;

-- name: StopStrategyRun :execrows
-- 0 rows means there is no such run, or it was already stopped.
UPDATE strategy_runs SET stopped_at = now() WHERE id = $1 AND stopped_at IS NULL;

-- name: BeatStrategyRun :execrows
-- Says the run is alive. 0 rows means it was stopped, so it must end.
UPDATE strategy_runs SET last_heartbeat_at = now() WHERE id = $1 AND stopped_at IS NULL;

-- name: CreateStrategyRunTrade :one
-- Opens a trade. No row comes back if the run already has an open one for the instrument.
INSERT INTO strategy_run_trades (strategy_run_id, instrument_id, side, quantity, signal_at,
  entered_at, entry_price_paise, entry_reason, stop_paise)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (strategy_run_id, instrument_id) WHERE exited_at IS NULL DO NOTHING
RETURNING *;

-- name: ListCurrentStrategyRunTrades :many
-- The trades a run's strategy gets to see, oldest first: the open ones, and
-- those closed since the given time.
SELECT * FROM strategy_run_trades
WHERE strategy_run_id = @strategy_run_id
  AND (exited_at IS NULL OR exited_at >= @closed_since::timestamptz)
ORDER BY id;
