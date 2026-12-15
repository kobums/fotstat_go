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

func TestPlanAppleLogin(t *testing.T) {
	appleAccount := &models.User{Id: 1, Email: "user@example.com"}
	passwordAccount := &models.User{Id: 2, Email: "user@example.com", Password: "$2a$10$hash"}
	tests := []struct {
		name        string
		existing    *models.User
		existingSub string
		createNew   bool
		want        appleLoginPlan
	}{
		{"이메일이 같은 계정 없음", nil, "", false, applePlanCreate},
		{"sub 가 없는 예전 Apple 계정", appleAccount, "", false, applePlanLinkExisting},
		{"같은 sub 가 연결된 Apple 계정", appleAccount, "sub-a", false, applePlanLinkExisting},
		{"다른 sub 가 연결된 Apple 계정", appleAccount, "sub-b", false, applePlanAskChoice},
		{"비밀번호 계정", passwordAccount, "", false, applePlanAskChoice},
		{"비밀번호 계정 + 새 계정 선택", passwordAccount, "", true, applePlanCreateSeparate},
		{"다른 sub 계정 + 새 계정 선택", appleAccount, "sub-b", true, applePlanCreateSeparate},
		{"계정 없음 + 새 계정 선택", nil, "", true, applePlanCreate},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := planAppleLogin(tt.existing, tt.existingSub, "sub-a", tt.createNew); got != tt.want {
				t.Fatalf("plan = %v, want %v", got, tt.want)
			}
		})
	}
}
