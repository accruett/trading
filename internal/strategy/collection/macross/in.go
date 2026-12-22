package macross

import (
	"time"

	"github.com/accruett/trading/internal/strategy"
)

// In returns an entry signal for each instrument whose SMAs crossed in
// Params.Direction on the newest closed candle at now.
func (s *Strategy) In(now time.Time) (result []strategy.Signal) {
	for _, id := range s.instrumentIDs {
		if !s.crossed(id, s.params.Direction, now) {
			continue
		}

		result = append(result, strategy.Signal{
			InstrumentID: id,
			Action:       strategy.Enter,
			Side:         s.params.Direction,
			Reason:       "SMA cross",
		})
	}

	return result
}
