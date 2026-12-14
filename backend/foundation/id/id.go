// Package id generates and validates identifiers without any global state:
// the randomness source and the clock are injected, which makes UUID and
// idempotency-key tests deterministic under -race.
package id

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// Deps is the package's complete dependency statement.
type Deps struct {
	Now  func() time.Time
	Rand io.Reader
}

// Gen is an immutable generator.
type Gen struct {
	now  func() time.Time
	rand io.Reader
}

// ErrMissingDep is returned when a generator is built without a time or random source.
var ErrMissingDep = errors.New("id: Deps.Now and Deps.Rand are required")

// New validates and freezes the generator.
func New(deps Deps) (*Gen, error) {
	if deps.Now == nil || deps.Rand == nil {
		return nil, ErrMissingDep
	}
	return &Gen{now: deps.Now, rand: deps.Rand}, nil
}

// UUIDv7 returns a time-ordered UUID version 7.
func (g *Gen) UUIDv7() (string, error) {
	var b [16]byte
	ms := uint64(g.now().UnixMilli())
	b[0] = byte(ms >> 40)
	b[1] = byte(ms >> 32)
	b[2] = byte(ms >> 24)
	b[3] = byte(ms >> 16)
	b[4] = byte(ms >> 8)
	b[5] = byte(ms)
	if _, err := io.ReadFull(g.rand, b[6:]); err != nil {
		return "", fmt.Errorf("id: read randomness: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x70
	b[8] = (b[8] & 0x3f) | 0x80
	return formatUUID(b), nil
}

// UUIDv4 returns a random UUID version 4.
func (g *Gen) UUIDv4() (string, error) {
	var b [16]byte
	if _, err := io.ReadFull(g.rand, b[:]); err != nil {
		return "", fmt.Errorf("id: read randomness: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return formatUUID(b), nil
}

// Token returns n random bytes hex-encoded (2n characters).
func (g *Gen) Token(n int) (string, error) {
	if n <= 0 || n > 64 {
		return "", fmt.Errorf("id: token size %d out of range", n)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(g.rand, buf); err != nil {
		return "", fmt.Errorf("id: read randomness: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// HashHex is a length-prefixed SHA-256 over parts, so ("ab","c") and ("a","bc")
// differ. It is the one hashing rule for upload keys and idempotency keys.
func HashHex(parts ...string) string {
	h := sha256.New()
	var lenBuf [8]byte
	for _, p := range parts {
		binary.BigEndian.PutUint64(lenBuf[:], uint64(len(p)))
		h.Write(lenBuf[:])
		h.Write([]byte(p))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// UploadKey derives the idempotent key of one upload from its owner and bytes.
func UploadKey(userID, declaredName string, size int64) string {
	return HashHex("upload", userID, declaredName, strconv.FormatInt(size, 10))
}

// IdempotencyKey derives the replay key of one operation.
func IdempotencyKey(scope, operation, principalID, clientKey string) string {
	return HashHex("idem", scope, operation, principalID, clientKey)
}

// Valid reports whether s is a canonical lowercase UUID (v4 or v7 layout).
func Valid(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if !isLowerHex(rune(r)) {
				return false
			}
		}
	}
	switch s[14] {
	case '4', '7':
	default:
		return false
	}
	switch s[19] {
	case '8', '9', 'a', 'b':
	default:
		return false
	}
	return true
}

// IsHex64 reports whether s is a lowercase SHA-256 hex digest.
func IsHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !isLowerHex(r) {
			return false
		}
	}
	return true
}

func isLowerHex(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')
}

func formatUUID(b [16]byte) string {
	dst := make([]byte, 36)
	hex.Encode(dst[0:8], b[0:4])
	dst[8] = '-'
	hex.Encode(dst[9:13], b[4:6])
	dst[13] = '-'
	hex.Encode(dst[14:18], b[6:8])
	dst[18] = '-'
	hex.Encode(dst[19:23], b[8:10])
	dst[23] = '-'
	hex.Encode(dst[24:36], b[10:16])
	return string(dst)
}

// TrimKey normalises an idempotency key sent by a client.
func TrimKey(raw string) string { return strings.TrimSpace(raw) }
