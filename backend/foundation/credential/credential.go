// Package credential is the platform's secret-at-rest codec: AES-256-GCM with a
// fresh random nonce, a versioned token prefix and caller-supplied associated
// data that binds a ciphertext to the field that stores it. It carries no
// business semantics and no key management: the composition root owns where the
// key comes from and every caller owns which field a token belongs to.
package credential

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
)

// KeySize is the AES-256 key length required by Seal and Open.
const KeySize = 32

// Prefix versions the token format. Tokens are "enc:v1:" followed by the
// unpadded base64url encoding of nonce || ciphertext || GCM tag.
const Prefix = "enc:v1:"

// Errors returned by this package. Callers classify them without parsing text.
var (
	ErrInvalidKey  = errors.New("credential: key must be 32 bytes")
	ErrAssociation = errors.New("credential: association is required")
	ErrMalformed   = errors.New("credential: token is malformed")
	ErrNotSealed   = errors.New("credential: value is not a sealed token")
	ErrAuthFailed  = errors.New("credential: token authentication failed")
)

// IsSealed reports whether value carries this codec's token prefix. A legacy
// plaintext value (for example an SMTP password written before encryption was
// introduced) returns false and can be migrated by the caller.
func IsSealed(value string) bool {
	return strings.HasPrefix(value, Prefix)
}

// Seal encrypts plaintext with AES-256-GCM. association is authenticated but
// not stored; Open must receive the same value or authentication fails. Every
// call draws a fresh random nonce, so sealing the same plaintext twice yields
// two different tokens.
func Seal(key []byte, association, plaintext string) (string, error) {
	if len(key) != KeySize {
		return "", ErrInvalidKey
	}
	if association == "" {
		return "", ErrAssociation
	}
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("credential: nonce: %w", err)
	}
	sealed := gcm.Seal(nil, nonce, []byte(plaintext), []byte(association))
	out := make([]byte, 0, len(nonce)+len(sealed))
	out = append(out, nonce...)
	out = append(out, sealed...)
	return Prefix + base64.RawURLEncoding.EncodeToString(out), nil
}

// Open authenticates and decrypts one token produced by Seal. A token from a
// different key, a different association, or one that has been tampered with
// fails with ErrAuthFailed; malformed encoding fails with ErrMalformed.
func Open(key []byte, association, token string) (string, error) {
	if len(key) != KeySize {
		return "", ErrInvalidKey
	}
	if association == "" {
		return "", ErrAssociation
	}
	if !IsSealed(token) {
		return "", ErrNotSealed
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(token, Prefix))
	if err != nil {
		return "", ErrMalformed
	}
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}
	nonceSize := gcm.NonceSize()
	if len(raw) < nonceSize+gcm.Overhead() {
		return "", ErrMalformed
	}
	plain, err := gcm.Open(nil, raw[:nonceSize], raw[nonceSize:], []byte(association))
	if err != nil {
		return "", ErrAuthFailed
	}
	return string(plain), nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidKey, err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("credential: gcm: %w", err)
	}
	return gcm, nil
}
