//go:build integration

package candle

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/instrument"
)

// TestSyncHistory: each timeframe is fetched from the day of its newest
// candle before today, or lookbackDays back with none, and the broker's
// candles overwrite the stored ones, today's tick-built 1d candle included.
// A rejected request (5m here) is skipped, not the end of the run.
func TestSyncHistory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		t.Skip("DB_URL not set")
	}
	pool, err := db.Connect(ctx, config.DB{URL: dbURL, MaxConns: 2}, "integration-test")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(pool.Close)
	q := db.New(pool)

	var id int64
	if err := pool.QueryRow(ctx, `INSERT INTO instruments
		(segment, exchange_token, tradingsymbol, instrument_type, tick_size_paise, lot_size)
		VALUES ('NSE_EQ', -2, 'HISTORYTEST', 'EQ', 5, 1)
		ON CONFLICT (segment, exchange_token, expiry) DO UPDATE SET lot_size = 1
		RETURNING id`).Scan(&id); err != nil {
		t.Fatalf("insert instrument: %v", err)
	}
	cleanup := func() { _, _ = pool.Exec(context.Background(), `DELETE FROM candles WHERE instrument_id = $1`, id) }
	cleanup()
	t.Cleanup(cleanup)

	at := func(day, h, m int) time.Time { return time.Date(2026, 11, day, h, m, 0, 0, config.IST) }
	now := at(24, 16, 0)
	for _, r := range []struct {
		tf    string
		start time.Time
	}{
		{"1m", at(20, 15, 29)}, // newest before today: 1m starts from the 20th
		{"1m", at(24, 9, 15)},  // today's: not the newest before today
		{"1d", at(24, 0, 0)},   // today's tick-built candle, overwritten below
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO candles (instrument_id, timeframe, start_at,
			open_paise, high_paise, low_paise, close_paise, volume) VALUES ($1, $2, $3, 1, 1, 1, 1, 1)`,
			id, r.tf, r.start); err != nil {
			t.Fatalf("insert %s %s: %v", r.tf, r.start, err)
		}
	}

	var mu sync.Mutex
	froms := map[TimeFrame]time.Time{}
	fetch := func(_ context.Context, token string, tf TimeFrame, from, to time.Time) ([]Candle, error) {
		if token != "9999" || !to.Equal(now) {
			t.Errorf("fetch token %q to %s, want 9999 to %s", token, to, now)
		}
		mu.Lock()
		froms[tf] = from
		mu.Unlock()
		if tf == TF5m {
			return nil, fmt.Errorf("kite history: %w: invalid token", ErrHistoryRejected)
		}
		if tf != TF1d {
			return nil, nil
		}
		return []Candle{{StartAt: at(24, 0, 0), OpenPaise: 100, HighPaise: 200, LowPaise: 50, ClosePaise: 150, Volume: 7}}, nil
	}
	tm := instrument.NewTokenMap(q, "zerodha")
	tm.Set([]db.ListBrokerInstrumentsRow{{BrokerToken: "9999", InstrumentID: id}})

	if err := syncHistory(ctx, q, fetch, tm, []int64{id}, now, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatalf("syncHistory: %v", err)
	}

	today := at(24, 0, 0)
	for tf, want := range map[TimeFrame]time.Time{
		TF1m:  at(20, 0, 0),
		TF5m:  today.AddDate(0, 0, -365),
		TF15m: today.AddDate(0, 0, -365),
		TF1h:  today.AddDate(0, 0, -2*365),
		TF1d:  today.AddDate(0, 0, -10*365), // today's row is not before today
	} {
		if got := froms[tf]; !got.Equal(want) {
			t.Errorf("%s fetched from %s, want %s", tf, got, want)
		}
	}

	var open, high, low, closeP, volume int64
	if err := pool.QueryRow(ctx, `SELECT open_paise, high_paise, low_paise, close_paise, volume
		FROM candles WHERE instrument_id = $1 AND timeframe = '1d' AND start_at = $2`, id, today).
		Scan(&open, &high, &low, &closeP, &volume); err != nil {
		t.Fatalf("select 1d: %v", err)
	}
	if open != 100 || high != 200 || low != 50 || closeP != 150 || volume != 7 {
		t.Errorf("1d = %d %d %d %d %d, want the broker's 100 200 50 150 7", open, high, low, closeP, volume)
	}
}
