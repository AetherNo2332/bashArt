// Package internal holds the pure access primitives of the access subpackage:
// the sealed descriptor codec, the single signing window and the three-level
// object-storage setting fallback. No IO, no state.
package internal

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"bashart/backend/capability/assets/api"
)

// Descriptor is the sealed payload of a signed URL. It is encrypted, not just
// signed, so a client cannot read or forge the storage coordinates.
type Descriptor struct {
	ResourceID string
	UserID     string
	ObjectKey  string
	Mode       string
	ExpiresAt  time.Time
}

// KeySize is the AES-256 key length the capability requires.
const KeySize = 32

// aadLabel binds the ciphertext to the capability and the format version.
const aadLabel = "bashart/assets/descriptor/v1"

// Encode serialises a descriptor deterministically.
func Encode(d Descriptor) []byte {
	parts := []string{
		d.ResourceID,
		d.UserID,
		d.ObjectKey,
		d.Mode,
		strconv.FormatInt(d.ExpiresAt.UTC().Unix(), 10),
	}
	return []byte(strings.Join(parts, "\x00"))
}

// Decode parses the deterministic encoding.
func Decode(plain []byte) (Descriptor, error) {
	fields := strings.Split(string(plain), "\x00")
	if len(fields) != 5 {
		return Descriptor{}, fmt.Errorf("%w: descriptor has %d fields", api.ErrInvalidInput, len(fields))
	}
	unix, err := strconv.ParseInt(fields[4], 10, 64)
	if err != nil {
		return Descriptor{}, fmt.Errorf("%w: bad expiry", api.ErrInvalidInput)
	}
	return Descriptor{
		ResourceID: fields[0],
		UserID:     fields[1],
		ObjectKey:  fields[2],
		Mode:       fields[3],
		ExpiresAt:  time.Unix(unix, 0).UTC(),
	}, nil
}

// Seal encrypts a descriptor with AES-256-GCM. The nonce is derived from the key
// and the plaintext, so sealing the same descriptor twice yields the same token
// — that determinism is what makes a URL stable inside one signing window.
func Seal(key, plain []byte) (string, error) {
	if len(key) != KeySize {
		return "", fmt.Errorf("%w: seal key must be %d bytes", api.ErrInvalidInput, KeySize)
	}
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}
	nonce := deriveNonce(key, plain)
	sealed := gcm.Seal(nil, nonce, plain, []byte(aadLabel))
	out := make([]byte, 0, len(nonce)+len(sealed))
	out = append(out, nonce...)
	out = append(out, sealed...)
	return base64.RawURLEncoding.EncodeToString(out), nil
}

// Open authenticates and decrypts a token produced by Seal.
func Open(key []byte, token string) (Descriptor, error) {
	if len(key) != KeySize {
		return Descriptor{}, fmt.Errorf("%w: seal key must be %d bytes", api.ErrInvalidInput, KeySize)
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return Descriptor{}, fmt.Errorf("%w: descriptor is not base64url", api.ErrInvalidInput)
	}
	gcm, err := newGCM(key)
	if err != nil {
		return Descriptor{}, err
	}
	nonceSize := gcm.NonceSize()
	if len(raw) <= nonceSize {
		return Descriptor{}, fmt.Errorf("%w: descriptor is truncated", api.ErrInvalidInput)
	}
	plain, err := gcm.Open(nil, raw[:nonceSize], raw[nonceSize:], []byte(aadLabel))
	if err != nil {
		return Descriptor{}, fmt.Errorf("%w: descriptor authentication failed", api.ErrInvalidInput)
	}
	return Decode(plain)
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", api.ErrInvalidInput, err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", api.ErrInvalidInput, err)
	}
	return gcm, nil
}

// deriveNonce is HMAC-SHA256(key, label || plaintext)[:12]: unique per distinct
// plaintext under one key, and stable for a repeated plaintext.
func deriveNonce(key, plain []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("nonce"))
	mac.Write(plain)
	sum := mac.Sum(nil)
	return sum[:12]
}

// Window returns the start of the signing window that contains now and the
// expiry shared by every URL signed inside it. window = ttl / divisor.
func Window(now time.Time, ttl time.Duration, divisor int) (start, expiresAt time.Time) {
	if divisor <= 0 {
		divisor = 4
	}
	if ttl <= 0 {
		ttl = time.Hour
	}
	window := ttl / time.Duration(divisor)
	if window <= 0 {
		window = ttl
	}
	start = now.UTC().Truncate(window)
	return start, start.Add(ttl)
}

// Setting is one object-storage location plus its CDN base URL and the read-exit
// delivery policy decoded from the placement snapshot.
type Setting struct {
	Bucket     string
	Endpoint   string
	CDNBaseURL string
	Provider   string
	// Delivery policy: CDNAuthMode is "" / public / qiniu; RequireCDN forbids
	// an origin fallback; AllowPrivateProxy opens the private-origin proxy read.
	CDNAuthMode       string
	RequireCDN        bool
	AllowPrivateProxy bool
}

