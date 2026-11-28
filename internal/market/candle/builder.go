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

// Builder turns ticks inside the current session into candles of every TimeFrame.
type Builder struct {
	cache      *Cache
	mu         sync.Mutex
	session    calendar.Session
	candles    [numTimeframes]map[int64]*Candle
	lastVolume map[int64]uint32
}

// NewBuilder returns a Builder that writes to cache; it drops every tick until SetSession.
func NewBuilder(cache *Cache) *Builder {
	b := &Builder{cache: cache, lastVolume: make(map[int64]uint32)}
	for i := range b.candles {
		b.candles[i] = make(map[int64]*Candle)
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

// BuildFromTick adds t to the forming candle of every timeframe; it is ticker.Subscribe's onTick.
func (b *Builder) BuildFromTick(t ticker.Tick) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if t.At.Before(b.session.OpenAt) || !t.At.Before(b.session.CloseAt) {
		return
	}
	vol := b.volumeDelta(t)

	for tf := range numTimeframes {
		bucket := b.bucketStart(t.At, tf)
		c := b.candles[tf][t.InstrumentID]

		switch {
		case c == nil || bucket.After(c.StartAt): // first tick, or a new bucket
			c = buildNewCandle(t, bucket)
			b.candles[tf][t.InstrumentID] = c
		case bucket.Before(c.StartAt): // late tick, ignore
			continue
		default:
			c.HighPaise = max(c.HighPaise, t.LTPPaise)
			c.LowPaise = min(c.LowPaise, t.LTPPaise)
			c.ClosePaise = t.LTPPaise
		}
		c.Volume += vol

		if b.cache != nil {
			b.cache.Set(*c, tf)
		}
	}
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

	return int64(t.Volume - prev)
}

func (b *Builder) bucketStart(tickAt time.Time, tf TimeFrame) time.Time {
	if tf == TF1d {
		return b.session.OpenAt
	}

	d := durations[tf]
	return b.session.OpenAt.Add(tickAt.Sub(b.session.OpenAt) / d * d)
}

func buildNewCandle(t ticker.Tick, m time.Time) *Candle {
	p := t.LTPPaise
	return &Candle{
		InstrumentID: t.InstrumentID,
		StartAt:      m,
		OpenPaise:    p,
		HighPaise:    p,
		LowPaise:     p,
		ClosePaise:   p,
	}
}
