-- +goose Up
-- One row per paper or live run of a strategy. The settings never change after
-- it is created, so its trades always belong to them: to change one, stop the
-- run and create a new one.
CREATE TABLE strategy_runs (
  id                     bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  strategy               text        NOT NULL,  -- name in the strategy registry (validated in Go)
  mode                   text        NOT NULL,  -- paper (simulated fills) or live (real orders)
  params                 jsonb       NOT NULL,  -- the strategy's own settings (validated in Go)
  instrument_ids         bigint[]    NOT NULL,  -- instruments.id, chosen from the universe
  -- Money put into each trade: it buys as many whole shares as this pays for.
  amount_per_trade_paise bigint      NOT NULL,
  -- How much worse than the market price each paper fill is, in basis points:
  -- 5 is 0.05%. NULL for live, where fills have real prices.
  slippage_bps           bigint,
  stopped_at             timestamptz,           -- NULL while the engine should run it
  -- Written by the run's own goroutine in engine; NULL until its first beat.
  last_heartbeat_at      timestamptz,
  created_at             timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE strategy_runs;
