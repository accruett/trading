package zerodha

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"strconv"
	"sync"
	"time"

	kitemodels "github.com/zerodha/gokiteconnect/v4/models"
	kiteticker "github.com/zerodha/gokiteconnect/v4/ticker"

	"github.com/accruett/trading/internal/broker/account"
	"github.com/accruett/trading/internal/broker/session"
	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/market/ticker"
)

// tickerMaxRetries is how many times the Kite ticker reconnects on its own
// before the Stream returns and ticker.Run starts over with fresh
// credentials. Low, so a token that expired overnight isn't retried for hours.
const tickerMaxRetries = 10

// tickerMaxTokens is how many instruments Kite streams on one websocket.
const tickerMaxTokens = 3000

// Ticker returns a ticker.Stream over the Kite websocket for the app's
// market-data account. The account and its credentials are read on every
// call, so a new login or a different account chosen in the UI is picked up
// on the next reconnect.
func Ticker(accounts *account.Store, sessions *session.Store, log *slog.Logger) ticker.Stream {
	return func(ctx context.Context, brokerTokens []string, onTick func(token string, t ticker.Tick)) error {
		tokens, err := parseTokens(brokerTokens)
		if err != nil {
			return err
		}
		tokens, skipped := capTokens(tokens)
		if skipped > 0 {
			log.Warn("kite ticker: more instruments than one connection streams, the rest are not subscribed",
				"subscribed", len(tokens), "skipped", skipped)
		}
		apiKey, accessToken, err := marketDataCredentials(ctx, accounts, sessions)
		if err != nil {
			return err
		}

		t := kiteticker.New(apiKey, accessToken)
		t.SetAutoReconnect(true)
		t.SetReconnectMaxRetries(tickerMaxRetries)
		// SetReconnectMaxDelay is not called: in gokiteconnect v4.4.3 its check
		// is inverted and every value above 5s is rejected (default 60s stays).

		// The library does not close the websocket when ctx is cancelled, so a
		// blocked read would hang shutdown. Track the current connection and
		// close it on cancel; OnConnect runs on ServeWithContext's goroutine.
		var mu sync.Mutex
		var conn io.Closer
		closeConn := func() {
			mu.Lock()
			defer mu.Unlock()
			if conn != nil {
				_ = conn.Close()
			}
		}
		stopClose := context.AfterFunc(ctx, closeConn)
		defer stopClose()

		// Kite forgets subscriptions on a new connection, so subscribe on every
		// connect, not once.
		t.OnConnect(func() {
			mu.Lock()
			conn = t.Conn
			mu.Unlock()
			if ctx.Err() != nil { // cancelled while dialing
				closeConn()
				return
			}
			log.Info("kite ticker connected", "tokens", len(tokens))
			// On failure, drop the connection: heartbeats would keep a
			// connection with no subscriptions alive forever. The library then
			// reconnects and OnConnect subscribes again.
			if err := t.Subscribe(tokens); err != nil {
				log.Error("kite ticker subscribe, reconnecting", "err", err)
				closeConn()
				return
			}
			// full mode is the only mode with the exchange timestamp and OI
			if err := t.SetMode(kiteticker.ModeFull, tokens); err != nil {
				log.Error("kite ticker set mode, reconnecting", "err", err)
				closeConn()
			}
		})
		t.OnTick(func(kt kitemodels.Tick) {
			// Ticks between Subscribe and SetMode(full) arrive in quote mode,
			// which has no exchange timestamp; drop them.
			if kt.Timestamp.IsZero() {
				return
			}
			onTick(strconv.FormatUint(uint64(kt.InstrumentToken), 10), toTick(kt))
		})
		t.OnError(func(err error) { log.Warn("kite ticker error", "err", err) })
		t.OnClose(func(code int, reason string) {
			log.Info("kite ticker closed", "code", code, "reason", reason)
		})
		t.OnReconnect(func(attempt int, delay time.Duration) {
			log.Info("kite ticker reconnecting", "attempt", attempt, "delay", delay)
		})
		gaveUp := 0 // set on ServeWithContext's own goroutine, read after it returns
		t.OnNoReconnect(func(attempt int) { gaveUp = attempt })

		// Blocks until ctx is cancelled or retries run out. A cancel during a
		// reconnect backoff still waits out the library's sleep (up to 60s);
		// marketd's shutdown stops waiting after a few seconds.
		t.ServeWithContext(ctx)
		if ctx.Err() != nil {
			return nil
		}
		return fmt.Errorf("kite ticker gave up after %d reconnect attempts", gaveUp)
	}
}

// parseTokens converts broker_instruments tokens to Kite's numeric ones.
func parseTokens(tokens []string) ([]uint32, error) {
	out := make([]uint32, len(tokens))
	for i, t := range tokens {
		n, err := strconv.ParseUint(t, 10, 32)
		if err != nil {
			return nil, fmt.Errorf("kite ticker: token %q: %w", t, err)
		}
		out[i] = uint32(n)
	}
	return out, nil
}

// capTokens keeps the first tickerMaxTokens tokens (the caller's order, so
// the same ones every connect) and says how many it dropped.
func capTokens(tokens []uint32) (kept []uint32, skipped int) {
	if len(tokens) <= tickerMaxTokens {
		return tokens, 0
	}
	return tokens[:tickerMaxTokens], len(tokens) - tickerMaxTokens
}

// marketDataCredentials returns the market-data account's API key and a live
// access token, for the ticker and the historical API.
func marketDataCredentials(ctx context.Context, accounts *account.Store, sessions *session.Store) (apiKey, accessToken string, err error) {
	userID, err := accounts.MarketDataUser(ctx, BrokerName)
	if errors.Is(err, account.ErrNotFound) {
		return "", "", errors.New("kite market data: no market data account, choose one under Settings → Brokers")
	}
	if err != nil {
		return "", "", fmt.Errorf("kite market data: %w", err)
	}
	creds, err := accounts.Get(ctx, userID, BrokerName)
	if err != nil {
		return "", "", fmt.Errorf("kite market data credentials: %w", err)
	}
	sess, err := sessions.Get(ctx, userID, BrokerName)
	if errors.Is(err, session.ErrNoSession) {
		return "", "", errors.New("kite market data: not connected, log in to Kite from the UI")
	}
	if err != nil {
		return "", "", fmt.Errorf("kite market data session: %w", err)
	}
	if !time.Now().Before(sess.ExpiresAt) {
		return "", "", fmt.Errorf("kite market data: session expired at %s, log in to Kite from the UI",
			sess.ExpiresAt.In(config.IST).Format(time.RFC3339))
	}
	return creds.APIKey, sess.AccessToken, nil
}

// toTick converts a Kite tick to the domain Tick: rupees to paise, time to
// UTC. InstrumentID is left for ticker.Run to map from the Kite token.
func toTick(kt kitemodels.Tick) ticker.Tick {
	return ticker.Tick{
		LTPPaise: int64(math.Round(kt.LastPrice * 100)),
		Volume:   int64(kt.VolumeTraded),
		OI:       int64(kt.OI),
		At:       kt.Timestamp.UTC(),
	}
}
