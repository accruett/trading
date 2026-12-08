//go:build integration

package oauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/user/auth"
)

const testEmail = "oauth-integration-test@example.com"

// TestApprove runs consent and the code swap against Postgres: no session is
// a 401; approve stores the code's hash for the session's user and hands the
// code and state back; /oauth/token swaps it once for tokens, and refuses a
// reused, unknown, expired or mismatched code (PKCE, client, redirect URL);
// a refresh rotates the pair, a replaced refresh token used again revokes
// the row, and an expired or other client's refresh token is refused; the
// user lists and disconnects their apps.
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
		"code_challenge":        {"nw4Cig7sk_DT0QSX9Qn-3UKs33fmbbp8bRuv1b5-wXw"},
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
	if challenge != "nw4Cig7sk_DT0QSX9Qn-3UKs33fmbbp8bRuv1b5-wXw" {
		t.Errorf("code_challenge = %q", challenge)
	}

	// --- POST /oauth/token: the code works once, and every check holds.
	swap := func(code string, override ...string) (int, map[string]any) {
		form := url.Values{
			"grant_type":    {"authorization_code"},
			"client_id":     {"claude"},
			"redirect_uri":  {claudeRedirect},
			"code_verifier": {"test-verifier-0123456789-abcdefghijklmnopqrstuvwxyz"},
			"code":          {code},
		}
		for i := 0; i+1 < len(override); i += 2 {
			form.Set(override[i], override[i+1])
		}
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/oauth/token", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("token: Cache-Control = %q, want no-store", cc)
		}
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	// newCode approves again and returns a fresh code.
	newCode := func() string {
		rec := do(http.MethodPost, session)
		var b struct{ Redirect string }
		_ = json.Unmarshal(rec.Body.Bytes(), &b)
		u, _ := url.Parse(b.Redirect)
		return u.Query().Get("code")
	}

	status, tokens := swap(code)
	if status != http.StatusOK || tokens["token_type"] != "Bearer" || tokens["expires_in"] != float64(3600) {
		t.Fatalf("swap: %d %v", status, tokens)
	}
	access, _ := tokens["access_token"].(string)
	refresh, _ := tokens["refresh_token"].(string)
	var accessLife, refreshLife time.Duration
	err = pool.QueryRow(ctx, `SELECT access_expires_at - refreshed_at, refresh_expires_at - refreshed_at
		FROM oauth_tokens WHERE user_id = $1 AND client_id = 'claude' AND access_hash = $2 AND refresh_hash = $3`,
		userID, hashSecret(access), hashSecret(refresh)).Scan(&accessLife, &refreshLife)
	if err != nil {
		t.Fatalf("stored tokens (looked up by hash): %v", err)
	}
	// The SQL sets the lifetimes; accessTTL (sent as expires_in) must agree.
	if accessLife != accessTTL || refreshLife != 7*24*time.Hour {
		t.Errorf("lifetimes %s, %s; want %s (accessTTL), 1 week", accessLife, refreshLife, accessTTL)
	}

	for name, tc := range map[string]struct {
		code     string
		override []string
	}{
		"same code again": {code, nil},
		"unknown code":    {"nosuchcode", nil},
		"wrong verifier":  {newCode(), []string{"code_verifier", "test-verifier-0123456789-abcdefghijklmnopqrstuvwxyZ"}},
		"other redirect":  {newCode(), []string{"redirect_uri", "https://claude.com/api/mcp/auth_callback"}},
		"other client":    {newCode(), []string{"client_id", "mcp-inspector"}},
	} {
		if status, body := swap(tc.code, tc.override...); status != http.StatusBadRequest || body["error"] != "invalid_grant" {
			t.Errorf("%s: %d %v, want 400 invalid_grant", name, status, body)
		}
	}
	if status, body := swap("x", "grant_type", "password"); status != http.StatusBadRequest || body["error"] != "unsupported_grant_type" {
		t.Errorf("password grant: %d %v", status, body)
	}

	// A failed check still uses the code up.
	var left int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM oauth_codes WHERE user_id = $1`, userID).Scan(&left); err != nil || left != 0 {
		t.Errorf("codes left: %d, %v; want 0", left, err)
	}
	// An expired code is refused (and taken).
	expired := newCode()
	if _, err := pool.Exec(ctx, `UPDATE oauth_codes SET created_at = now() - interval '2 minutes',
		expires_at = now() - interval '1 minute' WHERE code_hash = $1`, hashSecret(expired)); err != nil {
		t.Fatal(err)
	}
	if status, body := swap(expired); status != http.StatusBadRequest || body["error"] != "invalid_grant" {
		t.Errorf("expired code: %d %v", status, body)
	}

	// Approving and swapping again replaces the row: still one per user + client.
	if status, _ := swap(newCode()); status != http.StatusOK {
		t.Fatalf("second swap: %d", status)
	}
	var rows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM oauth_tokens WHERE user_id = $1`, userID).Scan(&rows); err != nil || rows != 1 {
		t.Errorf("token rows: %d, %v; want 1", rows, err)
	}

	// --- grant_type=refresh_token: rotation, reuse revokes, expiry.
	refreshWith := func(token, clientID string) (int, map[string]any) {
		form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {token}, "client_id": {clientID}}
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/oauth/token", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	rowExists := func() bool {
		var n int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM oauth_tokens WHERE user_id = $1`, userID).Scan(&n)
		return n == 1
	}
	_, first := swap(newCode())
	r1, _ := first["refresh_token"].(string)

	status, second := refreshWith(r1, "claude")
	if status != http.StatusOK || second["access_token"] == first["access_token"] || second["refresh_token"] == r1 {
		t.Fatalf("refresh: %d %v; want a new pair", status, second)
	}
	r2, _ := second["refresh_token"].(string)
	var accessAfter, refreshAfter time.Duration
	if err := pool.QueryRow(ctx, `SELECT access_expires_at - refreshed_at, refresh_expires_at - refreshed_at
		FROM oauth_tokens WHERE user_id = $1`, userID).Scan(&accessAfter, &refreshAfter); err != nil {
		t.Fatal(err)
	}
	if accessAfter != accessTTL || refreshAfter != 7*24*time.Hour {
		t.Errorf("lifetimes after refresh %s, %s; want %s (accessTTL), 1 week", accessAfter, refreshAfter, accessTTL)
	}
	var isPrev bool
	if err := pool.QueryRow(ctx, `SELECT prev_refresh_hash = $2 AND access_hash = $3 FROM oauth_tokens WHERE user_id = $1`,
		userID, hashSecret(r1), hashSecret(second["access_token"].(string))).Scan(&isPrev); err != nil || !isPrev {
		t.Errorf("after refresh: prev_refresh_hash is r1 and access is the new one = %t, %v", isPrev, err)
	}

	// Another client cannot use the token, and that does not revoke anything.
	if status, body := refreshWith(r2, "mcp-inspector"); status != http.StatusBadRequest || body["error"] != "invalid_grant" {
		t.Errorf("other client: %d %v", status, body)
	}
	if !rowExists() {
		t.Fatal("other client's attempt revoked the tokens")
	}
	if status, body := refreshWith("", "claude"); status != http.StatusBadRequest || body["error"] != "invalid_request" {
		t.Errorf("no refresh token: %d %v", status, body)
	}

	// r2 → r3 works. r2 again at once is the same client racing itself:
	// refused, but nothing is revoked.
	status, third := refreshWith(r2, "claude")
	if status != http.StatusOK {
		t.Fatalf("second refresh: %d %v", status, third)
	}
	if status, body := refreshWith(r2, "claude"); status != http.StatusBadRequest || body["error"] != "invalid_grant" {
		t.Errorf("r2 again at once: %d %v", status, body)
	}
	if !rowExists() {
		t.Fatal("a refresh racing its own rotation revoked the tokens")
	}
	// r2 back after the grace window: someone else had it, everything goes.
	if _, err := pool.Exec(ctx, `UPDATE oauth_tokens SET refreshed_at = now() - interval '11 seconds' WHERE user_id = $1`, userID); err != nil {
		t.Fatal(err)
	}
	if status, body := refreshWith(r2, "claude"); status != http.StatusBadRequest || body["error"] != "invalid_grant" {
		t.Errorf("reused r2: %d %v", status, body)
	}
	if rowExists() {
		t.Error("reused refresh token did not revoke the tokens")
	}
	if status, _ := refreshWith(third["refresh_token"].(string), "claude"); status != http.StatusBadRequest {
		t.Errorf("r3 after revoke: %d, want 400", status)
	}

	// --- /api/v1/oauth/connections: list and disconnect.
	connections := func(method, path, cookie string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1/oauth/connections"+path, nil)
		if cookie != "" {
			req.Header.Set("Cookie", "session="+cookie)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	if rec := connections(http.MethodDelete, "/claude", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("disconnect without session: status %d, want 401", rec.Code)
	}
	if rec := connections(http.MethodGet, "", session); rec.Code != http.StatusOK || rec.Body.String() != "[]" {
		t.Errorf("connections after revoke: %d %s, want []", rec.Code, rec.Body)
	}
	_, connected := swap(newCode())
	if rec := connections(http.MethodGet, "", session); !strings.Contains(rec.Body.String(), `"client_id":"claude","name":"Claude"`) {
		t.Errorf("connections: %d %s, want Claude", rec.Code, rec.Body)
	}
	if rec := connections(http.MethodDelete, "/mcp-inspector", session); rec.Code != http.StatusNoContent || !rowExists() {
		t.Errorf("disconnecting another app: status %d, Claude still connected %t", rec.Code, rowExists())
	}
	pending := newCode()
	if rec := connections(http.MethodDelete, "/claude", session); rec.Code != http.StatusNoContent || rowExists() {
		t.Errorf("disconnect: status %d, still connected %t", rec.Code, rowExists())
	}
	if status, _ := refreshWith(connected["refresh_token"].(string), "claude"); status != http.StatusBadRequest {
		t.Errorf("refresh after disconnect: %d, want 400", status)
	}
	if status, _ := swap(pending); status != http.StatusBadRequest {
		t.Errorf("pending code after disconnect: %d, want 400", status)
	}

	// An expired refresh token is refused.
	_, fresh := swap(newCode())
	if _, err := pool.Exec(ctx, `UPDATE oauth_tokens SET refresh_expires_at = now() - interval '1 second' WHERE user_id = $1`, userID); err != nil {
		t.Fatal(err)
	}
	if status, body := refreshWith(fresh["refresh_token"].(string), "claude"); status != http.StatusBadRequest || body["error"] != "invalid_grant" {
		t.Errorf("expired refresh token: %d %v", status, body)
	}
}
