package assistant

import (
	"context"
	"encoding/json"
)

// Message is one API message as the provider sent or received it, for
// saving. Content is the provider's own JSON; this package never reads it.
type Message struct {
	Role    string
	Content json.RawMessage
	// Replies only.
	Model        string
	StopReason   string
	InputTokens  int64
	OutputTokens int64
}

// Provider answers questions on one AI provider. It runs the whole agent
// loop: tool calls, stop reasons and thinking never leave it.
type Provider interface {
	// Name is saved with each conversation: its messages are in this
	// provider's format.
	Name() string
	// Ask answers one question for userID, the user every tool runs for.
	// save gets every new message, in order, as soon as it is sent or
	// received; an error from save stops the run.
	Ask(ctx context.Context, userID int64, question string, save func(Message) error) (string, error)
}
