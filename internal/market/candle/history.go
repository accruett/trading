package candle

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/instrument"
	"github.com/accruett/trading/internal/scheduler"
)

const (
	historyJob = "candle-history"
	// historyCron is 16:00 IST daily, after the normal session's close.
	historyCron = "0 16 * * *"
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
// (loaded at every run, so a changed universe applies from the next) once as
// soon as sched starts, in the background so marketd's boot never waits on
// the broker, and then daily at historyCron. A failed run is logged by the
// scheduler: marketd still starts without a Kite session, and the next run
// catches up.
func ScheduleHistory(sched *scheduler.Scheduler, q *db.Queries, fetch HistoryFetcher, tm *instrument.TokenMap, ids func(context.Context) ([]int64, error), log *slog.Logger) error {
	log = log.With("job", historyJob)
	job := func(ctx context.Context) error {
		list, err := ids(ctx)
		if err != nil {
			return fmt.Errorf("load instruments: %w", err)
		}
		return syncHistory(ctx, q, fetch, tm, list, time.Now(), log)
	}

	if err := sched.Once(historyJob, job); err != nil {
		return err
	}
	return sched.Cron(historyJob, historyCron, job)
}

// syncHistory overwrites each instrument's stored candles with the broker's,
// from historyFrom up to now. A request the broker rejects
// (ErrHistoryRejected) is logged and skipped; any other failure stops the
// run, since it is usually the session or the plan, the same for every
// request. Each instrument and timeframe is written as soon as it is
// fetched, so a stopped run keeps what it got and the next one starts after
// it.
func syncHistory(ctx context.Context, q *db.Queries, fetch HistoryFetcher, tm *instrument.TokenMap, ids []int64, now time.Time, log *slog.Logger) error {
	today := dayStart(now)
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
			total += len(candles)
		}
	}
	log.Info("candle history synced", "instruments", len(ids), "candles", total, "rejected", rejected)
	return nil
}

// historyFrom is where an instrument's sync in tf starts: 00:00 IST on the
// day of its newest candle before today, so that day is overwritten again and
// any days marketd missed since are filled; with none stored, lookbackDays
// before today.
func historyFrom(ctx context.Context, q *db.Queries, id int64, tf TimeFrame, today time.Time) (time.Time, error) {
	last, err := q.LatestCandleBefore(ctx, db.LatestCandleBeforeParams{
		InstrumentID: id, Timeframe: tf.String(), Before: today,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return today.AddDate(0, 0, -lookbackDays[tf]), nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("latest %s candle of instrument %d: %w", tf, id, err)
	}
	return dayStart(last), nil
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
