// Package ticker streams live ticks from the broker's websocket and publishes
// them on core NATS. It defines Tick, Stream and the tick subjects; the broker
// package implements Stream (connect, convert to Tick, nothing else), and Run
// keeps it connected during each trading session (see market/calendar) and
// publishes every tick on Subject(token). Simulated is a Stream of made-up
// ticks for development. It imports no broker SDK. Subscribe is the receiving
// side: consumers (trader's quote cache, later the candle builder) use it to
// get Ticks back from NATS. Status tracks what the ticker is doing;
// ScheduleStatus saves it to ticker_status in marketd and RegisterRoutes
// serves it from trader.
package ticker

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/accruett/trading/internal/market/calendar"
)

const (
	// connectLead is how long before pre-open the ticker connects, so login
	// and subscribe are done before the first pre-open tick.
	connectLead = 5 * time.Minute
	// disconnectLag is how long after the close the ticker stays connected,
	// to catch the last ticks and the closing price.
	disconnectLag = 15 * time.Minute
	// noDataRecheck is how often Run checks again when the calendar has no
	// upcoming session (next year's holiday list is missing).
	noDataRecheck = time.Hour
)

// Tick is one live quote for an instrument. It is also the JSON payload
// published on Subject(Token): renaming or retyping a field is an
// incompatible change and needs a v2 subject.
type Tick struct {
	Token    uint32    `json:"token"`     // broker instrument token
	LTPPaise int64     `json:"ltp_paise"` // last traded price in paise
	Volume   uint32    `json:"volume"`    // volume traded today (0 for indices)
	OI       uint32    `json:"oi"`        // open interest (derivatives only)
	At       time.Time `json:"at"`        // exchange timestamp, UTC
}

// Stream connects to the broker and delivers ticks for tokens to onTick. It
// blocks until ctx is cancelled (returns nil) or the connection is lost for
// good (returns an error). onTick runs on the read goroutine: keep it fast.
type Stream func(ctx context.Context, tokens []uint32, onTick func(Tick)) error

// Run streams ticks during each trading session until ctx is cancelled. It
// sleeps until the next session's window (connectLead before pre-open to
// disconnectLag after the close), streams until the window ends, and repeats.
// Started mid-session, it connects at once. Every tick is published on nc
// (see RunAlways). st records what it is doing.
func Run(ctx context.Context, stream Stream, tokens []uint32, nc *nats.Conn, st *Status, retryDelay time.Duration, log *slog.Logger) {
	for {
		start, end, ok := window(time.Now())
		if !ok {
			log.Error("ticker: no upcoming trading session, is the holiday list missing?",
				"recheck_in", noDataRecheck)
			st.retrying(errors.New("no upcoming trading session, is the holiday list missing?"), time.Now())
			if !sleep(ctx, noDataRecheck) {
				return
			}
			continue
		}
		if wait := time.Until(start); wait > 0 {
			st.idle(start)
			log.Info("ticker idle until next session", "connect_at", start, "disconnect_at", end)
			if !sleep(ctx, wait) {
				return
			}
		}

		log.Info("ticker session started", "disconnect_at", end)
		sessionCtx, cancel := context.WithDeadline(ctx, end)
		RunAlways(sessionCtx, stream, tokens, nc, st, retryDelay, log)
		cancel()
		if ctx.Err() != nil {
			return
		}
		log.Info("ticker session ended, disconnected")
	}
}

// window returns when the ticker should connect and disconnect for the first
// session that has not closed by now, and false when the calendar has none.
func window(now time.Time) (start, end time.Time, ok bool) {
	s, ok := calendar.NextSession(now)
	if !ok {
		return time.Time{}, time.Time{}, false
	}
	return s.PreOpenAt.Add(-connectLead), s.CloseAt.Add(disconnectLag), true
}

// RunAlways calls stream until ctx is done, waiting retryDelay after each
// failure, regardless of market hours (Run uses it within each session). Each
// attempt reconnects from scratch, so a Stream that loads credentials on
// every call picks up a new broker login. Every tick is published on nc and
// counted in st.
func RunAlways(ctx context.Context, stream Stream, tokens []uint32, nc *nats.Conn, st *Status, retryDelay time.Duration, log *slog.Logger) {
	publish := publisher(nc, log)
	onTick := func(t Tick) {
		st.tick(time.Now())
		publish(t)
	}
	for {
		st.streaming()
		err := stream(ctx, tokens, onTick)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			err = errors.New("stream returned without an error")
		}
		st.retrying(err, time.Now())
		log.Warn("ticker stopped, retrying", "err", err, "retry_in", retryDelay)
		if !sleep(ctx, retryDelay) {
			return
		}
	}
}

// sleep waits for d and reports false if ctx is done first.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
