package jwt

import (
	"context"
	"crypto/rsa"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/fazanurfaizi/go-rest-template/pkg/config"
	jwtv5 "github.com/golang-jwt/jwt/v5"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock(t time.Time) *fakeClock {
	return &fakeClock{t: t}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func newRotationKeySet(t *testing.T, kid string, overlap time.Duration, now func() time.Time) *RotatableKeySet {
	t.Helper()

	ks, err := NewRotatableKeySet(KeySetConfig{
		InitialKID:           kid,
		InitialPrivateKeyPEM: mustRSAPEM(t, mustRSAKey(t, 2048)),
		Overlap:              overlap,
		Now:                  now,
	})
	if err != nil {
		t.Fatalf("new key set: %v", err)
	}
	return ks
}

func newRotatingService(t *testing.T, overlap time.Duration, now func() time.Time) *tokenService {
	t.Helper()

	ks := newRotationKeySet(t, KID, overlap, now)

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

func TestRotatePromotesNewKeyAndKeepsOldVerifiable(t *testing.T) {
	ctx := context.Background()
	oldKey := mustRSAKey(t, 2048)
	newKey := mustRSAKey(t, 2048)
	clock := newFakeClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))

	ks, err := NewRotatableKeySet(KeySetConfig{
		InitialKID:           "kid-old",
		InitialPrivateKeyPEM: mustRSAPEM(t, oldKey),
		Overlap:              5 * time.Minute,
		Now:                  clock.Now,
	})
	if err != nil {
		t.Fatalf("new key set: %v", err)
	}

	if err := ks.RotateWithKey("kid-new", newKey); err != nil {
		t.Fatalf("rotate: %v", err)
	}

	if got := ks.ActiveKID(); got != "kid-new" {
		t.Fatalf("active kid = %q, want kid-new", got)
	}

	resolved, err := ks.ResolveKey(ctx, "kid-old", SigningAlgorithm)
	if err != nil {
		t.Fatalf("old key should still verify: %v", err)
	}
	pub, ok := resolved.(*rsa.PublicKey)
	if !ok {
		t.Fatalf("resolved type = %T, want *rsa.PublicKey", resolved)
	}
	if pub.N.Cmp(oldKey.N) != 0 {
		t.Fatal("old kid resolved to the wrong public key")
	}

	if _, err := ks.ResolveKey(ctx, "kid-new", SigningAlgorithm); err != nil {
		t.Fatalf("new key should verify: %v", err)
	}
}

func TestResolveKeyRejectsKeyAfterOverlap(t *testing.T) {
	ctx := context.Background()
	clock := newFakeClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	ks := newRotationKeySet(t, "kid-old", time.Minute, clock.Now)

	if err := ks.RotateWithKey("kid-new", mustRSAKey(t, 2048)); err != nil {
		t.Fatalf("rotate: %v", err)
	}

	clock.Advance(time.Minute)

	if _, err := ks.ResolveKey(ctx, "kid-old", SigningAlgorithm); !errors.Is(err, ErrRetiredKey) {
		t.Fatalf("error = %v, want %v", err, ErrRetiredKey)
	}

	if _, err := ks.ResolveKey(ctx, "kid-new", SigningAlgorithm); err != nil {
		t.Fatalf("new key should still verify: %v", err)
	}

	// A later rotation purges the expired key from the set.
	if err := ks.RotateWithKey("kid-next", mustRSAKey(t, 2048)); err != nil {
		t.Fatalf("rotate again: %v", err)
	}
	if _, err := ks.ResolveKey(ctx, "kid-old", SigningAlgorithm); !errors.Is(err, ErrUnknownKID) {
		t.Fatalf("error = %v, want %v", err, ErrUnknownKID)
	}
}

func TestRotateWithKeyRejectsInvalidInput(t *testing.T) {
	oldKey := mustRSAKey(t, 2048)
	smallKey := mustRSAKey(t, 1024)

	ks, err := NewRotatableKeySet(KeySetConfig{
		InitialKID:           "kid-old",
		InitialPrivateKeyPEM: mustRSAPEM(t, oldKey),
		Overlap:              5 * time.Minute,
	})
	if err != nil {
		t.Fatalf("new key set: %v", err)
	}

	tests := []struct {
		name    string
		kid     string
		key     *rsa.PrivateKey
		wantErr error
	}{
		{name: "empty kid", kid: "", key: mustRSAKey(t, 2048), wantErr: ErrInvalidSigningKey},
		{name: "nil key", kid: "kid-nil", key: nil, wantErr: ErrInvalidSigningKey},
		{name: "small key", kid: "kid-small", key: smallKey, wantErr: ErrInvalidSigningKey},
		{name: "duplicate kid", kid: "kid-old", key: mustRSAKey(t, 2048), wantErr: ErrDuplicateKID},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			err := ks.RotateWithKey(tt.kid, tt.key)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
		})
	}

	if got := ks.ActiveKID(); got != "kid-old" {
		t.Fatalf("active kid = %q, want kid-old after rejected rotations", got)
	}
}

