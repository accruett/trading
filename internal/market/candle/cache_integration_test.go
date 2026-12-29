//go:build integration

package candle_test

import (
	"context"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/scheduler"
)

// TestCacheWarmUp: each instrument gets its own newest candles from before
// the given time, oldest first, in each timeframe asked for. A candle that
// starts exactly then, here the day's 1d one at 00:00 IST, must not get in.
func TestCacheWarmUp(t *testing.T) {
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
	// The close tells the candles apart. Before is 1 December, 00:00 IST.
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
	counts := map[candle.TimeFrame]int{candle.TF15m: 2, candle.TF1d: 3}
	if err := cache.WarmUp(ctx, db.New(pool), counts, ids, at(time.December, 1, 0, 0)); err != nil {
		t.Fatalf("WarmUp: %v", err)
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

// logBuffer collects log lines written from the scheduler's goroutine.
type logBuffer struct {
	mu   sync.Mutex
	text strings.Builder
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.Write(p)
}

// waitFor returns once the log has text, or fails the test after 5 s.
func (b *logBuffer) waitFor(t *testing.T, text string) {
	t.Helper()
	var logged string
	for range 500 {
		b.mu.Lock()
		logged = b.text.String()
		b.mu.Unlock()
		if strings.Contains(logged, text) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no %q in the log:\n%s", text, logged)
}

// TestCacheRefresh: the refresh job leaves exactly the stored candles in the
// cache, and keeps the ones it has when Postgres cannot be read.
func TestCacheRefresh(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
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

	// The test instrument uses an exchange token no real contract has.
	const token = 900000306
	cleanup := func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM candles WHERE instrument_id IN
			(SELECT id FROM instruments WHERE exchange_token = $1)`, token)
		_, _ = pool.Exec(context.Background(), `DELETE FROM instruments WHERE exchange_token = $1`, token)
	}
	cleanup()
	t.Cleanup(cleanup)
	var id int64
	if err := pool.QueryRow(ctx, `INSERT INTO instruments
		(segment, exchange_token, tradingsymbol, instrument_type, tick_size_paise, lot_size)
		VALUES ('NSE_EQ', $1, 'ZZREFRESH', 'EQ', 5, 1) RETURNING id`, token).Scan(&id); err != nil {
		t.Fatalf("insert instrument: %v", err)
	}
	day := time.Date(2026, time.November, 30, 0, 0, 0, 0, config.IST)
	if _, err := pool.Exec(ctx, `INSERT INTO candles
		(instrument_id, timeframe, start_at, open_paise, high_paise, low_paise, close_paise, volume)
		VALUES ($1, '1d', $2, 1, 300, 1, 200, 5)`, id, day); err != nil {
		t.Fatalf("insert candle: %v", err)
	}

	// The cache has the day's close as built from ticks, and a candle that is
	// not stored.
	cache := candle.NewCache()
	for _, m := range []candle.Message{
		{TimeFrame: candle.TF1d, Candle: candle.Candle{InstrumentID: id, StartAt: day, ClosePaise: 199}},
		{TimeFrame: candle.TF1d, Candle: candle.Candle{InstrumentID: id, StartAt: day.AddDate(0, 0, 1), ClosePaise: 250}},
	} {
		cache.Set(m)
	}
	check := func(when string) {
		t.Helper()
		got := cache.Last(candle.TF1d, id, 10)
		if len(got) != 1 || !got[0].StartAt.Equal(day) || got[0].ClosePaise != 200 {
			t.Errorf("%s: 1d candles = %+v, want only the stored one, closing at 200", when, got)
		}
	}

	// refresh runs the job once with q and waits until it logs want.
	refresh := func(q *db.Queries, want string) {
		t.Helper()
		var logged logBuffer
		log := slog.New(slog.NewTextHandler(&logged, nil))
		sched, err := scheduler.New(log)
		if err != nil {
			t.Fatalf("scheduler: %v", err)
		}
		defer sched.Stop()
		if err := candle.ScheduleCacheRefresh(sched, cache, q, map[candle.TimeFrame]int{candle.TF1d: 5}, []int64{id}, log); err != nil {
			t.Fatalf("ScheduleCacheRefresh: %v", err)
		}
		sched.Start()
		if err := sched.RunNow("candle-cache-refresh"); err != nil {
			t.Fatalf("RunNow: %v", err)
		}
		logged.waitFor(t, want)
	}

	refresh(db.New(pool), "candle cache")
	check("after a refresh")

	closed, err := db.Connect(ctx, config.DB{URL: dbURL, MaxConns: 1}, "integration-test")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	closed.Close() // every query on it fails
	refresh(db.New(closed), "job failed")
	check("after a failed refresh")
}
