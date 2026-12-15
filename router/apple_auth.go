package router

import (
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"sync"
	"time"

	gjwt "github.com/dgrijalva/jwt-go/v4"
	"github.com/gofiber/fiber/v2"

	"fotstat/global/apple"
	"fotstat/global/config"
	"fotstat/global/log"
	"fotstat/models"
)

type appleJWK struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
}

type appleJWKSet struct {
	Keys []appleJWK `json:"keys"`
}

type appleClaims struct {
	Sub   string `json:"sub"`
	Email string `json:"email"`
	gjwt.StandardClaims
}

// appleBundleID is the audience (aud) value Apple sets in the identity token.
// It must match the app's Bundle ID (or Service ID for web sign-in).
const (
	appleBundleID = "com.gowoobro.fotstat"
	appleIssuer   = "https://appleid.apple.com"
)

var (
	appleKeyCache   *appleJWKSet
	appleKeyCacheAt time.Time
	appleKeyCacheMu sync.Mutex
)

func getAppleKeys() (*appleJWKSet, error) {
	appleKeyCacheMu.Lock()
	defer appleKeyCacheMu.Unlock()

	if appleKeyCache != nil && time.Since(appleKeyCacheAt) < time.Hour {
		return appleKeyCache, nil
	}

	resp, err := http.Get("https://appleid.apple.com/auth/keys")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var keySet appleJWKSet
	if err := json.Unmarshal(body, &keySet); err != nil {
		return nil, err
	}

	appleKeyCache = &keySet
	appleKeyCacheAt = time.Now()
	return &keySet, nil
}

func verifyAppleToken(identityToken string) (*appleClaims, error) {
	keySet, err := getAppleKeys()
	if err != nil {
		return nil, fmt.Errorf("failed to fetch Apple public keys: %w", err)
	}

	token, err := gjwt.ParseWithClaims(identityToken, &appleClaims{}, func(token *gjwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*gjwt.SigningMethodRSA); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}

		kid, _ := token.Header["kid"].(string)

		for _, key := range keySet.Keys {
			if key.Kid == kid {
				nBytes, err := base64.RawURLEncoding.DecodeString(key.N)
				if err != nil {
					return nil, err
				}
				eBytes, err := base64.RawURLEncoding.DecodeString(key.E)
				if err != nil {
					return nil, err
				}
				return &rsa.PublicKey{
					N: new(big.Int).SetBytes(nBytes),
					E: int(new(big.Int).SetBytes(eBytes).Int64()),
				}, nil
			}
		}

		return nil, fmt.Errorf("matching key not found for kid: %s", kid)
	}, gjwt.WithAudience(appleBundleID), gjwt.WithIssuer(appleIssuer))

	if err != nil {
		return nil, err
	}

	claims, ok := token.Claims.(*appleClaims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid token")
	}

	return claims, nil
}

func AppleAuth(c *fiber.Ctx) error {
	var body struct {
		IdentityToken     string `json:"identityToken"`
		AuthorizationCode string `json:"authorizationCode"`
		Name              string `json:"name"`
	}

	if err := c.BodyParser(&body); err != nil || body.IdentityToken == "" {
		return c.JSON(fiber.Map{"code": "error", "message": "identityToken required"})
	}

	claims, err := verifyAppleToken(body.IdentityToken)
	if err != nil {
		log.Error().Str("error", err.Error()).Msg("Apple auth")
		return c.JSON(fiber.Map{"code": "error", "message": "Apple 인증에 실패했습니다"})
	}

	email := claims.Email
	if email == "" {
		email = models.AppleEmailPrefix + claims.Sub
	}

	conn := models.NewConnection()
	defer conn.Close()

	userManager := models.NewUserManager(conn)
	user := models.FindUserByEmail(conn, email)

	if user != nil && !appleLinkAllowed(user) {
		// 선점 의심 계정을 찾을 수 있게 id 만 남긴다(이메일은 남기지 않는다).
		log.Warn().Int64("user", user.Id).Msg("Apple auth: email belongs to a password account")
		return c.JSON(fiber.Map{"code": "error", "message": "이미 이메일로 가입된 계정입니다. 이메일과 비밀번호로 로그인해 주세요"})
	}

	if user != nil {
		// Apple only returns the real name on the first authorization. If we now
		// received a real name but the stored one is empty or the default
		// placeholder, backfill it onto the existing user.
		if body.Name != "" && (user.Name == "" || user.Name == appleUserName) {
			if err := userManager.UpdateName(body.Name, user.Id); err != nil {
				log.Error().Str("error", err.Error()).Msg("Apple auth: update name")
			} else {
				user.Name = body.Name
			}
		}
	} else {
		name := body.Name
		if name == "" {
			name = appleUserName
		}

		newUser := &models.UserUpdate{
			Email:    email,
			Password: "",
			Name:     name,
		}

		if err := userManager.Insert(newUser); err != nil {
			log.Error().Str("error", err.Error()).Msg("Apple auth: insert user")
			return c.JSON(fiber.Map{"code": "error", "message": "사용자 생성에 실패했습니다"})
		}

		id := userManager.GetIdentity()
		user = &models.User{
			Id:    id,
			Email: email,
			Name:  name,
		}
	}

	// Exchange the authorization code for a refresh token and store it so the
	// account can be revoked on deletion (required by App Store guideline
	// 5.1.1(v)). Best-effort: never block login if this fails or is unconfigured.
	if body.AuthorizationCode != "" && config.AppleConfigured() {
		if refresh, err := apple.ExchangeCode(body.AuthorizationCode); err != nil {
			log.Error().Str("error", err.Error()).Msg("Apple auth: code exchange")
		} else if err := models.SaveAppleRefreshToken(conn, user.Id, refresh); err != nil {
			log.Error().Str("error", err.Error()).Msg("Apple auth: save refresh token")
		}
	}

	// Our own long-lived refresh token (distinct from Apple's) lets the app
	// renew the access JWT without a fresh Sign in with Apple round-trip.
	return c.JSON(issueSession(conn, user, "Apple auth: create app refresh token"))
}

// appleLinkAllowed 는 Apple 로그인으로 이메일이 같은 기존 계정에 들어가도 되는지 본다.
// Apple 로그인이 만든 계정(비밀번호 없음)만 허용한다. 이메일 가입은 이메일 확인을 하지 않아서,
// 남의 이메일로 비밀번호 가입을 먼저 해 두면 나중에 그 사람이 Apple 로그인을 할 때 공격자가
// 만든 계정에 들어가게 된다(계정 선점). 비밀번호가 있는 계정은 이메일·비밀번호로만 로그인한다.
func appleLinkAllowed(user *models.User) bool {
	return user.Password == ""
}
