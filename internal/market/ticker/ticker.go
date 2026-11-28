// Package ticker streams live broker ticks onto NATS during trading sessions
// (marketd) and decodes them for consumers (Subscribe, trader). It imports no
// broker SDK; the broker package implements Stream.
package ticker

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/accruett/trading/internal/market/calendar"
	"github.com/accruett/trading/internal/market/instrument"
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

// Tick is one live quote, and the JSON payload on its NATS subject.
type Tick struct {
	InstrumentID int64     `json:"instrument_id"` // platform instruments.id
	LTPPaise     int64     `json:"ltp_paise"`     // last traded price in paise
	Volume       int64     `json:"volume"`        // volume traded today (0 for indices)
	OI           int64     `json:"oi"`            // open interest (derivatives only)
	At           time.Time `json:"at"`            // exchange timestamp, UTC
}

// Stream connects to the broker, subscribes to tokens (the broker's own) and
// calls onTick with each tick and its broker token; the tick's InstrumentID
// is left zero for Run to fill in. It blocks until ctx is cancelled (returns
// nil) or the connection is lost for good (returns an error). onTick runs on
// the read goroutine: keep it fast.
type Stream func(ctx context.Context, tokens []string, onTick func(token string, t Tick)) error

// Run streams ticks for the instruments ids onto nc during each session
// window (connectLead before pre-open to disconnectLag after the close) until
// ctx is cancelled. tm translates between ids and the broker's tokens.
// onTick gets every mapped tick before it is published (marketd's candle
// builder), in process, so it never depends on NATS. It runs on the stream's
// read goroutine: keep it fast. Started mid-session, Run connects at once.
func Run(ctx context.Context, stream Stream, ids []int64, tm *instrument.TokenMap, nc *nats.Conn, st *Status, retryDelay time.Duration, onTick func(Tick), log *slog.Logger) {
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
		streamSession(sessionCtx, stream, ids, tm, nc, st, retryDelay, onTick, log)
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

// streamSession calls stream until ctx (the session window) is done, waiting
// retryDelay after each failure. Each attempt reconnects from scratch, so a
// new broker login is picked up, and looks up the broker tokens again, so
// the mappings of the latest instrument sync are used.
func streamSession(ctx context.Context, stream Stream, ids []int64, tm *instrument.TokenMap, nc *nats.Conn, st *Status, retryDelay time.Duration, onTick func(Tick), log *slog.Logger) {
	publish := publisher(nc, log)
	handle := func(token string, t Tick) {
		id, ok := tm.ID(token)
		if !ok { // not subscribed, or remapped by an instruments sync since connecting
			return
		}
		t.InstrumentID = id
		st.tick(time.Now())
		onTick(t)
		publish(t)
	}
	for {
		st.streaming()
		err := stream(ctx, brokerTokens(ids, tm, log), handle)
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

// brokerTokens returns the broker's token for each of ids; an id the broker
// does not list (yet) is logged and skipped.
func brokerTokens(ids []int64, tm *instrument.TokenMap, log *slog.Logger) []string {
	tokens := make([]string, 0, len(ids))
	for _, id := range ids {
		t, ok := tm.Token(id)
		if !ok {
			log.Warn("ticker: instrument has no broker token, not subscribed", "instrument_id", id)
			continue
		}
		tokens = append(tokens, t)
	}
	return tokens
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
