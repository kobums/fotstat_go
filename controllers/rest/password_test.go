package rest

import (
	"errors"
	"strings"
	"testing"

	"fotstat/global/jwt"
)

func TestHashPassword(t *testing.T) {
	hashed, err := hashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasPrefix(hashed, "$2") {
		t.Fatalf("not a bcrypt hash: %q", hashed)
	}
	if !jwt.CheckPasswd(hashed, "correct horse battery staple") {
		t.Fatal("hash does not verify")
	}
}

func TestHashPasswordTooLong(t *testing.T) {
	plain := strings.Repeat("a", 73)
	hashed, err := hashPassword(plain)
	if !errors.Is(err, errPasswordTooLong) {
		t.Fatalf("got err %v, want errPasswordTooLong", err)
	}
	if hashed != "" {
		t.Fatalf("hash must be empty on error, got %q", hashed)
	}
}

func TestHashPasswordAt72Bytes(t *testing.T) {
	// 한글 24자 = 72바이트, bcrypt 상한 안쪽
	if _, err := hashPassword(strings.Repeat("가", 24)); err != nil {
		t.Fatalf("72 bytes should be accepted: %v", err)
	}
	// 한글 25자 = 75바이트
	if _, err := hashPassword(strings.Repeat("가", 25)); !errors.Is(err, errPasswordTooLong) {
		t.Fatalf("75 bytes should be rejected, got %v", err)
	}
}
