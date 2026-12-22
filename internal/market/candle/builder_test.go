package candle_test

import (
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/market/calendar"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/market/ticker"
)

// ist is a time on 2026-11-24 (a Tuesday) in IST.
func ist(h, m, s int) time.Time {
	return time.Date(2026, 11, 24, h, m, s, 0, config.IST)
}

// session is a normal 09:15–15:30 IST session on day (a 2026-11-24 offset).
func session(day int) calendar.Session {
	return calendar.Session{
		OpenAt:  ist(9, 15, 0).AddDate(0, 0, day),
		CloseAt: ist(15, 30, 0).AddDate(0, 0, day),
	}
}

// newBuilder returns a Builder with session(0) set.
func newBuilder() *candle.Builder {
	b := candle.NewBuilder()
	b.SetSession(session(0))
	return b
}

// builtCandles is every candle b has built, by timeframe and instrument id, oldest
// first. It snapshots at the open, so no candle is closed by time; call it once per test.
func builtCandles(b *candle.Builder) map[candle.TimeFrame]map[int64][]candle.Candle {
	built := make(map[candle.TimeFrame]map[int64][]candle.Candle)
	for _, m := range b.SnapshotMessages(ist(9, 15, 0)) {
		if built[m.TimeFrame] == nil {
			built[m.TimeFrame] = make(map[int64][]candle.Candle)
		}
		built[m.TimeFrame][m.InstrumentID] = append(built[m.TimeFrame][m.InstrumentID], m.Candle)
	}
	return built
}

// checkCandles fails unless got equals want, candle by candle.
func checkCandles(t *testing.T, name string, got, want []candle.Candle) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: got %d candles %+v, want %d %+v", name, len(got), got, len(want), want)
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.InstrumentID != w.InstrumentID || !g.StartAt.Equal(w.StartAt) ||
			g.OpenPaise != w.OpenPaise || g.HighPaise != w.HighPaise ||
			g.LowPaise != w.LowPaise || g.ClosePaise != w.ClosePaise || g.Volume != w.Volume {
			t.Errorf("%s[%d] = %+v, want %+v", name, i, g, w)
		}
	}
}

func TestBuildFromTick(t *testing.T) {
	b := newBuilder()

	for _, tk := range []ticker.Tick{
		{InstrumentID: 1, LTPPaise: 999, Volume: 1, At: ist(9, 14, 59)},  // before open: dropped
		{InstrumentID: 1, LTPPaise: 100, Volume: 10, At: ist(9, 15, 0)},  // first seen: volume 0
		{InstrumentID: 1, LTPPaise: 120, Volume: 15, At: ist(9, 15, 30)}, // new high
		{InstrumentID: 2, LTPPaise: 500, Volume: 7, At: ist(9, 15, 31)},  // other token: own candles
		{InstrumentID: 1, LTPPaise: 90, Volume: 18, At: ist(9, 15, 40)},  // new low, close
		{InstrumentID: 1, LTPPaise: 110, Volume: 20, At: ist(9, 16, 5)},  // next minute: new 1m candle
		{InstrumentID: 1, LTPPaise: 50, Volume: 25, At: ist(9, 15, 59)},  // late for 1m, counts for 5m and up
		{InstrumentID: 1, LTPPaise: 999, Volume: 30, At: ist(15, 30, 0)}, // at close: dropped
	} {
		b.BuildFromTick(tk)
	}

	built := builtCandles(b)
	checkCandles(t, "1m", built[candle.TF1m][1], []candle.Candle{
		{InstrumentID: 1, StartAt: ist(9, 15, 0), OpenPaise: 100, HighPaise: 120, LowPaise: 90, ClosePaise: 90, Volume: 8},
		{InstrumentID: 1, StartAt: ist(9, 16, 0), OpenPaise: 110, HighPaise: 110, LowPaise: 110, ClosePaise: 110, Volume: 2},
	})
	// Close is the last tick received, so the late 09:15:59 tick sets it.
	sameBar := []candle.Candle{
		{InstrumentID: 1, StartAt: ist(9, 15, 0), OpenPaise: 100, HighPaise: 120, LowPaise: 50, ClosePaise: 50, Volume: 15},
	}
	for _, tf := range []struct {
		name string
		tf   candle.TimeFrame
	}{{"5m", candle.TF5m}, {"15m", candle.TF15m}, {"1h", candle.TF1h}} {
		checkCandles(t, tf.name, built[tf.tf][1], sameBar)
	}
	day := sameBar[0]
	day.StartAt = ist(0, 0, 0) // 1d starts at 00:00 IST
	checkCandles(t, "1d", built[candle.TF1d][1], []candle.Candle{day})
	checkCandles(t, "instrument 2 1m", built[candle.TF1m][2], []candle.Candle{
		{InstrumentID: 2, StartAt: ist(9, 15, 0), OpenPaise: 500, HighPaise: 500, LowPaise: 500, ClosePaise: 500},
	})
}

func TestBuildFromTickBuckets(t *testing.T) {
	// Buckets count from the 09:15 open, so 1h candles start at 09:15, 10:15, …
	tests := []struct {
		at   time.Time
		tf   candle.TimeFrame
		want time.Time
	}{
		{ist(9, 29, 59), candle.TF1m, ist(9, 29, 0)},
		{ist(9, 29, 59), candle.TF5m, ist(9, 25, 0)},
		{ist(9, 29, 59), candle.TF15m, ist(9, 15, 0)},
		{ist(9, 30, 0), candle.TF15m, ist(9, 30, 0)},
		{ist(10, 14, 59), candle.TF1h, ist(9, 15, 0)},
		{ist(10, 15, 0), candle.TF1h, ist(10, 15, 0)},
		{ist(15, 29, 59), candle.TF1h, ist(15, 15, 0)}, // last hour is 15 min long
		{ist(15, 29, 59), candle.TF1d, ist(0, 0, 0)},   // 1d starts at 00:00 IST, like Kite's day candles
	}
	for _, tt := range tests {
		b := newBuilder()
		b.BuildFromTick(ticker.Tick{InstrumentID: 1, LTPPaise: 100, At: tt.at})

		got := builtCandles(b)[tt.tf][1]
		if len(got) != 1 || !got[0].StartAt.Equal(tt.want) {
			t.Errorf("tick at %s, timeframe %d: candles %+v, want one starting %s",
				tt.at.Format(time.TimeOnly), tt.tf, got, tt.want.Format(time.TimeOnly))
		}
	}
}

