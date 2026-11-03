// Package account stores each user's broker API credentials. The API
// secret is encrypted with internal/crypt; Store is the only code that sees
// the ciphertext, and every lookup is scoped to a user ID.
package account

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/accruett/trading/internal/crypt"
	"github.com/accruett/trading/internal/db"
)

// ErrNotFound means the user has no account for that broker.
var ErrNotFound = errors.New("broker account: not found")

// supported lists the brokers a user can save credentials for. It lives in Go
// rather than a DB CHECK so adding a broker needs no migration.
var supported = []string{"zerodha"}

// Supported returns the brokers a user can save credentials for.
func Supported() []string { return slices.Clone(supported) }

// IsSupported reports whether broker is one of Supported().
func IsSupported(broker string) bool { return slices.Contains(supported, broker) }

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
	Broker    string
	APIKey    string
	UpdatedAt time.Time
}

// Store reads and writes broker accounts, encrypting the secret at rest.
type Store struct {
	q   *db.Queries
	key *[32]byte
}

// NewStore returns a Store that encrypts secrets with key (SECRETS_KEY).
func NewStore(q *db.Queries, key *[32]byte) *Store {
	return &Store{q: q, key: key}
}

// Save creates or replaces the user's account for a.Broker.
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
		out = append(out, Summary{Broker: r.Broker, APIKey: r.ApiKey, UpdatedAt: r.UpdatedAt})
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
