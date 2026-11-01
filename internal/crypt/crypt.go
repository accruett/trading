// Package crypt locks small secrets (broker tokens) with a 32-byte key
// before they are stored. Stored format: nonce (24 bytes) || locked data.
package crypt

import (
	"crypto/rand"
	"errors"

	"golang.org/x/crypto/nacl/secretbox"
)

// ErrDecrypt means the key is wrong or the data was changed.
var ErrDecrypt = errors.New("crypt: cannot decrypt")

// Encrypt locks plaintext with key.
func Encrypt(key *[32]byte, plaintext []byte) []byte {
	var nonce [24]byte
	_, _ = rand.Read(nonce[:]) // Go 1.24+: never returns an error, crashes instead
	return secretbox.Seal(nonce[:], plaintext, &nonce, key)
}

// Decrypt unlocks data made by Encrypt with the same key.
func Decrypt(key *[32]byte, data []byte) ([]byte, error) {
	if len(data) < 24 {
		return nil, ErrDecrypt
	}
	var nonce [24]byte
	copy(nonce[:], data[:24])
	out, ok := secretbox.Open(nil, data[24:], &nonce, key)
	if !ok {
		return nil, ErrDecrypt
	}
	return out, nil
}
