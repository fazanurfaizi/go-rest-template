package oidc

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/fazanurfaizi/go-rest-template/pkg/jwt"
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

func testJWK(kid string, key *rsa.PrivateKey) jwt.JWK {
	return jwt.JWK{
		Kty: "RSA",
		Kid: kid,
		Use: "sig",
		Alg: jwt.SigningAlgorithm,
		N:   base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
		E:   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
	}
}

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

type externalTestServer struct {
	t      *testing.T
	server *httptest.Server
	issuer string

	mu                      sync.Mutex
	keys                    map[string]*rsa.PrivateKey
	defaultKID              string
	jwksHits                int
	failJWKS                bool
	badJSON                 bool
	stripKIDs               bool
	discoveryIssuerOverride string
	jwksURIOverride         string
}

func newExternalTestServer(t *testing.T) *externalTestServer {
	t.Helper()

	key := mustRSAKey(t, 2048)
	s := &externalTestServer{
		t:          t,
		defaultKID: "idp-kid-1",
		keys:       map[string]*rsa.PrivateKey{"idp-kid-1": key},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", s.handleDiscovery)
	mux.HandleFunc("/jwks", s.handleJWKS)

	s.server = httptest.NewServer(mux)
	s.issuer = s.server.URL
	t.Cleanup(s.server.Close)

	return s
}

func (s *externalTestServer) handleDiscovery(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	issuer := s.issuer
	if s.discoveryIssuerOverride != "" {
		issuer = s.discoveryIssuerOverride
	}
	jwksURI := s.server.URL + "/jwks"
	if s.jwksURIOverride != "" {
		jwksURI = s.jwksURIOverride
	}
	s.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"issuer":   issuer,
		"jwks_uri": jwksURI,
	})
}

func (s *externalTestServer) handleJWKS(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.jwksHits++
	fail := s.failJWKS
	bad := s.badJSON
	strip := s.stripKIDs

	doc := jwt.JWKS{}
	for kid, key := range s.keys {
		jwk := testJWK(kid, key)
		if strip {
			jwk.Kid = ""
		}
		doc.Keys = append(doc.Keys, jwk)
	}
	s.mu.Unlock()

	if fail {
		http.Error(w, "boom", http.StatusInternalServerError)
		return
	}
	if bad {
		_, _ = w.Write([]byte("{"))
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(doc)
}

func (s *externalTestServer) addKey(kid string) *rsa.PrivateKey {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := mustRSAKey(s.t, 2048)
	s.keys[kid] = key
	return key
}

func (s *externalTestServer) hits() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.jwksHits
}

func (s *externalTestServer) set(fn func(*externalTestServer)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(s)
}

func externalClaims(issuer, audience string) *jwt.Claims {
	now := time.Now().UTC()

	return &jwt.Claims{
		UserID: 9,
		Email:  "ext@example.test",
		RegisteredClaims: jwtv5.RegisteredClaims{
			Subject:   "ext-subject",
			Issuer:    issuer,
			Audience:  jwtv5.ClaimStrings{audience},
			IssuedAt:  jwtv5.NewNumericDate(now),
			NotBefore: jwtv5.NewNumericDate(now.Add(-time.Minute)),
			ExpiresAt: jwtv5.NewNumericDate(now.Add(time.Minute)),
		},
	}
}

func signExternalTestToken(
	t *testing.T,
	key *rsa.PrivateKey,
	kid, issuer, audience string,
	mutate func(*jwt.Claims),
) string {
	t.Helper()

	claims := externalClaims(issuer, audience)
	if mutate != nil {
		mutate(claims)
	}

	token := jwtv5.NewWithClaims(jwtv5.SigningMethodRS256, claims)
	if kid != "" {
		token.Header["kid"] = kid
	}

	signed, err := token.SignedString(key)
	if err != nil {
		t.Fatalf("sign external token: %v", err)
	}
	return signed
}

