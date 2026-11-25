-- +goose Up
-- The ticker has one source (Kite); "off" is already state = disabled.
ALTER TABLE ticker_status DROP COLUMN source;

-- +goose Down
ALTER TABLE ticker_status ADD COLUMN source text NOT NULL DEFAULT 'kite';
