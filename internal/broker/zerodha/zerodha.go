// Package zerodha is the Zerodha Kite Connect integration. It implements
// session.Authenticator (login URL, callback, logout), instrument.Fetcher
// (the public instruments file) and ticker.Stream (the live websocket), and
// is the only package that imports gokiteconnect.
package zerodha

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	kiteconnect "github.com/zerodha/gokiteconnect/v4"

	"github.com/accruett/trading/internal/broker/account"
	"github.com/accruett/trading/internal/broker/session"
	"github.com/accruett/trading/internal/config"
)

// Broker is the broker name used in broker_accounts and the API paths.
const Broker string = "zerodha"

// Authenticator is one user's Kite Connect login, built from their API key
// and secret.
type Authenticator struct {
	creds   account.Credentials
	baseURI string // Kite API root; "" is the library default (tests override it)
}

var _ session.Authenticator = (*Authenticator)(nil)

// New returns the Authenticator for one user's credentials. It is a
// session.Factory.
func New(creds account.Credentials) session.Authenticator {
	return &Authenticator{creds: creds}
}

// LoginURL is the Kite login page for the user's app. Kite adds state back
// onto the redirect URL (via redirect_params) as the "state" query parameter.
func (a *Authenticator) LoginURL(state string) string {
	return kiteconnect.New(a.creds.APIKey).GetLoginURLWithparams(url.Values{"state": {state}})
}

// Callback trades the request_token Kite sends back after login for an
// access token. gokiteconnect takes no context, so ctx is unused.
func (a *Authenticator) Callback(_ context.Context, query url.Values) (session.Session, error) {
	if status := query.Get("status"); status != "success" {
		return session.Session{}, fmt.Errorf("kite login not completed (status %q)", status)
	}
	requestToken := query.Get("request_token")
	if requestToken == "" {
		return session.Session{}, errors.New("kite callback has no request_token")
	}
	us, err := a.client().GenerateSession(requestToken, a.creds.APISecret)
	if err != nil {
		return session.Session{}, fmt.Errorf("kite generate session: %w", err)
	}
	return session.Session{
		AccountID:   us.UserID,
		AccountName: us.UserName,
		AccessToken: us.AccessToken,
		ExpiresAt:   expiresAt(time.Now()),
	}, nil
}

// Revoke invalidates accessToken at Kite. gokiteconnect takes no context, so
// ctx is unused.
func (a *Authenticator) Revoke(_ context.Context, accessToken string) error {
	kc := a.client()
	kc.SetAccessToken(accessToken)
	if _, err := kc.InvalidateAccessToken(); err != nil {
		return fmt.Errorf("kite invalidate access token: %w", err)
	}
	return nil
}

// client returns a Kite client for the user's API key.
func (a *Authenticator) client() *kiteconnect.Client {
	kc := kiteconnect.New(a.creds.APIKey)
	if a.baseURI != "" {
		kc.SetBaseURI(a.baseURI)
	}
	return kc
}

// expiresAt returns when a token issued at now stops working: Kite invalidates
// every access token at 06:00 IST, so the first 06:00 IST after now, in UTC.
func expiresAt(now time.Time) time.Time {
	ist := now.In(config.IST)
	reset := time.Date(ist.Year(), ist.Month(), ist.Day(), 6, 0, 0, 0, config.IST)
	if !reset.After(now) {
		reset = reset.AddDate(0, 0, 1)
	}
	return reset.UTC()
}
