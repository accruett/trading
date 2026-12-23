-- +goose Up
-- What the history sync stored from the broker, per instrument and timeframe.
-- The next history sync starts at synced_to, not at the newest candle:
-- live ticks also write candles, so a newer one does not mean the days before
-- it were synced. No row = never synced: fetch the full look-back.
CREATE TABLE candle_syncs (
  instrument_id bigint      NOT NULL REFERENCES instruments (id),
  timeframe     text        NOT NULL,  -- 1m, 5m, 15m, 1h, 1d (validated in Go)
  synced_from   timestamptz NOT NULL,  -- from where it has fetched, so an earlier history_from is noticed
  synced_to     timestamptz NOT NULL,  -- start_at of the newest candle it stored
  PRIMARY KEY (instrument_id, timeframe)
);

-- +goose Down
DROP TABLE candle_syncs;
