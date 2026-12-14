// Package contracttest exercises the task control plane through its public api
// with in-memory fakes. It proves the submission ordering, idempotency,
// no-write quote and unified snapshot are implementable without any IO.
package contracttest

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/task/api"
)

type memoryStore struct {
	tasks       map[string]api.TaskSnapshot
	idem        map[string]memoryIdem
	submits     int
	claimOK     bool
	lastDraft   api.Draft
	releaseCall int
	retryFound  bool
}

type memoryIdem struct {
	fingerprint string
	taskID      string
	orderID     string
}

func newMemoryStore() *memoryStore {
	return &memoryStore{tasks: map[string]api.TaskSnapshot{}, idem: map[string]memoryIdem{}}
}

func (s *memoryStore) CheckIdempotency(_ context.Context, keyHash, fingerprint string) (api.Handle, bool, error) {
	rec, ok := s.idem[keyHash]
	if !ok {
		return api.Handle{}, false, nil
	}
	if rec.fingerprint != fingerprint {
		return api.Handle{}, false, api.ErrFingerprintMismatch
	}
	return api.Handle{TaskID: rec.taskID, OrderID: rec.orderID, Status: "queued", Replayed: true}, true, nil
}

func (s *memoryStore) Submit(_ context.Context, draft api.Draft) (api.Handle, bool, error) {
	s.submits++
	s.lastDraft = draft
	if rec, ok := s.idem[draft.KeyHash]; ok {
		if rec.fingerprint != draft.Fingerprint {
			return api.Handle{}, false, api.ErrFingerprintMismatch
		}
		return api.Handle{TaskID: rec.taskID, OrderID: rec.orderID, Status: "queued", Replayed: true}, true, nil
	}
	orderID := "order-" + draft.TaskID
	s.idem[draft.KeyHash] = memoryIdem{fingerprint: draft.Fingerprint, taskID: draft.TaskID, orderID: orderID}
	s.tasks[draft.TaskID] = api.TaskSnapshot{
		ID: draft.TaskID, UserID: draft.Principal.UserID, Type: draft.Prepared.TaskType,
		ConsumerKind: draft.Submission.ConsumerKind, TargetKind: draft.Submission.Target.Kind,
		TargetID: draft.Submission.Target.ID, Execution: api.Execution{Status: "queued", Stage: "queued"},
		Billing: api.Billing{OrderID: orderID}, Resources: []api.Resource{}, CreatedAt: draft.Now, UpdatedAt: draft.Now,
	}
	return api.Handle{TaskID: draft.TaskID, OrderID: orderID, Status: "queued"}, false, nil
}

func (s *memoryStore) ReadTask(_ context.Context, taskID string) (api.TaskSnapshot, error) {
	snap, ok := s.tasks[taskID]
	if !ok {
		return api.TaskSnapshot{}, api.ErrNotFound
	}
	return snap, nil
}

func (s *memoryStore) ClaimNext(_ context.Context, workerID string, now time.Time, lease time.Duration) (api.Claim, bool, error) {
	if !s.claimOK {
		return api.Claim{}, false, nil
	}
	task := api.ExecutionTask{TaskID: "task-1", UserID: "user-1", OwnerKind: "user",
		ConsumerKind: "workbench", TargetKind: "workbench", TargetID: "user-1", BillingOrderID: "order-1",
		GrantID: "grant-1", GrantSubject: "user:user-1", CapabilitiesJSON: `["write"]`,
		GrantExpiresAt: now.Add(time.Hour), BindingEpoch: 2, TaskEpoch: 2, LeaseOwner: workerID,
		LeaseExpiresAt: now.Add(lease), Status: "running", Stage: "claimed", AuthorizedMicrocredits: 1000}
	leaseValue := api.Lease{TaskID: task.TaskID, WorkerID: workerID, Epoch: 2, ExpiresAt: task.LeaseExpiresAt,
		GrantExpiresAt: task.GrantExpiresAt, AuthorizedMicrocredits: 1000}
	return api.Claim{Lease: leaseValue, Task: task}, true, nil
}

func (s *memoryStore) LoadExecution(context.Context, string) (api.ExecutionTask, error) {
	return api.ExecutionTask{}, api.ErrNotFound
}

