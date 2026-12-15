package models

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
)

func TestIsDuplicateKey(t *testing.T) {
	dup := &mysql.MySQLError{Number: 1062, Message: "Duplicate entry 'a@example.com' for key 'uq_user_email'"}
	if !isDuplicateKey(dup) {
		t.Error("1062 must be a duplicate key")
	}
	if !isDuplicateKey(fmt.Errorf("wrapped: %w", dup)) {
		t.Error("wrapped 1062 must be a duplicate key")
	}
	if isDuplicateKey(&mysql.MySQLError{Number: 1406}) {
		t.Error("1406 (data too long) is not a duplicate key")
	}
	if isDuplicateKey(errors.New("1062")) {
		t.Error("plain error is not a duplicate key")
	}
}

func TestIsValidUserName(t *testing.T) {
	if !IsValidUserName("홍길동") {
		t.Error("normal name must be valid")
	}
	if IsValidUserName("") {
		t.Error("empty name must be invalid")
	}
	if !IsValidUserName(strings.Repeat("가", MaxUserNameRunes)) {
		t.Error("100 runes must be valid")
	}
	if IsValidUserName(strings.Repeat("가", MaxUserNameRunes+1)) {
		t.Error("101 runes must be invalid")
	}
}
