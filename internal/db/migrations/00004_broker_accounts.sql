-- +goose Up
-- One set of API credentials per broker per user. api_key is not secret (Kite
-- puts it in the login URL); api_secret is encrypted by internal/brokeraccount.
-- Supported brokers are listed in Go, so there is no CHECK on broker.
CREATE TABLE broker_accounts (
  id             bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  user_id        bigint      NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  broker         text        NOT NULL,
  api_key        text        NOT NULL,
  api_secret_enc bytea       NOT NULL,
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (user_id, broker)
);

-- +goose Down
DROP TABLE broker_accounts;
