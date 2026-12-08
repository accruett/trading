//go:build integration

package candle

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/instrument"
)

// TestSyncHistory: each timeframe is fetched from the day it was last
// synced to, or lookbackDays back when never synced, whatever candles
// live ticks stored since. The broker's candles overwrite the stored ones,
// today's tick-built 1d candle included. A rejected request (5m here) is
// skipped, not the end of the run, and only stored candles count as a sync.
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
	cleanup := func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM candles WHERE instrument_id = $1`, id)
		_, _ = pool.Exec(context.Background(), `DELETE FROM candle_syncs WHERE instrument_id = $1`, id)
	}
	cleanup()
	t.Cleanup(cleanup)

	at := func(day, h, m int) time.Time { return time.Date(2026, 11, day, h, m, 0, 0, config.IST) }
	now := at(24, 16, 0)
	for _, r := range []struct {
		tf    string
		start time.Time
	}{
		{"1m", at(23, 15, 29)}, // live candles after the last sync: not where 1m starts
		{"1d", at(23, 0, 0)},   // a live candle, but 1d was never synced: full look-back
		{"1d", at(24, 0, 0)},   // today's tick-built candle, overwritten below
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO candles (instrument_id, timeframe, start_at,
			open_paise, high_paise, low_paise, close_paise, volume) VALUES ($1, $2, $3, 1, 1, 1, 1, 1)`,
			id, r.tf, r.start); err != nil {
			t.Fatalf("insert %s %s: %v", r.tf, r.start, err)
		}
	}

	lastSync := at(20, 15, 29)
	if err := q.SaveCandleSync(ctx, db.SaveCandleSyncParams{InstrumentID: id, Timeframe: "1m", SyncedTo: lastSync}); err != nil {
		t.Fatalf("SaveCandleSync: %v", err)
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
		TF1d:  today.AddDate(0, 0, -10*365), // live candles are no sync
	} {
		if got := froms[tf]; !got.Equal(want) {
			t.Errorf("%s fetched from %s, want %s", tf, got, want)
		}
	}

	// 1d got candles: synced to the newest, not to now. 1m got none: unchanged. 5m was rejected.
	for tf, want := range map[TimeFrame]time.Time{TF1d: at(24, 0, 0), TF1m: lastSync} {
		got, err := q.GetCandleSync(ctx, db.GetCandleSyncParams{InstrumentID: id, Timeframe: tf.String()})
		if err != nil || !got.Equal(want) {
			t.Errorf("%s synced to %s, %v; want %s", tf, got, err, want)
		}
	}
	if _, err := q.GetCandleSync(ctx, db.GetCandleSyncParams{InstrumentID: id, Timeframe: "5m"}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("rejected 5m sync: err %v, want no row", err)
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
