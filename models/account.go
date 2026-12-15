package models

import (
	"database/sql"
	"strings"
)

// 계정 종류는 user_tb 에 별도 컬럼 없이 u_email 접두사로 구분한다.
// 생성 모델(user.go)을 건드리지 않도록 손으로 쓴 이 파일에 모아 둔다.
const (
	// GuestEmailPrefix 는 게스트 계정(POST /api/guest) 이메일 접두사다.
	// 일반 가입·게스트 업그레이드에는 쓸 수 없다(IsValidAccountEmail 참고).
	GuestEmailPrefix = "guest:"
	// AppleEmailPrefix 는 Apple 이 이메일을 주지 않았을 때 쓰는 이메일 접두사다(뒤에 Apple sub).
	AppleEmailPrefix = "apple:"
)

// IsGuestEmail 은 게스트 계정 이메일인지 본다.
func IsGuestEmail(email string) bool {
	return strings.HasPrefix(email, GuestEmailPrefix)
}

// maxAccountEmailBytes 는 u_email(VARCHAR(255)) 길이다. 아래 형식은 ASCII 만 받으므로 바이트 수 = 글자 수다.
const maxAccountEmailBytes = 255

// IsValidAccountEmail 은 가입·게스트 업그레이드에 쓸 수 있는 이메일인지 본다. 앞뒤 공백은 뗀 뒤 넘긴다.
// ASCII 출력 문자만, '@' 가 정확히 하나(앞뒤에 글자가 있어야 함), ':' 없음.
//
// 서버가 만드는 계정 이메일(guest:<uuid>, apple:<sub>)은 ':' 가 있고 '@' 가 없어서 이 형식과 겹칠 수 없다.
// u_email 은 대소문자를 가리지 않는 정렬(_ci)이고, 이 정렬은 "àpple:"(악센트)·"ａpple:"(전각)·
// "apple："(전각 콜론)·앞에 붙은 폭 없는 공백까지 "apple:" 과 같게 본다. 그래서 접두사만 비교해서는
// 남의 Apple 계정 이메일을 먼저 차지하는 가입을 다 막을 수 없어 형식 자체를 좁힌다.
func IsValidAccountEmail(email string) bool {
	if email == "" || len(email) > maxAccountEmailBytes {
		return false
	}
	at := -1
	for i := 0; i < len(email); i++ {
		ch := email[i]
		if ch <= ' ' || ch > '~' || ch == ':' {
			return false
		}
		if ch == '@' {
			if at >= 0 {
				return false
			}
			at = i
		}
	}
	return at > 0 && at < len(email)-1
}

// UpgradeGuestAccount 는 게스트 계정을 일반 계정으로 바꾼다. 이메일·비밀번호·이름을 한 문장으로 바꿔
// "새 이메일 + 빈 비밀번호" 같은 중간 상태가 남지 않게 하고, DB 의 현재 이메일이 게스트일 때만 바꾼다.
// 업그레이드 뒤에도 유효한 옛 게스트 access 토큰으로 다시 불러도 아무 행도 바뀌지 않는다(false).
func UpgradeGuestAccount(conn *Connection, id int64, email, hashedPassword, name string) (bool, error) {
	if !conn.IsConnect() {
		return false, sql.ErrConnDone
	}
	res, err := conn.Exec(
		"UPDATE user_tb SET u_email = ?, u_password = ?, u_name = ? WHERE u_id = ? AND u_email LIKE ?",
		email, hashedPassword, name, id, GuestEmailPrefix+"%",
	)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

// FindUserByEmail 은 이메일이 같은 사용자를 돌려준다. 없으면 nil.
func FindUserByEmail(conn *Connection, email string) *User {
	return NewUserManager(conn).GetWhere([]interface{}{
		Where{Column: "email", Value: email, Compare: "="},
	})
}
