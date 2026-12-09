// Package claude runs the Assistant on Claude through the Anthropic SDK. SDK
// types never leave this package.
package claude

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

const maxTokens = 16000

// Client asks Claude questions.
type Client struct {
	api   anthropic.Client
	model string
	log   *slog.Logger
}

// New returns a Client. The key is passed explicitly, never read from
// ANTHROPIC_API_KEY.
func New(apiKey string, model string, log *slog.Logger) *Client {
	return &Client{
		api:   anthropic.NewClient(option.WithAPIKey(apiKey)),
		model: model,
		log:   log,
	}
}

// Ask sends one question and returns Claude's text answer.
func (c *Client) Ask(ctx context.Context, userID int64, question string) (string, error) {
	resp, err := c.api.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     c.model,
		MaxTokens: maxTokens,
		OutputConfig: anthropic.OutputConfigParam{
			Effort: anthropic.OutputConfigEffortMedium,
		},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock(question)),
		},
	})
	if err != nil {
		return "", fmt.Errorf("claude: %w", err)
	}
	c.log.Info(
		"claude replied",
		"user_id", userID,
		"model", resp.Model,
		"stop_reason", resp.StopReason,
		"input_tokens", resp.Usage.InputTokens,
		"output_tokens", resp.Usage.OutputTokens,
	)

	if resp.StopReason != anthropic.StopReasonEndTurn {
		return "", fmt.Errorf("claude stopped early: %s", resp.StopReason)
	}

	var answer strings.Builder
	for _, block := range resp.Content {
		if text, ok := block.AsAny().(anthropic.TextBlock); ok {
			answer.WriteString(text.Text)
		}
	}

	return answer.String(), nil
}
