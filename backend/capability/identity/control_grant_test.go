package identity

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
)

const (
	controlTestPassword = "correct-horse"
	controlTestTTL      = 24 * time.Hour
)

type controlTestEnv struct {
	t       *testing.T
	module  *Module
	backend *memoryBackend
	admin   api.Principal
	alice   api.Principal
	bob     api.Principal
}

// newControlTestEnv registers one administrator (root) and two plain users.
func newControlTestEnv(t *testing.T) *controlTestEnv {
	t.Helper()
	module, backend := newModuleForTest(t)
	_, admin := registerControlPrincipal(t, module, "root")
	_, alice := registerControlPrincipal(t, module, "alice")
	_, bob := registerControlPrincipal(t, module, "bob")
	return &controlTestEnv{t: t, module: module, backend: backend, admin: admin, alice: alice, bob: bob}
}

func registerControlPrincipal(t *testing.T, module *Module, username string) (api.Session, api.Principal) {
	t.Helper()
	ctx := context.Background()
	session, err := module.Register(ctx, username, username+"@example.com", controlTestPassword, "")
	if err != nil {
		t.Fatalf("register %s: %v", username, err)
	}
	principal, err := module.ResolveSession(ctx, session.Token)
	if err != nil {
		t.Fatalf("resolve %s: %v", username, err)
	}
	return session, principal
}

// refreshControlPrincipal logs in again so a test that moved the clock past the
// 24-hour session lifetime still holds a freshly minted principal.
func refreshControlPrincipal(t *testing.T, module *Module, username string) (api.Session, api.Principal) {
	t.Helper()
	ctx := context.Background()
	session, err := module.Login(ctx, username, controlTestPassword, api.RequestFingerprint{})
	if err != nil {
		t.Fatalf("login %s: %v", username, err)
	}
	principal, err := module.ResolveSession(ctx, session.Token)
	if err != nil {
		t.Fatalf("resolve %s: %v", username, err)
	}
	return session, principal
}

func controlTestSecret(fill byte) []byte {
	secret := make([]byte, 32)
	for i := range secret {
		secret[i] = fill
	}
	return secret
}

// controlTargetRequest is the canonical read+write binding of alice's run-1 at
// epoch 1: every field names the issuing principal's own account.
func controlTargetRequest(principal api.Principal, targetID string, epoch int64) api.AccessRequest {
	return api.AccessRequest{
		Kind:         "run",
		Capability:   "write",
		Owners:       []string{principal.UserID},
		TargetID:     targetID,
		OwnerUserID:  principal.UserID,
		Epoch:        epoch,
		Capabilities: []api.Capability{"read", "write"},
	}
}

func (e *controlTestEnv) issue(request api.AccessRequest) api.Grant {
	e.t.Helper()
	grant, err := e.module.IssueControlGrant(context.Background(), e.alice, request)
	if err != nil {
		e.t.Fatalf("issue control grant: %v", err)
	}
	if grant.Token == "" || grant.ID == "" {
		e.t.Fatalf("issued grant = %+v", grant)
	}
	return grant
}

func controlTestCloneRequest(request api.AccessRequest) api.AccessRequest {
	clone := request
	clone.Owners = append([]string(nil), request.Owners...)
	clone.Capabilities = append([]api.Capability(nil), request.Capabilities...)
	return clone
}

func controlTestCapabilitySet(capabilities []api.Capability) map[api.Capability]bool {
	set := make(map[api.Capability]bool, len(capabilities))
	for _, capability := range capabilities {
		set[capability] = true
	}
	return set
}

