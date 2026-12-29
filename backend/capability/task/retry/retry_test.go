package retry

import (
	"context"
	"errors"
	"fmt"
	"testing"

	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/task/api"
	"bashart/backend/foundation/tx"
)

type fakeStore struct {
	max           int64
	set, media    bool
	orderID       string
	found         bool
	err           error
	taskSnap      api.TaskSnapshot
	readErr       error
	readCalls     int
	replays       map[string]api.RequeueResult
	getReplayErr  error
	requeueResult api.RequeueResult
	requeueErr    error
	requeueCalls  int
	requeueTxCall int
	lastDraft     api.RequeueDraft
	attempts      []api.AttemptRecord
	attemptsErr   error
	attemptsCalls int
}

func (s *fakeStore) ReadTask(context.Context, string) (api.TaskSnapshot, error) {
	s.readCalls++
	if s.readErr != nil {
		return api.TaskSnapshot{}, s.readErr
	}
	return s.taskSnap, nil
}

func (s *fakeStore) LoadRetry(context.Context, string, string) (int64, bool, bool, string, bool, error) {
	return s.max, s.set, s.media, s.orderID, s.found, s.err
}

func (s *fakeStore) GetRetryRequest(_ context.Context, taskID, key string) (api.RequeueResult, bool, error) {
	if s.getReplayErr != nil {
		return api.RequeueResult{}, false, s.getReplayErr
	}
	res, ok := s.replays[taskID+"\x00"+key]
	if !ok {
		return api.RequeueResult{}, false, nil
	}
	res.Replayed = true
	return res, true, nil
}

func (s *fakeStore) RequeueTx(_ context.Context, txn tx.Tx, draft api.RequeueDraft) (api.RequeueResult, error) {
	s.requeueTxCall++
	s.lastDraft = draft
	if txn == nil {
		return api.RequeueResult{}, api.ErrInvalid
	}
	if s.requeueErr != nil {
		return api.RequeueResult{}, s.requeueErr
	}
	return s.requeueResult, nil
}

func (s *fakeStore) RequeueTask(_ context.Context, draft api.RequeueDraft) (api.RequeueResult, error) {
	s.requeueCalls++
	s.lastDraft = draft
	if s.requeueErr != nil {
		return api.RequeueResult{}, s.requeueErr
	}
	return s.requeueResult, nil
}

func (s *fakeStore) ListAttempts(context.Context, string) ([]api.AttemptRecord, error) {
	s.attemptsCalls++
	if s.attemptsErr != nil {
		return nil, s.attemptsErr
	}
	return s.attempts, nil
}

type fakeTx struct{}

func (fakeTx) Exec(context.Context, string, ...any) (int64, error) { return 0, nil }
func (fakeTx) Query(context.Context, string, ...any) (tx.Rows, error) {
	return nil, nil
}

type fakeRetryPreparer struct {
	calls          int
	lastOrderID    string
	lastTaskID     string
	lastKey        string
	err            error
	skipThen       bool
	thenErr        error
}

func (p *fakeRetryPreparer) PrepareRetry(ctx context.Context, orderID, taskID, key string, then func(tx.Tx) error) error {
	p.calls++
	p.lastOrderID = orderID
	p.lastTaskID = taskID
	p.lastKey = key
	if p.err != nil {
		return p.err
	}
	if !p.skipThen {
		if err := then(fakeTx{}); err != nil {
			p.thenErr = err
			return err
		}
	}
	return nil
}

type fakeWake struct {
	calls  int
	lastID string
}

func (w *fakeWake) Wake(_ context.Context, taskID string) error {
	w.calls++
	w.lastID = taskID
	return nil
}

type fakeBilling struct {
	order billingapi.Order
	err   error
	calls int
}

func (b *fakeBilling) Order(context.Context, string) (billingapi.Order, error) {
	b.calls++
	return b.order, b.err
}

type fakeSnapshots struct {
	snapshot      api.TaskSnapshot
	err           error
	calls         int
	lastPrincipal api.Principal
	lastTaskID    string
}

func (s *fakeSnapshots) Snapshot(_ context.Context, principal api.Principal, taskID string) (api.TaskSnapshot, error) {
	s.calls++
	s.lastPrincipal = principal
	s.lastTaskID = taskID
	return s.snapshot, s.err
}

