package session

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/accruett/trading/internal/broker/account"
	"github.com/accruett/trading/internal/user/auth"
)

const (
	stateCookie = "broker_login_state"
	stateTTL    = 5 * 60 // seconds the user has to finish the broker login
	basePath    = "/api/v1/broker-sessions"
	settingsURL = "/settings/brokers"
)

// Login results sent back to the UI as ?session=<result>.
const (
	resultOK            = "ok"
	resultFailed        = "failed"
	resultNoCredentials = "no_credentials"
	resultUnavailable   = "unavailable"
)

// States in the status response.
const (
	stateConnected    = "connected"
	stateExpired      = "expired"
	stateDisconnected = "disconnected"
)

// sessionStore is the part of *Store the handlers use; tests pass a fake.
// It has no Get, so no endpoint can return a live token.
type sessionStore interface {
	Save(ctx context.Context, userID int64, s Session) error
	List(ctx context.Context, userID int64) ([]Status, error)
	Delete(ctx context.Context, userID int64, broker string) (Session, error)
}

// credentialStore is the part of *account.Store the handlers use.
type credentialStore interface {
	Get(ctx context.Context, userID int64, broker string) (account.Credentials, error)
}

// handler holds what the broker-session endpoints need; each method is one
// endpoint. The user always comes from the session (auth.CurrentUser).
type handler struct {
	sessions  sessionStore
	creds     credentialStore
	factories map[string]Factory
	secure    bool // Secure cookies (cfg.IsProd())
	now       func() time.Time
}

// RegisterRoutes adds /broker-sessions to a group that is behind
// auth.RequireUser. factories maps a broker name to how to build its
// Authenticator; only those brokers can log in.
func RegisterRoutes(
	authed *gin.RouterGroup, sessions sessionStore, creds credentialStore,
	factories map[string]Factory, secure bool, now func() time.Time,
) {
	h := &handler{sessions: sessions, creds: creds, factories: factories, secure: secure, now: now}
	g := authed.Group("/broker-sessions")
	g.GET("", h.list)
	g.GET("/:broker/login", h.login)
	g.GET("/:broker/callback", h.callback)
	g.DELETE("/:broker", h.disconnect)
}

// statusResponse is the API shape of one saved account's connection. The
// token is never returned.
type statusResponse struct {
	Broker      string     `json:"broker"`
	State       string     `json:"state"`
	AccountID   string     `json:"account_id"`
	AccountName string     `json:"account_name"`
	ExpiresAt   *time.Time `json:"expires_at"` // null when disconnected
}

type listResponse struct {
	Sessions []statusResponse `json:"sessions"`
}

// list returns the connection state of each of the user's saved accounts.
// GET /api/v1/broker-sessions
func (h *handler) list(c *gin.Context) {
	statuses, err := h.sessions.List(c.Request.Context(), auth.CurrentUser(c).ID)
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list broker sessions"})
		return
	}
	now := h.now()
	out := make([]statusResponse, 0, len(statuses))
	for _, s := range statuses {
		r := statusResponse{Broker: s.Broker, State: stateDisconnected}
		if s.Connected {
			r.State = stateConnected
			if !s.ExpiresAt.After(now) {
				r.State = stateExpired
			}
			r.AccountID, r.AccountName = s.AccountID, s.AccountName
			expiresAt := s.ExpiresAt
			r.ExpiresAt = &expiresAt
		}
		out = append(out, r)
	}
	c.JSON(http.StatusOK, listResponse{Sessions: out})
}

// login sends the browser to the broker's login page with a fresh CSRF state.
// GET /api/v1/broker-sessions/:broker/login
func (h *handler) login(c *gin.Context) {
	broker := c.Param("broker")
	authn, result, err := h.authenticator(c, broker)
	if result != "" {
		fail(c, broker, result, err)
		return
	}
	state := newState()
	h.setStateCookie(c, state, stateTTL)
	c.Redirect(http.StatusFound, authn.LoginURL(state))
}