// TestControlGrant_IssueVerifyRoundTrip proves the happy path end to end: the
// issued Grant carries every binding field, the verified Claims mirror it, the
// token is a control_grant with no worker-only fields, empty Owners and a
// derived capability set are accepted, and a minimal expected request (only the
// binding plus the capability the consumer needs) verifies.
func TestControlGrant_IssueVerifyRoundTrip(t *testing.T) {
	ctx := context.Background()
	env := newControlTestEnv(t)
	issuedAt := env.backend.now

	request := controlTargetRequest(env.alice, "run-1", 7)
	grant, err := env.module.IssueControlGrant(ctx, env.alice, request)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if grant.Token == "" || grant.ID == "" {
		t.Fatalf("grant = %+v", grant)
	}
	if len(grant.ID) != 22 {
		t.Fatalf("grant id = %q, want 16 random bytes in base64url (22 chars)", grant.ID)
	}
	if grant.Subject != env.alice.UserID || grant.OwnerUserID != env.alice.UserID {
		t.Fatalf("grant subject/owner = %q/%q", grant.Subject, grant.OwnerUserID)
	}
	if grant.TargetKind != "run" || grant.TargetID != "run-1" || grant.Epoch != 7 {
		t.Fatalf("grant binding = %+v", grant)
	}
	if !grant.IssuedAt.Equal(issuedAt) || !grant.ExpiresAt.Equal(issuedAt.Add(controlTestTTL)) {
		t.Fatalf("grant lifetime = %s .. %s", grant.IssuedAt, grant.ExpiresAt)
	}
	if !reflect.DeepEqual(controlTestCapabilitySet(grant.Capabilities), map[api.Capability]bool{"read": true, "write": true}) {
		t.Fatalf("grant capabilities = %v", grant.Capabilities)
	}

	claims, err := env.module.VerifyControlGrant(ctx, grant.Token, request)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if claims.Kind != "control_grant" {
		t.Fatalf("claims kind = %q, want control_grant", claims.Kind)
	}
	if claims.GrantID != grant.ID || claims.UserID != env.alice.UserID || claims.OwnerUserID != env.alice.UserID {
		t.Fatalf("claims identity = %+v", claims)
	}
	if claims.TargetKind != "run" || claims.TargetID != "run-1" || claims.Epoch != 7 {
		t.Fatalf("claims binding = %+v", claims)
	}
	if !reflect.DeepEqual(controlTestCapabilitySet(claims.Capabilities), map[api.Capability]bool{"read": true, "write": true}) {
		t.Fatalf("claims capabilities = %v", claims.Capabilities)
	}
	if claims.Nonce != "" || claims.BodyHash != "" || claims.RunID != "" || claims.TaskID != "" {
		t.Fatalf("control grant carries worker-only claims: %+v", claims)
	}
	if !claims.IssuedAt.Equal(issuedAt) || !claims.ExpiresAt.Equal(issuedAt.Add(controlTestTTL)) {
		t.Fatalf("claims lifetime = %s .. %s", claims.IssuedAt, claims.ExpiresAt)
	}

	// A consumer only needs to state the binding and the capability it needs;
	// the expected request does not have to repeat Owners or the whole set.
	minimal := api.AccessRequest{
		Kind: "run", TargetID: "run-1", OwnerUserID: env.alice.UserID, Epoch: 7, Capability: "read",
	}
	if _, err := env.module.VerifyControlGrant(ctx, grant.Token, minimal); err != nil {
		t.Fatalf("minimal expected verify: %v", err)
	}

	t.Run("empty_owners_and_capability_derivation", func(t *testing.T) {
		derived := api.AccessRequest{
			Kind: "asset", Capability: "read", TargetID: "asset-9", OwnerUserID: env.alice.UserID, Epoch: 2,
		}
		derivedGrant, err := env.module.IssueControlGrant(ctx, env.alice, derived)
		if err != nil {
			t.Fatalf("issue derived: %v", err)
		}
		if len(derivedGrant.Capabilities) != 1 || derivedGrant.Capabilities[0] != "read" {
			t.Fatalf("derived capabilities = %v, want [read]", derivedGrant.Capabilities)
		}
		if derivedGrant.OwnerUserID != env.alice.UserID || derivedGrant.Subject != env.alice.UserID {
			t.Fatalf("derived owners = %+v", derivedGrant)
		}
		derivedClaims, err := env.module.VerifyControlGrant(ctx, derivedGrant.Token, derived)
		if err != nil {
			t.Fatalf("verify derived: %v", err)
		}
		if len(derivedClaims.Capabilities) != 1 || derivedClaims.Capabilities[0] != "read" {
			t.Fatalf("derived claims capabilities = %v", derivedClaims.Capabilities)
		}
		if _, err := env.module.VerifyControlGrant(ctx, derivedGrant.Token, api.AccessRequest{
			Kind: "asset", TargetID: "asset-9", OwnerUserID: env.alice.UserID, Epoch: 2, Capability: "write",
		}); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("derived read grant accepted as write: %v", err)
		}
	})

	t.Run("capabilities_only_request", func(t *testing.T) {
		onlySet := api.AccessRequest{
			Kind: "run", TargetID: "run-2", OwnerUserID: env.alice.UserID, Epoch: 3,
			Capabilities: []api.Capability{"read"},
		}
		setGrant, err := env.module.IssueControlGrant(ctx, env.alice, onlySet)
		if err != nil {
			t.Fatalf("issue from capabilities only: %v", err)
		}
		if !reflect.DeepEqual(setGrant.Capabilities, []api.Capability{"read"}) {
			t.Fatalf("capabilities only grant = %v", setGrant.Capabilities)
		}
		if _, err := env.module.VerifyControlGrant(ctx, setGrant.Token, onlySet); err != nil {
			t.Fatalf("verify capabilities only: %v", err)
		}
	})

	t.Run("distinct_ids_per_issue", func(t *testing.T) {
		second, err := env.module.IssueControlGrant(ctx, env.alice, request)
		if err != nil {
			t.Fatalf("second issue: %v", err)
		}
		if second.ID == grant.ID || second.Token == grant.Token {
			t.Fatalf("two issues share id/token: %q / %q", second.ID, grant.ID)
		}
	})
}

