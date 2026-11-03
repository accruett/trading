package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"github.com/accruett/trading/internal/broker/account"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/user/auth"
)

const (
	testUserID = int64(7)
	testToken  = "tok-test-must-not-leak"
	testKey    = "key-user7"
)

var testNow = time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)

// fakeUsers resolves any cookie to testUserID, or fails with err, so requests
// go through the real auth middleware and auth.CurrentUser.
type fakeUsers struct{ err error }

func (f fakeUsers) GetSessionUser(context.Context, []byte) (db.GetSessionUserRow, error) {
	if f.err != nil {
		return db.GetSessionUserRow{}, f.err
	}
	return db.GetSessionUserRow{ID: testUserID, Email: "user@example.com"}, nil
}

// fakeStore records saves and serves canned List/Delete results.
type fakeStore struct {
	mu        sync.Mutex
	saved     []Session
	savedFor  []int64
	statuses  []Status
	deleted   Session
	deleteErr error
	err       error // returned by every call when set
}

func (f *fakeStore) Save(_ context.Context, userID int64, s Session) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.saved = append(f.saved, s)
	f.savedFor = append(f.savedFor, userID)
	return nil
}

func (f *fakeStore) List(context.Context, int64) ([]Status, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.statuses, nil
}

func (f *fakeStore) Delete(context.Context, int64, string) (Session, error) {
	if f.err != nil {
		return Session{}, f.err
	}
	return f.deleted, f.deleteErr
}

// fakeCreds returns testKey credentials for testUserID, or err.
type fakeCreds struct{ err error }

func (f fakeCreds) Get(_ context.Context, userID int64, broker string) (account.Credentials, error) {
	if f.err != nil {
		return account.Credentials{}, f.err
	}
	if userID != testUserID {
		return account.Credentials{}, account.ErrNotFound
	}
	return account.Credentials{Broker: broker, APIKey: testKey, APISecret: "secret"}, nil
}

// fakeAuth records how it was built and used.
type fakeAuth struct {
	mu          sync.Mutex
	builtWith   []string // API keys passed to the factory
	callbackIn  url.Values
	callback    Session
	callbackErr error
	revoked     []string
	revokeErr   error
}

func (f *fakeAuth) factory(creds account.Credentials) Authenticator {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.builtWith = append(f.builtWith, creds.APIKey)
	return &fakeAuthn{f: f, key: creds.APIKey}
}

type fakeAuthn struct {
	f   *fakeAuth
	key string
}

func (a *fakeAuthn) LoginURL(state string) string {
	return "https://broker.example/login?" + url.Values{"api_key": {a.key}, "state": {state}}.Encode()
}

func (a *fakeAuthn) Callback(_ context.Context, cb url.Values) (Session, error) {
	a.f.callbackIn = cb
	return a.f.callback, a.f.callbackErr
}

func (a *fakeAuthn) Revoke(_ context.Context, token string) error {
	a.f.revoked = append(a.f.revoked, token)
	return a.f.revokeErr
}

type env struct {
	store *fakeStore
	creds fakeCreds
	auth  *fakeAuth
	// noFactory leaves zerodha without an Authenticator
	noFactory bool
	// usersErr fails the app session lookup (pgx.ErrNoRows: logged out)
	usersErr error
}

func newEnv() *env {
	return &env{
		store: &fakeStore{},
		auth: &fakeAuth{callback: Session{
			AccountID: "AB1234", AccountName: "Test", AccessToken: testToken, ExpiresAt: testNow.Add(20 * time.Hour),
		}},
	}
}

func (e *env) router() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	api := r.Group("/api/v1", auth.CrossOrigin())
	factories := map[string]Factory{}
	if !e.noFactory {
		factories["zerodha"] = e.auth.factory
	}
	RegisterRoutes(api, fakeUsers{err: e.usersErr}, e.store, e.creds, factories, true,
		func() time.Time { return testNow })
	return r
}

// testCookie is a request cookie; the attributes only satisfy gosec, the
// server never sees them.
func testCookie(name, value string) *http.Cookie {
	return &http.Cookie{Name: name, Value: value, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}
}

