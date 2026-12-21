package candle_test

import (
	"sync"
	"testing"
	"time"

	"github.com/accruett/trading/internal/market/candle"
)

func TestCacheSet(t *testing.T) {
	c := candle.NewCache()
	c.Set(candle.Message{TimeFrame: candle.TF1m, Candle: candle.Candle{InstrumentID: 1, StartAt: ist(9, 15, 0), ClosePaise: 100}})
	c.Set(candle.Message{TimeFrame: candle.TF1m, Candle: candle.Candle{InstrumentID: 1, StartAt: ist(9, 15, 0), ClosePaise: 110}}) // same start: replaces
	c.Set(candle.Message{TimeFrame: candle.TF1m, Candle: candle.Candle{InstrumentID: 1, StartAt: ist(9, 16, 0), ClosePaise: 120}}) // new start: appends
	c.Set(candle.Message{TimeFrame: candle.TF1m, Candle: candle.Candle{InstrumentID: 1, StartAt: ist(9, 15, 0), ClosePaise: 130}}) // older: ignored
	c.Set(candle.Message{TimeFrame: candle.TF5m, Candle: candle.Candle{InstrumentID: 1, StartAt: ist(9, 15, 0), ClosePaise: 999}}) // other timeframe

	checkCandles(t, "1m", c.Last(candle.TF1m, 1, 10), []candle.Candle{
		{InstrumentID: 1, StartAt: ist(9, 15, 0), ClosePaise: 110},
		{InstrumentID: 1, StartAt: ist(9, 16, 0), ClosePaise: 120},
	})
}

func TestCacheLast(t *testing.T) {
	c := candle.NewCache()
	for i := range 3 {
		c.Set(candle.Message{TimeFrame: candle.TF1m, Candle: candle.Candle{InstrumentID: 1, StartAt: ist(9, 15+i, 0), ClosePaise: int64(i)}})
	}

	tests := []struct {
		name         string
		instrumentID int64
		n            int
		want         []int64 // ClosePaise of each candle, oldest first
	}{
		{"newest two", 1, 2, []int64{1, 2}},
		{"more than stored", 1, 10, []int64{0, 1, 2}},
		{"zero", 1, 0, nil},
		{"negative", 1, -1, nil},
		{"unknown token", 2, 5, nil},
	}
	for _, tt := range tests {
		got := c.Last(candle.TF1m, tt.instrumentID, tt.n)
		if len(got) != len(tt.want) {
			t.Errorf("%s: got %d candles, want %d", tt.name, len(got), len(tt.want))
			continue
		}
		for i, w := range tt.want {
			if got[i].ClosePaise != w {
				t.Errorf("%s[%d]: close %d, want %d", tt.name, i, got[i].ClosePaise, w)
			}
		}
	}

	// Last returns a copy: changing it does not change the cache.
	got := c.Last(candle.TF1m, 1, 1)
	got[0].ClosePaise = 999
	if again := c.Last(candle.TF1m, 1, 1); again[0].ClosePaise != 2 {
		t.Errorf("cache changed through Last's result: close %d, want 2", again[0].ClosePaise)
	}
}

// TestCacheConcurrent writes and reads at once, as the tick subscription and
// strategies do; `go test -race` fails it if Set or Last skip the lock.
func TestCacheConcurrent(t *testing.T) {
	c := candle.NewCache()
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := range 1000 {
			c.Set(candle.Message{TimeFrame: candle.TF1m, Candle: candle.Candle{InstrumentID: 1, StartAt: ist(9, 15, 0).Add(time.Duration(i) * time.Minute)}})
		}
	})
	wg.Go(func() {
		for range 1000 {
			_ = c.Last(candle.TF1m, 1, 20)
		}
	})
	wg.Wait()

	if got := c.Last(candle.TF1m, 1, 2000); len(got) != 1000 {
		t.Errorf("got %d candles, want 1000", len(got))
	}
}

func TestCacheClear(t *testing.T) {
	c := candle.NewCache()
	m := candle.Message{TimeFrame: candle.TF1m, Candle: candle.Candle{InstrumentID: 1, StartAt: ist(9, 15, 0), ClosePaise: 100}}
	day := candle.Message{TimeFrame: candle.TF1d, Candle: candle.Candle{InstrumentID: 2, StartAt: ist(0, 0, 0)}}
	c.Set(m)
	c.Set(day)

	c.Clear()
	checkCandles(t, "1m after Clear", c.Last(candle.TF1m, 1, 10), nil)
	checkCandles(t, "1d after Clear", c.Last(candle.TF1d, 2, 10), nil)

	c.Set(m) // still usable
	checkCandles(t, "1m set again", c.Last(candle.TF1m, 1, 10), []candle.Candle{m.Candle})
}

