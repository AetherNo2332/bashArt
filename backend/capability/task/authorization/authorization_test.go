package authorization

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	identityapi "bashart/backend/capability/identity/api"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/identity"
)

type fakeTargets struct {
	authorizeCalls int
	issueCalls     int
	deny           bool
	denyIssue      bool
	authorizeErr   error
	issueErr       error
	expired        bool
	lastAuthorize  identityapi.AccessRequest
	lastIssue      identityapi.AccessRequest
	lastPrincipal  identityapi.Principal
}

func (f *fakeTargets) Authorize(_ context.Context, principal identityapi.Principal, request identityapi.AccessRequest) error {
	f.authorizeCalls++
	f.lastAuthorize = request
	f.lastPrincipal = principal
	if f.authorizeErr != nil {
		return f.authorizeErr
	}
	if f.deny {
		return errors.New("denied")
	}
	return nil
}

func (f *fakeTargets) IssueControlGrant(_ context.Context, principal identityapi.Principal, request identityapi.AccessRequest) (identityapi.Grant, error) {
	f.issueCalls++
	f.lastIssue = request
	f.lastPrincipal = principal
	if f.issueErr != nil {
		return identityapi.Grant{}, f.issueErr
	}
	if f.denyIssue {
		return identityapi.Grant{}, errors.New("issue denied")
	}
	expires := time.Now().Add(24 * time.Hour)
	if f.expired {
		expires = time.Now().Add(-time.Minute)
	}
	return identityapi.Grant{
		ID: "control-grant-1", Token: "sealed-token", Subject: principal.UserID,
		OwnerUserID: request.OwnerUserID, TargetKind: request.Kind, TargetID: request.TargetID,
		Epoch: request.Epoch, Capabilities: request.Capabilities, ExpiresAt: expires,
	}, nil
}

func (f *fakeTargets) VerifyControlGrant(context.Context, string, identityapi.AccessRequest) (identityapi.Claims, error) {
	return identityapi.Claims{}, errors.New("not used")
}

func (f *fakeTargets) RevokeControlGrant(context.Context, identityapi.Principal, identityapi.AccessRequest, string) error {
	return errors.New("not used")
}

type fakeResolver struct {
	owner string
	epoch int64
	err   error
	calls int
}

func (r *fakeResolver) ResolveTarget(context.Context, taskapi.Principal, taskapi.Target) (string, int64, error) {
	r.calls++
	return r.owner, r.epoch, r.err
}

func testPrincipal(now time.Time) taskapi.Principal {
	return taskapi.Principal{
		UserID: "user-1", OwnerKind: "user", Actor: "user", Role: "user", Status: "active",
		Capabilities: []identity.Capability{"read", "write"}, IssuedAt: now.Add(-time.Second), ExpiresAt: now.Add(time.Minute),
	}
}

