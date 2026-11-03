// Package session connects a user's broker account: the broker login
// redirect and callback, the encrypted access token, connection status and
// logout. Broker-specific code implements Authenticator; this package imports
// no broker SDK.
package session

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"time"

	"github.com/accruett/trading/internal/broker/account"
)

// ErrNoSession means the user has no session row for that broker (never
// connected or already logged out).
var ErrNoSession = errors.New("broker session: none")

// ErrTokenUnreadable means a stored token couldn't be decrypted (wrong
// SECRETS_KEY or a tampered row).
var ErrTokenUnreadable = errors.New("broker session: token unreadable")

// Session is a broker login. AccessToken is a secret.
type Session struct {
	Broker      string // set by this package, not the Authenticator
	APIKey      string // key the token was issued for; set by this package
	AccountID   string // broker's user ID, e.g. Kite "AB1234"
	AccountName string
	AccessToken string
	ExpiresAt   time.Time
}

const redacted = "[redacted]"

// String hides AccessToken, so printing a Session can't leak it. It is on a
// value receiver so copies are redacted too.
func (s Session) String() string {
	return fmt.Sprintf("{Broker:%s APIKey:%s AccountID:%s AccessToken:%s ExpiresAt:%s}",
		s.Broker, s.APIKey, s.AccountID, redacted, s.ExpiresAt.Format(time.RFC3339))
}

// GoString hides AccessToken for %#v.
func (s Session) GoString() string { return "session.Session" + s.String() }

// LogValue hides AccessToken in slog output.
func (s Session) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("broker", s.Broker),
		slog.String("api_key", s.APIKey),
		slog.String("account_id", s.AccountID),
		slog.String("access_token", redacted),
		slog.Time("expires_at", s.ExpiresAt),
	)
}

// Status is a saved account's connection, without the token.
type Status struct {
	Broker      string
	Connected   bool // a session row exists (maybe stale or expired)
	Stale       bool // the session's api_key differs from the account's
	AccountID   string
	AccountName string
	ExpiresAt   time.Time // zero when !Connected
}

// Authenticator is one user's login with one broker, built from their credentials.
type Authenticator interface {
	// LoginURL is where the browser logs in. The broker must send state back
	// as the "state" query parameter on the callback.
	LoginURL(state string) string
	// Exchange turns the callback query into a Session with AccountID,
	// AccountName, AccessToken and ExpiresAt filled in.
	Exchange(ctx context.Context, callback url.Values) (Session, error)
	// Revoke invalidates accessToken at the broker.
	Revoke(ctx context.Context, accessToken string) error
}

// Factory builds an Authenticator from one user's credentials. No I/O.
type Factory func(creds account.Credentials) Authenticator
