-- name: InsertLogs :copyfrom
INSERT INTO logs (logged_at, service, level, msg, attrs)
VALUES ($1, $2, $3, $4, $5);

-- name: ListLogs :many
-- Newest first. Each filter is optional: NULL means no filter. search
-- matches msg or attrs written as "key=value key=value" (what the logs page
-- shows), ignoring case.
SELECT logged_at, service, level, msg, attrs
FROM logs
WHERE (sqlc.narg('service')::text IS NULL OR service = sqlc.narg('service'))
  AND (sqlc.narg('levels')::text[] IS NULL OR level = ANY(sqlc.narg('levels')::text[]))
  AND (sqlc.narg('search')::text IS NULL
       OR strpos(lower(msg || ' ' || coalesce(
            (SELECT string_agg(a.key || '=' || a.value, ' ') FROM jsonb_each_text(attrs) a), '')),
          lower(sqlc.narg('search'))) > 0)
  AND (sqlc.narg('since')::timestamptz IS NULL OR logged_at >= sqlc.narg('since'))
  AND (sqlc.narg('before')::timestamptz IS NULL OR logged_at < sqlc.narg('before'))
ORDER BY logged_at DESC
LIMIT @row_limit;
