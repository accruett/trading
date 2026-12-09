package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/accruett/trading/internal/ai/claude"
	"github.com/accruett/trading/internal/ai/tools"
	"github.com/accruett/trading/internal/broker/zerodha"
	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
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

	pool, err := db.Connect(ctx, cfg.DB, "trader-cli")
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.CheckSchema(ctx, cfg.DB.URL); err != nil {
		return err
	}

	aiTools := tools.All(db.New(pool), zerodha.BrokerName)
	client, err := claude.New(string(cfg.ClaudeAPIKey), aiTools, cfg.ClaudeModel, log.With("component", "assistant"))
	if err != nil {
		return err
	}

	answer, err := client.Ask(ctx, cliUserID, args[0])
	if err != nil {
		return err
	}

	fmt.Println(answer)
	return nil
}
