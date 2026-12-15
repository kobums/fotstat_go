package models

import (
	"database/sql"
	"errors"

	"github.com/go-sql-driver/mysql"
)

// ErrAppleSubConflict 는 sub 가 다른 사용자와, 또는 사용자가 다른 sub 와 이미 연결돼 있어 연결하지 못했다는 뜻이다.
var ErrAppleSubConflict = errors.New("apple sub or user already linked elsewhere")

// IsMissingTable 은 표가 없다는 오류(MySQL 1146)인지 본다. apple_identity_tb 마이그레이션 전인지 가릴 때 쓴다.
func IsMissingTable(err error) bool {
	var myErr *mysql.MySQLError
	return errors.As(err, &myErr) && myErr.Number == 1146
}

// IsDuplicateKey 는 UNIQUE 충돌(MySQL 1062)인지 본다.
func IsDuplicateKey(err error) bool {
	return isDuplicateKey(err)
}

// Apple 로그인 사용자는 이메일이 아니라 Apple 이 주는 고정 ID(sub)로 찾는다(apple_identity_tb).
// 이메일로 찾으면 같은 이메일로 먼저 비밀번호 가입을 해 둔 사람이 그 Apple 로그인을 막거나 가로챌 수 있고,
// 사용자가 Apple ID 이메일을 바꾸면 계정을 잃는다. 생성 모델(user.go)을 건드리지 않도록 따로 둔다.
// 사용자를 지우면 ON DELETE CASCADE 로 함께 지워진다.

// FindUserByAppleSub 은 sub 가 연결된 사용자를 돌려준다. 없으면 (nil, nil).
// 조회에 실패하면 오류를 돌려준다. 호출부는 표가 없을 때(IsMissingTable)만 예전처럼 이메일로 찾고, 그 밖에는 실패로 끝낸다.
func FindUserByAppleSub(conn *Connection, sub string) (*User, error) {
	if !conn.IsConnect() {
		return nil, sql.ErrConnDone
	}
	userId, err := queryInt64(conn, "SELECT ai_user FROM apple_identity_tb WHERE ai_sub = ?", sub)
	if err != nil || userId == 0 {
		return nil, err
	}
	user := NewUserManager(conn).Get(userId)
	if user == nil {
		// 연결은 있는데 사용자를 못 읽었다(일시 오류). "연결 없음"으로 보고 이메일로 찾으면 엉뚱한 계정이 생기거나 열린다.
		return nil, errors.New("apple identity: linked user not found")
	}
	return user, nil
}

// AppleSubOfUser 는 사용자에게 연결된 sub 를 돌려준다. 없으면 "".
func AppleSubOfUser(conn *Connection, userId int64) (string, error) {
	if !conn.IsConnect() {
		return "", sql.ErrConnDone
	}
	rows, err := conn.Query("SELECT ai_sub FROM apple_identity_tb WHERE ai_user = ?", userId)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var sub string
	if rows.Next() {
		if err := rows.Scan(&sub); err != nil {
			return "", err
		}
	}
	return sub, rows.Err()
}

// LinkAppleSub 은 사용자와 sub 를 연결한다. 이미 같은 연결이 있으면 그대로 성공이다.
// sub 가 다른 사용자와, 또는 사용자가 다른 sub 와 이미 연결돼 있으면 ErrAppleSubConflict.
// (호출부는 실패하면 세션을 주지 않는다. 충돌을 삼키고 로그인시키면 다른 Apple ID 의 계정에 들어갈 수 있다.)
func LinkAppleSub(conn *Connection, userId int64, sub string) error {
	if !conn.IsConnect() {
		return sql.ErrConnDone
	}
	_, err := conn.Exec("INSERT INTO apple_identity_tb (ai_user, ai_sub) VALUES (?, ?)", userId, sub)
	if err == nil || !isDuplicateKey(err) {
		return err
	}
	linked, err := queryInt64(conn, "SELECT ai_user FROM apple_identity_tb WHERE ai_sub = ?", sub)
	if err != nil {
		return err
	}
	if linked != userId {
		return ErrAppleSubConflict
	}
	return nil
}

func queryInt64(conn *Connection, query string, params ...interface{}) (int64, error) {
	rows, err := conn.Query(query, params...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var v int64
	if rows.Next() {
		if err := rows.Scan(&v); err != nil {
			return 0, err
		}
	}
	return v, rows.Err()
}
