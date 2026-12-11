package candle

import (
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/market/calendar"
	"github.com/accruett/trading/internal/market/ticker"
)

// snapAt is a time on 2026-11-24 (a Tuesday) in IST.
func snapAt(h, m, s int) time.Time {
	return time.Date(2026, 11, 24, h, m, s, 0, config.IST)
}

// snapBuilder returns a Builder for the 09:15–15:30 session of 2026-11-24.
func snapBuilder() *Builder {
	b := NewBuilder()
	b.SetSession(calendar.Session{OpenAt: snapAt(9, 15, 0), CloseAt: snapAt(15, 30, 0)})
	return b
}

// tick is a tick of instrument 1.
func tick(ltp int64, at time.Time) ticker.Tick {
	return ticker.Tick{InstrumentID: 1, LTPPaise: ltp, At: at}
}

// checkMessages fails unless got holds want's timeframes and start times, in order.
func checkMessages(t *testing.T, name string, got []Message, want ...Message) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: got %d messages %+v, want %d %+v", name, len(got), got, len(want), want)
	}
	for i := range want {
		if got[i].TimeFrame != want[i].TimeFrame || !got[i].StartAt.Equal(want[i].StartAt) ||
			got[i].InstrumentID != want[i].InstrumentID {
			t.Errorf("%s[%d] = %s %d %s, want %s %d %s", name, i,
				got[i].TimeFrame, got[i].InstrumentID, got[i].StartAt.Format(time.TimeOnly),
				want[i].TimeFrame, want[i].InstrumentID, want[i].StartAt.Format(time.TimeOnly))
		}
	}
}

// msg is a candle of instrument 1; checkMessages compares only its timeframe and start.
func msg(tf TimeFrame, start time.Time) Message {
	return Message{TimeFrame: tf, Candle: Candle{InstrumentID: 1, StartAt: start}}
}

// TestSnapshotClosesHangingCandle: an instrument that stops ticking still gets its
// candle closed once its bucket ends (plus closeGrace), and only once.
func TestSnapshotClosesHangingCandle(t *testing.T) {
	b := snapBuilder()
	b.BuildFromTick(tick(100, snapAt(9, 20, 10)))

	s := b.snapshot(snapAt(9, 20, 30), true)
	checkMessages(t, "closed before 09:21", s.closedCandles)
	checkMessages(t, "forming before 09:21", s.formingCandles,
		msg(TF1m, snapAt(9, 20, 0)), msg(TF5m, snapAt(9, 20, 0)),
		msg(TF15m, snapAt(9, 15, 0)), msg(TF1h, snapAt(9, 15, 0)), msg(TF1d, snapAt(0, 0, 0)))

	s = b.snapshot(snapAt(9, 21, 1), true) // bucket ended, still inside closeGrace
	checkMessages(t, "closed at 09:21:01", s.closedCandles)

	s = b.snapshot(snapAt(9, 21, 2), true) // exactly bucket end + closeGrace
	checkMessages(t, "closed at 09:21:02", s.closedCandles, msg(TF1m, snapAt(9, 20, 0)))
	if s.closedCandles[0].ClosePaise != 100 {
		t.Errorf("closed candle = %+v, want close 100", s.closedCandles[0])
	}
	checkMessages(t, "forming at 09:21:02", s.formingCandles,
		msg(TF5m, snapAt(9, 20, 0)), msg(TF15m, snapAt(9, 15, 0)),
		msg(TF1h, snapAt(9, 15, 0)), msg(TF1d, snapAt(0, 0, 0)))

	s = b.snapshot(snapAt(9, 21, 3), true)
	checkMessages(t, "closed a second later", s.closedCandles) // not closed again
	if len(s.formingCandles) != 4 {
		t.Errorf("forming a second later = %+v, want the 4 longer timeframes", s.formingCandles)
	}
}

// TestSnapshotDropsTickForClosedBucket: a tick arriving after snapshot closed its
// bucket must not rebuild a one-tick candle that would overwrite the closed row.
func TestSnapshotDropsTickForClosedBucket(t *testing.T) {
	b := snapBuilder()
	b.BuildFromTick(tick(100, snapAt(9, 20, 10)))
	b.snapshot(snapAt(9, 21, 2), true) // closes the 09:20 1m candle

	b.BuildFromTick(tick(150, snapAt(9, 20, 59))) // late for 1m, still in the 5m bucket

	s := b.snapshot(snapAt(9, 21, 3), true)
	checkMessages(t, "closed", s.closedCandles)
	checkMessages(t, "forming", s.formingCandles,
		msg(TF5m, snapAt(9, 20, 0)), msg(TF15m, snapAt(9, 15, 0)),
		msg(TF1h, snapAt(9, 15, 0)), msg(TF1d, snapAt(0, 0, 0)))
	for _, m := range s.formingCandles {
		if m.HighPaise != 150 {
			t.Errorf("%s candle = %+v, want the late tick counted (high 150)", m.TimeFrame, m.Candle)
		}
	}
}

