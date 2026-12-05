package jwt

import (
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"time"

	"github.com/fazanurfaizi/go-rest-template/pkg/config"
)

type JWK struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use,omitempty"`
	Alg string `json:"alg,omitempty"`
	N   string `json:"n,omitempty"`
	E   string `json:"e,omitempty"`
	Crv string `json:"crv,omitempty"`
	X   string `json:"x,omitempty"`
	Y   string `json:"y,omitempty"`
}

type JWKS struct {
	Keys []JWK `json:"keys"`
}

// JWKS returns a snapshot of the public keys that are currently usable for
// verification. Private key material is never included
func (ks *RotatableKeySet) JWKS() (JWKS, error) {
	ks.mu.RLock()
	defer ks.mu.RUnlock()

	now := time.Now().UTC()
	if ks.now != nil {
		now = ks.now()
	}

	keys := make([]JWK, 0, len(ks.keys))
	for _, key := range ks.keys {
		if !key.usableAt(now) {
			continue
		}
		keys = append(keys, jwkFromSigningKey(key))
	}

	if len(keys) == 0 {
		return JWKS{}, fmt.Errorf("jwt: no keys to publish")
	}

	sort.Slice(keys, func(i, j int) bool {
		return keys[i].Kid < keys[j].Kid
	})

	return JWKS{Keys: keys}, nil
}

func jwkFromSigningKey(key *signingKey) JWK {
	// RawURLEncoding = base64Url without padding, based on RFC 7517/7518.
	n := base64.RawURLEncoding.EncodeToString(key.privateKey.N.Bytes())
	e := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.privateKey.E)).Bytes())

	return JWK{
		Kty: "RSA",
		Kid: key.kid,
		Use: "sig",
		Alg: SigningAlgorithm,
		N:   n,
		E:   e,
	}
}

func JWKSCacheTTLFromConfig(appCfg *config.Config) (time.Duration, error) {
	if appCfg == nil {
		return 0, errors.New("jwt: app config is required")
	}

	ttl := appCfg.JWT.JWKSCacheTTL
	if ttl <= 0 {
		return 0, errors.New("jwt: jwks cache ttl must be positive")
	}

	return ttl, nil
}
