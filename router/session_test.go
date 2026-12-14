package router

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"

	"fotstat/global/config"
	"fotstat/global/jwt"
	"fotstat/models"
)

// DB 가 없으면(refresh 발급 실패) 로그인은 그대로 성공하고 refresh 키만 빠진다.
func TestIssueSessionWithoutRefresh(t *testing.T) {
	config.JwtSecret = "test-secret"

	user := &models.User{Id: 7, Email: "a@b.c", Name: "홍길동", Password: "hashed"}
	resp := issueSession(&models.Connection{}, user, "test")

	if resp["code"] != "ok" {
		t.Fatalf("code = %v, want ok", resp["code"])
	}
	if _, ok := resp["refresh"]; ok {
		t.Fatalf("refresh 가 비었는데 응답에 실렸다: %v", resp["refresh"])
	}
	if resp["user"] != user || user.Password != "" {
		t.Fatalf("user 는 같은 포인터이고 비밀번호가 지워져야 한다: %+v", resp["user"])
	}

	claims, err := jwt.Check("Bearer " + resp["token"].(string))
	if err != nil {
		t.Fatalf("token 검증 실패: %v", err)
	}
	if claims.User.Id != 7 || claims.User.Email != "a@b.c" || claims.User.Password != "" {
		t.Fatalf("token 의 사용자 = %+v", claims.User)
	}
}

func TestUnauthorizedAndCurrentUser(t *testing.T) {
	app := fiber.New()
	app.Get("/none", func(c *fiber.Ctx) error {
		if currentUser(c) != nil {
			t.Error("Locals 에 user 가 없으면 nil 이어야 한다")
		}
		return unauthorized(c)
	})
	app.Get("/some", func(c *fiber.Ctx) error {
		c.Locals("user", &models.User{Id: 3})
		if u := currentUser(c); u == nil || u.Id != 3 {
			t.Errorf("currentUser = %+v", u)
		}
		return c.JSON(fiber.Map{"code": "ok"})
	})

	res, err := app.Test(httptest.NewRequest("GET", "/none", nil))
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", res.StatusCode)
	}
	body, _ := io.ReadAll(res.Body)
	var got map[string]string
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got["code"] != "error" || got["message"] != "unauthorized" || len(got) != 2 {
		t.Fatalf("body = %s", body)
	}

	if _, err := app.Test(httptest.NewRequest("GET", "/some", nil)); err != nil {
		t.Fatal(err)
	}
}
