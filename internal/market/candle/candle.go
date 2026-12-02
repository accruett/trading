// Package candle builds OHLCV candles from live ticks and upserts them into the candles table every second,
// overwrites them with the broker's historical candles daily, and serves the stored ones to the UI.
package candle

import (
	"fmt"
	"sync"
	"time"
)

// Candle is one OHLCV bar of one instrument; prices are in paise.
type Candle struct {
	InstrumentID int64     `json:"instrument_id"`
	StartAt      time.Time `json:"start_at"`
	OpenPaise    int64     `json:"open_paise"`
	HighPaise    int64     `json:"high_paise"`
	LowPaise     int64     `json:"low_paise"`
	ClosePaise   int64     `json:"close_paise"`
	Volume       int64     `json:"volume"`
}

// Message is one candle with its timeframe, as a snapshot hands it out.
type Message struct {
	TimeFrame TimeFrame `json:"tf"`
	Candle
}

// TimeFrame is a candle length; in JSON it is its label, e.g. "1m".
type TimeFrame int

var labels = [...]string{"1m", "5m", "15m", "1h", "1d"}

// String is the subject/DB label of tf, e.g. "1m".
func (tf TimeFrame) String() string {
	return labels[tf]
}

// MarshalText encodes tf as its label.
func (tf TimeFrame) MarshalText() ([]byte, error) {
	return []byte(tf.String()), nil
}

// UnmarshalText decodes a label such as "1m".
func (tf *TimeFrame) UnmarshalText(b []byte) error {
	for i, l := range labels {
		if l == string(b) {
			*tf = TimeFrame(i)
			return nil
		}
	}
	return fmt.Errorf("unknown timeframe %q", b)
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