// TestControlGrant_RejectsCrossTargetEpochCapabilityOwner is the binding matrix:
// a grant issued for one target, owner, epoch and capability set verifies for
// exactly that tuple and for nothing else. Every refusal returns zero claims.
func TestControlGrant_RejectsCrossTargetEpochCapabilityOwner(t *testing.T) {
	ctx := context.Background()
	env := newControlTestEnv(t)
	request := controlTargetRequest(env.alice, "run-1", 5)
	request.Capability = "read"
	request.Capabilities = []api.Capability{"read"}
	grant := env.issue(request)
	if _, err := env.module.VerifyControlGrant(ctx, grant.Token, request); err != nil {
		t.Fatalf("baseline verify: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*api.AccessRequest)
		want   error
	}{
		{"cross_target_id", func(r *api.AccessRequest) { r.TargetID = "run-2" }, api.ErrDenied},
		{"cross_target_kind", func(r *api.AccessRequest) { r.Kind = "asset" }, api.ErrDenied},
		{"cross_epoch", func(r *api.AccessRequest) { r.Epoch = 6 }, api.ErrDenied},
		{"cross_owner", func(r *api.AccessRequest) { r.OwnerUserID = env.bob.UserID }, api.ErrDenied},
		{"cross_owner_reference", func(r *api.AccessRequest) { r.Owners = []string{env.bob.UserID} }, api.ErrDenied},
		{"capability_escalation", func(r *api.AccessRequest) { r.Capability = "write" }, api.ErrDenied},
		{"capability_set_escalation", func(r *api.AccessRequest) { r.Capabilities = []api.Capability{"read", "write"} }, api.ErrDenied},
		{"admin_capability_never_carried", func(r *api.AccessRequest) { r.Capability = "admin" }, api.ErrDenied},
		{"missing_expected_kind", func(r *api.AccessRequest) { r.Kind = "" }, api.ErrInvalid},
		{"missing_expected_target", func(r *api.AccessRequest) { r.TargetID = "" }, api.ErrInvalid},
		{"missing_expected_owner", func(r *api.AccessRequest) { r.OwnerUserID = "" }, api.ErrInvalid},
		{"missing_expected_epoch", func(r *api.AccessRequest) { r.Epoch = 0 }, api.ErrInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expected := controlTestCloneRequest(request)
			tc.mutate(&expected)
			claims, err := env.module.VerifyControlGrant(ctx, grant.Token, expected)
			if !errors.Is(err, tc.want) {
				t.Fatalf("want %v, got %v", tc.want, err)
			}
			if !reflect.DeepEqual(claims, api.Claims{}) {
				t.Fatalf("claims leaked on error: %+v", claims)
			}
		})
	}

	// None of the refused attempts consumed or revoked the grant.
	if _, err := env.module.VerifyControlGrant(ctx, grant.Token, request); err != nil {
		t.Fatalf("baseline verify after refusals: %v", err)
	}

	t.Run("tampered_token_is_refused", func(t *testing.T) {
		parts := strings.Split(grant.Token, ".")
		if len(parts) != 4 {
			t.Fatalf("token envelope = %d parts", len(parts))
		}
		payload := []byte(parts[2])
		if payload[len(payload)-1] == 'A' {
			payload[len(payload)-1] = 'B'
		} else {
			payload[len(payload)-1] = 'A'
		}
		tampered := strings.Join([]string{parts[0], parts[1], string(payload), parts[3]}, ".")
		if _, err := env.module.VerifyControlGrant(ctx, tampered, request); !errors.Is(err, api.ErrDenied) && !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("tampered payload = %v", err)
		}
		forgedParts := append([]string(nil), parts...)
		forgedParts[3] = parts[3][:len(parts[3])-2] + "AA"
		if _, err := env.module.VerifyControlGrant(ctx, strings.Join(forgedParts, "."), request); !errors.Is(err, api.ErrDenied) && !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("forged signature = %v", err)
		}
		if _, err := env.module.VerifyControlGrant(ctx, "garbage", request); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("garbage token = %v", err)
		}
	})
}

// TestControlGrant_ExpiresAt24h pins the fixed control lifetime: 24 hours from
// the injected clock, still valid one second before the boundary and expired
// exactly at it (unlike the 5-minute worker grants).
func TestControlGrant_ExpiresAt24h(t *testing.T) {
	ctx := context.Background()
	env := newControlTestEnv(t)
	base := env.backend.now
	request := controlTargetRequest(env.alice, "run-1", 1)
	grant := env.issue(request)

	if !grant.IssuedAt.Equal(base) || !grant.ExpiresAt.Equal(base.Add(controlTestTTL)) {
		t.Fatalf("grant lifetime = %s .. %s, want %s .. %s", grant.IssuedAt, grant.ExpiresAt, base, base.Add(controlTestTTL))
	}
	if grant.ExpiresAt.Sub(grant.IssuedAt) != 24*time.Hour {
		t.Fatalf("grant ttl = %s, want 24h", grant.ExpiresAt.Sub(grant.IssuedAt))
	}

	env.backend.now = base.Add(24*time.Hour - time.Second)
	claims, err := env.module.VerifyControlGrant(ctx, grant.Token, request)
	if err != nil {
		t.Fatalf("verify one second before expiry: %v", err)
	}
	if claims.ExpiresAt.Sub(claims.IssuedAt) != 24*time.Hour {
		t.Fatalf("claims ttl = %s, want 24h", claims.ExpiresAt.Sub(claims.IssuedAt))
	}

	env.backend.now = base.Add(24 * time.Hour)
	if claims, err := env.module.VerifyControlGrant(ctx, grant.Token, request); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("verify at exactly 24h = %v, want ErrUnauthenticated", err)
	} else if !reflect.DeepEqual(claims, api.Claims{}) {
		t.Fatalf("expired verify leaked claims: %+v", claims)
	}

	env.backend.now = base.Add(25 * time.Hour)
	if _, err := env.module.VerifyControlGrant(ctx, grant.Token, request); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("verify after 25h = %v, want ErrUnauthenticated", err)
	}
}

