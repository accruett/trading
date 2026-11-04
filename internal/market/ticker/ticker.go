// Package ticker streams live ticks from the broker's websocket. It defines
// Tick and Stream; the broker package implements Stream, and Run keeps it
// connected for the life of marketd. It imports no broker SDK.
package ticker

import (
	"context"
	"log/slog"
	"time"
)

// Tick is one live quote for an instrument.
type Tick struct {
	Token    uint32    // broker instrument token
	LTPPaise int64     // last traded price in paise
	Volume   uint32    // volume traded today (0 for indices)
	OI       uint32    // open interest (derivatives only)
	At       time.Time // exchange timestamp, UTC
}

// Stream connects to the broker and delivers ticks for tokens to onTick. It
// blocks until ctx is cancelled (returns nil) or the connection is lost for
// good (returns an error). onTick runs on the read goroutine: keep it fast.
type Stream func(ctx context.Context, tokens []uint32, onTick func(Tick)) error

// Run calls stream until ctx is cancelled, waiting retryDelay after each
// failure. Each attempt reconnects from scratch, so a Stream that loads
// credentials on every call picks up a new broker login.
func Run(ctx context.Context, stream Stream, tokens []uint32, retryDelay time.Duration, log *slog.Logger) {
	onTick := func(t Tick) {
		log.Debug("tick", "token", t.Token, "ltp_paise", t.LTPPaise,
			"volume", t.Volume, "oi", t.OI, "at", t.At)
	}
	for {
		err := stream(ctx, tokens, onTick)
		if ctx.Err() != nil {
			return
		}
		log.Warn("ticker stopped, retrying", "err", err, "retry_in", retryDelay)
		select {
		case <-ctx.Done():
			return
		case <-time.After(retryDelay):
		}
	}
}
