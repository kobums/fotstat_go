package models

import "strings"

// 계정 종류는 user_tb 에 별도 컬럼 없이 u_email 접두사로 구분한다.
// 생성 모델(user.go)을 건드리지 않도록 손으로 쓴 이 파일에 모아 둔다.
const (
	// GuestEmailPrefix 는 게스트 계정(POST /api/guest) 이메일 접두사다.
	// 일반 가입·이메일 변경에는 쓸 수 없는 예약 접두사다.
	GuestEmailPrefix = "guest:"
	// AppleEmailPrefix 는 Apple 이 이메일을 주지 않았을 때 쓰는 이메일 접두사다(뒤에 Apple sub).
	AppleEmailPrefix = "apple:"
)

// IsGuestEmail 은 게스트 계정 이메일인지 본다.
func IsGuestEmail(email string) bool {
	return strings.HasPrefix(email, GuestEmailPrefix)
}

// FindUserByEmail 은 이메일이 같은 사용자를 돌려준다. 없으면 nil.
func FindUserByEmail(conn *Connection, email string) *User {
	return NewUserManager(conn).GetWhere([]interface{}{
		Where{Column: "email", Value: email, Compare: "="},
	})
}
