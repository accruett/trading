// Package assistant answers a user's questions through an AI provider that
// runs the agent loop with the read-only tools. Providers implement Provider;
// this package never imports a provider or its SDK.
package assistant

import "context"

// Provider answers questions on one AI provider. It runs the whole agent
// loop: tool calls, stop reasons and thinking never leave it.
type Provider interface {
	// Ask answers one question for userID, the user every tool runs for.
	Ask(ctx context.Context, userID int64, question string) (string, error)
}