// TestSnapshotKeepsTickInGrace: a tick stamped in the last second of a bucket that
// arrives after the bucket ended, but within closeGrace, still lands in its candle.
func TestSnapshotKeepsTickInGrace(t *testing.T) {
	b := snapBuilder()
	b.BuildFromTick(tick(100, snapAt(9, 20, 10)))
	b.snapshot(snapAt(9, 21, 1), true) // 1m bucket ended a second ago: not closed yet

	b.BuildFromTick(tick(150, snapAt(9, 20, 59))) // arrives late, inside the grace

	s := b.snapshot(snapAt(9, 21, 2), true)
	checkMessages(t, "closed", s.closedCandles, msg(TF1m, snapAt(9, 20, 0)))
	if c := s.closedCandles[0]; c.HighPaise != 150 || c.ClosePaise != 150 {
		t.Errorf("closed candle = %+v, want the late tick in it (high and close 150)", c.Candle)
	}
}

// TestSnapshotRollover: a candle closed by the next tick is handed out once, as closed.
func TestSnapshotRollover(t *testing.T) {
	b := snapBuilder()
	b.BuildFromTick(tick(100, snapAt(9, 20, 10)))
	b.BuildFromTick(tick(110, snapAt(9, 21, 5))) // closes the 09:20 1m candle

	s := b.snapshot(snapAt(9, 21, 10), true)
	checkMessages(t, "closed", s.closedCandles, msg(TF1m, snapAt(9, 20, 0)))
	if len(s.formingCandles) != 5 || !s.formingCandles[0].StartAt.Equal(snapAt(9, 21, 0)) {
		t.Errorf("forming = %+v, want 5 starting with the 09:21 1m candle", s.formingCandles)
	}

	s = b.snapshot(snapAt(9, 21, 11), true)
	checkMessages(t, "closed on the next snapshot", s.closedCandles)
}

// TestSnapshotSessionClose: at the close every candle ends, the short 15:15 hour and the day included.
func TestSnapshotSessionClose(t *testing.T) {
	b := snapBuilder()
	b.BuildFromTick(tick(100, snapAt(15, 20, 0)))

	s := b.snapshot(snapAt(15, 30, 2), true)
	checkMessages(t, "closed", s.closedCandles,
		msg(TF1m, snapAt(15, 20, 0)), msg(TF5m, snapAt(15, 20, 0)),
		msg(TF15m, snapAt(15, 15, 0)), msg(TF1h, snapAt(15, 15, 0)), msg(TF1d, snapAt(0, 0, 0)))
	checkMessages(t, "forming", s.formingCandles)
}

// TestSnapshotHandsOutOnlyChanged: a normal snapshot hands out only the forming
// candles a tick changed since the last snapshot; a full one hands out every
// forming candle; a closed candle is handed out either way.
func TestSnapshotHandsOutOnlyChanged(t *testing.T) {
	all := []Message{
		msg(TF1m, snapAt(9, 20, 0)), msg(TF5m, snapAt(9, 20, 0)),
		msg(TF15m, snapAt(9, 15, 0)), msg(TF1h, snapAt(9, 15, 0)), msg(TF1d, snapAt(0, 0, 0)),
	}
	b := snapBuilder()
	b.BuildFromTick(tick(100, snapAt(9, 20, 10)))

	s := b.snapshot(snapAt(9, 20, 11), false)
	checkMessages(t, "after a tick", s.formingCandles, all...)

	s = b.snapshot(snapAt(9, 20, 12), false)
	checkMessages(t, "no tick since", s.formingCandles)

	s = b.snapshot(snapAt(9, 20, 13), true)
	checkMessages(t, "full, no tick since", s.formingCandles, all...)

	b.BuildFromTick(tick(110, snapAt(9, 20, 20)))
	s = b.snapshot(snapAt(9, 20, 21), false)
	checkMessages(t, "after another tick", s.formingCandles, all...)
	if s.formingCandles[0].ClosePaise != 110 {
		t.Errorf("1m candle = %+v, want close 110", s.formingCandles[0])
	}

	s = b.snapshot(snapAt(9, 21, 2), false) // closes the 09:20 1m candle, nothing changed
	checkMessages(t, "closed, unchanged", s.closedCandles, msg(TF1m, snapAt(9, 20, 0)))
	checkMessages(t, "forming, unchanged", s.formingCandles)
}
