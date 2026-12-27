package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/task/api"
)

type fakeStore struct {
	task         api.ExecutionTask
	loadErr      error
	released     int
	markAccepted int
	finishCalls  int
	lastFinish   api.Completion
	claimOK      bool
	claim        api.Claim
	releaseErr   error
}

func (s *fakeStore) ClaimNext(context.Context, string, string, string, string, time.Time, time.Duration) (api.Claim, bool, error) {
	return s.claim, s.claimOK, nil
}
func (s *fakeStore) LoadExecution(context.Context, string) (api.ExecutionTask, error) {
	if s.loadErr != nil {
		return api.ExecutionTask{}, s.loadErr
	}
	return s.task, nil
}
func (s *fakeStore) MarkAccepted(context.Context, string, string, string, int64, time.Time) error {
	s.markAccepted++
	return nil
}
func (s *fakeStore) FinishTask(_ context.Context, _ string, _ string, _ int64, completion api.Completion, _ time.Time) error {
	s.finishCalls++
	s.lastFinish = completion
	return nil
}
func (s *fakeStore) ReleaseLease(context.Context, string, string, time.Time) error {
	s.released++
	return s.releaseErr
}

type fakeBilling struct {
	running, settled int
	settleErr        error
	lastOrderID      string
	lastUsage        api.Usage
	order            billingapi.Order
	orderErr         error
}

func (b *fakeBilling) MarkRunning(context.Context, string, string) error { b.running++; return nil }
func (b *fakeBilling) Settle(_ context.Context, orderID string, usage api.Usage) error {
	b.settled++
	b.lastOrderID = orderID
	b.lastUsage = usage
	return b.settleErr
}

func (b *fakeBilling) Order(context.Context, string) (billingapi.Order, error) {
	return b.order, b.orderErr
}

func execFixture() (*T, *fakeStore, *fakeBilling, time.Time) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	store := &fakeStore{task: api.ExecutionTask{
		TaskID: "task-1", UserID: "user-1", OwnerKind: "user", ConsumerKind: "workbench",
		TargetKind: "workbench", TargetID: "user-1", BillingOrderID: "order-1",
		GrantID: "grant-1", GrantSubject: "user-1", Capabilities: []string{"write"},
		GrantExpiresAt: now.Add(time.Hour), BindingEpoch: 2, TaskEpoch: 2,
		LeaseOwner: "worker-1", LeaseExpiresAt: now.Add(time.Minute), Status: "running",
		AuthorizedMicrocredits: 1000,
	}}
	billing := &fakeBilling{}
	svc, err := New(Deps{Store: store, Billing: billing, Now: func() time.Time { return now }})
	if err != nil {
		panic(err)
	}
	return svc, store, billing, now
}

func TestFenceClaimed_FailureReleasesLeaseAndReturnsError(t *testing.T) {
	svc, store, _, _ := execFixture()
	store.task.BindingEpoch = 1
	lease, err := svc.FenceClaimed(context.Background(), "task-1", "worker-1")
	if !errors.Is(err, api.ErrLeaseLost) || lease.TaskID != "" {
		t.Fatalf("lease=%+v err=%v", lease, err)
	}
	if store.released != 1 {
		t.Fatalf("released=%d", store.released)
	}
	if store.markAccepted != 0 || store.finishCalls != 0 {
		t.Fatal("failed fence reached a mutation")
	}
}

func TestFenceClaimed_MissingBindingReleasesLeaseAndReturnsLeaseInvalid(t *testing.T) {
	svc, store, _, _ := execFixture()
	store.loadErr = api.ErrNotFound
	lease, err := svc.FenceClaimed(context.Background(), "task-1", "worker-1")
	if !errors.Is(err, api.ErrLeaseInvalid) || lease.TaskID != "" {
		t.Fatalf("lease=%+v err=%v", lease, err)
	}
	if store.released != 1 {
		t.Fatalf("released=%d", store.released)
	}
}

func TestFenceClaimed_ExpiredGrantAndWrongWorkerFailClosed(t *testing.T) {
	svc, store, _, now := execFixture()
	store.task.GrantExpiresAt = now
	if _, err := svc.FenceClaimed(context.Background(), "task-1", "worker-1"); !errors.Is(err, api.ErrLeaseInvalid) {
		t.Fatalf("expired grant err=%v", err)
	}
	svc2, store2, _, _ := execFixture()
	if _, err := svc2.FenceClaimed(context.Background(), "task-1", "worker-2"); !errors.Is(err, api.ErrLeaseLost) {
		t.Fatalf("wrong worker err=%v", err)
	}
	if store2.released != 1 || store.released != 1 {
		t.Fatalf("release counts store=%d store2=%d", store.released, store2.released)
	}
}

