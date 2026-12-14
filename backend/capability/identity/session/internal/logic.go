// Package internal holds the pure algorithms of the session subpackage: token
// minting, token hashing and error classification. No IO, no state.
package internal

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"

	"bashart/backend/capability/identity/api"
)

// Lifetime bounds. A session lives at most 30 days; the default is 24 hours.
const (
	DefaultTTL     = 24 * time.Hour
	MaxTTL         = 30 * 24 * time.Hour
	MaxTokenLength = 128
	tokenBytes     = 32
)

// StatusActive is the only account status a session may resolve to.
const StatusActive = "active"

// Random returns the process entropy source (crypto/rand.Reader).
func Random() io.Reader { return rand.Reader }

// Token mints a 256-bit token. The token is returned to the client once and only
// its hash is persisted.
func Token(rnd io.Reader) (string, error) {
	if rnd == nil {
		return "", fmt.Errorf("%w: no entropy source", api.ErrInvalid)
	}
	buf := make([]byte, tokenBytes)
	if _, err := io.ReadFull(rnd, buf); err != nil {
		return "", fmt.Errorf("%w: entropy: %v", api.ErrUnavailable, err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// HashToken is the only persisted representation of a session token.
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// StoreError wraps a persistence failure in the capability's own sentinel so the
// caller never parses driver strings.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, api.ErrUnauthenticated) || errors.Is(err, api.ErrDenied) ||
		errors.Is(err, api.ErrConflict) || errors.Is(err, api.ErrUnavailable) ||
		errors.Is(err, api.ErrInvalid) || errors.Is(err, api.ErrRateLimited) {
		return err
	}
	return fmt.Errorf("%w: %v", api.ErrUnavailable, err)
}
