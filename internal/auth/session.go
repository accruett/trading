// Package auth handles user login, server-side sessions and the RequireUser
// middleware.
//
// A session is a random token in an HttpOnly cookie; user_sessions stores only
// its SHA-256 hash, so a database leak exposes no live logins.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"time"

	"github.com/accruett/trading/internal/db"
)

const (
	cookieName = "session"
	sessionTTL = 7 * 24 * time.Hour
	userKey    = "auth.user" // gin context key for the logged-in User
)

// User is the logged-in user, available to handlers after RequireUser.
type User struct {
	ID    int64
	Email string
	Name  string
}

// sessionStore is the part of *db.Queries that session handling uses.
type sessionStore interface {
	GetSessionUser(ctx context.Context, tokenHash []byte) (db.GetSessionUserRow, error)
	CreateUserSession(ctx context.Context, arg db.CreateUserSessionParams) error
	DeleteUserSession(ctx context.Context, tokenHash []byte) error
}

// userStore is the part of *db.Queries that login uses.
type userStore interface {
	GetUserByEmail(ctx context.Context, email string) (db.User, error)
}

// newToken returns a fresh session token (32 random bytes, base64url) and the
// hash to store for it.
func newToken() (raw string, hash []byte) {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never returns an error (Go 1.24+)
	raw = base64.RawURLEncoding.EncodeToString(b)
	return raw, hashToken(raw)
}

// hashToken returns the SHA-256 of the cookie value. A fast hash is enough:
// the token is 32 random bytes, not a guessable input.
func hashToken(raw string) []byte {
	h := sha256.Sum256([]byte(raw))
	return h[:]
}
