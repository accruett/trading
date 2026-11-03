package auth

import (
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func mustHash(t *testing.T, pw string) string {
	t.Helper()
	h, err := HashPassword(pw)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	return h
}

func TestVerifyPassword(t *testing.T) {
	const pw = "correct horse battery staple"
	good := mustHash(t, pw)
	maxLen := strings.Repeat("a", MaxPasswordLen)
	maxLenHash := mustHash(t, maxLen)

	tests := []struct {
		name string
		pw   string
		hash string
		want error
	}{
		{"match", pw, good, nil},
		{"wrong password", "correct horse battery stapl", good, ErrPasswordMismatch},
		{"empty password", "", good, ErrPasswordMismatch},
		{"empty password matches own hash", "", mustHash(t, ""), nil},
		{"unicode", "pässwörd-日本", mustHash(t, "pässwörd-日本"), nil},
		{"max length", maxLen, maxLenHash, nil},
		{"too long", maxLen + "a", good, ErrPasswordTooLong},
		// bcrypt ignores bytes past 72; VerifyPassword must not accept such a guess.
		{"too long with matching prefix", maxLen + "a", maxLenHash, ErrPasswordTooLong},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := VerifyPassword(tc.pw, tc.hash); !errors.Is(err, tc.want) {
				t.Fatalf("VerifyPassword = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestVerifyPasswordMalformed(t *testing.T) {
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
			if err := VerifyPassword("password123456", tc.hash); !errors.Is(err, ErrPasswordFormat) {
				t.Fatalf("VerifyPassword(%q) = %v, want ErrPasswordFormat", tc.hash, err)
			}
		})
	}
}

func TestHashPasswordTooLong(t *testing.T) {
	if _, err := HashPassword(strings.Repeat("a", MaxPasswordLen+1)); !errors.Is(err, ErrPasswordTooLong) {
		t.Fatalf("HashPassword(too long) = %v, want ErrPasswordTooLong", err)
	}
}

func TestHashPasswordCost(t *testing.T) {
	got, err := bcrypt.Cost([]byte(mustHash(t, "pw")))
	if err != nil {
		t.Fatalf("bcrypt.Cost: %v", err)
	}
	if got != bcryptCost {
		t.Fatalf("cost = %d, want %d", got, bcryptCost)
	}
}

func TestHashPasswordSalted(t *testing.T) {
	a, b := mustHash(t, "same password"), mustHash(t, "same password")
	if a == b {
		t.Fatalf("two hashes of the same password are equal: %q", a)
	}
}

func TestHashPasswordDoesNotContainPassword(t *testing.T) {
	const pw = "plaintext-should-not-appear"
	if h := mustHash(t, pw); strings.Contains(h, pw) {
		t.Fatalf("HashPassword result contains the password: %q", h)
	}
}
