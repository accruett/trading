-- +goose Up
-- How much money a backtest puts into each trade: a trade buys as many whole
-- shares as it pays for. Backtests saved before this get 1,00,000 rupees; new
-- ones always say their own, so the default is dropped again.
ALTER TABLE backtests ADD COLUMN amount_per_trade_paise bigint NOT NULL DEFAULT 10000000;
ALTER TABLE backtests ALTER COLUMN amount_per_trade_paise DROP DEFAULT;

-- Saved trades have no quantity and were filled by older rules; running the
-- backtest again gives them.
DELETE FROM backtest_trades;
ALTER TABLE backtest_trades ADD COLUMN quantity bigint NOT NULL; -- whole shares

-- +goose Down
ALTER TABLE backtest_trades DROP COLUMN quantity;
ALTER TABLE backtests DROP COLUMN amount_per_trade_paise;
