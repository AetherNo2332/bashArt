package assets

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestMediaDescriptorWire(t *testing.T) {
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	key := bytes.Repeat([]byte{42}, 32)
	expiresAt := now.Add(3 * time.Minute)
	sealed, err := SealMediaDelivery(key, testMediaURL, expiresAt)
	if err != nil {
		t.Fatal(err)
	}
	other, err := SealMediaDelivery(key, testMediaURL, expiresAt)
	if err != nil {
		t.Fatal(err)
	}
	size := int64(0)
	desc := MediaDescriptor{Origin: MediaOriginDirect, ResourceID: "r1", MimeType: "image/png",
		SizeBytes: &size, SHA256: strings.Repeat("1", 64), Sealed: &sealed}
	wire, err := json.Marshal(desc)
	if err != nil || bytes.Contains(wire, []byte("cdn.example.com")) {
		t.Fatalf("descriptor: %s, %v", wire, err)
	}
	for _, fragment := range []string{`"origin":"direct"`, `"resourceId":"r1"`, `"mimeType":"image/png"`,
		`"sizeBytes":0`, `"sha256":"`, `"sealed":{"iv":"`, `"ciphertext":"`} {
		if !bytes.Contains(wire, []byte(fragment)) {
			t.Fatalf("descriptor %s lacks %s", wire, fragment)
		}
	}
	iv, err := base64.RawURLEncoding.DecodeString(sealed.IV)
	if err != nil || len(iv) != 12 || sealed.IV == other.IV {
		t.Fatalf("IV has invalid encoding, size or reuse: %q, %v", sealed.IV, err)
	}
	ciphertext, err := base64.RawURLEncoding.DecodeString(sealed.Ciphertext)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := mediaDeliveryGCM(key)
	if err != nil {
		t.Fatal(err)
	}
	plaintext, err := gcm.Open(nil, iv, ciphertext, []byte("bashart:media-descriptor:v1"))
	if err != nil || len(ciphertext)-len(plaintext) != 16 {
		t.Fatalf("expected an appended 128-bit GCM tag: %v", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(plaintext, &fields); err != nil || len(fields) != 3 {
		t.Fatalf("invalid plaintext fields: %s, %v", plaintext, err)
	}
	payload, err := OpenMediaDelivery(key, sealed, now)
	if err != nil || payload.URL != testMediaURL || payload.ExpiresAt != expiresAt.UnixMilli() {
		t.Fatalf("invalid opened payload: %+v, %v", payload, err)
	}
	secondPayload, err := OpenMediaDelivery(key, other, now)
	if err != nil || payload.Nonce == secondPayload.Nonce {
		t.Fatalf("second payload nonce reused: %v", err)
	}
	nonce, err := base64.RawURLEncoding.DecodeString(payload.Nonce)
	if err != nil || len(nonce) != 16 {
		t.Fatalf("invalid nonce: %q, %v", payload.Nonce, err)
	}
}

func TestOpenMediaDeliveryRejectsInvalidEnvelopes(t *testing.T) {
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	key := bytes.Repeat([]byte{42}, 32)
	expiresAt := now.Add(time.Second)
	sealed, err := SealMediaDelivery(key, "/api/resources/r1/file", expiresAt)
	if err != nil {
		t.Fatal(err)
	}
	ciphertext, err := base64.RawURLEncoding.DecodeString(sealed.Ciphertext)
	if err != nil {
		t.Fatal(err)
	}
	ciphertext[len(ciphertext)-1] ^= 1
	tampered := base64.RawURLEncoding.EncodeToString(ciphertext)
	for _, tc := range []struct {
		name   string
		key    []byte
		sealed SealedMediaDelivery
		now    time.Time
	}{
		{"wrong key", make([]byte, 32), sealed, now},
		{"short key", key[:16], sealed, now},
		{"padded IV", key, SealedMediaDelivery{sealed.IV + "=", sealed.Ciphertext}, now},
		{"short IV", key, SealedMediaDelivery{"AA", sealed.Ciphertext}, now},
		{"padded ciphertext", key, SealedMediaDelivery{sealed.IV, sealed.Ciphertext + "="}, now},
		{"truncated tag", key, SealedMediaDelivery{sealed.IV, "AA"}, now},
		{"changed tag", key, SealedMediaDelivery{sealed.IV, tampered}, now},
		{"expired", key, sealed, expiresAt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := OpenMediaDelivery(tc.key, tc.sealed, tc.now); err == nil {
				t.Fatal("invalid delivery accepted")
			}
		})
	}
}

func TestMediaDescriptorRejectsInvalidOriginAndDelivery(t *testing.T) {
	for _, origin := range []MediaOrigin{"", "buffer", MediaOriginCleaned} {
		if _, err := json.Marshal(MediaDescriptor{Origin: origin, Sealed: &SealedMediaDelivery{}}); err == nil {
			t.Fatalf("delivery accepted for origin %q", origin)
		}
	}
	for _, origin := range []MediaOrigin{MediaOriginStore, MediaOriginCleaned} {
		wire, err := json.Marshal(MediaDescriptor{Origin: origin})
		if err != nil || string(wire) != `{"origin":"`+string(origin)+`"}` {
			t.Fatalf("metadata-only descriptor = %s, %v", wire, err)
		}
	}
	key := make([]byte, 32)
	for _, rawURL := range []string{"javascript:alert(1)", "//other.example.com/file", "https://user:secret@example.com"} {
		if _, err := SealMediaDelivery(key, rawURL, time.Now()); err == nil {
			t.Fatal("invalid URL sealed")
		}
	}
}
