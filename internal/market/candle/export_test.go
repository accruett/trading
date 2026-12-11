package candle

import "time"

// SnapshotMessages lets candle_test read a Builder: snapshot's closed candles, then the forming ones.
func (b *Builder) SnapshotMessages(now time.Time) []Message {
	s := b.snapshot(now, true)
	return append(s.closedCandles, s.formingCandles...)
}

// TestStream lets candle_test use testStream.
var TestStream = testStream
