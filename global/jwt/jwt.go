package jwt

import (
	"errors"
	"fotstat/global/config"
	"fotstat/models"
	"time"

	"github.com/dgrijalva/jwt-go/v4"
	"golang.org/x/crypto/bcrypt"
)

type AuthTokenClaims struct {
	User               models.User `json:"user"`
	jwt.StandardClaims             // 표준 토큰 Claims
}

func secretCode() []byte {
	if config.JwtSecret == "" {
		panic("jwtSecret is not set in .env.yml")
	}
	return []byte(config.JwtSecret)
}

func Check(str string) (*AuthTokenClaims, error) {
	if len(str) < 7 || str[:7] != "Bearer " {
		err := errors.New("tokek is broken")
		return nil, err
	}

	token := str[7:]

	claims := AuthTokenClaims{}
	key := func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("Unexpected Signing Method")
		}
		return secretCode(), nil
	}

	_, err := jwt.ParseWithClaims(token, &claims, key)
	if err != nil {
		return nil, err
	}

	return &claims, nil
}

func MakeToken(item models.User) string {
	now := time.Now()
	at := AuthTokenClaims{
		User: item,
		StandardClaims: jwt.StandardClaims{
			IssuedAt:  jwt.At(now),
			ExpiresAt: jwt.At(now.Add(time.Hour * 24)),
		},
	}

	atoken := jwt.NewWithClaims(jwt.SigningMethodHS256, &at)
	signedAuthToken, _ := atoken.SignedString(secretCode())

	return signedAuthToken
}

func CheckPasswd(dbPasswd string, inputPasswd string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(dbPasswd), []byte(inputPasswd))
	return err == nil
}

// MaxPasswordBytes 는 bcrypt 가 받는 비밀번호 최대 길이(바이트)다. 한글은 24자까지다.
const MaxPasswordBytes = 72

// ErrPasswordTooLong 은 비밀번호가 MaxPasswordBytes 를 넘을 때 돌려준다.
var ErrPasswordTooLong = errors.New("password too long (max 72 bytes)")

// GeneratePasswd 는 비밀번호를 bcrypt 로 해시한다.
// 오류가 나면 호출부는 저장을 멈춰야 한다. 원문이 DB 에 들어가면 안 된다.
func GeneratePasswd(passwd string) (string, error) {
	if len(passwd) > MaxPasswordBytes {
		return "", ErrPasswordTooLong
	}
	hashedPasswd, err := bcrypt.GenerateFromPassword([]byte(passwd), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hashedPasswd), nil
}