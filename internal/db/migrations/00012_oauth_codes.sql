-- +goose Up
-- Authorization codes: issued when a user approves a client on /connect,
-- swapped once for tokens at /oauth/token, valid for 1 minute.
CREATE TABLE oauth_codes (
  code_hash      bytea       PRIMARY KEY,  -- sha256(code)
  client_id      text        NOT NULL,     -- a known client, see oauth/client.go
  user_id        bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  redirect_uri   text        NOT NULL,     -- must match again at /oauth/token
  code_challenge text        NOT NULL,     -- PKCE S256, base64url
  created_at     timestamptz NOT NULL DEFAULT now(),
  expires_at     timestamptz NOT NULL CHECK (expires_at > created_at)
);
CREATE INDEX oauth_codes_user_id_idx ON oauth_codes (user_id);

-- +goose Down
DROP TABLE oauth_codes;
