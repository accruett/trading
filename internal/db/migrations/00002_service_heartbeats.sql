-- +goose Up
CREATE TABLE service_heartbeats (
  service      text        NOT NULL,
  instance     text        NOT NULL,
  version      text        NOT NULL,
  started_at   timestamptz NOT NULL,
  last_seen_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (service, instance)
);

-- +goose Down
DROP TABLE service_heartbeats;
