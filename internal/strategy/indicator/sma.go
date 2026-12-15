package indicator

import "github.com/accruett/trading/internal/market/candle"

// SMAParams are the inputs to SMA.
type SMAParams struct {
	Candles []candle.Candle // oldest first
	Length  int             // window size, in candles
	Src     Source          // price each candle contributes
}

// SMA returns the simple moving average of src at every candle that has
// length candles behind it (itself included), oldest first, in paise: one
// value per candle from index length-1 on, so len(Candles)-Length+1 values.
// The last element is the SMA at the newest candle. To get up to k values,
// pass Length+k-1 candles. SMA returns nil when length is below 1 or there are
// fewer than length candles.
func SMA(params SMAParams) []float64 {
	n := params.Length
	if n < 1 || len(params.Candles) < n {
		return nil
	}

	values := make([]float64, 0, len(params.Candles)-n+1)
	var sum float64
	for i, c := range params.Candles {
		sum += params.Src.Value(c)
		if i >= n {
			sum -= params.Src.Value(params.Candles[i-n])
		}
		if i >= n-1 {
			values = append(values, sum/float64(n))
		}
	}
	return values
}
