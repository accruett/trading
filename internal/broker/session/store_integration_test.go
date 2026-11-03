//go:build integration

package session_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/accruett/trading/internal/broker/account"
	"github.com/accruett/trading/internal/broker/session"
	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
)

func newKey(t *testing.T) *[32]byte {
	t.Helper()
	var k [32]byte
	if _, err := rand.Read(k[:]); err != nil {
		t.Fatal(err)
	}
	return &k
}

func TestStore(t *testing.T) {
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

	emails := []string{"bs-a@example.com", "bs-b@example.com"}
	deleteUsers := func() {
		// ON DELETE CASCADE removes their accounts and sessions too
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE email = ANY($1)`, emails)
	}
	deleteUsers() // leftovers from a crashed run
	t.Cleanup(deleteUsers)

	queries := db.New(pool)
	userA, err := queries.CreateUser(ctx, db.CreateUserParams{Email: emails[0], PasswordHash: "x"})
	if err != nil {
		t.Fatalf("CreateUser A: %v", err)
	}
	userB, err := queries.CreateUser(ctx, db.CreateUserParams{Email: emails[1], PasswordHash: "x"})
	if err != nil {
		t.Fatalf("CreateUser B: %v", err)
	}

	key := newKey(t)
	accounts := account.NewStore(queries, key)
	store := session.NewStore(queries, key)
	if err := accounts.Save(ctx, userA, account.Credentials{Broker: "zerodha", APIKey: "key-a", APISecret: "s"}); err != nil {
		t.Fatalf("save account: %v", err)
	}

	// before any login: listed as not connected, nothing to delete
	if _, err := store.Delete(ctx, userA, "zerodha"); !errors.Is(err, session.ErrNoSession) {
		t.Errorf("Delete before login: err = %v, want ErrNoSession", err)
	}
	if list, err := store.List(ctx, userA); err != nil || len(list) != 1 || list[0].Connected {
		t.Errorf("List before login = %+v, %v; want one zerodha, not connected", list, err)
	}

	const token = "integration-token-0123456789"
	expires := time.Now().Add(20 * time.Hour).Truncate(time.Microsecond).UTC()
	sess := session.Session{
		Broker: "zerodha", APIKey: "key-a", AccountID: "AB1234", AccountName: "Test",
		AccessToken: token, ExpiresAt: expires,
	}

	// save with no account, or with another key, is refused
	if err := store.Save(ctx, userB, sess); !errors.Is(err, account.ErrNotFound) {
		t.Errorf("Save without account: err = %v, want account.ErrNotFound", err)
	}
	wrongKey := sess
	wrongKey.APIKey = "key-other"
	if err := store.Save(ctx, userA, wrongKey); !errors.Is(err, account.ErrNotFound) {
		t.Errorf("Save with another key: err = %v, want account.ErrNotFound", err)
	}

	// save then list shows it
	if err := store.Save(ctx, userA, sess); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if list, err := store.List(ctx, userA); err != nil || len(list) != 1 || !list[0].Connected || list[0].Stale ||
		list[0].AccountID != "AB1234" || list[0].AccountName != "Test" || !list[0].ExpiresAt.Equal(expires) {
		t.Errorf("List after login = %+v, %v; want connected AB1234 until %s", list, err, expires)
	}

	// the stored bytes don't contain the token
	var enc []byte
	if err := pool.QueryRow(ctx, `SELECT access_token_enc FROM broker_sessions`+
		` JOIN broker_accounts a ON a.id = broker_account_id WHERE a.user_id = $1`, userA).Scan(&enc); err != nil {
		t.Fatalf("select access_token_enc: %v", err)
	}
	if bytes.Contains(enc, []byte(token)) {
		t.Error("access_token_enc contains the plaintext token")
	}

	// user B can't list or delete A's session
	if list, err := store.List(ctx, userB); err != nil || len(list) != 0 {
		t.Errorf("List as B = %v, %v; want empty", list, err)
	}
	if _, err := store.Delete(ctx, userB, "zerodha"); !errors.Is(err, session.ErrNoSession) {
		t.Errorf("Delete as B: err = %v, want ErrNoSession", err)
	}
	if list, err := store.List(ctx, userA); err != nil || len(list) != 1 || !list[0].Connected {
		t.Errorf("A's session gone after B's delete: %+v, %v", list, err)
	}

	// saving again overwrites; delete round-trips the token, then it's gone
	sess2 := sess
	sess2.AccessToken = token + "-v2"
	if err := store.Save(ctx, userA, sess2); err != nil {
		t.Fatalf("Save (2nd): %v", err)
	}
	deleted, err := store.Delete(ctx, userA, "zerodha")
	if err != nil || deleted.AccessToken != sess2.AccessToken || deleted.APIKey != "key-a" ||
		!deleted.ExpiresAt.Equal(expires) || deleted.Broker != "zerodha" {
		t.Errorf("Delete = %+v, %v; want the 2nd session's token", deleted, err)
	}
	if _, err := store.Delete(ctx, userA, "zerodha"); !errors.Is(err, session.ErrNoSession) {
		t.Errorf("2nd Delete: err = %v, want ErrNoSession", err)
	}

	// an expired session is still listed, with its past expiry
	if err := store.Save(ctx, userA, sess); err != nil {
		t.Fatalf("Save (3rd): %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE broker_sessions SET expires_at = now() - interval '1 minute'`+
		` FROM broker_accounts a WHERE a.id = broker_account_id AND a.user_id = $1`, userA); err != nil {
		t.Fatal(err)
	}
	if list, err := store.List(ctx, userA); err != nil || len(list) != 1 || !list[0].Connected || list[0].ExpiresAt.After(time.Now()) {
		t.Errorf("List expired = %+v, %v; want connected with a past expiry", list, err)
	}

	// changing the account's key makes the session stale; it is still
	// listed, and delete returns the token issued for the old key
	if err := store.Save(ctx, userA, sess); err != nil {
		t.Fatalf("Save (4th): %v", err)
	}
	if err := accounts.Save(ctx, userA, account.Credentials{Broker: "zerodha", APIKey: "key-new", APISecret: "s"}); err != nil {
		t.Fatal(err)
	}
	if list, err := store.List(ctx, userA); err != nil || len(list) != 1 || !list[0].Connected || !list[0].Stale ||
		list[0].AccountID != "AB1234" {
		t.Errorf("List after key change = %+v, %v; want connected and stale", list, err)
	}
	deleted, err = store.Delete(ctx, userA, "zerodha")
	if err != nil || deleted.AccessToken != token || deleted.APIKey != "key-a" {
		t.Errorf("Delete stale = %+v, %v; want the token issued for key-a", deleted, err)
	}

	// a token that can't be decrypted: the row is still deleted
	sess.APIKey = "key-new"
	if err := store.Save(ctx, userA, sess); err != nil {
		t.Fatalf("Save (5th): %v", err)
	}
	deleted, err = session.NewStore(queries, newKey(t)).Delete(ctx, userA, "zerodha")
	if !errors.Is(err, session.ErrTokenUnreadable) || deleted.AccessToken != "" || deleted.APIKey != "key-new" {
		t.Errorf("Delete with another key = %+v, %v; want ErrTokenUnreadable, no token", deleted, err)
	}
	if _, err := store.Delete(ctx, userA, "zerodha"); !errors.Is(err, session.ErrNoSession) {
		t.Errorf("Delete after unreadable delete: err = %v, want ErrNoSession (row gone)", err)
	}

	// deleting the account deletes its session
	if err := store.Save(ctx, userA, sess); err != nil {
		t.Fatalf("Save (6th): %v", err)
	}
	if err := accounts.Delete(ctx, userA, "zerodha"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM broker_sessions s`+
		` WHERE NOT EXISTS (SELECT 1 FROM broker_accounts a WHERE a.id = s.broker_account_id)`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if list, err := store.List(ctx, userA); err != nil || len(list) != 0 || n != 0 {
		t.Errorf("after account delete: list = %v, orphans = %d, err %v; want none", list, n, err)
	}
}
