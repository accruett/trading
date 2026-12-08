package oauth

import (
	"strings"
	"testing"
)

func TestPKCEMatches(t *testing.T) {
	// challenge computed outside Go:
	// printf %s "$verifier" | openssl dgst -sha256 -binary | base64 | tr '+/' '-_' | tr -d =
	const verifier = "test-verifier-0123456789-abcdefghijklmnopqrstuvwxyz"
	const challenge = "nw4Cig7sk_DT0QSX9Qn-3UKs33fmbbp8bRuv1b5-wXw"

	if !pkceMatches(verifier, challenge) {
		t.Error("verifier does not match its own challenge")
	}
	for name, v := range map[string]string{
		"other verifier":  "test-verifier-0123456789-abcdefghijklmnopqrstuvwxyZ",
		"empty":           "",
		"too short (42)":  verifier[:42],
		"too long (129)":  strings.Repeat("a", 129),
		"challenge as is": challenge, // the hash itself is not the secret
	} {
		if pkceMatches(v, challenge) {
			t.Errorf("%s: matched", name)
		}
	}
}
