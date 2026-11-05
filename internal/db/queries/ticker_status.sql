-- name: UpsertTickerStatus :exec
INSERT INTO ticker_status (instance, source, state, tokens, next_connect_at,
  last_error, last_error_at, last_tick_at, session_ticks, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, now())
ON CONFLICT (instance) DO UPDATE
SET source        = EXCLUDED.source,
  state           = EXCLUDED.state,
  tokens          = EXCLUDED.tokens,
  next_connect_at = EXCLUDED.next_connect_at,
  last_error      = EXCLUDED.last_error,
  last_error_at   = EXCLUDED.last_error_at,
  last_tick_at    = EXCLUDED.last_tick_at,
  session_ticks   = EXCLUDED.session_ticks,
  updated_at      = now();

-- name: GetTickerStatus :one
-- The most recently updated instance (there is one marketd).
SELECT instance, source, state, tokens, next_connect_at, last_error,
  last_error_at, last_tick_at, session_ticks, updated_at
FROM ticker_status
ORDER BY updated_at DESC
LIMIT 1;
