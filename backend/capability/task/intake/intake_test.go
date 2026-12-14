package intake

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/task/api"
)

type fakeStore struct {
	existing  api.Handle
	found     bool
	checkErr  error
	submits   int
	lastDraft api.Draft
	submitErr error
}

func (s *fakeStore) CheckIdempotency(context.Context, string, string) (api.Handle, bool, error) {
	return s.existing, s.found, s.checkErr
}

func (s *fakeStore) Submit(_ context.Context, draft api.Draft) (api.Handle, bool, error) {
	s.submits++
	s.lastDraft = draft
	if s.submitErr != nil {
		return api.Handle{}, false, s.submitErr
	}
	return api.Handle{TaskID: draft.TaskID, OrderID: "order-1", Status: "queued"}, false, nil
}

type fakeAuthorizer struct {
	calls int
	err   error
}

func (a *fakeAuthorizer) Authorize(_ context.Context, _ api.Principal, _ string, _ api.Target, _, _, _ string) (api.Grant, error) {
	a.calls++
	if a.err != nil {
		return api.Grant{}, a.err
	}
	return api.Grant{ID: "grant-1", ExpiresAt: time.Now().Add(time.Hour)}, nil
}

type fakePreparer struct {
	calls int
	err   error
	out   api.Prepared
}

func (p *fakePreparer) Prepare(context.Context, api.PrepareRequest) (api.Prepared, error) {
	p.calls++
	if p.err != nil {
		return api.Prepared{}, p.err
	}
	out := p.out
	if out.ChargeMicrocredits == 0 {
		out.ChargeMicrocredits = 1000
	}
	if out.TaskType == "" {
		out.TaskType = "canvas_image"
	}
	if out.InputJSON == "" {
		out.InputJSON = `{"prompt":"hello sk-secret-token-123","api_key":"hidden"}`
	}
	out.PlanJSON = `{"authorization":"Bearer supersecret"}`
	return out, nil
}

type fakeWake struct{ calls int }

func (w *fakeWake) Wake(context.Context, string) error { w.calls++; return nil }

