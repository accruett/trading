-- +goose Up
-- What marketd's ticker is doing, saved every few seconds so trader (and the
-- UI) can see it. One row per marketd instance, overwritten in place.
CREATE TABLE ticker_status (
  instance        text        PRIMARY KEY,            -- marketd hostname, like service_heartbeats
  source          text        NOT NULL,               -- kite, sim, off (validated in Go)
  state           text        NOT NULL,               -- disabled, idle, streaming, retrying (validated in Go)
  tokens          integer     NOT NULL,               -- how many instruments it subscribes to
  next_connect_at timestamptz,                        -- set while idle
  last_error      text,
  last_error_at   timestamptz,
  last_tick_at    timestamptz,                        -- when marketd received the last tick (not exchange time)
  session_ticks   bigint      NOT NULL DEFAULT 0,     -- ticks since the stream last started
  updated_at      timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE ticker_status;
