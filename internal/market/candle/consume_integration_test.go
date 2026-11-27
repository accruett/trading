//go:build integration

package candle_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/candle"
)

func TestConsumeStoresCandles(t *testing.T) {
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		t.Skip("DB_URL not set")
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool, err := db.Connect(ctx, config.DB{URL: dbURL, MaxConns: 2}, "integration-test")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(pool.Close)
	// Token 1 is not a real instrument; remove only the test's rows.
	const token = 1
	cleanup := func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM candles WHERE instrument_token = $1`, token)
	}
	cleanup()
	t.Cleanup(cleanup)

	c := candle.Candle{
		Token:      token,
		StartAt:    ist(9, 15, 0),
		OpenPaise:  187450,
		HighPaise:  187900,
		LowPaise:   187100,
		ClosePaise: 187600,
		Volume:     5200,
	}
	next := c
	next.StartAt = ist(9, 20, 0)

	// A stale row for c, as if stored earlier: the consumed candle overwrites it.
	q := db.New(pool)
	if err := q.UpsertCandle(ctx, db.UpsertCandleParams{
		InstrumentToken: token, Timeframe: "5m", StartAt: c.StartAt,
		OpenPaise: 1, HighPaise: 1, LowPaise: 1, ClosePaise: 1, Volume: 1,
	}); err != nil {
		t.Fatalf("UpsertCandle: %v", err)
	}

	js := newJetStream(ctx, t, log)
	for _, p := range []candle.Candle{c, next} {
		if err := candle.Publish(ctx, js, p, candle.TF5m); err != nil {
			t.Fatalf("Publish: %v", err)
		}
	}

	cc, err := candle.Consume(ctx, js, q, log)
	if err != nil {
		t.Fatalf("Consume: %v", err)
	}
	defer cc.Stop()

	// Both messages are acked, so both are stored.
	cons, err := js.Consumer(ctx, candle.StreamName, "marketd-candle-store")
	if err != nil {
		t.Fatalf("Consumer: %v", err)
	}
	for {
		ci, err := cons.Info(ctx)
		if err != nil {
			t.Fatalf("consumer Info: %v", err)
		}
		if ci.AckFloor.Consumer == 2 && ci.NumAckPending == 0 {
			break
		}
		if ctx.Err() != nil {
			t.Fatalf("not all acked: delivered %d, ack floor %d, pending %d",
				ci.Delivered.Consumer, ci.AckFloor.Consumer, ci.NumAckPending)
		}
		time.Sleep(20 * time.Millisecond)
	}

	rows, err := pool.Query(ctx, `SELECT timeframe, start_at, open_paise, high_paise, low_paise, close_paise, volume
		FROM candles WHERE instrument_token = $1 ORDER BY start_at`, token)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	defer rows.Close()

	want := []candle.Candle{c, next}
	n := 0
	for rows.Next() {
		var tf string
		var got candle.Candle
		if err := rows.Scan(&tf, &got.StartAt, &got.OpenPaise, &got.HighPaise, &got.LowPaise, &got.ClosePaise, &got.Volume); err != nil {
			t.Fatalf("Scan: %v", err)
		}
		got.Token = token
		if n < len(want) && (tf != "5m" || !got.StartAt.Equal(want[n].StartAt) ||
			got.OpenPaise != want[n].OpenPaise || got.HighPaise != want[n].HighPaise ||
			got.LowPaise != want[n].LowPaise || got.ClosePaise != want[n].ClosePaise ||
			got.Volume != want[n].Volume) {
			t.Errorf("row %d = tf %q %+v, want tf \"5m\" %+v", n, tf, got, want[n])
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