func do(t *testing.T, r http.Handler, method, path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), method, path, nil)
	req.AddCookie(testCookie("session", "any-token"))
	for _, c := range cookies {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// result returns the session= result of a redirect to the settings page for
// zerodha.
func result(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	return resultFor(t, w, "zerodha")
}

// resultFor is result for a redirect whose broker= is wantBroker ("" for
// none).
func resultFor(t *testing.T, w *httptest.ResponseRecorder, wantBroker string) string {
	t.Helper()
	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302 (body %s)", w.Code, w.Body)
	}
	u, err := url.Parse(w.Header().Get("Location"))
	if err != nil || u.Path != settingsURL {
		t.Fatalf("Location = %q, want %s?...", w.Header().Get("Location"), settingsURL)
	}
	if b, ok := u.Query()["broker"]; wantBroker == "" && ok || wantBroker != "" && (len(b) != 1 || b[0] != wantBroker) {
		t.Errorf("broker = %q, want %q", b, wantBroker)
	}
	return u.Query().Get("session")
}

// stateCookiesOf returns the login state cookies a response sets or clears.
func stateCookiesOf(w *httptest.ResponseRecorder) []*http.Cookie {
	var out []*http.Cookie
	for _, c := range w.Result().Cookies() {
		if strings.HasPrefix(c.Name, stateCookiePrefix) {
			out = append(out, c)
		}
	}
	return out
}

func TestList(t *testing.T) {
	e := newEnv()
	e.store.statuses = []Status{
		{Broker: "zerodha", Connected: true, AccountID: "AB1234", AccountName: "Test", ExpiresAt: testNow.Add(time.Hour)},
		{Broker: "expired", Connected: true, AccountID: "CD5678", ExpiresAt: testNow},
		{Broker: "none"},
		{Broker: "stale", Connected: true, Stale: true, AccountID: "EF9012", ExpiresAt: testNow.Add(time.Hour)},
		{Broker: "stale-expired", Connected: true, Stale: true, ExpiresAt: testNow},
	}
	w := do(t, e.router(), http.MethodGet, "/api/v1/broker-sessions")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	var resp listResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Sessions) != 5 {
		t.Fatalf("sessions = %+v, want 5", resp.Sessions)
	}
	conn, exp, none, stale, staleExp := resp.Sessions[0], resp.Sessions[1], resp.Sessions[2], resp.Sessions[3], resp.Sessions[4]
	if conn.State != stateConnected || conn.AccountID != "AB1234" || conn.ExpiresAt == nil || !conn.LoginAvailable {
		t.Errorf("connected = %+v", conn)
	}
	if exp.State != stateExpired || exp.LoginAvailable {
		t.Errorf("expired at now = %+v, want expired and no login (no factory)", exp)
	}
	if none.State != stateDisconnected || none.ExpiresAt != nil {
		t.Errorf("disconnected = %+v, want null expires_at", none)
	}
	if stale.State != stateStale || stale.AccountID != "EF9012" || stale.ExpiresAt == nil {
		t.Errorf("stale = %+v, want stale with account and expiry", stale)
	}
	if staleExp.State != stateExpired {
		t.Errorf("stale and expired = %+v, want expired", staleExp)
	}
	if !strings.Contains(w.Body.String(), `"expires_at":null`) {
		t.Errorf("body = %s, want an explicit null expires_at", w.Body)
	}
}

func TestListEmptyAndError(t *testing.T) {
	e := newEnv()
	if w := do(t, e.router(), http.MethodGet, "/api/v1/broker-sessions"); !strings.Contains(w.Body.String(), `"sessions":[]`) {
		t.Errorf("empty body = %s, want sessions: []", w.Body)
	}
	e.store.err = errors.New("pg: connection refused")
	w := do(t, e.router(), http.MethodGet, "/api/v1/broker-sessions")
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "refused") {
		t.Errorf("store error: %d %s, want 500 without details", w.Code, w.Body)
	}
}

