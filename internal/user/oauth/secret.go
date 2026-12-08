package oauth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

// newSecret returns a fresh code or token (32 random bytes, base64url) and
// the hash to store for it.
func newSecret() (raw string, hash []byte) {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never returns an error (Go 1.24+)
	raw = base64.RawURLEncoding.EncodeToString(b)
	return raw, hashSecret(raw)
}

// hashSecret is what the database stores and looks up. A fast hash is
// enough: the input is 32 random bytes, not a guessable password.
func hashSecret(raw string) []byte {
	h := sha256.Sum256([]byte(raw))
	return h[:]
}
