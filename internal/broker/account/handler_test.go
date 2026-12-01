package account

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/user/auth"
)

const (
	testUserID = int64(7)
	testSecret = "s3cret-value-that-must-not-leak"
)

// fakeSessions resolves any cookie to testUserID, so requests go through the
// real auth.RequireUser and auth.CurrentUser.
type fakeSessions struct{}

func (fakeSessions) GetSessionUser(context.Context, []byte) (db.GetSessionUserRow, error) {
	return db.GetSessionUserRow{ID: testUserID, Email: "user@example.com"}, nil
}
func (fakeSessions) CreateUserSession(context.Context, db.CreateUserSessionParams) error { return nil }
func (fakeSessions) DeleteUserSession(context.Context, []byte) error                     { return nil }

// fakeStore keeps accounts in memory, keyed by user then broker.
type fakeStore struct {
	mu         sync.Mutex
	accounts   map[int64]map[string]Credentials
	err        error  // returned by every call when set
	marketData string // broker of the last SetMarketData
}

func newFakeStore() *fakeStore {
	return &fakeStore{accounts: map[int64]map[string]Credentials{}}
}

func (f *fakeStore) Save(_ context.Context, userID int64, a Credentials) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	if f.accounts[userID] == nil {
		f.accounts[userID] = map[string]Credentials{}
	}
	f.accounts[userID][a.Broker] = a
	return nil
}

func (f *fakeStore) List(_ context.Context, userID int64) ([]Summary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	var out []Summary
	for _, a := range f.accounts[userID] {
		out = append(out, Summary{Broker: a.Broker, APIKey: a.APIKey, UpdatedAt: time.Unix(0, 0)})
	}
	return out, nil
}

func (f *fakeStore) Delete(_ context.Context, userID int64, broker string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	if _, ok := f.accounts[userID][broker]; !ok {
		return ErrNotFound
	}
	delete(f.accounts[userID], broker)
	return nil
}

func (f *fakeStore) SetMarketData(_ context.Context, userID int64, broker string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	if _, ok := f.accounts[userID][broker]; !ok {
		return ErrNotFound
	}
	f.marketData = broker
	return nil
}

func newRouter(store accountStore) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	authed := r.Group("/api/v1", auth.RequireUser(fakeSessions{}))
	RegisterRoutes(authed, store, []string{"zerodha"})
	return r
}

func do(t *testing.T, r http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "session", Value: "any-token", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func saveBody(key, secret string) string {
	b, _ := json.Marshal(map[string]string{"api_key": key, "api_secret": secret})
	return string(b)
}

func TestSaveValidation(t *testing.T) {
	long := strings.Repeat("x", maxFieldLen+1)
	tests := []struct {
		name string
		path string
		body string
		want int
	}{
		{"unsupported broker", "/api/v1/broker-accounts/upstox", saveBody("k", "s"), http.StatusNotFound},
		{"bad json", "/api/v1/broker-accounts/zerodha", "{", http.StatusBadRequest},
		{"missing key", "/api/v1/broker-accounts/zerodha", `{"api_secret":"s"}`, http.StatusBadRequest},
		{"missing secret", "/api/v1/broker-accounts/zerodha", `{"api_key":"k"}`, http.StatusBadRequest},
		{"blank key", "/api/v1/broker-accounts/zerodha", saveBody("   ", "s"), http.StatusBadRequest},
		{"blank secret", "/api/v1/broker-accounts/zerodha", saveBody("k", " \t "), http.StatusBadRequest},
		{"key too long", "/api/v1/broker-accounts/zerodha", saveBody(long, "s"), http.StatusBadRequest},
		{"secret too long", "/api/v1/broker-accounts/zerodha", saveBody("k", long), http.StatusBadRequest},
		{"max length ok", "/api/v1/broker-accounts/zerodha", saveBody(long[1:], long[1:]), http.StatusNoContent},
		{"valid", "/api/v1/broker-accounts/zerodha", saveBody("k", "s"), http.StatusNoContent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStore()
			w := do(t, newRouter(store), http.MethodPut, tt.path, tt.body)
			if w.Code != tt.want {
				t.Fatalf("status = %d, want %d (body %s)", w.Code, tt.want, w.Body)
			}
			if tt.want != http.StatusNoContent && len(store.accounts) != 0 {
				t.Errorf("store written on a rejected request: %v", store.accounts)
			}
		})
	}
}

func TestSaveTrimsAndUsesSessionUser(t *testing.T) {
	store := newFakeStore()
	w := do(t, newRouter(store), http.MethodPut, "/api/v1/broker-accounts/zerodha", saveBody("  key1 ", "\t"+testSecret+"\n"))
	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", w.Code)
	}
	got := store.accounts[testUserID]["zerodha"]
	want := Credentials{Broker: "zerodha", APIKey: "key1", APISecret: testSecret}
	if got != want {
		t.Errorf("saved %#v, want broker=zerodha key=key1 and trimmed secret", got)
	}
}

