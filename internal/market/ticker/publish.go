package ticker

import (
	"encoding/json"
	"log/slog"
	"strconv"

	"github.com/nats-io/nats.go"
)

// SubjectAll matches every tick subject; the candle builder subscribes to it.
const SubjectAll = "market.v1.tick.>"

// subjectPrefix + decimal token = one instrument's tick subject.
const subjectPrefix = "market.v1.tick."

// Subject is the core-NATS subject for token's ticks, e.g. market.v1.tick.408065.
func Subject(token uint32) string {
	return subjectPrefix + strconv.FormatUint(uint64(token), 10)
}

// publisher returns the onTick RunAlways gives the Stream: it publishes each
// tick as JSON on Subject(t.Token) over core NATS (fire-and-forget: a tick
// nobody is subscribed to is dropped). nc.Publish only buffers (a background
// goroutine flushes), so it is safe on the stream's read goroutine.
func publisher(nc *nats.Conn, log *slog.Logger) func(Tick) {
	return func(t Tick) {
		log.Debug("tick",
			"token", t.Token,
			"ltp_paise", t.LTPPaise,
			"volume", t.Volume,
			"oi", t.OI,
			"at", t.At,
		)

		data, err := json.Marshal(t)
		if err != nil {
			log.Error("tick marshal", "token", t.Token, "err", err)
			return
		}

		// Fails only when the connection is closed (shutdown) or the payload
		// is over the server limit; while reconnecting, nats.go buffers.
		if err := nc.Publish(Subject(t.Token), data); err != nil {
			log.Error("tick publish", "token", t.Token, "err", err)
		}
	}
}
