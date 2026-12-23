-- +goose Up
-- One row per backtest a user set up: which strategy, with which settings,
-- over which days. Changing one deletes its trades, so the saved trades always
-- belong to the settings shown.
CREATE TABLE backtests (
  id                     bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  strategy               text        NOT NULL,  -- name in the strategy registry (validated in Go)
  params                 jsonb       NOT NULL,  -- the strategy's own settings (validated in Go)
  instrument_ids         bigint[]    NOT NULL,  -- instruments.id, chosen from the universe
  from_date              date        NOT NULL,  -- first trading day, IST
  to_date                date        NOT NULL,  -- last trading day, IST, included
  -- Money put into each trade: it buys as many whole shares as this pays for.
  amount_per_trade_paise bigint      NOT NULL,
  -- How much worse than the market price each fill is, in basis points: 5 is
  -- 0.05%. The prices in backtest_trades include it.
  slippage_bps           bigint      NOT NULL,
  created_at             timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE backtests;
