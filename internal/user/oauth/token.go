package oauth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"time"
)

// accessTTL is how long an access token works (set in the SQL of
// UpsertOAuthTokens and RotateOAuthTokens); the client is told in expires_in.
const accessTTL = time.Hour

// pkceMatches reports whether verifier is the secret behind challenge
// (RFC 7636, S256): base64url(sha256(verifier)) == challenge.
func pkceMatches(verifier, challenge string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	got := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(got), []byte(challenge)) == 1
}
