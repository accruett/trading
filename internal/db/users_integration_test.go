//go:build integration

package db_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
)

func TestUsers(t *testing.T) {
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

	const email = "u3-test@example.com"
	deleteUser := func() {
		// ON DELETE CASCADE removes the user's sessions too
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE email = $1`, email)
	}
	deleteUser() // leftovers from a crashed run
	t.Cleanup(deleteUser)

	queries := db.New(pool)

	// create, then get
	id, err := queries.CreateUser(ctx, db.CreateUserParams{Email: email, Name: "U3", PasswordHash: "x"})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	u, err := queries.GetUserByEmail(ctx, email)
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}
	if u.ID != id || u.Email != email || u.Name != "U3" || u.PasswordHash != "x" || u.DisabledAt != nil {
		t.Errorf("GetUserByEmail = %+v, want id=%d email=%s name=U3 hash=x not disabled", u, id, email)
	}

	// duplicate email → unique_violation
	_, err = queries.CreateUser(ctx, db.CreateUserParams{Email: email, PasswordHash: "x"})
	assertPgCode(t, "duplicate email", err, "23505")

	// uppercase email → check_violation (enforced by the DB, not just Go)
	_, err = queries.CreateUser(ctx, db.CreateUserParams{Email: "U3-Test@Example.com", PasswordHash: "x"})
	assertPgCode(t, "uppercase email", err, "23514")

	// disable sets disabled_at, enable clears it
	if err := queries.SetUserDisabled(ctx, db.SetUserDisabledParams{Disabled: true, ID: id}); err != nil {
		t.Fatalf("SetUserDisabled(true): %v", err)
	}
	if u, _ := queries.GetUserByEmail(ctx, email); u.DisabledAt == nil {
		t.Error("DisabledAt = nil after disable")
	}
	if err := queries.SetUserDisabled(ctx, db.SetUserDisabledParams{Disabled: false, ID: id}); err != nil {
		t.Fatalf("SetUserDisabled(false): %v", err)
	}
	if u, _ := queries.GetUserByEmail(ctx, email); u.DisabledAt != nil {
		t.Errorf("DisabledAt = %v after enable, want nil", u.DisabledAt)
	}

	// password change
	if err := queries.SetUserPassword(ctx, db.SetUserPasswordParams{ID: id, PasswordHash: "y"}); err != nil {
		t.Fatalf("SetUserPassword: %v", err)
	}
	if u, _ := queries.GetUserByEmail(ctx, email); u.PasswordHash != "y" {
		t.Errorf("PasswordHash = %q after SetUserPassword, want y", u.PasswordHash)
	}

	newSession := func(token string) []byte {
		t.Helper()
		h := newToken(token)
		if err := queries.CreateUserSession(ctx, db.CreateUserSessionParams{
			TokenHash: h, UserID: id, ExpiresAt: time.Now().Add(time.Hour),
		}); err != nil {
			t.Fatalf("CreateUserSession(%s): %v", token, err)
		}
		return h
	}
	countSessions := func(where string, arg any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM user_sessions WHERE `+where, arg).Scan(&n); err != nil {
			t.Fatalf("count sessions: %v", err)
		}
		return n
	}

	// valid session resolves to its user
	valid := newSession("u3-valid")
	su, err := queries.GetSessionUser(ctx, valid)
	if err != nil {
		t.Fatalf("GetSessionUser(valid): %v", err)
	}
	if su.ID != id || su.Email != email || su.Name != "U3" {
		t.Errorf("GetSessionUser = %+v, want id=%d email=%s name=U3", su, id, email)
	}

	// disabled user's sessions don't resolve; re-enabling restores them
	if err := queries.SetUserDisabled(ctx, db.SetUserDisabledParams{Disabled: true, ID: id}); err != nil {
		t.Fatalf("SetUserDisabled(true): %v", err)
	}
	_, err = queries.GetSessionUser(ctx, valid)
	assertNoRows(t, "GetSessionUser(disabled user)", err)
	if err := queries.SetUserDisabled(ctx, db.SetUserDisabledParams{Disabled: false, ID: id}); err != nil {
		t.Fatalf("SetUserDisabled(false): %v", err)
	}
	if _, err := queries.GetSessionUser(ctx, valid); err != nil {
		t.Errorf("GetSessionUser after re-enable: %v", err)
	}

	// expired session doesn't resolve and is removed by the cleanup query.
	// CHECK (expires_at > created_at) forbids a past expiry via CreateUserSession,
	// so backdate created_at too.
	expired := newToken("u3-expired")
	if _, err := pool.Exec(ctx, `INSERT INTO user_sessions (token_hash, user_id, created_at, expires_at)
		VALUES ($1, $2, now() - interval '2 hours', now() - interval '1 hour')`, expired, id); err != nil {
		t.Fatalf("insert expired session: %v", err)
	}
	_, err = queries.GetSessionUser(ctx, expired)
	assertNoRows(t, "GetSessionUser(expired)", err)
	deleted, err := queries.DeleteExpiredUserSessions(ctx)
	if err != nil {
		t.Fatalf("DeleteExpiredUserSessions: %v", err)
	}
	if deleted < 1 { // global query: may also remove other expired sessions in the DB
		t.Errorf("DeleteExpiredUserSessions = %d, want >= 1", deleted)
	}
	if n := countSessions("token_hash = $1", expired); n != 0 {
		t.Error("expired session still present after DeleteExpiredUserSessions")
	}
	if n := countSessions("token_hash = $1", valid); n != 1 {
		t.Error("valid session removed by DeleteExpiredUserSessions")
	}

	// logout of a single session
	if err := queries.DeleteUserSession(ctx, valid); err != nil {
		t.Fatalf("DeleteUserSession: %v", err)
	}
	_, err = queries.GetSessionUser(ctx, valid)
	assertNoRows(t, "GetSessionUser(after logout)", err)

	// logout everywhere
	newSession("u3-a")
	newSession("u3-b")
	if err := queries.DeleteUserSessionsForUser(ctx, id); err != nil {
		t.Fatalf("DeleteUserSessionsForUser: %v", err)
	}
	if n := countSessions("user_id = $1", id); n != 0 {
		t.Errorf("%d sessions left after DeleteUserSessionsForUser, want 0", n)
	}

	// deleting the user cascades to its sessions
	tokenHash := newSession("u3-test-token")
	deleteUser()
	n := countSessions("token_hash = $1", tokenHash)
	if n != 0 {
		t.Errorf("%d sessions left after deleting user, want 0", n)
	}
}

func assertPgCode(t *testing.T, what string, err error, code string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("%s: err = %v, want *pgconn.PgError %s", what, err, code)
	}
	if pgErr.Code != code {
		t.Errorf("%s: SQLSTATE = %s, want %s", what, pgErr.Code, code)
	}
}

func assertNoRows(t *testing.T, what string, err error) {
	t.Helper()
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("%s: err = %v, want pgx.ErrNoRows", what, err)
	}
}

func newToken(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}