// Empty reports whether a level carries no location at all.
func (s Setting) Empty() bool { return s.Bucket == "" && s.Endpoint == "" }

// DeliveryPolicy is the read-exit delivery evaluation on the capability side;
// it mirrors the infra Delivery judgment without importing the leaf package.
type DeliveryPolicy struct {
	Provider          string
	CDNBaseURL        string
	CDNAuthMode       string
	RequireCDN        bool
	AllowPrivateProxy bool
}

// CDNEnabled reports whether a CDN fronts this placement: a non-empty CDN base
// URL plus a recognized public/qiniu auth mode.
func (p DeliveryPolicy) CDNEnabled() bool {
	if strings.TrimSpace(p.CDNBaseURL) == "" {
		return false
	}
	switch p.CDNAuthMode {
	case "public", "qiniu":
		return true
	}
	return false
}

// Validate rejects an unknown auth mode and the qiniu mode on a non-Kodo
// provider. It fails closed rather than producing an unclassified link.
func (p DeliveryPolicy) Validate() error {
	switch p.CDNAuthMode {
	case "", "public", "qiniu":
	default:
		return fmt.Errorf("%w: CDNAuthMode %q must be \"\", public or qiniu", api.ErrInvalidInput, p.CDNAuthMode)
	}
	if p.CDNAuthMode == "qiniu" && p.Provider != "qiniu" {
		return fmt.Errorf("%w: qiniu CDN auth mode applies only to the qiniu/Kodo provider, got %q", api.ErrInvalidInput, p.Provider)
	}
	return nil
}

// policy projects the setting onto the delivery policy.
func (s Setting) policy() DeliveryPolicy {
	return DeliveryPolicy{
		Provider:          s.Provider,
		CDNBaseURL:        s.CDNBaseURL,
		CDNAuthMode:       s.CDNAuthMode,
		RequireCDN:        s.RequireCDN,
		AllowPrivateProxy: s.AllowPrivateProxy,
	}
}

// Resolve applies the fallback over the supplied levels (Slice 1 wires
// StorageSetting -> System and passes an empty middle level per D12). When the
// levels disagree about where the bytes live, the CDN base URL is cleared: a
// CDN that serves a different bucket would 404 every read.
func Resolve(storage, history, system Setting) (Setting, error) {
	levels := []Setting{storage, history, system}
	chosen := Setting{}
	found := false
	for _, level := range levels {
		if level.Empty() {
			continue
		}
		chosen = level
		found = true
		break
	}
	if !found {
		return Setting{}, fmt.Errorf("%w: no object storage setting configured", api.ErrNotFound)
	}
	if chosen.Bucket == "" || chosen.Endpoint == "" {
		return Setting{}, fmt.Errorf("%w: object storage setting is incomplete", api.ErrInvalidInput)
	}
	consistent := true
	for _, level := range levels {
		if level.Empty() {
			continue
		}
		if level.Bucket != chosen.Bucket || level.Endpoint != chosen.Endpoint {
			consistent = false
			break
		}
	}
	if !consistent {
		chosen.CDNBaseURL = ""
	}
	return chosen, nil
}

// URL builds the read URL for an object. The sealed descriptor travels in the
// query string; the CDN base wins when the delivery policy fronts a CDN. A
// placement that RequireCDN but has no usable public CDN base fails closed:
// no silent origin fallback is minted here.
func URL(setting Setting, objectKey, token string) (string, error) {
	if objectKey == "" {
		return "", fmt.Errorf("%w: object key is required", api.ErrInvalidInput)
	}
	policy := setting.policy()
	if err := policy.Validate(); err != nil {
		return "", err
	}
	if policy.CDNEnabled() {
		return strings.TrimRight(setting.CDNBaseURL, "/") + "/" + strings.TrimLeft(objectKey, "/") + "?d=" + token, nil
	}
	if policy.RequireCDN {
		return "", fmt.Errorf("%w: CDN is required but no public CDN base URL is configured", api.ErrLocationUnavailable)
	}
	if setting.Endpoint == "" {
		return "", fmt.Errorf("%w: object storage endpoint is required", api.ErrInvalidInput)
	}
	base := strings.TrimRight(setting.Endpoint, "/")
	if setting.Bucket != "" {
		base += "/" + setting.Bucket
	}
	return base + "/" + strings.TrimLeft(objectKey, "/") + "?d=" + token, nil
}

// StoreError wraps a persistence failure in the capability sentinel.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, api.ErrStoreUnavailable) || errors.Is(err, api.ErrNotFound) {
		return err
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}
