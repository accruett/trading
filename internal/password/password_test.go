package password

import (
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func mustHash(t *testing.T, pw string) string {
	t.Helper()
	h, err := Hash(pw)
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	return h
}

func TestVerify(t *testing.T) {
	const pw = "correct horse battery staple"
	good := mustHash(t, pw)
	maxLen := strings.Repeat("a", MaxLen)
	maxLenHash := mustHash(t, maxLen)

	tests := []struct {
		name string
		pw   string
		hash string
		want error
	}{
		{"match", pw, good, nil},
		{"wrong password", "correct horse battery stapl", good, ErrMismatch},
		{"empty password", "", good, ErrMismatch},
		{"empty password matches own hash", "", mustHash(t, ""), nil},
		{"unicode", "pässwörd-日本", mustHash(t, "pässwörd-日本"), nil},
		{"max length", maxLen, maxLenHash, nil},
		{"too long", maxLen + "a", good, ErrTooLong},
		// bcrypt ignores bytes past 72; Verify must not accept such a guess.
		{"too long with matching prefix", maxLen + "a", maxLenHash, ErrTooLong},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := Verify(tc.pw, tc.hash); !errors.Is(err, tc.want) {
				t.Fatalf("Verify = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestVerifyMalformed(t *testing.T) {
	good := mustHash(t, "password123456")

	tests := []struct {
		name string
		hash string
	}{
		{"empty", ""},
		{"garbage", "not a hash"},
		{"truncated", good[:len(good)-10]},
		{"wrong prefix", "$9z" + good[3:]},
		{"cost out of range", good[:4] + "99" + good[6:]},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := Verify("password123456", tc.hash); !errors.Is(err, ErrFormat) {
				t.Fatalf("Verify(%q) = %v, want ErrFormat", tc.hash, err)
			}
		})
	}
}

func TestHashTooLong(t *testing.T) {
	if _, err := Hash(strings.Repeat("a", MaxLen+1)); !errors.Is(err, ErrTooLong) {
		t.Fatalf("Hash(too long) = %v, want ErrTooLong", err)
	}
}

func TestHashCost(t *testing.T) {
	got, err := bcrypt.Cost([]byte(mustHash(t, "pw")))
	if err != nil {
		t.Fatalf("bcrypt.Cost: %v", err)
	}
	if got != cost {
		t.Fatalf("cost = %d, want %d", got, cost)
	}
}

func TestHashSalted(t *testing.T) {
	a, b := mustHash(t, "same password"), mustHash(t, "same password")
	if a == b {
		t.Fatalf("two hashes of the same password are equal: %q", a)
	}
}

func TestHashDoesNotContainPassword(t *testing.T) {
	const pw = "plaintext-should-not-appear"
	if h := mustHash(t, pw); strings.Contains(h, pw) {
		t.Fatalf("Hash contains the password: %q", h)
	}
}
