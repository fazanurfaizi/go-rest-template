package jwt

import (
	"errors"
	"sync"
	"testing"
)

func TestNewRotatableKeySet(t *testing.T) {
	validKey := mustRSAKey(t, 2048)
	smallKey := mustRSAKey(t, 1024)

	tests := []struct {
		name    string
		cfg     KeySetConfig
		wantErr bool
	}{
		{
			name: "valid key",
			cfg: KeySetConfig{
				InitialKID:           "kid-test",
				InitialPrivateKeyPEM: mustRSAPEM(t, validKey),
			},
		},
		{
			name: "empty kid",
			cfg: KeySetConfig{
				InitialPrivateKeyPEM: mustRSAPEM(t, validKey),
			},
			wantErr: true,
		},
		{
			name: "invalid pem",
			cfg: KeySetConfig{
				InitialKID:           "kid-test",
				InitialPrivateKeyPEM: []byte("not a pem"),
			},
			wantErr: true,
		},
		{
			name: "rsa key too small",
			cfg: KeySetConfig{
				InitialKID:           "kid-test",
				InitialPrivateKeyPEM: mustRSAPEM(t, smallKey),
			},
			wantErr: true,
		},
		{
			name: "empty pem",
			cfg: KeySetConfig{
				InitialKID: "kid-test",
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			ks, err := NewRotatableKeySet(tt.cfg)

			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if !errors.Is(err, ErrInvalidSigningKey) {
					t.Fatalf("error = %v, want %v", err, ErrInvalidSigningKey)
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
			if got := ks.ActiveKID(); got != "kid-test" {
				t.Fatalf("active id = %q, want kid-test", got)
			}
		})
	}
}

func TestRotatableKeySetActive(t *testing.T) {
	const KID = "kid-active"
	key := mustRSAKey(t, 2048)

	ks, err := NewRotatableKeySet(KeySetConfig{
		InitialKID:           KID,
		InitialPrivateKeyPEM: mustRSAPEM(t, key),
	})
	if err != nil {
		t.Fatalf("new key set: %v", err)
	}

	kid, gotKey := ks.ActiveKey()
	if kid != KID {
		t.Fatalf("kid = %q, want %q", kid, KID)
	}
	if gotKey == nil {
		t.Fatal("active key is nil")
	}
	if gotKey.N.Cmp(key.N) != 0 {
		t.Fatal("active key does not match the configured key")
	}
}

func TestRotatableKeSetConcurrentReads(t *testing.T) {
	const KID = "kid-race"
	key := mustRSAKey(t, 2048)

	ks, err := NewRotatableKeySet(KeySetConfig{
		InitialKID:           KID,
		InitialPrivateKeyPEM: mustRSAPEM(t, key),
	})
	if err != nil {
		t.Fatalf("new key set: %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				if got := ks.ActiveKID(); got != KID {
					t.Errorf("active kid = %q, want %q", got, KID)
					return
				}
				if _, gotKey := ks.ActiveKey(); gotKey == nil {
					t.Error("active key is nil")
					return
				}
			}
		}()
	}
	wg.Wait()
}
