// Package account stores each user's broker API credentials, secret encrypted,
// and which account the app uses for market data.
package account

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/accruett/trading/internal/crypt"
	"github.com/accruett/trading/internal/db"
)

// ErrNotFound means the user has no account for that broker.
var ErrNotFound = errors.New("broker account: not found")

// Credentials is a full set of broker credentials, secret included. It is for
// server-side use (building a broker client); never send it to a client.
type Credentials struct {
	Broker    string
	APIKey    string
	APISecret string
}

const redacted = "[redacted]"

// String hides APISecret, so printing Credentials can't leak it. It is on a
// value receiver so copies are redacted too.
func (a Credentials) String() string {
	return fmt.Sprintf("{Broker:%s APIKey:%s APISecret:%s}", a.Broker, a.APIKey, redacted)
}

// GoString hides APISecret for %#v.
func (a Credentials) GoString() string { return "account.Credentials" + a.String() }

// LogValue hides APISecret in slog output.
func (a Credentials) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("broker", a.Broker),
		slog.String("api_key", a.APIKey),
		slog.String("api_secret", redacted),
	)
}

// Summary describes a saved account without its secret.
type Summary struct {
	Broker     string
	APIKey     string
	MarketData bool // the app's market-data account
	UpdatedAt  time.Time
}

// Store reads and writes broker accounts, encrypting the secret at rest.
type Store struct {
	pool *pgxpool.Pool
	q    *db.Queries
	key  *[32]byte
}

// NewStore returns a Store on pool that encrypts secrets with key (SECRETS_KEY).
func NewStore(pool *pgxpool.Pool, key *[32]byte) *Store {
	return &Store{pool: pool, q: db.New(pool), key: key}
}

// Save creates or replaces the user's account for a.Broker. The first account
// saved in the app becomes the market-data account.
func (s *Store) Save(ctx context.Context, userID int64, a Credentials) error {
	err := s.q.UpsertBrokerAccount(ctx, db.UpsertBrokerAccountParams{
		UserID:       userID,
		Broker:       a.Broker,
		ApiKey:       a.APIKey,
		ApiSecretEnc: crypt.Encrypt(s.key, []byte(a.APISecret)),
	})
	if err != nil {
		return fmt.Errorf("save %s account: %w", a.Broker, err)
	}
	err = s.q.ClaimMarketDataAccount(ctx, db.ClaimMarketDataAccountParams{UserID: userID, Broker: a.Broker})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return nil // another account was flagged at the same moment
	}
	if err != nil {
		return fmt.Errorf("claim %s market data account: %w", a.Broker, err)
	}
	return nil
}

// Get returns the user's account for broker with the secret decrypted, or
// ErrNotFound.
func (s *Store) Get(ctx context.Context, userID int64, broker string) (Credentials, error) {
	row, err := s.q.GetBrokerAccount(ctx, db.GetBrokerAccountParams{UserID: userID, Broker: broker})
	if errors.Is(err, pgx.ErrNoRows) {
		return Credentials{}, ErrNotFound
	}
	if err != nil {
		return Credentials{}, fmt.Errorf("get %s account: %w", broker, err)
	}
	secret, err := crypt.Decrypt(s.key, row.ApiSecretEnc)
	if err != nil {
		// wrong SECRETS_KEY or a tampered row
		return Credentials{}, fmt.Errorf("decrypt %s secret: %w", broker, err)
	}
	return Credentials{Broker: row.Broker, APIKey: row.ApiKey, APISecret: string(secret)}, nil
}

// List returns the user's accounts without secrets, ordered by broker.
func (s *Store) List(ctx context.Context, userID int64) ([]Summary, error) {
	rows, err := s.q.ListBrokerAccounts(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list broker accounts: %w", err)
	}
	out := make([]Summary, 0, len(rows))
	for _, r := range rows {
		out = append(out, Summary{Broker: r.Broker, APIKey: r.ApiKey, MarketData: r.MarketData, UpdatedAt: r.UpdatedAt})
	}
	return out, nil
}

// Delete removes the user's account for broker, or returns ErrNotFound.
func (s *Store) Delete(ctx context.Context, userID int64, broker string) error {
	n, err := s.q.DeleteBrokerAccount(ctx, db.DeleteBrokerAccountParams{UserID: userID, Broker: broker})
	if err != nil {
		return fmt.Errorf("delete %s account: %w", broker, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetMarketData makes the user's account for broker the app's market-data
// account, replacing any other, or returns ErrNotFound.
func (s *Store) SetMarketData(ctx context.Context, userID int64, broker string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		// clear first: the unique index allows one flagged row at a time
		if err := q.ClearMarketDataAccount(ctx); err != nil {
			return fmt.Errorf("clear market data account: %w", err)
		}
		n, err := q.SetMarketDataAccount(ctx, db.SetMarketDataAccountParams{UserID: userID, Broker: broker})
		if err != nil {
			return fmt.Errorf("set %s market data account: %w", broker, err)
		}
		if n == 0 {
			return ErrNotFound // rolls back the clear
		}
		return nil
	})
}

// MarketDataUser returns the user whose account for broker is the app's
// market-data account, or ErrNotFound when none is.
func (s *Store) MarketDataUser(ctx context.Context, broker string) (int64, error) {
	id, err := s.q.GetMarketDataUserID(ctx, broker)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("get %s market data account: %w", broker, err)
	}
	return id, nil
}
