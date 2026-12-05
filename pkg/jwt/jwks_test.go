package jwt

import (
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/fazanurfaizi/go-rest-template/pkg/config"
	jwtv5 "github.com/golang-jwt/jwt/v5"
)

func jwkToPublicKey(t *testing.T, jwk JWK) *rsa.PublicKey {
	t.Helper()

	nBytes, err := base64.RawURLEncoding.DecodeString(jwk.N)
	if err != nil {
		t.Fatalf("decode modulus: %v", err)
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(jwk.E)
	if err != nil {
		t.Fatalf("decode exponent: %v", err)
	}

	e := 0
	for _, b := range eBytes {
		e = e<<8 | int(b)
	}

	return &rsa.PublicKey{
		N: new(big.Int).SetBytes(nBytes),
		E: e,
	}
}

func TestJWKSContainsOnlyPublicMaterial(t *testing.T) {
	svc := newTestTokenService(t)

	doc, err := svc.keys.JWKS()
	if err != nil {
		t.Fatalf("build jwks: %v", err)
	}
	if len(doc.Keys) != 1 {
		t.Fatalf("keys = %d, want 1", len(doc.Keys))
	}

	jwk := doc.Keys[0]
	if jwk.Kty != "RSA" {
		t.Fatalf("kty = %q, want RSA", jwk.Kty)
	}
	if jwk.Kid != KID {
		t.Fatalf("kid = %q, want %q", jwk.Kid, KID)
	}
	if jwk.Use != "sig" {
		t.Fatalf("use = %q, want sig", jwk.Use)
	}
	if jwk.Alg != SigningAlgorithm {
		t.Fatalf("alg = %q, want %q", jwk.Alg, SigningAlgorithm)
	}

	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal jwks: %v", err)
	}

	var raw struct {
		Keys []map[string]json.RawMessage `json:"keys"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("unmarshal jwks: %v", err)
	}

	privateFields := []string{"d", "p", "q", "dp", "dq", "qi"}
	for _, key := range raw.Keys {
		for _, field := range privateFields {
			if _, ok := key[field]; ok {
				t.Fatalf("jwks leaks private field %q", field)
			}
		}
	}
}

func TestJWKSVerifiesIssuedToken(t *testing.T) {
	svc := newTestTokenService(t)

	raw, err := svc.GenerateToken(&JWTDto{ID: 42, Email: "user@example.test"})
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}

	doc, err := svc.keys.JWKS()
	if err != nil {
		t.Fatalf("build jwks: %v", err)
	}
	if len(doc.Keys) != 1 {
		t.Fatalf("keys = %d, want 1", len(doc.Keys))
	}

	pub := jwkToPublicKey(t, doc.Keys[0])

	_, err = jwtv5.ParseWithClaims(
		raw,
		&Claims{},
		func(token *jwtv5.Token) (any, error) {
			if got := token.Header["kid"]; got != doc.Keys[0].Kid {
				return nil, fmt.Errorf("kid = %v, want %s", got, doc.Keys[0].Kid)
			}
			return pub, nil
		},
		jwtv5.WithValidMethods([]string{SigningAlgorithm}),
	)
	if err != nil {
		t.Fatalf("verify token with published jwk: %v", err)
	}
}

func TestJWKSIncludesOverlapKeyAndSortsByKid(t *testing.T) {
	ks := newRotationKeySet(t, "kid-b", time.Hour, nil)

	if err := ks.RotateWithKey("kid-c", mustRSAKey(t, 2048)); err != nil {
		t.Fatalf("rotate kid-c: %v", err)
	}
	if err := ks.RotateWithKey("kid-a", mustRSAKey(t, 2048)); err != nil {
		t.Fatalf("rotate kid-a: %v", err)
	}

	doc, err := ks.JWKS()
	if err != nil {
		t.Fatalf("build jwks: %v", err)
	}

	want := []string{"kid-a", "kid-b", "kid-c"}
	if len(doc.Keys) != len(want) {
		t.Fatalf("keys = %d, want %d", len(doc.Keys), len(want))
	}
	for i, kid := range want {
		if doc.Keys[i].Kid != kid {
			t.Fatalf("keys[%d].kid = %q, want %q", i, doc.Keys[i].Kid, kid)
		}
	}
}

func TestJWKSExcludesRetiredKeys(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	ks := newRotationKeySet(t, "kid-old", time.Minute, clock.Now)

	if err := ks.RotateWithKey("kid-new", mustRSAKey(t, 2048)); err != nil {
		t.Fatalf("rotate: %v", err)
	}

	doc, err := ks.JWKS()
	if err != nil {
		t.Fatalf("build jwks: %v", err)
	}
	if len(doc.Keys) != 2 {
		t.Fatalf("keys before overlap end = %d, want 2", len(doc.Keys))
	}

	clock.Advance(time.Minute)

	doc, err = ks.JWKS()
	if err != nil {
		t.Fatalf("build jwks after overlap: %v", err)
	}
	if len(doc.Keys) != 1 {
		t.Fatalf("keys after overlap end = %d, want 1", len(doc.Keys))
	}
	if doc.Keys[0].Kid != "kid-new" {
		t.Fatalf("published kid = %q, want kid-new", doc.Keys[0].Kid)
	}
}

func TestJWKSCacheTTLFromConfig(t *testing.T) {
	tests := []struct {
		name    string
		cfg     *config.Config
		wantTTL time.Duration
		wantErr bool
	}{
		{
			name:    "valid",
			cfg:     &config.Config{JWT: config.JWTConfig{JWKSCacheTTL: 5 * time.Minute}},
			wantTTL: 5 * time.Minute,
		},
		{name: "nil config", cfg: nil, wantErr: true},
		{
			name:    "zero ttl",
			cfg:     &config.Config{JWT: config.JWTConfig{}},
			wantErr: true,
		},
		{
			name:    "negative ttl",
			cfg:     &config.Config{JWT: config.JWTConfig{JWKSCacheTTL: -time.Minute}},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			ttl, err := JWKSCacheTTLFromConfig(tt.cfg)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if ttl != tt.wantTTL {
				t.Fatalf("ttl = %s, want %s", ttl, tt.wantTTL)
			}
		})
	}
}
