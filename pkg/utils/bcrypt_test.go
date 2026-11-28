package utils

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestGenerateHash(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		expectedErr bool
	}{
		{"Success", "secret12", false},
		{"Error", "", true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			hash, err := GenerateHash(test.input)
			if (err != nil) != test.expectedErr {
				t.Errorf("GenerateHash(%q) error = %v, expectedErr %v", test.input, err, test.expectedErr)
			}
			if !test.expectedErr {
				if len(hash) == 0 {
					t.Errorf("GenerateHash(%q) = %q, expected non-empty string", test.input, hash)
				}
			}
		})
	}
}

func TestValidateHash(t *testing.T) {
	secret := "secret12"
	poorHash := "fail"
	hash, err := GenerateHash(secret)
	if err != nil {
		t.Error(err)
	}
	tests := []struct {
		name    string
		secret  string
		hash    string
		isValid bool
	}{
		{"Success", secret, hash, true},
		{"Invalid", secret, hash[:len(hash)-len(poorHash)] + poorHash, false},
		{"Invalid", "invalid", "invalid", false},
	}
	for index, test := range tests {
		t.Run(fmt.Sprintf("Test %d | %s", index, test.name), func(t *testing.T) {
			if got, _ := ValidateHash(test.hash, test.secret); got != test.isValid {
				t.Errorf("ValidateHash(%q, %q) = %v, expected %v", test.secret, test.hash, got, test.isValid)
			}
		})
	}
}

func TestValidateHashRejectsWrongPassword(t *testing.T) {
	hash, err := GenerateHash("very long user password")
	if err != nil {
		t.Fatal(err)
	}

	valid, err := ValidateHash(hash, "user wrong password")
	if err != nil {
		t.Fatal(err)
	}

	if valid {
		t.Fatal("wrong password accepted")
	}
}

func TestGenerateAndVAlidateHash(t *testing.T) {
	const validPassword = "StrongP@ssw0rd!"

	hash, err := GenerateHash(validPassword)
	if err != nil {
		t.Fatalf("expected no error generating hash, got: %v", err)
	}
	if hash == "" {
		t.Fatal("expected non-empty hash")
	}

	ok, err := ValidateHash(hash, validPassword)
	if err != nil {
		t.Fatalf("expected no error validating matching password, got: %v", err)
	}
	if !ok {
		t.Fatal("expected valid passwod to return true")
	}

	ok, err = ValidateHash(hash, "wrong password")
	if err != nil {
		t.Fatalf("expected no error for wrong password, got: %v", err)
	}
	if ok {
		t.Fatal("expected wrong password to return false")
	}
}

func TestPasswordLengthBoundaries(t *testing.T) {
	pass72 := strings.Repeat("a", 72)
	hash72, err := GenerateHash(pass72)
	if err != nil {
		t.Fatalf("expected 72-byte password to succeed, got: %v", err)
	}
	ok, err := ValidateHash(hash72, pass72)
	if err != nil || !ok {
		t.Fatalf("expected 72-byte password validation to succeed, ok=%v err=%v", ok, err)
	}

	pass73 := strings.Repeat("a", 73)
	if _, err := GenerateHash(pass73); !errors.Is(err, ErrPassTooLong) {
		t.Fatalf("expected ErrPasswordTooLong on GenerateHash for 73 bytes, got: %v", err)
	}
	if _, err := ValidateHash(hash72, pass73); !errors.Is(err, ErrPassTooLong) {
		t.Fatalf("expected ErrPasswordTooLong on ValidateHash for 73 bytes, got: %v", err)
	}

	if _, err := GenerateHash("abc123"); !errors.Is(err, ErrPassTooShort) {
		t.Fatalf("expected ErrPasswordTooShort, got: %v", err)
	}

	if _, err := GenerateHash(""); !errors.Is(err, ErrEmptyPassword) {
		t.Fatalf("expected ErrEmptyPassword on GenerateHash, got: %v", err)
	}
	if _, err := ValidateHash("", "Str0ngP@ssw0rd!"); !errors.Is(err, ErrEmptyHash) {
		t.Fatalf("expected ErrEmptyHash on ValidateHash, got: %v", err)
	}
}
