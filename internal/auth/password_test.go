// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"errors"
	"strings"
	"testing"
)

func TestHashPassword(t *testing.T) {
	const pw = "correct horse battery"
	h, err := HashPassword(pw)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("hash %q is not argon2id with the expected parameters", h)
	}
	if strings.Contains(h, pw) {
		t.Fatal("the hash holds the password")
	}
	if !VerifyPassword(h, pw) {
		t.Fatal("the right password does not verify")
	}
	if VerifyPassword(h, "correct horse batterx") {
		t.Fatal("a wrong password verifies")
	}
	h2, _ := HashPassword(pw)
	if h2 == h {
		t.Fatal("two hashes of one password are equal: no salt")
	}
	for _, bad := range []string{"", pw, "$argon2i$v=19$m=19456,t=2,p=1$c2FsdA$aGFzaA", "$argon2id$v=19$m=0,t=2,p=1$c2FsdA$aGFzaA", h + "$x"} {
		if VerifyPassword(bad, pw) {
			t.Errorf("VerifyPassword(%q) = true", bad)
		}
	}
}

func TestCheckPassword(t *testing.T) {
	for pw, want := range map[string]error{
		"":                  ErrShortPassword,
		"12345678901":       ErrShortPassword,
		"ééééééééééé":       ErrShortPassword, // 11 characters, 22 bytes
		"123456789012":      nil,
		"éééééééééééé":      nil,
		"a long passphrase": nil,
	} {
		if err := CheckPassword(pw); !errors.Is(err, want) || (want == nil && err != nil) {
			t.Errorf("CheckPassword(%q) = %v, want %v", pw, err, want)
		}
	}
	if ErrShortPassword.Error() != "use at least 12 characters" {
		t.Errorf("message = %q", ErrShortPassword)
	}
}
