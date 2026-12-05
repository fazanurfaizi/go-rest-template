package jwt

import (
	"context"
	"crypto/rsa"
	"errors"
	"fmt"
	"sync"
	"time"

	jwtv5 "github.com/golang-jwt/jwt/v5"
)

var (
	ErrInvalidSigningKey = errors.New("jwt: invalid signing key")
	ErrDuplicateKID      = errors.New("jwt: duplicate kid")
	ErrActiveKey         = errors.New("jwt: active key cannot be retired")
	ErrRetiredKey        = errors.New("jwt: key is retired")
	ErrInvalidOverlap    = errors.New("jwt: rotation overlap must be positive")
)

const SigningAlgorithm = "RS256"

type KeySetConfig struct {
	InitialKID           string
	InitialPrivateKeyPEM []byte
	Overlap              time.Duration
	Now                  func() time.Time
}

type signingKey struct {
	kid        string
	privateKey *rsa.PrivateKey
	createdAt  time.Time
	retiresAt  time.Time
}

func (k *signingKey) usableAt(t time.Time) bool {
	return k.retiresAt.IsZero() || t.Before(k.retiresAt)
}

type RotatableKeySet struct {
	mu      sync.RWMutex
	keys    map[string]*signingKey
	active  string
	overlap time.Duration
	now     func() time.Time
}

func NewRotatableKeySet(cfg KeySetConfig) (*RotatableKeySet, error) {
	if cfg.InitialKID == "" {
		return nil, fmt.Errorf("%w: initial kid is required", ErrInvalidSigningKey)
	}
	if cfg.Overlap < 0 {
		return nil, fmt.Errorf("%w: overlap must not be negative", ErrInvalidSigningKey)
	}

	privateKey, err := jwtv5.ParseRSAPrivateKeyFromPEM(cfg.InitialPrivateKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("%w: parse rsa private key: %v", ErrInvalidSigningKey, err)
	}
	if privateKey.N == nil || privateKey.N.BitLen() < 2048 {
		return nil, fmt.Errorf("%w: rsa key must be at least 2048 bits", ErrInvalidSigningKey)
	}

	now := cfg.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	createdAt := now()

	return &RotatableKeySet{
		keys: map[string]*signingKey{
			cfg.InitialKID: {
				kid:        cfg.InitialKID,
				privateKey: privateKey,
				createdAt:  createdAt,
			},
		},
		active:  cfg.InitialKID,
		overlap: cfg.Overlap,
		now:     now,
	}, nil
}

// ActiveKID returns the kid used for new tokens.
func (ks *RotatableKeySet) ActiveKID() string {
	ks.mu.RLock()
	defer ks.mu.RUnlock()
	return ks.active
}

// ActiveKey returns the kid and private key used for signing.
func (ks *RotatableKeySet) ActiveKey() (string, *rsa.PrivateKey) {
	ks.mu.RLock()
	defer ks.mu.RUnlock()

	key, ok := ks.keys[ks.active]
	if !ok {
		return "", nil
	}
	return key.kid, key.privateKey
}

// Rotate parses a PEM private key and installs it as active key.
func (ks *RotatableKeySet) Rotate(newKID string, privateKeyPEM []byte) error {
	privateKey, err := jwtv5.ParseRSAPrivateKeyFromPEM(privateKeyPEM)
	if err != nil {
		return fmt.Errorf("%w: parse rsa private key: %v", ErrInvalidSigningKey, err)
	}

	return ks.RotateWithKey(newKID, privateKey)
}

func (ks *RotatableKeySet) RotateWithKey(newKID string, privateKey *rsa.PrivateKey) error {
	if newKID == "" {
		return fmt.Errorf("%w: kid is required", ErrInvalidSigningKey)
	}
	if privateKey == nil || privateKey.N == nil || privateKey.N.BitLen() < 2048 {
		return fmt.Errorf("%w: rsa key must be at least 2048 bits", ErrInvalidSigningKey)
	}

	ks.mu.Lock()
	defer ks.mu.Unlock()

	if ks.overlap <= 0 {
		return ErrInvalidOverlap
	}

	now := ks.now()
	ks.purgeLocked(now)

	if _, exists := ks.keys[newKID]; exists {
		return fmt.Errorf("%w: %s", ErrDuplicateKID, newKID)
	}

	if current, ok := ks.keys[ks.active]; ok {
		current.retiresAt = now.Add(ks.overlap)
	}

	ks.keys[newKID] = &signingKey{
		kid:        newKID,
		privateKey: privateKey,
		createdAt:  now,
	}
	ks.active = newKID

	return nil
}

// Retire removes a non-active key immediately. Use it for compromise response;
// normal rotation should go through Rotate/RotateWithKey so in-flight tokens
// keep verifying during the overlap window
func (ks *RotatableKeySet) Retire(kid string) error {
	if kid == "" {
		return ErrMissingKID
	}

	ks.mu.Lock()
	defer ks.mu.Unlock()

	if kid == ks.active {
		return fmt.Errorf("%w: %s", ErrActiveKey, kid)
	}
	if _, ok := ks.keys[kid]; !ok {
		return fmt.Errorf("%w: %s", ErrUnknownKID, kid)
	}

	delete(ks.keys, kid)
	return nil
}

func (ks *RotatableKeySet) ResolveKey(_ context.Context, kid string, alg string) (any, error) {
	if kid == "" {
		return nil, ErrMissingKID
	}
	if alg != "" && alg != SigningAlgorithm {
		return nil, fmt.Errorf("%w: %s", ErrUnexpectedSigning, alg)
	}

	ks.mu.RLock()
	defer ks.mu.RUnlock()

	key, ok := ks.keys[kid]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownKID, kid)
	}
	if !key.usableAt(ks.now()) {
		return nil, fmt.Errorf("%w: %s", ErrRetiredKey, kid)
	}

	return &key.privateKey.PublicKey, nil
}

// purgeLocked drops whose overlap window has ended. The active key is
// never purged.
func (ks *RotatableKeySet) purgeLocked(now time.Time) {
	for kid, key := range ks.keys {
		if kid == ks.active {
			continue
		}
		if !key.retiresAt.IsZero() && !now.Before(key.retiresAt) {
			delete(ks.keys, kid)
		}
	}
}
