package candle

import "sync"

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

// Set replaces the last candle if it has c's StartAt (still forming), else appends c.
func (cs *Cache) Set(c Candle, timeframe TimeFrame) {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	list := cs.candles[timeframe][c.InstrumentID]
	if n := len(list); n > 0 && list[n-1].StartAt.Equal(c.StartAt) {
		list[n-1] = c
		return
	}

	cs.candles[timeframe][c.InstrumentID] = append(list, c)
}

// Last returns a copy of up to n newest candles, oldest first; the last may still be forming.
func (cs *Cache) Last(tf TimeFrame, instrumentID int64, n int) []Candle {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	list := cs.candles[tf][instrumentID]
	n = max(0, min(n, len(list)))
	return append([]Candle(nil), list[len(list)-n:]...)
}