// TestControlGrant_RejectsFutureIssuedToken covers the clock-skew bound: a
// token dated more than the allowed skew in the future is refused; within the
// skew it verifies.
func TestControlGrant_RejectsFutureIssuedToken(t *testing.T) {
	ctx := context.Background()
	env := newControlTestEnv(t)
	base := env.backend.now
	request := controlTargetRequest(env.alice, "run-1", 1)
	grant := env.issue(request)

	env.backend.now = base.Add(-2 * time.Minute)
	if _, err := env.module.VerifyControlGrant(ctx, grant.Token, request); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("verify two minutes before issue = %v, want ErrDenied", err)
	}
	env.backend.now = base.Add(-30 * time.Second)
	if _, err := env.module.VerifyControlGrant(ctx, grant.Token, request); err != nil {
		t.Fatalf("verify inside the skew window: %v", err)
	}
}

// TestControlGrant_VerifyIsRepeatable proves verification never spends a nonce:
// sequential and concurrent verifications all succeed, return identical claims
// and leave the shared KV untouched.
func TestControlGrant_VerifyIsRepeatable(t *testing.T) {
	ctx := context.Background()
	env := newControlTestEnv(t)
	request := controlTargetRequest(env.alice, "run-1", 4)
	grant := env.issue(request)

	first, err := env.module.VerifyControlGrant(ctx, grant.Token, request)
	if err != nil {
		t.Fatalf("first verify: %v", err)
	}
	for i := 0; i < 5; i++ {
		claims, err := env.module.VerifyControlGrant(ctx, grant.Token, request)
		if err != nil {
			t.Fatalf("verify %d: %v", i+2, err)
		}
		if !reflect.DeepEqual(claims, first) {
			t.Fatalf("verify %d claims differ: %+v vs %+v", i+2, claims, first)
		}
	}

	const racers = 8
	var wg sync.WaitGroup
	errs := make(chan error, racers)
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := env.module.VerifyControlGrant(ctx, grant.Token, request)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent verify: %v", err)
		}
	}
	if len(env.backend.nonces) != 0 {
		t.Fatalf("repeated verification spent nonce/revocation state: %v", env.backend.nonces)
	}
	if len(env.backend.rememberTTLs) != 0 {
		t.Fatalf("verification wrote ttl entries: %v", env.backend.rememberTTLs)
	}
}

// TestControlGrant_RevocationFailsClosed covers the revocation marker: after a
// successful revoke the token is refused (also by a second module sharing the
// KV), repeated revoke is idempotent, an unreadable ledger refuses
// verification, a failed marker write is surfaced as an error, and revoking an
// expired grant is an idempotent nil for the owner only.
func TestControlGrant_RevocationFailsClosed(t *testing.T) {
	ctx := context.Background()

	t.Run("revoked_grant_is_refused_by_every_instance", func(t *testing.T) {
		env := newControlTestEnv(t)
		request := controlTargetRequest(env.alice, "run-1", 1)
		grant := env.issue(request)
		claims, err := env.module.VerifyControlGrant(ctx, grant.Token, request)
		if err != nil {
			t.Fatalf("verify before revoke: %v", err)
		}
		if err := env.module.RevokeControlGrant(ctx, env.alice, request, grant.Token); err != nil {
			t.Fatalf("revoke: %v", err)
		}
		marker := "bashart:identity:control-grant:revoked:" + grant.ID
		if !env.backend.nonces[marker] {
			t.Fatalf("revocation marker %q was not written (keys: %v)", marker, env.backend.nonces)
		}
		if ttl := env.backend.rememberedTTL(marker); ttl != claims.ExpiresAt.Sub(env.backend.now) || ttl != 24*time.Hour {
			t.Fatalf("revocation marker ttl = %s, want %s", ttl, 24*time.Hour)
		}
		if revokedClaims, err := env.module.VerifyControlGrant(ctx, grant.Token, request); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("verify after revoke = %v, want ErrDenied", err)
		} else if !reflect.DeepEqual(revokedClaims, api.Claims{}) {
			t.Fatalf("revoked verify leaked claims: %+v", revokedClaims)
		}

		// The marker lives in the shared KV, not in process memory: a second
		// module built over the same backend refuses the token as well.
		other, err := New(env.backend.deps())
		if err != nil {
			t.Fatalf("new module over the same backend: %v", err)
		}
		if _, err := other.VerifyControlGrant(ctx, grant.Token, request); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("second module accepted the revoked token: %v", err)
		}

		// Revoking again is an idempotent nil and leaves the marker TTL alone.
		if err := env.module.RevokeControlGrant(ctx, env.alice, request, grant.Token); err != nil {
			t.Fatalf("second revoke: %v", err)
		}
		if ttl := env.backend.rememberedTTL(marker); ttl != 24*time.Hour {
			t.Fatalf("second revoke reset marker ttl to %s", ttl)
		}
		if _, err := env.module.VerifyControlGrant(ctx, grant.Token, request); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("verify after second revoke = %v", err)
		}
	})

	t.Run("unreadable_revocation_ledger_refuses_verification", func(t *testing.T) {
		env := newControlTestEnv(t)
		request := controlTargetRequest(env.alice, "run-1", 1)
		grant := env.issue(request)
		env.backend.existsErr = errors.New("kv read unavailable")
		defer func() { env.backend.existsErr = nil }()

		claims, err := env.module.VerifyControlGrant(ctx, grant.Token, request)
		if !errors.Is(err, api.ErrUnavailable) {
			t.Fatalf("verify with unreadable marker = %v, want ErrUnavailable", err)
		}
		if !reflect.DeepEqual(claims, api.Claims{}) {
			t.Fatalf("claims leaked on unavailable ledger: %+v", claims)
		}
		if err := env.module.RevokeControlGrant(ctx, env.alice, request, grant.Token); !errors.Is(err, api.ErrUnavailable) {
			t.Fatalf("revoke with unreadable marker = %v, want ErrUnavailable", err)
		}
	})

	t.Run("unwritable_revocation_marker_surfaces_an_error", func(t *testing.T) {
		env := newControlTestEnv(t)
		request := controlTargetRequest(env.alice, "run-1", 1)
		grant := env.issue(request)
		env.backend.rememberErr = errors.New("kv write unavailable")
		err := env.module.RevokeControlGrant(ctx, env.alice, request, grant.Token)
		env.backend.rememberErr = nil
		if !errors.Is(err, api.ErrUnavailable) {
			t.Fatalf("revoke with unwritable marker = %v, want ErrUnavailable", err)
		}
		if env.backend.nonces[controlRevokedKey(grant.ID)] {
			t.Fatal("failed revoke left a marker")
		}
		// The caller was told revocation failed; only after the error is gone
		// does a retry record the marker and stop verification.
		if err := env.module.RevokeControlGrant(ctx, env.alice, request, grant.Token); err != nil {
			t.Fatalf("retry revoke: %v", err)
		}
		if _, err := env.module.VerifyControlGrant(ctx, grant.Token, request); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("verify after retried revoke = %v, want ErrDenied", err)
		}
	})

	t.Run("revoking_an_expired_grant_is_an_idempotent_nil", func(t *testing.T) {
		env := newControlTestEnv(t)
		base := env.backend.now
		request := controlTargetRequest(env.alice, "run-1", 1)
		grant := env.issue(request)

		env.backend.now = base.Add(24*time.Hour + time.Minute)
		_, owner := refreshControlPrincipal(t, env.module, "alice")
		_, stranger := refreshControlPrincipal(t, env.module, "bob")
		if _, err := env.module.VerifyControlGrant(ctx, grant.Token, request); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("verify expired grant = %v, want ErrUnauthenticated", err)
		}
		if err := env.module.RevokeControlGrant(ctx, stranger, request, grant.Token); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("stranger revoke of expired grant = %v, want ErrDenied", err)
		}
		if env.backend.nonces[controlRevokedKey(grant.ID)] {
			t.Fatal("a refused revoke wrote a marker")
		}
		if err := env.module.RevokeControlGrant(ctx, owner, request, grant.Token); err != nil {
			t.Fatalf("owner revoke of expired grant = %v, want nil", err)
		}
		if env.backend.nonces[controlRevokedKey(grant.ID)] {
			t.Fatal("an expired grant must not need a marker")
		}
	})
}

