package indicator

import "github.com/accruett/trading/internal/market/candle"

// SMA returns the simple moving average of src over the last length candles,
// in paise. ok is false when length is below 1 or there are fewer than length
// candles.
func SMA(candles []candle.Candle, length int, src Source) (value float64, ok bool) {
	if length < 1 || len(candles) < length {
		return 0, false
	}
	var sum float64
	for _, c := range candles[len(candles)-length:] {
		sum += src.Value(c)
	}
	return sum / float64(length), true
}
