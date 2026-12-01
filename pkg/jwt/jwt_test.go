package jwt

import (
	"errors"
	"net/http/httptest"
	"testing"
)

func TestExtractBearerToken(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		nilRequest bool
		setHeader  bool
		header     string
		want       string
		wantErr    bool
	}{
		{
			name:       "nil request",
			nilRequest: true,
			wantErr:    true,
		},
		{
			name:    "missing header",
			wantErr: true,
		},
		{
			name:      "empty header",
			setHeader: true,
			header:    "",
			wantErr:   true,
		},
		{
			name:      "wrong scheme",
			setHeader: true,
			header:    "Basic dXNlcjpwYXNz",
			wantErr:   true,
		},
		{
			name:      "scheme only",
			setHeader: true,
			header:    "Bearer",
			wantErr:   true,
		},
		{
			name:      "empty token",
			setHeader: true,
			header:    "Bearer ",
			wantErr:   true,
		},
		{
			name:      "valid token",
			setHeader: true,
			header:    "Bearer abc.def.ghi",
			want:      "abc.def.ghi",
		},
		{
			name:      "lowercase scheme",
			setHeader: true,
			header:    "bearer abc.def.ghi",
			want:      "abc.def.ghi",
		},
		{
			name:      "uppercase scheme",
			setHeader: true,
			header:    "BEARER abc.def.ghi",
			want:      "abc.def.ghi",
		},
		{
			name:      "multiple spaces after scheme",
			setHeader: true,
			header:    "Bearer  abc.def.ghi",
			want:      "abc.def.ghi",
		},
		{
			name:      "surrounding whitespace",
			setHeader: true,
			header:    "  Bearer abc.def.ghi  ",
			want:      "abc.def.ghi",
		},
		{
			name:      "space inside token",
			setHeader: true,
			header:    "Bearer abc def",
			wantErr:   true,
		},
		{
			name:      "tab instead of space",
			setHeader: true,
			header:    "Bearer\tabc.def.ghi",
			wantErr:   true,
		},
		{
			name:      "tab inside token",
			setHeader: true,
			header:    "Bearer abc\tdef",
			wantErr:   true,
		},
		{
			name:      "newline inside token",
			setHeader: true,
			header:    "Bearer abc\ndef",
			wantErr:   true,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if tt.nilRequest {
				token, err := ExtractBearerToken(nil)
				assertBearerResult(t, token, err, tt.want, tt.wantErr)
				return
			}

			req := httptest.NewRequest("GET", "/protected", nil)
			if tt.setHeader {
				req.Header.Set("Authorization", tt.header)
			}

			token, err := ExtractBearerToken(req)
			assertBearerResult(t, token, err, tt.want, tt.wantErr)
		})
	}
}

func TestExtractBearerTokenErrorIsMissingAuthHeader(t *testing.T) {
	t.Parallel()

	req := httptest.NewRequest("GET", "/protected", nil)
	req.Header.Set("Authorization", "Basic dXNlcjpwYXNz")

	_, err := ExtractBearerToken(req)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, ErrMissingAuthHeader) {
		t.Fatalf("error = %v, want %v", err, ErrMissingAuthHeader)
	}
}

func assertBearerResult(t *testing.T, token string, err error, want string, wantErr bool) {
	t.Helper()

	if wantErr {
		if err == nil {
			t.Fatalf("expected error, got token %q", token)
		}
		if !errors.Is(err, ErrMissingAuthHeader) {
			t.Fatalf("error = %v, want %v", err, ErrMissingAuthHeader)
		}
		return
	}

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if token != want {
		t.Fatalf("token = %q, want %q", token, want)
	}
}