// callback is where the broker sends the browser back after login: check the
// state, turn the callback into a session and store it.
// GET /api/v1/broker-sessions/:broker/callback
func (h *handler) callback(c *gin.Context) {
	broker := c.Param("broker")
	// one use only, whatever happens next
	want, _ := c.Cookie(stateCookie)
	h.setStateCookie(c, "", -1)
	got := c.Query("state")
	if want == "" || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		fail(c, broker, resultFailed, errors.New("broker callback: missing or mismatched state"))
		return
	}

	authn, result, err := h.authenticator(c, broker)
	if result != "" {
		fail(c, broker, result, err)
		return
	}
	sess, err := authn.Callback(c.Request.Context(), c.Request.URL.Query())
	if err != nil {
		fail(c, broker, resultFailed, fmt.Errorf("%s callback: %w", broker, err))
		return
	}
	sess.Broker = broker
	if err := h.sessions.Save(c.Request.Context(), auth.CurrentUser(c).ID, sess); err != nil {
		fail(c, broker, resultFailed, err)
		return
	}
	redirectResult(c, broker, resultOK)
}

// disconnect deletes the user's session and revokes it at the broker
// (best-effort: a failed revoke is logged; the local session is gone either
// way). Disconnecting when not connected is not an error.
// DELETE /api/v1/broker-sessions/:broker
func (h *handler) disconnect(c *gin.Context) {
	broker := c.Param("broker")
	userID := auth.CurrentUser(c).ID
	sess, err := h.sessions.Delete(c.Request.Context(), userID, broker)
	if errors.Is(err, ErrNoSession) {
		c.Status(http.StatusNoContent)
		return
	}
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to disconnect"})
		return
	}
	if sess.ExpiresAt.After(h.now()) {
		if err := h.revoke(c, userID, sess); err != nil {
			_ = c.Error(err)
		}
	}
	c.Status(http.StatusNoContent)
}

// revoke invalidates sess at the broker, if a factory and credentials exist.
func (h *handler) revoke(c *gin.Context, userID int64, sess Session) error {
	factory := h.factories[sess.Broker]
	if factory == nil {
		return nil
	}
	creds, err := h.creds.Get(c.Request.Context(), userID, sess.Broker)
	if err != nil {
		return fmt.Errorf("revoke %s session: %w", sess.Broker, err)
	}
	if err := factory(creds).Revoke(c.Request.Context(), sess.AccessToken); err != nil {
		return fmt.Errorf("revoke %s session: %w", sess.Broker, err)
	}
	return nil
}

// authenticator builds the user's Authenticator for broker. When it can't,
// result is the login result to redirect with, and err (if any) is the error
// to log.
func (h *handler) authenticator(c *gin.Context, broker string) (authn Authenticator, result string, err error) {
	factory := h.factories[broker]
	if factory == nil {
		return nil, resultUnavailable, nil
	}
	creds, err := h.creds.Get(c.Request.Context(), auth.CurrentUser(c).ID, broker)
	if errors.Is(err, account.ErrNotFound) {
		return nil, resultNoCredentials, nil
	}
	if err != nil {
		return nil, resultFailed, err
	}
	return factory(creds), "", nil
}

// setStateCookie sets (or with maxAge -1 clears) the login's CSRF state
// cookie. Lax, so it comes back on the broker's top-level redirect.
func (h *handler) setStateCookie(c *gin.Context, value string, maxAge int) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(stateCookie, value, maxAge, basePath, "", h.secure, true)
}

// fail logs err (if any) and redirects with result.
func fail(c *gin.Context, broker, result string, err error) {
	if err != nil {
		_ = c.Error(err)
	}
	redirectResult(c, broker, result)
}

// redirectResult sends the browser back to the broker settings page with the
// login result.
func redirectResult(c *gin.Context, broker, result string) {
	q := url.Values{"session": {result}, "broker": {broker}}
	c.Redirect(http.StatusFound, settingsURL+"?"+q.Encode())
}

// newState returns 32 random bytes, base64url, for the login CSRF state.
func newState() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never returns an error (Go 1.24+)
	return base64.RawURLEncoding.EncodeToString(b)
}
