package taskadapters

import (
	"context"
	"errors"
	"testing"
	"time"

	identityapi "bashart/backend/capability/identity/api"
	taskapi "bashart/backend/capability/task/api"
)

type fakeTargets struct {
	authorizeCalls int
	issueCalls     int
	deny           bool
	denyIssue      bool
	expired        bool
	lastAuthorize  identityapi.AccessRequest
	lastIssue      identityapi.AccessRequest
	lastPrincipal  identityapi.Principal
}

func (f *fakeTargets) Authorize(_ context.Context, principal identityapi.Principal, request identityapi.AccessRequest) error {
	f.authorizeCalls++
	f.lastAuthorize = request
	f.lastPrincipal = principal
	if f.deny {
		return errors.New("denied")
	}
	return nil
}

func (f *fakeTargets) IssueControlGrant(_ context.Context, principal identityapi.Principal, request identityapi.AccessRequest) (identityapi.Grant, error) {
	f.issueCalls++
	f.lastIssue = request
	f.lastPrincipal = principal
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
		Capabilities: []string{"read", "write"}, IssuedAt: now.Add(-time.Second), ExpiresAt: now.Add(time.Minute),
	}
}

func TestTargetAuthorizer_IdentityAuthorizeThenControlGrant(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	targets := &fakeTargets{}
	resolver := &fakeResolver{owner: "user-1", epoch: 7}
	adapter, err := NewTargetAuthorizer(AuthorizerDeps{Targets: targets, Resolver: resolver, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	principal := testPrincipal(now)
	grant, err := adapter.Authorize(context.Background(), principal, "task-1",
		taskapi.Target{Kind: "workbench", ID: "user-1"}, "workbench", "image", "image")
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
	adapter, _ := NewTargetAuthorizer(AuthorizerDeps{Targets: targets, Resolver: resolver, Now: func() time.Time { return now }})
	_, err := adapter.Authorize(context.Background(), testPrincipal(now), "task-1",
		taskapi.Target{Kind: "workbench", ID: "user-2"}, "workbench", "image", "image")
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
	adapter, _ := NewTargetAuthorizer(AuthorizerDeps{Targets: targets, Resolver: resolver, Now: func() time.Time { return now }})
	_, err := adapter.Authorize(context.Background(), testPrincipal(now), "task-1",
		taskapi.Target{Kind: "workbench", ID: "user-1"}, "workbench", "image", "image")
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
			adapter, _ := NewTargetAuthorizer(AuthorizerDeps{Targets: targets, Resolver: tc.res, Now: func() time.Time { return now }})
			_, err := adapter.Authorize(context.Background(), testPrincipal(now), "task-1",
				taskapi.Target{Kind: "workbench", ID: "user-1"}, "workbench", "image", "image")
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
	adapter, _ := NewTargetAuthorizer(AuthorizerDeps{Targets: targets, Resolver: resolver, Now: func() time.Time { return now }})
	_, err := adapter.Authorize(context.Background(), testPrincipal(now), "task-1",
		taskapi.Target{Kind: "workbench", ID: "user-1"}, "workbench", "image", "image")
	if !errors.Is(err, taskapi.ErrDenied) {
		t.Fatalf("want ErrDenied for expired grant, got %v", err)
	}
}

type fakeSink struct{ calls int }

func (s *fakeSink) Deliver(context.Context, string, taskapi.Completion) error {
	s.calls++
	return nil
}

func TestSinkRouter_RoutesByConsumerAndFailsClosedForUnknown(t *testing.T) {
	workbench := &fakeSink{}
	router, err := NewSinkRouter(SinkDeps{Sinks: map[string]ResultSink{"workbench": workbench}})
	if err != nil {
		t.Fatal(err)
	}
	if err := router.Deliver(context.Background(), "workbench", "task-1", taskapi.Completion{Status: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	if workbench.calls != 1 {
		t.Fatalf("sink calls = %d", workbench.calls)
	}
	if err := router.Deliver(context.Background(), "missing", "task-1", taskapi.Completion{Status: "succeeded"}); err == nil {
		t.Fatal("unknown consumer was accepted")
	}
	if _, err := NewSinkRouter(SinkDeps{}); err == nil {
		t.Fatal("empty sink table was accepted")
	}
}