func newExternalTestVerifier(t *testing.T, s *externalTestServer, mutate func(*Config)) *Verifier {
	t.Helper()

	cfg := Config{
		Issuer:          s.issuer,
		Audience:        "ext-api",
		CacheTTL:        time.Hour,
		RefreshCooldown: 30 * time.Second,
	}
	if mutate != nil {
		mutate(&cfg)
	}

	v, err := New(cfg)
	if err != nil {
		t.Fatalf("new verifier: %v", err)
	}
	return v
}

func TestVerifierVerifiesToken(t *testing.T) {
	s := newExternalTestServer(t)
	v := newExternalTestVerifier(t, s, nil)

	raw := signExternalTestToken(t, s.keys[s.defaultKID], s.defaultKID, s.issuer, "ext-api", nil)

	claims, err := v.Verify(context.Background(), raw)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if claims.Subject != "ext-subject" {
		t.Fatalf("sub = %q, want ext-subject", claims.Subject)
	}
	if claims.UserID != 9 {
		t.Fatalf("uid = %d, want 9", claims.UserID)
	}
}

func TestVerifierRefreshesOnUnknownKid(t *testing.T) {
	s := newExternalTestServer(t)
	clock := newFakeClock(time.Now().UTC())
	v := newExternalTestVerifier(t, s, func(cfg *Config) {
		cfg.Now = clock.Now
		cfg.CacheTTL = time.Hour
		cfg.RefreshCooldown = time.Second
	})

	first := signExternalTestToken(t, s.keys[s.defaultKID], s.defaultKID, s.issuer, "ext-api", nil)
	if _, err := v.Verify(context.Background(), first); err != nil {
		t.Fatalf("verify first token: %v", err)
	}

	newKey := s.addKey("idp-kid-2")
	clock.Advance(2 * time.Second)

	second := signExternalTestToken(t, newKey, "idp-kid-2", s.issuer, "ext-api", nil)
	if _, err := v.Verify(context.Background(), second); err != nil {
		t.Fatalf("verify token with rotated kid: %v", err)
	}
}

func TestVerifierCooldownLimitsRefreshes(t *testing.T) {
	s := newExternalTestServer(t)
	clock := newFakeClock(time.Now().UTC())
	v := newExternalTestVerifier(t, s, func(cfg *Config) {
		cfg.Now = clock.Now
		cfg.CacheTTL = time.Hour
		cfg.RefreshCooldown = time.Minute
	})

	valid := signExternalTestToken(t, s.keys[s.defaultKID], s.defaultKID, s.issuer, "ext-api", nil)
	if _, err := v.Verify(context.Background(), valid); err != nil {
		t.Fatalf("verify valid token: %v", err)
	}

	unknown1 := signExternalTestToken(t, s.keys[s.defaultKID], "kid-missing-1", s.issuer, "ext-api", nil)
	if _, err := v.Verify(context.Background(), unknown1); err == nil {
		t.Fatal("expected unknown kid error")
	}

	unknown2 := signExternalTestToken(t, s.keys[s.defaultKID], "kid-missing-2", s.issuer, "ext-api", nil)
	if _, err := v.Verify(context.Background(), unknown2); err == nil {
		t.Fatal("expected unknown kid error")
	}

	// Initial load + one forced refresh; the second unknown kid is blocked by cooldown.
	if got := s.hits(); got != 2 {
		t.Fatalf("jwks hits = %d, want 2", got)
	}
}

