-- +goose Up
-- Today's tradable instruments from the broker, replaced on each sync by marketd.
CREATE TABLE instruments (
  instrument_token bigint      PRIMARY KEY,           -- Kite id; used by the ticker websocket
  exchange_token   bigint      NOT NULL,
  exchange         text        NOT NULL,              -- NSE, BSE, NFO, BFO (validated in Go)
  tradingsymbol    text        NOT NULL,
  name             text        NOT NULL DEFAULT '',
  segment          text        NOT NULL,
  instrument_type  text        NOT NULL,              -- EQ, FUT, CE, PE, INDEX
  expiry           date,                              -- NULL for cash/index
  strike_paise     bigint      NOT NULL DEFAULT 0,
  tick_size_paise  bigint      NOT NULL,
  lot_size         bigint      NOT NULL,
  synced_at        timestamptz NOT NULL DEFAULT now(),
  UNIQUE (exchange, tradingsymbol)
);
-- +goose Down
DROP TABLE instruments;