func (s *memoryStore) MarkAccepted(context.Context, string, string, string, int64, time.Time) error {
	return nil
}

func (s *memoryStore) FinishTask(context.Context, string, string, int64, api.Completion, time.Time) error {
	return nil
}

func (s *memoryStore) ReleaseLease(context.Context, string, string, time.Time) error {
	s.releaseCall++
	return nil
}

func (s *memoryStore) LoadRetry(context.Context, string, string) (int64, bool, bool, string, bool, error) {
	if !s.retryFound {
		return 0, false, false, "", false, nil
	}
	return 1000, true, false, "order-1", true, nil
}

func (s *memoryStore) TaskFactForOrder(context.Context, string) (string, bool, bool, error) {
	return "", false, false, nil
}

type memoryAuthorizer struct {
	calls int
	deny  bool
}

func (a *memoryAuthorizer) Authorize(context.Context, api.Principal, string, api.Target, string, string, string) (api.Grant, error) {
	a.calls++
	if a.deny {
		return api.Grant{}, errors.New("target is not owned by principal")
	}
	return api.Grant{ID: "grant-1", ExpiresAt: time.Now().Add(time.Hour)}, nil
}

type memoryPreparer struct {
	calls int
}

func (p *memoryPreparer) Prepare(context.Context, api.PrepareRequest) (api.Prepared, error) {
	p.calls++
	return api.Prepared{TaskType: "canvas_image", Capability: "image", Operation: "text_to_image",
		LogicalModelID: "model-1", LogicalModelRevisionID: "rev-1", RouteID: "route-1",
		ChannelModelID: "cm-1", ChannelID: "channel-1", Model: "mock-image", Protocol: "image.openai",
		InputJSON: `{"prompt":"safe"}`, PlanJSON: `{}`, ChargeMicrocredits: 1000, MultiplierBPS: 10000}, nil
}

type memoryBilling struct {
	orders map[string]api.Order
}

func (b *memoryBilling) Order(_ context.Context, orderID string) (api.Order, error) {
	order, ok := b.orders[orderID]
	if !ok {
		return api.Order{}, errors.New("missing order")
	}
	return order, nil
}
func (b *memoryBilling) MarkRunning(context.Context, string, string) error { return nil }
func (b *memoryBilling) Settle(context.Context, string, int64) error       { return nil }

type memoryWake struct{ calls int }

func (w *memoryWake) Wake(context.Context, string) error { w.calls++; return nil }

type fixture struct {
	deps     api.Deps
	store    *memoryStore
	auth     *memoryAuthorizer
	preparer *memoryPreparer
	billing  *memoryBilling
	wake     *memoryWake
}

func newFixture() *fixture {
	store := newMemoryStore()
	auth := &memoryAuthorizer{}
	prep := &memoryPreparer{}
	billing := &memoryBilling{orders: map[string]api.Order{
		"order-task-1": {ID: "order-task-1", UserID: "user-1", Status: "settled",
			ReservedMicrocredits: 1000, ActualMicrocredits: 900},
		"order-1": {ID: "order-1", UserID: "user-1", Status: "settled",
			ReservedMicrocredits: 1000, ActualMicrocredits: 900},
	}}
	wake := &memoryWake{}
	seq := 0
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	deps := api.Deps{
		Store: store, Authorizer: auth, Preparer: prep, Billing: billing, Wake: wake,
		Now:   func() time.Time { return now },
		NewID: func() (string, error) { seq++; return "task-" + string(rune('0'+seq)), nil },
	}
	return &fixture{deps: deps, store: store, auth: auth, preparer: prep, billing: billing, wake: wake}
}

func principal() api.Principal {
	return api.Principal{UserID: "user-1", OwnerKind: "user", Actor: "user", Capabilities: []string{"write"}}
}

func submission() api.Submission {
	return api.Submission{Target: api.Target{Kind: "workbench", ID: "user-1"}, ConsumerKind: "workbench",
		IdempotencyKey: "key-1", Intent: api.Intent{Capability: "image", Model: "image-logical", Prompt: "a cat"}}
}

