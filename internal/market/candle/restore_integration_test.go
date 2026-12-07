//go:build integration

package candle_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/market/ticker"
)

// TestRestoreThenFlushNeverWorsensStoredCandles: a restarted builder restores the
// forming candles from Postgres, so its ticks extend the stored rows; a closed
// bucket's row and the previous session's rows are left alone.
func TestRestoreThenFlushNeverWorsensStoredCandles(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool, id := testInstrument(ctx, t)
	q := db.New(pool)

	type stored struct {
		tf                     string
		start                  time.Time
		open, high, low, close int64
		volume                 int64
	}
	// As the previous marketd left them.
	for _, r := range []stored{
		{"1m", ist(9, 19, 0), 1, 1, 1, 1, 1},                            // closed before the restart
		{"1m", ist(9, 20, 0), 100, 150, 90, 120, 500},                   // forming
		{"1d", ist(0, 0, 0), 200, 300, 50, 120, 9000},                   // forming
		{"1d", ist(0, 0, 0).AddDate(0, 0, -1), 400, 400, 400, 400, 400}, // previous session
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO candles (instrument_id, timeframe, start_at,
			open_paise, high_paise, low_paise, close_paise, volume) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			id, r.tf, r.start, r.open, r.high, r.low, r.close, r.volume); err != nil {
			t.Fatalf("insert %s %s: %v", r.tf, r.start, err)
		}
	}

	got, err := q.ListSessionCandles(ctx, db.ListSessionCandlesParams{OpenAt: ist(0, 0, 0), CloseAt: session(0).CloseAt})
	if err != nil {
		t.Fatalf("ListSessionCandles: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("ListSessionCandles = %d rows %+v, want the session's 3", len(got), got)
	}

	b := newBuilder()
	if err := b.Restore(ctx, q, ist(9, 20, 30)); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	b.BuildFromTick(ticker.Tick{InstrumentID: id, LTPPaise: 160, Volume: 70000, At: ist(9, 20, 40)})
	b.BuildFromTick(ticker.Tick{InstrumentID: id, LTPPaise: 80, Volume: 70010, At: ist(9, 20, 50)})

	runCtx, stop := context.WithCancel(ctx)
	stop() // already done: RunSnapshotter only does the final publish and save
	nc, _ := candle.TestStream(ctx, t)
	candle.RunSnapshotter(runCtx, b, q, nc, log)

	for _, want := range []stored{
		{"1m", ist(9, 19, 0), 1, 1, 1, 1, 1},
		{"1m", ist(9, 20, 0), 100, 160, 80, 80, 510},
		{"1d", ist(0, 0, 0), 200, 300, 50, 80, 9010},
		{"1d", ist(0, 0, 0).AddDate(0, 0, -1), 400, 400, 400, 400, 400},
		{"5m", ist(9, 20, 0), 160, 160, 80, 80, 10}, // not stored before: from the ticks alone
	} {
		var g stored
		if err := pool.QueryRow(ctx, `SELECT open_paise, high_paise, low_paise, close_paise, volume
			FROM candles WHERE instrument_id = $1 AND timeframe = $2 AND start_at = $3`,
			id, want.tf, want.start).Scan(&g.open, &g.high, &g.low, &g.close, &g.volume); err != nil {
			t.Fatalf("select %s %s: %v", want.tf, want.start, err)
		}
		g.tf, g.start = want.tf, want.start
		if g != want {
			t.Errorf("%s %s = OHLCV %d/%d/%d/%d/%d, want %d/%d/%d/%d/%d", want.tf, want.start.Format(time.DateTime),
				g.open, g.high, g.low, g.close, g.volume, want.open, want.high, want.low, want.close, want.volume)
		}
	}
}
