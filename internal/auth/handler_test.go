package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/password"
)

const testPassword = "correct horse battery staple"

// testHash is hashed once: bcrypt cost 12 is ~250 ms per hash.
var testHash = sync.OnceValue(func() string {
	h, err := password.Hash(testPassword)
	if err != nil {
		panic(err)
	}
	return h
})

// fakeStore implements sessionStore and userStore in memory, with the same
// filtering rules as the SQL (expired sessions and disabled users don't resolve).
type fakeStore struct {
	mu       sync.Mutex
	users    map[string]db.User                    // by email
	sessions map[string]db.CreateUserSessionParams // by string(token hash)
	err      error                                 // returned by every call when set
}

func newFakeStore() *fakeStore {
	now := time.Now()
	disabled := now
	return &fakeStore{
		users: map[string]db.User{
			"alice@example.com": {ID: 1, Email: "alice@example.com", Name: "Alice", PasswordHash: testHash()},
			"bob@example.com":   {ID: 2, Email: "bob@example.com", Name: "Bob", PasswordHash: testHash(), DisabledAt: &disabled},
		},
		sessions: map[string]db.CreateUserSessionParams{},
	}
}

func (f *fakeStore) GetUserByEmail(_ context.Context, email string) (db.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return db.User{}, f.err
	}
	u, ok := f.users[email]
	if !ok {
		return db.User{}, pgx.ErrNoRows
	}
	return u, nil
}

func (f *fakeStore) CreateUserSession(_ context.Context, arg db.CreateUserSessionParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.sessions[string(arg.TokenHash)] = arg
	return nil
}

func (f *fakeStore) DeleteUserSession(_ context.Context, tokenHash []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	delete(f.sessions, string(tokenHash))
	return nil
}

func (f *fakeStore) GetSessionUser(_ context.Context, tokenHash []byte) (db.GetSessionUserRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return db.GetSessionUserRow{}, f.err
	}
	s, ok := f.sessions[string(tokenHash)]
	if !ok || !s.ExpiresAt.After(time.Now()) {
		return db.GetSessionUserRow{}, pgx.ErrNoRows
	}
	for _, u := range f.users {
		if u.ID == s.UserID && u.DisabledAt == nil {
			return db.GetSessionUserRow{ID: u.ID, Email: u.Email, Name: u.Name}, nil
		}
	}
	return db.GetSessionUserRow{}, pgx.ErrNoRows
}

func (f *fakeStore) sessionCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sessions)
}

func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode) // global: set once, before the parallel tests start
	os.Exit(m.Run())
}

func newRouter(f *fakeStore) *gin.Engine {
	r := gin.New()
	api := r.Group("/api/v1", CrossOrigin())
	RegisterRoutes(api, f, f, true, time.Now)
	authed := api.Group("", RequireUser(f))
	authed.GET("/whoami", func(c *gin.Context) { c.JSON(http.StatusOK, CurrentUser(c)) })
	authed.POST("/thing", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	return r
}

type reqOpt func(*http.Request)

func withCookie(ck *http.Cookie) reqOpt { return func(r *http.Request) { r.AddCookie(ck) } }

// rawCookie is a session cookie with the same flags the server sets.
func rawCookie(v string) *http.Cookie {
	return &http.Cookie{Name: cookieName, Value: v, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}
}

func withHeader(k, v string) reqOpt { return func(r *http.Request) { r.Header.Set(k, v) } }

func do(r http.Handler, method, path, body string, opts ...reqOpt) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, o := range opts {
		o(req)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func loginBody(email, pw string) string {
	b, _ := json.Marshal(map[string]string{"email": email, "password": pw})
	return string(b)
}

func sessionCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == cookieName {
			return ck
		}
	}
	t.Fatalf("no %q cookie in response; Set-Cookie = %q", cookieName, rec.Header().Values("Set-Cookie"))
	return nil
}

// login logs alice in and returns her session cookie.
func login(t *testing.T, r http.Handler) *http.Cookie {
	t.Helper()
	rec := do(r, http.MethodPost, "/api/v1/auth/login", loginBody("alice@example.com", testPassword))
	if rec.Code != http.StatusOK {
		t.Fatalf("login: status %d, body %s", rec.Code, rec.Body)
	}
	return sessionCookie(t, rec)
}

