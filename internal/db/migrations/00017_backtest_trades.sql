-- +goose Up
-- The trades of a backtest's last finished run; running it again replaces them.
-- One row is a position from entry to exit. The exit columns are NULL when it
-- was still open at the end of the run.
CREATE TABLE backtest_trades (
  id                bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  backtest_id       bigint      NOT NULL REFERENCES backtests (id) ON DELETE CASCADE,
  instrument_id     bigint      NOT NULL REFERENCES instruments (id),
  side              text        NOT NULL,  -- long or short
  entered_at        timestamptz NOT NULL,  -- start of the 1m candle it filled at
  entry_price_paise bigint      NOT NULL,  -- that candle's open
  entry_reason      text        NOT NULL,  -- the strategy's own words
  exited_at         timestamptz,           -- filled the same way as the entry
  exit_price_paise  bigint,
  exit_reason       text
);
CREATE INDEX backtest_trades_backtest_id_idx ON backtest_trades (backtest_id);

-- +goose Down
DROP TABLE backtest_trades;