// TestControlGrant_WorkerGrantsStay5mAndOneShot pins the separation: worker
// grants keep their five-minute lifetime, one-shot nonce consumption, body
// binding and kind checks, and control grants cannot pass the worker verifiers
// (nor spend anything when they try).
func TestControlGrant_WorkerGrantsStay5mAndOneShot(t *testing.T) {
	ctx := context.Background()
	env := newControlTestEnv(t)
	before := env.backend.now

	runGrant, err := env.module.IssueRunLease(ctx, api.GrantRequest{RunID: "run-1", UserID: env.alice.UserID, Body: []byte("run-body")})
	if err != nil {
		t.Fatalf("issue run lease: %v", err)
	}
	if runGrant.ExpiresAt.Sub(before) != 5*time.Minute {
		t.Fatalf("run lease ttl = %s, want 5m", runGrant.ExpiresAt.Sub(before))
	}
	if runGrant.ID != "" || runGrant.TargetID != "" || len(runGrant.Capabilities) != 0 {
		t.Fatalf("worker grant grew control fields: %+v", runGrant)
	}
	runClaims, err := env.module.VerifyRunLease(ctx, runGrant.Token, []byte("run-body"))
	if err != nil {
		t.Fatalf("verify run lease: %v", err)
	}
	if runClaims.Kind != "run_lease" || runClaims.Nonce == "" || runClaims.GrantID != "" || runClaims.Epoch != 0 || len(runClaims.Capabilities) != 0 {
		t.Fatalf("run lease claims = %+v", runClaims)
	}
	if runClaims.ExpiresAt.Sub(runClaims.IssuedAt) != 5*time.Minute {
		t.Fatalf("run lease claims ttl = %s, want 5m", runClaims.ExpiresAt.Sub(runClaims.IssuedAt))
	}
	if _, err := env.module.VerifyRunLease(ctx, runGrant.Token, []byte("run-body")); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("run lease replay = %v, want ErrDenied", err)
	}

	taskGrant, err := env.module.IssueTaskGrant(ctx, api.GrantRequest{TaskID: "task-1", UserID: env.alice.UserID})
	if err != nil {
		t.Fatalf("issue task grant: %v", err)
	}
	if taskGrant.ExpiresAt.Sub(before) != 5*time.Minute {
		t.Fatalf("task grant ttl = %s, want 5m", taskGrant.ExpiresAt.Sub(before))
	}
	taskClaims, err := env.module.VerifyTaskGrant(ctx, taskGrant.Token, nil)
	if err != nil {
		t.Fatalf("verify task grant: %v", err)
	}
	if taskClaims.Kind != "task_grant" || taskClaims.Nonce == "" || taskClaims.GrantID != "" || taskClaims.ExpiresAt.Sub(taskClaims.IssuedAt) != 5*time.Minute {
		t.Fatalf("task grant claims = %+v", taskClaims)
	}
	if _, err := env.module.VerifyTaskGrant(ctx, taskGrant.Token, nil); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("task grant replay = %v, want ErrDenied", err)
	}
	if len(env.backend.nonces) != 2 {
		t.Fatalf("worker grants recorded %d nonce entries, want exactly 2", len(env.backend.nonces))
	}

	// The control grant cannot be smuggled through either worker verifier...
	request := controlTargetRequest(env.alice, "run-1", 2)
	control := env.issue(request)
	noncesBefore := len(env.backend.nonces)
	if _, err := env.module.VerifyRunLease(ctx, control.Token, nil); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("control grant accepted as run lease = %v", err)
	}
	if _, err := env.module.VerifyTaskGrant(ctx, control.Token, nil); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("control grant accepted as task grant = %v", err)
	}
	if len(env.backend.nonces) != noncesBefore {
		t.Fatalf("refused control token spent a worker nonce: before=%d after=%d", noncesBefore, len(env.backend.nonces))
	}
	// ...and remains valid, because the refused attempts spent nothing.
	if _, err := env.module.VerifyControlGrant(ctx, control.Token, request); err != nil {
		t.Fatalf("control grant after refused worker verify: %v", err)
	}

	// A worker grant cannot pass as a control grant either.
	for name, token := range map[string]string{"run_lease": runGrant.Token, "task_grant": taskGrant.Token} {
		if _, err := env.module.VerifyControlGrant(ctx, token, request); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("%s accepted as control grant = %v", name, err)
		}
	}
	if len(env.backend.nonces) != noncesBefore {
		t.Fatalf("control verification touched the nonce ledger: before=%d after=%d", noncesBefore, len(env.backend.nonces))
	}
}

