package routes

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fazanurfaizi/go-rest-template/internal/auth/handlers"
	"github.com/fazanurfaizi/go-rest-template/pkg/config"
	"github.com/fazanurfaizi/go-rest-template/pkg/core/router"
	"github.com/fazanurfaizi/go-rest-template/pkg/jwt"
	"github.com/fazanurfaizi/go-rest-template/pkg/logger"
	"github.com/gin-gonic/gin"
)

func mustJWKSRSAKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	return key
}

func jwksPEM(t *testing.T, key *rsa.PrivateKey) []byte {
	t.Helper()

	return pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(key),
	})
}

func newJWKSRoutesForTest(t *testing.T) (*gin.Engine, *jwt.RotatableKeySet) {
	t.Helper()

	key := mustJWKSRSAKey(t)
	keys, err := jwt.NewRotatableKeySet(jwt.KeySetConfig{
		InitialKID:           "kid-jwks",
		InitialPrivateKeyPEM: jwksPEM(t, key),
		Overlap:              time.Minute,
	})
	if err != nil {
		t.Fatalf("new key set: %v", err)
	}

	appCfg := &config.Config{JWT: config.JWTConfig{JWKSCacheTTL: 5 * time.Minute}}

	engine := gin.New()
	rt := router.Router{Engine: engine}
	logger := logger.GetLogger()
	routes := NewJWKSRoutes(logger, rt, handlers.NewJWKSHandler(logger, keys, appCfg))
	routes.Setup()

	return engine, keys
}

func TestJWKSRoutePublishesPublicKeys(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine, _ := newJWKSRoutesForTest(t)

	req := httptest.NewRequest(http.MethodGet, "/.well-known/jwks.json", nil)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Cache-Control"); got != "public, max-age=300, must-revalidate" {
		t.Fatalf("cache-control = %q", got)
	}

	var doc jwt.JWKS
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode jwks: %v", err)
	}
	if len(doc.Keys) != 1 {
		t.Fatalf("keys = %d, want 1", len(doc.Keys))
	}
	if doc.Keys[0].Kid != "kid-jwks" {
		t.Fatalf("kid = %q, want kid-jwks", doc.Keys[0].Kid)
	}

	var raw struct {
		Keys []map[string]json.RawMessage `json:"keys"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode raw jwks: %v", err)
	}
	for _, key := range raw.Keys {
		for _, field := range []string{"d", "p", "q", "dp", "dq", "qi"} {
			if _, ok := key[field]; ok {
				t.Fatalf("jwks leaks private field %q", field)
			}
		}
	}
}

func TestJWKSRouteFailsClosedWithoutKeys(t *testing.T) {
	gin.SetMode(gin.TestMode)

	engine := gin.New()
	rt := router.Router{Engine: engine}
	logger := logger.GetLogger()
	routes := NewJWKSRoutes(logger, rt, handlers.NewJWKSHandler(logger, &jwt.RotatableKeySet{}, &config.Config{}))
	routes.Setup()

	req := httptest.NewRequest(http.MethodGet, "/.well-known/jwks.json", nil)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
}
