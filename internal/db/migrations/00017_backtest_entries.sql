-- +goose Up
-- The entries of a backtest's last finished run; running it again replaces them.
CREATE TABLE backtest_entries (
  id            bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  backtest_id   bigint      NOT NULL REFERENCES backtests (id) ON DELETE CASCADE,
  instrument_id bigint      NOT NULL REFERENCES instruments (id),
  side          text        NOT NULL,  -- long or short
  entered_at    timestamptz NOT NULL,  -- when the strategy gave the signal
  price_paise   bigint      NOT NULL,  -- the instrument's last price at entered_at
  reason        text        NOT NULL   -- the strategy's own words
);
CREATE INDEX backtest_entries_backtest_id_idx ON backtest_entries (backtest_id);

-- +goose Down
DROP TABLE backtest_entries;
