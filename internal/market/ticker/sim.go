package ticker

import (
	"context"
	"math"
	"math/rand/v2"
	"time"

	"github.com/accruett/trading/internal/config"
)

const (
	// simTickPaise is the price grid the simulator rounds to (NSE equity tick, ₹0.05).
	simTickPaise = 5
	// simMaxMove is the largest relative price move per tick (0.05%).
	simMaxMove = 0.0005
	// simMaxVolume is the most volume one simulated tick adds.
	simMaxVolume = 100
	// kiteSegmentIndices is the exchange segment (low byte of a Kite
	// instrument token) of indices such as NIFTY 50 and SENSEX.
	kiteSegmentIndices = 9
)

// Simulated returns a Stream of made-up ticks for development without a
// broker subscription: every interval, one tick per token, with the price on
// a random walk from a start derived from the token (₹100 to ₹5,000). Volume
// grows through the day and resets at IST midnight, like Kite's volume traded
// today; it stays 0 for indices, as on Kite. OI is 0. It runs until ctx is
// cancelled.
func Simulated(interval time.Duration) Stream {
	return func(ctx context.Context, tokens []uint32, onTick func(Tick)) error {
		price := make(map[uint32]int64, len(tokens))
		volume := make(map[uint32]uint32, len(tokens))
		for _, tok := range tokens {
			price[tok] = simStartPaise(tok)
		}
		day := time.Now().In(config.IST).Format(time.DateOnly)

		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return nil
			case now := <-t.C:
				if d := now.In(config.IST).Format(time.DateOnly); d != day {
					day = d
					clear(volume)
				}
				for _, tok := range tokens {
					price[tok] = simStep(price[tok], rand.Float64()*2-1) //nolint:gosec // simulated prices, not security
					if !simIsIndex(tok) {
						volume[tok] += uint32(rand.IntN(simMaxVolume)) + 1 //nolint:gosec // simulated volume, not security
					}
					onTick(Tick{Token: tok, LTPPaise: price[tok], Volume: volume[tok], At: now.UTC()})
				}
			}
		}
	}
}

// simIsIndex reports whether token is a Kite index token (no volume).
func simIsIndex(token uint32) bool {
	return token&0xff == kiteSegmentIndices
}

// simStartPaise is a token's starting price: fixed per token, ₹100 to ₹5,000
// in whole rupees.
func simStartPaise(token uint32) int64 {
	return 10_000 + int64(token%4901)*100
}

// simStep moves price by r (in [-1, 1]) times the largest move, counted in
// whole ticks and rounded symmetrically, so the walk has no drift. The largest
// move is simMaxMove of the price but at least one tick, so low prices still
// move. The result never goes below one tick.
func simStep(price int64, r float64) int64 {
	maxTicks := max(float64(price)*simMaxMove/simTickPaise, 1)
	p := price + int64(math.Round(r*maxTicks))*simTickPaise
	return max(p, simTickPaise)
}
