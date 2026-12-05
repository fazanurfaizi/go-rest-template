package jwt

import (
	"context"
	"crypto/rsa"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	jwtv5 "github.com/golang-jwt/jwt/v5"
)

func TestParseAndValidateToken(t *testing.T) {
	svc := newTestTokenService(t)

	raw, err := svc.GenerateToken(&JWTDto{
		ID:    42,
		Email: "user@example.test",
	})
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}

	claims, err := svc.ParseAndValidateToken(raw)
	if err != nil {
		t.Fatalf("parse token: %v", err)
	}
	if claims.UserID != 42 {
		t.Fatalf("uid = %d, want 42", claims.UserID)
	}
	if claims.Email != "user@example.test" {
		t.Fatalf("email = %q, want user@example.test", claims.Email)
	}
	if claims.Subject != "42" {
		t.Fatalf("sub = %q, want 42", claims.Subject)
	}
}

func TestParseAndValidateRequest(t *testing.T) {
	svc := newTestTokenService(t)

	raw, err := svc.GenerateToken(&JWTDto{ID: 7, Email: "req@example.test"})
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}

	req := httptest.NewRequest("GET", "/protected", nil)
	req.Header.Set("Authorization", "Bearer "+raw)

	claims, err := svc.ParseAndValidateRequest(req)
	if err != nil {
		t.Fatalf("parse request: %v", err)
	}
	if claims.UserID != 7 {
		t.Fatalf("uid = %d, want 7", claims.UserID)
	}
}

func TestParseAndValidateRequestRejectsMissingHeader(t *testing.T) {
	svc := newTestTokenService(t)

	req := httptest.NewRequest("GET", "/protected", nil)

	if _, err := svc.ParseAndValidateRequest(req); err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestParseAndValidateTokenRejects(t *testing.T) {
	svc := newTestTokenService(t)
	now := time.Now().UTC()

	expired := baseVerifyClaims(svc.cfg)
	expired.ExpiresAt = jwtv5.NewNumericDate(now.Add(-time.Hour))

	notYetValid := baseVerifyClaims(svc.cfg)
	notYetValid.NotBefore = jwtv5.NewNumericDate(now.Add(time.Hour))
	notYetValid.ExpiresAt = jwtv5.NewNumericDate(now.Add(2 * time.Hour))

	wrongIssuer := baseVerifyClaims(svc.cfg)
	wrongIssuer.Issuer = "https://wrong-issuer.test"

	wrongAudience := baseVerifyClaims(svc.cfg)
	wrongAudience.Audience = jwtv5.ClaimStrings{"wrong-audience"}

	missingExp := baseVerifyClaims(svc.cfg)
	missingExp.ExpiresAt = nil

	zeroUID := baseVerifyClaims(svc.cfg)
	zeroUID.UserID = 0

	valid, err := svc.GenerateToken(&JWTDto{ID: 1, Email: "user@example.test"})
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}

	noneToken := jwtv5.NewWithClaims(jwtv5.SigningMethodNone, baseVerifyClaims(svc.cfg))
	noneToken.Header["kid"] = "kid-test"
	noneSigned, err := noneToken.SignedString(jwtv5.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("sign none token: %v", err)
	}

	hsToken := jwtv5.NewWithClaims(jwtv5.SigningMethodHS256, baseVerifyClaims(svc.cfg))
	hsToken.Header["kid"] = "kid-test"
	hsSigned, err := hsToken.SignedString([]byte("shared-secret"))
	if err != nil {
		t.Fatalf("sign hs256 token: %v", err)
	}

	tests := []struct {
		name  string
		token string
	}{
		{name: "empty token", token: ""},
		{name: "expired", token: signVerifyToken(t, svc, expired, "kid-test")},
		{name: "not yet valid", token: signVerifyToken(t, svc, notYetValid, "kid-test")},
		{name: "wrong issuer", token: signVerifyToken(t, svc, wrongIssuer, "kid-test")},
		{name: "wrong audience", token: signVerifyToken(t, svc, wrongAudience, "kid-test")},
		{name: "missing exp", token: signVerifyToken(t, svc, missingExp, "kid-test")},
		{name: "zero uid", token: signVerifyToken(t, svc, zeroUID, "kid-test")},
		{name: "missing kid", token: signVerifyToken(t, svc, baseVerifyClaims(svc.cfg), "")},
		{name: "unknown kid", token: signVerifyToken(t, svc, baseVerifyClaims(svc.cfg), "kid-unknown")},
		{name: "tampered signature", token: tamperVerifySignature(valid)},
		{name: "alg none", token: noneSigned},
		{name: "hs256 confusion", token: hsSigned},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			if claims, err := svc.ParseAndValidateToken(tt.token); err == nil {
				t.Fatalf("expected error, got claims %+v", claims)
			}
		})
	}
}

func TestRotatableKeySetResolveKey(t *testing.T) {
	svc := newTestTokenService(t)
	ctx := context.Background()

	if _, err := svc.keys.ResolveKey(ctx, "", SigningAlgorithm); !errors.Is(err, ErrMissingKID) {
		t.Fatalf("empty kid error = %v, want %v", err, ErrMissingKID)
	}

	if _, err := svc.keys.ResolveKey(ctx, "kid-test", "HS256"); !errors.Is(err, ErrUnexpectedSigning) {
		t.Fatalf("wrong alg error = %v, want %v", err, ErrUnexpectedSigning)
	}

	if _, err := svc.keys.ResolveKey(ctx, "kid-unknown", SigningAlgorithm); !errors.Is(err, ErrUnknownKID) {
		t.Fatalf("unknown kid error = %v, want %v", err, ErrUnknownKID)
	}

	key, err := svc.keys.ResolveKey(ctx, "kid-test", SigningAlgorithm)
	if err != nil {
		t.Fatalf("resolve existing kid: %v", err)
	}

	pub, ok := key.(*rsa.PublicKey)
	if !ok || pub == nil {
		t.Fatalf("resolved key type = %T, want *rsa.PublicKey", key)
	}
}
