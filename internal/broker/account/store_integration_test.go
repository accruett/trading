//go:build integration

package account_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"os"
	"testing"

	"github.com/accruett/trading/internal/broker/account"
	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/crypt"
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

	emails := []string{"u5-a@example.com", "u5-b@example.com"}
	deleteUsers := func() {
		// ON DELETE CASCADE removes their broker accounts too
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

	store := account.NewStore(pool, newKey(t))
	const secret = "integration-secret-0123456789"
	acct := account.Credentials{Broker: "zerodha", APIKey: "key-a", APISecret: secret}

	// save then get round-trips
	if err := store.Save(ctx, userA, acct); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := store.Get(ctx, userA, "zerodha")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got != acct {
		t.Errorf("Get = %#v, want the saved account", got)
	}

	// the stored bytes don't contain the secret
	var enc []byte
	if err := pool.QueryRow(ctx,
		`SELECT api_secret_enc FROM broker_accounts WHERE user_id = $1 AND broker = 'zerodha'`, userA,
	).Scan(&enc); err != nil {
		t.Fatalf("select api_secret_enc: %v", err)
	}
	if bytes.Contains(enc, []byte(secret)) {
		t.Error("api_secret_enc contains the plaintext secret")
	}

	// saving again updates the row instead of adding one
	acct2 := account.Credentials{Broker: "zerodha", APIKey: "key-a2", APISecret: secret + "-v2"}
	if err := store.Save(ctx, userA, acct2); err != nil {
		t.Fatalf("Save (2nd): %v", err)
	}
	if got, err := store.Get(ctx, userA, "zerodha"); err != nil || got != acct2 {
		t.Errorf("Get after 2nd save = %#v, %v; want the new values", got, err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM broker_accounts WHERE user_id = $1`, userA).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("rows for user A = %d, want 1", n)
	}

	// user B can't get, list or delete user A's account
	if _, err := store.Get(ctx, userB, "zerodha"); !errors.Is(err, account.ErrNotFound) {
		t.Errorf("Get as B: err = %v, want ErrNotFound", err)
	}
	if list, err := store.List(ctx, userB); err != nil || len(list) != 0 {
		t.Errorf("List as B = %v, %v; want empty", list, err)
	}
	if err := store.Delete(ctx, userB, "zerodha"); !errors.Is(err, account.ErrNotFound) {
		t.Errorf("Delete as B: err = %v, want ErrNotFound", err)
	}
	if _, err := store.Get(ctx, userA, "zerodha"); err != nil {
		t.Errorf("A's account gone after B's delete: %v", err)
	}

	// A's list has the summary
	list, err := store.List(ctx, userA)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 || list[0].Broker != "zerodha" || list[0].APIKey != "key-a2" || list[0].UpdatedAt.IsZero() {
		t.Errorf("List as A = %+v, want one zerodha summary with key-a2", list)
	}

	// a different key can't decrypt
	other := account.NewStore(pool, newKey(t))
	if _, err := other.Get(ctx, userA, "zerodha"); !errors.Is(err, crypt.ErrDecrypt) {
		t.Errorf("Get with wrong key: err = %v, want ErrDecrypt", err)
	}

	// delete, then it's gone
	if err := store.Delete(ctx, userA, "zerodha"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := store.Get(ctx, userA, "zerodha"); !errors.Is(err, account.ErrNotFound) {
		t.Errorf("Get after delete: err = %v, want ErrNotFound", err)
	}
}

func TestStoreMarketData(t *testing.T) {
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
	store := account.NewStore(pool, newKey(t))

	// The choice is app-wide: give it back to the dev database's account afterwards.
	prev, err := store.MarketDataUser(ctx, "zerodha")
	if err != nil && !errors.Is(err, account.ErrNotFound) {
		t.Fatalf("MarketDataUser before: %v", err)
	}
	emails := []string{"u5-md-a@example.com", "u5-md-b@example.com"}
	deleteUsers := func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE email = ANY($1)`, emails)
	}
	deleteUsers()
	t.Cleanup(func() {
		deleteUsers()
		if prev != 0 {
			_ = store.SetMarketData(context.Background(), prev, "zerodha")
		}
	})

	queries := db.New(pool)
	userA, err := queries.CreateUser(ctx, db.CreateUserParams{Email: emails[0], PasswordHash: "x"})
	if err != nil {
		t.Fatalf("CreateUser A: %v", err)
	}
	userB, err := queries.CreateUser(ctx, db.CreateUserParams{Email: emails[1], PasswordHash: "x"})
	if err != nil {
		t.Fatalf("CreateUser B: %v", err)
	}
	acct := account.Credentials{Broker: "zerodha", APIKey: "k", APISecret: "s"}
	for _, u := range []int64{userA, userB} {
		if err := store.Save(ctx, u, acct); err != nil {
			t.Fatalf("Save: %v", err)
		}
	}
	marketData := func(userID int64) bool {
		t.Helper()
		list, err := store.List(ctx, userID)
		if err != nil || len(list) != 1 {
			t.Fatalf("List = %v, %v; want one account", list, err)
		}
		return list[0].MarketData
	}

	// setting one clears the other
	if err := store.SetMarketData(ctx, userB, "zerodha"); err != nil {
		t.Fatalf("SetMarketData B: %v", err)
	}
	if err := store.SetMarketData(ctx, userA, "zerodha"); err != nil {
		t.Fatalf("SetMarketData A: %v", err)
	}
	if got, err := store.MarketDataUser(ctx, "zerodha"); err != nil || got != userA {
		t.Errorf("MarketDataUser = %d, %v; want user A %d", got, err, userA)
	}
	if !marketData(userA) || marketData(userB) {
		t.Errorf("List flags: A %v, B %v; want A only", marketData(userA), marketData(userB))
	}

	// a missing account is ErrNotFound and leaves the choice alone
	if err := store.SetMarketData(ctx, userB, "upstox"); !errors.Is(err, account.ErrNotFound) {
		t.Errorf("SetMarketData missing: err = %v, want ErrNotFound", err)
	}
	if got, _ := store.MarketDataUser(ctx, "zerodha"); got != userA {
		t.Errorf("MarketDataUser after failed set = %d, want user A %d", got, userA)
	}

	// replacing the credentials keeps the flag
	if err := store.Save(ctx, userA, acct); err != nil {
		t.Fatalf("Save again: %v", err)
	}
	if !marketData(userA) {
		t.Error("Save cleared the market data flag")
	}

	// with none chosen, the next account saved becomes the market-data one
	if err := store.Delete(ctx, userA, "zerodha"); err != nil {
		t.Fatalf("Delete A: %v", err)
	}
	if err := store.Delete(ctx, userB, "zerodha"); err != nil {
		t.Fatalf("Delete B: %v", err)
	}
	if err := store.Save(ctx, userB, acct); err != nil {
		t.Fatalf("Save B again: %v", err)
	}
	if !marketData(userB) {
		t.Error("first account saved with none chosen: not the market data account")
	}
}
