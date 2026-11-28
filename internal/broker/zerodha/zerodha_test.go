package zerodha

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/accruett/trading/internal/broker/account"
)

var testCreds = account.Credentials{Broker: BrokerName, APIKey: "testkey", APISecret: "testsecret"}

// fakeKite answers every request with code and a JSON body, like Kite.
func fakeKite(t *testing.T, code int, body string) *Authenticator {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return &Authenticator{creds: testCreds, baseURI: srv.URL}
}

func TestLoginURL(t *testing.T) {
	raw := New(testCreds).LoginURL("abc123")
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	if got := u.Query().Get("api_key"); got != testCreds.APIKey {
		t.Errorf("api_key = %q, want %q", got, testCreds.APIKey)
	}
	// Kite appends redirect_params to the redirect URL, so state comes back
	rp, err := url.ParseQuery(u.Query().Get("redirect_params"))
	if err != nil {
		t.Fatalf("parse redirect_params: %v", err)
	}
	if got := rp.Get("state"); got != "abc123" {
		t.Errorf("state = %q, want abc123", got)
	}
}

func TestCallback(t *testing.T) {
	a := fakeKite(t, http.StatusOK, `{"status":"success","data":{"user_id":"AB1234","user_name":"Test User","access_token":"tok-123"}}`)
	query := url.Values{"status": {"success"}, "request_token": {"req-456"}}

	got, err := a.Callback(context.Background(), query)
	if err != nil {
		t.Fatalf("Callback: %v", err)
	}
	if got.AccountID != "AB1234" || got.AccountName != "Test User" || got.AccessToken != "tok-123" {
		t.Errorf("Callback = %+v, want AB1234 / Test User / tok-123", got)
	}
	if !got.ExpiresAt.After(time.Now()) {
		t.Errorf("ExpiresAt = %s, want in the future", got.ExpiresAt)
	}
}

func TestCallbackLoginNotCompleted(t *testing.T) {
	a := New(testCreds)
	for _, query := range []url.Values{
		{"status": {"cancelled"}, "request_token": {"req-456"}},
		{"status": {"success"}},
	} {
		if _, err := a.Callback(context.Background(), query); err == nil {
			t.Errorf("Callback(%v) succeeded, want error", query)
		}
	}
}

func TestRevoke(t *testing.T) {
	ok := fakeKite(t, http.StatusOK, `{"status":"success","data":true}`)
	if err := ok.Revoke(context.Background(), "tok"); err != nil {
		t.Errorf("Revoke: %v", err)
	}
	bad := fakeKite(t, http.StatusInternalServerError, `{"status":"error","error_type":"GeneralException","message":"boom"}`)
	if err := bad.Revoke(context.Background(), "tok"); err == nil {
		t.Error("Revoke succeeded on a Kite error, want error")
	}
}
