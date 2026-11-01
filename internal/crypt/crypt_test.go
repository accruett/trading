package crypt_test

import (
	"bytes"
	"crypto/rand"
	"errors"
	"testing"

	"github.com/accruett/trading/internal/crypt"
)

func newKey(t *testing.T) *[32]byte {
	t.Helper()
	var k [32]byte
	_, _ = rand.Read(k[:])
	return &k
}

func TestRoundTrip(t *testing.T) {
	key := newKey(t)
	tests := []struct {
		name      string
		plaintext []byte
	}{
		{"empty", []byte{}},
		{"nil", nil},
		{"short", []byte("abc")},
		{"token-like", []byte("aB3dE5fG7hJ9kL1mN3pQ5rS7tU9vW1xY")},
		{"binary", []byte{0x00, 0xff, 0x10, 0x00}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ct := crypt.Encrypt(key, tc.plaintext)
			got, err := crypt.Decrypt(key, ct)
			if err != nil {
				t.Fatalf("Decrypt: unexpected error: %v", err)
			}
			if !bytes.Equal(got, tc.plaintext) {
				t.Fatalf("Decrypt = %q, want %q", got, tc.plaintext)
			}
		})
	}
}

func TestDecryptFails(t *testing.T) {
	key := newKey(t)
	ct := crypt.Encrypt(key, []byte("secret"))

	flip := func(i int) []byte {
		bad := bytes.Clone(ct)
		bad[i] ^= 0x01
		return bad
	}

	tests := []struct {
		name string
		key  *[32]byte
		data []byte
	}{
		{"wrong key", newKey(t), ct},
		{"flipped nonce byte", key, flip(0)},
		{"flipped tag byte", key, flip(24)},
		{"flipped last byte", key, flip(len(ct) - 1)},
		{"truncated", key, ct[:len(ct)-1]},
		{"shorter than nonce", key, ct[:23]},
		{"nonce only", key, ct[:24]},
		{"empty", key, []byte{}},
		{"nil", key, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := crypt.Decrypt(tc.key, tc.data)
			if !errors.Is(err, crypt.ErrDecrypt) {
				t.Fatalf("Decrypt error = %v, want ErrDecrypt", err)
			}
			if got != nil {
				t.Fatalf("Decrypt returned data %q on failure, want nil", got)
			}
		})
	}

	// The original ciphertext must still decrypt: the cases above must not
	// have mutated it.
	if _, err := crypt.Decrypt(key, ct); err != nil {
		t.Fatalf("original ciphertext no longer decrypts: %v", err)
	}
}

func TestEncryptIsRandomized(t *testing.T) {
	key := newKey(t)
	pt := []byte("same plaintext")
	a := crypt.Encrypt(key, pt)
	b := crypt.Encrypt(key, pt)
	if bytes.Equal(a, b) {
		t.Fatal("two encryptions of the same plaintext are identical")
	}
	if bytes.Equal(a[:24], b[:24]) {
		t.Fatal("two encryptions reused the same nonce")
	}
}

func TestCiphertextLayout(t *testing.T) {
	key := newKey(t)
	pt := []byte("enctoken-ABCDEFGHIJKLMNOPQRSTUVWXYZ")
	ct := crypt.Encrypt(key, pt)

	if bytes.Contains(ct, pt) {
		t.Fatal("ciphertext contains the plaintext")
	}
	// nonce (24) + Poly1305 tag (16) + plaintext.
	if want := 24 + 16 + len(pt); len(ct) != want {
		t.Fatalf("len(ciphertext) = %d, want %d", len(ct), want)
	}
}
