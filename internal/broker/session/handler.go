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
	stateCookiePrefix = "broker_login_state_"
	stateBytes        = 32
	stateTTL          = 5 * 60 // seconds the user has to finish the broker login
	basePath          = "/api/v1/broker-sessions"
	settingsURL       = "/settings/brokers"
)

// Login results sent back to the UI as ?session=<result>.
const (
	resultOK            = "ok"
	resultFailed        = "failed"
	resultNoCredentials = "no_credentials"
	resultUnavailable   = "unavailable"
	resultLoggedOut     = "logged_out" // the app session ended during the broker login
)

// States in the status response.
const (
	stateConnected    = "connected"
	stateExpired      = "expired"
	stateStale        = "stale" // issued for an API key the account no longer has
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

// RegisterRoutes adds /broker-sessions to api. It adds the login check to
// each route itself: the JSON endpoints answer 401 like the rest of the API,
// while login and callback are browser navigations and redirect to the
// settings page instead. factories maps a broker name to how to build its
// Authenticator; a supported broker without one reports login_available
// false. It panics if factories names a broker account.IsSupported rejects,
// which is a wiring bug.
func RegisterRoutes(
	api *gin.RouterGroup, users auth.UserLookup, sessions sessionStore, creds credentialStore,
	factories map[string]Factory, secure bool, now func() time.Time,
) {
	for name := range factories {
		if !account.IsSupported(name) {
			panic(fmt.Sprintf("session: factory for unsupported broker %q", name))
		}
	}
	h := &handler{sessions: sessions, creds: creds, factories: factories, secure: secure, now: now}
	needUser, needUserPage := auth.RequireUser(users), auth.RequireUserOr(users, h.noUser)
	g := api.Group("/broker-sessions")
	g.GET("", needUser, h.list)
	g.GET("/:broker/login", needUserPage, h.login)
	g.GET("/:broker/callback", needUserPage, h.callback)
	g.DELETE("/:broker", needUser, h.disconnect)
}

// statusResponse is the API shape of one saved account's connection. The
// token is never returned.
type statusResponse struct {
	Broker         string     `json:"broker"`
	State          string     `json:"state"`
	AccountID      string     `json:"account_id"`
	AccountName    string     `json:"account_name"`
	ExpiresAt      *time.Time `json:"expires_at"` // null when disconnected
	LoginAvailable bool       `json:"login_available"`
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
		r := statusResponse{Broker: s.Broker, State: stateDisconnected, LoginAvailable: h.factories[s.Broker] != nil}
		if s.Connected {
			r.State = stateConnected
			if s.Stale {
				r.State = stateStale
			}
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
	if !account.IsSupported(broker) {
		redirectResult(c, "", resultUnavailable)
		return
	}
	bl, result, err := h.authenticator(c, broker)
	if result != "" {
		fail(c, broker, result, err)
		return
	}
	state := newState()
	h.setStateCookie(c, broker, stateCookieName(state), state, stateTTL)
	c.Redirect(http.StatusFound, bl.authn.LoginURL(state))
}

// callback is where the broker sends the browser back after login: check the
// state, exchange the callback for a session and store it.
// GET /api/v1/broker-sessions/:broker/callback
func (h *handler) callback(c *gin.Context) {
	broker := c.Param("broker")
	if !account.IsSupported(broker) {
		redirectResult(c, "", resultUnavailable)
		return
	}
	got := c.Query("state")
	if !validState(got) {
		fail(c, broker, resultFailed, errors.New("broker callback: missing or malformed state"))
		return
	}
	// one use only, whatever happens next
	name := stateCookieName(got)
	want, cookieErr := c.Cookie(name)
	h.setStateCookie(c, broker, name, "", -1)
	if cookieErr != nil || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		fail(c, broker, resultFailed, errors.New("broker callback: missing or mismatched state"))
		return
	}

	bl, result, err := h.authenticator(c, broker)
	if result != "" {
		fail(c, broker, result, err)
		return
	}
	sess, err := bl.authn.Exchange(c.Request.Context(), c.Request.URL.Query())
	if err == nil && (sess.AccessToken == "" || !sess.ExpiresAt.After(h.now())) {
		err = errors.New("broker returned an empty or already expired session")
	}
	if err != nil {
		fail(c, broker, resultFailed, fmt.Errorf("exchange %s callback: %w", broker, err))
		return
	}
	sess.Broker, sess.APIKey = broker, bl.apiKey
	if err := h.sessions.Save(c.Request.Context(), auth.CurrentUser(c).ID, sess); err != nil {
		fail(c, broker, resultFailed, err)
		return
	}
	redirectResult(c, broker, resultOK)
}

// noUser answers login and callback when there is no valid app session:
// back to the settings page, whose route guard sends the user to /login first.
func (h *handler) noUser(c *gin.Context, err error) {
	broker := c.Param("broker")
	if !account.IsSupported(broker) {
		broker = ""
	}
	if err != nil {
		fail(c, broker, resultFailed, err)
		return
	}
	redirectResult(c, broker, resultLoggedOut)
}

// disconnect deletes the user's session and revokes it at the broker
// (best-effort: a failed revoke, or a token that can't be decrypted, is
// logged; the local session is gone either way). Disconnecting when not
// connected is not an error. Like account's remove it accepts any broker name.
// DELETE /api/v1/broker-sessions/:broker
func (h *handler) disconnect(c *gin.Context) {
	broker := c.Param("broker")
	userID := auth.CurrentUser(c).ID
	sess, err := h.sessions.Delete(c.Request.Context(), userID, broker)
	switch {
	case errors.Is(err, ErrNoSession):
		c.Status(http.StatusNoContent)
		return
	case errors.Is(err, ErrTokenUnreadable):
		_ = c.Error(err) // the row is gone; there's no token to revoke with
		c.Status(http.StatusNoContent)
		return
	case err != nil:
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
	// the token belongs to the key it was issued for, which may differ from
	// the one saved now
	creds.APIKey = sess.APIKey
	if err := factory(creds).Revoke(c.Request.Context(), sess.AccessToken); err != nil {
		return fmt.Errorf("revoke %s session: %w", sess.Broker, err)
	}
	return nil
}

// brokerLogin is the user's Authenticator for one broker and the API key it
// was built from.
type brokerLogin struct {
	authn  Authenticator
	apiKey string
}

// authenticator builds the user's brokerLogin for broker. When it can't,
// result is the login result to redirect with, and err (if any) is the error
// to log.
func (h *handler) authenticator(c *gin.Context, broker string) (bl brokerLogin, result string, err error) {
	factory := h.factories[broker]
	if factory == nil {
		return brokerLogin{}, resultUnavailable, nil
	}
	creds, err := h.creds.Get(c.Request.Context(), auth.CurrentUser(c).ID, broker)
	if errors.Is(err, account.ErrNotFound) {
		return brokerLogin{}, resultNoCredentials, nil
	}
	if err != nil {
		return brokerLogin{}, resultFailed, err
	}
	return brokerLogin{authn: factory(creds), apiKey: creds.APIKey}, "", nil
}

// stateCookieName names a login's state cookie after the first 16 characters
// (96 bits) of its state, so logins started in other tabs don't overwrite
// each other. state must pass validState or come from newState.
func stateCookieName(state string) string { return stateCookiePrefix + state[:16] }

// validState reports whether s looks like a newState value, so it is safe to
// put in a cookie name.
func validState(s string) bool {
	b, err := base64.RawURLEncoding.DecodeString(s)
	return err == nil && len(b) == stateBytes
}

// setStateCookie sets (or with maxAge -1 clears) a login's CSRF state cookie.
// It is scoped to this broker's paths, so one broker's state can't complete
// another broker's login. Lax, so it comes back on the broker's top-level
// redirect.
func (h *handler) setStateCookie(c *gin.Context, broker, name, value string, maxAge int) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(name, value, maxAge, basePath+"/"+url.PathEscape(broker), "", h.secure, true)
}

// fail logs err (if any) and redirects with result.
func fail(c *gin.Context, broker, result string, err error) {
	if err != nil {
		_ = c.Error(err)
	}
	redirectResult(c, broker, result)
}

// redirectResult sends the browser back to the broker settings page with the
// login result. An empty broker is left out of the URL.
func redirectResult(c *gin.Context, broker, result string) {
	q := url.Values{"session": {result}}
	if broker != "" {
		q.Set("broker", broker)
	}
	c.Redirect(http.StatusFound, settingsURL+"?"+q.Encode())
}

// newState returns stateBytes random bytes, base64url, for the login CSRF state.
func newState() string {
	b := make([]byte, stateBytes)
	_, _ = rand.Read(b) // never returns an error (Go 1.24+)
	return base64.RawURLEncoding.EncodeToString(b)
}
