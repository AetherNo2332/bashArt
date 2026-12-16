package workergrant

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
	grantcodec "bashart/backend/capability/identity/workergrant/internal"
)

type memoryReplay struct {
	seen      map[string]bool
	existsErr error
}

func newMemoryReplay() *memoryReplay { return &memoryReplay{seen: map[string]bool{}} }

func (m *memoryReplay) Remember(_ context.Context, key string, _ time.Duration) (bool, error) {
	if m.seen[key] {
		return false, nil
	}
	m.seen[key] = true
	return true, nil
}

func (m *memoryReplay) Exists(_ context.Context, key string) (bool, error) {
	if m.existsErr != nil {
		return false, m.existsErr
	}
	return m.seen[key], nil
}

var now = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

func secret(fill byte) []byte { return bytes.Repeat([]byte{fill}, 32) }

func newGrants(t *testing.T, keys []Key, accepted []Key) (*T, *memoryReplay) {
	t.Helper()
	replay := newMemoryReplay()
	grants, err := New(Deps{
		Keys:         keys,
		AcceptedKeys: accepted,
		Replay:       replay,
		Now:          func() time.Time { return now },
		Rand:         bytes.NewReader(bytes.Repeat([]byte{9}, 64)),
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return grants, replay
}

func TestIssueVerify_RoundTripsAndBindsTheBody(t *testing.T) {
	grants, _ := newGrants(t, []Key{{ID: "k1", Secret: secret(1)}}, nil)
	body := []byte(`{"run":"r1"}`)
	grant, err := grants.Issue(context.Background(), api.GrantRequest{
		Kind: RunLeaseKind, RunID: "r1", UserID: "u1", Body: body,
	})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	claims, err := grants.Verify(context.Background(), grant.Token, body)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if claims.RunID != "r1" || claims.UserID != "u1" || claims.Kind != RunLeaseKind {
		t.Fatalf("claims = %+v", claims)
	}
	if claims.ExpiresAt.Sub(claims.IssuedAt) != 5*time.Minute {
		t.Fatalf("ttl = %s", claims.ExpiresAt.Sub(claims.IssuedAt))
	}
}

func TestVerify_RejectsTamperedToken(t *testing.T) {
	grants, _ := newGrants(t, []Key{{ID: "k1", Secret: secret(1)}}, nil)
	grant, err := grants.Issue(context.Background(), api.GrantRequest{Kind: TaskGrantKind, TaskID: "t1", UserID: "u1"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	parts := strings.Split(grant.Token, ".")
	parts[2] = parts[2][:len(parts[2])-1] + "A"
	if _, err := grants.Verify(context.Background(), strings.Join(parts, "."), nil); !errors.Is(err, api.ErrInvalid) && !errors.Is(err, api.ErrDenied) {
		t.Fatalf("tampered payload = %v", err)
	}

	forged := strings.Join([]string{parts[0], parts[1], parts[2], parts[3][:len(parts[3])-2] + "AA"}, ".")
	if _, err := grants.Verify(context.Background(), forged, nil); !errors.Is(err, api.ErrDenied) && !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("forged signature = %v", err)
	}
	if _, err := grants.Verify(context.Background(), "garbage", nil); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("garbage token = %v", err)
	}
}

func TestVerify_RejectsExpiredGrant(t *testing.T) {
	grants, _ := newGrants(t, []Key{{ID: "k1", Secret: secret(1)}}, nil)
	grant, err := grants.Issue(context.Background(), api.GrantRequest{Kind: RunLeaseKind, RunID: "r1", UserID: "u1"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	later, err := New(Deps{
		Keys:   []Key{{ID: "k1", Secret: secret(1)}},
		Replay: newMemoryReplay(),
		Now:    func() time.Time { return now.Add(6 * time.Minute) },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := later.Verify(context.Background(), grant.Token, nil); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("expired grant = %v", err)
	}
}

func TestVerify_RejectsReplay(t *testing.T) {
	grants, _ := newGrants(t, []Key{{ID: "k1", Secret: secret(1)}}, nil)
	grant, err := grants.Issue(context.Background(), api.GrantRequest{Kind: RunLeaseKind, RunID: "r1", UserID: "u1"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if _, err := grants.Verify(context.Background(), grant.Token, nil); err != nil {
		t.Fatalf("first verify: %v", err)
	}
	if _, err := grants.Verify(context.Background(), grant.Token, nil); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("replay = %v", err)
	}
}

func TestVerify_RejectsBodyMismatchAndUnknownKey(t *testing.T) {
	grants, _ := newGrants(t, []Key{{ID: "k1", Secret: secret(1)}}, nil)
	grant, err := grants.Issue(context.Background(), api.GrantRequest{Kind: RunLeaseKind, RunID: "r1", UserID: "u1", Body: []byte("body")})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if _, err := grants.Verify(context.Background(), grant.Token, []byte("other")); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("body mismatch = %v", err)
	}

	other, err := New(Deps{
		Keys:   []Key{{ID: "k2", Secret: secret(2)}},
		Replay: newMemoryReplay(),
		Now:    func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := other.Verify(context.Background(), grant.Token, []byte("body")); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("unknown key = %v", err)
	}
}

func TestNew_RejectsWeakOrMissingKeys(t *testing.T) {
	replay := newMemoryReplay()
	if _, err := New(Deps{Replay: replay, Now: time.Now}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("no key accepted: %v", err)
	}
	weak := []Key{{ID: "k1", Secret: make([]byte, 31)}}
	if _, err := New(Deps{Keys: weak, Replay: replay, Now: time.Now}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("31-byte key accepted: %v", err)
	}
	if _, err := New(Deps{Keys: []Key{{ID: "k1", Secret: secret(1)}, {ID: "k1", Secret: secret(2)}}, Replay: replay, Now: time.Now}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("duplicate key id accepted: %v", err)
	}
	if _, err := New(Deps{Keys: []Key{{ID: "k1", Secret: secret(1)}}, Replay: replay, Now: time.Now, Rand: rand.Reader}); err != nil {
		t.Fatalf("valid keys rejected: %v", err)
	}
}

func TestNew_AcceptsRotationKeys(t *testing.T) {
	grants, _ := newGrants(t,
		[]Key{{ID: "k2", Secret: secret(2)}},
		[]Key{{ID: "k1", Secret: secret(1)}},
	)
	grant, err := grants.Issue(context.Background(), api.GrantRequest{Kind: RunLeaseKind, RunID: "r1", UserID: "u1"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if _, err := grants.Verify(context.Background(), grant.Token, nil); err != nil {
		t.Fatalf("verify with primary key: %v", err)
	}
	old, err := New(Deps{
		Keys:   []Key{{ID: "k1", Secret: secret(1)}},
		Replay: newMemoryReplay(),
		Now:    func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := old.Issue(context.Background(), api.GrantRequest{Kind: RunLeaseKind, RunID: "r2", UserID: "u1"}); err != nil {
		t.Fatalf("issue old key: %v", err)
	}
}

func TestIssue_EnforcesBodyCapAndKind(t *testing.T) {
	grants, _ := newGrants(t, []Key{{ID: "k1", Secret: secret(1)}}, nil)
	if _, err := grants.Issue(context.Background(), api.GrantRequest{
		Kind: RunLeaseKind, RunID: "r1", UserID: "u1", Body: make([]byte, 2049),
	}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("oversized run lease body = %v", err)
	}
	if _, err := grants.Issue(context.Background(), api.GrantRequest{
		Kind: TaskGrantKind, TaskID: "t1", UserID: "u1", Body: make([]byte, 4096),
	}); err != nil {
		t.Fatalf("task grant body at the cap rejected: %v", err)
	}
	if _, err := grants.Issue(context.Background(), api.GrantRequest{
		Kind: "unknown", UserID: "u1",
	}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("unknown kind = %v", err)
	}
}

func controlGrantRequest(userID string) api.GrantRequest {
	return api.GrantRequest{
		Kind: "control_grant", UserID: userID, TargetKind: "run", TargetID: "run-1",
		OwnerUserID: userID, Epoch: 2, Capabilities: []api.Capability{"read", "write"},
	}
}

func controlGrantExpected(userID string) api.AccessRequest {
	return api.AccessRequest{
		Kind: "run", Capability: "write", Owners: []string{userID},
		TargetID: "run-1", OwnerUserID: userID, Epoch: 2,
		Capabilities: []api.Capability{"read", "write"},
	}
}

func controlGrantClaims() api.Claims {
	return api.Claims{
		Kind: "control_grant", UserID: "u1", GrantID: "g1", OwnerUserID: "u1",
		TargetKind: "run", TargetID: "run-1", Epoch: 2,
		Capabilities: []api.Capability{"read", "write"},
		IssuedAt:     now, ExpiresAt: now.Add(24 * time.Hour),
	}
}

func signControlClaims(t *testing.T, claims api.Claims) string {
	t.Helper()
	token, err := grantcodec.Encode(grantcodec.Key{ID: "k1", Secret: secret(1)}, claims)
	if err != nil {
		t.Fatalf("encode crafted control claims: %v", err)
	}
	return token
}

func TestIssueVerifyControl_RoundTripTTLAndRepeatable(t *testing.T) {
	ctx := context.Background()
	grants, replay := newGrants(t, []Key{{ID: "k1", Secret: secret(1)}}, nil)
	grant, err := grants.Issue(ctx, controlGrantRequest("u1"))
	if err != nil {
		t.Fatalf("issue control grant: %v", err)
	}
	if grant.Token == "" || grant.ID == "" || grant.Subject != "u1" || grant.OwnerUserID != "u1" ||
		grant.TargetKind != "run" || grant.TargetID != "run-1" || grant.Epoch != 2 {
		t.Fatalf("grant = %+v", grant)
	}
	if !grant.IssuedAt.Equal(now) || !grant.ExpiresAt.Equal(now.Add(24*time.Hour)) {
		t.Fatalf("grant lifetime = %s .. %s, want 24h from %s", grant.IssuedAt, grant.ExpiresAt, now)
	}
	if len(grant.Capabilities) != 2 {
		t.Fatalf("grant capabilities = %v", grant.Capabilities)
	}

	claims, err := grants.VerifyControl(ctx, grant.Token, controlGrantExpected("u1"))
	if err != nil {
		t.Fatalf("verify control grant: %v", err)
	}
	if claims.Kind != "control_grant" || claims.GrantID != grant.ID || claims.UserID != "u1" || claims.OwnerUserID != "u1" ||
		claims.TargetKind != "run" || claims.TargetID != "run-1" || claims.Epoch != 2 {
		t.Fatalf("claims = %+v", claims)
	}
	if claims.Nonce != "" || claims.BodyHash != "" || claims.RunID != "" || claims.TaskID != "" {
		t.Fatalf("control grant carries worker-only claims: %+v", claims)
	}
	if !claims.IssuedAt.Equal(now) || claims.ExpiresAt.Sub(claims.IssuedAt) != 24*time.Hour {
		t.Fatalf("claims lifetime = %s .. %s", claims.IssuedAt, claims.ExpiresAt)
	}
	if len(replay.seen) != 0 {
		t.Fatalf("issuing/verifying a control grant touched the shared ledger: %v", replay.seen)
	}
	if _, err := grants.VerifyControl(ctx, grant.Token, controlGrantExpected("u1")); err != nil {
		t.Fatalf("repeat verify: %v", err)
	}
	if len(replay.seen) != 0 {
		t.Fatalf("repeated control verification touched the shared ledger: %v", replay.seen)
	}
}

func TestIssueControl_TTLIsFixedAt24h(t *testing.T) {
	ctx := context.Background()
	replay := newMemoryReplay()
	// A configured worker TTL only shrinks worker grants; the control grant
	// stays at its fixed 24 hours.
	grants, err := New(Deps{
		Keys:   []Key{{ID: "k1", Secret: secret(1)}},
		Replay: replay,
		Now:    func() time.Time { return now },
		TTL:    time.Minute,
	})
	if err != nil {
		t.Fatalf("new with short worker ttl: %v", err)
	}
	control, err := grants.Issue(ctx, controlGrantRequest("u1"))
	if err != nil {
		t.Fatalf("issue control grant: %v", err)
	}
	if control.ExpiresAt.Sub(control.IssuedAt) != 24*time.Hour {
		t.Fatalf("control ttl = %s, want 24h", control.ExpiresAt.Sub(control.IssuedAt))
	}
	worker, err := grants.Issue(ctx, api.GrantRequest{Kind: RunLeaseKind, RunID: "r1", UserID: "u1"})
	if err != nil {
		t.Fatalf("issue run lease: %v", err)
	}
	if worker.ExpiresAt.Sub(now) != time.Minute {
		t.Fatalf("worker ttl = %s, want configured 1m", worker.ExpiresAt.Sub(now))
	}
	// A 24h worker TTL is still refused: control grants do not widen worker
	// configuration.
	if _, err := New(Deps{
		Keys:   []Key{{ID: "k1", Secret: secret(1)}},
		Replay: replay,
		Now:    func() time.Time { return now },
		TTL:    24 * time.Hour,
	}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("24h worker TTL accepted: %v", err)
	}
}

func TestVerify_RejectsControlGrantWithoutSpendingNonce(t *testing.T) {
	ctx := context.Background()
	grants, replay := newGrants(t, []Key{{ID: "k1", Secret: secret(1)}}, nil)
	control, err := grants.Issue(ctx, controlGrantRequest("u1"))
	if err != nil {
		t.Fatalf("issue control grant: %v", err)
	}
	if _, err := grants.Verify(ctx, control.Token, nil); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("worker Verify accepted a control grant: %v", err)
	}
	if len(replay.seen) != 0 {
		t.Fatalf("worker Verify spent ledger state for a control grant: %v", replay.seen)
	}
	if _, err := grants.VerifyControl(ctx, control.Token, controlGrantExpected("u1")); err != nil {
		t.Fatalf("control grant no longer verifies after refused worker Verify: %v", err)
	}

	runLease, err := grants.Issue(ctx, api.GrantRequest{Kind: RunLeaseKind, RunID: "r1", UserID: "u1", Body: []byte("body")})
	if err != nil {
		t.Fatalf("issue run lease: %v", err)
	}
	if _, err := grants.VerifyControl(ctx, runLease.Token, controlGrantExpected("u1")); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("VerifyControl accepted a run lease: %v", err)
	}
	if len(replay.seen) != 0 {
		t.Fatalf("VerifyControl spent worker ledger state: %v", replay.seen)
	}
	if _, err := grants.Verify(ctx, runLease.Token, []byte("body")); err != nil {
		t.Fatalf("run lease after refused control verify: %v", err)
	}
	if len(replay.seen) != 1 {
		t.Fatalf("ledger entries after one worker verify = %d, want 1", len(replay.seen))
	}
}

func TestVerifyControl_RejectsForgedClaimsAndBindings(t *testing.T) {
	ctx := context.Background()
	grants, _ := newGrants(t, []Key{{ID: "k1", Secret: secret(1)}}, nil)

	claimCases := []struct {
		name   string
		mutate func(*api.Claims)
	}{
		{"short_lifetime", func(c *api.Claims) { c.ExpiresAt = c.IssuedAt.Add(5 * time.Minute) }},
		{"long_lifetime", func(c *api.Claims) { c.ExpiresAt = c.IssuedAt.Add(48 * time.Hour) }},
		{"missing_grant_id", func(c *api.Claims) { c.GrantID = "" }},
		{"missing_subject", func(c *api.Claims) { c.UserID = "" }},
		{"missing_owner", func(c *api.Claims) { c.OwnerUserID = "" }},
		{"subject_is_not_owner", func(c *api.Claims) { c.UserID = "u2" }},
		{"missing_target_kind", func(c *api.Claims) { c.TargetKind = "" }},
		{"missing_target_id", func(c *api.Claims) { c.TargetID = "" }},
		{"zero_epoch", func(c *api.Claims) { c.Epoch = 0 }},
		{"negative_epoch", func(c *api.Claims) { c.Epoch = -3 }},
		{"no_capabilities", func(c *api.Claims) { c.Capabilities = nil }},
		{"manage_capability", func(c *api.Claims) { c.Capabilities = []api.Capability{"read", "manage"} }},
		{"admin_capability", func(c *api.Claims) { c.Capabilities = []api.Capability{"admin"} }},
		{"worker_kind", func(c *api.Claims) { c.Kind = "run_lease"; c.Nonce = "n1" }},
		{"no_issued_at", func(c *api.Claims) { c.IssuedAt = time.Time{} }},
		{"no_expires_at", func(c *api.Claims) { c.ExpiresAt = time.Time{} }},
	}
	for _, tc := range claimCases {
		t.Run("claims/"+tc.name, func(t *testing.T) {
			claims := controlGrantClaims()
			tc.mutate(&claims)
			if _, err := grants.VerifyControl(ctx, signControlClaims(t, claims), controlGrantExpected("u1")); err == nil {
				t.Fatalf("crafted claims accepted: %+v", claims)
			}
		})
	}

	valid := signControlClaims(t, controlGrantClaims())
	if _, err := grants.VerifyControl(ctx, valid, controlGrantExpected("u1")); err != nil {
		t.Fatalf("baseline crafted token rejected: %v", err)
	}
	expectedCases := []struct {
		name   string
		mutate func(*api.AccessRequest)
	}{
		{"missing_owner", func(r *api.AccessRequest) { r.OwnerUserID = "" }},
		{"missing_kind", func(r *api.AccessRequest) { r.Kind = "" }},
		{"missing_target_id", func(r *api.AccessRequest) { r.TargetID = "" }},
		{"zero_epoch", func(r *api.AccessRequest) { r.Epoch = 0 }},
		{"wrong_kind", func(r *api.AccessRequest) { r.Kind = "asset" }},
		{"wrong_target_id", func(r *api.AccessRequest) { r.TargetID = "run-2" }},
		{"wrong_epoch", func(r *api.AccessRequest) { r.Epoch = 3 }},
		{"wrong_owner", func(r *api.AccessRequest) { r.OwnerUserID = "u2" }},
		{"wrong_owner_reference", func(r *api.AccessRequest) { r.Owners = []string{"u2"} }},
		{"missing_required_capability", func(r *api.AccessRequest) { r.Capabilities = []api.Capability{"read", "manage"} }},
		{"unknown_capability", func(r *api.AccessRequest) { r.Capability = "admin" }},
	}
	for _, tc := range expectedCases {
		t.Run("expected/"+tc.name, func(t *testing.T) {
			expected := controlGrantExpected("u1")
			tc.mutate(&expected)
			if _, err := grants.VerifyControl(ctx, valid, expected); err == nil {
				t.Fatalf("mismatched expected accepted: %+v", expected)
			}
		})
	}

	// A token signed by another key, or presenting another key id, is refused.
	if _, err := grants.VerifyControl(ctx, signControlClaims(t, controlGrantClaims()), controlGrantExpected("u1")); err != nil {
		t.Fatalf("same-key baseline: %v", err)
	}
	otherKey, err := grantcodec.Encode(grantcodec.Key{ID: "k1", Secret: secret(2)}, controlGrantClaims())
	if err != nil {
		t.Fatalf("encode with another secret: %v", err)
	}
	if _, err := grants.VerifyControl(ctx, otherKey, controlGrantExpected("u1")); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("foreign-secret token = %v", err)
	}
	if _, err := grants.VerifyControl(ctx, "garbage", controlGrantExpected("u1")); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("garbage token = %v", err)
	}
}

func TestVerifyControl_ExpiryRevocationAndLedgerFailures(t *testing.T) {
	ctx := context.Background()
	grants, replay := newGrants(t, []Key{{ID: "k1", Secret: secret(1)}}, nil)
	grant, err := grants.Issue(ctx, controlGrantRequest("u1"))
	if err != nil {
		t.Fatalf("issue control grant: %v", err)
	}

	// Expired at the 24h boundary: refused, and the claims travel with the
	// error so the module can treat revoking an expired grant as idempotent.
	later, err := New(Deps{
		Keys:   []Key{{ID: "k1", Secret: secret(1)}},
		Replay: replay,
		Now:    func() time.Time { return now.Add(24 * time.Hour) },
	})
	if err != nil {
		t.Fatalf("new expired-clock instance: %v", err)
	}
	expiredClaims, err := later.VerifyControl(ctx, grant.Token, controlGrantExpected("u1"))
	if !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("expired control grant = %v, want ErrUnauthenticated", err)
	}
	if expiredClaims.GrantID != grant.ID {
		t.Fatalf("expired verify did not return the bound claims for idempotent revoke: %+v", expiredClaims)
	}

	// Future-issued beyond the skew is refused.
	earlier, err := New(Deps{
		Keys:   []Key{{ID: "k1", Secret: secret(1)}},
		Replay: replay,
		Now:    func() time.Time { return now.Add(-2 * time.Minute) },
	})
	if err != nil {
		t.Fatalf("new future-clock instance: %v", err)
	}
	if _, err := earlier.VerifyControl(ctx, grant.Token, controlGrantExpected("u1")); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("future-issued control grant = %v, want ErrDenied", err)
	}

	// A revocation marker in the shared ledger refuses the token.
	revokedKey := "bashart:identity:control-grant:revoked:" + grant.ID
	if revokedKey != grantcodec.RevokedKey(grant.ID) {
		t.Fatalf("revoked key = %q, want %q", revokedKey, grantcodec.RevokedKey(grant.ID))
	}
	replay.seen[revokedKey] = true
	revokedClaims, err := grants.VerifyControl(ctx, grant.Token, controlGrantExpected("u1"))
	if !errors.Is(err, api.ErrDenied) {
		t.Fatalf("revoked control grant = %v, want ErrDenied", err)
	}
	if revokedClaims.GrantID != grant.ID {
		t.Fatalf("revoked verify did not return the bound claims for idempotent revoke: %+v", revokedClaims)
	}
	delete(replay.seen, revokedKey)

	// An unreadable ledger fails closed: no verification without a marker read.
	replay.existsErr = errors.New("ledger unavailable")
	if claims, err := grants.VerifyControl(ctx, grant.Token, controlGrantExpected("u1")); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("verify with unreadable ledger = %v, want ErrUnavailable", err)
	} else if claims.GrantID != "" || claims.Kind != "" {
		t.Fatalf("claims leaked on unavailable ledger: %+v", claims)
	}
	replay.existsErr = nil
	if _, err := grants.VerifyControl(ctx, grant.Token, controlGrantExpected("u1")); err != nil {
		t.Fatalf("verify after ledger recovery: %v", err)
	}
}

func TestVerifyControl_RotatingKeys(t *testing.T) {
	ctx := context.Background()
	oldKey := Key{ID: "k1", Secret: secret(1)}
	old, err := New(Deps{
		Keys:   []Key{oldKey},
		Replay: newMemoryReplay(),
		Now:    func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new old-key instance: %v", err)
	}
	grant, err := old.Issue(ctx, controlGrantRequest("u1"))
	if err != nil {
		t.Fatalf("issue with old key: %v", err)
	}
	rotated, err := New(Deps{
		Keys:         []Key{{ID: "k2", Secret: secret(2)}},
		AcceptedKeys: []Key{oldKey},
		Replay:       newMemoryReplay(),
		Now:          func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new rotated instance: %v", err)
	}
	if _, err := rotated.VerifyControl(ctx, grant.Token, controlGrantExpected("u1")); err != nil {
		t.Fatalf("rotated instance with accepted old key: %v", err)
	}
	dropped, err := New(Deps{
		Keys:   []Key{{ID: "k2", Secret: secret(2)}},
		Replay: newMemoryReplay(),
		Now:    func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new dropped-old-key instance: %v", err)
	}
	if _, err := dropped.VerifyControl(ctx, grant.Token, controlGrantExpected("u1")); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("instance without old key accepted its grant: %v", err)
	}
	fresh, err := rotated.Issue(ctx, controlGrantRequest("u1"))
	if err != nil {
		t.Fatalf("issue with rotated primary: %v", err)
	}
	if _, err := rotated.VerifyControl(ctx, fresh.Token, controlGrantExpected("u1")); err != nil {
		t.Fatalf("verify rotated-key grant: %v", err)
	}
	if _, err := old.VerifyControl(ctx, fresh.Token, controlGrantExpected("u1")); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("old instance accepted a grant signed by the new primary: %v", err)
	}
}

func TestIssueControl_ValidatesRequestShape(t *testing.T) {
	ctx := context.Background()
	grants, replay := newGrants(t, []Key{{ID: "k1", Secret: secret(1)}}, nil)
	cases := []struct {
		name   string
		mutate func(*api.GrantRequest)
	}{
		{"no_owner", func(r *api.GrantRequest) { r.OwnerUserID = "" }},
		{"subject_not_owner", func(r *api.GrantRequest) { r.UserID = "u2" }},
		{"no_target_kind", func(r *api.GrantRequest) { r.TargetKind = "" }},
		{"no_target_id", func(r *api.GrantRequest) { r.TargetID = "" }},
		{"zero_epoch", func(r *api.GrantRequest) { r.Epoch = 0 }},
		{"negative_epoch", func(r *api.GrantRequest) { r.Epoch = -1 }},
		{"no_capabilities", func(r *api.GrantRequest) { r.Capabilities = nil }},
		{"manage_capability", func(r *api.GrantRequest) { r.Capabilities = []api.Capability{"read", "manage"} }},
		{"worker_body", func(r *api.GrantRequest) { r.Body = []byte("x") }},
		{"worker_run_id", func(r *api.GrantRequest) { r.RunID = "r1" }},
		{"worker_task_id", func(r *api.GrantRequest) { r.TaskID = "t1" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := controlGrantRequest("u1")
			tc.mutate(&request)
			if _, err := grants.Issue(ctx, request); err == nil {
				t.Fatalf("malformed control grant request accepted: %+v", request)
			}
		})
	}
	if len(replay.seen) != 0 {
		t.Fatalf("rejected control grant requests touched the ledger: %v", replay.seen)
	}
}
