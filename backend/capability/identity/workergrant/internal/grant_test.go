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
		{"control_grant", api.GrantRequest{Kind: "control_grant", UserID: "u1", OwnerUserID: "u1", TargetKind: "run", TargetID: "r1", Epoch: 1, Capabilities: []api.Capability{"read"}}, true},
		{"control_without_owner", api.GrantRequest{Kind: "control_grant", UserID: "u1", TargetKind: "run", TargetID: "r1", Epoch: 1, Capabilities: []api.Capability{"read"}}, false},
		{"control_subject_not_owner", api.GrantRequest{Kind: "control_grant", UserID: "u2", OwnerUserID: "u1", TargetKind: "run", TargetID: "r1", Epoch: 1, Capabilities: []api.Capability{"read"}}, false},
		{"control_without_target_kind", api.GrantRequest{Kind: "control_grant", UserID: "u1", OwnerUserID: "u1", TargetID: "r1", Epoch: 1, Capabilities: []api.Capability{"read"}}, false},
		{"control_without_target_id", api.GrantRequest{Kind: "control_grant", UserID: "u1", OwnerUserID: "u1", TargetKind: "run", Epoch: 1, Capabilities: []api.Capability{"read"}}, false},
		{"control_without_epoch", api.GrantRequest{Kind: "control_grant", UserID: "u1", OwnerUserID: "u1", TargetKind: "run", TargetID: "r1", Capabilities: []api.Capability{"read"}}, false},
		{"control_without_capability", api.GrantRequest{Kind: "control_grant", UserID: "u1", OwnerUserID: "u1", TargetKind: "run", TargetID: "r1", Epoch: 1}, false},
		{"control_manage_capability", api.GrantRequest{Kind: "control_grant", UserID: "u1", OwnerUserID: "u1", TargetKind: "run", TargetID: "r1", Epoch: 1, Capabilities: []api.Capability{"read", "manage"}}, false},
		{"control_admin_capability", api.GrantRequest{Kind: "control_grant", UserID: "u1", OwnerUserID: "u1", TargetKind: "run", TargetID: "r1", Epoch: 1, Capabilities: []api.Capability{"admin"}}, false},
		{"control_body_rejected", api.GrantRequest{Kind: "control_grant", UserID: "u1", OwnerUserID: "u1", TargetKind: "run", TargetID: "r1", Epoch: 1, Capabilities: []api.Capability{"read"}, Body: []byte("x")}, false},
		{"control_run_id_rejected", api.GrantRequest{Kind: "control_grant", UserID: "u1", OwnerUserID: "u1", TargetKind: "run", TargetID: "r1", Epoch: 1, Capabilities: []api.Capability{"read"}, RunID: "r1"}, false},
		{"control_task_id_rejected", api.GrantRequest{Kind: "control_grant", UserID: "u1", OwnerUserID: "u1", TargetKind: "run", TargetID: "r1", Epoch: 1, Capabilities: []api.Capability{"read"}, TaskID: "t1"}, false},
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

func TestValidateControlClaims_Table(t *testing.T) {
	issued := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	base := api.Claims{
		Kind: "control_grant", UserID: "u1", GrantID: "g1", OwnerUserID: "u1",
		TargetKind: "run", TargetID: "r1", Epoch: 2,
		Capabilities: []api.Capability{"read", "write"},
		IssuedAt:     issued, ExpiresAt: issued.Add(ControlTTL),
	}
	cases := []struct {
		name   string
		mutate func(*api.Claims)
		ok     bool
	}{
		{"read_write_24h", func(c *api.Claims) {}, true},
		{"read_only_24h", func(c *api.Claims) { c.Capabilities = []api.Capability{"read"} }, true},
		{"worker_kind", func(c *api.Claims) { c.Kind = "run_lease" }, false},
		{"empty_kind", func(c *api.Claims) { c.Kind = "" }, false},
		{"missing_grant_id", func(c *api.Claims) { c.GrantID = "" }, false},
		{"missing_subject", func(c *api.Claims) { c.UserID = "" }, false},
		{"missing_owner", func(c *api.Claims) { c.OwnerUserID = "" }, false},
		{"subject_not_owner", func(c *api.Claims) { c.UserID = "u2" }, false},
		{"missing_target_kind", func(c *api.Claims) { c.TargetKind = "" }, false},
		{"missing_target_id", func(c *api.Claims) { c.TargetID = "" }, false},
		{"zero_epoch", func(c *api.Claims) { c.Epoch = 0 }, false},
		{"negative_epoch", func(c *api.Claims) { c.Epoch = -1 }, false},
		{"no_capabilities", func(c *api.Claims) { c.Capabilities = nil }, false},
		{"unknown_capability", func(c *api.Claims) { c.Capabilities = []api.Capability{"read", "manage"} }, false},
		{"admin_capability", func(c *api.Claims) { c.Capabilities = []api.Capability{"admin"} }, false},
		{"no_issued_at", func(c *api.Claims) { c.IssuedAt = time.Time{} }, false},
		{"no_expires_at", func(c *api.Claims) { c.ExpiresAt = time.Time{} }, false},
		{"five_minute_lifetime", func(c *api.Claims) { c.ExpiresAt = c.IssuedAt.Add(TTL) }, false},
		{"forty_eight_hour_lifetime", func(c *api.Claims) { c.ExpiresAt = c.IssuedAt.Add(48 * time.Hour) }, false},
		{"expired_is_structurally_fine", func(c *api.Claims) {
			c.IssuedAt = issued.Add(-48 * time.Hour)
			c.ExpiresAt = issued.Add(-24 * time.Hour)
		}, true},
	}
	for _, tc := range cases {
		claims := base
		claims.Capabilities = append([]api.Capability(nil), base.Capabilities...)
		tc.mutate(&claims)
		err := ValidateControlClaims(claims)
		if (err == nil) != tc.ok {
			t.Fatalf("%s: ValidateControlClaims = %v, want ok=%v", tc.name, err, tc.ok)
		}
	}
}

func TestControlGrantHelpers(t *testing.T) {
	if !IsControlGrantKind("control_grant") || IsControlGrantKind("run_lease") || IsControlGrantKind("") {
		t.Fatal("IsControlGrantKind table is wrong")
	}
	if !IsGrantableCapability("read") || !IsGrantableCapability("write") {
		t.Fatal("read/write must be grantable")
	}
	for _, capability := range []api.Capability{"manage", "admin", "", "Read"} {
		if IsGrantableCapability(capability) {
			t.Fatalf("capability %q must not be grantable", capability)
		}
	}
	id, err := GrantID(bytes.NewReader(bytes.Repeat([]byte{5}, 16)))
	if err != nil || id == "" || len(id) != 22 {
		t.Fatalf("GrantID = %q, %v (want 22 base64url chars)", id, err)
	}
	other, err := GrantID(bytes.NewReader(bytes.Repeat([]byte{6}, 16)))
	if err != nil || other == id {
		t.Fatalf("GrantID is not random-looking: %q vs %q, %v", id, other, err)
	}
	if _, err := GrantID(nil); err == nil {
		t.Fatal("GrantID accepted a nil entropy source")
	}
	if _, err := GrantID(bytes.NewReader(make([]byte, 4))); err == nil {
		t.Fatal("GrantID accepted a short entropy read")
	}
	if got := RevokedKey("g1"); got != "bashart:identity:control-grant:revoked:g1" {
		t.Fatalf("RevokedKey = %q", got)
	}
}
