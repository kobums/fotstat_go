package router

import (
	"github.com/gofiber/fiber/v2"

	"fotstat/global/jwt"
	"fotstat/global/log"
	"fotstat/models"
)

// 새로 만드는 계정의 기본 이름.
const (
	guestUserName   = "게스트"
	appleUserName   = "Apple 사용자" // Apple 이 이름을 주지 않았을 때. 다음 로그인에서 실제 이름으로 채운다.
	defaultUserName = "사용자"       // 게스트 → 정식 가입 시 이름을 비워 보냈을 때
)

// issueSession 은 로그인 성공 응답 본문을 만든다: access JWT 와, 발급에 성공했으면
// 오래 가는 refresh token. refresh 발급 실패는 logMsg 로 로그만 남기고 로그인은
// 막지 않는다. 빈 refresh 는 클라이언트가 쓸모없는 토큰으로 저장하므로 싣지 않는다.
// 이메일 로그인·게스트·Apple 로그인·게스트 업그레이드가 같은 모양을 쓴다.
func issueSession(conn *models.Connection, user *models.User, logMsg string) fiber.Map {
	user.Password = ""
	token := jwt.MakeToken(*user)

	resp := fiber.Map{
		"code":  "ok",
		"token": token,
		"user":  user,
	}

	refresh, err := models.CreateRefreshToken(conn, user.Id)
	if err != nil {
		log.Error().Str("error", err.Error()).Msg(logMsg)
	}
	if refresh != "" {
		resp["refresh"] = refresh
	}
	return resp
}

// currentUser 는 JwtAuthRequired 가 넣어 둔 요청 사용자. 없으면 nil.
func currentUser(c *fiber.Ctx) *models.User {
	user, _ := c.Locals("user").(*models.User)
	return user
}

// unauthorized 는 인증이 없거나 깨졌을 때의 401 응답.
func unauthorized(c *fiber.Ctx) error {
	return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
		"code":    "error",
		"message": "unauthorized",
	})
}