func TestLoginSuccess(t *testing.T) {
	t.Parallel()
	f := newFakeStore()
	r := newRouter(f)

	// email is trimmed and lowercased
	rec := do(r, http.MethodPost, "/api/v1/auth/login", loginBody("  Alice@Example.COM ", testPassword),
		withHeader("User-Agent", "test-agent"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var got userResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if want := (userResponse{ID: 1, Email: "alice@example.com", Name: "Alice"}); got != want {
		t.Errorf("body = %+v, want %+v", got, want)
	}
	if strings.Contains(rec.Body.String(), "$2") {
		t.Error("response contains a password hash")
	}

	ck := sessionCookie(t, rec)
	if !ck.HttpOnly || !ck.Secure || ck.SameSite != http.SameSiteLaxMode || ck.Path != "/" {
		t.Errorf("cookie flags: HttpOnly=%v Secure=%v SameSite=%v Path=%q, want true true Lax /",
			ck.HttpOnly, ck.Secure, ck.SameSite, ck.Path)
	}
	if ck.MaxAge != int(sessionTTL.Seconds()) {
		t.Errorf("MaxAge = %d, want %d", ck.MaxAge, int(sessionTTL.Seconds()))
	}

	s, ok := f.sessions[string(hashToken(ck.Value))]
	if !ok {
		t.Fatal("no session stored under the cookie's hash")
	}
	if s.UserID != 1 || s.UserAgent != "test-agent" {
		t.Errorf("session = %+v, want user 1, agent test-agent", s)
	}
	if d := time.Until(s.ExpiresAt) - sessionTTL; d > time.Minute || d < -time.Minute {
		t.Errorf("ExpiresAt = %v, want ~now+%v", s.ExpiresAt, sessionTTL)
	}
}

func TestLoginNewTokenEachTime(t *testing.T) {
	t.Parallel()
	f := newFakeStore()
	r := newRouter(f)
	a, b := login(t, r), login(t, r)
	if a.Value == b.Value {
		t.Error("two logins returned the same token")
	}
	if n := f.sessionCount(); n != 2 {
		t.Errorf("%d sessions, want 2", n)
	}
}

func TestLoginFailuresLookTheSame(t *testing.T) {
	t.Parallel()
	r := newRouter(newFakeStore())
	const want = `{"error":"invalid email or password"}`

	tests := []struct{ name, email, pw string }{
		{"wrong password", "alice@example.com", "wrong password!!"},
		{"unknown email", "nobody@example.com", testPassword},
		{"disabled user", "bob@example.com", testPassword},
		{"empty password", "alice@example.com", ""},
		{"too long password", "alice@example.com", strings.Repeat("a", password.MaxLen+1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(r, http.MethodPost, "/api/v1/auth/login", loginBody(tt.email, tt.pw))
			if rec.Code != http.StatusUnauthorized || rec.Body.String() != want {
				t.Errorf("got %d %s, want 401 %s", rec.Code, rec.Body, want)
			}
			if len(rec.Result().Cookies()) != 0 {
				t.Error("failed login set a cookie")
			}
		})
	}
}

func TestLoginBadBody(t *testing.T) {
	t.Parallel()
	r := newRouter(newFakeStore())
	rec := do(r, http.MethodPost, "/api/v1/auth/login", "{not json")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestLoginStoreError(t *testing.T) {
	t.Parallel()
	f := newFakeStore()
	f.err = errors.New("db down")
	r := newRouter(f)
	rec := do(r, http.MethodPost, "/api/v1/auth/login", loginBody("alice@example.com", testPassword))
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "db down") {
		t.Errorf("got %d %s, want 500 without the internal error", rec.Code, rec.Body)
	}
}

func TestRequireUser(t *testing.T) {
	t.Parallel()
	f := newFakeStore()
	r := newRouter(f)
	const unauthorized = `{"error":"unauthorized"}`

	t.Run("no cookie", func(t *testing.T) {
		rec := do(r, http.MethodGet, "/api/v1/whoami", "")
		if rec.Code != http.StatusUnauthorized || rec.Body.String() != unauthorized {
			t.Errorf("got %d %s, want 401 %s", rec.Code, rec.Body, unauthorized)
		}
	})
	t.Run("unknown token", func(t *testing.T) {
		rec := do(r, http.MethodGet, "/api/v1/whoami", "", withCookie(rawCookie("garbage")))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", rec.Code)
		}
	})
	t.Run("expired token", func(t *testing.T) {
		raw, hash := newToken()
		f.sessions[string(hash)] = db.CreateUserSessionParams{TokenHash: hash, UserID: 1, ExpiresAt: time.Now().Add(-time.Second)}
		rec := do(r, http.MethodGet, "/api/v1/whoami", "", withCookie(rawCookie(raw)))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", rec.Code)
		}
	})
	t.Run("valid token", func(t *testing.T) {
		ck := login(t, r)
		rec := do(r, http.MethodGet, "/api/v1/whoami", "", withCookie(ck))
		var got User
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("got %d %s (%v)", rec.Code, rec.Body, err)
		}
		if want := (User{ID: 1, Email: "alice@example.com", Name: "Alice"}); got != want {
			t.Errorf("CurrentUser = %+v, want %+v", got, want)
		}

		me := do(r, http.MethodGet, "/api/v1/auth/me", "", withCookie(ck))
		if me.Code != http.StatusOK || !strings.Contains(me.Body.String(), `"email":"alice@example.com"`) {
			t.Errorf("/auth/me = %d %s", me.Code, me.Body)
		}
	})
	t.Run("store error is 500, not 401", func(t *testing.T) {
		ck := login(t, r)
		f.err = errors.New("db down")
		defer func() { f.err = nil }()
		rec := do(r, http.MethodGet, "/api/v1/whoami", "", withCookie(ck))
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want 500", rec.Code)
		}
	})
}

