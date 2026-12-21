//go:build integration

package backtest

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/candle"
)

// TestWarmUpCache: each instrument gets its own newest candles from before
// the first day, oldest first, in each timeframe asked for. The first day's
// 1d candle starts at 00:00 IST and must not get in.
func TestWarmUpCache(t *testing.T) {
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

	// The test instruments use exchange tokens no real contract has.
	tokens := []int64{900000302, 900000303}
	cleanup := func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM candles WHERE instrument_id IN
			(SELECT id FROM instruments WHERE exchange_token = ANY($1))`, tokens)
		_, _ = pool.Exec(context.Background(), `DELETE FROM instruments WHERE exchange_token = ANY($1)`, tokens)
	}
	cleanup()
	t.Cleanup(cleanup)
	ids := make([]int64, len(tokens))
	for i, token := range tokens {
		if err := pool.QueryRow(ctx, `INSERT INTO instruments
			(segment, exchange_token, tradingsymbol, instrument_type, tick_size_paise, lot_size)
			VALUES ('NSE_EQ', $1, 'ZZWARMUP', 'EQ', 5, 1) RETURNING id`, token).Scan(&ids[i]); err != nil {
			t.Fatalf("insert instrument: %v", err)
		}
	}

	at := func(month time.Month, day, hour, minute int) time.Time {
		return time.Date(2026, month, day, hour, minute, 0, 0, config.IST)
	}
	insert := func(id int64, tf candle.TimeFrame, closePaise int64, start time.Time) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO candles
			(instrument_id, timeframe, start_at, open_paise, high_paise, low_paise, close_paise, volume)
			VALUES ($1, $2, $3, 1, 4, 0, $4, 5)`, id, tf.String(), start, closePaise); err != nil {
			t.Fatalf("insert candle: %v", err)
		}
	}
	// The close tells the candles apart. The first day is 1 December.
	for _, id := range ids {
		insert(id, candle.TF15m, id*100+1, at(time.November, 30, 14, 45))
		insert(id, candle.TF15m, id*100+2, at(time.November, 30, 15, 0))
		insert(id, candle.TF15m, id*100+3, at(time.November, 30, 15, 15))
		insert(id, candle.TF15m, id*100+4, at(time.December, 1, 9, 15))
		insert(id, candle.TF1d, id*100+5, at(time.November, 30, 0, 0))
		insert(id, candle.TF1d, id*100+6, at(time.December, 1, 0, 0))
	}
	insert(ids[0], candle.TF5m, 1, at(time.November, 30, 15, 0)) // not asked for

	cache := candle.NewCache()
	b := db.Backtest{InstrumentIds: ids, FromDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)} // as a date column reads
	if err := warmUpCache(ctx, db.New(pool), cache, map[candle.TimeFrame]int{candle.TF15m: 2, candle.TF1d: 3}, b); err != nil {
		t.Fatalf("warmUpCache: %v", err)
	}

	closes := func(tf candle.TimeFrame, id int64) (out []int64) {
		for _, c := range cache.Last(tf, id, 10) {
			out = append(out, c.ClosePaise)
		}
		return out
	}
	for _, id := range ids {
		if got, want := closes(candle.TF15m, id), []int64{id*100 + 2, id*100 + 3}; !slices.Equal(got, want) {
			t.Errorf("instrument %d 15m closes = %v, want %v", id, got, want)
		}
		if got, want := closes(candle.TF1d, id), []int64{id*100 + 5}; !slices.Equal(got, want) {
			t.Errorf("instrument %d 1d closes = %v, want %v", id, got, want)
		}
	}
	if got := closes(candle.TF5m, ids[0]); got != nil {
		t.Errorf("5m closes = %v, want none", got)
	}

	last := cache.Last(candle.TF15m, ids[0], 1)
	want := candle.Candle{InstrumentID: ids[0], OpenPaise: 1, HighPaise: 4, LowPaise: 0, ClosePaise: ids[0]*100 + 3, Volume: 5}
	if len(last) != 1 || !last[0].StartAt.Equal(at(time.November, 30, 15, 15)) {
		t.Fatalf("newest 15m candle = %+v, want the one at 15:15", last)
	}
	want.StartAt = last[0].StartAt // compared above
	if last[0] != want {
		t.Errorf("newest 15m candle = %+v, want %+v", last[0], want)
	}
}
