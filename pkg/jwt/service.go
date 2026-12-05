package jwt

import (
	"context"
	"crypto/rsa"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/fazanurfaizi/go-rest-template/pkg/config"
	jwtv5 "github.com/golang-jwt/jwt/v5"
)

type tokenService struct {
	cfg  Config
	keys *RotatableKeySet
}

var _ JWTService = (*tokenService)(nil)

func NewJWTServiceFromConfig(appCfg *config.Config, keys *RotatableKeySet) (JWTService, error) {
	if keys == nil {
		return nil, errors.New("jwt: key set is required")
	}

	cfg, err := resolveServiceConfig(appCfg)
	if err != nil {
		return nil, err
	}

	return &tokenService{cfg, keys}, nil
}

// GenerateToken implements [JWTService].
func (t *tokenService) GenerateToken(user *JWTDto) (string, error) {
	if user == nil || user.ID == 0 {
		return "", errors.New("jwt: invalid user payload")
	}

	kid, privateKey := t.keys.ActiveKey()
	if privateKey == nil {
		return "", errors.New("jwt: no active signing key")
	}

	now := time.Now().UTC()
	claims := &Claims{
		UserID: user.ID,
		Email:  user.Email,
		RegisteredClaims: jwtv5.RegisteredClaims{
			Subject:   fmt.Sprintf("%d", user.ID),
			Issuer:    t.cfg.Issuer,
			Audience:  jwtv5.ClaimStrings{t.cfg.Audience},
			IssuedAt:  jwtv5.NewNumericDate(now),
			NotBefore: jwtv5.NewNumericDate(now),
			ExpiresAt: jwtv5.NewNumericDate(now.Add(t.cfg.TTL)),
		},
	}

	token := jwtv5.NewWithClaims(jwtv5.SigningMethodRS256, claims)
	token.Header["kid"] = kid

	signed, err := token.SignedString(privateKey)
	if err != nil {
		return "", fmt.Errorf("jwt: sign token with kid %q: %w", kid, err)
	}

	return signed, nil
}

// ParseAndValidateRequest implements [JWTService].
func (t *tokenService) ParseAndValidateRequest(r *http.Request) (*Claims, error) {
	tokenString, err := ExtractBearerToken(r)
	if err != nil {
		return nil, err
	}
	return t.ParseAndValidateToken(tokenString)
}

// ParseAndValidateToken implements [JWTService].
func (t *tokenService) ParseAndValidateToken(tokenString string) (*Claims, error) {
	if strings.TrimSpace(tokenString) == "" {
		return nil, ErrInvalidToken
	}

	claims := &Claims{}
	parsed, err := jwtv5.ParseWithClaims(
		tokenString,
		claims,
		func(token *jwtv5.Token) (any, error) {
			if token.Method.Alg() != SigningAlgorithm {
				return nil, fmt.Errorf("%w: %s", ErrUnexpectedSigning, token.Header["alg"])
			}

			kid, ok := token.Header["kid"].(string)
			if !ok || kid == "" {
				return nil, ErrMissingKID
			}

			return t.keys.ResolveKey(context.Background(), kid, token.Method.Alg())
		},
		jwtv5.WithValidMethods([]string{SigningAlgorithm}),
		jwtv5.WithIssuer(t.cfg.Issuer),
		jwtv5.WithAudience(t.cfg.Audience),
		jwtv5.WithExpirationRequired(),
		jwtv5.WithLeeway(t.cfg.Leeway),
	)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidToken, err)
	}

	if !parsed.Valid || claims.UserID == 0 {
		return nil, ErrInvalidToken
	}

	return claims, nil
}

// Rotate installs a new signing key and keeps the previous one verifiable for
// the configured overlap window.
func (t *tokenService) Rotate(newKID string, privateKeyPEM []byte) error {
	return t.keys.Rotate(newKID, privateKeyPEM)
}

// RotateWithKey is the in-memory variant of Rotate.
func (t *tokenService) RotateWithKey(newKID string, privateKey *rsa.PrivateKey) error {
	return t.keys.RotateWithKey(newKID, privateKey)
}

// Retire removes a non-active key immediately.
func (t *tokenService) Retire(kid string) error {
	return t.keys.Retire(kid)
}

func resolveServiceConfig(appCfg *config.Config) (Config, error) {
	if appCfg == nil {
		return Config{}, errors.New("jwt: app config is required")
	}

	j := appCfg.JWT
	if j.Issuer == "" {
		return Config{}, errors.New("jwt: issuer is required")
	}
	if j.Audience == "" {
		return Config{}, errors.New("jwt: audience is required")
	}
	if j.TTL <= 0 {
		return Config{}, errors.New("jwt: ttl must be positive")
	}

	return Config{
		Issuer:   j.Issuer,
		Audience: j.Audience,
		TTL:      j.TTL,
		Leeway:   max(j.Leeway, 0),
	}, nil
}
