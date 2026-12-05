package services

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"testing"
	"time"

	"github.com/fazanurfaizi/go-rest-template/internal/auth/dto"
	"github.com/fazanurfaizi/go-rest-template/internal/auth/models"
	"github.com/fazanurfaizi/go-rest-template/pkg/config"
	"github.com/fazanurfaizi/go-rest-template/pkg/jwt"
	"github.com/fazanurfaizi/go-rest-template/pkg/logger"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type fakeUserRepository struct {
	user models.User
}

func (f *fakeUserRepository) FindAll(*gin.Context) ([]models.User, int64) {
	return nil, 0
}

func (f *fakeUserRepository) FindById(uint) (models.User, error) {
	return f.user, nil
}

func (f *fakeUserRepository) FindByEmail(email string) (models.User, error) {
	if f.user.Email != email {
		return models.User{}, gorm.ErrRecordNotFound
	}
	return f.user, nil
}

func (f *fakeUserRepository) Create(*models.User) (models.User, error) {
	return f.user, nil
}

func (f *fakeUserRepository) Update(uint, *models.User) (models.User, error) {
	return f.user, nil
}

func (f *fakeUserRepository) Delete(uint) error {
	return nil
}

func newAuthTestJWT(t *testing.T) jwt.JWTService {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	pemKey := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(key),
	})

	keys, err := jwt.NewRotatableKeySet(jwt.KeySetConfig{
		InitialKID:           "kid-login",
		InitialPrivateKeyPEM: pemKey,
		Overlap:              time.Minute,
	})
	if err != nil {
		t.Fatalf("new key set: %v", err)
	}

	appCfg := &config.Config{JWT: config.JWTConfig{
		Issuer:   "https://issuer.test",
		Audience: "api.test",
		TTL:      15 * time.Minute,
		Leeway:   30 * time.Second,
	}}

	svc, err := jwt.NewJWTServiceFromConfig(appCfg, keys)
	if err != nil {
		t.Fatalf("new jwt service: %v", err)
	}
	return svc
}

func newAuthTestService(t *testing.T, user models.User) (AuthService, jwt.JWTService) {
	t.Helper()

	if err := user.HashPassword(); err != nil {
		t.Fatalf("hash password: %v", err)
	}

	svc := NewAuthService(
		&config.Config{},
		logger.GetLogger(),
		&fakeUserRepository{user: user},
		newAuthTestJWT(t),
	)
	return svc, nil
}

func TestLoginReturnsVerifiableToken(t *testing.T) {
	jwtSvc := newAuthTestJWT(t)
	user := models.User{ID: 42, Email: "user@example.test", Password: "secret123"}
	if err := user.HashPassword(); err != nil {
		t.Fatalf("hash password: %v", err)
	}

	svc := NewAuthService(
		&config.Config{},
		logger.GetLogger(),
		&fakeUserRepository{user: user},
		jwtSvc,
	)

	resp, err := svc.Login(dto.LoginRequest{
		Email:    "user@example.test",
		Password: "secret123",
	})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if resp.Token == "" {
		t.Fatal("token is empty")
	}

	claims, verifyErr := jwtSvc.ParseAndValidateToken(resp.Token)
	if verifyErr != nil {
		t.Fatalf("verify login token: %v", verifyErr)
	}
	if claims.UserID != 42 {
		t.Fatalf("uid = %d, want 42", claims.UserID)
	}
	if claims.Email != "user@example.test" {
		t.Fatalf("email = %q", claims.Email)
	}
}

func TestLoginRejectsWrongPassword(t *testing.T) {
	user := models.User{ID: 42, Email: "user@example.test", Password: "secret123"}
	if err := user.HashPassword(); err != nil {
		t.Fatalf("hash password: %v", err)
	}

	svc := NewAuthService(
		&config.Config{},
		logger.GetLogger(),
		&fakeUserRepository{user: user},
		newAuthTestJWT(t),
	)

	resp, err := svc.Login(dto.LoginRequest{
		Email:    "user@example.test",
		Password: "wrong-password",
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if resp.Token != "" {
		t.Fatal("token must be empty on failed login")
	}
}

func TestLoginRejectsUnknownEmail(t *testing.T) {
	svc := NewAuthService(
		&config.Config{},
		logger.GetLogger(),
		&fakeUserRepository{user: models.User{ID: 1, Email: "other@example.test"}},
		newAuthTestJWT(t),
	)

	resp, err := svc.Login(dto.LoginRequest{
		Email:    "missing@example.test",
		Password: "secret123",
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if resp.Token != "" {
		t.Fatal("token must be empty on failed login")
	}
}
