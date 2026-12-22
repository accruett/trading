-- +goose Up
-- The trades of a backtest's last finished run; running it again replaces them.
-- One row is a position from entry to exit. The exit columns are NULL when it
-- was still open at the end of the run. Replaces backtest_entries, whose rows
-- are not kept: running the backtest again gives them.
DROP TABLE backtest_entries;
CREATE TABLE backtest_trades (
  id                bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  backtest_id       bigint      NOT NULL REFERENCES backtests (id) ON DELETE CASCADE,
  instrument_id     bigint      NOT NULL REFERENCES instruments (id),
  side              text        NOT NULL,  -- long or short
  entered_at        timestamptz NOT NULL,  -- when the strategy gave the signal
  entry_price_paise bigint      NOT NULL,  -- the instrument's last price at entered_at
  entry_reason      text        NOT NULL,  -- the strategy's own words
  exited_at         timestamptz,
  exit_price_paise  bigint,
  exit_reason       text
);
CREATE INDEX backtest_trades_backtest_id_idx ON backtest_trades (backtest_id);

-- +goose Down
DROP TABLE backtest_trades;
CREATE TABLE backtest_entries (
  id            bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  backtest_id   bigint      NOT NULL REFERENCES backtests (id) ON DELETE CASCADE,
  instrument_id bigint      NOT NULL REFERENCES instruments (id),
  side          text        NOT NULL,
  entered_at    timestamptz NOT NULL,
  price_paise   bigint      NOT NULL,
  reason        text        NOT NULL
);
CREATE INDEX backtest_entries_backtest_id_idx ON backtest_entries (backtest_id);