// Run executes the task contract suite.
func Run(t *testing.T, newModule func(api.Deps) (api.ControlPlane, error)) {
	t.Helper()
	ctx := context.Background()

	t.Run("submit_authorizes_before_preflight", func(t *testing.T) {
		f := newFixture()
		f.auth.deny = true
		svc, err := newModule(f.deps)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.SubmitForPrincipal(ctx, principal(), submission()); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("want ErrDenied, got %v", err)
		}
		if f.auth.calls != 1 || f.preparer.calls != 0 || f.store.submits != 0 || f.wake.calls != 0 {
			t.Fatalf("authorization order violated: auth=%d prep=%d store=%d wake=%d",
				f.auth.calls, f.preparer.calls, f.store.submits, f.wake.calls)
		}
	})

	t.Run("submit_replay_and_different_fingerprint_conflict", func(t *testing.T) {
		f := newFixture()
		svc, err := newModule(f.deps)
		if err != nil {
			t.Fatal(err)
		}
		first, err := svc.SubmitForPrincipal(ctx, principal(), submission())
		if err != nil || first.Replayed || f.store.submits != 1 || f.wake.calls != 1 {
			t.Fatalf("first=%+v err=%v submits=%d wake=%d", first, err, f.store.submits, f.wake.calls)
		}
		second, err := svc.SubmitForPrincipal(ctx, principal(), submission())
		if err != nil || !second.Replayed || second.TaskID != first.TaskID || f.store.submits != 1 {
			t.Fatalf("second=%+v err=%v submits=%d", second, err, f.store.submits)
		}
		changed := submission()
		changed.Intent.Prompt = "a different cat"
		if _, err := svc.SubmitForPrincipal(ctx, principal(), changed); !errors.Is(err, api.ErrFingerprintMismatch) {
			t.Fatalf("want ErrFingerprintMismatch, got %v", err)
		}
	})

	t.Run("quote_is_no_write_and_authorized", func(t *testing.T) {
		f := newFixture()
		svc, err := newModule(f.deps)
		if err != nil {
			t.Fatal(err)
		}
		quote, err := svc.QuoteTask(ctx, principal(), api.Target{Kind: "workbench", ID: "user-1"},
			api.Intent{Capability: "image", Model: "image-logical", Prompt: "a cat"})
		if err != nil || quote.AmountMicrocredits != 1000 {
			t.Fatalf("quote=%+v err=%v", quote, err)
		}
		if f.store.submits != 0 || f.auth.calls != 1 || f.preparer.calls != 1 {
			t.Fatalf("quote wrote or skipped auth: store=%d auth=%d prep=%d",
				f.store.submits, f.auth.calls, f.preparer.calls)
		}
		f.auth.deny = true
		if _, err := svc.QuoteTask(ctx, principal(), api.Target{Kind: "workbench", ID: "user-1"},
			api.Intent{Capability: "image", Model: "image-logical", Prompt: "a cat"}); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("denied quote err=%v", err)
		}
		if f.preparer.calls != 1 {
			t.Fatal("denied quote reached pricing")
		}
	})

	t.Run("snapshot_is_unified_and_owner_only", func(t *testing.T) {
		f := newFixture()
		svc, err := newModule(f.deps)
		if err != nil {
			t.Fatal(err)
		}
		handle, err := svc.SubmitForPrincipal(ctx, principal(), submission())
		if err != nil {
			t.Fatal(err)
		}
		snap, err := svc.Snapshot(ctx, principal(), handle.TaskID)
		if err != nil {
			t.Fatal(err)
		}
		if snap.Billing.Status != "settled" || snap.Billing.Amount != 1000 || snap.Billing.Charged != 900 ||
			snap.Resources == nil || snap.Actions == nil || snap.Execution.Status == "" {
			t.Fatalf("snapshot incomplete: %+v", snap)
		}
		other := principal()
		other.UserID = "user-2"
		if _, err := svc.Snapshot(ctx, other, handle.TaskID); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("cross-owner snapshot err=%v", err)
		}
	})

	t.Run("type_for_capability_is_the_only_naming_rule", func(t *testing.T) {
		f := newFixture()
		svc, err := newModule(f.deps)
		if err != nil {
			t.Fatal(err)
		}
		if svc.TypeForCapability("image") != "canvas_image" || svc.TypeForCapability(" VIDEO ") != "canvas_video" {
			t.Fatal("task type naming drifted")
		}
		if svc.TypeForCapability("custom") != "" {
			t.Fatal("unknown capability received a fabricated task type")
		}
	})
}
