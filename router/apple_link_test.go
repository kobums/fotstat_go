package router

import (
	"testing"

	"fotstat/models"
)

func TestAppleLinkAllowed(t *testing.T) {
	// Apple 로그인이 만든 계정은 비밀번호가 없다 → 다시 들어갈 수 있다.
	if !appleLinkAllowed(&models.User{Email: "user@example.com", Password: ""}) {
		t.Error("Apple-created account (no password) must be allowed")
	}
	// 비밀번호로 가입한 계정에는 Apple 로그인을 자동으로 붙이지 않는다(계정 선점 방지).
	if appleLinkAllowed(&models.User{Email: "user@example.com", Password: "$2a$10$abcdefghijklmnopqrstuv"}) {
		t.Error("password account must not be linked by Apple login")
	}
}