func TestLogout(t *testing.T) {
	t.Parallel()
	f := newFakeStore()
	r := newRouter(f)
	ck := login(t, r)

	rec := do(r, http.MethodPost, "/api/v1/auth/logout", "", withCookie(ck))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	if n := f.sessionCount(); n != 0 {
		t.Errorf("%d sessions after logout, want 0", n)
	}
	if sc := rec.Header().Get("Set-Cookie"); !strings.Contains(sc, cookieName+"=;") || !strings.Contains(sc, "Max-Age=0") {
		t.Errorf("Set-Cookie = %q, want cleared cookie with Max-Age=0", sc)
	}
	if rec := do(r, http.MethodGet, "/api/v1/auth/me", "", withCookie(ck)); rec.Code != http.StatusUnauthorized {
		t.Errorf("/auth/me after logout = %d, want 401", rec.Code)
	}
	if rec := do(r, http.MethodPost, "/api/v1/auth/logout", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("logout without cookie = %d, want 401", rec.Code)
	}
}

func TestCrossOrigin(t *testing.T) {
	t.Parallel()
	r := newRouter(newFakeStore())
	ck := login(t, r)
	const want = `{"error":"cross-origin request rejected"}`

	rec := do(r, http.MethodPost, "/api/v1/auth/login", loginBody("alice@example.com", testPassword),
		withHeader("Sec-Fetch-Site", "cross-site"))
	if rec.Code != http.StatusForbidden || rec.Body.String() != want {
		t.Errorf("cross-site login = %d %s, want 403 %s", rec.Code, rec.Body, want)
	}

	rec = do(r, http.MethodPost, "/api/v1/thing", "", withCookie(ck), withHeader("Sec-Fetch-Site", "cross-site"))
	if rec.Code != http.StatusForbidden {
		t.Errorf("cross-site POST = %d, want 403", rec.Code)
	}

	rec = do(r, http.MethodPost, "/api/v1/thing", "", withCookie(ck), withHeader("Sec-Fetch-Site", "same-origin"))
	if rec.Code != http.StatusNoContent {
		t.Errorf("same-origin POST = %d, want 204", rec.Code)
	}

	rec = do(r, http.MethodGet, "/api/v1/whoami", "", withCookie(ck), withHeader("Sec-Fetch-Site", "cross-site"))
	if rec.Code != http.StatusOK {
		t.Errorf("cross-site GET = %d, want 200 (safe methods are allowed)", rec.Code)
	}
}

func TestNewToken(t *testing.T) {
	t.Parallel()
	raw1, hash1 := newToken()
	raw2, _ := newToken()
	if raw1 == raw2 {
		t.Error("two tokens are equal")
	}
	if len(hash1) != 32 || !bytes.Equal(hash1, hashToken(raw1)) {
		t.Errorf("hash = %x, want sha256(raw) = %x", hash1, hashToken(raw1))
	}
	if len(raw1) != 43 { // 32 bytes, unpadded base64url
		t.Errorf("len(raw) = %d, want 43", len(raw1))
	}
}
