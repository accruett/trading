-- +goose Up
-- The newest candle the history sync stored from the broker, per instrument
-- and timeframe. The next history sync starts here, not at the newest candle:
-- live ticks also write candles, so a newer one does not mean the days before
-- it were synced. No row = never synced: fetch the full look-back.
CREATE TABLE candle_syncs (
  instrument_id bigint      NOT NULL REFERENCES instruments (id),
  timeframe     text        NOT NULL,  -- 1m, 5m, 15m, 1h, 1d (validated in Go)
  synced_to     timestamptz NOT NULL,  -- that candle's start_at
  PRIMARY KEY (instrument_id, timeframe)
);

-- +goose Down
DROP TABLE candle_syncs;
