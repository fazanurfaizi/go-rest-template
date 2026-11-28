package jwt

import (
	"crypto/rsa"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/fazanurfaizi/go-rest-template/pkg/config"
	jwtv5 "github.com/golang-jwt/jwt/v5"
)

var (
	ErrMissingAuthHeader = errors.New("missing or malformed authorization header")
	ErrInvalidToken      = errors.New("invalid token")
	ErrUnexpectedSigning = errors.New("unexpected signing method")
)

type JWTService interface {
	GenerateToken(user *JWTDto) (token string, err error)
	ParseAndValidateToken(tokenString string) (*Claims, error)
	ParseAndValidateRequest(r *http.Request) (*Claims, error)
}

type Claims struct {
	UserID uint   `json:"uid"`
	Email  string `json:"email"`
	jwtv5.RegisteredClaims
}

type JWTDto struct {
	ID    uint
	Email string
}

type Config struct {
	Issuer   string
	Audience string
	TTL      time.Duration
	Leeway   time.Duration
}

type jwtService struct {
	cfg        Config
	privateKey *rsa.PrivateKey
	publicKey  *rsa.PublicKey
}

func NewJWTService(
	appCfg *config.Config,
	privateKeyPEM []byte,
	publicKeyPEM []byte,
) (JWTService, error) {
	privKey, err := jwtv5.ParseRSAPrivateKeyFromPEM(privateKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("parse rsa private key: %w", err)
	}

	pubKey, err := jwtv5.ParseRSAPublicKeyFromPEM(publicKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("parse rsa public key: %w", err)
	}

	issuer := "https://auth.example.local"
	audience := appCfg.Server.AppName
	if appCfg != nil && appCfg.Session.Name != "" {
		issuer = appCfg.Session.Name
	}

	return &jwtService{
		cfg: Config{
			Issuer:   issuer,
			Audience: audience,
			TTL:      15 * time.Minute,
			Leeway:   30 * time.Minute,
		},
		privateKey: privKey,
		publicKey:  pubKey,
	}, nil
}

// GenerateToken implements [JWTService].
func (j *jwtService) GenerateToken(user *JWTDto) (string, error) {
	if user == nil || user.ID == 0 {
		return "", errors.New("invalid user payload for token generation")
	}

	now := time.Now().UTC()
	claims := &Claims{
		UserID: user.ID,
		Email:  user.Email,
		RegisteredClaims: jwtv5.RegisteredClaims{
			Subject:   fmt.Sprintf("%d", user.ID),
			Issuer:    j.cfg.Issuer,
			Audience:  jwtv5.ClaimStrings{j.cfg.Audience},
			IssuedAt:  jwtv5.NewNumericDate(now),
			NotBefore: jwtv5.NewNumericDate(now),
			ExpiresAt: jwtv5.NewNumericDate(now.Add(j.cfg.TTL)),
		},
	}

	token := jwtv5.NewWithClaims(jwtv5.SigningMethodRS256, claims)
	signed, err := token.SignedString(j.privateKey)
	if err != nil {
		return "", fmt.Errorf("sign jwt: %w", err)
	}
	return signed, nil
}

// ParseAndValidateRequest implements [JWTService].
func (j *jwtService) ParseAndValidateRequest(r *http.Request) (*Claims, error) {
	tokenString, err := ExtractBearerToken(r)
	if err != nil {
		return nil, err
	}
	return j.ParseAndValidateToken(tokenString)
}

// ParseAndValidateToken implements [JWTService].
func (j *jwtService) ParseAndValidateToken(tokenString string) (*Claims, error) {
	if strings.TrimSpace(tokenString) == "" {
		return nil, ErrInvalidToken
	}

	claims := &Claims{}
	parsed, err := jwtv5.ParseWithClaims(
		tokenString,
		claims,
		func(t *jwtv5.Token) (any, error) {
			if _, ok := t.Method.(*jwtv5.SigningMethodRSA); !ok {
				return nil, fmt.Errorf("%w: %v", ErrUnexpectedSigning, t.Header["alg"])
			}
			return j.publicKey, nil
		},
		jwtv5.WithValidMethods([]string{jwtv5.SigningMethodRS256.Alg()}),
		jwtv5.WithIssuer(j.cfg.Issuer),
		jwtv5.WithAudience(j.cfg.Audience),
		jwtv5.WithExpirationRequired(),
		jwtv5.WithLeeway(j.cfg.Leeway),
	)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}

	if !parsed.Valid || claims.UserID == 0 {
		return nil, ErrInvalidToken
	}

	return claims, nil
}

// Extract bearer token from request Authorization header
func ExtractBearerToken(r *http.Request) (string, error) {
	if r == nil {
		return "", ErrMissingAuthHeader
	}

	rawHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if rawHeader == "" {
		return "", ErrMissingAuthHeader
	}

	scheme, token, found := strings.Cut(rawHeader, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", ErrMissingAuthHeader
	}

	token = strings.TrimSpace(token)
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return "", ErrMissingAuthHeader
	}

	return token, nil
}
