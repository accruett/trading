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

// Clear removes every candle.
func (cs *Cache) Clear() {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	for i := range cs.candles {
		clear(cs.candles[i])
	}
}
