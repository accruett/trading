//go:build integration

package oauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/user/auth"
)

const testEmail = "oauth-integration-test@example.com"

// TestApprove runs consent behind the real login check against Postgres:
// no session is a 401, and approve stores the code's hash for the session's
// user and hands the code and state back on the client's redirect URL.
func TestApprove(t *testing.T) {
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		t.Skip("DB_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, config.DB{URL: dbURL, MaxConns: 2}, "integration-test")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(pool.Close)
	cleanup := func() { // codes and sessions go with the user (ON DELETE CASCADE)
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE email = $1`, testEmail)
	}
	cleanup()
	t.Cleanup(cleanup)

	q := db.New(pool)
	userID, err := q.CreateUser(ctx, db.CreateUserParams{Email: testEmail, PasswordHash: "unused"})
	if err != nil {
		t.Fatal(err)
	}
	session, sessionHash := newSecret() // same shape as auth's session tokens
	if err := q.CreateUserSession(ctx, db.CreateUserSessionParams{
		TokenHash: sessionHash, UserID: userID, ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}

	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterRoutes(router, router.Group("/api/v1", auth.RequireUser(q)), q, testPublicURL, true)
	query := url.Values{
		"response_type":         {"code"},
		"client_id":             {"claude"},
		"redirect_uri":          {claudeRedirect},
		"code_challenge_method": {"S256"},
		"code_challenge":        {"E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"},
		"state":                 {"st"},
	}.Encode()
	do := func(method, cookie string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1/oauth/consent?"+query, nil)
		if cookie != "" {
			req.Header.Set("Cookie", "session="+cookie)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	for _, method := range []string{http.MethodGet, http.MethodPost} {
		if rec := do(method, ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s without session: status %d, want 401", method, rec.Code)
		}
	}

	rec := do(http.MethodPost, session)
	if rec.Code != http.StatusOK {
		t.Fatalf("approve: status %d, body %s", rec.Code, rec.Body)
	}
	var body struct{ Redirect string }
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(body.Redirect)
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Scheme + "://" + u.Host + u.Path; got != claudeRedirect {
		t.Errorf("redirect goes to %s, want %s", got, claudeRedirect)
	}
	if u.Query().Get("state") != "st" {
		t.Errorf("state = %q, want st", u.Query().Get("state"))
	}
	code := u.Query().Get("code")

	var (
		clientID, redirectURI, challenge string
		owner                            int64
		lifetime                         time.Duration
	)
	err = pool.QueryRow(ctx, `SELECT client_id, user_id, redirect_uri, code_challenge, expires_at - created_at
		FROM oauth_codes WHERE code_hash = $1`, hashSecret(code)).
		Scan(&clientID, &owner, &redirectURI, &challenge, &lifetime)
	if err != nil {
		t.Fatalf("stored code (looked up by hash): %v", err)
	}
	if clientID != "claude" || owner != userID || redirectURI != claudeRedirect || lifetime != time.Minute {
		t.Errorf("stored %s, user %d, %s, %s; want claude, %d, %s, 1m", clientID, owner, redirectURI, lifetime, userID, claudeRedirect)
	}
	if challenge != "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" {
		t.Errorf("code_challenge = %q", challenge)
	}
}
