-- name: UpsertHeartbeat :exec
INSERT INTO service_heartbeats (service, instance, version, started_at, last_seen_at)
VALUES ($1, $2, $3, $4, now())
ON CONFLICT (service, instance) DO UPDATE
SET version    = EXCLUDED.version,
  started_at   = EXCLUDED.started_at,
  last_seen_at = now();

-- name: ListHeartbeats :many
SELECT service, instance, version, started_at, last_seen_at
FROM service_heartbeats
ORDER BY service, instance;
