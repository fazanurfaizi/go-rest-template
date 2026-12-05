package oidc

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/fazanurfaizi/go-rest-template/pkg/jwt"
	jwtv5 "github.com/golang-jwt/jwt/v5"
)

var (
	ErrInvalidIssuer   = errors.New("oidc: external issuer is not allowed")
	ErrDiscoveryFailed = errors.New("oidc: oidc discovery failed")
	ErrJWKSFetchFailed = errors.New("oidc: jwks fetch failed")
)

const (
	maxOIDCBodySize     = 1 << 20 // 1 MB
	defaultOIDCTimeout  = 5 * time.Second
	defaultOIDCCacheTTL = 5 * time.Minute
	defaultOIDCCooldown = 30 * time.Second
)

type Config struct {
	Issuer          string
	Audience        string
	Leeway          time.Duration
	CacheTTL        time.Duration
	RefreshCooldown time.Duration
	Client          *http.Client
	Now             func() time.Time
}

type VerifierKeys map[string]*rsa.PublicKey

// Verifier verifies tokens issued by an external OIDC provider.
type Verifier struct {
	cfg    Config
	client *http.Client
	now    func() time.Time

	mu          sync.Mutex
	jwksURI     string
	keys        VerifierKeys
	fetchedAt   time.Time
	lastRefresh time.Time
}

func New(cfg Config) (*Verifier, error) {
	issuer, err := normalizeIssuer(cfg.Issuer)
	if err != nil {
		return nil, err
	}
	if cfg.Audience == "" {
		return nil, errors.New("jwt: extenal audience is required")
	}

	leeway := cfg.Leeway
	if leeway < 0 {
		leeway = 0
	}

	cacheTTL := cfg.CacheTTL
	if cacheTTL <= 0 {
		cacheTTL = defaultOIDCCacheTTL
	}

	cooldown := cfg.RefreshCooldown
	if cooldown <= 0 {
		cooldown = defaultOIDCCooldown
	}

	client := cfg.Client
	if client == nil {
		client = &http.Client{Timeout: defaultOIDCTimeout}
	}

	now := cfg.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}

	return &Verifier{
		cfg: Config{
			Issuer:          issuer,
			Audience:        cfg.Audience,
			Leeway:          leeway,
			CacheTTL:        cacheTTL,
			RefreshCooldown: cooldown,
		},
		client: client,
		now:    now,
	}, nil
}

// Verify checks signature, algorithm, issuer, audience, expiry, and subject.
func (v *Verifier) Verify(ctx context.Context, tokenString string) (*jwt.Claims, error) {
	if strings.TrimSpace(tokenString) == "" {
		return nil, jwt.ErrInvalidToken
	}

	claims := &jwt.Claims{}
	parsed, err := jwtv5.ParseWithClaims(
		tokenString,
		claims,
		func(t *jwtv5.Token) (any, error) {
			if t.Method.Alg() != jwt.SigningAlgorithm {
				return nil, fmt.Errorf("%w: %s", jwt.ErrUnexpectedSigning, t.Method.Alg())
			}

			kid, ok := t.Header["kid"].(string)
			if !ok || kid == "" {
				return nil, jwt.ErrMissingKID
			}

			return v.publicKey(ctx, kid)
		},
		jwtv5.WithValidMethods([]string{jwt.SigningAlgorithm}),
		jwtv5.WithIssuer(v.cfg.Issuer),
		jwtv5.WithAudience(v.cfg.Audience),
		jwtv5.WithExpirationRequired(),
		jwtv5.WithLeeway(v.cfg.Leeway),
	)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", jwt.ErrInvalidToken, err)
	}
	if !parsed.Valid {
		return nil, jwt.ErrInvalidToken
	}
	if claims.Subject == "" {
		return nil, fmt.Errorf("%w: subject is required", jwt.ErrInvalidToken)
	}

	return claims, nil
}

// VerifyRequest extracts a bearer token and verifies it.
func (v *Verifier) VerifyRequest(r *http.Request) (*jwt.Claims, error) {
	tokenString, err := jwt.ExtractBearerToken(r)
	if err != nil {
		return nil, err
	}
	return v.Verify(context.Background(), tokenString)
}

