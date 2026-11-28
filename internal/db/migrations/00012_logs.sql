-- +goose Up
-- Every binary's log records, read by trader from the LOGS stream. Kept 7
-- days: the retention job drops whole 1-day chunks once they are older.
CREATE TABLE logs (
  logged_at timestamptz NOT NULL,  -- the record's "time"
  service   text        NOT NULL,  -- natsd, marketd, trader, ...
  level     text        NOT NULL,  -- slog level: DEBUG, INFO, WARN, ERROR
  msg       text        NOT NULL,
  attrs     jsonb       NOT NULL   -- every other key: version, component, err, ...
);
SELECT create_hypertable('logs', by_range('logged_at', INTERVAL '1 day'));
SELECT add_retention_policy('logs', INTERVAL '7 days');

-- +goose Down
DROP TABLE logs;
