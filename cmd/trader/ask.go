package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/accruett/trading/internal/ai/assistant"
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

	queries := db.New(pool)
	aiTools := tools.All(queries, zerodha.BrokerName)
	provider, err := newProvider(cfg, aiTools, log.With("component", "claude"))
	if err != nil {
		return err
	}

	aiAssistant := assistant.New(provider, queries, log.With("component", "assistant"))
	answer, err := aiAssistant.Ask(ctx, cliUserID, args[0])
	if err != nil {
		return err
	}

	fmt.Println(answer)
	return nil
}

// newProvider returns the Assistant's provider. Claude is the only one; another
// provider would be chosen here.
func newProvider(cfg config.Trader, aiTools []tools.Tool, log *slog.Logger) (assistant.Provider, error) {
	if cfg.ClaudeAPIKey == "" {
		return nil, errors.New("CLAUDE_API_KEY is not set")
	}

	client, err := claude.New(string(cfg.ClaudeAPIKey), aiTools, cfg.ClaudeModel, log)
	if err != nil {
		return nil, err
	}

	return client, nil
}
