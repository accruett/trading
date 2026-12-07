package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/jackc/pgx/v5"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/ticker"
)

// TickerStatus returns the get_ticker_status tool.
func TickerStatus(queries *db.Queries) Tool {
	return Tool{
		Name: "get_ticker_status",
		Description: "Status of the live market data feed: whether marketd is running, last tick, last error. " +
			"State streaming with an old last tick means the broker connection is down and reconnecting. Times are IST.",
		InputSchema: &jsonschema.Schema{Type: "object"}, // no arguments
		Run: func(ctx context.Context, _ int64, _ json.RawMessage) (string, error) {
			row, err := queries.GetTickerStatus(ctx)
			if errors.Is(err, pgx.ErrNoRows) {
				return "No ticker status saved yet: marketd has never run.", nil
			}
			if err != nil {
				return "", fmt.Errorf("get ticker status: %w", err)
			}
			return formatTickerStatus(row, time.Now()), nil
		},
	}
}

// formatTickerStatus writes the status as short lines for the model.
func formatTickerStatus(r db.TickerStatus, now time.Time) string {
	alive := now.Sub(r.UpdatedAt) < 3*ticker.StatusInterval

	var b strings.Builder
	fmt.Fprintf(&b, "now: %s\n", ist(now))
	fmt.Fprintf(&b, "marketd running: %t (status saved %s)\n", alive, ist(r.UpdatedAt))
	fmt.Fprintf(&b, "state: %s\n", r.State)
	if r.LastTickAt != nil {
		fmt.Fprintf(&b, "last tick: %s\n", ist(*r.LastTickAt))
	}
	if r.NextConnectAt != nil {
		fmt.Fprintf(&b, "next connect: %s\n", ist(*r.NextConnectAt))
	}
	// last_error is kept after recovery, so it is only current while retrying.
	if r.State == string(ticker.StateRetrying) && r.LastError != nil && r.LastErrorAt != nil {
		fmt.Fprintf(&b, "last error: %s at %s\n", *r.LastError, ist(*r.LastErrorAt))
	}
	return b.String()
}

func ist(t time.Time) string {
	return t.In(config.IST).Format("Mon 2006-01-02 15:04:05 IST")
}
