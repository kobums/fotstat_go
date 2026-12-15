package router

import (
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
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
	Sub           string    `json:"sub"`
	Email         string    `json:"email"`
	EmailVerified appleBool `json:"email_verified"`
	gjwt.StandardClaims
}

// appleBool 은 Apple 이 문자열("true")이나 불리언(true)으로 보내는 값을 받는다.
type appleBool bool

func (b *appleBool) UnmarshalJSON(data []byte) error {
	switch string(data) {
	case `true`, `"true"`:
		*b = true
	default:
		*b = false
	}
	return nil
}

// appleBundleID is the audience (aud) value Apple sets in the identity token.
// It must match the app's Bundle ID (or Service ID for web sign-in).
const (
	appleBundleID = "com.gowoobro.fotstat"
	appleIssuer   = "https://appleid.apple.com"
)

// appleKeysURL 은 Apple 공개키 주소다(테스트에서 바꿔 끼운다).
var appleKeysURL = "https://appleid.apple.com/auth/keys"

const (
	// 공개키 목록을 다시 받는 주기. Apple 은 키를 가끔 바꾸므로 너무 길게 두지 않는다.
	appleKeysTTL = time.Hour
	// 모르는 kid 가 오면 키가 바뀐 것일 수 있어 바로 다시 받는다. 다만 엉터리 토큰으로
	// Apple 에 요청을 쏟아내지 않도록 이 간격 안에는 다시 받지 않는다.
	appleKeysMinRefetch = time.Minute
	appleKeysMaxBytes   = 1 << 20
)

// Apple 공개키 요청이 늦어도 로그인 요청이 끝없이 묶이지 않게 시간 제한을 둔다.
var appleHTTPClient = &http.Client{Timeout: 10 * time.Second}

