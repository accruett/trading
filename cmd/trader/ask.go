package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/accruett/trading/internal/ai/claude"
	"github.com/accruett/trading/internal/config"
)

// cliUserID is the user of CLI questions: there is no login on the command line.
const cliUserID int64 = 0

// runAsk asks the Assistant one question from the command line.
func runAsk(ctx context.Context, cfg config.Trader, log *slog.Logger, args []string) error {
	if len(args) != 1 {
		return errors.New(`usage: trader ask "question"`)
	}
	if cfg.ClaudeAPIKey == "" {
		return errors.New("CLAUDE_API_KEY is not set")
	}

	client := claude.New(string(cfg.ClaudeAPIKey), cfg.ClaudeModel, log.With("component", "assistant"))
	answer, err := client.Ask(ctx, cliUserID, args[0])
	if err != nil {
		return err
	}
	fmt.Println(answer)
	return nil
}