type fakeAuthorizer struct {
	err            error
	calls          int
	lastPrincipal  api.Principal
	lastTarget     api.Target
	lastConsumer   string
	lastCapability string
}

func (a *fakeAuthorizer) AuthorizeCancel(_ context.Context, principal api.Principal, target api.Target, consumerKind, capability string) error {
	a.calls++
	a.lastPrincipal = principal
	a.lastTarget = target
	a.lastConsumer = consumerKind
	a.lastCapability = capability
	return a.err
}

func retryGateSnapshot(status, billingStatus string, unbilled, retryEnabled bool, retryReason string) api.TaskSnapshot {
	snap := api.TaskSnapshot{
		ID: "task-1", UserID: "user-1", Type: "canvas_image", ConsumerKind: "canvas",
		TargetKind: "canvas", TargetID: "canvas-1",
		Execution: api.Execution{Status: status, Stage: status, Unbilled: unbilled},
		Billing:   api.Billing{OrderID: "order-1", Status: billingStatus, Amount: 1000},
		Actions:   []api.Action{{Name: "view", Enabled: true}},
	}
	if unbilled {
		snap.Billing = api.Billing{Status: "none"}
	}
	if status == "failed" || status == "canceled" {
		snap.Actions = append(snap.Actions, api.Action{Name: "retry", Enabled: retryEnabled, Reason: retryReason})
	}
	if status == "succeeded" {
		snap.Actions = append(snap.Actions, api.Action{Name: "download", Enabled: true})
	}
	return snap
}

func retryGateFixture() (*T, *fakeStore, *fakeBilling, *fakeSnapshots, *fakeAuthorizer) {
	store := &fakeStore{max: 1000, set: true, orderID: "order-1", found: true}
	billing := &fakeBilling{order: billingapi.Order{ID: "order-1", UserID: "user-1", Status: "reserved",
		ReservedMicrocredits: 1000, ChargeLimitSet: true, ChargeLimitMicrocredits: 1000}}
	snapshots := &fakeSnapshots{snapshot: retryGateSnapshot("failed", "reserved", false, true, "")}
	authorizer := &fakeAuthorizer{}
	svc, err := New(Deps{Store: store, Billing: billing, Snapshots: snapshots, Authorizer: authorizer})
	if err != nil {
		panic(err)
	}
	return svc, store, billing, snapshots, authorizer
}

func retryFixture() (*T, *fakeStore, *fakeBilling) {
	svc, store, billing, _, _ := retryGateFixture()
	return svc, store, billing
}

func TestApplyRetryCap_MissingRecordFailsClosed(t *testing.T) {
	svc, store, _ := retryFixture()
	store.found = false
	if _, err := svc.ApplyRetryCap(context.Background(), "user-1", "task-1", "order-1", 500); !errors.Is(err, api.ErrRetryCapUnavailable) {
		t.Fatalf("missing record err=%v", err)
	}
}

func TestApplyRetryCap_UnsetMaximumOrMissingOrderFailsClosed(t *testing.T) {
	svc, store, billing := retryFixture()
	store.set = false
	if _, err := svc.ApplyRetryCap(context.Background(), "user-1", "task-1", "order-1", 500); !errors.Is(err, api.ErrRetryCapUnavailable) {
		t.Fatalf("unset maximum err=%v", err)
	}
	store.set = true
	billing.err = errors.New("order store down")
	if _, err := svc.ApplyRetryCap(context.Background(), "user-1", "task-1", "order-1", 500); !errors.Is(err, api.ErrRetryCapUnavailable) {
		t.Fatalf("missing valid bill err=%v", err)
	}
	billing.err = nil
	billing.order.ReservedMicrocredits = 0
	if _, err := svc.ApplyRetryCap(context.Background(), "user-1", "task-1", "order-1", 500); !errors.Is(err, api.ErrRetryCapUnavailable) {
		t.Fatalf("zero reservation err=%v", err)
	}
}

func TestApplyRetryCap_RefundedMediaRecoveryCannotRechargeAutomatically(t *testing.T) {
	svc, store, billing := retryFixture()
	store.media = true
	billing.order.Status = "refunded"
	if _, err := svc.ApplyRetryCap(context.Background(), "user-1", "task-1", "order-1", 100); !errors.Is(err, api.ErrMediaRecoveryRefunded) {
		t.Fatalf("refunded media recovery err=%v", err)
	}
	store.media = false
	if _, err := svc.ApplyRetryCap(context.Background(), "user-1", "task-1", "order-1", 100); !errors.Is(err, api.ErrRetryCapUnavailable) {
		t.Fatalf("refunded non-media err=%v", err)
	}
}

