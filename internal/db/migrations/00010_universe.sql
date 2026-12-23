-- +goose Up
-- The universe: the instruments the app works with, chosen by an admin in
-- the UI. marketd streams ticks and syncs candle history for these, and
-- strategies will choose only from them. App-wide, not per user.
CREATE TABLE universe_instruments (
  instrument_id bigint      PRIMARY KEY REFERENCES instruments (id),
  added_at      timestamptz NOT NULL DEFAULT now(),
  -- The day its candles should go back to, chosen in the UI; NULL means each
  -- timeframe's default look-back.
  history_from  date
);

-- +goose Down
DROP TABLE universe_instruments;
