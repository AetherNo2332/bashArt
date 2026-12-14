package internal

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
)

func key(id string, size int) Key {
	secret := make([]byte, size)
	for i := range secret {
		secret[i] = byte(i) + id[i%len(id)]
	}
	return Key{ID: id, Secret: secret}
}

func TestValidateKeys_Table(t *testing.T) {
	cases := []struct {
		name     string
		primary  []Key
		accepted []Key
		ok       bool
	}{
		{"single_32_byte_key", []Key{key("k1", 32)}, nil, true},
		{"empty_primary", nil, []Key{key("k1", 32)}, false},
		{"weak_secret", []Key{key("k1", 31)}, nil, false},
		{"missing_id", []Key{{Secret: make([]byte, 32)}}, nil, false},
		{"duplicate_id", []Key{key("k1", 32), key("k1", 32)}, nil, false},
		{"rotating_out_key", []Key{key("k2", 32)}, []Key{key("k1", 32)}, true},
		{"duplicate_across_sets", []Key{key("k1", 32)}, []Key{key("k1", 32)}, false},
	}
	for _, tc := range cases {
		err := ValidateKeys(tc.primary, tc.accepted)
		if (err == nil) != tc.ok {
			t.Fatalf("%s: ValidateKeys = %v, want ok=%v", tc.name, err, tc.ok)
		}
	}
}

func TestValidateRequest_Table(t *testing.T) {
	cases := []struct {
		name    string
		request api.GrantRequest
		ok      bool
	}{
		{"run_lease", api.GrantRequest{Kind: "run_lease", RunID: "r1", UserID: "u1"}, true},
		{"task_grant", api.GrantRequest{Kind: "task_grant", TaskID: "t1", UserID: "u1"}, true},
		{"unknown_kind", api.GrantRequest{Kind: "other", UserID: "u1"}, false},
		{"no_user", api.GrantRequest{Kind: "run_lease", RunID: "r1"}, false},
		{"run_lease_without_run", api.GrantRequest{Kind: "run_lease", UserID: "u1"}, false},
		{"task_grant_without_task", api.GrantRequest{Kind: "task_grant", UserID: "u1"}, false},
		{"run_body_at_cap", api.GrantRequest{Kind: "run_lease", RunID: "r1", UserID: "u1", Body: make([]byte, MaxRunBody)}, true},
		{"run_body_over_cap", api.GrantRequest{Kind: "run_lease", RunID: "r1", UserID: "u1", Body: make([]byte, MaxRunBody+1)}, false},
		{"task_body_over_cap", api.GrantRequest{Kind: "task_grant", TaskID: "t1", UserID: "u1", Body: make([]byte, MaxTaskBody+1)}, false},
	}
	for _, tc := range cases {
		err := ValidateRequest(tc.request)
		if (err == nil) != tc.ok {
			t.Fatalf("%s: ValidateRequest = %v, want ok=%v", tc.name, err, tc.ok)
		}
	}
}

func TestEncodeDecode_RoundTripsClaims(t *testing.T) {
	signer := key("k1", 32)
	claims := api.Claims{
		Kind: "run_lease", RunID: "r1", UserID: "u1", Nonce: "n1",
		BodyHash: BodyHash([]byte("body")),
		IssuedAt: time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC), ExpiresAt: time.Date(2026, 12, 14, 12, 5, 0, 0, time.UTC),
	}
	token, err := Encode(signer, claims)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	header, decoded, signature, err := Decode(token)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if header.KeyID != "k1" || decoded.RunID != "r1" || decoded.Nonce != "n1" {
		t.Fatalf("decoded = %+v %+v", header, decoded)
	}
	if !SignatureValid(signer, header, signature) {
		t.Fatal("signature does not verify")
	}
	if BodyHash([]byte("body")) == BodyHash([]byte("other")) {
		t.Fatal("body hash collides")
	}
}

func TestDecode_RejectsMalformedTokens(t *testing.T) {
	valid, err := Encode(key("k1", 32), api.Claims{Kind: "run_lease", UserID: "u1"})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	parts := strings.Split(valid, ".")
	cases := []struct {
		name  string
		token string
	}{
		{"empty", ""},
		{"too_long", strings.Repeat("a", MaxTokenLength+1)},
		{"two_parts", "bg1.payload"},
		{"wrong_prefix", "bg2.k1.payload.sig"},
		{"bad_payload", "bg1.k1.!!!.sig"},
		{"bad_signature", "bg1.k1." + parts[2] + ".!!!"},
		{"payload_not_json", "bg1.k1." + base64.RawURLEncoding.EncodeToString([]byte("not-json")) + ".c2ln"},
	}
	for _, tc := range cases {
		if _, _, _, err := Decode(tc.token); err == nil {
			t.Fatalf("%s: malformed token accepted", tc.name)
		}
	}
}

func TestLookup_FindsPrimaryAndAcceptedKeys(t *testing.T) {
	primary := []Key{key("k2", 32)}
	accepted := []Key{key("k1", 32)}
	if found, ok := Lookup(primary, accepted, "k2"); !ok || found.ID != "k2" {
		t.Fatalf("primary lookup = %+v %v", found, ok)
	}
	if found, ok := Lookup(primary, accepted, "k1"); !ok || found.ID != "k1" {
		t.Fatalf("accepted lookup = %+v %v", found, ok)
	}
	if _, ok := Lookup(primary, accepted, "k9"); ok {
		t.Fatal("unknown key id found")
	}
}

func TestKeyID_IsStableAndSecretDerived(t *testing.T) {
	first := KeyID(bytes.Repeat([]byte{1}, 32))
	if first != KeyID(bytes.Repeat([]byte{1}, 32)) {
		t.Fatal("key id is not deterministic")
	}
	if first == KeyID(bytes.Repeat([]byte{2}, 32)) {
		t.Fatal("different secrets share an id")
	}
	if first == "" || len(first) != 8 {
		t.Fatalf("key id = %q", first)
	}
}

func TestNonce_IsRandomAndNonEmpty(t *testing.T) {
	first, err := Nonce(bytes.NewReader(bytes.Repeat([]byte{4}, 16)))
	if err != nil || first == "" {
		t.Fatalf("nonce = %q %v", first, err)
	}
	if _, err := Nonce(nil); err == nil {
		t.Fatal("nil entropy accepted")
	}
	nonceKey := NonceKey("abc")
	if nonceKey == "" || !strings.HasSuffix(nonceKey, "abc") {
		t.Fatalf("nonce key = %q", nonceKey)
	}
}

func TestSignatureValid_RejectsAnotherKey(t *testing.T) {
	header := Header{KeyID: "k1", Payload: base64.RawURLEncoding.EncodeToString([]byte("payload"))}
	mac := hmac.New(sha256.New, key("k1", 32).Secret)
	mac.Write([]byte("bg1.k1." + header.Payload))
	signature := mac.Sum(nil)
	if !SignatureValid(key("k1", 32), header, signature) {
		t.Fatal("own signature rejected")
	}
	if SignatureValid(key("k2", 32), header, signature) {
		t.Fatal("foreign key verified")
	}
}
