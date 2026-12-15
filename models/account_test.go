package models

import (
	"strings"
	"testing"
)

func TestIsValidAccountEmail(t *testing.T) {
	tests := []struct {
		email string
		want  bool
	}{
		{"user@example.com", true},
		{"first.last+tag@sub.example.co.kr", true},
		{"guest:0f1e2d3c", false},
		{"apple:001234.abcd", false},
		{"APPLE:001234.abcd", false},
		{"Guest:x@example.com", false},
		// _ci 정렬이 "apple:" 과 같게 보는 변형
		{"\u00e0pple:001234", false},      // àpple:
		{"\uff41pple:001234", false},      // 전각 a
		{"apple\uff1a001234", false},      // 전각 콜론
		{"\u200bapple:001234", false},     // 앞에 폭 없는 공백
		{"\u200buser@example.com", false}, // 폭 없는 공백은 일반 이메일에서도 받지 않는다
		{"us\u00e9r@example.com", false},  // ASCII 만
		{"a@b@example.com", false},
		{"@example.com", false},
		{"user@", false},
		{"user", false},
		{"user name@example.com", false},
		{"", false},
		{strings.Repeat("a", 244) + "@example.com", false}, // 256바이트
		{strings.Repeat("a", 243) + "@example.com", true},  // 255바이트
	}
	for _, tt := range tests {
		if got := IsValidAccountEmail(tt.email); got != tt.want {
			t.Errorf("IsValidAccountEmail(%q) = %v, want %v", tt.email, got, tt.want)
		}
	}
}
