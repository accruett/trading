package candle

import (
	"context"
	"log/slog"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/calendar"
	"github.com/accruett/trading/internal/scheduler"
)

const (
	sessionJob = "candle-session"
	// sessionCron is 08:00 IST daily, before any session's pre-open.
	sessionCron = "0 8 * * *"

	cacheRefreshJob = "candle-cache-refresh"
	// cacheRefreshCron is 08:00 IST daily, before any session's pre-open.
	cacheRefreshCron = "0 8 * * *"
)

// ScheduleSession sets b's session to today's now and then daily at
// sessionCron, so a marketd that runs for days builds every day's candles.
// On a day with no session b keeps the previous one, whose window has passed,
// so every tick is dropped.
func ScheduleSession(sched *scheduler.Scheduler, b *Builder, log *slog.Logger) error {
	log = log.With("job", sessionJob)
	job := func(context.Context) error {
		setSession(b, time.Now(), log)
		return nil
	}

	setSession(b, time.Now(), log)
	return sched.Cron(sessionJob, sessionCron, job)
}

// setSession sets b's session to the one on now's IST date, if there is one.
func setSession(b *Builder, now time.Time, log *slog.Logger) {
	s, ok := calendar.SessionOn(now)
	if !ok {
		log.Info("no session today, candle builder drops every tick",
			"date", now.In(config.IST).Format(time.DateOnly))
		return
	}
	b.SetSession(s)
	log.Info("candle session set", "name", s.Name,
		"open", s.OpenAt.In(config.IST), "close", s.CloseAt.In(config.IST))
}

// ScheduleCacheRefresh readies c for the day's session daily at
// cacheRefreshCron: it clears c, then warms it up again with the stored
// candles, whose last session the history sync has corrected since.
func ScheduleCacheRefresh(sched *scheduler.Scheduler, c *Cache, q *db.Queries, tfCandleCounts map[TimeFrame]int, instrumentIDs []int64, log *slog.Logger) error {
	log = log.With("job", cacheRefreshJob)
	return sched.Cron(cacheRefreshJob, cacheRefreshCron, func(ctx context.Context) error {
		fresh := NewCache()
		if err := fresh.WarmUp(ctx, q, tfCandleCounts, instrumentIDs, time.Now()); err != nil {
			return err
		}
		c.replace(fresh)
		log.Info("candle cache cleared")
		return nil
	})
}
