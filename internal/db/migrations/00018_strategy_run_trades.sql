-- +goose Up
-- The trades of a strategy run, paper or live. One row is a position from entry
-- to exit; the exit columns are NULL while it is open.
CREATE TABLE strategy_run_trades (
  id                bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  strategy_run_id   bigint      NOT NULL REFERENCES strategy_runs (id),
  instrument_id     bigint      NOT NULL REFERENCES instruments (id),
  side              text        NOT NULL,  -- long or short
  quantity          bigint      NOT NULL,  -- whole shares
  -- When the strategy gave the entry signal. A live order fills later, maybe
  -- in the next candle.
  signal_at         timestamptz NOT NULL,
  entered_at        timestamptz NOT NULL,  -- when the entry filled
  entry_price_paise bigint      NOT NULL,  -- slippage included
  entry_reason      text        NOT NULL,  -- the strategy's own words
  stop_paise        bigint      NOT NULL,  -- protective stop from the signal; 0 means none
  exited_at         timestamptz,
  exit_price_paise  bigint,
  exit_reason       text
);
-- A run has at most one open trade per instrument: an exit signal names only
-- the instrument.
CREATE UNIQUE INDEX strategy_run_trades_open_idx
  ON strategy_run_trades (strategy_run_id, instrument_id) WHERE exited_at IS NULL;

-- +goose Down
DROP TABLE strategy_run_trades;
