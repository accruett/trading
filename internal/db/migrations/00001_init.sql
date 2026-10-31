-- +goose Up
CREATE EXTENSION IF NOT EXISTS timescaledb;

-- +goose Down
-- Intentionally empty: dropping timescaledb would destroy every hypertable.
