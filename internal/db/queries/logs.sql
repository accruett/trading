-- name: InsertLogs :copyfrom
INSERT INTO logs (logged_at, service, level, msg, attrs)
VALUES ($1, $2, $3, $4, $5);
