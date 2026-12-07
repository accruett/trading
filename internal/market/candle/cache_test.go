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
