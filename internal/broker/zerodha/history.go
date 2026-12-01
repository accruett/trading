package zerodha

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	kiteconnect "github.com/zerodha/gokiteconnect/v4"

	"github.com/accruett/trading/internal/broker/account"
	"github.com/accruett/trading/internal/broker/session"
	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/market/candle"
)

// historyGap is the least time between two historical requests: Kite allows
// 3 per second.
const historyGap = 350 * time.Millisecond

// kiteIntervals are Kite's interval names and the most days one request may
// span, per timeframe.
var kiteIntervals = map[candle.TimeFrame]struct {
	name    string
	maxDays int
}{
	candle.TF1m:  {"minute", 60},
	candle.TF5m:  {"5minute", 100},
	candle.TF15m: {"15minute", 200},
	candle.TF1h:  {"60minute", 400},
	candle.TF1d:  {"day", 2000},
}

// History returns a candle.HistoryFetcher over Kite's historical API with the
// market-data account's credentials, read on every call like the ticker's.
func History(accounts *account.Store, sessions *session.Store) candle.HistoryFetcher {
	return historyFetcher(func(ctx context.Context) (*kiteconnect.Client, error) {
		apiKey, accessToken, err := marketDataCredentials(ctx, accounts, sessions)
		if err != nil {
			return nil, err
		}
		kc := kiteconnect.New(apiKey)
		kc.SetAccessToken(accessToken)
		return kc, nil
	})
}

// historyFetcher fetches with clients from newClient (tests point it at a
// fake server), splitting the range into requests Kite accepts and pacing
// them historyGap apart. gokiteconnect takes no context, so ctx is checked
// between requests.
func historyFetcher(newClient func(ctx context.Context) (*kiteconnect.Client, error)) candle.HistoryFetcher {
	var mu sync.Mutex
	var last time.Time // when the previous request was sent
	wait := func(ctx context.Context) error {
		mu.Lock()
		defer mu.Unlock()
		select {
		case <-time.After(time.Until(last.Add(historyGap))):
		case <-ctx.Done():
			return ctx.Err()
		}
		last = time.Now()
		return nil
	}

	return func(ctx context.Context, token string, tf candle.TimeFrame, from, to time.Time) ([]candle.Candle, error) {
		n, err := strconv.Atoi(token)
		if err != nil {
			return nil, fmt.Errorf("kite history: token %q: %w", token, err)
		}
		iv, ok := kiteIntervals[tf]
		if !ok {
			return nil, fmt.Errorf("kite history: no interval for timeframe %s", tf)
		}
		kc, err := newClient(ctx)
		if err != nil {
			return nil, err
		}

		var out []candle.Candle
		for _, r := range chunks(from, to, iv.maxDays) {
			if err := wait(ctx); err != nil {
				return nil, err
			}
			// The library formats both times without a zone and Kite reads
			// them as IST, so they must be in IST.
			data, err := kc.GetHistoricalData(n, iv.name, r.from.In(config.IST), r.to.In(config.IST), false, false)
			if err != nil {
				return nil, historyError(err)
			}
			for _, d := range data {
				out = append(out, toCandle(d))
			}
		}
		return out, nil
	}
}

// timeRange is one request's span; both ends are inclusive at Kite.
type timeRange struct{ from, to time.Time }

// chunks splits [from, to] into spans of less than maxDays days, each
// starting a second after the previous one ends, so no candle is fetched
// twice.
func chunks(from, to time.Time, maxDays int) []timeRange {
	var out []timeRange
	for !from.After(to) {
		end := from.AddDate(0, 0, maxDays-1)
		if end.After(to) {
			end = to
		}
		out = append(out, timeRange{from, end})
		from = end.Add(time.Second)
	}
	return out
}

// toCandle converts one Kite candle: rupees to paise, time to UTC.
func toCandle(d kiteconnect.HistoricalData) candle.Candle {
	return candle.Candle{
		StartAt:    d.Date.UTC(),
		OpenPaise:  toPaise(d.Open),
		HighPaise:  toPaise(d.High),
		LowPaise:   toPaise(d.Low),
		ClosePaise: toPaise(d.Close),
		Volume:     int64(d.Volume),
	}
}

// historyError wraps a Kite error. An input error concerns only this
// request (e.g. a token Kite has no history for), so it is marked
// candle.ErrHistoryRejected; a permission error on the historical API means
// the app's plan has no historical data (the free Personal plan).
func historyError(err error) error {
	var kerr kiteconnect.Error
	if errors.As(err, &kerr) {
		switch kerr.ErrorType {
		case kiteconnect.InputError:
			return fmt.Errorf("kite history: %w: %w", candle.ErrHistoryRejected, err)
		case "PermissionException": // not kiteconnect.PermissionError, which is "PermissionError"
			return fmt.Errorf("kite history: %w (historical data needs the paid Kite Connect plan)", err)
		}
	}
	return fmt.Errorf("kite history: %w", err)
}
