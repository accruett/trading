// Package candle builds OHLCV candles from live ticks, keeps them in memory and publishes them on the CANDLES stream.
package candle

import (
	"sync"
	"time"
)

// Candle is one OHLCV bar of one instrument; prices are in paise.
type Candle struct {
	Token      uint32
	StartAt    time.Time
	OpenPaise  int64
	HighPaise  int64
	LowPaise   int64
	ClosePaise int64
	Volume     int64
}

// TimeFrame is a candle length.
type TimeFrame int

// String is the subject/DB label of tf, e.g. "1m".
func (tf TimeFrame) String() string {
	return [...]string{"1m", "5m", "15m", "1h", "1d"}[tf]
}

// Timeframes the Builder makes.
const (
	TF1m TimeFrame = iota
	TF5m
	TF15m
	TF1h
	TF1d
	numTimeframes // must stay last: sizes the cache's array
)

// Cache holds candles per timeframe and token, oldest first; safe for concurrent use.
type Cache struct {
	mu      sync.RWMutex
	candles [numTimeframes]map[uint32][]Candle
}

// NewCache returns an empty Cache.
func NewCache() *Cache {
	c := &Cache{}
	for i := range c.candles {
		c.candles[i] = make(map[uint32][]Candle)
	}

	return c
}

// Set replaces the last candle if it has c's StartAt (still forming), else appends c.
func (cs *Cache) Set(c Candle, timeframe TimeFrame) {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	list := cs.candles[timeframe][c.Token]
	if n := len(list); n > 0 && list[n-1].StartAt.Equal(c.StartAt) {
		list[n-1] = c
		return
	}

	cs.candles[timeframe][c.Token] = append(list, c)
}

// Last returns a copy of up to n newest candles, oldest first; the last may still be forming.
func (cs *Cache) Last(tf TimeFrame, token uint32, n int) []Candle {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	list := cs.candles[tf][token]
	n = max(0, min(n, len(list)))
	return append([]Candle(nil), list[len(list)-n:]...)
}