// TestControlGrant_RevokeRequiresOwnerOrAdmin covers the actor rule: only the
// grant's subject/owner or an active administrator (by role or by admin
// capability) may revoke; a stranger, an empty principal, a suspended actor, a
// wrong expected binding and a non-admin with a stale role are all refused
// without writing a marker.
func TestControlGrant_RevokeRequiresOwnerOrAdmin(t *testing.T) {
	ctx := context.Background()
	env := newControlTestEnv(t)
	request := controlTargetRequest(env.alice, "run-1", 1)

	first := env.issue(request)
	if err := env.module.RevokeControlGrant(ctx, env.bob, request, first.Token); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("stranger revoke = %v, want ErrDenied", err)
	}
	if err := env.module.RevokeControlGrant(ctx, api.Principal{}, request, first.Token); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("empty actor revoke = %v, want ErrDenied", err)
	}
	wrong := controlTestCloneRequest(request)
	wrong.TargetID = "run-other"
	if err := env.module.RevokeControlGrant(ctx, env.alice, wrong, first.Token); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("revoke with wrong expected target = %v, want ErrDenied", err)
	}
	if env.backend.nonces[controlRevokedKey(first.ID)] {
		t.Fatal("a refused revoke wrote a marker")
	}
	if _, err := env.module.VerifyControlGrant(ctx, first.Token, request); err != nil {
		t.Fatalf("grant stopped verifying after refused revocations: %v", err)
	}
	if err := env.module.RevokeControlGrant(ctx, env.alice, request, first.Token); err != nil {
		t.Fatalf("owner revoke: %v", err)
	}
	if _, err := env.module.VerifyControlGrant(ctx, first.Token, request); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("verify after owner revoke = %v, want ErrDenied", err)
	}

	// Administrator by account role.
	second := env.issue(request)
	if env.admin.Role != "admin" {
		t.Fatalf("test fixture admin role = %q", env.admin.Role)
	}
	if err := env.module.RevokeControlGrant(ctx, env.admin, request, second.Token); err != nil {
		t.Fatalf("admin-by-role revoke: %v", err)
	}
	if _, err := env.module.VerifyControlGrant(ctx, second.Token, request); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("verify after admin-by-role revoke = %v, want ErrDenied", err)
	}

	// Administrator by explicit admin capability, even with a plain user role.
	third := env.issue(request)
	byCapability := env.bob
	if byCapability.Role == "admin" {
		t.Fatalf("bob unexpectedly has the admin role")
	}
	byCapability.Capabilities = []api.Capability{"read", "write", "admin"}
	if err := env.module.RevokeControlGrant(ctx, byCapability, request, third.Token); err != nil {
		t.Fatalf("admin-by-capability revoke: %v", err)
	}
	if _, err := env.module.VerifyControlGrant(ctx, third.Token, request); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("verify after admin-by-capability revoke = %v, want ErrDenied", err)
	}

	// A suspended administrator is not an active actor, and a suspended owner
	// is not either; neither attempt writes a marker, so the grant survives.
	fourth := env.issue(request)
	suspendedAdmin := env.admin
	suspendedAdmin.Status = "suspended"
	if err := env.module.RevokeControlGrant(ctx, suspendedAdmin, request, fourth.Token); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("suspended admin revoke = %v, want ErrDenied", err)
	}
	suspendedOwner := env.alice
	suspendedOwner.Status = "suspended"
	if err := env.module.RevokeControlGrant(ctx, suspendedOwner, request, fourth.Token); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("suspended owner revoke = %v, want ErrDenied", err)
	}
	if env.backend.nonces[controlRevokedKey(fourth.ID)] {
		t.Fatal("a suspended actor wrote a revocation marker")
	}
	if err := env.module.RevokeControlGrant(ctx, env.alice, request, fourth.Token); err != nil {
		t.Fatalf("owner revoke after suspended attempts: %v", err)
	}
}

