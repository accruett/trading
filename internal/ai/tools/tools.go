// Package tools holds the read-only tools an AI model can call. It knows
// nothing about MCP or model providers.
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/accruett/trading/internal/db"
)

const callTimeout = 10 * time.Second

// Tool is one read-only question the model can ask.
type Tool struct {
	Name        string
	Description string
	InputSchema *jsonschema.Schema
	Run         func(ctx context.Context, userID int64, args json.RawMessage) (string, error)
}

// Call runs the tool with a timeout and logs who called it. A panic becomes an
// error: the MCP SDK runs tools on its own goroutine, outside gin's recovery.
func (t Tool) Call(ctx context.Context, log *slog.Logger, userID int64, args json.RawMessage) (out string, err error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	defer func() {
		if rec := recover(); rec != nil {
			log.Error("ai tool panicked", "tool", t.Name, "user_id", userID, "panic", rec, "stack", string(debug.Stack()))
			out, err = "", fmt.Errorf("tool %s panicked", t.Name)
		}
	}()

	start := time.Now()
	out, err = t.Run(ctx, userID, args)
	if err != nil {
		log.Error("ai tool failed", "tool", t.Name, "user_id", userID, "error", err)
		return "", err
	}
	log.Info("ai tool called", "tool", t.Name, "user_id", userID, "duration", time.Since(start))
	return out, nil
}

// All returns every tool, for MCP and later the Assistant. broker is the one
// whose instrument list says what is still listed.
func All(queries *db.Queries, broker string) []Tool {
	return []Tool{
		TickerStatus(queries),
		SearchLogs(queries),
		SystemStatus(queries),
		Candles(queries, broker),
	}
}
