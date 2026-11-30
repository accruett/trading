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
