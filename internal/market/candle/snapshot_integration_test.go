//go:build integration

package candle_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/market/ticker"
)

// TestRunSnapshotterFlushesOnShutdown: the final flush runs after ctx is done and
// upserts every candle, overwriting a stale row. The session (2026-11-24) is over by
// the wall clock, so every candle is closed in that flush.
func TestRunSnapshotterFlushesOnShutdown(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool, id := testInstrument(ctx, t)
	q := db.New(pool)

	// A stale row for the 1m candle, as if flushed earlier: the flush overwrites it.
	if _, err := pool.Exec(ctx, `INSERT INTO candles (instrument_id, timeframe, start_at,
		open_paise, high_paise, low_paise, close_paise, volume) VALUES ($1, '1m', $2, 1, 1, 1, 1, 1)`,
		id, ist(9, 20, 0)); err != nil {
		t.Fatalf("insert stale candle: %v", err)
	}

	b := newBuilder()
	b.BuildFromTick(ticker.Tick{InstrumentID: id, LTPPaise: 100, Volume: 10, At: ist(9, 20, 10)})
	b.BuildFromTick(ticker.Tick{InstrumentID: id, LTPPaise: 120, Volume: 15, At: ist(9, 20, 40)})

	runCtx, stop := context.WithCancel(ctx)
	stop() // already done: RunSnapshotter only does the final publish and save
	nc, _ := candle.TestStream(ctx, t)
	candle.RunSnapshotter(runCtx, b, q, nc, log)

	rows, err := pool.Query(ctx, `SELECT timeframe, start_at, open_paise, high_paise, low_paise, close_paise, volume
		FROM candles WHERE instrument_id = $1`, id)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	defer rows.Close()

	want := map[string]time.Time{
		"1m": ist(9, 20, 0), "5m": ist(9, 20, 0), "15m": ist(9, 15, 0), "1h": ist(9, 15, 0), "1d": ist(0, 0, 0),
	}
	n := 0
	for rows.Next() {
		var tf string
		var got candle.Candle
		if err := rows.Scan(&tf, &got.StartAt, &got.OpenPaise, &got.HighPaise, &got.LowPaise, &got.ClosePaise, &got.Volume); err != nil {
			t.Fatalf("Scan: %v", err)
		}
		start, ok := want[tf]
		if !ok || !got.StartAt.Equal(start) || got.OpenPaise != 100 || got.HighPaise != 120 ||
			got.LowPaise != 100 || got.ClosePaise != 120 || got.Volume != 5 {
			t.Errorf("row tf %q = %+v, want start %s, OHLC 100/120/100/120, volume 5", tf, got, start)
		}
		n++
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	if n != len(want) {
		t.Fatalf("rows = %d, want %d", n, len(want))
	}
}

// testInstrument connects to DB_URL (skipping the test without it) and makes an
// instrument for candles to reference (an exchange token no exchange uses); it
// removes the instrument and its candles when the test ends.
func testInstrument(ctx context.Context, t *testing.T) (*pgxpool.Pool, int64) {
	t.Helper()
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		t.Skip("DB_URL not set")
	}

	pool, err := db.Connect(ctx, config.DB{URL: dbURL, MaxConns: 2}, "integration-test")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(pool.Close)

	var id int64
	if err := pool.QueryRow(ctx, `INSERT INTO instruments
		(segment, exchange_token, tradingsymbol, instrument_type, tick_size_paise, lot_size)
		VALUES ('NSE_EQ', -1, 'CANDLETEST', 'EQ', 5, 1)
		ON CONFLICT (segment, exchange_token, expiry) DO UPDATE SET lot_size = 1
		RETURNING id`).Scan(&id); err != nil {
		t.Fatalf("insert instrument: %v", err)
	}
	cleanup := func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM candles WHERE instrument_id = $1`, id)
	}
	cleanup()
	t.Cleanup(func() {
		cleanup()
		_, _ = pool.Exec(context.Background(), `DELETE FROM instruments WHERE id = $1`, id)
	})

	return pool, id
}