// minute is a 1m candle of instrument 1 with a volume of 1.
func minute(at time.Time, o, h, l, c int64) candle.Candle {
	return candle.Candle{InstrumentID: 1, StartAt: at, OpenPaise: o, HighPaise: h, LowPaise: l, ClosePaise: c, Volume: 1}
}

func TestCacheAddMinute(t *testing.T) {
	c := candle.NewCache()
	// A candle of the day before, as a warm-up leaves it: never extended.
	before := minute(ist(15, 15, 0).AddDate(0, 0, -1), 1, 1, 1, 1)
	c.Set(candle.Message{TimeFrame: candle.TF15m, Candle: before})

	first := minute(ist(9, 15, 0), 100, 110, 95, 105)
	c.AddMinute(session(0), candle.TF15m, first)
	checkCandles(t, "after one minute", c.Last(candle.TF15m, 1, 10), []candle.Candle{before, first})

	c.AddMinute(session(0), candle.TF15m, minute(ist(9, 16, 0), 105, 120, 100, 118)) // new high
	c.AddMinute(session(0), candle.TF15m, minute(ist(9, 29, 0), 118, 119, 90, 92))   // new low, after missing minutes
	c.AddMinute(session(0), candle.TF15m, minute(ist(9, 30, 0), 92, 93, 91, 93))     // next bucket

	checkCandles(t, "15m", c.Last(candle.TF15m, 1, 10), []candle.Candle{
		before,
		{InstrumentID: 1, StartAt: ist(9, 15, 0), OpenPaise: 100, HighPaise: 120, LowPaise: 90, ClosePaise: 92, Volume: 3},
		minute(ist(9, 30, 0), 92, 93, 91, 93),
	})
	checkCandles(t, "5m, not asked for", c.Last(candle.TF5m, 1, 10), nil)
}

// TestCacheAddMinuteInstruments: minutes of two instruments that arrive in
// turns build two separate candles.
func TestCacheAddMinuteInstruments(t *testing.T) {
	c := candle.NewCache()
	for i := range 3 {
		for id := int64(1); id <= 2; id++ {
			m := minute(ist(9, 15+i, 0), id*100, id*100, id*100, id*100)
			m.InstrumentID = id
			c.AddMinute(session(0), candle.TF5m, m)
		}
	}
	for id := int64(1); id <= 2; id++ {
		checkCandles(t, "5m", c.Last(candle.TF5m, id, 10), []candle.Candle{
			{InstrumentID: id, StartAt: ist(9, 15, 0), OpenPaise: id * 100, HighPaise: id * 100, LowPaise: id * 100, ClosePaise: id * 100, Volume: 3},
		})
	}
}

// TestCacheAddMinuteSession: a full session gives the same buckets as the
// Builder: counted from the open, a short last 1h, and 1d from 00:00 IST.
func TestCacheAddMinuteSession(t *testing.T) {
	tests := []struct {
		tf         candle.TimeFrame
		count      int
		lastStart  time.Time
		lastVolume int64 // minutes in the last candle
	}{
		{candle.TF1m, 375, ist(15, 29, 0), 1},
		{candle.TF5m, 75, ist(15, 25, 0), 5},
		{candle.TF15m, 25, ist(15, 15, 0), 15},
		{candle.TF1h, 7, ist(15, 15, 0), 15},
		{candle.TF1d, 1, ist(0, 0, 0), 375},
	}
	s := session(0)
	for _, tt := range tests {
		c := candle.NewCache()
		for at := s.OpenAt; at.Before(s.CloseAt); at = at.Add(time.Minute) {
			c.AddMinute(s, tt.tf, minute(at, 100, 100, 100, 100))
		}
		got := c.Last(tt.tf, 1, 1000)
		if len(got) != tt.count {
			t.Errorf("%s: got %d candles, want %d", tt.tf, len(got), tt.count)
			continue
		}
		if last := got[len(got)-1]; !last.StartAt.Equal(tt.lastStart) || last.Volume != tt.lastVolume {
			t.Errorf("%s: last candle starts %s with %d minutes, want %s with %d", tt.tf, last.StartAt, last.Volume, tt.lastStart, tt.lastVolume)
		}
	}
}
