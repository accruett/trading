package candle

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/calendar"
	"github.com/accruett/trading/internal/market/instrument"
	"github.com/accruett/trading/internal/scheduler"
)

const (
	historyJob = "candle-history"
	// historyCron is after the normal session's close, three times (IST): the
	// later runs repeat the sync in case an earlier one failed.
	historyCron = "0 16,18,20 * * *"
)

// lookbackDays is how far back the first sync of an instrument goes, per
// timeframe: warm-up and backtest data for a fresh install.
var lookbackDays = [numTimeframes]int{
	TF1m:  60,
	TF5m:  365,
	TF15m: 365,
	TF1h:  2 * 365,
	TF1d:  10 * 365,
}

// ErrHistoryRejected marks a HistoryFetcher error that concerns only the
// requested instrument and timeframe (the broker rejected the request, e.g.
// an unknown token). The sync skips that pair and carries on.
var ErrHistoryRejected = errors.New("broker rejected the history request")

// HistoryFetcher returns the broker's candles of one instrument (by the
// broker's token) and timeframe that start in [from, to], oldest first, with
// InstrumentID unset. It splits long ranges and paces requests itself, and
// wraps ErrHistoryRejected in errors that concern only this request.
type HistoryFetcher func(ctx context.Context, token string, tf TimeFrame, from, to time.Time) ([]Candle, error)

// ScheduleHistory syncs the broker's candles of the instruments ids returns
// (loaded at every run, so a changed universe applies from the next) daily
// at historyCron. It does not run on start, so a restart never re-syncs; run
// it from the jobs page to catch up sooner. A failed run is logged by the
// scheduler, and the next run catches up.
func ScheduleHistory(sched *scheduler.Scheduler, q *db.Queries, fetch HistoryFetcher, tm *instrument.TokenMap, ids func(context.Context) ([]int64, error), log *slog.Logger) error {
	log = log.With("job", historyJob)
	job := func(ctx context.Context) error {
		list, err := ids(ctx)
		if err != nil {
			return fmt.Errorf("load instruments: %w", err)
		}
		return syncHistory(ctx, q, fetch, tm, list, time.Now(), log)
	}

	return sched.Cron(historyJob, historyCron, job)
}

// syncHistory overwrites each instrument's stored candles with the broker's,
// from historyFrom up to now. A request the broker rejects
// (ErrHistoryRejected) is logged and skipped; any other failure stops the
// run, since it is usually the session or the plan, the same for every
// request. Each instrument and timeframe is written as soon as it is
// fetched, so a stopped run keeps what it got; the next one fetches the rest
// from where each was last synced to.
func syncHistory(ctx context.Context, q *db.Queries, fetch HistoryFetcher, tm *instrument.TokenMap, ids []int64, now time.Time, log *slog.Logger) error {
	today := calendar.DayStart(now)
	total, rejected := 0, 0
	for _, id := range ids {
		token, ok := tm.Token(id)
		if !ok {
			log.Warn("candle history: instrument has no broker token, skipped", "instrument_id", id)
			continue
		}
		for tf := range numTimeframes {
			from, err := historyFrom(ctx, q, id, tf, today)
			if err != nil {
				return err
			}
			candles, err := fetch(ctx, token, tf, from, now)
			if errors.Is(err, ErrHistoryRejected) {
				log.Warn("candle history: request rejected, skipped",
					"instrument_id", id, "timeframe", tf.String(), "err", err)
				rejected++
				continue
			}
			if err != nil {
				return fmt.Errorf("fetch %s candles of instrument %d: %w", tf, id, err)
			}
			if len(candles) == 0 { // a holiday, or a new listing
				continue
			}
			if err := upsertAll(ctx, q, historyMessages(id, tf, candles)); err != nil {
				return err
			}
			// Only after storing, so a failed run fetches the same days again. The
			// newest candle, not now: the broker may not have the last day yet.
			if err := q.SaveCandleSync(ctx, db.SaveCandleSyncParams{
				InstrumentID: id, Timeframe: tf.String(), SyncedTo: candles[len(candles)-1].StartAt,
			}); err != nil {
				return fmt.Errorf("save %s sync of instrument %d: %w", tf, id, err)
			}
			total += len(candles)
		}
	}
	log.Info("candle history synced", "instruments", len(ids), "candles", total, "rejected", rejected)
	return nil
}

// historyFrom is where an instrument's sync in tf starts: 00:00 IST on the
// day of the newest candle an earlier sync stored, so that day is overwritten
// again and the days since are filled; never synced, lookbackDays before
// today. The newest row in candles would be wrong: live ticks write there too.
func historyFrom(ctx context.Context, q *db.Queries, id int64, tf TimeFrame, today time.Time) (time.Time, error) {
	last, err := q.GetCandleSync(ctx, db.GetCandleSyncParams{
		InstrumentID: id, Timeframe: tf.String(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return today.AddDate(0, 0, -lookbackDays[tf]), nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("last %s sync of instrument %d: %w", tf, id, err)
	}
	return calendar.DayStart(last), nil
}

// historyMessages gives the fetched candles instrument id and timeframe tf.
func historyMessages(id int64, tf TimeFrame, candles []Candle) []Message {
	out := make([]Message, len(candles))
	for i, c := range candles {
		c.InstrumentID = id
		out[i] = Message{TimeFrame: tf, Candle: c}
	}
	return out
}
