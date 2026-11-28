-- +goose Up
-- Candles were keyed by Kite's instrument_token; dev data only, dropped.
DROP TABLE candles;
CREATE TABLE candles (
  instrument_id bigint      NOT NULL REFERENCES instruments (id),  -- ids never change or get deleted
  timeframe     text        NOT NULL,
  start_at      timestamptz NOT NULL,
  open_paise    bigint      NOT NULL,
  high_paise    bigint      NOT NULL,
  low_paise     bigint      NOT NULL,
  close_paise   bigint      NOT NULL,
  volume        bigint      NOT NULL,
  PRIMARY KEY (instrument_id, timeframe, start_at)
);
SELECT create_hypertable('candles', by_range('start_at', INTERVAL '7 days'));

-- +goose Down
DROP TABLE candles;
CREATE TABLE candles (
  instrument_token bigint      NOT NULL,
  timeframe        text        NOT NULL,
  start_at         timestamptz NOT NULL,
  open_paise       bigint      NOT NULL,
  high_paise       bigint      NOT NULL,
  low_paise        bigint      NOT NULL,
  close_paise      bigint      NOT NULL,
  volume           bigint      NOT NULL,
  PRIMARY KEY (instrument_token, timeframe, start_at)
);
SELECT create_hypertable('candles', by_range('start_at', INTERVAL '7 days'));
