-- name: UpsertInstruments :batchone
-- Finds or creates the platform row by its natural key and returns its id,
-- the same id on every sync. Only fields that can change for the same
-- contract are updated (NSE revises lot sizes). old_symbol is the row's
-- tradingsymbol before this upsert, empty for a new row (the WITH sees the
-- table as it was before the INSERT).
WITH old AS (
  SELECT tradingsymbol FROM instruments
  WHERE segment = $1 AND exchange_token = $2 AND expiry IS NOT DISTINCT FROM $3
)
INSERT INTO instruments (segment, exchange_token, expiry, tradingsymbol, name,
  instrument_type, strike_paise, tick_size_paise, lot_size)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (segment, exchange_token, expiry) DO UPDATE
SET tradingsymbol = EXCLUDED.tradingsymbol,
  name            = EXCLUDED.name,
  tick_size_paise = EXCLUDED.tick_size_paise,
  lot_size        = EXCLUDED.lot_size
RETURNING id, COALESCE((SELECT tradingsymbol FROM old), '')::text AS old_symbol;

-- name: DeleteBrokerInstruments :exec
DELETE FROM broker_instruments WHERE broker = $1;

-- name: InsertBrokerInstruments :copyfrom
INSERT INTO broker_instruments (broker, broker_token, instrument_id, broker_symbol)
VALUES ($1, $2, $3, $4);

-- name: ListBrokerInstruments :many
SELECT broker_token, instrument_id
FROM broker_instruments
WHERE broker = $1;

-- name: InstrumentIDsByKey :many
-- Ids of cash and index instruments by "<segment>:<tradingsymbol>" keys,
-- e.g. NSE_EQ:RELIANCE, among those the broker lists today: rows are never
-- deleted, so an old row can share a reused symbol, but only the current one
-- has a broker_instruments mapping. Keys with no row are left out.
SELECT i.id FROM instruments i
JOIN broker_instruments b ON b.instrument_id = i.id AND b.broker = @broker
WHERE i.expiry IS NULL AND i.segment || ':' || i.tradingsymbol = ANY(@keys::text[])
ORDER BY i.id;

-- name: InstrumentSymbols :many
-- Display symbol and segment of each id, for the quotes API. Ids with no row
-- are left out.
SELECT id, segment, tradingsymbol FROM instruments
WHERE id = ANY(@ids::bigint[]);
