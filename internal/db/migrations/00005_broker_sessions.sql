-- +goose Up
-- One login session per broker account (so per user per broker). The access
-- token is encrypted by internal/broker/session. api_key is the key the token
-- was issued for; reads only count the row while it matches broker_accounts.
CREATE TABLE broker_sessions (
  broker_account_id bigint      PRIMARY KEY REFERENCES broker_accounts(id) ON DELETE CASCADE,
  api_key           text        NOT NULL,
  account_id        text        NOT NULL,
  account_name      text        NOT NULL DEFAULT '',
  access_token_enc  bytea       NOT NULL,
  expires_at        timestamptz NOT NULL,
  created_at        timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE broker_sessions;
