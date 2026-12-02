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

-- name: LatestCandleBefore :one
-- Start of the newest stored candle of one instrument and timeframe before
-- @before, where the history sync starts its next fetch.
SELECT start_at FROM candles
WHERE instrument_id = @instrument_id AND timeframe = @timeframe AND start_at < @before
ORDER BY start_at DESC
LIMIT 1;

-- name: ListCandles :many
-- One instrument's candles of one timeframe, newest first, for the UI;
-- before is optional (NULL: up to the newest).
SELECT start_at, open_paise, high_paise, low_paise, close_paise, volume
FROM candles
WHERE instrument_id = @instrument_id AND timeframe = @timeframe
  AND (sqlc.narg('before')::timestamptz IS NULL OR start_at < sqlc.narg('before'))
ORDER BY start_at DESC
LIMIT @row_limit;
