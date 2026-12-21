package candle

import (
	"testing"
	"time"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/ticker"
)

// row is a stored candle of instrument 1.
func row(tf string, start time.Time, o, h, l, c, v int64) db.Candle {
	return db.Candle{InstrumentID: 1, Timeframe: tf, StartAt: start,
		OpenPaise: o, HighPaise: h, LowPaise: l, ClosePaise: c, Volume: v}
}

// formingOf returns the forming candle of tf in s, failing if there is none.
func formingOf(t *testing.T, s snapshot, tf TimeFrame) Candle {
	t.Helper()
	for _, m := range s.formingCandles {
		if m.TimeFrame == tf {
			return m.Candle
		}
	}
	t.Fatalf("no forming %s candle in %+v", tf, s.formingCandles)
	return Candle{}
}

// TestSeedKeepsOnlyOpenBuckets: rows whose bucket is still open at now (closeGrace
// included) become forming candles; closed ones are left alone.
func TestSeedKeepsOnlyOpenBuckets(t *testing.T) {
	b := snapBuilder()
	now := snapAt(14, 0, 1) // 13:59 bucket ended 1 s ago: still in grace

	if err := b.seed([]db.Candle{
		row("1m", snapAt(9, 20, 0), 1, 1, 1, 1, 1),   // ended hours ago
		row("1m", snapAt(13, 59, 0), 1, 1, 1, 1, 1),  // in grace
		row("5m", snapAt(13, 55, 0), 1, 1, 1, 1, 1),  // in grace
		row("15m", snapAt(13, 45, 0), 1, 1, 1, 1, 1), // in grace
		row("1h", snapAt(13, 15, 0), 1, 1, 1, 1, 1),
		row("1d", snapAt(0, 0, 0), 1, 1, 1, 1, 1),
	}, now); err != nil {
		t.Fatalf("seed: %v", err)
	}

	s := b.snapshot(now, true)
	checkMessages(t, "closed", s.closedCandles)
	checkMessages(t, "forming", s.formingCandles,
		msg(TF1m, snapAt(13, 59, 0)), msg(TF5m, snapAt(13, 55, 0)),
		msg(TF15m, snapAt(13, 45, 0)), msg(TF1h, snapAt(13, 15, 0)), msg(TF1d, snapAt(0, 0, 0)))

	// Past the grace, the in-grace ones close by time like any other candle.
	s = b.snapshot(snapAt(14, 0, 2), true)
	checkMessages(t, "closed after grace", s.closedCandles,
		msg(TF1m, snapAt(13, 59, 0)), msg(TF5m, snapAt(13, 55, 0)), msg(TF15m, snapAt(13, 45, 0)))
}

// TestSeedThenTickExtendsStoredCandle: after a restart, ticks extend the stored
// candle instead of replacing it: open kept, high/low only widen, volume only
// grows (the first tick sets the baseline and adds 0).
func TestSeedThenTickExtendsStoredCandle(t *testing.T) {
	b := snapBuilder()
	if err := b.seed([]db.Candle{
		row("1m", snapAt(14, 0, 0), 100, 150, 90, 120, 500),
		row("1d", snapAt(0, 0, 0), 200, 300, 50, 120, 9000),
	}, snapAt(14, 0, 5)); err != nil {
		t.Fatalf("seed: %v", err)
	}

	b.BuildFromTick(ticker.Tick{InstrumentID: 1, LTPPaise: 160, Volume: 70000, At: snapAt(14, 0, 10)})
	b.BuildFromTick(ticker.Tick{InstrumentID: 1, LTPPaise: 80, Volume: 70010, At: snapAt(14, 0, 20)})

	s := b.snapshot(snapAt(14, 0, 30), true)
	for _, tc := range []struct {
		tf   TimeFrame
		want Candle
	}{
		{TF1m, Candle{InstrumentID: 1, StartAt: snapAt(14, 0, 0), OpenPaise: 100, HighPaise: 160, LowPaise: 80, ClosePaise: 80, Volume: 510}},
		{TF1d, Candle{InstrumentID: 1, StartAt: snapAt(0, 0, 0), OpenPaise: 200, HighPaise: 300, LowPaise: 50, ClosePaise: 80, Volume: 9010}},
		// Not stored: built from the ticks alone, as before.
		{TF5m, Candle{InstrumentID: 1, StartAt: snapAt(14, 0, 0), OpenPaise: 160, HighPaise: 160, LowPaise: 80, ClosePaise: 80, Volume: 10}},
	} {
		got := formingOf(t, s, tc.tf)
		if !got.StartAt.Equal(tc.want.StartAt) {
			t.Errorf("%s starts at %s, want %s", tc.tf, got.StartAt, tc.want.StartAt)
		}
		got.StartAt = tc.want.StartAt // compared above
		if got != tc.want {
			t.Errorf("%s = %+v, want %+v", tc.tf, got, tc.want)
		}
	}
}

// TestSeedUnknownTimeframe: a row with a timeframe the builder does not make is an error.
func TestSeedUnknownTimeframe(t *testing.T) {
	b := snapBuilder()
	if err := b.seed([]db.Candle{row("2m", snapAt(14, 0, 0), 1, 1, 1, 1, 1)}, snapAt(14, 0, 5)); err == nil {
		t.Fatal("seed: want error for timeframe 2m")
	}
}

// TestSeedHandsOutOnce: a seeded candle counts as changed, so the first normal
// snapshot after a restart publishes it, and the next one does not.
func TestSeedHandsOutOnce(t *testing.T) {
	b := snapBuilder()
	now := snapAt(14, 0, 30)
	if err := b.seed([]db.Candle{row("1h", snapAt(13, 15, 0), 1, 1, 1, 1, 1)}, now); err != nil {
		t.Fatalf("seed: %v", err)
	}

	s := b.snapshot(now, false)
	checkMessages(t, "first snapshot", s.formingCandles, msg(TF1h, snapAt(13, 15, 0)))

	s = b.snapshot(now.Add(time.Second), false)
	checkMessages(t, "second snapshot", s.formingCandles)
}