func TestApplyRetryCap_OnlyInFlightOrdersAreValidRetryBases(t *testing.T) {
	for _, status := range []string{"settled", "uncertain", "canceled", ""} {
		svc, _, billing := retryFixture()
		billing.order.Status = status
		if _, err := svc.ApplyRetryCap(context.Background(), "user-1", "task-1", "order-1", 500); !errors.Is(err, api.ErrRetryCapUnavailable) {
			t.Fatalf("order status %q err = %v, want ErrRetryCapUnavailable", status, err)
		}
	}
	for _, status := range []string{"reserved", "running"} {
		svc, _, billing := retryFixture()
		billing.order.Status = status
		max, err := svc.ApplyRetryCap(context.Background(), "user-1", "task-1", "order-1", 500)
		if err != nil || max != 1000 {
			t.Fatalf("order status %q max=%d err=%v", status, max, err)
		}
	}
}

func TestApplyRetryCap_OverCapAndWrongOrderRejected(t *testing.T) {
	svc, _, billing := retryFixture()
	if _, err := svc.ApplyRetryCap(context.Background(), "user-1", "task-1", "order-1", 1001); !errors.Is(err, api.ErrChargeLimitExceeded) {
		t.Fatalf("over cap err=%v", err)
	}
	if _, err := svc.ApplyRetryCap(context.Background(), "user-1", "task-1", "order-other", 100); !errors.Is(err, api.ErrRetryCapUnavailable) {
		t.Fatalf("wrong order err=%v", err)
	}
	billing.order.ChargeLimitMicrocredits = 100
	if _, err := svc.ApplyRetryCap(context.Background(), "user-1", "task-1", "order-1", 500); !errors.Is(err, api.ErrChargeLimitExceeded) {
		t.Fatalf("order charge limit err=%v", err)
	}
	billing.order.ChargeLimitMicrocredits = 1000
	max, err := svc.ApplyRetryCap(context.Background(), "user-1", "task-1", "order-1", 500)
	if err != nil || max != 1000 {
		t.Fatalf("valid cap max=%d err=%v", max, err)
	}
}

func TestRetry_ApprovesAuthorizedFailedTaskWithoutMutation(t *testing.T) {
	svc, store, billing, snapshots, authorizer := retryGateFixture()
	principal := api.Principal{UserID: "user-1", OwnerKind: "user"}
	auth, err := svc.Retry(context.Background(), principal, " task-1 ")
	if err != nil {
		t.Fatal(err)
	}
	if auth.TaskID != "task-1" || auth.OrderID != "order-1" || auth.Status != "failed" || auth.MaxChargeMicrocredits != 1000 {
		t.Fatalf("authorization = %+v", auth)
	}
	if snapshots.calls != 1 || snapshots.lastPrincipal.UserID != "user-1" || snapshots.lastTaskID != "task-1" {
		t.Fatalf("snapshot call = %d principal=%+v task=%q", snapshots.calls, snapshots.lastPrincipal, snapshots.lastTaskID)
	}
	if authorizer.calls != 1 || authorizer.lastTarget != (api.Target{Kind: "canvas", ID: "canvas-1"}) ||
		authorizer.lastConsumer != "canvas" || authorizer.lastCapability != "write" {
		t.Fatalf("authorization call = %d target=%+v consumer=%q capability=%q",
			authorizer.calls, authorizer.lastTarget, authorizer.lastConsumer, authorizer.lastCapability)
	}
	if store.max != 1000 || billing.calls != 1 || billing.order.Status != "reserved" {
		t.Fatalf("gate mutated evidence: max=%d orderCalls=%d order=%+v", store.max, billing.calls, billing.order)
	}

	// Canceled work is also retryable through the same gate.
	snapshots.snapshot = retryGateSnapshot("canceled", "reserved", false, true, "")
	auth, err = svc.Retry(context.Background(), principal, "task-1")
	if err != nil || auth.Status != "canceled" || auth.MaxChargeMicrocredits != 1000 {
		t.Fatalf("canceled authorization = %+v err=%v", auth, err)
	}
}

