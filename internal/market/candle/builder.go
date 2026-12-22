package candle

import (
	"sync"
	"time"

	"github.com/accruett/trading/internal/market/calendar"
	"github.com/accruett/trading/internal/market/ticker"
)

var durations = [numTimeframes]time.Duration{
	TF1m:  time.Minute,
	TF5m:  5 * time.Minute,
	TF15m: 15 * time.Minute,
	TF1h:  time.Hour,
}

// closeGrace is how long after its bucket ends a candle stays open: Kite tick
// timestamps are whole exchange seconds and arrive a little after the fact.
const closeGrace = 2 * time.Second

type snapshot struct {
	closedCandles  []Message
	formingCandles []Message
}

// forming is a candle the Builder is building, and whether it changed since a
// snapshot last handed it out.
type forming struct {
	Candle
	changed bool
}

// Builder turns ticks inside the current session into candles of every TimeFrame.
type Builder struct {
	mu         sync.Mutex
	session    calendar.Session
	closed     []Message // closed candles not yet handed to a snapshot
	closedUpTo time.Time // every bucket ending at or before this is closed; later ticks for it are dropped
	candles    [numTimeframes]map[int64]*forming
	lastVolume map[int64]int64
}

// NewBuilder returns a Builder that drops every tick until SetSession.
func NewBuilder() *Builder {
	b := &Builder{lastVolume: make(map[int64]int64)}
	for i := range b.candles {
		b.candles[i] = make(map[int64]*forming)
	}
	return b
}

// SetSession sets the session ticks must fall in and forgets the previous day's volume.
func (b *Builder) SetSession(s calendar.Session) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.session = s
	clear(b.lastVolume)
}

// BuildFromTick adds t to the forming candle of every timeframe; it is ticker.Run's onTick.
func (b *Builder) BuildFromTick(t ticker.Tick) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if t.At.Before(b.session.OpenAt) || t.At.Compare(b.session.CloseAt) >= 0 {
		return
	}
	vol := b.volumeDelta(t)

	for tf := range numTimeframes {
		bucket := b.bucketStart(t.At, tf)
		if b.closedUpTo.Compare(b.bucketEnd(bucket, tf)) >= 0 { // snapshot already closed this bucket
			continue
		}
		c := b.candles[tf][t.InstrumentID]

		switch {
		case c == nil || bucket.After(c.StartAt): // first tick, or a new bucket
			if c != nil { // previous candle is closed, moved to closed slice
				b.closed = append(b.closed, Message{tf, c.Candle})
			}
			c = &forming{Candle: buildNewCandle(t, bucket)}
			b.candles[tf][t.InstrumentID] = c
		case bucket.Before(c.StartAt): // late tick, ignore
			continue
		default:
			c.HighPaise = max(c.HighPaise, t.LTPPaise)
			c.LowPaise = min(c.LowPaise, t.LTPPaise)
			c.ClosePaise = t.LTPPaise
		}
		c.Volume += vol
		c.changed = true
	}
}

// snapshot closes every candle whose bucket ended at least closeGrace before now,
// even if its instrument has not ticked since, and hands over the closed candles
// (now owned by the caller) plus copies of the forming ones: every one when all
// is true, else only those changed since a snapshot last handed them out.
func (b *Builder) snapshot(now time.Time, all bool) snapshot {
	b.mu.Lock()
	defer b.mu.Unlock()

	cutoff := now.Add(-closeGrace)
	var s snapshot
	for tf := range numTimeframes {
		for id, c := range b.candles[tf] {
			if cutoff.Compare(b.bucketEnd(c.StartAt, tf)) >= 0 {
				b.closed = append(b.closed, Message{tf, c.Candle})
				delete(b.candles[tf], id) // closed once; a late tick for it is dropped via closedUpTo
				continue
			}
			if all || c.changed {
				s.formingCandles = append(s.formingCandles, Message{tf, c.Candle})
				c.changed = false
			}
		}
	}

	b.closedUpTo = cutoff
	s.closedCandles = b.closed
	b.closed = nil

	return s
}

func (b *Builder) volumeDelta(t ticker.Tick) int64 {
	prev, seen := b.lastVolume[t.InstrumentID]
	if seen && t.Volume < prev { // late tick: keep the baseline
		return 0
	}
	b.lastVolume[t.InstrumentID] = t.Volume
	if !seen { // first tick sets the baseline
		return 0
	}

	return t.Volume - prev
}

// bucketStart is the start of tickAt's bucket.
func (b *Builder) bucketStart(tickAt time.Time, tf TimeFrame) time.Time {
	return bucketStart(b.session, tickAt, tf)
}

// bucketStart is the start of the bucket of session s that t falls in. The 1d
// bucket starts at 00:00 IST of the session's date, as Kite's day candles do,
// so the broker's day candle overwrites ours instead of adding a second row.
func bucketStart(s calendar.Session, t time.Time, tf TimeFrame) time.Time {
	if tf == TF1d {
		return calendar.DayStart(s.OpenAt)
	}

	d := durations[tf]
	return s.OpenAt.Add(t.Sub(s.OpenAt) / d * d)
}

// bucketEnd is when the bucket starting at start ends; never after the session close,
// so the 15:15 1h candle and the 1d candle both end at 15:30.
func (b *Builder) bucketEnd(start time.Time, tf TimeFrame) time.Time {
	return bucketEnd(b.session, start, tf)
}

// bucketEnd is when the bucket of session s starting at start ends; never
// after the session close.
func bucketEnd(s calendar.Session, start time.Time, tf TimeFrame) time.Time {
	if tf == TF1d {
		return s.CloseAt
	}
	end := start.Add(durations[tf])
	if end.After(s.CloseAt) {
		return s.CloseAt
	}
	return end
}

// ClosesAt reports whether a candle of timeframe tf ends at now's minute, in
// the session of now's date.
func ClosesAt(tf TimeFrame, now time.Time) bool {
	s, ok := calendar.SessionOn(now)
	if !ok {
		return false
	}

	end := now.Truncate(time.Minute)
	lastMinute := end.Add(-time.Minute) // the last minute inside a candle ending now
	if lastMinute.Before(s.OpenAt) || end.After(s.CloseAt) {
		return false
	}
	return bucketEnd(s, bucketStart(s, lastMinute, tf), tf).Equal(end)
}

func buildNewCandle(t ticker.Tick, m time.Time) Candle {
	p := t.LTPPaise
	return Candle{
		InstrumentID: t.InstrumentID,
		StartAt:      m,
		OpenPaise:    p,
		HighPaise:    p,
		LowPaise:     p,
		ClosePaise:   p,
	}
}
