package candle

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/calendar"
)

// Cache holds candles per timeframe and instrument id, oldest first; safe for concurrent use.
type Cache struct {
	mu      sync.RWMutex
	candles [numTimeframes]map[int64][]Candle
}

// NewCache returns an empty Cache.
func NewCache() *Cache {
	c := &Cache{}
	for i := range c.candles {
		c.candles[i] = make(map[int64][]Candle)
	}

	return c
}

// Set replaces the last candle if it has m's StartAt (still forming) and appends
// m if it is newer; an older m is ignored, so the list stays in order.
func (cs *Cache) Set(m Message) {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	list := cs.candles[m.TimeFrame][m.InstrumentID]
	if n := len(list); n > 0 {
		switch last := list[n-1].StartAt; {
		case m.StartAt.Equal(last):
			list[n-1] = m.Candle
			return
		case m.StartAt.Before(last):
			return
		}
	}

	cs.candles[m.TimeFrame][m.InstrumentID] = append(list, m.Candle)
}

// Last returns a copy of up to n newest candles, oldest first; the last may still be forming.
func (cs *Cache) Last(tf TimeFrame, instrumentID int64, n int) []Candle {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	list := cs.candles[tf][instrumentID]
	n = max(0, min(n, len(list)))
	return append([]Candle(nil), list[len(list)-n:]...)
}

// AddMinute adds the 1m candle m of session s to m's instrument in timeframe
// tf: it extends the newest candle if m falls in its bucket, else starts a new
// one. Call it in time order, once per candle, from one goroutine.
func (cs *Cache) AddMinute(s calendar.Session, tf TimeFrame, m Candle) {
	c := m
	c.StartAt = bucketStart(s, m.StartAt, tf)

	if last := cs.Last(tf, m.InstrumentID, 1); len(last) == 1 && last[0].StartAt.Equal(c.StartAt) {
		c.OpenPaise = last[0].OpenPaise
		c.HighPaise = max(last[0].HighPaise, m.HighPaise)
		c.LowPaise = min(last[0].LowPaise, m.LowPaise)
		c.Volume += last[0].Volume
	}

	cs.Set(Message{TimeFrame: tf, Candle: c})
}

// / replace swaps in the candles of fresh, which must not be used afterwards.
func (cs *Cache) replace(fresh *Cache) {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	cs.candles = fresh.candles
}

// WarmUp fills the cache with the newest stored candles that start before
// before: for each timeframe in counts, as many per instrument as it says.
// Call it before anything else fills the cache, as Set ignores older candles.
func (cs *Cache) WarmUp(ctx context.Context, q *db.Queries, counts map[TimeFrame]int, instrumentIDs []int64, before time.Time) error {
	for tf, count := range counts {
		rows, err := q.ListCandlesBefore(ctx, db.ListCandlesBeforeParams{
			InstrumentIds: instrumentIDs,
			Timeframe:     tf.String(),
			Before:        before,
			PerInstrument: int64(count),
		})
		if err != nil {
			return fmt.Errorf("list %s candles for warm-up: %w", tf, err)
		}

		// The rows come oldest first, the order Set needs.
		for _, r := range rows {
			cs.Set(Message{TimeFrame: tf, Candle: FromRow(r)})
		}
	}

	return nil
}