func TestRetry_RequiresEnabledRetryAction(t *testing.T) {
	principal := api.Principal{UserID: "user-1", OwnerKind: "user"}
	cases := []struct {
		name       string
		snapshot   api.TaskSnapshot
		wantErr    error
		wantOrders int
	}{
		{"queued", retryGateSnapshot("queued", "reserved", false, true, ""), api.ErrConflict, 0},
		{"running", retryGateSnapshot("running", "reserved", false, true, ""), api.ErrConflict, 0},
		{"succeeded", retryGateSnapshot("succeeded", "settled", false, true, ""), api.ErrConflict, 0},
		{"unknown_status", retryGateSnapshot("mystery", "", false, true, ""), api.ErrConflict, 0},
		{"unbilled_control_lease", retryGateSnapshot("failed", "", true, false, "control lease carries no billing order"), api.ErrRetryCapUnavailable, 0},
		{"disabled_for_other_reason_fails_closed", retryGateSnapshot("failed", "reserved", false, false, "blocked"), api.ErrRetryCapUnavailable, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, billing, snapshots, authorizer := retryGateFixture()
			snapshots.snapshot = tc.snapshot
			if _, err := svc.Retry(context.Background(), principal, "task-1"); !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if authorizer.calls != 1 {
				t.Fatalf("authorizer calls = %d, want 1 (target permission precedes state gate)", authorizer.calls)
			}
			if billing.calls != tc.wantOrders {
				t.Fatalf("billing order calls = %d, want %d", billing.calls, tc.wantOrders)
			}
		})
	}
}

func TestRetry_AuthorizationAndValidationFailClosed(t *testing.T) {
	principal := api.Principal{UserID: "user-1", OwnerKind: "user"}
	t.Run("invalid_input_before_snapshot", func(t *testing.T) {
		for name, tc := range map[string]struct {
			principal api.Principal
			taskID    string
		}{
			"blank_principal": {api.Principal{}, "task-1"},
			"blank_user_id":   {api.Principal{OwnerKind: "user"}, "task-1"},
			"non_user_owner":  {api.Principal{UserID: "user-1", OwnerKind: "org"}, "task-1"},
			"blank_task_id":   {principal, "   "},
		} {
			svc, _, _, snapshots, authorizer := retryGateFixture()
			if _, err := svc.Retry(context.Background(), tc.principal, tc.taskID); !errors.Is(err, api.ErrInvalid) {
				t.Fatalf("%s err=%v", name, err)
			}
			if snapshots.calls != 0 || authorizer.calls != 0 {
				t.Fatalf("%s reached ports: snapshot=%d authorize=%d", name, snapshots.calls, authorizer.calls)
			}
		}
	})
	t.Run("snapshot_failure_is_preserved", func(t *testing.T) {
		for _, boom := range []error{api.ErrNotFound, api.ErrBillingUnavailable, errors.New("store down")} {
			svc, _, _, snapshots, authorizer := retryGateFixture()
			snapshots.err = boom
			if _, err := svc.Retry(context.Background(), principal, "task-1"); !errors.Is(err, boom) {
				t.Fatalf("snapshot error %v became %v", boom, err)
			}
			if authorizer.calls != 0 {
				t.Fatal("failed snapshot reached target authorization")
			}
		}
	})
	t.Run("authorization_denial_is_classified_before_cap", func(t *testing.T) {
		svc, _, billing, _, authorizer := retryGateFixture()
		authorizer.err = fmt.Errorf("%w: target owner changed", api.ErrDenied)
		if _, err := svc.Retry(context.Background(), principal, "task-1"); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("denied err=%v", err)
		}
		if billing.calls != 0 {
			t.Fatalf("denied retry reached the retry ceiling (%d order reads)", billing.calls)
		}
		boom := errors.New("identity unavailable")
		authorizer.err = boom
		if _, err := svc.Retry(context.Background(), principal, "task-1"); !errors.Is(err, boom) {
			t.Fatalf("authorization failure swallowed: %v", err)
		}
	})
}