func TestVerifierRejectsTokens(t *testing.T) {
	s := newExternalTestServer(t)
	v := newExternalTestVerifier(t, s, nil)
	key := s.keys[s.defaultKID]
	ctx := context.Background()

	noneToken := jwtv5.NewWithClaims(jwtv5.SigningMethodNone, externalClaims(s.issuer, "ext-api"))
	noneToken.Header["kid"] = s.defaultKID
	noneSigned, err := noneToken.SignedString(jwtv5.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("sign none token: %v", err)
	}

	hsToken := jwtv5.NewWithClaims(jwtv5.SigningMethodHS256, externalClaims(s.issuer, "ext-api"))
	hsToken.Header["kid"] = s.defaultKID
	hsSigned, err := hsToken.SignedString([]byte("shared-secret"))
	if err != nil {
		t.Fatalf("sign hs256 token: %v", err)
	}

	tests := []struct {
		name  string
		token string
	}{
		{
			name:  "wrong issuer",
			token: signExternalTestToken(t, key, s.defaultKID, "https://wrong.example", "ext-api", nil),
		},
		{
			name:  "wrong audience",
			token: signExternalTestToken(t, key, s.defaultKID, s.issuer, "other-api", nil),
		},
		{
			name: "expired",
			token: signExternalTestToken(t, key, s.defaultKID, s.issuer, "ext-api", func(c *jwt.Claims) {
				c.ExpiresAt = jwtv5.NewNumericDate(time.Now().Add(-time.Hour))
			}),
		},
		{
			name: "missing subject",
			token: signExternalTestToken(t, key, s.defaultKID, s.issuer, "ext-api", func(c *jwt.Claims) {
				c.Subject = ""
			}),
		},
		{
			name:  "missing kid",
			token: signExternalTestToken(t, key, "", s.issuer, "ext-api", nil),
		},
		{
			name:  "unknown kid",
			token: signExternalTestToken(t, key, "idp-missing", s.issuer, "ext-api", nil),
		},
		{name: "alg none", token: noneSigned},
		{name: "hs256 confusion", token: hsSigned},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			if claims, err := v.Verify(ctx, tt.token); err == nil {
				t.Fatalf("expected error, got claims %+v", claims)
			}
		})
	}
}

func TestVerifierFailsClosed(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*externalTestServer)
	}{
		{
			name: "discovery issuer mismatch",
			setup: func(s *externalTestServer) {
				s.set(func(s *externalTestServer) { s.discoveryIssuerOverride = "https://wrong.example" })
			},
		},
		{
			name: "jwks non-200",
			setup: func(s *externalTestServer) {
				s.set(func(s *externalTestServer) { s.failJWKS = true })
			},
		},
		{
			name: "jwks malformed json",
			setup: func(s *externalTestServer) {
				s.set(func(s *externalTestServer) { s.badJSON = true })
			},
		},
		{
			name: "jwks without kid",
			setup: func(s *externalTestServer) {
				s.set(func(s *externalTestServer) { s.stripKIDs = true })
			},
		},
		{
			name: "jwks_uri non-https non-loopback",
			setup: func(s *externalTestServer) {
				s.set(func(s *externalTestServer) { s.jwksURIOverride = "http://example.com/jwks" })
			},
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			s := newExternalTestServer(t)
			tt.setup(s)
			v := newExternalTestVerifier(t, s, nil)

			raw := signExternalTestToken(t, s.keys[s.defaultKID], s.defaultKID, s.issuer, "ext-api", nil)
			if _, err := v.Verify(context.Background(), raw); err == nil {
				t.Fatal("expected error, got nil")
			}
		})
	}
}

func TestNewValidation(t *testing.T) {
	tests := []struct {
		name    string
		cfg     Config
		wantErr bool
	}{
		{
			name:    "https issuer",
			cfg:     Config{Issuer: "https://idp.example.com", Audience: "ext-api"},
			wantErr: false,
		},
		{
			name:    "loopback http issuer",
			cfg:     Config{Issuer: "http://127.0.0.1:8080", Audience: "ext-api"},
			wantErr: false,
		},
		{
			name:    "empty issuer",
			cfg:     Config{Audience: "ext-api"},
			wantErr: true,
		},
		{
			name:    "empty audience",
			cfg:     Config{Issuer: "https://idp.example.com"},
			wantErr: true,
		},
		{
			name:    "plain http non-loopback",
			cfg:     Config{Issuer: "http://idp.example.com", Audience: "ext-api"},
			wantErr: true,
		},
		{
			name:    "issuer with query",
			cfg:     Config{Issuer: "https://idp.example.com?x=1", Audience: "ext-api"},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			v, err := New(tt.cfg)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if v != nil {
					t.Fatalf("verifier = %v, want nil", v)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if v == nil {
				t.Fatal("verifier is nil")
			}
		})
	}
}
