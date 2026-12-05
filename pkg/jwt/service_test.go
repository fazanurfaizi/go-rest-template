package jwt

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fazanurfaizi/go-rest-template/pkg/config"
	jwtv5 "github.com/golang-jwt/jwt/v5"
)

const KID = "kid-test"

func newTestTokenService(t *testing.T) *tokenService {
	t.Helper()

	key := mustRSAKey(t, 2048)

	ks, err := NewRotatableKeySet(KeySetConfig{
		InitialKID:           KID,
		InitialPrivateKeyPEM: mustRSAPEM(t, key),
	})
	if err != nil {
		t.Fatalf("new key set: %v", err)
	}

	svc, err := NewJWTServiceFromConfig(validAppConfig(), ks)
	if err != nil {
		t.Fatalf("new jwt service: %v", err)
	}

	ts, ok := svc.(*tokenService)
	if !ok {
		t.Fatalf("service type = %T, want *tokenService", svc)
	}
	return ts
}

func TestGenerateToken(t *testing.T) {
	svc := newTestTokenService(t)

	raw, err := svc.GenerateToken(&JWTDto{
		ID:    12,
		Email: "user@example.test",
	})
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	if raw == "" {
		t.Fatal("token is empty")
	}

	parsed, _, err := jwtv5.NewParser().ParseUnverified(raw, &Claims{})
	if err != nil {
		t.Fatalf("parse unverified: %v", err)
	}

	if got := parsed.Header["kid"]; got != KID {
		t.Fatalf("kid = %v, want %q", got, KID)
	}
	if got := parsed.Method.Alg(); got != "RS256" {
		t.Fatalf("alg = %q, want RS256", got)
	}

	claims, ok := parsed.Claims.(*Claims)
	if !ok {
		t.Fatalf("claims type = %T, want *Claims", parsed.Claims)
	}

	if claims.UserID != 12 {
		t.Fatalf("uid = %d, want 12", claims.UserID)
	}
	if claims.Email != "user@example.test" {
		t.Fatalf("email = %q, want user@example.test", claims.Email)
	}
	if claims.Subject != "12" {
		t.Fatalf("sub = %q, want 12", claims.Subject)
	}
	if claims.Issuer != "https://issuer.test" {
		t.Fatalf("iss = %q, want https://issuer.test", claims.Issuer)
	}
	if len(claims.Audience) != 1 || claims.Audience[0] != "api.test" {
		t.Fatalf("aud = %v, want [api.test]", claims.Audience)
	}
	if claims.ExpiresAt == nil {
		t.Fatal("exp is missing")
	}
	if claims.IssuedAt == nil {
		t.Fatal("iat is missing")
	}
	if claims.NotBefore == nil {
		t.Fatal("nbf is missing")
	}

	ttl := claims.ExpiresAt.Time.Sub(claims.IssuedAt.Time)
	if ttl != 15*time.Minute {
		t.Fatalf("ttl = %s, want 15m", ttl)
	}
}

func TestGenerateTokenSignatureIsValid(t *testing.T) {
	svc := newTestTokenService(t)

	raw, err := svc.GenerateToken(&JWTDto{
		ID:    7,
		Email: "signer@example.test",
	})
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}

	kid, key := svc.keys.ActiveKey()
	if kid != KID {
		t.Fatalf("kid = %q, want kid-test", kid)
	}

	_, err = jwtv5.ParseWithClaims(
		raw,
		&Claims{},
		func(token *jwtv5.Token) (any, error) {
			return &key.PublicKey, nil
		},
		jwtv5.WithValidMethods([]string{"RS256"}),
	)
	if err != nil {
		t.Fatalf("verify signature: %v", err)
	}
}

func TestGenerateTokenRejectsInvalidUser(t *testing.T) {
	svc := newTestTokenService(t)

	tests := []struct {
		name string
		user *JWTDto
	}{
		{name: "nil user", user: nil},
		{name: "zero id", user: &JWTDto{ID: 0, Email: "user@example.test"}},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			if _, err := svc.GenerateToken(tt.user); err == nil {
				t.Fatal("expected error, got nil")
			}
		})
	}
}

