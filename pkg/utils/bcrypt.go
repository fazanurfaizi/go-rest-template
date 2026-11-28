package utils

import (
	"errors"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

const (
	MinPasswordBytes = 8
	MaxPasswordBytes = 72
)

var (
	ErrEmptyPassword = errors.New("password must not be empty")
	ErrEmptyHash     = errors.New("invalid credentials")
	ErrPassTooLong   = fmt.Errorf("password exceeds maximum length %d bytes", MaxPasswordBytes)
	ErrPassTooShort  = fmt.Errorf("password must be at least %d bytes", MinPasswordBytes)
)

func ValidatePasswordLength(password string) error {
	if password == "" {
		return ErrEmptyPassword
	}
	if len(password) < MinPasswordBytes {
		return ErrPassTooShort
	}
	if len(password) > MaxPasswordBytes {
		return ErrPassTooLong
	}
	return nil
}

func GenerateHash(password string) (string, error) {
	if err := ValidatePasswordLength(password); err != nil {
		return "", err
	}

	result, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return "", err
	}

	return string(result), nil
}

func ValidateHash(hash string, password string) (bool, error) {
	if hash == "" {
		return false, ErrEmptyHash
	}
	if password == "" {
		return false, ErrEmptyPassword
	}
	if len(password) > MaxPasswordBytes {
		return false, ErrPassTooLong
	}

	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	if err != nil {
		if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}
