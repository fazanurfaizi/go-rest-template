package jwt

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"strings"
	"testing"
	"time"

	"github.com/fazanurfaizi/go-rest-template/pkg/config"
	jwtv5 "github.com/golang-jwt/jwt/v5"
)

func mustRSAKey(t *testing.T, bits int) *rsa.PrivateKey {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	return key
}

func mustRSAPEM(t *testing.T, key *rsa.PrivateKey) []byte {
	t.Helper()

	return pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(key),
	})
}

func validAppConfig() *config.Config {
	return &config.Config{
		JWT: config.JWTConfig{
			Issuer:   "https://issuer.test",
			Audience: "api.test",
			KeyID:    KID,
			TTL:      15 * time.Minute,
			Leeway:   30 * time.Second,
		},
	}
}

func baseVerifyClaims(cfg Config) *Claims {
	now := time.Now().UTC()

	return &Claims{
		UserID: 1,
		Email:  "user@example.test",
		RegisteredClaims: jwtv5.RegisteredClaims{
			Subject:   "1",
			Issuer:    cfg.Issuer,
			Audience:  jwtv5.ClaimStrings{cfg.Audience},
			IssuedAt:  jwtv5.NewNumericDate(now),
			NotBefore: jwtv5.NewNumericDate(now.Add(-time.Minute)),
			ExpiresAt: jwtv5.NewNumericDate(now.Add(time.Minute)),
		},
	}
}

func signVerifyToken(t *testing.T, svc *tokenService, claims *Claims, kid string) string {
	t.Helper()

	token := jwtv5.NewWithClaims(jwtv5.SigningMethodRS256, claims)
	if kid != "" {
		token.Header["kid"] = kid
	}

	_, key := svc.keys.ActiveKey()
	signed, err := token.SignedString(key)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}

func tamperVerifySignature(token string) string {
	idx := strings.LastIndex(token, ".")
	if idx < 0 || idx == len(token)-1 {
		return token + "A"
	}

	sig := token[idx+1:]
	last := sig[len(sig)-1]
	replacement := byte('A')
	if last == 'A' {
		replacement = 'B'
	}

	return token[:idx+1] + sig[:len(sig)-1] + string(replacement)
}
