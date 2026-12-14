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
	calls int
	deny  bool
	last  identityapi.AccessRequest
}

func (f *fakeTargets) Authorize(_ context.Context, _ identityapi.Principal, request identityapi.AccessRequest) error {
	f.calls++
	f.last = request
	if f.deny {
		return errors.New("denied")
	}
	return nil
}

type fakeGrants struct{ calls int }

func (f *fakeGrants) IssueRunLease(context.Context, identityapi.GrantRequest) (identityapi.Grant, error) {
	return identityapi.Grant{}, errors.New("not used")
}
func (f *fakeGrants) VerifyRunLease(context.Context, string, []byte) (identityapi.Claims, error) {
	return identityapi.Claims{}, errors.New("not used")
}
func (f *fakeGrants) IssueTaskGrant(_ context.Context, request identityapi.GrantRequest) (identityapi.Grant, error) {
	f.calls++
	if request.TaskID == "" || request.UserID == "" || len(request.Body) == 0 {
		return identityapi.Grant{}, errors.New("grant request incomplete")
	}
	return identityapi.Grant{Token: "signed-token", ExpiresAt: time.Now().Add(time.Hour)}, nil
}
func (f *fakeGrants) VerifyTaskGrant(context.Context, string, []byte) (identityapi.Claims, error) {
	return identityapi.Claims{}, errors.New("not used")
}

func TestTargetAuthorizer_IdentityAuthorizeThenGrantMint(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	targets := &fakeTargets{}
	grants := &fakeGrants{}
	adapter, err := NewTargetAuthorizer(AuthorizerDeps{Targets: targets, Grants: grants, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	principal := taskapi.Principal{UserID: "user-1", OwnerKind: "user", Actor: "user",
		Status: "active", Capabilities: []string{"write"}, IssuedAt: now.Add(-time.Second), ExpiresAt: now.Add(time.Minute)}
	grant, err := adapter.Authorize(context.Background(), principal, "task-1",
		taskapi.Target{Kind: "workbench", ID: "user-1"}, "workbench", "image", "image")
	if err != nil || grant.ID == "" || !grant.ExpiresAt.After(now) {
		t.Fatalf("grant=%+v err=%v", grant, err)
	}
	if targets.calls != 1 || grants.calls != 1 || targets.last.Kind != "workbench" ||
		len(targets.last.Owners) != 1 || targets.last.Owners[0] != "user-1" {
		t.Fatalf("identity calls targets=%d grants=%d last=%+v", targets.calls, grants.calls, targets.last)
	}
}

func TestTargetAuthorizer_DenialNeverMintsGrant(t *testing.T) {
	now := time.Now().UTC()
	targets := &fakeTargets{deny: true}
	grants := &fakeGrants{}
	adapter, _ := NewTargetAuthorizer(AuthorizerDeps{Targets: targets, Grants: grants, Now: func() time.Time { return now }})
	_, err := adapter.Authorize(context.Background(),
		taskapi.Principal{UserID: "user-2", OwnerKind: "user", Actor: "user", Status: "active",
			Capabilities: []string{"write"}, IssuedAt: now, ExpiresAt: now.Add(time.Minute)},
		"task-1", taskapi.Target{Kind: "workbench", ID: "user-1"}, "workbench", "image", "image")
	if !errors.Is(err, taskapi.ErrDenied) {
		t.Fatalf("want ErrDenied, got %v", err)
	}
	if targets.calls != 1 || grants.calls != 0 {
		t.Fatalf("denied request minted a grant: targets=%d grants=%d", targets.calls, grants.calls)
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
