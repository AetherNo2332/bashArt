package assets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"
)

const MediaDescriptorAAD = "bashart:media-descriptor:v1"

var mediaBase64 = base64.RawURLEncoding.Strict()

type SealedMediaDelivery struct {
	IV         string `json:"iv"`
	Ciphertext string `json:"ciphertext"`
}

type MediaDeliveryPayload struct {
	URL       string `json:"url"`
	ExpiresAt int64  `json:"expiresAt"`
	Nonce     string `json:"nonce"`
}

// SealMediaDelivery takes a browser delivery key supplied by the caller.
// The URL can be an upstream absolute URL or our origin-relative resource URL.
func SealMediaDelivery(key []byte, rawURL string, expiresAt time.Time) (SealedMediaDelivery, error) {
	gcm, err := mediaDeliveryGCM(key)
	if err != nil {
		return SealedMediaDelivery{}, err
	}
	if !validMediaDeliveryURL(rawURL) || expiresAt.UnixMilli() <= 0 {
		return SealedMediaDelivery{}, errors.New("invalid media delivery URL or expiry")
	}
	iv := make([]byte, gcm.NonceSize())
	nonce := make([]byte, 16)
	rand.Read(iv)
	rand.Read(nonce)

	plaintext, err := json.Marshal(MediaDeliveryPayload{
		URL:       rawURL,
		ExpiresAt: expiresAt.UnixMilli(),
		Nonce:     mediaBase64.EncodeToString(nonce),
	})
	if err != nil {
		return SealedMediaDelivery{}, err
	}
	ciphertext := gcm.Seal(nil, iv, plaintext, []byte(MediaDescriptorAAD))
	return SealedMediaDelivery{
		IV:         mediaBase64.EncodeToString(iv),
		Ciphertext: mediaBase64.EncodeToString(ciphertext),
	}, nil
}

// OpenMediaDelivery authenticates and decodes a descriptor delivery, and
// rejects expired payloads at the same millisecond precision as the wire.
func OpenMediaDelivery(key []byte, sealed SealedMediaDelivery, now time.Time) (MediaDeliveryPayload, error) {
	gcm, err := mediaDeliveryGCM(key)
	if err != nil {
		return MediaDeliveryPayload{}, err
	}
	iv, err := decodeMediaBase64(sealed.IV)
	if err != nil || len(iv) != gcm.NonceSize() {
		return MediaDeliveryPayload{}, errors.New("invalid media delivery IV")
	}
	ciphertext, err := decodeMediaBase64(sealed.Ciphertext)
	if err != nil || len(ciphertext) <= gcm.Overhead() {
		return MediaDeliveryPayload{}, errors.New("invalid media delivery ciphertext")
	}
	plaintext, err := gcm.Open(nil, iv, ciphertext, []byte(MediaDescriptorAAD))
	if err != nil {
		return MediaDeliveryPayload{}, errors.New("media delivery authentication failed")
	}
	var payload MediaDeliveryPayload
	if err := json.Unmarshal(plaintext, &payload); err != nil || !validMediaDeliveryURL(payload.URL) {
		return MediaDeliveryPayload{}, errors.New("invalid media delivery payload")
	}
	nonce, err := decodeMediaBase64(payload.Nonce)
	if err != nil || len(nonce) == 0 {
		return MediaDeliveryPayload{}, errors.New("invalid media delivery nonce")
	}
	if payload.ExpiresAt <= 0 || payload.ExpiresAt <= now.UnixMilli() {
		return MediaDeliveryPayload{}, errors.New("media delivery expired")
	}
	return payload, nil
}

func mediaDeliveryGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errors.New("media delivery requires a 256-bit key")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func decodeMediaBase64(encoded string) ([]byte, error) {
	if strings.ContainsAny(encoded, "\r\n") {
		return nil, errors.New("invalid media base64url encoding")
	}
	return mediaBase64.DecodeString(encoded)
}

func validMediaDeliveryURL(raw string) bool {
	if mediaHTTPURL(raw) != nil {
		return true
	}
	if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") || strings.ContainsAny(raw, "\\ \t\r\n") {
		return false
	}
	parsed, err := url.Parse(raw)
	return err == nil && parsed.Fragment == ""
}
