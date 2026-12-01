package jwt

import (
	"errors"
	"net/http"
	"strings"
	"time"

	jwtv5 "github.com/golang-jwt/jwt/v5"
)

var (
	ErrMissingAuthHeader = errors.New("jwt: missing or malformed authorization header")
	ErrInvalidToken      = errors.New("jwt: invalid token")
	ErrUnexpectedSigning = errors.New("jwt: unexpected signing method")
	ErrMissingKID        = errors.New("jwt: missing kid header")
	ErrUnknownKID        = errors.New("jwt: unknown kid")
)

// JWTService is the token API consumed by middleware and the auth service.
type JWTService interface {
	GenerateToken(user *JWTDto) (token string, err error)
	ParseAndValidateToken(token string) (*Claims, error)
	ParseAndValidateRequest(r *http.Request) (*Claims, error)
}

type JWTDto struct {
	ID    uint
	Email string
}

type Claims struct {
	UserID uint   `json:"uid"`
	Email  string `json:"email"`
	jwtv5.RegisteredClaims
}

type Config struct {
	Issuer   string
	Audience string
	TTL      time.Duration
	Leeway   time.Duration
}

func ExtractBearerToken(r *http.Request) (string, error) {
	if r == nil {
		return "", ErrMissingAuthHeader
	}

	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if header == "" {
		return "", ErrMissingAuthHeader
	}

	scheme, token, found := strings.Cut(header, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", ErrMissingAuthHeader
	}

	token = strings.TrimSpace(token)
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return "", ErrMissingAuthHeader
	}

	return token, nil
}