// TestBuildFromTickLateVolume: a late tick carries an older, lower day total.
// It must not lower the baseline, or the next tick counts volume twice.
func TestBuildFromTickLateVolume(t *testing.T) {
	b := newBuilder()
	for _, tk := range []ticker.Tick{
		{InstrumentID: 1, LTPPaise: 100, Volume: 10, At: ist(9, 16, 0)}, // baseline 10
		{InstrumentID: 1, LTPPaise: 100, Volume: 20, At: ist(9, 16, 5)}, // +10
		{InstrumentID: 1, LTPPaise: 100, Volume: 18, At: ist(9, 16, 3)}, // late, lower total: +0
		{InstrumentID: 1, LTPPaise: 100, Volume: 22, At: ist(9, 16, 9)}, // +2, not +4
	} {
		b.BuildFromTick(tk)
	}

	got := builtCandles(b)[candle.TF1m][1]
	if len(got) != 1 || got[0].Volume != 12 {
		t.Errorf("1m candles %+v, want one with volume 12", got)
	}
}

func TestBuildFromTickNoSession(t *testing.T) {
	b := candle.NewBuilder() // SetSession never called

	b.BuildFromTick(ticker.Tick{InstrumentID: 1, LTPPaise: 100, At: ist(10, 0, 0)})

	if got := builtCandles(b); len(got) != 0 {
		t.Errorf("candles without a session = %+v, want none", got)
	}
}

func TestBuildFromTickNextSession(t *testing.T) {
	b := newBuilder()
	b.BuildFromTick(ticker.Tick{InstrumentID: 1, LTPPaise: 100, Volume: 5000, At: ist(15, 0, 0)})
	b.BuildFromTick(ticker.Tick{InstrumentID: 1, LTPPaise: 110, Volume: 6000, At: ist(15, 1, 0)})

	b.SetSession(session(1))
	next := ist(10, 0, 0).AddDate(0, 0, 1)
	b.BuildFromTick(ticker.Tick{InstrumentID: 1, LTPPaise: 120, Volume: 40, At: next}) // day total restarted
	b.BuildFromTick(ticker.Tick{InstrumentID: 1, LTPPaise: 130, Volume: 70, At: next.Add(time.Second)})

	checkCandles(t, "1d", builtCandles(b)[candle.TF1d][1], []candle.Candle{
		{InstrumentID: 1, StartAt: ist(0, 0, 0), OpenPaise: 100, HighPaise: 110, LowPaise: 100, ClosePaise: 110, Volume: 1000},
		{InstrumentID: 1, StartAt: ist(0, 0, 0).AddDate(0, 0, 1), OpenPaise: 120, HighPaise: 130, LowPaise: 120, ClosePaise: 130, Volume: 30},
	})
}

// 2026-11-25 is a Wednesday with a normal 09:15-15:30 session; 2026-11-28 a Saturday.
func TestClosesAt(t *testing.T) {
	at := func(day, h, m, s int) time.Time { return time.Date(2026, 11, day, h, m, s, 0, config.IST) }
	for name, tc := range map[string]struct {
		tf   candle.TimeFrame
		now  time.Time
		want bool
	}{
		"1m at its end":                  {candle.TF1m, at(25, 9, 16, 0), true},
		"1m at the open":                 {candle.TF1m, at(25, 9, 15, 0), false},
		"5m at the open":                 {candle.TF5m, at(25, 9, 15, 0), false},
		"5m inside the first candle":     {candle.TF5m, at(25, 9, 16, 0), false},
		"5m at the first candle's end":   {candle.TF5m, at(25, 9, 20, 0), true},
		"5m later in the closing minute": {candle.TF5m, at(25, 9, 20, 59), true},
		"5m a minute after the end":      {candle.TF5m, at(25, 9, 21, 0), false},
		"5m at the close":                {candle.TF5m, at(25, 15, 30, 0), true},
		"5m after the close":             {candle.TF5m, at(25, 15, 35, 0), false},
		"15m at its end":                 {candle.TF15m, at(25, 9, 30, 0), true},
		"15m inside":                     {candle.TF15m, at(25, 9, 35, 0), false},
		"1h counts from the open":        {candle.TF1h, at(25, 10, 15, 0), true},
		"1h on the clock hour":           {candle.TF1h, at(25, 10, 0, 0), false},
		"last 1h, cut by the close":      {candle.TF1h, at(25, 15, 30, 0), true},
		"1d during the session":          {candle.TF1d, at(25, 15, 29, 0), false},
		"1d at the close":                {candle.TF1d, at(25, 15, 30, 0), true},
		"no session":                     {candle.TF5m, at(28, 9, 20, 0), false},
		"now in UTC":                     {candle.TF1h, at(25, 10, 15, 0).UTC(), true},
	} {
		if got := candle.ClosesAt(tc.tf, tc.now); got != tc.want {
			t.Errorf("%s: ClosesAt = %v, want %v", name, got, tc.want)
		}
	}
}
