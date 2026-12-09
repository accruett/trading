-- name: CreateAIConversation :one
INSERT INTO ai_conversations (user_id, provider)
VALUES ($1, $2)
RETURNING id;

-- name: AddAIMessage :exec
INSERT INTO ai_messages (conversation_id, seq, role, content, model, stop_reason, input_tokens, output_tokens)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: SetAIConversationError :exec
UPDATE ai_conversations SET error = $2 WHERE id = $1;