func TestLogin(t *testing.T) {
	t.Run("unsupported broker", func(t *testing.T) {
		w := do(t, newEnv().router(), http.MethodGet, "/api/v1/broker-sessions/upstox/login")
		if got := resultFor(t, w, ""); got != resultUnavailable {
			t.Errorf("result = %q, want unavailable", got)
		}
	})
	t.Run("no factory", func(t *testing.T) {
		e := newEnv()
		e.noFactory = true
		if got := result(t, do(t, e.router(), http.MethodGet, "/api/v1/broker-sessions/zerodha/login")); got != resultUnavailable {
			t.Errorf("result = %q, want unavailable", got)
		}
	})
	t.Run("no credentials", func(t *testing.T) {
		e := newEnv()
		e.creds.err = account.ErrNotFound
		if got := result(t, do(t, e.router(), http.MethodGet, "/api/v1/broker-sessions/zerodha/login")); got != resultNoCredentials {
			t.Errorf("result = %q, want no_credentials", got)
		}
	})
	t.Run("credentials error", func(t *testing.T) {
		e := newEnv()
		e.creds.err = errors.New("db down")
		if got := result(t, do(t, e.router(), http.MethodGet, "/api/v1/broker-sessions/zerodha/login")); got != resultFailed {
			t.Errorf("result = %q, want failed", got)
		}
	})
	t.Run("success", func(t *testing.T) {
		e := newEnv()
		w := do(t, e.router(), http.MethodGet, "/api/v1/broker-sessions/zerodha/login")
		if w.Code != http.StatusFound {
			t.Fatalf("status = %d, want 302", w.Code)
		}
		cs := stateCookiesOf(w)
		if len(cs) != 1 || !validState(cs[0].Value) || cs[0].Name != stateCookieName(cs[0].Value) {
			t.Fatalf("state cookies = %+v, want one random state named after its value", cs)
		}
		c := cs[0]
		if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode ||
			c.Path != "/api/v1/broker-sessions/zerodha" || c.MaxAge != stateTTL {
			t.Errorf("state cookie = %+v, want HttpOnly, Secure, Lax, broker path, 5 min", c)
		}
		loc, _ := url.Parse(w.Header().Get("Location"))
		if loc.Host != "broker.example" || loc.Query().Get("api_key") != testKey || loc.Query().Get("state") != c.Value {
			t.Errorf("Location = %s, want this user's key and the cookie's state", loc)
		}
	})
}

