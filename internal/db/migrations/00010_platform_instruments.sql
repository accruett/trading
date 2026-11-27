-- +goose Up
-- The old instruments table was replaced on every sync and nothing references
-- it; the next sync refills the new tables.
DROP TABLE instruments;

-- One row per real contract, with our own id. Ids never change and rows are
-- never deleted (candles and later orders reference them); a sync upserts on
-- the natural key. Tradable today = has a broker_instruments row.
CREATE TABLE instruments (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  segment         text   NOT NULL,  -- platform: NSE_EQ, NSE_FO, BSE_EQ, BSE_FO, NSE_INDEX, BSE_INDEX
  exchange_token  bigint NOT NULL,
  expiry          date,             -- NULL for cash/index
  tradingsymbol   text   NOT NULL,  -- display only, never a match key
  name            text   NOT NULL DEFAULT '',
  instrument_type text   NOT NULL,  -- EQ, FUT, CE, PE (Kite lists indices as EQ: tell them apart by segment)
  strike_paise    bigint NOT NULL DEFAULT 0,
  tick_size_paise bigint NOT NULL,
  lot_size        bigint NOT NULL,
  UNIQUE NULLS NOT DISTINCT (segment, exchange_token, expiry)
);

-- Each broker's token for a platform instrument, rebuilt from that broker's
-- dump on every sync.
CREATE TABLE broker_instruments (
  broker        text   NOT NULL,  -- same names as broker_accounts ("zerodha")
  broker_token  text   NOT NULL,  -- formats differ per broker
  instrument_id bigint NOT NULL REFERENCES instruments (id),
  broker_symbol text   NOT NULL,
  PRIMARY KEY (broker, broker_token),
  UNIQUE (broker, instrument_id)
);

-- +goose Down
DROP TABLE broker_instruments;
DROP TABLE instruments;
CREATE TABLE instruments (
  instrument_token bigint      PRIMARY KEY,
  exchange_token   bigint      NOT NULL,
  exchange         text        NOT NULL,
  tradingsymbol    text        NOT NULL,
  name             text        NOT NULL DEFAULT '',
  segment          text        NOT NULL,
  instrument_type  text        NOT NULL,
  expiry           date,
  strike_paise     bigint      NOT NULL DEFAULT 0,
  tick_size_paise  bigint      NOT NULL,
  lot_size         bigint      NOT NULL,
  synced_at        timestamptz NOT NULL DEFAULT now(),
  UNIQUE (exchange, tradingsymbol)
);
