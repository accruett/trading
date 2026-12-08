//go:build integration

package oauth

import (
	"context"
	"os"
	"testing"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
)

// TestDeleteOAuth: revoking one user leaves another's codes and tokens, and
// the cleanup deletes only expired ones.
func TestDeleteOAuth(t *testing.T) {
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
	q := db.New(pool)

	// connect creates a user with one pending code and one token row.
	connect := func(email string) int64 {
		t.Helper()
		cleanup := func() {
			_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE email = $1`, email)
		}
		cleanup()
		t.Cleanup(cleanup)
		userID, err := q.CreateUser(ctx, db.CreateUserParams{Email: email, PasswordHash: "unused"})
		if err != nil {
			t.Fatal(err)
		}
		_, codeHash := newSecret()
		if err := q.CreateOAuthCode(ctx, db.CreateOAuthCodeParams{
			CodeHash: codeHash, ClientID: "claude", UserID: userID, RedirectUri: "unused", CodeChallenge: "unused",
		}); err != nil {
			t.Fatal(err)
		}
		_, accessHash := newSecret()
		_, refreshHash := newSecret()
		if err := q.UpsertOAuthTokens(ctx, db.UpsertOAuthTokensParams{
			UserID: userID, ClientID: "claude", AccessHash: accessHash, RefreshHash: refreshHash,
		}); err != nil {
			t.Fatal(err)
		}
		return userID
	}
	wantRows := func(userID int64, want int) {
		t.Helper()
		var codes, tokens int
		if err := pool.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM oauth_codes WHERE user_id = $1),
			(SELECT count(*) FROM oauth_tokens WHERE user_id = $1)`, userID).Scan(&codes, &tokens); err != nil {
			t.Fatal(err)
		}
		if codes != want || tokens != want {
			t.Errorf("user %d: %d codes and %d tokens, want %d of each", userID, codes, tokens, want)
		}
	}

	revoked := connect("oauth-revoked-integration-test@example.com")
	other := connect("oauth-other-integration-test@example.com")
	if err := q.DeleteOAuthForUser(ctx, revoked); err != nil {
		t.Fatal(err)
	}
	wantRows(revoked, 0)
	wantRows(other, 1)

	// The cleanup job: an expired access token alone keeps the row, because
	// its refresh token still works.
	if _, err := pool.Exec(ctx, `UPDATE oauth_tokens SET access_expires_at = now() - interval '1 second' WHERE user_id = $1`, other); err != nil {
		t.Fatal(err)
	}
	if err := q.DeleteExpiredOAuth(ctx); err != nil {
		t.Fatal(err)
	}
	wantRows(other, 1)

	if _, err := pool.Exec(ctx, `UPDATE oauth_codes SET created_at = now() - interval '1 hour', expires_at = now() - interval '1 second' WHERE user_id = $1`, other); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE oauth_tokens SET refresh_expires_at = now() - interval '1 second' WHERE user_id = $1`, other); err != nil {
		t.Fatal(err)
	}
	if err := q.DeleteExpiredOAuth(ctx); err != nil {
		t.Fatal(err)
	}
	wantRows(other, 0)
}
