-- +goose Up
CREATE TABLE candles (
  instrument_token bigint      NOT NULL,              -- instruments is replaced on each sync
  timeframe        text        NOT NULL,              -- 1m, 5m, 15m, 1h, 1d (validated in Go)
  start_at         timestamptz NOT NULL,              -- bar open time, UTC
  open_paise       bigint      NOT NULL,
  high_paise       bigint      NOT NULL,
  low_paise        bigint      NOT NULL,
  close_paise      bigint      NOT NULL,
  volume           bigint      NOT NULL,
  PRIMARY KEY (instrument_token, timeframe, start_at)
);
SELECT create_hypertable('candles', by_range('start_at', INTERVAL '7 days'));

-- +goose Down
DROP TABLE candles;
