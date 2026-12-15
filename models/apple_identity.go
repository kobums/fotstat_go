package models

import "database/sql"

// Apple 로그인 사용자는 이메일이 아니라 Apple 이 주는 고정 ID(sub)로 찾는다(apple_identity_tb).
// 이메일로 찾으면 같은 이메일로 먼저 비밀번호 가입을 해 둔 사람이 그 Apple 로그인을 막거나 가로챌 수 있고,
// 사용자가 Apple ID 이메일을 바꾸면 계정을 잃는다. 생성 모델(user.go)을 건드리지 않도록 따로 둔다.
// 사용자를 지우면 ON DELETE CASCADE 로 함께 지워진다.

// FindUserByAppleSub 은 sub 가 연결된 사용자를 돌려준다. 없으면 (nil, nil).
// 표가 없는 등 조회에 실패하면 오류를 돌려준다(호출부는 예전처럼 이메일로만 찾는다).
func FindUserByAppleSub(conn *Connection, sub string) (*User, error) {
	if !conn.IsConnect() {
		return nil, sql.ErrConnDone
	}
	userId, err := scanInt64(conn, "SELECT ai_user FROM apple_identity_tb WHERE ai_sub = ?", sub)
	if err != nil || userId == 0 {
		return nil, err
	}
	return NewUserManager(conn).Get(userId), nil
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

// LinkAppleSub 은 사용자와 sub 를 연결한다. 이미 같은 연결이 있으면 아무 일도 하지 않는다.
func LinkAppleSub(conn *Connection, userId int64, sub string) error {
	if !conn.IsConnect() {
		return sql.ErrConnDone
	}
	_, err := conn.Exec("INSERT IGNORE INTO apple_identity_tb (ai_user, ai_sub) VALUES (?, ?)", userId, sub)
	return err
}

func scanInt64(conn *Connection, query string, params ...interface{}) (int64, error) {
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
