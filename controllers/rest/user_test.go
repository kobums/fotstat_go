package rest

import (
	"errors"
	"strings"
	"testing"

	"fotstat/models"
)

func TestCheckUserUpdate(t *testing.T) {
	const current = "user@example.com"
	tests := []struct {
		name     string
		item     models.UserUpdate
		wantName string
		wantErr  error
	}{
		{"이름만", models.UserUpdate{Name: "  새 이름 "}, "새 이름", nil},
		{"같은 이메일", models.UserUpdate{Email: current, Name: "a"}, "a", nil},
		{"대소문자만 다른 이메일", models.UserUpdate{Email: "User@Example.com", Name: "a"}, "a", nil},
		{"앞뒤 공백이 붙은 같은 이메일", models.UserUpdate{Email: " user@example.com ", Name: "a"}, "a", nil},
		{"공백뿐인 이메일", models.UserUpdate{Email: "   ", Name: "a"}, "a", nil},
		{"비밀번호", models.UserUpdate{Password: "new-password", Name: "a"}, "", errCredentialChange},
		{"다른 이메일", models.UserUpdate{Email: "attacker@example.com", Name: "a"}, "", errCredentialChange},
		{"빈 이름", models.UserUpdate{Name: "  "}, "", errNameRequired},
		{"100자 이름", models.UserUpdate{Name: strings.Repeat("가", 100)}, strings.Repeat("가", 100), nil},
		{"101자 이름", models.UserUpdate{Name: strings.Repeat("가", 101)}, "", errNameTooLong},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name, err := checkUserUpdate(current, &tt.item)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if name != tt.wantName {
				t.Fatalf("name = %q, want %q", name, tt.wantName)
			}
		})
	}
}
