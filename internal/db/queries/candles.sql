-- name: UpsertCandles :batchexec
INSERT INTO candles (instrument_id, timeframe, start_at,
  open_paise, high_paise, low_paise, close_paise, volume)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (instrument_id, timeframe, start_at) DO UPDATE
SET open_paise  = EXCLUDED.open_paise,
  high_paise    = EXCLUDED.high_paise,
  low_paise     = EXCLUDED.low_paise,
  close_paise   = EXCLUDED.close_paise,
  volume        = EXCLUDED.volume
-- Skip unchanged bars: an update writes a new row version even when nothing changed.
WHERE (candles.open_paise, candles.high_paise, candles.low_paise,
       candles.close_paise, candles.volume)
  IS DISTINCT FROM (EXCLUDED.open_paise, EXCLUDED.high_paise, EXCLUDED.low_paise,
                    EXCLUDED.close_paise, EXCLUDED.volume);

-- name: ListSessionCandles :many
-- Every stored candle of one session, so a restarted marketd can carry on its forming candles.
SELECT * FROM candles
WHERE start_at >= @open_at AND start_at < @close_at;

-- name: GetCandleSync :one
-- From where, and up to the start of which candle, the history sync stored one
-- instrument and timeframe; no row when they were never synced.
SELECT synced_from, synced_to FROM candle_syncs
WHERE instrument_id = @instrument_id AND timeframe = @timeframe;

-- name: ListCandleSyncs :many
-- Each instrument's symbol and the start of the newest candle the history sync
-- stored for it in one timeframe, NULL when never synced: a backtest checks
-- its data with it.
SELECT i.id, i.tradingsymbol, s.synced_to
FROM instruments i
LEFT JOIN candle_syncs s ON s.instrument_id = i.id AND s.timeframe = @timeframe
WHERE i.id = ANY(@instrument_ids::bigint[])
ORDER BY i.tradingsymbol, i.id;

-- name: SaveCandleSync :exec
INSERT INTO candle_syncs (instrument_id, timeframe, synced_from, synced_to)
VALUES (@instrument_id, @timeframe, @synced_from, @synced_to)
ON CONFLICT (instrument_id, timeframe) DO UPDATE
SET synced_from = LEAST(candle_syncs.synced_from, EXCLUDED.synced_from),
  synced_to     = EXCLUDED.synced_to;

-- name: ListCandles :many
-- One instrument's candles of one timeframe, newest first, for the UI;
-- before is optional (NULL: up to the newest).
SELECT start_at, open_paise, high_paise, low_paise, close_paise, volume
FROM candles
WHERE instrument_id = @instrument_id AND timeframe = @timeframe
  AND (sqlc.narg('before')::timestamptz IS NULL OR start_at < sqlc.narg('before'))
ORDER BY start_at DESC
LIMIT @row_limit;

-- name: ListFirstCandles :many
-- Start of the oldest stored candle of each instrument in one timeframe; none
-- for an instrument without candles.
SELECT c.instrument_id, c.start_at
FROM unnest(@instrument_ids::bigint[]) AS i(id)
CROSS JOIN LATERAL (
  SELECT instrument_id, start_at FROM candles
  WHERE instrument_id = i.id AND timeframe = @timeframe
  ORDER BY start_at
  LIMIT 1
) AS c;

-- name: ListCandlesBefore :many
-- The newest per_instrument candles of each instrument that start before
-- before, oldest first, to warm up a candle cache.
SELECT c.*
FROM unnest(@instrument_ids::bigint[]) AS i(id)
CROSS JOIN LATERAL (
  SELECT * FROM candles
  WHERE instrument_id = i.id AND timeframe = @timeframe AND start_at < @before
  ORDER BY start_at DESC
  LIMIT @per_instrument::bigint
) AS c
ORDER BY c.instrument_id, c.start_at;

-- name: ListCandlesBetween :many
-- Candles of many instruments in one timeframe that start in
-- [from_time, to_time), in time order: a backtest replays a session with it.
SELECT * FROM candles
WHERE instrument_id = ANY(@instrument_ids::bigint[]) AND timeframe = @timeframe
  AND start_at >= @from_time AND start_at < @to_time
ORDER BY start_at, instrument_id;
