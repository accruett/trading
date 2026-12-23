-- name: ListUniverse :many
-- The universe with each instrument's details, for the UI. listed is false
-- once the broker no longer lists the row (delisted, or a new exchange token
-- gave the symbol a new row): marketd skips it, and the admin re-adds the
-- current one.
SELECT i.id, i.segment, i.tradingsymbol, i.name, i.instrument_type, u.added_at, u.history_from,
  (b.instrument_id IS NOT NULL)::boolean AS listed
FROM universe_instruments u
JOIN instruments i ON i.id = u.instrument_id
LEFT JOIN broker_instruments b ON b.instrument_id = i.id AND b.broker = @broker
ORDER BY i.segment, i.tradingsymbol;

-- name: UniverseIDs :many
-- The universe's instrument ids, for marketd's ticker.
SELECT instrument_id FROM universe_instruments ORDER BY instrument_id;

-- name: TradableUniverseIDs :many
-- The universe's instruments one can buy and sell, for backtests: an index has
-- a price but no shares.
SELECT u.instrument_id
FROM universe_instruments u
JOIN instruments i ON i.id = u.instrument_id
WHERE i.instrument_type <> 'INDEX'
ORDER BY u.instrument_id;

-- name: UniverseHistory :many
-- The universe with the day each instrument's candles should go back to, for
-- marketd's history sync.
SELECT instrument_id, history_from FROM universe_instruments ORDER BY instrument_id;

-- name: AddToUniverse :execrows
-- Adds a cash or index instrument the broker lists today. Re-adding one is a
-- no-op update that still counts a row, so 0 rows means the instrument does
-- not exist, has an expiry (F&O) or is not listed by the broker.
INSERT INTO universe_instruments (instrument_id)
SELECT i.id FROM instruments i
JOIN broker_instruments b ON b.instrument_id = i.id AND b.broker = @broker
WHERE i.id = @instrument_id AND i.expiry IS NULL
ON CONFLICT (instrument_id) DO UPDATE SET instrument_id = EXCLUDED.instrument_id;

-- name: SetHistoryFrom :execrows
-- 0 rows means the instrument is not in the universe.
UPDATE universe_instruments SET history_from = @history_from::date
WHERE instrument_id = @instrument_id;

-- name: RemoveFromUniverse :execrows
DELETE FROM universe_instruments WHERE instrument_id = $1;

-- name: SearchInstruments :many
-- Cash and index instruments the broker lists today whose symbol starts with
-- @pattern (the search text with ILIKE wildcards escaped) or whose name
-- contains it, the symbol equal to @exact first, and whether each is in the
-- universe already.
SELECT i.id, i.segment, i.tradingsymbol, i.name, i.instrument_type,
  (u.instrument_id IS NOT NULL)::boolean AS in_universe
FROM instruments i
JOIN broker_instruments b ON b.instrument_id = i.id AND b.broker = @broker
LEFT JOIN universe_instruments u ON u.instrument_id = i.id
WHERE i.expiry IS NULL
  AND (i.tradingsymbol ILIKE @pattern::text || '%' OR i.name ILIKE '%' || @pattern::text || '%')
ORDER BY (upper(i.tradingsymbol) = upper(@exact::text)) DESC, i.tradingsymbol, i.segment
LIMIT 50;
