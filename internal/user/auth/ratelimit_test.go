package auth

import (
	"net/http"
	"testing"
	"time"
)

func TestLoginLimiterAllow(t *testing.T) {
	t.Parallel()
	l := newLoginLimiter()
	now := time.Now()

	for i := range loginBurst {
		if !l.allow("192.0.2.1", now) {
			t.Fatalf("attempt %d refused, want the first %d allowed", i+1, loginBurst)
		}
	}
	if l.allow("192.0.2.1", now) {
		t.Fatal("attempt over the burst allowed")
	}
	if !l.allow("192.0.2.2", now) {
		t.Error("another IP refused: limits must be per IP")
	}
	if !l.allow("192.0.2.1", now.Add(loginEvery)) {
		t.Error("refused after loginEvery, want one attempt refilled")
	}
	if l.allow("192.0.2.1", now.Add(loginEvery)) {
		t.Error("second attempt after loginEvery allowed, want only one refilled")
	}
}

func TestLoginLimiterPrune(t *testing.T) {
	t.Parallel()
	l := newLoginLimiter()
	start := l.lastPruned

	l.allow("192.0.2.1", start) // one attempt: refilled long before the prune
	later := start.Add(pruneEvery - loginEvery)
	for range loginBurst { // used up just before the prune: still limited
		l.allow("192.0.2.2", later)
	}

	l.allow("192.0.2.3", start.Add(pruneEvery)) // triggers the prune

	if _, ok := l.byIP["192.0.2.1"]; ok {
		t.Error("refilled IP kept, want it pruned")
	}
	if _, ok := l.byIP["192.0.2.2"]; !ok {
		t.Error("limited IP pruned, want it kept")
	}
	if _, ok := l.byIP["192.0.2.3"]; !ok {
		t.Error("the IP of the pruning request is missing")
	}
}

func TestLoginRateLimited(t *testing.T) {
	t.Parallel()
	r := newRouter(newFakeStore())

	// Bad bodies use up attempts too (the limit comes first) and skip bcrypt,
	// so no attempt refills while they run.
	for i := range loginBurst {
		rec := do(r, http.MethodPost, "/api/v1/auth/login", "{not json")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("attempt %d: status %d, want 400", i+1, rec.Code)
		}
	}
	// over the limit: refused before the password is checked, even a right one
	rec := do(r, http.MethodPost, "/api/v1/auth/login", loginBody("alice@example.com", testPassword))
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status %d, want 429", rec.Code)
	}
	if got := rec.Header().Get("Retry-After"); got != "12" {
		t.Errorf("Retry-After = %q, want 12", got)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Error("rate-limited login set a cookie")
	}
}
