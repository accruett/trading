-- +goose Up
-- The day an instrument's candles should go back to, chosen in the UI; NULL
-- means each timeframe's default look-back.
ALTER TABLE universe_instruments ADD COLUMN history_from date;

-- From where the history sync has fetched, so an earlier history_from is
-- noticed. Unknown for rows from before this, so they count as from now.
ALTER TABLE candle_syncs ADD COLUMN synced_from timestamptz NOT NULL DEFAULT now();
ALTER TABLE candle_syncs ALTER COLUMN synced_from DROP DEFAULT;

-- +goose Down
ALTER TABLE candle_syncs DROP COLUMN synced_from;
ALTER TABLE universe_instruments DROP COLUMN history_from;
