package jwt

import (
	"errors"
	"fmt"
	"os"

	"github.com/fazanurfaizi/go-rest-template/pkg/config"
	"go.uber.org/fx"
)

var Module = fx.Options(
	fx.Provide(NewRotatableKeySetFromConfig),
	fx.Provide(NewJWTServiceFromConfig),
)

func NewRotatableKeySetFromConfig(appCfg *config.Config) (*RotatableKeySet, error) {
	if appCfg == nil {
		return nil, errors.New("jwt: app config is required")
	}

	keyPath := appCfg.JWT.PrivateKeyPath
	if keyPath == "" {
		return nil, errors.New("jwt: private key path is required")
	}

	privateKeyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("jwt: read private key %q: %w", keyPath, err)
	}

	kid := appCfg.JWT.KeyID
	if kid == "" {
		return nil, errors.New("jwt: key id is required")
	}

	overlap := appCfg.JWT.RotationOverlap
	if overlap > 0 {
		minOverlap := appCfg.JWT.TTL + appCfg.JWT.Leeway + appCfg.JWT.JWKSCacheTTL
		if overlap < minOverlap {
			return nil, fmt.Errorf(
				"jwt: rotation overlap %s is below ttl+leeway+jwks cache ttl %s",
				overlap, minOverlap,
			)
		}
	}

	return NewRotatableKeySet(KeySetConfig{
		InitialKID:           kid,
		InitialPrivateKeyPEM: privateKeyPEM,
		Overlap:              overlap,
	})
}