func (v *Verifier) publicKey(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	now := v.now()
	if v.keys == nil || now.Sub(v.fetchedAt) >= v.cfg.CacheTTL {
		if err := v.loadLocked(ctx); err != nil {
			return nil, err
		}
	}

	if key, ok := v.keys[kid]; ok {
		return key, nil
	}

	// Unknown kid: refresh at most once per cooldown window.
	if !v.lastRefresh.IsZero() && now.Sub(v.lastRefresh) < v.cfg.RefreshCooldown {
		return nil, fmt.Errorf("%w: %s", jwt.ErrUnknownKID, kid)
	}
	v.lastRefresh = now

	if err := v.loadLocked(ctx); err != nil {
		return nil, err
	}
	if key, ok := v.keys[kid]; ok {
		return key, nil
	}

	return nil, fmt.Errorf("%w: %s", jwt.ErrUnknownKID, kid)
}

func (v *Verifier) loadLocked(ctx context.Context) error {
	if v.jwksURI == "" {
		if err := v.discoverLocked(ctx); err != nil {
			return err
		}
	}

	keys, err := v.fetchJWKSLocked(ctx)
	if err != nil {
		return err
	}

	v.keys = keys
	v.fetchedAt = v.now()
	return nil
}

func (v *Verifier) discoverLocked(ctx context.Context) error {
	endpoint := strings.TrimRight(v.cfg.Issuer, "/") + "/.well-known/openid-configuration"

	var doc struct {
		Issuer  string `json:"issuer"`
		JWKSURI string `json:"jwks_uri"`
	}
	if err := v.getJSON(ctx, endpoint, &doc); err != nil {
		return fmt.Errorf("%w: %w", ErrDiscoveryFailed, err)
	}
	if doc.Issuer != v.cfg.Issuer {
		return fmt.Errorf("%w: issuer mismatch %q", ErrDiscoveryFailed, doc.Issuer)
	}

	jwksURI, err := validateJWKSURI(doc.JWKSURI)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrDiscoveryFailed, err)
	}

	v.jwksURI = jwksURI

	return nil
}

func (v *Verifier) fetchJWKSLocked(ctx context.Context) (VerifierKeys, error) {
	var doc jwt.JWKS
	if err := v.getJSON(ctx, v.jwksURI, &doc); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrJWKSFetchFailed, err)
	}

	keys := make(VerifierKeys, len(doc.Keys))
	for _, jwk := range doc.Keys {
		if jwk.Kty != "RSA" || jwk.Kid == "" {
			continue
		}
		pub, err := rsaPublicKeyFromJWK(jwk)
		if err != nil {
			continue
		}
		keys[jwk.Kid] = pub
	}

	if len(keys) == 0 {
		return nil, fmt.Errorf("%w: no usable RSA keys", ErrJWKSFetchFailed)
	}

	return keys, nil
}

func (v *Verifier) getJSON(ctx context.Context, endpoint string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := v.client.Do(req)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, resp.Body.Close())
	}()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxOIDCBodySize))
		return fmt.Errorf("unexpected status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxOIDCBodySize+1))
	if err != nil {
		return err
	}
	if len(body) > maxOIDCBodySize {
		return errors.New("response body too large")
	}

	return json.Unmarshal(body, out)
}

func rsaPublicKeyFromJWK(jwk jwt.JWK) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(jwk.N)
	if err != nil || len(nBytes) == 0 {
		return nil, errors.New("jwt: invalid jwk modulus")
	}

	eBytes, err := base64.RawURLEncoding.DecodeString(jwk.E)
	if err != nil || len(eBytes) == 0 || len(eBytes) > 4 {
		return nil, errors.New("jwt: invalid jwk exponent")
	}

	exponent := 0
	for _, b := range eBytes {
		exponent = exponent<<8 | int(b)
	}
	if exponent < 3 {
		return nil, errors.New("jwt: invalid jwk exponent")
	}

	key := &rsa.PublicKey{
		N: new(big.Int).SetBytes(nBytes),
		E: exponent,
	}
	if key.N.BitLen() < 2048 {
		return nil, errors.New("jwt: jwk key too small")
	}

	return key, nil
}

func normalizeIssuer(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("%w: issuer is required", ErrInvalidIssuer)
	}

	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("%w: %q", ErrInvalidIssuer, raw)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("%w: issuer must not contain query or fragment", ErrInvalidIssuer)
	}
	if u.Scheme != "https" && !isLoopbackHost(u.Hostname()) {
		return "", fmt.Errorf("%w: %q must use https or loopback", ErrInvalidIssuer, raw)
	}

	return raw, nil
}

func validateJWKSURI(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("%w: invalid jwks_uri", ErrJWKSFetchFailed)
	}
	if u.Scheme != "https" && !isLoopbackHost(u.Hostname()) {
		return "", fmt.Errorf("%w: jwks_uri must use https or loopback", ErrJWKSFetchFailed)
	}
	return u.String(), nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}

	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
