-- +goose Up
-- How much worse than the market price each fill of a backtest is, in basis
-- points: 5 is 0.05%. The prices in backtest_trades include it. Backtests saved
-- before this ran without any, so they get 0; new ones always say their own, so
-- the default is dropped again.
ALTER TABLE backtests ADD COLUMN slippage_bps bigint NOT NULL DEFAULT 0;
ALTER TABLE backtests ALTER COLUMN slippage_bps DROP DEFAULT;

-- +goose Down
ALTER TABLE backtests DROP COLUMN slippage_bps;