func TestGenerateTokenWithoutActiveKey(t *testing.T) {
	svc := &tokenService{
		cfg: Config{
			Issuer:   "https://issuer.test",
			Audience: "api.test",
			TTL:      15 * time.Minute,
		},
		keys: &RotatableKeySet{},
	}

	if _, err := svc.GenerateToken(&JWTDto{ID: 1, Email: "user@example.test"}); err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestNewJWTServiceFromConfigValidation(t *testing.T) {
	key := mustRSAKey(t, 2048)

	ks, err := NewRotatableKeySet(KeySetConfig{
		InitialKID:           KID,
		InitialPrivateKeyPEM: mustRSAPEM(t, key),
	})
	if err != nil {
		t.Fatalf("new key set: %v", err)
	}

	tests := []struct {
		name    string
		cfg     *config.Config
		keys    *RotatableKeySet
		wantErr bool
	}{
		{
			name: "valid",
			cfg:  validAppConfig(),
			keys: ks,
		},
		{
			name:    "nil config",
			cfg:     nil,
			keys:    ks,
			wantErr: true,
		},
		{
			name: "empty issuer",
			cfg: &config.Config{JWT: config.JWTConfig{
				Audience: "api.test",
				TTL:      15 * time.Minute,
			}},
			keys:    ks,
			wantErr: true,
		},
		{
			name: "empty audience",
			cfg: &config.Config{JWT: config.JWTConfig{
				Issuer: "https://issuer.test",
				TTL:    15 * time.Minute,
			}},
			keys:    ks,
			wantErr: true,
		},
		{
			name: "zero ttl",
			cfg: &config.Config{JWT: config.JWTConfig{
				Issuer:   "https://issuer.test",
				Audience: "api.test",
			}},
			keys:    ks,
			wantErr: true,
		},
		{
			name:    "nil key set",
			cfg:     validAppConfig(),
			keys:    nil,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			svc, err := NewJWTServiceFromConfig(tt.cfg, tt.keys)

			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if svc != nil {
					t.Fatalf("service = %v, want nil", svc)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if svc == nil {
				t.Fatal("service is nil")
			}
		})
	}
}

func TestNewRotatableKeySetFromConfig(t *testing.T) {
	key := mustRSAKey(t, 2048)
	pemKey := mustRSAPEM(t, key)

	validPath := filepath.Join(t.TempDir(), "id_rsa")
	if err := os.WriteFile(validPath, pemKey, 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}

	tests := []struct {
		name    string
		cfg     *config.Config
		wantErr bool
	}{
		{
			name: "valid",
			cfg: &config.Config{JWT: config.JWTConfig{
				KeyID:          "kid-file",
				PrivateKeyPath: validPath,
			}},
		},
		{
			name:    "nil config",
			cfg:     nil,
			wantErr: true,
		},
		{
			name: "empty key path",
			cfg: &config.Config{JWT: config.JWTConfig{
				KeyID: "kid-file",
			}},
			wantErr: true,
		},
		{
			name: "missing key file",
			cfg: &config.Config{JWT: config.JWTConfig{
				KeyID:          "kid-file",
				PrivateKeyPath: filepath.Join(t.TempDir(), "missing.pem"),
			}},
			wantErr: true,
		},
		{
			name: "empty key id",
			cfg: &config.Config{JWT: config.JWTConfig{
				PrivateKeyPath: validPath,
			}},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			ks, err := NewRotatableKeySetFromConfig(tt.cfg)

			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if ks != nil {
					t.Fatalf("key set = %v, want nil", ks)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := ks.ActiveKID(); got != "kid-file" {
				t.Fatalf("active kid = %q, want kid-file", got)
			}
		})
	}
}
