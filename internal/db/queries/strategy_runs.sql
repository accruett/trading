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
