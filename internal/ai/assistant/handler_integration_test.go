//go:build integration

package assistant

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/user/auth"
)

const testEmail = "assistant-integration-test@example.com"

// loggedIn resolves any session cookie to one user, so requests go through
// the real auth.RequireUser and auth.CurrentUser.
type loggedIn struct{ id int64 }

func (u loggedIn) GetSessionUser(context.Context, []byte) (db.GetSessionUserRow, error) {
	return db.GetSessionUserRow{ID: u.id, Email: testEmail}, nil
}

// TestAskEndpoint asks through POST /ai/ask: the answer comes back and the
// conversation is saved for the logged-in user; a failed run is a 500 with a
// generic message, never the provider's error.
func TestAskEndpoint(t *testing.T) {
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
	cleanup := func() { // conversations go with the user (ON DELETE CASCADE)
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE email = $1`, testEmail)
	}
	cleanup()
	t.Cleanup(cleanup)

	q := db.New(pool)
	userID, err := q.CreateUser(ctx, db.CreateUserParams{Email: testEmail, PasswordHash: "unused"})
	if err != nil {
		t.Fatal(err)
	}

	post := func(p Provider) (int, string) {
		t.Helper()
		gin.SetMode(gin.TestMode)
		r := gin.New()
		RegisterRoutes(r.Group("/api/v1", auth.RequireUser(loggedIn{userID})),
			New(p, q, slog.New(slog.DiscardHandler)))
		w := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/ai/ask",
			strings.NewReader(`{"question":"is my feed up?"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Cookie", "session=any")
		r.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}

	t.Run("answer", func(t *testing.T) {
		code, body := post(fakeProvider{})
		if code != http.StatusOK || body != `{"answer":"answer"}` {
			t.Fatalf("POST = %d %s", code, body)
		}
		var saved int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM ai_conversations WHERE user_id = $1`,
			userID).Scan(&saved); err != nil {
			t.Fatal(err)
		}
		if saved != 1 {
			t.Errorf("conversations for user = %d, want 1", saved)
		}
	})

	t.Run("failure", func(t *testing.T) {
		code, body := post(fakeProvider{err: errors.New("api key rejected")})
		if code != http.StatusInternalServerError || body != `{"error":"the assistant could not answer"}` {
			t.Errorf("POST = %d %s", code, body)
		}
	})
}
