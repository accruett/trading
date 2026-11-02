package auth

import (
	"errors"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

// Password hashes are self-describing bcrypt strings ($2a$12$<salt+key>): the
// cost is stored in the hash, so raising bcryptCost later leaves existing
// hashes valid.
//
// bcrypt only reads the first 72 bytes of a password, so longer passwords are
// rejected with ErrPasswordTooLong by both HashPassword and VerifyPassword
// rather than silently truncated.

// MaxPasswordLen is the longest password, in bytes, that bcrypt can hash.
const MaxPasswordLen = 72

// bcryptCost is the bcrypt work factor (~250 ms per hash); bcrypt.DefaultCost
// (10) is below OWASP's recommended minimum.
const bcryptCost = 12

var (
	// ErrPasswordMismatch means the password does not match the hash.
	ErrPasswordMismatch = errors.New("auth: password mismatch")
	// ErrPasswordFormat means the stored hash cannot be parsed.
	ErrPasswordFormat = errors.New("auth: malformed password hash")
	// ErrPasswordTooLong means the password is longer than MaxPasswordLen bytes.
	ErrPasswordTooLong = errors.New("auth: password too long")
)

// HashPassword returns the bcrypt hash of pw with a fresh random salt. It
// returns ErrPasswordTooLong for a password over MaxPasswordLen bytes.
func HashPassword(pw string) (string, error) {
	if len(pw) > MaxPasswordLen {
		return "", ErrPasswordTooLong
	}
	h, err := bcrypt.GenerateFromPassword([]byte(pw), bcryptCost)
	if err != nil {
		return "", fmt.Errorf("auth: hash password: %w", err)
	}
	return string(h), nil
}

// VerifyPassword reports whether pw matches hash. It returns nil on a match,
// ErrPasswordMismatch for a wrong password, ErrPasswordFormat for a malformed
// hash, or ErrPasswordTooLong for a password over MaxPasswordLen bytes.
func VerifyPassword(pw, hash string) error {
	// bcrypt would compare only the first 72 bytes, so a longer guess
	// sharing that prefix would match.
	if len(pw) > MaxPasswordLen {
		return ErrPasswordTooLong
	}
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw))
	switch {
	case err == nil:
		return nil
	case errors.Is(err, bcrypt.ErrMismatchedHashAndPassword):
		return ErrPasswordMismatch
	default:
		return fmt.Errorf("%w: %w", ErrPasswordFormat, err)
	}
}