func TestCallback(t *testing.T) {
	state := newState()
	cookie := testCookie(stateCookieName(state), state)
	// same cookie name as state, different value
	sameName := state[:16] + newState()[16:]
	path := "/api/v1/broker-sessions/zerodha/callback?status=success&request_token=rt&state="

	tests := []struct {
		name    string
		setup   func(e *env)
		query   string
		cookie  *http.Cookie
		want    string
		wantSav bool
	}{
		{"missing cookie", nil, state, nil, resultFailed, false},
		{"other login's state", nil, newState(), cookie, resultFailed, false},
		{"mismatched state", nil, sameName, cookie, resultFailed, false},
		{"empty state", nil, "", cookie, resultFailed, false},
		{"malformed state", nil, "not;a=state", cookie, resultFailed, false},
		{"no credentials", func(e *env) { e.creds.err = account.ErrNotFound }, state, cookie, resultNoCredentials, false},
		{"no factory", func(e *env) { e.noFactory = true }, state, cookie, resultUnavailable, false},
		{"no factory, no credentials", func(e *env) {
			e.noFactory = true
			e.creds.err = account.ErrNotFound
		}, state, cookie, resultUnavailable, false},
		{"callback error", func(e *env) { e.auth.callbackErr = errors.New("bad token") }, state, cookie, resultFailed, false},
		{"empty token", func(e *env) { e.auth.callback.AccessToken = "" }, state, cookie, resultFailed, false},
		{"already expired", func(e *env) { e.auth.callback.ExpiresAt = testNow }, state, cookie, resultFailed, false},
		{"save error", func(e *env) { e.store.err = account.ErrNotFound }, state, cookie, resultFailed, false},
		{"success", nil, state, cookie, resultOK, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv()
			if tt.setup != nil {
				tt.setup(e)
			}
			var cookies []*http.Cookie
			if tt.cookie != nil {
				cookies = append(cookies, tt.cookie)
			}
			w := do(t, e.router(), http.MethodGet, path+url.QueryEscape(tt.query), cookies...)
			if got := result(t, w); got != tt.want {
				t.Errorf("result = %q, want %q", got, tt.want)
			}
			cs := stateCookiesOf(w)
			if validState(tt.query) {
				// the cookie for the state that came back is cleared
				if len(cs) != 1 || cs[0].Name != stateCookieName(tt.query) || cs[0].MaxAge >= 0 {
					t.Errorf("state cookies = %+v, want %s cleared", cs, stateCookieName(tt.query))
				}
			} else if len(cs) != 0 {
				t.Errorf("state cookies = %+v, want none touched for a malformed state", cs)
			}
			if !tt.wantSav {
				if len(e.store.saved) != 0 {
					t.Errorf("saved %v on a failed callback", e.store.saved)
				}
				return
			}
			if len(e.store.saved) != 1 {
				t.Fatalf("saved = %v, want one session", e.store.saved)
			}
			s := e.store.saved[0]
			if e.store.savedFor[0] != testUserID || s.Broker != "zerodha" || s.APIKey != testKey || s.AccessToken != testToken {
				t.Errorf("saved %+v for user %d, want zerodha/%s for user %d", s, e.store.savedFor[0], testKey, testUserID)
			}
			if e.auth.callbackIn.Get("request_token") != "rt" {
				t.Errorf("Callback got %v, want the callback query", e.auth.callbackIn)
			}
		})
	}

	t.Run("unsupported broker", func(t *testing.T) {
		w := do(t, newEnv().router(), http.MethodGet, "/api/v1/broker-sessions/upstox/callback?state="+state, cookie)
		if got := resultFor(t, w, ""); got != resultUnavailable {
			t.Errorf("result = %q, want unavailable", got)
		}
	})
}

// TestLoginInTwoTabs: a second login doesn't break the first one's callback.
func TestLoginInTwoTabs(t *testing.T) {
	e := newEnv()
	r := e.router()
	var cookies []*http.Cookie
	for range 2 {
		w := do(t, r, http.MethodGet, "/api/v1/broker-sessions/zerodha/login")
		cookies = append(cookies, stateCookiesOf(w)...)
	}
	if len(cookies) != 2 || cookies[0].Name == cookies[1].Name {
		t.Fatalf("state cookies = %+v, want two with different names", cookies)
	}
	first, second := cookies[0], cookies[1]
	w := do(t, r, http.MethodGet, "/api/v1/broker-sessions/zerodha/callback?state="+first.Value,
		testCookie(first.Name, first.Value), testCookie(second.Name, second.Value))
	if got := result(t, w); got != resultOK {
		t.Errorf("first tab's callback = %q, want ok", got)
	}
	if cs := stateCookiesOf(w); len(cs) != 1 || cs[0].Name != first.Name {
		t.Errorf("cookies touched = %+v, want only the first tab's cleared", cs)
	}
}

// TestNoAppSession: login and callback redirect, the JSON endpoints answer 401/500.
func TestNoAppSession(t *testing.T) {
	for _, tt := range []struct {
		name       string
		usersErr   error
		wantResult string
		wantStatus int
	}{
		{"logged out", pgx.ErrNoRows, resultLoggedOut, http.StatusUnauthorized},
		{"lookup error", errors.New("pg: connection refused"), resultFailed, http.StatusInternalServerError},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv()
			e.usersErr = tt.usersErr
			r := e.router()
			for _, p := range []string{"zerodha/login", "zerodha/callback?state=" + newState()} {
				if got := result(t, do(t, r, http.MethodGet, "/api/v1/broker-sessions/"+p)); got != tt.wantResult {
					t.Errorf("%s: result = %q, want %q", p, got, tt.wantResult)
				}
			}
			if got := resultFor(t, do(t, r, http.MethodGet, "/api/v1/broker-sessions/upstox/login"), ""); got != tt.wantResult {
				t.Errorf("unsupported broker: result = %q, want %q", got, tt.wantResult)
			}
			for _, m := range []string{http.MethodGet, http.MethodDelete} {
				p := "/api/v1/broker-sessions"
				if m == http.MethodDelete {
					p += "/zerodha"
				}
				w := do(t, r, m, p)
				if w.Code != tt.wantStatus || !strings.HasPrefix(w.Body.String(), `{"error":`) {
					t.Errorf("%s %s = %d %s, want %d JSON", m, p, w.Code, w.Body, tt.wantStatus)
				}
			}
			if len(e.store.saved) != 0 || len(e.auth.builtWith) != 0 {
				t.Error("handlers ran without an app session")
			}
		})
	}
}

