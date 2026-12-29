// Package candle builds OHLCV candles from live ticks, publishes them to the SNAPSHOT stream every 100 ms
// and upserts them into the candles table every second, overwrites them with the broker's historical candles daily, and serves the stored ones to the UI.
package candle

import (
	"fmt"
	"time"

	"github.com/accruett/trading/internal/db"
)

// Timeframes the Builder makes.
const (
	TF1m TimeFrame = iota
	TF5m
	TF15m
	TF1h
	TF1d
	numTimeframes // must stay last: sizes the per-timeframe arrays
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

// FromRow is r without its timeframe.
func FromRow(r db.Candle) Candle {
	return Candle{
		InstrumentID: r.InstrumentID,
		StartAt:      r.StartAt,
		OpenPaise:    r.OpenPaise,
		HighPaise:    r.HighPaise,
		LowPaise:     r.LowPaise,
		ClosePaise:   r.ClosePaise,
		Volume:       r.Volume,
	}
}
