package ticker

import (
	"encoding/json"
	"log/slog"
	"strconv"

	"github.com/nats-io/nats.go"
)

// SubjectAll matches every instrument's tick subject.
const SubjectAll = "market.v1.tick.>"

const subjectPrefix = "market.v1.tick."

// subject is instrument id's tick subject, e.g. market.v1.tick.1042.
func subject(id int64) string {
	return subjectPrefix + strconv.FormatInt(id, 10)
}

// publisher returns an onTick that publishes each tick as JSON on core NATS
// (fire-and-forget). nc.Publish only buffers, so it is safe on the stream's
// read goroutine.
func publisher(nc *nats.Conn, log *slog.Logger) func(Tick) {
	return func(t Tick) {
		log.Debug("tick",
			"instrument_id", t.InstrumentID,
			"ltp_paise", t.LTPPaise,
			"volume", t.Volume,
			"oi", t.OI,
			"at", t.At,
		)

		data, err := json.Marshal(t)
		if err != nil {
			log.Error("tick marshal", "instrument_id", t.InstrumentID, "err", err)
			return
		}

		// Fails only when the connection is closed (shutdown) or the payload
		// is over the server limit; while reconnecting, nats.go buffers.
		if err := nc.Publish(subject(t.InstrumentID), data); err != nil {
			log.Error("tick publish", "instrument_id", t.InstrumentID, "err", err)
		}
	}
}