// TestControlGrant_IssueRequiresExistingAuthorize proves issuing goes through
// the existing Authorize decision and the own-account binding: a suspended,
// expired, non-user or under-privileged principal, an unregistered kind, a
// foreign owner/owner-reference or an admin trying to bind someone else's
// account are all refused, as are malformed target/epoch/capability shapes.
func TestControlGrant_IssueRequiresExistingAuthorize(t *testing.T) {
	ctx := context.Background()
	env := newControlTestEnv(t)
	now := env.backend.now
	valid := controlTargetRequest(env.alice, "run-1", 1)
	if _, err := env.module.IssueControlGrant(ctx, env.alice, valid); err != nil {
		t.Fatalf("baseline issue: %v", err)
	}

	readOnlyActor := withCapabilities(env.alice, []api.Capability{"read"})
	capabilitiesOnly := controlTestCloneRequest(valid)
	capabilitiesOnly.Capability = ""

	cases := []struct {
		name    string
		actor   api.Principal
		request api.AccessRequest
		want    error
	}{
		{
			name:    "unregistered_target_kind",
			actor:   env.alice,
			request: func() api.AccessRequest { r := controlTestCloneRequest(valid); r.Kind = "billing"; return r }(),
			want:    api.ErrDenied,
		},
		{
			name:    "expired_principal",
			actor:   withLifetime(env.alice, now.Add(-time.Hour), now.Add(-time.Second)),
			request: valid,
			want:    api.ErrDenied,
		},
		{
			name:    "non_user_owner_kind",
			actor:   withOwnerKind(env.alice, "system"),
			request: valid,
			want:    api.ErrDenied,
		},
		{
			name:    "capability_ceiling",
			actor:   readOnlyActor,
			request: valid,
			want:    api.ErrDenied,
		},
		{
			name:    "capability_ceiling_from_capabilities_only",
			actor:   readOnlyActor,
			request: capabilitiesOnly,
			want:    api.ErrDenied,
		},
		{
			name:    "empty_principal",
			actor:   api.Principal{},
			request: valid,
			want:    api.ErrDenied,
		},
		{
			name:    "admin_cannot_bind_another_owner",
			actor:   env.admin,
			request: valid,
			want:    api.ErrDenied,
		},
		{
			name:  "foreign_owner_field",
			actor: env.alice,
			request: func() api.AccessRequest {
				r := controlTestCloneRequest(valid)
				r.OwnerUserID = env.bob.UserID
				return r
			}(),
			want: api.ErrDenied,
		},
		{
			name:  "foreign_owner_reference",
			actor: env.alice,
			request: func() api.AccessRequest {
				r := controlTestCloneRequest(valid)
				r.Owners = []string{env.bob.UserID}
				return r
			}(),
			want: api.ErrDenied,
		},
		{
			name:  "mixed_owner_references",
			actor: env.alice,
			request: func() api.AccessRequest {
				r := controlTestCloneRequest(valid)
				r.Owners = []string{env.alice.UserID, env.bob.UserID}
				return r
			}(),
			want: api.ErrDenied,
		},
		{
			name:  "empty_owner",
			actor: env.alice,
			request: func() api.AccessRequest {
				r := controlTestCloneRequest(valid)
				r.OwnerUserID = ""
				return r
			}(),
			want: api.ErrDenied,
		},
		{
			name:  "missing_target_id",
			actor: env.alice,
			request: func() api.AccessRequest {
				r := controlTestCloneRequest(valid)
				r.TargetID = ""
				return r
			}(),
			want: api.ErrInvalid,
		},
		{
			name:  "blank_target_id",
			actor: env.alice,
			request: func() api.AccessRequest {
				r := controlTestCloneRequest(valid)
				r.TargetID = "   "
				return r
			}(),
			want: api.ErrInvalid,
		},
		{
			name:  "zero_epoch",
			actor: env.alice,
			request: func() api.AccessRequest {
				r := controlTestCloneRequest(valid)
				r.Epoch = 0
				return r
			}(),
			want: api.ErrInvalid,
		},
		{
			name:  "negative_epoch",
			actor: env.alice,
			request: func() api.AccessRequest {
				r := controlTestCloneRequest(valid)
				r.Epoch = -1
				return r
			}(),
			want: api.ErrInvalid,
		},
		{
			name:  "no_capabilities",
			actor: env.alice,
			request: func() api.AccessRequest {
				r := controlTestCloneRequest(valid)
				r.Capability = ""
				r.Capabilities = nil
				return r
			}(),
			want: api.ErrInvalid,
		},
		{
			name:  "manage_capability",
			actor: env.alice,
			request: func() api.AccessRequest {
				r := controlTestCloneRequest(valid)
				r.Capability = "read"
				r.Capabilities = []api.Capability{"manage"}
				return r
			}(),
			want: api.ErrDenied,
		},
		{
			name:  "admin_capability",
			actor: env.alice,
			request: func() api.AccessRequest {
				r := controlTestCloneRequest(valid)
				r.Capability = ""
				r.Capabilities = []api.Capability{"admin"}
				return r
			}(),
			want: api.ErrDenied,
		},
		{
			name:  "capability_field_manage",
			actor: env.admin,
			request: func() api.AccessRequest {
				r := controlTestCloneRequest(valid)
				r.Capability = "manage"
				r.Capabilities = []api.Capability{"read"}
				return r
			}(),
			want: api.ErrDenied,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := controlTestCloneRequest(tc.request)
			if _, err := env.module.IssueControlGrant(ctx, tc.actor, request); !errors.Is(err, tc.want) {
				t.Fatalf("want %v, got %v", tc.want, err)
			}
		})
	}

	t.Run("suspended_account_denied_by_authorize", func(t *testing.T) {
		fresh := newControlTestEnv(t)
		request := controlTargetRequest(fresh.alice, "run-1", 1)
		suspended := fresh.backend.users[fresh.alice.UserID]
		suspended.Status = "suspended"
		fresh.backend.seedUser(suspended)
		if _, err := fresh.module.IssueControlGrant(ctx, fresh.alice, request); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("suspended account issued a control grant: %v", err)
		}
	})
}