func intakeFixture(t *testing.T) (*T, *fakeStore, *fakeAuthorizer, *fakePreparer, *fakeWake) {
	t.Helper()
	store := &fakeStore{}
	auth := &fakeAuthorizer{}
	prep := &fakePreparer{}
	wake := &fakeWake{}
	seq := 0
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	svc, err := New(Deps{
		Store: store, Authorizer: auth, Preparer: prep, Wake: wake,
		Now:   func() time.Time { return now },
		NewID: func() (string, error) { seq++; return "task-" + string(rune('0'+seq)), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return svc, store, auth, prep, wake
}

func intakePrincipal() api.Principal {
	return api.Principal{UserID: "user-1", OwnerKind: "user", Actor: "user", Capabilities: []string{"write"}}
}

func intakeSubmission() api.Submission {
	return api.Submission{
		Target: api.Target{Kind: "workbench", ID: "user-1"}, ConsumerKind: "workbench",
		IdempotencyKey: "idem-1", Intent: api.Intent{Capability: "image", Model: "image-logical", Prompt: "a cat"},
	}
}

func TestSubmit_AuthorizationPrecedesPreflightAndSecretsAreProtected(t *testing.T) {
	svc, store, auth, prep, wake := intakeFixture(t)
	handle, err := svc.Submit(context.Background(), intakePrincipal(), intakeSubmission())
	if err != nil {
		t.Fatal(err)
	}
	if auth.calls != 1 || prep.calls != 1 || store.submits != 1 || wake.calls != 1 {
		t.Fatalf("calls auth=%d prep=%d store=%d wake=%d", auth.calls, prep.calls, store.submits, wake.calls)
	}
	if handle.TaskID == "" || handle.OrderID != "order-1" {
		t.Fatalf("handle = %+v", handle)
	}
	draft := store.lastDraft
	if draft.Prepared.ChargeMicrocredits != 1000 || draft.KeyHash == "" || draft.Fingerprint == "" {
		t.Fatalf("draft = %+v", draft)
	}
	if strings.Contains(draft.Prepared.InputJSON, "sk-secret") || strings.Contains(draft.Prepared.InputJSON, "hidden") {
		t.Fatalf("secret survived input redaction: %s", draft.Prepared.InputJSON)
	}
	if strings.Contains(draft.Prepared.PlanJSON, "supersecret") {
		t.Fatalf("bearer secret survived plan redaction: %s", draft.Prepared.PlanJSON)
	}
}

func TestSubmit_DeniedTargetNeverReachesPreflightOrStore(t *testing.T) {
	svc, store, auth, prep, _ := intakeFixture(t)
	auth.err = errors.New("not your target")
	if _, err := svc.Submit(context.Background(), intakePrincipal(), intakeSubmission()); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("want ErrDenied, got %v", err)
	}
	if auth.calls != 1 || prep.calls != 0 || store.submits != 0 {
		t.Fatalf("calls auth=%d prep=%d store=%d", auth.calls, prep.calls, store.submits)
	}
}

func TestSubmit_ReplayIsAnsweredAfterAuthorizationBeforePricing(t *testing.T) {
	svc, store, auth, prep, wake := intakeFixture(t)
	store.found = true
	store.existing = api.Handle{TaskID: "original", OrderID: "order-old", Status: "queued"}
	handle, err := svc.Submit(context.Background(), intakePrincipal(), intakeSubmission())
	if err != nil || handle.TaskID != "original" || !handle.Replayed {
		t.Fatalf("handle=%+v err=%v", handle, err)
	}
	if auth.calls != 1 || prep.calls != 0 || store.submits != 0 || wake.calls != 0 {
		t.Fatalf("calls auth=%d prep=%d store=%d wake=%d", auth.calls, prep.calls, store.submits, wake.calls)
	}
}

func TestSubmit_InvalidPrincipalAndChargeCapFailClosed(t *testing.T) {
	svc, store, auth, prep, _ := intakeFixture(t)
	bad := intakePrincipal()
	bad.OwnerKind = "worker"
	if _, err := svc.Submit(context.Background(), bad, intakeSubmission()); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("invalid principal err=%v", err)
	}
	if auth.calls != 0 || prep.calls != 0 || store.submits != 0 {
		t.Fatal("invalid principal reached another dependency")
	}
	sub := intakeSubmission()
	sub.Intent.MaxChargeMicrocredits = 10
	if _, err := svc.Submit(context.Background(), intakePrincipal(), sub); !errors.Is(err, api.ErrChargeLimitExceeded) {
		t.Fatalf("charge cap err=%v", err)
	}
	if store.submits != 0 {
		t.Fatal("over-cap submission wrote a task")
	}
}

func TestQuote_NoStoreWritesAndUsesSameAuthGate(t *testing.T) {
	svc, store, auth, prep, _ := intakeFixture(t)
	quote, err := svc.Quote(context.Background(), intakePrincipal(),
		api.Target{Kind: "workbench", ID: "user-1"},
		api.Intent{Capability: "image", Model: "image-logical", Prompt: "a cat"})
	if err != nil || quote.AmountMicrocredits != 1000 {
		t.Fatalf("quote=%+v err=%v", quote, err)
	}
	if auth.calls != 1 || prep.calls != 1 || store.submits != 0 {
		t.Fatalf("calls auth=%d prep=%d store=%d", auth.calls, prep.calls, store.submits)
	}
	auth.err = errors.New("denied")
	if _, err := svc.Quote(context.Background(), intakePrincipal(),
		api.Target{Kind: "workbench", ID: "user-1"},
		api.Intent{Capability: "image", Model: "image-logical", Prompt: "a cat"}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("quote denied err=%v", err)
	}
	if prep.calls != 1 {
		t.Fatal("denied quote reached pricing")
	}
}

func TestTypeForCapability_IsSingleNamingRule(t *testing.T) {
	if TypeForCapability("image") != "canvas_image" || TypeForCapability(" VIDEO ") != "canvas_video" {
		t.Fatal("task type mapping drifted")
	}
	if TypeForCapability("custom") != "" {
		t.Fatal("unknown capability must not receive a fabricated task type")
	}
}
