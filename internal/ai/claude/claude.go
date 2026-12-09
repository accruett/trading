// Package claude runs the Assistant on Claude through the Anthropic SDK. SDK
// types never leave this package.
package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/accruett/trading/internal/ai/tools"
)

const maxTokens = 16000

// Client asks Claude questions.
type Client struct {
	api   anthropic.Client
	model string
	tools []anthropic.ToolUnionParam
	log   *slog.Logger
}

// New returns a Client. The key is passed explicitly, never read from
// ANTHROPIC_API_KEY.
func New(apiKey string, aiTools []tools.Tool, model string, log *slog.Logger) (*Client, error) {
	params, err := toolParams(aiTools)
	if err != nil {
		return nil, err
	}
	return &Client{
		api:   anthropic.NewClient(option.WithAPIKey(apiKey)),
		model: model,
		tools: params,
		log:   log,
	}, nil
}

// toolParams turns our tools into Claude's tool definitions. The schema goes
// through JSON, so every keyword it has reaches the API unchanged.
func toolParams(aiTools []tools.Tool) ([]anthropic.ToolUnionParam, error) {
	params := make([]anthropic.ToolUnionParam, 0, len(aiTools))
	for _, t := range aiTools {
		raw, err := json.Marshal(t.InputSchema)
		if err != nil {
			return nil, fmt.Errorf("tool %s schema: %w", t.Name, err)
		}

		var schema anthropic.ToolInputSchemaParam
		if err := json.Unmarshal(raw, &schema); err != nil {
			return nil, fmt.Errorf("tool %s schema: %w", t.Name, err)
		}

		params = append(params, anthropic.ToolUnionParam{OfTool: &anthropic.ToolParam{
			Name:        t.Name,
			Description: anthropic.String(t.Description),
			InputSchema: schema,
		}})
	}

	return params, nil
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
		Tools: c.tools,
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
