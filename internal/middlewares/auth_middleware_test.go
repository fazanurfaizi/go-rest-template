package middlewares

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fazanurfaizi/go-rest-template/pkg/config"
	"github.com/fazanurfaizi/go-rest-template/pkg/jwt"
	"github.com/fazanurfaizi/go-rest-template/pkg/logger"
	"github.com/gin-gonic/gin"
	jwtv5 "github.com/golang-jwt/jwt/v5"
)

const middlewareTestKID = "kid-middleware"

func mustMiddlewareRSAKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	return key
}

func middlewarePEM(t *testing.T, key *rsa.PrivateKey) []byte {
	t.Helper()

	return pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(key),
	})
}

func newMiddlewareJWT(t *testing.T) (jwt.JWTService, *rsa.PrivateKey) {
	t.Helper()

	key := mustMiddlewareRSAKey(t)
	keys, err := jwt.NewRotatableKeySet(jwt.KeySetConfig{
		InitialKID:           middlewareTestKID,
		InitialPrivateKeyPEM: middlewarePEM(t, key),
		Overlap:              time.Minute,
	})
	if err != nil {
		t.Fatalf("new key set: %v", err)
	}

	appCfg := &config.Config{JWT: config.JWTConfig{
		Issuer:   "https://issuer.test",
		Audience: "api.test",
		TTL:      15 * time.Minute,
		Leeway:   30 * time.Second,
	}}

	svc, err := jwt.NewJWTServiceFromConfig(appCfg, keys)
	if err != nil {
		t.Fatalf("new jwt service: %v", err)
	}
	return svc, key
}

func middlewareClaims() *jwt.Claims {
	now := time.Now().UTC()

	return &jwt.Claims{
		UserID: 1,
		Email:  "user@example.test",
		RegisteredClaims: jwtv5.RegisteredClaims{
			Subject:   "1",
			Issuer:    "https://issuer.test",
			Audience:  jwtv5.ClaimStrings{"api.test"},
			IssuedAt:  jwtv5.NewNumericDate(now),
			NotBefore: jwtv5.NewNumericDate(now.Add(-time.Minute)),
			ExpiresAt: jwtv5.NewNumericDate(now.Add(time.Minute)),
		},
	}
}

func signMiddlewareClaims(t *testing.T, key *rsa.PrivateKey, claims *jwt.Claims, kid string) string {
	t.Helper()

	token := jwtv5.NewWithClaims(jwtv5.SigningMethodRS256, claims)
	if kid != "" {
		token.Header["kid"] = kid
	}

	signed, err := token.SignedString(key)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}

func tamperMiddlewareToken(token string) string {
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

func runAuthMiddleware(t *testing.T, m *AuthMiddleware, header string) *httptest.ResponseRecorder {
	t.Helper()

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/protected", m.Handle(), func(ctx *gin.Context) {
		principal, ok := GetPrincipal(ctx)
		if !ok {
			ctx.JSON(http.StatusInternalServerError, gin.H{"error": "no principal"})
			return
		}
		ctx.JSON(http.StatusOK, gin.H{"uid": principal.UserID, "email": principal.Email})
	})

	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	if header != "" {
		req.Header.Set("Authorization", header)
	}

	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	return w
}

func TestAuthMiddlewareAcceptsValidToken(t *testing.T) {
	svc, _ := newMiddlewareJWT(t)
	m := NewAuthMiddleware(&config.Config{}, logger.GetLogger(), svc)

	token, err := svc.GenerateToken(&jwt.JWTDto{ID: 42, Email: "user@example.test"})
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}

	w := runAuthMiddleware(t, m, "Bearer "+token)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"uid":42`) {
		t.Fatalf("principal not set: %s", w.Body.String())
	}
}

func TestAuthMiddlewareRejectsInvalidTokens(t *testing.T) {
	svc, key := newMiddlewareJWT(t)
	m := NewAuthMiddleware(&config.Config{}, logger.GetLogger(), svc)

	valid, err := svc.GenerateToken(&jwt.JWTDto{ID: 7, Email: "user@example.test"})
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}

	expired := middlewareClaims()
	expired.ExpiresAt = jwtv5.NewNumericDate(time.Now().Add(-time.Hour))

	wrongAudience := middlewareClaims()
	wrongAudience.Audience = jwtv5.ClaimStrings{"other-api"}

	noneToken := jwtv5.NewWithClaims(jwtv5.SigningMethodNone, middlewareClaims())
	noneToken.Header["kid"] = middlewareTestKID
	noneSigned, err := noneToken.SignedString(jwtv5.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("sign none token: %v", err)
	}

	tests := []struct {
		name   string
		header string
	}{
		{name: "missing header", header: ""},
		{name: "wrong scheme", header: "Token " + valid},
		{name: "tampered signature", header: "Bearer " + tamperMiddlewareToken(valid)},
		{name: "expired", header: "Bearer " + signMiddlewareClaims(t, key, expired, middlewareTestKID)},
		{name: "wrong audience", header: "Bearer " + signMiddlewareClaims(t, key, wrongAudience, middlewareTestKID)},
		{name: "missing kid", header: "Bearer " + signMiddlewareClaims(t, key, middlewareClaims(), "")},
		{name: "alg none", header: "Bearer " + noneSigned},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			w := runAuthMiddleware(t, m, tt.header)
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", w.Code)
			}
		})
	}
}

func TestAuthMiddlewareRejectsNilService(t *testing.T) {
	m := NewAuthMiddleware(&config.Config{}, logger.GetLogger(), nil)

	w := runAuthMiddleware(t, m, "Bearer anything")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
}
