package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/accruett/trading/internal/broker/account"
	"github.com/accruett/trading/internal/crypt"
	"github.com/accruett/trading/internal/db"
)

// Store reads and writes broker sessions, encrypting the access token at
// rest. It is the only code that sees access_token_enc.
type Store struct {
	q   *db.Queries
	key *[32]byte
}

// NewStore returns a Store that encrypts tokens with key (SECRETS_KEY).
func NewStore(q *db.Queries, key *[32]byte) *Store {
	return &Store{q: q, key: key}
}

// Save stores sess for the user's sess.Broker account, encrypting the token.
// It returns account.ErrNotFound if the user has no account for sess.Broker
// with sess.APIKey (deleted, or the key changed while the login was running).
func (s *Store) Save(ctx context.Context, userID int64, sess Session) error {
	n, err := s.q.UpsertBrokerSession(ctx, db.UpsertBrokerSessionParams{
		AccountID:      sess.AccountID,
		AccountName:    sess.AccountName,
		AccessTokenEnc: crypt.Encrypt(s.key, []byte(sess.AccessToken)),
		ExpiresAt:      sess.ExpiresAt,
		UserID:         userID,
		Broker:         sess.Broker,
		ApiKey:         sess.APIKey,
	})
	if err != nil {
		return fmt.Errorf("save %s session: %w", sess.Broker, err)
	}
	if n == 0 {
		return fmt.Errorf("save %s session: %w", sess.Broker, account.ErrNotFound)
	}
	return nil
}

// List returns one Status per saved account (connected or not), ordered by broker.
func (s *Store) List(ctx context.Context, userID int64) ([]Status, error) {
	rows, err := s.q.ListBrokerSessionStatus(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list broker sessions: %w", err)
	}
	out := make([]Status, 0, len(rows))
	for _, row := range rows {
		st := Status{Broker: row.Broker}
		// the s.* columns are all NULL together when there is no session row
		if row.ExpiresAt != nil {
			st.Connected = true
			st.Stale = row.Stale
			st.ExpiresAt = *row.ExpiresAt
			st.AccountID = deref(row.AccountID)
			st.AccountName = deref(row.AccountName)
		}
		out = append(out, st)
	}
	return out, nil
}

// Delete removes the user's session for broker and returns it (token
// decrypted) so the caller can revoke it at the broker; ErrNoSession if there
// was none. The row is deleted even when the token can't be decrypted: then
// it returns the session without a token and an error wrapping
// ErrTokenUnreadable.
func (s *Store) Delete(ctx context.Context, userID int64, broker string) (Session, error) {
	row, err := s.q.DeleteBrokerSession(ctx, db.DeleteBrokerSessionParams{UserID: userID, Broker: broker})
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNoSession
	}
	if err != nil {
		return Session{}, fmt.Errorf("delete %s session: %w", broker, err)
	}
	sess := Session{Broker: broker, APIKey: row.ApiKey, ExpiresAt: row.ExpiresAt}
	sess.AccessToken, err = s.decrypt(broker, row.AccessTokenEnc)
	return sess, err
}

func (s *Store) decrypt(broker string, enc []byte) (string, error) {
	token, err := crypt.Decrypt(s.key, enc)
	if err != nil {
		// wrong SECRETS_KEY or a tampered row
		return "", fmt.Errorf("decrypt %s token: %w: %w", broker, ErrTokenUnreadable, err)
	}
	return string(token), nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
