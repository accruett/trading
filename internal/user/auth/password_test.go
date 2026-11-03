package auth

import "testing"

func TestCheckPassword(t *testing.T) {
	const pw = "correct horse battery staple"
	hash, err := HashPassword(pw)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !CheckPassword(pw, hash) {
		t.Error("right password rejected")
	}
	if CheckPassword("correct horse battery stapl", hash) {
		t.Error("wrong password accepted")
	}
}
