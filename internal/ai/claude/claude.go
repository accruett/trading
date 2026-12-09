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

	"github.com/accruett/trading/internal/ai/assistant"
	"github.com/accruett/trading/internal/ai/tools"
)

const (
	maxTokens = 16000
	// maxSteps caps the API calls for one question, so a model that keeps
	// calling tools cannot run up the bill.
	maxSteps = 10
)

// Client asks Claude questions.
type Client struct {
	api    anthropic.Client
	model  string
	tools  []anthropic.ToolUnionParam
	byName map[string]tools.Tool
	log    *slog.Logger
}

var _ assistant.Provider = (*Client)(nil)

// New returns a Client. The key is passed explicitly, never read from
// ANTHROPIC_API_KEY.
func New(apiKey string, aiTools []tools.Tool, model string, log *slog.Logger) (*Client, error) {
	params, err := toolParams(aiTools)
	if err != nil {
		return nil, err
	}

	byName := make(map[string]tools.Tool, len(aiTools))
	for _, t := range aiTools {
		byName[t.Name] = t
	}

	return &Client{
		api:    anthropic.NewClient(option.WithAPIKey(apiKey)),
		model:  model,
		tools:  params,
		byName: byName,
		log:    log,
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
	messages := []anthropic.MessageParam{
		anthropic.NewUserMessage(anthropic.NewTextBlock(question)),
	}

	for step := 1; step <= maxSteps; step++ {
		resp, err := c.api.Messages.New(ctx, anthropic.MessageNewParams{
			Model:     c.model,
			MaxTokens: maxTokens,
			OutputConfig: anthropic.OutputConfigParam{
				Effort: anthropic.OutputConfigEffortMedium,
			},
			Messages: messages,
			Tools:    c.tools,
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

		// The whole reply goes back, thinking and tool calls included.
		messages = append(messages, resp.ToParam())

		switch resp.StopReason {
		case anthropic.StopReasonEndTurn:
			return answerText(resp), nil
		case anthropic.StopReasonToolUse:
			messages = append(messages, anthropic.NewUserMessage(c.runTools(ctx, userID, resp)...))
		default:
			return "", fmt.Errorf("claude stopped early: %s", resp.StopReason)
		}
	}

	return "", fmt.Errorf("claude: no answer after %d steps", maxSteps)
}

// runTools runs every tool call in the reply, in order, and returns one
// result block per call.
func (c *Client) runTools(ctx context.Context, userID int64, resp *anthropic.Message) []anthropic.ContentBlockParamUnion {
	var results []anthropic.ContentBlockParamUnion
	for _, block := range resp.Content {
		if use, ok := block.AsAny().(anthropic.ToolUseBlock); ok {
			results = append(results, c.runTool(ctx, userID, use))
		}
	}

	return results
}

// runTool runs one tool call. A failure becomes an error result for Claude,
// never an error of Ask, so Claude can tell the user or try another way.
func (c *Client) runTool(ctx context.Context, userID int64, use anthropic.ToolUseBlock) anthropic.ContentBlockParamUnion {
	tool, ok := c.byName[use.Name]
	if !ok {
		return anthropic.NewToolResultBlock(use.ID, "unknown tool: "+use.Name, true)
	}

	out, err := tool.Call(ctx, c.log, userID, use.Input)
	if err != nil {
		// Call logged the real error; Claude only learns that it failed.
		return anthropic.NewToolResultBlock(use.ID, use.Name+" failed, see the trader log", true)
	}

	return anthropic.NewToolResultBlock(use.ID, out, false)
}

// answerText joins the text blocks of Claude's final reply.
func answerText(resp *anthropic.Message) string {
	var answer strings.Builder
	for _, block := range resp.Content {
		if text, ok := block.AsAny().(anthropic.TextBlock); ok {
			answer.WriteString(text.Text)
		}
	}
	return answer.String()
}
