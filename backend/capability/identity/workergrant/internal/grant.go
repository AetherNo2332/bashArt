// Package internal holds the pure grant token codec: key validation, the HMAC
// signature, the claims envelope and the nonce key.
package internal

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"bashart/backend/capability/identity/api"
)

// Grant policy constants.
const (
	TTL            = 5 * time.Minute
	ClockSkew      = 60 * time.Second
	MinKeyBytes    = 32
	MaxRunBody     = 2048
	MaxTaskBody    = 4096
	MaxTokenLength = 4096

	tokenPrefix = "bg1"
	nonceBytes  = 16

	runLeaseKind  = "run_lease"
	taskGrantKind = "task_grant"
)

// ErrMalformed classifies every shape problem of a presented token.
var ErrMalformed = errors.New("workergrant: malformed token")

// Key is one validated signing key.
type Key struct {
	ID     string
	Secret []byte
}

// Header is the public prefix of a token.
type Header struct {
	KeyID   string
	Payload string
}

// ValidateKeys enforces the key material rules: identifiers present and unique,
// secrets at least 32 bytes (HMAC-SHA256 needs a real secret, not a passphrase).
func ValidateKeys(primary, accepted []Key) error {
	if len(primary) == 0 {
		return fmt.Errorf("%w: no signing key", api.ErrInvalid)
	}
	seen := map[string]bool{}
	for _, keys := range [][]Key{primary, accepted} {
		for _, key := range keys {
			if strings.TrimSpace(key.ID) == "" {
				return fmt.Errorf("%w: signing key without id", api.ErrInvalid)
			}
			if seen[key.ID] {
				return fmt.Errorf("%w: duplicate signing key id %q", api.ErrInvalid, key.ID)
			}
			seen[key.ID] = true
			if len(key.Secret) < MinKeyBytes {
				return fmt.Errorf("%w: key %q secret is %d bytes, need at least %d", api.ErrInvalid, key.ID, len(key.Secret), MinKeyBytes)
			}
		}
	}
	return nil
}

// ValidateRequest enforces the kind/body rules before anything is signed.
func ValidateRequest(request api.GrantRequest) error {
	if strings.TrimSpace(request.UserID) == "" {
		return fmt.Errorf("%w: grant needs a user", api.ErrInvalid)
	}
	limit := BodyLimit(request.Kind)
	if limit == 0 {
		return fmt.Errorf("%w: unknown grant kind %q", api.ErrInvalid, request.Kind)
	}
	if len(request.Body) > limit {
		return fmt.Errorf("%w: body is %d bytes, cap is %d", api.ErrInvalid, len(request.Body), limit)
	}
	if request.Kind == runLeaseKind && strings.TrimSpace(request.RunID) == "" {
		return fmt.Errorf("%w: run lease needs a run id", api.ErrInvalid)
	}
	if request.Kind == taskGrantKind && strings.TrimSpace(request.TaskID) == "" {
		return fmt.Errorf("%w: task grant needs a task id", api.ErrInvalid)
	}
	return nil
}

// BodyLimit is the body size cap of one grant kind (0 for an unknown kind).
func BodyLimit(kind string) int {
	switch kind {
	case runLeaseKind:
		return MaxRunBody
	case taskGrantKind:
		return MaxTaskBody
	}
	return 0
}

// Nonce mints one 128-bit nonce.
func Nonce(rnd io.Reader) (string, error) {
	if rnd == nil {
		return "", fmt.Errorf("%w: no entropy source", api.ErrInvalid)
	}
	buf := make([]byte, nonceBytes)
	if _, err := io.ReadFull(rnd, buf); err != nil {
		return "", fmt.Errorf("%w: entropy: %v", api.ErrUnavailable, err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// BodyHash binds a grant to the payload the worker presents.
func BodyHash(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// Encode signs the claims with key and returns the wire token.
func Encode(key Key, claims api.Claims) (string, error) {
	body, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("%w: encode claims", api.ErrInvalid)
	}
	header := Header{KeyID: key.ID, Payload: base64.RawURLEncoding.EncodeToString(body)}
	signature := sign(key, header)
	return tokenPrefix + "." + header.KeyID + "." + header.Payload + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

// Decode splits a token into its header, claims and signature.
func Decode(raw string) (Header, api.Claims, []byte, error) {
	if raw == "" || len(raw) > MaxTokenLength {
		return Header{}, api.Claims{}, nil, fmt.Errorf("%w: length out of range", ErrMalformed)
	}
	parts := strings.Split(raw, ".")
	if len(parts) != 4 || parts[0] != tokenPrefix {
		return Header{}, api.Claims{}, nil, fmt.Errorf("%w: wrong envelope", ErrMalformed)
	}
	header := Header{KeyID: parts[1], Payload: parts[2]}
	payload, err := base64.RawURLEncoding.DecodeString(header.Payload)
	if err != nil {
		return Header{}, api.Claims{}, nil, fmt.Errorf("%w: payload is not base64url", ErrMalformed)
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[3])
	if err != nil {
		return Header{}, api.Claims{}, nil, fmt.Errorf("%w: signature is not base64url", ErrMalformed)
	}
	var claims api.Claims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return Header{}, api.Claims{}, nil, fmt.Errorf("%w: payload is not claims", ErrMalformed)
	}
	return header, claims, signature, nil
}

// Lookup finds a key id in the primary or accepted set.
func Lookup(primary, accepted []Key, keyID string) (Key, bool) {
	for _, keys := range [][]Key{primary, accepted} {
		for _, key := range keys {
			if key.ID == keyID {
				return key, true
			}
		}
	}
	return Key{}, false
}

// SignatureValid recomputes the HMAC over the published header.
func SignatureValid(key Key, header Header, signature []byte) bool {
	return hmac.Equal(sign(key, header), signature)
}

// NonceKey is the shared replay-ledger key of one nonce.
func NonceKey(nonce string) string { return "bashart:identity:grant:nonce:" + nonce }

func sign(key Key, header Header) []byte {
	mac := hmac.New(sha256.New, key.Secret)
	mac.Write([]byte(tokenPrefix))
	mac.Write([]byte("."))
	mac.Write([]byte(header.KeyID))
	mac.Write([]byte("."))
	mac.Write([]byte(header.Payload))
	return mac.Sum(nil)
}

// KeyID derives the published identifier of a key from its secret, so a key set
// can be rotated by swapping secrets without inventing ids by hand.
func KeyID(secret []byte) string {
	sum := sha256.Sum256(secret)
	return hex.EncodeToString(sum[:4])
}