func TestDisconnect(t *testing.T) {
	live := Session{Broker: "zerodha", APIKey: "old-key", AccessToken: testToken, ExpiresAt: testNow.Add(time.Hour)}
	tests := []struct {
		name        string
		setup       func(e *env)
		want        int
		wantRevoked bool
	}{
		{"not connected", func(e *env) { e.store.deleteErr = ErrNoSession }, http.StatusNoContent, false},
		{"connected", func(e *env) { e.store.deleted = live }, http.StatusNoContent, true},
		{"revoke fails", func(e *env) { e.store.deleted = live; e.auth.revokeErr = errors.New("kite down") }, http.StatusNoContent, true},
		{"expired: no revoke", func(e *env) {
			e.store.deleted = live
			e.store.deleted.ExpiresAt = testNow
		}, http.StatusNoContent, false},
		{"no factory: no revoke", func(e *env) { e.store.deleted = live; e.noFactory = true }, http.StatusNoContent, false},
		{"token unreadable", func(e *env) {
			e.store.deleted = Session{Broker: "zerodha", APIKey: "old-key", ExpiresAt: testNow.Add(time.Hour)}
			e.store.deleteErr = fmt.Errorf("decrypt zerodha token: %w: cipher: message authentication failed", ErrTokenUnreadable)
		}, http.StatusNoContent, false},
		{"store error", func(e *env) { e.store.err = errors.New("pg: connection refused") }, http.StatusInternalServerError, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv()
			tt.setup(e)
			w := do(t, e.router(), http.MethodDelete, "/api/v1/broker-sessions/zerodha")
			if w.Code != tt.want {
				t.Fatalf("status = %d, want %d", w.Code, tt.want)
			}
			if strings.Contains(w.Body.String(), "refused") {
				t.Errorf("body leaks the error: %s", w.Body)
			}
			if got := len(e.auth.revoked) == 1 && e.auth.revoked[0] == testToken; got != tt.wantRevoked {
				t.Errorf("revoked = %v, want revoked %v", e.auth.revoked, tt.wantRevoked)
			}
			if tt.wantRevoked && e.auth.builtWith[0] != "old-key" {
				t.Errorf("revoke built with key %q, want the session's key old-key", e.auth.builtWith[0])
			}
		})
	}
}

func TestRegisterRoutesPanicsOnUnsupportedFactory(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("no panic for a factory of an unsupported broker")
		}
	}()
	r := gin.New()
	RegisterRoutes(r.Group("/api/v1"), fakeUsers{}, &fakeStore{}, fakeCreds{},
		map[string]Factory{"upstox": newEnv().auth.factory}, false, time.Now)
}

func TestSessionRedaction(t *testing.T) {
	s := Session{Broker: "zerodha", APIKey: "k", AccountID: "AB1234", AccessToken: testToken, ExpiresAt: testNow}
	var logBuf bytes.Buffer
	slog.New(slog.NewTextHandler(&logBuf, nil)).Info("sess", "s", s)
	for name, out := range map[string]string{
		"Sprint": fmt.Sprint(s),
		"%+v":    fmt.Sprintf("%+v", s),
		"%#v":    fmt.Sprintf("%#v", s),
		"%v ptr": fmt.Sprintf("%v", &s),
		"slog":   logBuf.String(),
	} {
		if strings.Contains(out, testToken) {
			t.Errorf("%s leaks the token: %s", name, out)
		}
	}
}