func TestRetry_CeilingClassificationsAreReused(t *testing.T) {
	principal := api.Principal{UserID: "user-1", OwnerKind: "user"}
	t.Run("missing_cap_record", func(t *testing.T) {
		svc, store, _, _, _ := retryGateFixture()
		store.found = false
		if _, err := svc.Retry(context.Background(), principal, "task-1"); !errors.Is(err, api.ErrRetryCapUnavailable) {
			t.Fatalf("missing record err=%v", err)
		}
	})
	t.Run("unset_cap", func(t *testing.T) {
		svc, store, _, _, _ := retryGateFixture()
		store.set = false
		if _, err := svc.Retry(context.Background(), principal, "task-1"); !errors.Is(err, api.ErrRetryCapUnavailable) {
			t.Fatalf("unset cap err=%v", err)
		}
	})
	t.Run("requested_charge_is_the_authorized_snapshot_amount", func(t *testing.T) {
		svc, store, _, _, _ := retryGateFixture()
		store.max = 999
		if _, err := svc.Retry(context.Background(), principal, "task-1"); !errors.Is(err, api.ErrChargeLimitExceeded) {
			t.Fatalf("over recorded cap err=%v", err)
		}
	})
	t.Run("order_charge_limit", func(t *testing.T) {
		svc, _, billing, _, _ := retryGateFixture()
		billing.order.ChargeLimitMicrocredits = 500
		if _, err := svc.Retry(context.Background(), principal, "task-1"); !errors.Is(err, api.ErrChargeLimitExceeded) {
			t.Fatalf("over order limit err=%v", err)
		}
	})
	t.Run("wrong_order", func(t *testing.T) {
		svc, _, billing, snapshots, _ := retryGateFixture()
		snapshots.snapshot = retryGateSnapshot("failed", "reserved", false, true, "")
		snapshots.snapshot.Billing.OrderID = "order-other"
		if _, err := svc.Retry(context.Background(), principal, "task-1"); !errors.Is(err, api.ErrRetryCapUnavailable) {
			t.Fatalf("wrong order err=%v", err)
		}
		if billing.calls != 0 {
			t.Fatal("wrong order reached billing")
		}
	})
	t.Run("missing_or_foreign_order", func(t *testing.T) {
		svc, _, billing, _, _ := retryGateFixture()
		billing.err = errors.New("order missing")
		if _, err := svc.Retry(context.Background(), principal, "task-1"); !errors.Is(err, api.ErrRetryCapUnavailable) {
			t.Fatalf("missing order err=%v", err)
		}
		billing.err = nil
		billing.order.UserID = "user-2"
		if _, err := svc.Retry(context.Background(), principal, "task-1"); !errors.Is(err, api.ErrRetryCapUnavailable) {
			t.Fatalf("foreign order err=%v", err)
		}
	})
	t.Run("refunded_and_media_recovery", func(t *testing.T) {
		svc, store, billing, snapshots, _ := retryGateFixture()
		billing.order.Status = "refunded"
		// The retry action is disabled for refunded work; the ceiling still
		// classifies the refusal instead of approving it.
		snapshots.snapshot = retryGateSnapshot("failed", "refunded", false, false, "refunded work requires a new authorized submission")
		if _, err := svc.Retry(context.Background(), principal, "task-1"); !errors.Is(err, api.ErrRetryCapUnavailable) {
			t.Fatalf("refunded err=%v", err)
		}
		store.media = true
		if _, err := svc.Retry(context.Background(), principal, "task-1"); !errors.Is(err, api.ErrMediaRecoveryRefunded) {
			t.Fatalf("media recovery err=%v", err)
		}
		// Even if a snapshot wrongly advertised retry as enabled, the ceiling
		// must still refuse refunded work.
		snapshots.snapshot = retryGateSnapshot("failed", "refunded", false, true, "")
		if _, err := svc.Retry(context.Background(), principal, "task-1"); !errors.Is(err, api.ErrMediaRecoveryRefunded) {
			t.Fatalf("enabled action over refunded cap err=%v", err)
		}
	})
	t.Run("store_error_propagates", func(t *testing.T) {
		svc, store, _, _, _ := retryGateFixture()
		boom := errors.New("retry store down")
		store.err = boom
		if _, err := svc.Retry(context.Background(), principal, "task-1"); !errors.Is(err, boom) {
			t.Fatalf("store err=%v", err)
		}
	})
}

