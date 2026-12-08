//go:build integration

package tools

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
)

// TestCandles reads one test instrument's candles: defaults, pages and bad
// arguments.
func TestCandles(t *testing.T) {
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		t.Skip("DB_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, config.DB{URL: dbURL, MaxConns: 2}, "integration-test")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(pool.Close)

	// Its own broker and an exchange token no real contract has.
	const broker = "get-candles-test"
	cleanup := func() {
		for _, q := range []string{
			`DELETE FROM candles WHERE instrument_id IN (SELECT id FROM instruments WHERE exchange_token = 900000201)`,
			`DELETE FROM universe_instruments WHERE instrument_id IN (SELECT id FROM instruments WHERE exchange_token = 900000201)`,
			`DELETE FROM broker_instruments WHERE broker = 'get-candles-test'`,
			`DELETE FROM instruments WHERE exchange_token = 900000201`,
		} {
			if _, err := pool.Exec(context.Background(), q); err != nil {
				t.Errorf("cleanup: %v", err)
			}
		}
	}
	cleanup()
	t.Cleanup(cleanup)

	var id int64
	if err := pool.QueryRow(ctx, `INSERT INTO instruments
		(segment, exchange_token, tradingsymbol, instrument_type, tick_size_paise, lot_size)
		VALUES ('NSE_EQ', 900000201, 'ZZCANDLES', 'EQ', 5, 1) RETURNING id`).Scan(&id); err != nil {
		t.Fatalf("insert instrument: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO broker_instruments (broker, broker_token, instrument_id, broker_symbol)
		VALUES ($1, 't1', $2, 'ZZCANDLES')`, broker, id); err != nil {
		t.Fatalf("map instrument: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO universe_instruments (instrument_id) VALUES ($1)`, id); err != nil {
		t.Fatalf("add to universe: %v", err)
	}

	get := func(args string) string {
		t.Helper()
		out, err := Candles(db.New(pool), broker).Run(ctx, 1, json.RawMessage(args))
		if err != nil {
			t.Fatalf("get_candles %s: %v", args, err)
		}
		return out
	}

	if got := get(`{"symbol": "ZZCANDLES"}`); got != "No matching 1d candles stored for NSE_EQ:ZZCANDLES." {
		t.Errorf("no candles = %q", got)
	}

	// Three 5m candles from 10:00 IST and one daily, closes 1 to 4 rupees.
	start := time.Date(2026, 11, 25, 10, 0, 0, 0, config.IST)
	for i, c := range []struct {
		tf string
		at time.Time
	}{
		{"5m", start}, {"5m", start.Add(5 * time.Minute)}, {"5m", start.Add(10 * time.Minute)},
		{"1d", start.Add(-10 * time.Hour)},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO candles (instrument_id, timeframe, start_at,
			open_paise, high_paise, low_paise, close_paise, volume)
			VALUES ($1, $2, $3, 100, 400, 100, $4, 9)`, id, c.tf, c.at, (i+1)*100); err != nil {
			t.Fatalf("insert candle: %v", err)
		}
	}

	// Without a timeframe, or with a blank one: daily.
	for _, args := range []string{`{"symbol": "ZZCANDLES"}`, `{"symbol": "zzcandles", "timeframe": "", "limit": 0}`} {
		got := get(args)
		if !strings.HasSuffix(got, "NSE_EQ:ZZCANDLES 1d\nstart,open,high,low,close,volume,status\n2026-11-25 00:00,1.00,4.00,1.00,4.00,9,\n") {
			t.Errorf("%s =\n%s\nwant the daily candle and no cursor", args, got)
		}
	}

	// Newest first; the cursor leads to exactly the rest.
	page := get(`{"symbol": "ZZCANDLES", "timeframe": "5m", "limit": 2}`)
	if !strings.HasSuffix(page, "\n2026-11-25 10:10,1.00,4.00,1.00,3.00,9,\n2026-11-25 10:05,1.00,4.00,1.00,2.00,9,\n"+
		"more: call again with before=2026-11-25T10:05:00+05:30\n") {
		t.Errorf("first page =\n%s", page)
	}
	_, before, _ := strings.Cut(page, "before=")
	page = get(`{"symbol": "ZZCANDLES", "timeframe": "5m", "limit": 2, "before": "` + strings.TrimSpace(before) + `"}`)
	if !strings.HasSuffix(page, "status\n2026-11-25 10:00,1.00,4.00,1.00,1.00,9,\n") {
		t.Errorf("second page =\n%s", page)
	}

	// The model must see what is wrong with its arguments.
	for args, want := range map[string]string{
		"": `"" is not a listed instrument in the universe. Use one of: NSE_EQ:ZZCANDLES`,
		`{"symbol": "ZZCANDLES", "timeframe": "2m"}`: "invalid arguments: timeframe must be 1m, 5m, 15m, 1h or 1d",
	} {
		if got := get(args); got != want {
			t.Errorf("%q = %q, want %q", args, got, want)
		}
	}
	if got := get(`{"symbol": "ZZCANDLES", "before": "today"}`); !strings.HasPrefix(got, "invalid arguments: ") {
		t.Errorf("bad before = %q", got)
	}
}
