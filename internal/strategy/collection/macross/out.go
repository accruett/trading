package macross

import (
	"time"

	"github.com/accruett/trading/internal/strategy"
)

// Out returns an exit signal for each of instrumentIDs whose SMAs crossed
// against Params.Direction on the newest closed candle at now.
func (s *Strategy) Out(now time.Time, instrumentIDs []int64) (result []strategy.Signal) {
	opposite := strategy.Short
	if s.params.Direction == strategy.Short {
		opposite = strategy.Long
	}

	for _, id := range instrumentIDs {
		if !s.crossed(id, opposite, now) {
			continue
		}

		result = append(result, strategy.Signal{
			InstrumentID: id,
			Action:       strategy.Exit,
			Side:         s.params.Direction,
			Reason:       "opposite SMA cross",
		})
	}

	return result
}
