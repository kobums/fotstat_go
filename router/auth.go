package router

import (
	"fotstat/global/jwt"
	"fotstat/global/log"
	"fotstat/models"
	"net/url"
	"strings"

	"github.com/gofiber/fiber/v2"
)

var JwtAuthRequired = func(c *fiber.Ctx) error {
	if values := c.Get("Authorization"); len(values) > 0 {
		str := values

		claims, err := jwt.Check(str)
		if err == nil {
			user := (*claims).User
			user.Password = ""
			c.Locals("user", &user)
			return c.Next()
		}
	}

	path := c.Path()
	u, _ := url.Parse(path)

	if u.Path == "/api/jwt" {
		return c.Next()
	}

	// 비로그인 가입은 POST /api/user 만 허용한다 (예전 접두사 비교는 /api/user/batch,
	// /api/user/count 까지 무인증으로 열어 이메일 존재 여부 조회가 가능했다).
	if c.Method() == "POST" && u.Path == "/api/user" {
		return c.Next()
	}

	log.Info().Msg("Jwt header is broken")

	return unauthorized(c)
}

// jwtLoginBody 는 POST /api/jwt 본문. JSON 과 form(x-www-form-urlencoded,
// multipart) 모두 받는다.
type jwtLoginBody struct {
	Email    string `json:"email" form:"email"`
	Password string `json:"password" form:"password"`
}

// JwtLogin 은 POST /api/jwt 핸들러. 파싱 실패 시 에러 원문(본문 일부가 섞일 수 있음)을
// 로그나 응답에 싣지 않고 고정 메시지만 돌려준다.
func JwtLogin(c *fiber.Ctx) error {
	c.Set("Cache-Control", "no-store")
	var body jwtLoginBody
	if err := c.BodyParser(&body); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"code":    "error",
			"message": "invalid request body",
		})
	}
	return c.JSON(JwtAuth(c, body.Email, body.Password))
}

func JwtAuth(c *fiber.Ctx, email string, password string) map[string]interface{} {
	conn := models.NewConnection()
	defer conn.Close()

	// 가입·업그레이드가 앞뒤 공백을 떼고 저장하므로 로그인도 같게 뗀다. 공백을 떼지 않던 예전에
	// 공백이 붙은 채 저장된 계정도 있을 수 있어, 뗀 값으로 못 찾으면 입력 그대로 한 번 더 찾는다.
	trimmed := strings.TrimSpace(email)
	item := models.FindUserByEmail(conn, trimmed)
	if item == nil && trimmed != email {
		item = models.FindUserByEmail(conn, email)
	}
	if item == nil {
		return map[string]interface{}{
			"code":    "error",
			"message": "user not found",
		}
	}

	if !jwt.CheckPasswd(item.Password, password) {
		return map[string]interface{}{
			"code":    "error",
			"message": "wrong password",
		}
	}

	return issueSession(conn, item, "JwtAuth: create refresh token")
}
