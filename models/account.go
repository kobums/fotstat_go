package models

import (
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"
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

// MaxUserNameRunes 는 u_name(VARCHAR(100)) 길이다. 넘으면 DB 가 거절하므로 미리 막는다.
const MaxUserNameRunes = 100

// IsValidUserName 은 저장할 수 있는 이름인지 본다(앞뒤 공백은 뗀 뒤 넘긴다).
func IsValidUserName(name string) bool {
	return name != "" && utf8.RuneCountInString(name) <= MaxUserNameRunes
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

// ErrEmailInUse 는 바꾸려는 이메일을 다른 계정이 이미 쓰고 있을 때(UNIQUE 위반) 돌려준다.
var ErrEmailInUse = errors.New("email already in use")

// isDuplicateKey 는 UNIQUE 위반(MariaDB 1062)인지 본다. 이 오류 원문에는 중복된 값(이메일)이
// 들어 있어서 그대로 로그에 남기지 않으려고 따로 구분한다.
func isDuplicateKey(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == 1062
}

// UpgradeGuestAccount 는 게스트 계정을 일반 계정으로 바꾸고, 게스트 때 발급한 refresh token 을 지운다.
// 한 트랜잭션으로 처리해 "새 이메일 + 빈 비밀번호"나 "업그레이드됐는데 옛 게스트 refresh token 이 남음" 같은
// 중간 상태가 생기지 않게 한다. DB 의 현재 이메일이 게스트일 때만 바꾸므로, 업그레이드 뒤에도 유효한
// 옛 게스트 access 토큰으로 다시 불러도 아무것도 바뀌지 않는다(false). 이메일이 이미 쓰이고 있으면 ErrEmailInUse.
//
// email 은 IsValidAccountEmail 을 통과한 값이어야 한다. LIKE BINARY 로 대소문자까지 맞춰 게스트를 찾는다
// (_ci 정렬에서는 LIKE 가 "GUEST:" 에도 맞는다). 접두사에 '_'·'%' 가 들어가게 되면 이스케이프해야 한다.
func UpgradeGuestAccount(conn *Connection, id int64, email, hashedPassword, name string) (bool, error) {
	if !conn.IsConnect() {
		return false, sql.ErrConnDone
	}
	tx, err := conn.Conn.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback() // Commit 뒤에는 아무 일도 하지 않는다

	res, err := tx.Exec(
		"UPDATE user_tb SET u_email = ?, u_password = ?, u_name = ? WHERE u_id = ? AND u_email LIKE BINARY ?",
		email, hashedPassword, name, id, GuestEmailPrefix+"%",
	)
	if err != nil {
		if isDuplicateKey(err) {
			return false, ErrEmailInUse
		}
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if n != 1 {
		return false, nil
	}
	if _, err := tx.Exec("DELETE FROM refresh_token_tb WHERE rt_user = ?", id); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// FindUserByEmail 은 이메일이 같은 사용자를 돌려준다. 없으면 nil.
func FindUserByEmail(conn *Connection, email string) *User {
	return NewUserManager(conn).GetWhere([]interface{}{
		Where{Column: "email", Value: email, Compare: "="},
	})
}
