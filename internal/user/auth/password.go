package auth

import (
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

// bcryptCost is the bcrypt work factor (~250 ms per hash); bcrypt.DefaultCost
// (10) is below OWASP's recommended minimum. The cost is stored in each hash,
// so raising it later leaves existing hashes valid.
const bcryptCost = 12

// HashPassword returns the bcrypt hash of pw with a fresh random salt.
// bcrypt rejects passwords over 72 bytes (bcrypt.ErrPasswordTooLong).
func HashPassword(pw string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(pw), bcryptCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(h), nil
}

// CheckPassword reports whether pw matches hash.
func CheckPassword(pw, hash string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}