func TestNew_RequiresEveryRetryDependency(t *testing.T) {
	store := &fakeStore{}
	billing := &fakeBilling{}
	snaps := &fakeSnapshots{}
	auth := &fakeAuthorizer{}
	cases := map[string]Deps{
		"store":      {Billing: billing, Snapshots: snaps, Authorizer: auth},
		"billing":    {Store: store, Snapshots: snaps, Authorizer: auth},
		"snapshots":  {Store: store, Billing: billing, Authorizer: auth},
		"authorizer": {Store: store, Billing: billing, Snapshots: snaps},
	}
	for name, deps := range cases {
		if _, err := New(deps); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("%s missing: err=%v", name, err)
		}
	}
}

func TestRequeue_AuthorizesCapsRequeuesAndWakes(t *testing.T) {
	svc, store, billing, snapshots, authorizer := retryGateFixture()
	store.requeueResult = api.RequeueResult{TaskID: "task-1", Status: "queued", AttemptNo: 2, LeaseEpoch: 3}
	wake := &fakeWake{}
	svc.wake = wake
	principal := api.Principal{UserID: "user-1", OwnerKind: "user"}

	res, err := svc.Requeue(context.Background(), principal, api.RequeueRequest{
		TaskID: " task-1 ", IdempotencyKey: " retry-key-1 ", Reason: " transient failure ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res != (api.RequeueResult{TaskID: "task-1", Status: "queued", AttemptNo: 2, LeaseEpoch: 3}) {
		t.Fatalf("result = %+v", res)
	}
	if store.requeueCalls != 1 || store.requeueTxCall != 0 || wake.calls != 1 || wake.lastID != "task-1" {
		t.Fatalf("calls requeue=%d requeueTx=%d wake=%d(%s)", store.requeueCalls, store.requeueTxCall, wake.calls, wake.lastID)
	}
	if store.lastDraft.TaskID != "task-1" || store.lastDraft.UserID != "user-1" ||
		store.lastDraft.IdempotencyKey != "retry-key-1" || store.lastDraft.ActorUserID != "user-1" ||
		store.lastDraft.Reason != "transient failure" {
		t.Fatalf("draft = %+v", store.lastDraft)
	}
	if authorizer.calls != 1 || billing.calls != 1 || snapshots.calls != 1 {
		t.Fatalf("port calls auth=%d billing=%d snap=%d", authorizer.calls, billing.calls, snapshots.calls)
	}
}

func TestRequeue_ReplayReturnsStoredResultEvenAfterTaskProgressed(t *testing.T) {
	svc, store, billing, snapshots, _ := retryGateFixture()
	snapshots.snapshot = retryGateSnapshot("running", "running", false, false, "")
	store.replays = map[string]api.RequeueResult{
		"task-1\x00retry-key-1": {TaskID: "task-1", Status: "queued", AttemptNo: 2, LeaseEpoch: 3},
	}
	preparer := &fakeRetryPreparer{}
	wake := &fakeWake{}
	svc.retryPreparer = preparer
	svc.wake = wake

	res, err := svc.Requeue(context.Background(), api.Principal{UserID: "user-1", OwnerKind: "user"}, api.RequeueRequest{
		TaskID: "task-1", IdempotencyKey: "retry-key-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Replayed || res.AttemptNo != 2 || res.LeaseEpoch != 3 || res.Status != "queued" {
		t.Fatalf("replay result = %+v", res)
	}
	if billing.calls != 0 || preparer.calls != 0 || store.requeueCalls != 0 || store.requeueTxCall != 0 || wake.calls != 0 {
		t.Fatalf("replay had side effects: billing=%d prep=%d requeue=%d tx=%d wake=%d",
			billing.calls, preparer.calls, store.requeueCalls, store.requeueTxCall, wake.calls)
	}
}

func TestRequeue_UsesRetryPreparerTransactionAndPropagatesFailure(t *testing.T) {
	svc, store, _, _, _ := retryGateFixture()
	store.requeueResult = api.RequeueResult{TaskID: "task-1", Status: "queued", AttemptNo: 2, LeaseEpoch: 3}
	preparer := &fakeRetryPreparer{}
	wake := &fakeWake{}
	svc.retryPreparer = preparer
	svc.wake = wake
	principal := api.Principal{UserID: "user-1", OwnerKind: "user"}

	res, err := svc.Requeue(context.Background(), principal, api.RequeueRequest{
		TaskID: "task-1", IdempotencyKey: "retry-key-tx",
	})
	if err != nil {
		t.Fatal(err)
	}
	if preparer.calls != 1 || preparer.lastOrderID != "order-1" || preparer.lastTaskID != "task-1" || preparer.lastKey != "retry-key-tx" {
		t.Fatalf("preparer = %+v", preparer)
	}
	if store.requeueTxCall != 1 || store.requeueCalls != 0 || wake.calls != 1 || res.LeaseEpoch != 3 {
		t.Fatalf("tx requeue=%d direct=%d wake=%d res=%+v", store.requeueTxCall, store.requeueCalls, wake.calls, res)
	}

	boom := errors.New("billing prepare failed")
	preparer.err = boom
	if _, err := svc.Requeue(context.Background(), principal, api.RequeueRequest{
		TaskID: "task-1", IdempotencyKey: "retry-key-fail",
	}); !errors.Is(err, boom) {
		t.Fatalf("preparer error = %v, want boom", err)
	}
	if wake.calls != 1 {
		t.Fatalf("failed preparer woke worker: %d", wake.calls)
	}
}

func TestRequeue_RefusesInvalidStateDeniedActorAndUnavailableCap(t *testing.T) {
	principal := api.Principal{UserID: "user-1", OwnerKind: "user"}
	svc, store, _, snapshots, _ := retryGateFixture()

	for name, req := range map[string]api.RequeueRequest{
		"blank_task": {IdempotencyKey: "k"},
		"blank_key":  {TaskID: "task-1"},
	} {
		if _, err := svc.Requeue(context.Background(), principal, req); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("%s err = %v, want ErrInvalid", name, err)
		}
	}
	if _, err := svc.Requeue(context.Background(), principal, api.RequeueRequest{
		TaskID: "task-1", IdempotencyKey: "k", ActorUserID: "user-2",
	}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("mismatched actor err = %v, want ErrDenied", err)
	}

	for _, status := range []string{"queued", "running", "succeeded"} {
		snapshots.snapshot = retryGateSnapshot(status, "reserved", false, false, "")
		if _, err := svc.Requeue(context.Background(), principal, api.RequeueRequest{
			TaskID: "task-1", IdempotencyKey: "k-" + status,
		}); !errors.Is(err, api.ErrConflict) {
			t.Fatalf("status %q err = %v, want ErrConflict", status, err)
		}
	}

	svc, store, billing, snapshots, _ := retryGateFixture()
	snapshots.snapshot = retryGateSnapshot("failed", "settled", false, false, "not in-flight")
	billing.order.Status = "settled"
	if _, err := svc.Requeue(context.Background(), principal, api.RequeueRequest{
		TaskID: "task-1", IdempotencyKey: "k-settled",
	}); !errors.Is(err, api.ErrRetryCapUnavailable) {
		t.Fatalf("settled order err = %v, want ErrRetryCapUnavailable", err)
	}
	if store.requeueCalls != 0 {
		t.Fatalf("rejected requeue reached store: %d", store.requeueCalls)
	}
}

func TestListAttempts_OwnerScoped(t *testing.T) {
	svc, store, _, _, _ := retryGateFixture()
	store.taskSnap = api.TaskSnapshot{ID: "task-1", UserID: "user-1"}
	store.attempts = nil
	items, err := svc.ListAttempts(context.Background(), api.Principal{UserID: "user-1", OwnerKind: "user"}, " task-1 ")
	if err != nil || items == nil || len(items) != 0 {
		t.Fatalf("empty attempts = %#v err=%v", items, err)
	}
	if _, err := svc.ListAttempts(context.Background(), api.Principal{UserID: "user-2", OwnerKind: "user"}, "task-1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign attempts err = %v, want ErrNotFound", err)
	}
	if store.attemptsCalls != 1 {
		t.Fatalf("foreign read reached ListAttempts: %d", store.attemptsCalls)
	}
	if _, err := svc.ListAttempts(context.Background(), api.Principal{}, "task-1"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("blank principal err = %v", err)
	}
	if _, err := svc.ListAttempts(context.Background(), api.Principal{UserID: "user-1", OwnerKind: "user"}, "  "); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("blank task err = %v", err)
	}
}
