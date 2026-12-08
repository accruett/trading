package tools

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/candle"
)

const (
	defaultCandleLimit = 100
	maxCandleLimit     = 500 // a full day of 1m candles is 375
)

// candlesArgs is what the model sends to get_candles.
type candlesArgs struct {
	Symbol    string     `json:"symbol"`
	Timeframe string     `json:"timeframe"`
	Limit     int32      `json:"limit"`
	Before    *time.Time `json:"before"`
}

// Candles returns the get_candles tool.
func Candles(queries *db.Queries, broker string) Tool {
	return Tool{
		Name: "get_candles",
		Description: "Price candles of one stock or index in the universe, newest first. " +
			"A candle with status forming has not ended: its close is the last price marketd saved, not the final one. " +
			"Before calling it the current price, check the last tick with get_ticker_status. " +
			"Prices are in rupees, times are IST.",
		InputSchema: &jsonschema.Schema{
			Type: "object",
			Properties: map[string]*jsonschema.Schema{
				"symbol":    {Type: "string", Description: "e.g. RELIANCE or NIFTY 50; NSE_EQ:RELIANCE picks the exchange"},
				"timeframe": {Type: "string", Description: "1m, 5m, 15m, 1h or 1d; default 1d"},
				"limit":     {Type: "integer", Description: "how many candles, 1 to 500, default 100"},
				"before":    {Type: "string", Description: "RFC 3339 time, e.g. 2026-12-08T09:15:00+05:30: only candles that start before it, for an older day or the next page"},
			},
			Required: []string{"symbol"},
		},
		Run: func(ctx context.Context, _ int64, raw json.RawMessage) (string, error) {
			var args candlesArgs
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &args); err != nil {
					// Not a tool failure: the model reads this and corrects its call.
					return "invalid arguments: " + err.Error(), nil
				}
			}

			var tf candle.TimeFrame
			if err := tf.UnmarshalText([]byte(cmp.Or(args.Timeframe, "1d"))); err != nil {
				return "invalid arguments: timeframe must be 1m, 5m, 15m, 1h or 1d", nil
			}

			universe, err := queries.ListUniverse(ctx, broker)
			if err != nil {
				return "", fmt.Errorf("list universe: %w", err)
			}
			in, msg := findInstrument(universe, args.Symbol)
			if msg != "" {
				return msg, nil
			}

			limit := min(max(cmp.Or(args.Limit, defaultCandleLimit), 1), maxCandleLimit)
			rows, err := queries.ListCandles(ctx, db.ListCandlesParams{
				InstrumentID: in.ID,
				Timeframe:    tf.String(),
				Before:       args.Before,
				RowLimit:     limit,
			})
			if err != nil {
				return "", fmt.Errorf("list candles: %w", err)
			}
			if len(rows) == 0 {
				return fmt.Sprintf("No matching %s candles stored for %s:%s.", tf, in.Segment, in.Tradingsymbol), nil
			}

			out := formatCandles(in, tf, rows, time.Now())
			if len(rows) == int(limit) {
				oldest := rows[len(rows)-1].StartAt
				out += fmt.Sprintf("more: call again with before=%s\n", oldest.In(config.IST).Format(time.RFC3339))
			}
			return out, nil
		},
	}
}

// formatCandles writes the candles as CSV: few tokens per row. now lets the
// model see when the newest candle is old.
func formatCandles(in db.ListUniverseRow, tf candle.TimeFrame, rows []db.ListCandlesRow, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "now: %s\n", ist(now))
	fmt.Fprintf(&b, "%s:%s %s\nstart,open,high,low,close,volume,status\n", in.Segment, in.Tradingsymbol, tf)
	for _, r := range rows {
		status := ""
		if candle.Forming(r.StartAt, tf, now) {
			status = "forming"
		}
		fmt.Fprintf(&b, "%s,%.2f,%.2f,%.2f,%.2f,%d,%s\n",
			r.StartAt.In(config.IST).Format("2006-01-02 15:04"),
			rupees(r.OpenPaise), rupees(r.HighPaise), rupees(r.LowPaise), rupees(r.ClosePaise), r.Volume, status)
	}
	return b.String()
}

// findInstrument returns the listed instrument called symbol, written as
// RELIANCE or NSE_EQ:RELIANCE. When there is not exactly one, msg tells the
// model which symbols it can use.
func findInstrument(universe []db.ListUniverseRow, symbol string) (in db.ListUniverseRow, msg string) {
	symbol = strings.TrimSpace(symbol)
	var all, matches []string
	for _, r := range universe {
		if !r.Listed {
			continue
		}
		full := r.Segment + ":" + r.Tradingsymbol
		all = append(all, full)
		if strings.EqualFold(symbol, r.Tradingsymbol) || strings.EqualFold(symbol, full) {
			in = r
			matches = append(matches, full)
		}
	}
	if len(all) == 0 {
		return in, "The universe has no listed instruments: the admin adds them on the Universe page."
	}
	switch len(matches) {
	case 1:
		return in, ""
	case 0:
		return in, fmt.Sprintf("%q is not a listed instrument in the universe. Use one of: %s", symbol, strings.Join(all, ", "))
	default:
		return in, fmt.Sprintf("%q matches more than one, use one of: %s", symbol, strings.Join(matches, ", "))
	}
}

func rupees(paise int64) float64 {
	return float64(paise) / 100
}
