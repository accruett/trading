package instrument

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/accruett/trading/internal/scheduler"
)

const (
	jobName = "instruments-sync"
	// syncCron is 08:30 IST daily, after Kite publishes the day's file.
	syncCron = "30 8 * * *"
)

// keptSegments are the segments we sync; everything else the broker lists is
// dropped before the store sees it. NSE cash and indices for now; BSE and
// F&O are left out until a feature needs them.
var keptSegments = map[string]bool{
	SegmentNseEq:    true,
	SegmentNseIndex: true,
}

// errEmpty means the broker returned no instruments we keep. Syncing nothing
// would delete all of the broker's token mappings, so refresh refuses.
var errEmpty = errors.New("instruments: broker returned none to keep")

// Schedule syncs instruments once now and then daily at syncCron, reloading
// tm after each run. A failed first sync is logged, not returned: marketd
// still starts when the broker is down, and keeps yesterday's mappings until
// the next run.
func Schedule(ctx context.Context, sched *scheduler.Scheduler, store *Store, brokerName string, fetch Fetcher, tm *TokenMap, log *slog.Logger) error {
	log = log.With("job", jobName, "broker", brokerName)
	job := func(ctx context.Context) error {
		err := refresh(ctx, brokerName, fetch, store, log)
		// Reload even when refresh failed: on boot that loads yesterday's
		// mappings. Logged on its own so a sync that worked isn't reported
		// as failed; the map stays as it was until the next run.
		if lerr := tm.Load(ctx); lerr != nil {
			log.Error("token map reload failed, keeping the previous mappings", "err", lerr)
		}
		return err
	}

	if err := job(ctx); err != nil {
		log.Error("initial instruments sync failed", "err", err)
	}
	return sched.Cron(jobName, syncCron, job)
}

// refresh downloads broker's instruments for today, keeps those in
// keptSegments and syncs them.
func refresh(ctx context.Context, broker string, fetch Fetcher, store *Store, log *slog.Logger) error {
	list, err := fetch(ctx)
	if err != nil {
		return fmt.Errorf("fetch instruments: %w", err)
	}
	list = keep(list)
	if len(list) == 0 {
		return errEmpty
	}
	res, err := store.Sync(ctx, list, broker)
	if err != nil {
		return err // already says "sync <broker> instruments: ..."
	}
	for _, in := range res.Duplicates {
		log.Warn("instrument skipped: natural key repeats an earlier row",
			"symbol", in.BrokerSymbol, "token", in.BrokerToken,
			"segment", in.Segment, "exchange_token", in.ExchangeToken, "expiry", in.Expiry)
	}
	for _, r := range res.Renamed {
		log.Warn("instrument tradingsymbol changed: exchange token reused?",
			"id", r.ID, "old", r.Old, "new", r.New)
	}
	log.Info("instruments synced", "count", len(list)-len(res.Duplicates),
		"duplicates", len(res.Duplicates), "renamed", len(res.Renamed))
	return nil
}

// keep returns the instruments in keptSegments, in order.
func keep(list []Instrument) []Instrument {
	kept := make([]Instrument, 0, len(list))
	for _, in := range list {
		if keptSegments[in.Segment] {
			kept = append(kept, in)
		}
	}
	return kept
}
