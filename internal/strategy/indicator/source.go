// Package indicator computes technical indicators from candles. Indicators
// are pure functions: they read a slice of candles, oldest first, and keep no
// state between calls.
package indicator

import "github.com/accruett/trading/internal/market/candle"

// Source picks the price an indicator reads from each candle.
type Source int

// Sources an indicator can read.
const (
	Open Source = iota
	High
	Low
	Close
	HL2   // (high + low) / 2
	HLC3  // (high + low + close) / 3
	OHLC4 // (open + high + low + close) / 4
)

// Value returns src's price for c, in paise (fractional for the averages).
func (src Source) Value(c candle.Candle) float64 {
	o, h, l, cl := float64(c.OpenPaise), float64(c.HighPaise), float64(c.LowPaise), float64(c.ClosePaise)
	switch src {
	case Open:
		return o
	case High:
		return h
	case Low:
		return l
	case HL2:
		return (h + l) / 2
	case HLC3:
		return (h + l + cl) / 3
	case OHLC4:
		return (o + h + l + cl) / 4
	default:
		return cl
	}
}
