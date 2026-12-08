//go:build integration

package oauth

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
)

const mcpUserEmail = "oauth-mcp-integration-test@example.com"

// TestRequireToken: a valid access token reaches the handler with its user;
// none, an unknown one, an expired one or a disabled user's is a 401 that
// points to the metadata.
func TestRequireToken(t *testing.T) {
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
	cleanup := func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE email = $1`, mcpUserEmail)
	}
	cleanup()
	t.Cleanup(cleanup)

	q := db.New(pool)
	userID, err := q.CreateUser(ctx, db.CreateUserParams{Email: mcpUserEmail, PasswordHash: "unused"})
	if err != nil {
		t.Fatal(err)
	}
	access, accessHash := newSecret()
	refresh, refreshHash := newSecret()
	if err := q.UpsertOAuthTokens(ctx, db.UpsertOAuthTokensParams{
		UserID: userID, ClientID: "claude", AccessHash: accessHash, RefreshHash: refreshHash,
	}); err != nil {
		t.Fatal(err)
	}

	// The wrapped handler answers with the user it sees.
	h := RequireToken(q, testPublicURL, slog.New(slog.DiscardHandler))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := UserID(mcpauth.TokenInfoFromContext(r.Context()))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_, _ = io.WriteString(w, "user "+strconv.FormatInt(id, 10))
	}))
	call := func(header string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/mcp", nil)
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	refused := func(name, header string) {
		t.Helper()
		rec := call(header)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: status %d, want 401", name, rec.Code)
		}
		want := `resource_metadata="` + testPublicURL + `/.well-known/oauth-protected-resource/api/v1/mcp"`
		if !strings.Contains(rec.Header().Get("WWW-Authenticate"), want) {
			t.Errorf("%s: WWW-Authenticate = %q, want it to contain %s", name, rec.Header().Get("WWW-Authenticate"), want)
		}
	}

	if rec := call("Bearer " + access); rec.Code != http.StatusOK || rec.Body.String() != "user "+strconv.FormatInt(userID, 10) {
		t.Fatalf("valid token: %d %q", rec.Code, rec.Body)
	}
	refused("no token", "")
	refused("unknown token", "Bearer nosuchtoken")
	refused("refresh token used as access", "Bearer "+refresh)

	if _, err := pool.Exec(ctx, `UPDATE oauth_tokens SET access_expires_at = now() - interval '1 second' WHERE user_id = $1`, userID); err != nil {
		t.Fatal(err)
	}
	refused("expired token", "Bearer "+access)

	if _, err := pool.Exec(ctx, `UPDATE oauth_tokens SET access_expires_at = now() + interval '1 hour' WHERE user_id = $1`, userID); err != nil {
		t.Fatal(err)
	}
	if err := q.SetUserDisabled(ctx, db.SetUserDisabledParams{Disabled: true, ID: userID}); err != nil {
		t.Fatal(err)
	}
	refused("disabled user", "Bearer "+access)
}
