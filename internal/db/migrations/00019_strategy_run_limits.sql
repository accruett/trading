-- +goose Up
-- What a run may do at most: engine refuses an entry that would go past either.
ALTER TABLE strategy_runs
  -- Trades it may open in one day, those closed since included.
  ADD COLUMN max_trades_per_day     bigint NOT NULL DEFAULT 10,
  -- Money it may have in open trades at once, at their entry prices.
  ADD COLUMN max_total_amount_paise bigint NOT NULL DEFAULT 50000000;
-- The defaults are only for the runs that exist already. One with a larger
-- amount per trade gets that as its total, so it can still open a trade.
UPDATE strategy_runs SET max_total_amount_paise = amount_per_trade_paise
WHERE amount_per_trade_paise > max_total_amount_paise;
ALTER TABLE strategy_runs
  ALTER COLUMN max_trades_per_day DROP DEFAULT,
  ALTER COLUMN max_total_amount_paise DROP DEFAULT;

-- +goose Down
ALTER TABLE strategy_runs
  DROP COLUMN max_trades_per_day,
  DROP COLUMN max_total_amount_paise;
