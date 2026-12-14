package internal

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
)

func TestToken_Table(t *testing.T) {
	cases := []struct {
		name    string
		entropy []byte
		ok      bool
	}{
		{"enough_entropy", bytes.Repeat([]byte{1}, tokenBytes), true},
		{"zero_entropy", nil, false},
		{"short_entropy", bytes.Repeat([]byte{1}, tokenBytes-1), false},
	}
	for _, tc := range cases {
		var reader *bytes.Reader
		if tc.entropy == nil {
			reader = bytes.NewReader(nil)
		} else {
			reader = bytes.NewReader(tc.entropy)
		}
		token, err := Token(reader)
		if (err == nil) != tc.ok {
			t.Fatalf("%s: Token = %q %v", tc.name, token, err)
		}
		if tc.ok && (token == "" || strings.ContainsAny(token, "+/=")) {
			t.Fatalf("%s: token is not base64url: %q", tc.name, token)
		}
	}
	if _, err := Token(nil); err == nil {
		t.Fatal("nil reader accepted")
	}
}

func TestHashToken_IsTheOnlyStoredForm(t *testing.T) {
	raw := "plain-token"
	sum := sha256.Sum256([]byte(raw))
	if got := HashToken(raw); got != hex.EncodeToString(sum[:]) {
		t.Fatalf("hash token = %q", got)
	}
	if HashToken(raw) == raw {
		t.Fatal("hash token equals the token")
	}
	if HashToken("a") == HashToken("b") {
		t.Fatal("hash token collides")
	}
}

func TestLifetimeConstants(t *testing.T) {
	if DefaultTTL != 24*time.Hour || MaxTTL != 30*24*time.Hour {
		t.Fatalf("ttl constants = %s / %s", DefaultTTL, MaxTTL)
	}
	if MaxTokenLength != 128 || StatusActive != "active" {
		t.Fatalf("token length / status = %d / %q", MaxTokenLength, StatusActive)
	}
}

func TestStoreError_Table(t *testing.T) {
	cases := []struct {
		name  string
		in    error
		is    error
		check func(error) bool
	}{
		{"nil", nil, nil, func(err error) bool { return err == nil }},
		{"sentinel_passthrough", api.ErrUnauthenticated, api.ErrUnauthenticated, func(err error) bool { return errors.Is(err, api.ErrUnauthenticated) }},
		{"foreign_error_is_unavailable", errors.New("driver down"), api.ErrUnavailable, func(err error) bool { return errors.Is(err, api.ErrUnavailable) }},
	}
	for _, tc := range cases {
		got := StoreError(tc.in)
		if !tc.check(got) {
			t.Fatalf("%s: StoreError = %v", tc.name, got)
		}
		if tc.in != nil && errors.Is(got, tc.is) == false {
			t.Fatalf("%s: classification lost", tc.name)
		}
	}
}
