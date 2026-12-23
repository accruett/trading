-- +goose Up
-- Tokens a known client uses on /api/v1/mcp for the user who approved it.
-- One row per user + client: connecting again replaces it, a refresh
-- replaces the hashes in place.
CREATE TABLE oauth_tokens (
  user_id            bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  client_id          text        NOT NULL,          -- a known client, see oauth/client.go
  access_hash        bytea       NOT NULL UNIQUE,   -- sha256(access token), looked up on every MCP call
  refresh_hash       bytea       NOT NULL UNIQUE,   -- sha256(refresh token)
  prev_refresh_hash  bytea       UNIQUE,            -- the refresh token just replaced; reuse = stolen
  access_expires_at  timestamptz NOT NULL,          -- 1 hour
  refresh_expires_at timestamptz NOT NULL,          -- 1 week, renewed on every refresh
  created_at         timestamptz NOT NULL DEFAULT now(),  -- when the user approved
  refreshed_at       timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, client_id)
);

-- +goose Down
DROP TABLE oauth_tokens;
