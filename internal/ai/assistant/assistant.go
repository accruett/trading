// Package assistant answers a user's questions through an AI provider that
// runs the agent loop with the read-only tools. Providers implement Provider;
// this package never imports a provider or its SDK.
package assistant

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/accruett/trading/internal/db"
)

// Assistant answers questions through a Provider and saves every
// conversation, message by message, for debugging.
type Assistant struct {
	provider Provider
	queries  *db.Queries
	log      *slog.Logger
}

// New returns an Assistant that asks provider and saves through queries.
func New(provider Provider, queries *db.Queries, log *slog.Logger) *Assistant {
	return &Assistant{provider: provider, queries: queries, log: log}
}

// Ask answers one question in a new conversation. userID 0 means no login
// (the CLI): the conversation is saved without a user.
func (a *Assistant) Ask(ctx context.Context, userID int64, question string) (string, error) {
	var user *int64
	if userID != 0 {
		user = &userID
	}
	convID, err := a.queries.CreateAIConversation(ctx, db.CreateAIConversationParams{
		UserID:   user,
		Provider: a.provider.Name(),
	})
	if err != nil {
		return "", fmt.Errorf("assistant: create conversation: %w", err)
	}

	var seq int32
	var inputTokens, outputTokens int64
	answer, err := a.provider.Ask(ctx, userID, question, func(m Message) error {
		seq++
		inputTokens += m.InputTokens
		outputTokens += m.OutputTokens
		if err := a.queries.AddAIMessage(ctx, toRow(convID, seq, m)); err != nil {
			return fmt.Errorf("assistant: save message %d: %w", seq, err)
		}
		return nil
	})
	if err != nil {
		a.log.Error("assistant failed", "conversation_id", convID, "user_id", userID,
			"messages", seq, "input_tokens", inputTokens, "output_tokens", outputTokens, "error", err)
		a.saveError(ctx, convID, err)
		return "", err
	}
	a.log.Info("assistant finished", "conversation_id", convID, "user_id", userID,
		"messages", seq, "input_tokens", inputTokens, "output_tokens", outputTokens)
	return answer, nil
}

// saveError records why a run failed. It runs even when ctx was cancelled
// (Ctrl+C), since that is one of the failures worth keeping.
func (a *Assistant) saveError(ctx context.Context, convID int64, runErr error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	msg := runErr.Error()
	if err := a.queries.SetAIConversationError(ctx, db.SetAIConversationErrorParams{ID: convID, Error: &msg}); err != nil {
		a.log.Error("assistant: save error", "conversation_id", convID, "error", err)
	}
}

// toRow maps a Message onto its ai_messages row. Reply-only fields stay
// NULL on the messages we send.
func toRow(convID int64, seq int32, m Message) db.AddAIMessageParams {
	row := db.AddAIMessageParams{
		ConversationID: convID,
		Seq:            seq,
		Role:           m.Role,
		Content:        m.Content,
	}
	if m.StopReason != "" {
		row.Model = &m.Model
		row.StopReason = &m.StopReason
		row.InputTokens = &m.InputTokens
		row.OutputTokens = &m.OutputTokens
	}
	return row
}