func TestFenceClaimed_SurfacesLeaseReleaseFailure(t *testing.T) {
	svc, store, _, _ := execFixture()
	store.task.BindingEpoch = 1
	store.releaseErr = errors.New("release write failed")
	lease, err := svc.FenceClaimed(context.Background(), "task-1", "worker-1")
	if lease.TaskID != "" || !errors.Is(err, api.ErrLeaseLost) {
		t.Fatalf("lease=%+v err=%v", lease, err)
	}
	if !strings.Contains(err.Error(), "release write failed") {
		t.Fatalf("release failure was swallowed: %v", err)
	}
}

func TestApply_CompleteSendsMeasuredUsageWithoutInjectingAmount(t *testing.T) {
	svc, store, billing, _ := execFixture()
	usage := api.Usage{InputTokens: 120, OutputTokens: 30, CachedTokens: 10, CacheWriteTokens: 4, ActualDurationMillis: 4321}
	err := svc.Apply(context.Background(), Command{
		Kind: "complete", TaskID: "task-1", WorkerID: "worker-1",
		Completion: api.Completion{Status: "succeeded", Usage: usage, ResultJSON: json.RawMessage(`{"ok":true}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if billing.settled != 1 || billing.lastOrderID != "order-1" || billing.lastUsage != usage {
		t.Fatalf("settle order=%q usage=%+v calls=%d", billing.lastOrderID, billing.lastUsage, billing.settled)
	}
	if store.finishCalls != 1 || store.lastFinish.Usage != usage || store.lastFinish.Status != "succeeded" {
		t.Fatalf("finish completion = %+v calls=%d", store.lastFinish, store.finishCalls)
	}
}

// The reported billable count (Quantity) reaches the billing settle port and the
// persisted completion unchanged; a non-negative count is accepted.
func TestApply_CompleteSendsQuantityToSettle(t *testing.T) {
	svc, store, billing, _ := execFixture()
	usage := api.Usage{InputTokens: 120, OutputTokens: 30, Quantity: 3}
	err := svc.Apply(context.Background(), Command{
		Kind: "complete", TaskID: "task-1", WorkerID: "worker-1",
		Completion: api.Completion{Status: "succeeded", Usage: usage, ResultJSON: json.RawMessage(`{"ok":true}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if billing.settled != 1 || billing.lastUsage.Quantity != 3 {
		t.Fatalf("settle usage=%+v calls=%d", billing.lastUsage, billing.settled)
	}
	if store.finishCalls != 1 || store.lastFinish.Usage.Quantity != 3 {
		t.Fatalf("finish completion = %+v calls=%d", store.lastFinish, store.finishCalls)
	}
}

func TestApply_CompleteZeroUsageStaysZeroAndIsNotDefaultedToAuthorizedAmount(t *testing.T) {
	svc, store, billing, _ := execFixture()
	if err := svc.Apply(context.Background(), Command{
		Kind: "complete", TaskID: "task-1", WorkerID: "worker-1",
		Completion: api.Completion{Status: "succeeded"},
	}); err != nil {
		t.Fatal(err)
	}
	if billing.settled != 1 || billing.lastUsage != (api.Usage{}) {
		t.Fatalf("settled=%d usage=%+v", billing.settled, billing.lastUsage)
	}
	if store.finishCalls != 1 || store.lastFinish.Usage != (api.Usage{}) {
		t.Fatalf("finish=%d completion=%+v", store.finishCalls, store.lastFinish)
	}
}

func TestApply_CompleteRejectsNegativeUsageBeforeSettle(t *testing.T) {
	cases := map[string]api.Usage{
		"input":    {InputTokens: -1},
		"output":   {OutputTokens: -1},
		"cached":   {CachedTokens: -1},
		"cache_wr": {CacheWriteTokens: -1},
		"duration": {ActualDurationMillis: -1},
		"quantity": {Quantity: -1},
	}
	for name, usage := range cases {
		t.Run(name, func(t *testing.T) {
			svc, store, billing, _ := execFixture()
			err := svc.Apply(context.Background(), Command{
				Kind: "complete", TaskID: "task-1", WorkerID: "worker-1",
				Completion: api.Completion{Status: "succeeded", Usage: usage},
			})
			if !errors.Is(err, api.ErrInvalid) {
				t.Fatalf("err=%v", err)
			}
			if billing.settled != 0 || store.finishCalls != 0 {
				t.Fatal("negative usage settled or finished")
			}
		})
	}
}

func TestApply_CompleteDoesNotFinishWhenSettleFails(t *testing.T) {
	svc, store, billing, _ := execFixture()
	boom := errors.New("billing settle failed")
	billing.settleErr = boom
	err := svc.Apply(context.Background(), Command{
		Kind: "complete", TaskID: "task-1", WorkerID: "worker-1",
		Completion: api.Completion{Status: "succeeded", Usage: api.Usage{OutputTokens: 5}},
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err=%v", err)
	}
	if billing.settled != 1 || store.finishCalls != 0 {
		t.Fatalf("settled=%d finish=%d", billing.settled, store.finishCalls)
	}
}

func TestApply_AcceptedThenCompleteAndFailKeepBillingSemantics(t *testing.T) {
	svc, store, billing, _ := execFixture()
	if err := svc.Apply(context.Background(), Command{Kind: "accepted", TaskID: "task-1", WorkerID: "worker-1", ProviderRequestID: "provider-1"}); err != nil {
		t.Fatal(err)
	}
	if billing.running != 1 || store.markAccepted != 1 {
		t.Fatalf("accepted running=%d store=%d", billing.running, store.markAccepted)
	}
	if err := svc.Apply(context.Background(), Command{Kind: "complete", TaskID: "task-1", WorkerID: "worker-1",
		Completion: api.Completion{Status: "succeeded", Usage: api.Usage{InputTokens: 1, OutputTokens: 2}}}); err != nil {
		t.Fatal(err)
	}
	if billing.settled != 1 || store.finishCalls != 1 {
		t.Fatalf("complete settled=%d finish=%d", billing.settled, store.finishCalls)
	}
	svc2, store2, billing2, _ := execFixture()
	if err := svc2.Apply(context.Background(), Command{Kind: "fail", TaskID: "task-1", WorkerID: "worker-1",
		Completion: api.Completion{Status: "failed", Error: "upstream rejected"}}); err != nil {
		t.Fatal(err)
	}
	if billing2.settled != 0 || store2.finishCalls != 1 {
		t.Fatal("failure must not settle money; the billing auto-refund scan owns release")
	}
}

func TestClaimScoped_RequiresScopeConsumer(t *testing.T) {
	svc, _, _, _ := execFixture()
	if _, err := svc.ClaimScoped(context.Background(), "", "", "", "worker-1", time.Minute); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("blank scope err=%v", err)
	}
}

func TestApply_CompleteConvergesWhenOrderAlreadySettled(t *testing.T) {
	svc, store, billing, _ := execFixture()
	billing.settleErr = errors.New("order: already settled at 900; refusing a different actual 1000")
	billing.order = billingapi.Order{ID: "order-1", Status: "settled"}
	err := svc.Apply(context.Background(), Command{
		Kind: "complete", TaskID: "task-1", WorkerID: "worker-1",
		Completion: api.Completion{Status: "succeeded", Usage: api.Usage{OutputTokens: 7}},
	})
	if err != nil {
		t.Fatalf("already settled order did not converge the task: %v", err)
	}
	if store.finishCalls != 1 {
		t.Fatalf("finishCalls = %d, want 1", store.finishCalls)
	}
	if billing.settled != 1 {
		t.Fatalf("settle calls = %d, want only the failed attempt (no second settle)", billing.settled)
	}
}

func TestApply_CompleteKeepsSettleErrorWhenOrderIsNotSettled(t *testing.T) {
	svc, store, billing, _ := execFixture()
	boom := errors.New("billing store unavailable")
	billing.settleErr = boom
	billing.order = billingapi.Order{ID: "order-1", Status: "running"}
	err := svc.Apply(context.Background(), Command{
		Kind: "complete", TaskID: "task-1", WorkerID: "worker-1",
		Completion: api.Completion{Status: "succeeded"},
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the original settle error", err)
	}
	if store.finishCalls != 0 {
		t.Fatalf("finishCalls = %d, want 0 when the order is not settled", store.finishCalls)
	}
}

func TestApply_UnbilledControlLeaseNeverTouchesBilling(t *testing.T) {
	svc, store, billing, _ := execFixture()
	store.task.Unbilled = true
	store.task.BillingOrderID = ""
	if err := svc.Apply(context.Background(), Command{
		Kind: "complete", TaskID: "task-1", WorkerID: "worker-1",
		Completion: api.Completion{Status: "succeeded"},
	}); err != nil {
		t.Fatalf("unbilled complete: %v", err)
	}
	if store.finishCalls != 1 {
		t.Fatalf("unbilled finish calls = %d", store.finishCalls)
	}
	if billing.settled != 0 || billing.running != 0 {
		t.Fatalf("unbilled lease touched billing: settle=%d running=%d", billing.settled, billing.running)
	}
	if err := svc.Apply(context.Background(), Command{
		Kind: "accepted", TaskID: "task-1", WorkerID: "worker-1", ProviderRequestID: "provider-1",
	}); err != nil {
		t.Fatalf("unbilled accepted: %v", err)
	}
	if billing.running != 0 || store.markAccepted != 1 {
		t.Fatalf("unbilled accepted touched billing=%d markAccepted=%d", billing.running, store.markAccepted)
	}
}