func TestRotateRequiresOverlap(t *testing.T) {
	ks := newRotationKeySet(t, "kid-old", 0, nil)

	err := ks.RotateWithKey("kid-new", mustRSAKey(t, 2048))
	if !errors.Is(err, ErrInvalidOverlap) {
		t.Fatalf("error = %v, want %v", err, ErrInvalidOverlap)
	}
}

func TestRetire(t *testing.T) {
	ctx := context.Background()
	ks := newRotationKeySet(t, "kid-old", 5*time.Minute, nil)

	if err := ks.RotateWithKey("kid-new", mustRSAKey(t, 2048)); err != nil {
		t.Fatalf("rotate: %v", err)
	}

	if err := ks.Retire(""); !errors.Is(err, ErrMissingKID) {
		t.Fatalf("empty kid error = %v, want %v", err, ErrMissingKID)
	}
	if err := ks.Retire("kid-new"); !errors.Is(err, ErrActiveKey) {
		t.Fatalf("active kid error = %v, want %v", err, ErrActiveKey)
	}
	if err := ks.Retire("kid-missing"); !errors.Is(err, ErrUnknownKID) {
		t.Fatalf("unknown kid error = %v, want %v", err, ErrUnknownKID)
	}

	if err := ks.Retire("kid-old"); err != nil {
		t.Fatalf("retire old key: %v", err)
	}
	if _, err := ks.ResolveKey(ctx, "kid-old", SigningAlgorithm); !errors.Is(err, ErrUnknownKID) {
		t.Fatalf("error = %v, want %v", err, ErrUnknownKID)
	}
}

func TestTokenFromOldKeyStillValidAfterRotation(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	svc := newRotatingService(t, 5*time.Minute, clock.Now)

	oldToken, err := svc.GenerateToken(&JWTDto{ID: 1, Email: "old@example.test"})
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}

	if err := svc.RotateWithKey("kid-rotated", mustRSAKey(t, 2048)); err != nil {
		t.Fatalf("rotate: %v", err)
	}

	claims, err := svc.ParseAndValidateToken(oldToken)
	if err != nil {
		t.Fatalf("token signed with the old key must still verify: %v", err)
	}
	if claims.UserID != 1 {
		t.Fatalf("uid = %d, want 1", claims.UserID)
	}

	newToken, err := svc.GenerateToken(&JWTDto{ID: 2, Email: "new@example.test"})
	if err != nil {
		t.Fatalf("generate new token: %v", err)
	}

	parsed, _, err := jwtv5.NewParser().ParseUnverified(newToken, &Claims{})
	if err != nil {
		t.Fatalf("parse new token: %v", err)
	}
	if got := parsed.Header["kid"]; got != "kid-rotated" {
		t.Fatalf("new token kid = %v, want kid-rotated", got)
	}
	if _, err := svc.ParseAndValidateToken(newToken); err != nil {
		t.Fatalf("new token should verify: %v", err)
	}
}

func TestTokenFromOldKeyRejectedAfterOverlap(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	svc := newRotatingService(t, time.Minute, clock.Now)

	oldToken, err := svc.GenerateToken(&JWTDto{ID: 1, Email: "old@example.test"})
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}

	if err := svc.RotateWithKey("kid-rotated", mustRSAKey(t, 2048)); err != nil {
		t.Fatalf("rotate: %v", err)
	}

	clock.Advance(2 * time.Minute)

	if _, err := svc.ParseAndValidateToken(oldToken); err == nil {
		t.Fatal("token signed with an expired key must be rejected")
	}
}

func TestConcurrentRotationAndResolve(t *testing.T) {
	ctx := context.Background()
	ks := newRotationKeySet(t, "kid-0", time.Hour, nil)

	stop := make(chan struct{})
	var wg sync.WaitGroup

	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if _, err := ks.ResolveKey(ctx, "kid-0", SigningAlgorithm); err != nil {
					t.Errorf("resolve kid-0: %v", err)
					return
				}
			}
		}()
	}

	for i := 0; i < 4; i++ {
		if err := ks.RotateWithKey(fmt.Sprintf("kid-%d", i+1), mustRSAKey(t, 2048)); err != nil {
			close(stop)
			wg.Wait()
			t.Fatalf("rotate %d: %v", i+1, err)
		}
	}

	close(stop)
	wg.Wait()
}

func TestNewRotatableKeySetFromConfigOverlap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "id_rsa")
	if err := os.WriteFile(path, mustRSAPEM(t, mustRSAKey(t, 2048)), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}

	base := func() *config.Config {
		return &config.Config{JWT: config.JWTConfig{
			KeyID:          KID,
			PrivateKeyPath: path,
			TTL:            15 * time.Minute,
			Leeway:         30 * time.Second,
			JWKSCacheTTL:   5 * time.Minute,
		}}
	}

	tests := []struct {
		name    string
		overlap time.Duration
		wantErr bool
	}{
		{name: "rotation disabled", overlap: 0},
		{name: "exact minimum", overlap: 20*time.Minute + 30*time.Second},
		{name: "above minimum", overlap: 21 * time.Minute},
		{name: "below minimum", overlap: 20 * time.Minute, wantErr: true},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			cfg := base()
			cfg.JWT.RotationOverlap = tt.overlap

			ks, err := NewRotatableKeySetFromConfig(cfg)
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
			if ks == nil {
				t.Fatal("key set is nil")
			}
		})
	}
}