// TestControlGrant_VerifyRechecksAccountStatus proves verification re-reads the
// owner account: suspending it refuses the grant, reactivating it (with the
// token unrevoked) lets it verify again, and a missing account is refused.
func TestControlGrant_VerifyRechecksAccountStatus(t *testing.T) {
	ctx := context.Background()
	env := newControlTestEnv(t)
	request := controlTargetRequest(env.alice, "run-1", 1)
	grant := env.issue(request)

	env.backend.mu.Lock()
	suspended := env.backend.users[env.alice.UserID]
	suspended.Status = "suspended"
	env.backend.users[env.alice.UserID] = suspended
	env.backend.mu.Unlock()

	claims, err := env.module.VerifyControlGrant(ctx, grant.Token, request)
	if !errors.Is(err, api.ErrDenied) {
		t.Fatalf("verify with suspended owner = %v, want ErrDenied", err)
	}
	if !reflect.DeepEqual(claims, api.Claims{}) {
		t.Fatalf("claims leaked for suspended owner: %+v", claims)
	}

	env.backend.mu.Lock()
	active := env.backend.users[env.alice.UserID]
	active.Status = "active"
	env.backend.users[env.alice.UserID] = active
	env.backend.mu.Unlock()
	if _, err := env.module.VerifyControlGrant(ctx, grant.Token, request); err != nil {
		t.Fatalf("verify after reactivation: %v", err)
	}

	env.backend.mu.Lock()
	delete(env.backend.users, env.alice.UserID)
	env.backend.mu.Unlock()
	claims, err = env.module.VerifyControlGrant(ctx, grant.Token, request)
	if !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("verify with missing owner account = %v, want ErrUnauthenticated", err)
	}
	if !reflect.DeepEqual(claims, api.Claims{}) {
		t.Fatalf("claims leaked for missing owner: %+v", claims)
	}
}

// TestControlGrant_RotationKeysVerifyOldGrants proves control grants reuse the
// worker-grant HMAC key set and rotation rule: a new primary key with the old
// one still accepted verifies outstanding grants, dropping the old key refuses
// them, and a grant minted after rotation verifies with the rotated module.
func TestControlGrant_RotationKeysVerifyOldGrants(t *testing.T) {
	ctx := context.Background()
	env := newControlTestEnv(t)
	request := controlTargetRequest(env.alice, "run-1", 1)
	grant := env.issue(request)

	deps := env.backend.deps()
	deps.GrantKeys = [][]byte{controlTestSecret(7)}
	deps.AcceptedGrantKeys = [][]byte{testSecret()}
	rotated, err := New(deps)
	if err != nil {
		t.Fatalf("new rotated module: %v", err)
	}
	if _, err := rotated.VerifyControlGrant(ctx, grant.Token, request); err != nil {
		t.Fatalf("rotated module with accepted old key: %v", err)
	}

	deps.AcceptedGrantKeys = nil
	dropped, err := New(deps)
	if err != nil {
		t.Fatalf("new module without accepted key: %v", err)
	}
	if _, err := dropped.VerifyControlGrant(ctx, grant.Token, request); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("module without the old key accepted its grant: %v", err)
	}

	fresh, err := rotated.IssueControlGrant(ctx, env.alice, request)
	if err != nil {
		t.Fatalf("issue with rotated key: %v", err)
	}
	if _, err := rotated.VerifyControlGrant(ctx, fresh.Token, request); err != nil {
		t.Fatalf("verify rotated-key grant: %v", err)
	}
	if _, err := env.module.VerifyControlGrant(ctx, fresh.Token, request); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("old module accepted a grant signed by the new primary: %v", err)
	}
}