func TestListNeverReturnsSecret(t *testing.T) {
	store := newFakeStore()
	r := newRouter(store)
	if w := do(t, r, http.MethodPut, "/api/v1/broker-accounts/zerodha", saveBody("key1", testSecret)); w.Code != http.StatusNoContent {
		t.Fatalf("save status = %d", w.Code)
	}
	w := do(t, r, http.MethodGet, "/api/v1/broker-accounts", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if bytes.Contains(w.Body.Bytes(), []byte(testSecret)) {
		t.Fatalf("response contains the secret: %s", w.Body)
	}
	var resp listResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Supported) != 1 || resp.Supported[0] != "zerodha" {
		t.Errorf("supported = %v, want [zerodha]", resp.Supported)
	}
	if len(resp.Accounts) != 1 || resp.Accounts[0].APIKey != "key1" {
		t.Errorf("accounts = %+v, want one zerodha account with key1", resp.Accounts)
	}
}

func TestListEmptyIsArray(t *testing.T) {
	w := do(t, newRouter(newFakeStore()), http.MethodGet, "/api/v1/broker-accounts", "")
	if !strings.Contains(w.Body.String(), `"accounts":[]`) {
		t.Errorf("body = %s, want accounts: []", w.Body)
	}
}

func TestDelete(t *testing.T) {
	store := newFakeStore()
	r := newRouter(store)
	if w := do(t, r, http.MethodDelete, "/api/v1/broker-accounts/zerodha", ""); w.Code != http.StatusNotFound {
		t.Errorf("delete missing: status = %d, want 404", w.Code)
	}
	if w := do(t, r, http.MethodDelete, "/api/v1/broker-accounts/upstox", ""); w.Code != http.StatusNotFound {
		t.Errorf("delete unsupported, no row: status = %d, want 404", w.Code)
	}

	// a row for a broker no longer in Supported can still be deleted
	store.accounts[testUserID] = map[string]Credentials{"retired": {Broker: "retired", APIKey: "k", APISecret: "s"}}
	if w := do(t, r, http.MethodDelete, "/api/v1/broker-accounts/retired", ""); w.Code != http.StatusNoContent {
		t.Errorf("delete retired broker: status = %d, want 204", w.Code)
	}
	if _, ok := store.accounts[testUserID]["retired"]; ok {
		t.Error("retired account still in store after delete")
	}
	do(t, r, http.MethodPut, "/api/v1/broker-accounts/zerodha", saveBody("k", "s"))
	if w := do(t, r, http.MethodDelete, "/api/v1/broker-accounts/zerodha", ""); w.Code != http.StatusNoContent {
		t.Errorf("delete existing: status = %d, want 204", w.Code)
	}
	if _, ok := store.accounts[testUserID]["zerodha"]; ok {
		t.Error("account still in store after delete")
	}
}

func TestUseForMarketData(t *testing.T) {
	store := newFakeStore()
	r := newRouter(store)
	if w := do(t, r, http.MethodPut, "/api/v1/broker-accounts/upstox/market-data", ""); w.Code != http.StatusNotFound {
		t.Errorf("unsupported broker: status = %d, want 404", w.Code)
	}
	if w := do(t, r, http.MethodPut, "/api/v1/broker-accounts/zerodha/market-data", ""); w.Code != http.StatusNotFound {
		t.Errorf("no account: status = %d, want 404", w.Code)
	}
	do(t, r, http.MethodPut, "/api/v1/broker-accounts/zerodha", saveBody("k", "s"))
	if w := do(t, r, http.MethodPut, "/api/v1/broker-accounts/zerodha/market-data", ""); w.Code != http.StatusNoContent {
		t.Errorf("existing account: status = %d, want 204 (body %s)", w.Code, w.Body)
	}
	if store.marketData != "zerodha" {
		t.Errorf("market data account = %q, want zerodha", store.marketData)
	}
}

func TestStoreErrorsAre500WithoutDetails(t *testing.T) {
	store := newFakeStore()
	store.err = errors.New("pg: connection refused at 10.0.0.1")
	r := newRouter(store)
	for _, req := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/broker-accounts", ""},
		{http.MethodPut, "/api/v1/broker-accounts/zerodha", saveBody("k", "s")},
		{http.MethodDelete, "/api/v1/broker-accounts/zerodha", ""},
		{http.MethodPut, "/api/v1/broker-accounts/zerodha/market-data", ""},
	} {
		w := do(t, r, req.method, req.path, req.body)
		if w.Code != http.StatusInternalServerError {
			t.Errorf("%s %s: status = %d, want 500", req.method, req.path, w.Code)
		}
		if strings.Contains(w.Body.String(), "connection refused") {
			t.Errorf("%s %s: body leaks the error: %s", req.method, req.path, w.Body)
		}
	}
}

func TestAccountRedaction(t *testing.T) {
	a := Credentials{Broker: "zerodha", APIKey: "key1", APISecret: testSecret}
	var logBuf bytes.Buffer
	slog.New(slog.NewTextHandler(&logBuf, nil)).Info("acct", "a", a)
	for name, s := range map[string]string{
		"Sprint": fmt.Sprint(a),
		"%+v":    fmt.Sprintf("%+v", a),
		"%#v":    fmt.Sprintf("%#v", a),
		"%v ptr": fmt.Sprintf("%v", &a),
		"slog":   logBuf.String(),
	} {
		if strings.Contains(s, testSecret) {
			t.Errorf("%s leaks the secret: %s", name, s)
		}
	}
}
