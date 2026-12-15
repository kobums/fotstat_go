package models

import "testing"

func TestIsReservedEmail(t *testing.T) {
	tests := []struct {
		email string
		want  bool
	}{
		{"guest:1b2c", true},
		{"apple:001234.abcd", true},
		{"APPLE:001234.abcd", true}, // u_email 은 대소문자를 가리지 않으므로 막아야 한다
		{"Guest:1b2c", true},
		{"  apple:x", true},
		{"user@example.com", false},
		{"apple@example.com", false},
		{"guest@example.com", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := IsReservedEmail(tt.email); got != tt.want {
			t.Errorf("IsReservedEmail(%q) = %v, want %v", tt.email, got, tt.want)
		}
	}
}
