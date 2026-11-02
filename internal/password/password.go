// Package password hashes and verifies user passwords with bcrypt.
//
// Hashes are self-describing bcrypt strings ($2a$12$<salt+key>): the cost is
// stored in the hash, so raising cost later leaves existing hashes valid.
//
// bcrypt only reads the first 72 bytes of a password, so longer passwords are
// rejected with ErrTooLong by both Hash and Verify rather than silently
// truncated.
package password

import (
	"errors"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

// MaxLen is the longest password, in bytes, that bcrypt can hash.
const MaxLen = 72

// cost is the bcrypt work factor (~250 ms per hash); bcrypt.DefaultCost (10)
// is below OWASP's recommended minimum.
const cost = 12

var (
	// ErrMismatch means the password does not match the hash.
	ErrMismatch = errors.New("password: mismatch")
	// ErrFormat means the stored hash cannot be parsed.
	ErrFormat = errors.New("password: malformed hash")
	// ErrTooLong means the password is longer than MaxLen bytes.
	ErrTooLong = errors.New("password: too long")
)

// Hash returns the bcrypt hash of pw with a fresh random salt. It returns
// ErrTooLong for a password over MaxLen bytes.
func Hash(pw string) (string, error) {
	if len(pw) > MaxLen {
		return "", ErrTooLong
	}
	h, err := bcrypt.GenerateFromPassword([]byte(pw), cost)
	if err != nil {
		return "", fmt.Errorf("password: hash: %w", err)
	}
	return string(h), nil
}

// Verify reports whether pw matches hash. It returns nil on a match,
// ErrMismatch for a wrong password, ErrFormat for a malformed hash, or
// ErrTooLong for a password over MaxLen bytes.
func Verify(pw, hash string) error {
	// bcrypt would compare only the first 72 bytes, so a longer guess
	// sharing that prefix would match.
	if len(pw) > MaxLen {
		return ErrTooLong
	}
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw))
	switch {
	case err == nil:
		return nil
	case errors.Is(err, bcrypt.ErrMismatchedHashAndPassword):
		return ErrMismatch
	default:
		return fmt.Errorf("%w: %w", ErrFormat, err)
	}
}