func TestTargetAuthorizer_IdentityAuthorizeThenControlGrant(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	targets := &fakeTargets{}
	resolver := &fakeResolver{owner: "user-1", epoch: 7}
	adapter, err := New(Deps{Targets: targets, Resolver: resolver, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	principal := testPrincipal(now)
	grant, err := adapter.Authorize(context.Background(), principal, "task-1",
		taskapi.Target{Kind: "workbench", ID: "user-1"}, "workbench", "image", "write")
	if err != nil {
		t.Fatalf("Authorize: %v", err)
	}
	if grant.ID != "control-grant-1" || grant.Subject != "user-1" || grant.OwnerUserID != "user-1" ||
		!grant.ExpiresAt.After(now) || len(grant.Capabilities) != 1 || grant.Capabilities[0] != "write" {
		t.Fatalf("grant = %+v", grant)
	}
	if targets.authorizeCalls != 1 || targets.issueCalls != 1 || resolver.calls != 1 {
		t.Fatalf("calls authorize=%d issue=%d resolver=%d", targets.authorizeCalls, targets.issueCalls, resolver.calls)
	}
	if targets.lastAuthorize.Kind != "workbench" || targets.lastAuthorize.Capability != "write" ||
		len(targets.lastAuthorize.Owners) != 1 || targets.lastAuthorize.Owners[0] != "user-1" {
		t.Fatalf("Authorize request = %+v", targets.lastAuthorize)
	}
	issue := targets.lastIssue
	if issue.Kind != "workbench" || issue.TargetID != "user-1" || issue.OwnerUserID != "user-1" ||
		issue.Epoch != 7 || issue.Capability != "write" || len(issue.Capabilities) != 1 || issue.Capabilities[0] != "write" {
		t.Fatalf("IssueControlGrant request = %+v", issue)
	}
	if len(targets.lastPrincipal.Capabilities) != 2 {
		t.Fatalf("identity principal capabilities = %+v", targets.lastPrincipal.Capabilities)
	}
}

func TestTargetAuthorizer_DenialNeverMintsGrant(t *testing.T) {
	now := time.Now().UTC()
	targets := &fakeTargets{deny: true}
	resolver := &fakeResolver{owner: "user-2", epoch: 1}
	adapter, _ := New(Deps{Targets: targets, Resolver: resolver, Now: func() time.Time { return now }})
	_, err := adapter.Authorize(context.Background(), testPrincipal(now), "task-1",
		taskapi.Target{Kind: "workbench", ID: "user-2"}, "workbench", "image", "write")
	if !errors.Is(err, taskapi.ErrDenied) {
		t.Fatalf("want ErrDenied, got %v", err)
	}
	if targets.authorizeCalls != 0 || targets.issueCalls != 0 {
		t.Fatalf("cross-owner target reached identity: authorize=%d issue=%d", targets.authorizeCalls, targets.issueCalls)
	}
}

func TestTargetAuthorizer_IdentityDenialDoesNotIssue(t *testing.T) {
	now := time.Now().UTC()
	targets := &fakeTargets{deny: true}
	resolver := &fakeResolver{owner: "user-1", epoch: 1}
	adapter, _ := New(Deps{Targets: targets, Resolver: resolver, Now: func() time.Time { return now }})
	_, err := adapter.Authorize(context.Background(), testPrincipal(now), "task-1",
		taskapi.Target{Kind: "workbench", ID: "user-1"}, "workbench", "image", "write")
	if !errors.Is(err, taskapi.ErrDenied) {
		t.Fatalf("want ErrDenied, got %v", err)
	}
	if targets.authorizeCalls != 1 || targets.issueCalls != 0 {
		t.Fatalf("calls authorize=%d issue=%d", targets.authorizeCalls, targets.issueCalls)
	}
}

func TestTargetAuthorizer_ResolverFailureOrMissingEpochFailsClosed(t *testing.T) {
	now := time.Now().UTC()
	cases := []struct {
		name string
		res  *fakeResolver
	}{
		{name: "resolver error", res: &fakeResolver{err: errors.New("no owner")}},
		{name: "empty owner", res: &fakeResolver{owner: "", epoch: 1}},
		{name: "zero epoch", res: &fakeResolver{owner: "user-1", epoch: 0}},
		{name: "negative epoch", res: &fakeResolver{owner: "user-1", epoch: -1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			targets := &fakeTargets{}
			adapter, _ := New(Deps{Targets: targets, Resolver: tc.res, Now: func() time.Time { return now }})
			_, err := adapter.Authorize(context.Background(), testPrincipal(now), "task-1",
				taskapi.Target{Kind: "workbench", ID: "user-1"}, "workbench", "image", "write")
			if !errors.Is(err, taskapi.ErrDenied) {
				t.Fatalf("want ErrDenied, got %v", err)
			}
			if targets.authorizeCalls != 0 || targets.issueCalls != 0 {
				t.Fatalf("invalid owner/epoch reached identity: %d/%d", targets.authorizeCalls, targets.issueCalls)
			}
		})
	}
}

func TestTargetAuthorizer_ExpiredGrantIsRejected(t *testing.T) {
	now := time.Now().UTC()
	targets := &fakeTargets{expired: true}
	resolver := &fakeResolver{owner: "user-1", epoch: 1}
	adapter, _ := New(Deps{Targets: targets, Resolver: resolver, Now: func() time.Time { return now }})
	_, err := adapter.Authorize(context.Background(), testPrincipal(now), "task-1",
		taskapi.Target{Kind: "workbench", ID: "user-1"}, "workbench", "image", "write")
	if !errors.Is(err, taskapi.ErrDenied) {
		t.Fatalf("want ErrDenied for expired grant, got %v", err)
	}
}

func TestTargetAuthorizer_CancelAuthorizesWithoutIssuingGrant(t *testing.T) {
	now := time.Now().UTC()
	targets := &fakeTargets{}
	resolver := &fakeResolver{owner: "user-1", epoch: 3}
	adapter, err := New(Deps{Targets: targets, Resolver: resolver, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if err := adapter.AuthorizeCancel(context.Background(), testPrincipal(now),
		taskapi.Target{Kind: "workbench", ID: "user-1"}, "workbench", "write"); err != nil {
		t.Fatalf("AuthorizeCancel: %v", err)
	}
	if targets.authorizeCalls != 1 || targets.issueCalls != 0 || resolver.calls != 1 {
		t.Fatalf("cancel calls authorize=%d issue=%d resolver=%d", targets.authorizeCalls, targets.issueCalls, resolver.calls)
	}
	if targets.lastAuthorize.Kind != "workbench" || targets.lastAuthorize.Capability != "write" {
		t.Fatalf("cancel authorization request = %+v", targets.lastAuthorize)
	}
	if err := adapter.AuthorizeCancel(context.Background(), testPrincipal(now),
		taskapi.Target{Kind: "workbench", ID: "user-1"}, "  ", "write"); !errors.Is(err, taskapi.ErrDenied) {
		t.Fatalf("blank consumer kind: %v", err)
	}
}

func TestTargetAuthorizer_CancelRejectsCrossAccountResolverFailureAndInvalidEpoch(t *testing.T) {
	now := time.Now().UTC()
	cases := []struct {
		name     string
		resolver *fakeResolver
		targets  *fakeTargets
	}{
		{name: "cross account", resolver: &fakeResolver{owner: "user-2", epoch: 1}, targets: &fakeTargets{}},
		{name: "resolver error", resolver: &fakeResolver{err: errors.New("resolver failed")}, targets: &fakeTargets{}},
		{name: "zero epoch", resolver: &fakeResolver{owner: "user-1", epoch: 0}, targets: &fakeTargets{}},
		{name: "negative epoch", resolver: &fakeResolver{owner: "user-1", epoch: -4}, targets: &fakeTargets{}},
		{name: "missing owner", resolver: &fakeResolver{owner: " ", epoch: 2}, targets: &fakeTargets{}},
		{name: "identity denial", resolver: &fakeResolver{owner: "user-1", epoch: 1}, targets: &fakeTargets{deny: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			adapter, err := New(Deps{Targets: tc.targets, Resolver: tc.resolver, Now: func() time.Time { return now }})
			if err != nil {
				t.Fatal(err)
			}
			err = adapter.AuthorizeCancel(context.Background(), testPrincipal(now),
				taskapi.Target{Kind: "workbench", ID: "user-1"}, "workbench", "write")
			if !errors.Is(err, taskapi.ErrDenied) {
				t.Fatalf("want ErrDenied, got %v", err)
			}
			if tc.targets.issueCalls != 0 {
				t.Fatalf("cancel issued a grant: %d", tc.targets.issueCalls)
			}
			if tc.name == "cross account" && tc.targets.authorizeCalls != 0 {
				t.Fatalf("cross-account cancel reached identity: %d", tc.targets.authorizeCalls)
			}
		})
	}
}

func TestAuthorizationNewRequiresDependencies(t *testing.T) {
	now := time.Now()
	if _, err := New(Deps{}); err == nil {
		t.Fatal("empty authorization deps accepted")
	}
	if _, err := New(Deps{Targets: &fakeTargets{}, Now: func() time.Time { return now }}); err == nil {
		t.Fatal("missing resolver accepted")
	}
	if _, err := New(Deps{Resolver: &fakeResolver{}, Now: func() time.Time { return now }}); err == nil {
		t.Fatal("missing targets accepted")
	}
}

// The permission ladder is an explicit input of the adapter: read stays read
// (never silently widened to write) in both the access decision and the grant.
func TestTargetAuthorizer_UsesRequestedIdentityCapability(t *testing.T) {
	now := time.Now().UTC()
	targets := &fakeTargets{}
	resolver := &fakeResolver{owner: "user-1", epoch: 2}
	adapter, err := New(Deps{Targets: targets, Resolver: resolver, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	grant, err := adapter.Authorize(context.Background(), testPrincipal(now), "task-1",
		taskapi.Target{Kind: "workbench", ID: "user-1"}, "workbench", "image", "read")
	if err != nil {
		t.Fatalf("Authorize(read): %v", err)
	}
	if targets.lastAuthorize.Capability != "read" || targets.lastIssue.Capability != "read" ||
		len(targets.lastIssue.Capabilities) != 1 || targets.lastIssue.Capabilities[0] != "read" {
		t.Fatalf("read permission was not forwarded: authorize=%+v issue=%+v",
			targets.lastAuthorize, targets.lastIssue)
	}
	if len(grant.Capabilities) != 1 || grant.Capabilities[0] != "read" {
		t.Fatalf("grant capabilities = %+v, want [read]", grant.Capabilities)
	}

	if err := adapter.AuthorizeCancel(context.Background(), testPrincipal(now),
		taskapi.Target{Kind: "workbench", ID: "user-1"}, "workbench", "read"); err != nil {
		t.Fatalf("AuthorizeCancel(read): %v", err)
	}
	if targets.lastAuthorize.Capability != "read" {
		t.Fatalf("cancel read request = %+v", targets.lastAuthorize)
	}
	if targets.issueCalls != 1 {
		t.Fatalf("cancel minted a grant: issueCalls=%d", targets.issueCalls)
	}
}

// The semantic task capability ("image", "video", "agent.run"…) is not an
// identity permission. The adapter accepts only read/write and refuses the rest
// before consulting the resolver or identity.
func TestTargetAuthorizer_RejectsNonIdentityCapability(t *testing.T) {
	now := time.Now().UTC()
	for _, capability := range []string{"", "image", "video", "agent.run", "manage", "admin", "WRITE"} {
		t.Run("authorize_"+capability, func(t *testing.T) {
			targets := &fakeTargets{}
			resolver := &fakeResolver{owner: "user-1", epoch: 1}
			adapter, _ := New(Deps{Targets: targets, Resolver: resolver, Now: func() time.Time { return now }})
			_, err := adapter.Authorize(context.Background(), testPrincipal(now), "task-1",
				taskapi.Target{Kind: "workbench", ID: "user-1"}, "workbench", "image", capability)
			if !errors.Is(err, taskapi.ErrDenied) {
				t.Fatalf("capability %q: want ErrDenied, got %v", capability, err)
			}
			if errors.Is(err, identityapi.ErrUnavailable) {
				t.Fatalf("capability %q reported unavailable: %v", capability, err)
			}
			if resolver.calls != 0 || targets.authorizeCalls != 0 || targets.issueCalls != 0 {
				t.Fatalf("invalid capability reached resolver or identity: resolver=%d authorize=%d issue=%d",
					resolver.calls, targets.authorizeCalls, targets.issueCalls)
			}
		})
		t.Run("cancel_"+capability, func(t *testing.T) {
			targets := &fakeTargets{}
			resolver := &fakeResolver{owner: "user-1", epoch: 1}
			adapter, _ := New(Deps{Targets: targets, Resolver: resolver, Now: func() time.Time { return now }})
			err := adapter.AuthorizeCancel(context.Background(), testPrincipal(now),
				taskapi.Target{Kind: "workbench", ID: "user-1"}, "workbench", capability)
			if !errors.Is(err, taskapi.ErrDenied) {
				t.Fatalf("capability %q: want ErrDenied, got %v", capability, err)
			}
			if resolver.calls != 0 || targets.authorizeCalls != 0 {
				t.Fatalf("invalid cancel capability reached resolver or identity: resolver=%d authorize=%d",
					resolver.calls, targets.authorizeCalls)
			}
		})
	}
}

// A persistence failure reaching the adapter from identity stays recognizable
// as identityapi.ErrUnavailable and is never folded into taskapi.ErrDenied, so
// consumers map it to "unavailable" instead of an authorization refusal.
func TestTargetAuthorizer_IdentityUnavailableIsPropagated(t *testing.T) {
	now := time.Now().UTC()
	unavailable := fmt.Errorf("identity: %w", identityapi.ErrUnavailable)

	t.Run("authorize", func(t *testing.T) {
		targets := &fakeTargets{authorizeErr: unavailable}
		resolver := &fakeResolver{owner: "user-1", epoch: 1}
		adapter, _ := New(Deps{Targets: targets, Resolver: resolver, Now: func() time.Time { return now }})
		_, err := adapter.Authorize(context.Background(), testPrincipal(now), "task-1",
			taskapi.Target{Kind: "workbench", ID: "user-1"}, "workbench", "image", "write")
		if !errors.Is(err, identityapi.ErrUnavailable) {
			t.Fatalf("want identityapi.ErrUnavailable, got %v", err)
		}
		if errors.Is(err, taskapi.ErrDenied) {
			t.Fatalf("unavailable was folded into ErrDenied: %v", err)
		}
		if targets.issueCalls != 0 {
			t.Fatalf("unavailable authorization still minted a grant: %d", targets.issueCalls)
		}
	})

	t.Run("issue_control_grant", func(t *testing.T) {
		targets := &fakeTargets{issueErr: unavailable}
		resolver := &fakeResolver{owner: "user-1", epoch: 1}
		adapter, _ := New(Deps{Targets: targets, Resolver: resolver, Now: func() time.Time { return now }})
		_, err := adapter.Authorize(context.Background(), testPrincipal(now), "task-1",
			taskapi.Target{Kind: "workbench", ID: "user-1"}, "workbench", "image", "write")
		if !errors.Is(err, identityapi.ErrUnavailable) {
			t.Fatalf("want identityapi.ErrUnavailable, got %v", err)
		}
		if errors.Is(err, taskapi.ErrDenied) {
			t.Fatalf("unavailable issue was folded into ErrDenied: %v", err)
		}
	})

	t.Run("cancel", func(t *testing.T) {
		targets := &fakeTargets{authorizeErr: unavailable}
		resolver := &fakeResolver{owner: "user-1", epoch: 1}
		adapter, _ := New(Deps{Targets: targets, Resolver: resolver, Now: func() time.Time { return now }})
		err := adapter.AuthorizeCancel(context.Background(), testPrincipal(now),
			taskapi.Target{Kind: "workbench", ID: "user-1"}, "workbench", "write")
		if !errors.Is(err, identityapi.ErrUnavailable) {
			t.Fatalf("want identityapi.ErrUnavailable, got %v", err)
		}
		if errors.Is(err, taskapi.ErrDenied) {
			t.Fatalf("unavailable cancel was folded into ErrDenied: %v", err)
		}
		if targets.issueCalls != 0 {
			t.Fatalf("cancel minted a grant: %d", targets.issueCalls)
		}
	})
}

func TestTargetAuthorizer_IdentityDenialStaysDenied(t *testing.T) {
	now := time.Now().UTC()
	targets := &fakeTargets{deny: true}
	resolver := &fakeResolver{owner: "user-1", epoch: 1}
	adapter, _ := New(Deps{Targets: targets, Resolver: resolver, Now: func() time.Time { return now }})
	_, err := adapter.Authorize(context.Background(), testPrincipal(now), "task-1",
		taskapi.Target{Kind: "workbench", ID: "user-1"}, "workbench", "image", "write")
	if !errors.Is(err, taskapi.ErrDenied) {
		t.Fatalf("want ErrDenied, got %v", err)
	}
	if errors.Is(err, identityapi.ErrUnavailable) {
		t.Fatalf("denial reported as unavailable: %v", err)
	}
}
