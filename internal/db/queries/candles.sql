-- name: UpsertCandle :exec
INSERT INTO candles (instrument_token, timeframe, start_at,
  open_paise, high_paise, low_paise, close_paise, volume)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (instrument_token, timeframe, start_at) DO UPDATE
SET open_paise  = EXCLUDED.open_paise,
  high_paise    = EXCLUDED.high_paise,
  low_paise     = EXCLUDED.low_paise,
  close_paise   = EXCLUDED.close_paise,
  volume        = EXCLUDED.volume;
