package router

import (
	"strings"

	"fotstat/global/apple"
	"fotstat/global/config"
	"fotstat/global/jwt"
	"fotstat/global/log"
	"fotstat/models"

	"github.com/gofiber/fiber/v2"
)

// UpgradeAccount converts the authenticated guest account into a full account
// in place, keeping the same user id so all of the guest's data (teams,
// players, matches, records) is preserved. Only guest accounts may upgrade.
func UpgradeAccount(c *fiber.Ctx) error {
	user := currentUser(c)
	if user == nil {
		return unauthorized(c)
	}

	if !models.IsGuestEmail(user.Email) {
		return c.JSON(fiber.Map{"code": "error", "message": "이미 가입된 계정입니다"})
	}

	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Name     string `json:"name"`
	}
	if err := c.BodyParser(&body); err != nil {
		return c.JSON(fiber.Map{"code": "error", "message": "잘못된 요청입니다"})
	}

	body.Email = strings.TrimSpace(body.Email)
	if body.Email == "" || body.Password == "" {
		return c.JSON(fiber.Map{"code": "error", "message": "이메일과 비밀번호를 입력해주세요"})
	}
	if !models.IsValidAccountEmail(body.Email) {
		return c.JSON(fiber.Map{"code": "error", "message": "사용할 수 없는 이메일입니다"})
	}
	if len(body.Password) > jwt.MaxPasswordBytes {
		return c.JSON(fiber.Map{"code": "error", "message": "비밀번호는 72바이트(한글 24자)까지 쓸 수 있습니다"})
	}

	conn := models.NewConnection()
	defer conn.Close()

	// 게스트인지는 토큰이 아니라 DB 의 현재 이메일로 본다. 업그레이드 뒤에도 옛 게스트 access 토큰이
	// 만료 전까지 유효해서, 토큰만 보면 그 토큰으로 이메일·비밀번호를 다시 바꿀 수 있다.
	current := models.NewUserManager(conn).Get(user.Id)
	if current == nil || !models.IsGuestEmail(current.Email) {
		return c.JSON(fiber.Map{"code": "error", "message": "이미 가입된 계정입니다"})
	}

	// Reject if the email is already used by a different account.
	if existing := models.FindUserByEmail(conn, body.Email); existing != nil && existing.Id != user.Id {
		return c.JSON(fiber.Map{"code": "error", "message": "이미 사용 중인 이메일입니다"})
	}

	hashed, err := jwt.GeneratePasswd(body.Password)
	if err != nil {
		log.Error().Str("error", err.Error()).Msg("UpgradeAccount: hash password")
		return c.JSON(fiber.Map{"code": "error", "message": "가입에 실패했습니다"})
	}

	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = defaultUserName
	}

	upgraded, err := models.UpgradeGuestAccount(conn, user.Id, body.Email, hashed, name)
	if err != nil {
		log.Error().Str("error", err.Error()).Msg("UpgradeAccount: update user")
		return c.JSON(fiber.Map{"code": "error", "message": "가입에 실패했습니다"})
	}
	if !upgraded {
		// 위 확인과 이 UPDATE 사이에 다른 요청이 먼저 업그레이드했다.
		return c.JSON(fiber.Map{"code": "error", "message": "이미 가입된 계정입니다"})
	}

	updated := &models.User{Id: user.Id, Email: body.Email, Name: name}

	// Revoke any refresh tokens issued while this was a guest account, then mint
	// a fresh one for the upgraded session so old guest tokens can't be reused.
	if err := models.DeleteUserRefreshTokens(conn, updated.Id); err != nil {
		log.Error().Str("error", err.Error()).Msg("UpgradeAccount: revoke old refresh tokens")
	}

	// The JWT embeds the user's email/name, so re-issue it after the upgrade.
	return c.JSON(issueSession(conn, updated, "UpgradeAccount: create refresh token"))
}

// Logout revokes the authenticated user's refresh tokens server-side so a
// stolen or leaked token can no longer renew a session after sign-out. The
// client still discards its local copies; this severs the server end too.
func Logout(c *fiber.Ctx) error {
	user := currentUser(c)
	if user == nil {
		return unauthorized(c)
	}

	conn := models.NewConnection()
	defer conn.Close()

	if err := models.DeleteUserRefreshTokens(conn, user.Id); err != nil {
		log.Error().Str("error", err.Error()).Msg("Logout: revoke refresh tokens")
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"code": "error", "message": "로그아웃에 실패했습니다",
		})
	}

	return c.JSON(fiber.Map{"code": "ok"})
}

// DeleteAccount removes the authenticated user's account along with all
// data owned by them. Foreign keys are declared ON DELETE CASCADE, so deleting
// the user_tb row cascades to teams, players, matches, quarters and records.
func DeleteAccount(c *fiber.Ctx) error {
	user := currentUser(c)
	if user == nil {
		return unauthorized(c)
	}

	conn := models.NewConnection()
	defer conn.Close()

	// Revoke the Apple refresh token before deleting, so the Sign in with Apple
	// link is fully severed (App Store guideline 5.1.1(v)). Best-effort: a
	// revoke failure must not prevent the user from deleting their account.
	if config.AppleConfigured() {
		if refresh, err := models.GetAppleRefreshToken(conn, user.Id); err != nil {
			log.Error().Str("error", err.Error()).Msg("DeleteAccount: get refresh token")
		} else if refresh != "" {
			if err := apple.Revoke(refresh); err != nil {
				log.Error().Str("error", err.Error()).Msg("DeleteAccount: apple revoke")
			}
		}
	}

	userManager := models.NewUserManager(conn)
	if err := userManager.Delete(user.Id); err != nil {
		log.Error().Str("error", err.Error()).Msg("DeleteAccount")
		return c.JSON(fiber.Map{"code": "error", "message": "계정 삭제에 실패했습니다"})
	}

	return c.JSON(fiber.Map{"code": "ok"})
}
