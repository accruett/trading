package macross

import (
	"time"

	"github.com/accruett/trading/internal/strategy"
)

// Out returns an exit signal for each open trade of trades whose instrument's
// SMAs crossed against Params.Direction on the newest closed candle at now.
func (s *Strategy) Out(now time.Time, trades []strategy.Trade) (result []strategy.Signal) {
	opposite := strategy.Short
	if s.params.Direction == strategy.Short {
		opposite = strategy.Long
	}

	for _, t := range trades {
		if !t.IsOpen() {
			continue
		}
		if _, ok := s.crossed(t.InstrumentID, opposite, now); !ok {
			continue
		}

		result = append(result, strategy.Signal{
			InstrumentID: t.InstrumentID,
			Action:       strategy.Exit,
			Side:         s.params.Direction,
			Reason:       "opposite SMA cross",
		})
	}

	return result
}
