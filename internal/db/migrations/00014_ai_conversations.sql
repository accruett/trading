-- +goose Up
-- Assistant conversations, saved for debugging: one row per conversation.
CREATE TABLE ai_conversations (
  id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  user_id    bigint      REFERENCES users (id) ON DELETE CASCADE,  -- NULL: asked from the CLI (trader ask)
  provider   text        NOT NULL,                                -- claude; messages are in its API format
  error      text,                                                -- why the last run failed; NULL when it answered
  created_at timestamptz NOT NULL DEFAULT now()
);

-- One row per API message, not per chat bubble: a question with one tool call
-- is 4 rows (question, tool call, tool result, answer). Read in seq order,
-- never created_at: it is neither unique nor guaranteed in order.
CREATE TABLE ai_messages (
  id              bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  conversation_id bigint      NOT NULL REFERENCES ai_conversations (id) ON DELETE CASCADE,
  seq             integer     NOT NULL,   -- 1, 2, 3 ... within the conversation
  role            text        NOT NULL,   -- user or assistant, as the provider's API names it
  content         jsonb       NOT NULL,   -- the message's blocks exactly as the API sent or received them
  model           text,                   -- replies only
  stop_reason     text,                   -- replies only
  input_tokens    bigint,                 -- replies only
  output_tokens   bigint,                 -- replies only
  created_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (conversation_id, seq)
);

-- +goose Down
DROP TABLE ai_messages;
DROP TABLE ai_conversations;
