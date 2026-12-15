package rest

import (
	"errors"
	"strings"
	"testing"

	"fotstat/global/jwt"
	"fotstat/models"

	"github.com/gofiber/fiber/v2"
	"github.com/valyala/fasthttp"
)

func TestHashPassword(t *testing.T) {
	hashed, err := hashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasPrefix(hashed, "$2") {
		t.Fatalf("not a bcrypt hash: %q", hashed)
	}
	if !jwt.CheckPasswd(hashed, "correct horse battery staple") {
		t.Fatal("hash does not verify")
	}
}

func TestHashPasswordByteLimit(t *testing.T) {
	tests := []struct {
		name    string
		plain   string
		wantErr error
	}{
		{"72바이트 영문", strings.Repeat("a", 72), nil},
		{"73바이트 영문", strings.Repeat("a", 73), jwt.ErrPasswordTooLong},
		{"한글 24자 = 72바이트", strings.Repeat("가", 24), nil},
		{"한글 25자 = 75바이트", strings.Repeat("가", 25), jwt.ErrPasswordTooLong},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hashed, err := hashPassword(tt.plain)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("got err %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil && hashed != "" {
				t.Fatalf("hash must be empty on error, got %q", hashed)
			}
		})
	}
}

// prepareSignup 은 비밀번호를 이메일 DB 조회보다 먼저 검사하므로 DB 없이 거절을 확인할 수 있다.
// 거절할 때 원문 비밀번호가 다른 값으로 바뀌지 않았는지(= 저장할 값을 만들지 않았는지)도 본다.
func TestPrepareSignupRejectsBadPassword(t *testing.T) {
	tests := []struct {
		name     string
		password string
		wantErr  error
	}{
		{"빈 비밀번호", "", errPasswordRequired},
		{"73바이트", strings.Repeat("a", 73), jwt.ErrPasswordTooLong},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item := &models.UserUpdate{Id: 7, Email: " a@example.com ", Password: tt.password}
			err := prepareSignup(&UserController{}, item)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("got err %v, want %v", err, tt.wantErr)
			}
			if item.Password != tt.password {
				t.Fatalf("password changed on rejection: %q", item.Password)
			}
			if item.Id != 0 {
				t.Fatalf("id must be cleared, got %d", item.Id)
			}
		})
	}
}

// PUT /api/user 는 비밀번호를 바꾸지 않는다. DB 에 닿기 전에 거절해야 한다(이 테스트에는 DB 가 없다).
func TestUserUpdateRejectsPasswordChange(t *testing.T) {
	app := fiber.New()
	ctx := app.AcquireCtx(&fasthttp.RequestCtx{})
	defer app.ReleaseCtx(ctx)
	ctx.Locals("user", &models.User{Id: 7})

	c := &UserController{}
	c.Controller = *newTestController()
	c.Context = ctx
	c.Update(&models.UserUpdate{Id: 7, Password: "new-password"})

	if got := c.Result["message"]; got != errCredentialChange.Error() {
		t.Fatalf("message = %v, want %q", got, errCredentialChange.Error())
	}
	if c.Connection != nil {
		t.Fatal("must reject before opening a DB connection")
	}
}
