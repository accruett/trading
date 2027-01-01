-- name: CreateStrategyRun :one
INSERT INTO strategy_runs (strategy, mode, params, instrument_ids, amount_per_trade_paise, slippage_bps,
  max_trades_per_day, max_total_amount_paise)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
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
-- Opens a trade. No row comes back if the run is stopped, or already has an
-- open one for the instrument.
INSERT INTO strategy_run_trades (strategy_run_id, instrument_id, side, quantity, signal_at,
  entered_at, entry_price_paise, entry_reason, stop_paise)
SELECT r.id, @instrument_id::bigint, @side::text, @quantity::bigint, @signal_at::timestamptz,
  @entered_at::timestamptz, @entry_price_paise::bigint, @entry_reason::text, @stop_paise::bigint
FROM strategy_runs r
WHERE r.id = @strategy_run_id AND r.stopped_at IS NULL
ON CONFLICT (strategy_run_id, instrument_id) WHERE exited_at IS NULL DO NOTHING
RETURNING *;

-- name: CloseStrategyRunTrade :one
-- Closes a trade. No row comes back if it is closed already, or its run is
-- stopped: the open trades of a stopped run stay open.
UPDATE strategy_run_trades t
SET exited_at = @exited_at::timestamptz, exit_price_paise = @exit_price_paise::bigint,
  exit_reason = @exit_reason::text
FROM strategy_runs r
WHERE t.id = @id AND t.exited_at IS NULL AND r.id = t.strategy_run_id AND r.stopped_at IS NULL
RETURNING t.*;

-- name: ListCurrentStrategyRunTrades :many
-- The trades a run's strategy gets to see, oldest first: the open ones, and
-- those closed since the given time.
SELECT * FROM strategy_run_trades
WHERE strategy_run_id = @strategy_run_id
  AND (exited_at IS NULL OR exited_at >= @closed_since::timestamptz)
ORDER BY id;

-- name: ListStrategyRunTrades :many
-- Every trade of a run, newest first, with each instrument's segment and
-- symbol, for the UI.
SELECT t.id, i.segment, i.tradingsymbol, t.side, t.quantity, t.signal_at, t.entered_at,
  t.entry_price_paise, t.entry_reason, t.stop_paise, t.exited_at, t.exit_price_paise, t.exit_reason
FROM strategy_run_trades t
JOIN instruments i ON i.id = t.instrument_id
WHERE t.strategy_run_id = $1
ORDER BY t.id DESC;