// fetchAppleKeys 는 Apple 공개키 목록을 받는다. 테스트에서 바꿔 끼운다.
var fetchAppleKeys = func() (*appleJWKSet, error) {
	resp, err := appleHTTPClient.Get(appleKeysURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("apple keys: status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, appleKeysMaxBytes))
	if err != nil {
		return nil, err
	}
	var keySet appleJWKSet
	if err := json.Unmarshal(body, &keySet); err != nil {
		return nil, err
	}
	if len(keySet.Keys) == 0 {
		return nil, fmt.Errorf("apple keys: empty key set")
	}
	return &keySet, nil
}

// appleKeyStore 는 Apple 공개키를 캐시한다. 받는 동안 잠금을 쥐지 않아 다른 로그인이 기다리지 않고,
// 동시에 여러 요청이 받으려 하면 한 번만 받는다.
type appleKeyStore struct {
	mu          sync.Mutex
	keys        *appleJWKSet
	fetchedAt   time.Time     // 마지막으로 받기에 성공한 때
	attemptedAt time.Time     // 마지막으로 받기를 시도한 때(실패 포함)
	inflight    chan struct{} // 받는 중이면 닫힐 때까지 기다린다
	lastErr     error
}

var appleKeys = &appleKeyStore{}

// get 은 공개키 목록을 돌려준다. force 면 캐시가 살아 있어도(최소 간격이 지났으면) 다시 받는다.
// 다시 받기에 실패해도 이전 목록이 있으면 그것을 쓴다.
func (s *appleKeyStore) get(force bool) (*appleJWKSet, error) {
	s.mu.Lock()
	// 목록이 있으면 최소 간격 안에는 다시 받지 않는다(실패한 직후에도). 그 밖에는 만료됐거나 force 일 때만 받는다.
	// 목록이 아예 없으면(시작 직후 Apple 장애) 쓸 키가 없으므로 매번 다시 받는다(동시 요청은 한 번으로 합쳐진다).
	recentlyTried := time.Since(s.attemptedAt) < appleKeysMinRefetch
	expired := time.Since(s.fetchedAt) >= appleKeysTTL
	if s.keys != nil && (recentlyTried || (!force && !expired)) {
		keys := s.keys
		s.mu.Unlock()
		return keys, nil
	}
	if wait := s.inflight; wait != nil {
		// 다른 요청이 받는 중이다. 끝나면 그 결과(실패했으면 이전 목록)를 쓴다.
		s.mu.Unlock()
		<-wait
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.keys != nil {
			return s.keys, nil
		}
		return nil, s.lastErr
	}
	done := make(chan struct{})
	s.inflight = done
	s.attemptedAt = time.Now()
	s.mu.Unlock()

	keys, err := fetchAppleKeys()
	if err == nil && (keys == nil || len(keys.Keys) == 0) {
		err = errors.New("apple keys: empty key set")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.inflight = nil
	defer close(done)
	s.lastErr = err
	if err != nil {
		if s.keys != nil {
			log.Error().Str("error", err.Error()).Msg("Apple keys: refetch failed, using cached keys")
			return s.keys, nil
		}
		return nil, err
	}
	s.keys = keys
	s.fetchedAt = time.Now()
	return keys, nil
}

// publicKey 는 kid 에 맞는 공개키를 돌려준다. 캐시에 없으면 Apple 이 키를 바꾼 것일 수 있어 한 번 다시 받는다.
func (s *appleKeyStore) publicKey(kid string) (*rsa.PublicKey, error) {
	keys, err := s.get(false)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch Apple public keys: %w", err)
	}
	if key := findAppleKey(keys, kid); key != nil {
		return rsaPublicKey(*key)
	}
	keys, err = s.get(true)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch Apple public keys: %w", err)
	}
	if key := findAppleKey(keys, kid); key != nil {
		return rsaPublicKey(*key)
	}
	return nil, fmt.Errorf("matching key not found for kid: %s", kid)
}

func findAppleKey(keys *appleJWKSet, kid string) *appleJWK {
	for i := range keys.Keys {
		if keys.Keys[i].Kid == kid {
			return &keys.Keys[i]
		}
	}
	return nil
}

func rsaPublicKey(key appleJWK) (*rsa.PublicKey, error) {
	if key.Kty != "RSA" {
		return nil, fmt.Errorf("unexpected key type: %s", key.Kty)
	}
	nBytes, err := base64.RawURLEncoding.DecodeString(key.N)
	if err != nil {
		return nil, err
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(key.E)
	if err != nil {
		return nil, err
	}
	if len(eBytes) == 0 || len(eBytes) > 4 {
		return nil, fmt.Errorf("unexpected RSA exponent size: %d", len(eBytes))
	}
	return &rsa.PublicKey{
		N: new(big.Int).SetBytes(nBytes),
		E: int(new(big.Int).SetBytes(eBytes).Int64()),
	}, nil
}

// verifyAppleIdentity 는 AppleAuth 가 쓰는 토큰 검증이다(테스트에서 바꿔 끼운다).
var verifyAppleIdentity = verifyAppleToken

func verifyAppleToken(identityToken string) (*appleClaims, error) {
	token, err := gjwt.ParseWithClaims(identityToken, &appleClaims{}, func(token *gjwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*gjwt.SigningMethodRSA); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		kid, _ := token.Header["kid"].(string)
		return appleKeys.publicKey(kid)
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

// appleEmailInUseReason 은 Apple 이 준 이메일로 이미 비밀번호 계정이 있을 때 응답의 reason 이다.
// 앱은 이 값을 보고 "이메일로 로그인"과 "Apple로 새 계정 만들기" 중 고르게 한 뒤,
// 새 계정을 고르면 같은 토큰에 createNewAccount 를 붙여 다시 보낸다.
const appleEmailInUseReason = "email_in_use"

// appleLoginPlan 은 sub 로 계정을 찾지 못했을 때 할 일이다.
type appleLoginPlan int

const (
	applePlanCreate         appleLoginPlan = iota // Apple 이메일로 새 계정을 만든다
	applePlanLinkExisting                         // 이메일이 같은 Apple 계정에 sub 를 연결한다
	applePlanAskChoice                            // 이메일이 같은 다른 계정이 있다. 사용자에게 고르게 한다
	applePlanCreateSeparate                       // 사용자가 고른 대로 apple:<sub> 이메일로 새 계정을 만든다
)

// planAppleLogin 은 이메일이 같은 기존 계정(existing)과 그 계정에 연결된 sub(existingSub)를 보고 할 일을 정한다.
// 비밀번호가 있는 계정이나 다른 Apple ID 가 연결된 계정에는 자동으로 들어가지 않는다(계정 선점 방지).
// 그 이메일로 먼저 가입해 둔 사람 때문에 Apple 로그인이 막히지도 않도록 따로 새 계정을 만들 수 있게 한다.
func planAppleLogin(existing *models.User, existingSub, sub string, createNewAccount bool) appleLoginPlan {
	if existing == nil {
		return applePlanCreate
	}
	if appleLinkAllowed(existing) && (existingSub == "" || existingSub == sub) {
		return applePlanLinkExisting
	}
	if createNewAccount {
		return applePlanCreateSeparate
	}
	return applePlanAskChoice
}

func AppleAuth(c *fiber.Ctx) error {
	var body struct {
		IdentityToken     string `json:"identityToken"`
		AuthorizationCode string `json:"authorizationCode"`
		Name              string `json:"name"`
		CreateNewAccount  bool   `json:"createNewAccount"`
	}

	if err := c.BodyParser(&body); err != nil || body.IdentityToken == "" {
		return c.JSON(fiber.Map{"code": "error", "message": "identityToken required"})
	}
	body.Name = strings.TrimSpace(body.Name)

	claims, err := verifyAppleIdentity(body.IdentityToken)
	if err != nil {
		log.Error().Str("error", err.Error()).Msg("Apple auth")
		return c.JSON(fiber.Map{"code": "error", "message": "Apple 인증에 실패했습니다"})
	}
	if claims.Sub == "" {
		return c.JSON(fiber.Map{"code": "error", "message": "Apple 인증에 실패했습니다"})
	}
	sub := claims.Sub
	appleSubEmail := models.AppleEmailPrefix + sub

	// Apple 이 확인한 이메일만 계정을 찾거나 만드는 데 쓴다(관리형 Apple 계정은 확인되지 않은 이메일을 줄 수 있다).
	email := claims.Email
	if email == "" || !bool(claims.EmailVerified) {
		if email != "" {
			// 예전에 이 이메일로 만든 계정이 있었다면 사용자는 새 계정으로 갈라진다. 알아챌 수 있게 남긴다(이메일은 남기지 않음).
			log.Warn().Msg("Apple auth: email not verified, using apple:<sub> account")
		}
		email = appleSubEmail
	}

	conn := models.NewConnection()
	defer conn.Close()

	userManager := models.NewUserManager(conn)
	failed := func() error {
		return c.JSON(fiber.Map{"code": "error", "message": "Apple 로그인에 실패했습니다"})
	}

	// 1) Apple 고정 ID(sub)로 찾는다. 표가 아직 없을 때(마이그레이션 전)만 예전처럼 이메일로만 찾는다.
	//    그 밖의 조회 오류에서 이메일로 내려가면 다른 Apple ID 의 계정에 들어갈 수 있으므로 실패로 끝낸다.
	user, err := models.FindUserByAppleSub(conn, sub)
	identityReady := true
	if err != nil {
		if !models.IsMissingTable(err) {
			log.Error().Str("error", err.Error()).Msg("Apple auth: find by sub")
			return failed()
		}
		log.Warn().Msg("Apple auth: apple_identity_tb missing, falling back to email lookup (apply migration_014)")
		identityReady = false
	}

	if user == nil {
		existing := models.FindUserByEmail(conn, email)
		existingSub := ""
		if existing != nil && identityReady {
			if existingSub, err = models.AppleSubOfUser(conn, existing.Id); err != nil {
				log.Error().Str("error", err.Error()).Msg("Apple auth: sub of user")
				return failed()
			}
		}

		name := body.Name
		if name == "" {
			name = appleUserName
		}

		plan := planAppleLogin(existing, existingSub, sub, body.CreateNewAccount)
		if plan == applePlanLinkExisting && !strings.EqualFold(existing.Email, email) {
			// DB 비교(_ci)는 악센트·전각 등 다른 이메일도 같게 본다. 대소문자만 다른 같은 이메일일 때만 연결한다.
			plan = applePlanAskChoice
			if body.CreateNewAccount {
				plan = applePlanCreateSeparate
			}
		}

		switch plan {
		case applePlanLinkExisting:
			user = existing
			if existingSub == "" && identityReady {
				// 처음 sub 를 연결하는 예전 계정. 그 전에 발급된 우리 refresh token 을 모두 끊는다
				// (예전에는 게스트가 이메일을 바꿔 비밀번호 없는 "남의 이메일 계정"을 만들 수 있었다).
				if err := models.DeleteUserRefreshTokens(conn, user.Id); err != nil {
					log.Error().Str("error", err.Error()).Msg("Apple auth: revoke old refresh tokens")
					return failed()
				}
			}
		case applePlanAskChoice:
			// 선점 의심 계정을 찾을 수 있게 id 만 남긴다(이메일은 남기지 않는다).
			log.Warn().Int64("user", existing.Id).Msg("Apple auth: email belongs to another account")
			return c.JSON(fiber.Map{
				"code":    "error",
				"reason":  appleEmailInUseReason,
				"message": "이 이메일로 가입한 계정이 이미 있습니다. 그 계정으로 로그인하거나, Apple로 새 계정을 만들 수 있습니다",
			})
		case applePlanCreate:
			if user, err = createAppleUser(conn, userManager, email, name, sub, identityReady); err != nil {
				return c.JSON(fiber.Map{"code": "error", "message": "사용자 생성에 실패했습니다"})
			}
		case applePlanCreateSeparate:
			// 이메일이 겹치므로 apple:<sub> 로 만든다. 그 이메일의 계정이 이미 있으면 이 Apple ID 가 만든 것일 때만
			// (바이트까지 같은 이메일, 비밀번호 없음, 다른 sub 가 연결되지 않음) 그 계정에 들어간다.
			if other := models.FindUserByEmail(conn, appleSubEmail); other != nil {
				otherSub := ""
				if identityReady {
					if otherSub, err = models.AppleSubOfUser(conn, other.Id); err != nil {
						log.Error().Str("error", err.Error()).Msg("Apple auth: sub of user")
						return failed()
					}
				}
				if other.Email != appleSubEmail || !appleLinkAllowed(other) || (otherSub != "" && otherSub != sub) {
					log.Warn().Int64("user", other.Id).Msg("Apple auth: apple:<sub> account is not linkable")
					return failed()
				}
				if otherSub == "" && identityReady {
					// 처음 연결하는 계정이면 기존 계정 연결과 같이 그 전 refresh token 을 끊는다.
					if err := models.DeleteUserRefreshTokens(conn, other.Id); err != nil {
						log.Error().Str("error", err.Error()).Msg("Apple auth: revoke old refresh tokens")
						return failed()
					}
				}
				user = other
			} else if user, err = createAppleUser(conn, userManager, appleSubEmail, name, sub, identityReady); err != nil {
				return c.JSON(fiber.Map{"code": "error", "message": "사용자 생성에 실패했습니다"})
			}
		}

		// 연결에 실패하면(다른 sub·사용자와 충돌 포함) 세션을 주지 않는다.
		if identityReady {
			if err := models.LinkAppleSub(conn, user.Id, sub); err != nil {
				if errors.Is(err, models.ErrAppleSubConflict) {
					log.Warn().Int64("user", user.Id).Msg("Apple auth: link conflict")
				} else {
					log.Error().Str("error", err.Error()).Msg("Apple auth: link sub")
				}
				return failed()
			}
		}
	}

	// Apple only returns the real name on the first authorization. If we now
	// received a real name but the stored one is empty or the default
	// placeholder, backfill it onto the existing user.
	if body.Name != "" && (user.Name == "" || user.Name == appleUserName) && models.IsValidUserName(body.Name) {
		if err := userManager.UpdateName(body.Name, user.Id); err != nil {
			log.Error().Str("error", err.Error()).Msg("Apple auth: update name")
		} else {
			user.Name = body.Name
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

// createAppleUser 는 Apple 로그인으로 비밀번호 없는 계정을 만든다.
// 같은 Apple ID 의 첫 로그인이 동시에 들어와 이메일이 겹치면(1062), 먼저 만든 쪽이 연결한 계정을 sub 로 찾아 쓴다.
// 오류 원문에는 이메일이 들어 있어 로그에 남기지 않는다.
func createAppleUser(conn *models.Connection, userManager *models.UserManager, email, name, sub string, identityReady bool) (*models.User, error) {
	if !models.IsValidUserName(name) {
		name = appleUserName
	}
	if err := userManager.Insert(&models.UserUpdate{Email: email, Password: "", Name: name}); err != nil {
		if models.IsDuplicateKey(err) && identityReady {
			if user, findErr := models.FindUserByAppleSub(conn, sub); findErr == nil && user != nil {
				return user, nil
			}
		}
		log.Error().Bool("duplicate", models.IsDuplicateKey(err)).Msg("Apple auth: insert user failed")
		return nil, errors.New("insert user failed")
	}
	id := userManager.GetIdentity()
	if id == 0 {
		log.Error().Msg("Apple auth: no id for new user")
		return nil, errors.New("no id for new user")
	}
	return &models.User{Id: id, Email: email, Name: name}, nil
}

// appleLinkAllowed 는 Apple 로그인으로 이메일이 같은 기존 계정에 들어가도 되는지 본다.
// Apple 로그인이 만든 계정(비밀번호 없음)만 허용한다(그 계정에 다른 sub 가 연결돼 있지 않은지는 planAppleLogin 이 본다). 이메일 가입은 이메일 확인을 하지 않아서,
// 남의 이메일로 비밀번호 가입을 먼저 해 두면 나중에 그 사람이 Apple 로그인을 할 때 공격자가
// 만든 계정에 들어가게 된다(계정 선점). 비밀번호가 있는 계정은 이메일·비밀번호로만 로그인한다.
func appleLinkAllowed(user *models.User) bool {
	return user.Password == ""
}
