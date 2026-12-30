package macross

import (
	"time"

	"github.com/accruett/trading/internal/strategy"
)

// Out returns an exit signal for each open trade of trades whose instrument's
// fast SMA is on the wrong side of the slow one on the newest closed candle at
// now: below it for a long, above it for a short. It looks at the side and not
// at the cross, so an exit missed when they crossed is given on a later call.
func (s *Strategy) Out(now time.Time, trades []strategy.Trade) (result []strategy.Signal) {
	for _, t := range trades {
		if !t.IsOpen() || !s.wrongSide(t.InstrumentID, now) {
			continue
		}

		result = append(result, strategy.Signal{
			InstrumentID: t.InstrumentID,
			Action:       strategy.Exit,
			Side:         s.params.Direction,
			Reason:       "SMAs on the wrong side",
		})
	}

	return result
}

// wrongSide reports whether the instrument's fast SMA is against
// Params.Direction on the newest closed candle at now.
func (s *Strategy) wrongSide(id int64, now time.Time) bool {
	_, fast, slow, ok := s.smas(id, now)
	if !ok {
		return false
	}
	if s.params.Direction == strategy.Short {
		return fast[1] > slow[1]
	}
	return fast[1] < slow[1]
}
