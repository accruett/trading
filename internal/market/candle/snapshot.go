package candle

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/accruett/trading/internal/db"
)

const (
	snapshotInterval = 100 * time.Millisecond
	saveEvery        = 10              // snapshots per save: one save a second
	saveTimeout      = 2 * time.Second // a hung Postgres pauses publishing for at most this long per save
)

// snapshotter publishes the builder's snapshots and saves them to Postgres.
type snapshotter struct {
	b       *Builder
	q       *db.Queries
	nc      *nats.Conn
	log     *slog.Logger
	pending []Message // closed candles not yet saved: snapshot hands each out only once
}

// RunSnapshotter publishes the builder's closed candles and its changed forming
// ones every 100 ms and upserts them into the candles table every second until
// ctx is done, then does both once more. Each save's snapshot is a full one:
// the save gets every forming candle, and a lost publish is repaired within a
// second.
func RunSnapshotter(ctx context.Context, b *Builder, q *db.Queries, nc *nats.Conn, log *slog.Logger) {
	s := &snapshotter{b: b, q: q, nc: nc, log: log}
	t := time.NewTicker(snapshotInterval)
	defer t.Stop()

	for n := 1; ; n++ {
		select {
		case <-ctx.Done():
			// ctx is already cancelled, so the final save gets a fresh short one.
			s.save(context.WithoutCancel(ctx), 5*time.Second, s.publish(time.Now(), true))
			return
		case now := <-t.C:
			full := n%saveEvery == 0
			forming := s.publish(now, full)
			if full {
				s.save(ctx, saveTimeout, forming)
			}
		}
	}
}

// publish takes a snapshot (every forming candle when full, else the changed
// ones) and publishes it; it keeps the closed candles for the next save and
// returns the forming ones.
func (s *snapshotter) publish(now time.Time, full bool) []Message {
	snap := s.b.snapshot(now, full)

	if err := publishSnapshot(s.nc, snap); err != nil {
		s.log.Error("candle publish", "err", err)
	}

	s.pending = append(s.pending, snap.closedCandles...)

	return snap.formingCandles
}

// save upserts the pending closed candles and formingCandles; on failure
// pending is kept, so the next save retries it.
func (s *snapshotter) save(ctx context.Context, timeout time.Duration, formingCandles []Message) {
	messages := slices.Concat(s.pending, formingCandles)
	if len(messages) == 0 {
		return
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := upsertAll(ctx, s.q, messages); err != nil {
		s.log.Error("candle save", "messages", len(messages), "err", err)
		return
	}
	s.pending = nil
}
