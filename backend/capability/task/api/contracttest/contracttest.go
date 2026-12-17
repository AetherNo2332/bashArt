// Package contracttest exercises the task control plane through its public api
// with in-memory fakes. It proves the submission ordering, idempotency/race
// resolution, no-write quote and unified snapshot are implementable without IO.
package contracttest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/task/api"
	"bashart/backend/foundation/tx"
)

// controlPlane is the private constraint for Run. api.ControlPlane and
// *task.Module both satisfy it structurally, so callers never spell api.Deps.
type controlPlane interface {
	SubmitForPrincipal(ctx context.Context, principal api.Principal, submission api.Submission) (api.Handle, error)
	SubmitControlLease(ctx context.Context, principal api.Principal, submission api.Submission) (api.Handle, error)
	QuoteTask(ctx context.Context, principal api.Principal, target api.Target, intent api.Intent) (api.Quote, error)
	Snapshot(ctx context.Context, principal api.Principal, taskID string) (api.TaskSnapshot, error)
	CancelTask(ctx context.Context, principal api.Principal, taskID, reason string) (api.Handle, error)
	TypeForCapability(capability string) string
}

type callLog struct{ events []string }

func (c *callLog) add(event string) { c.events = append(c.events, event) }
func (c *callLog) reset()           { c.events = nil }

func wantEvents(t *testing.T, log *callLog, want ...string) {
	t.Helper()
	if strings.Join(log.events, ",") != strings.Join(want, ",") {
		t.Fatalf("decision order = %v, want %v", log.events, want)
	}
}

var errUniqueConflict = errors.New("unique idempotency conflict")

type memoryIdem struct {
	fingerprint string
	taskID      string
	orderID     string
}

type memoryStore struct {
	log         *callLog
	tasks       map[string]api.TaskSnapshot
	idem        map[string]memoryIdem
	checkCalls  int
	inserts     int
	lastDraft   api.Draft
	lastTx      tx.Tx
	lastKeyHash string
	lastFprint  string
	checkErr    error
	insertErr   error
	execution   api.ExecutionTask
	loadErr     error
	releaseCall int
	markCalled  int
	finishCalls int
	claim       api.Claim
	claimOK     bool
	retryFound  bool
}

func newMemoryStore(log *callLog) *memoryStore {
	return &memoryStore{log: log, tasks: map[string]api.TaskSnapshot{}, idem: map[string]memoryIdem{}}
}

func (s *memoryStore) CheckIdempotency(_ context.Context, keyHash, fingerprint string) (api.Handle, bool, error) {
	s.log.add("check_idempotency")
	s.checkCalls++
	s.lastKeyHash = keyHash
	s.lastFprint = fingerprint
	if s.checkErr != nil {
		return api.Handle{}, false, s.checkErr
	}
	rec, ok := s.idem[keyHash]
	if !ok {
		return api.Handle{}, false, nil
	}
	if rec.fingerprint != fingerprint {
		return api.Handle{}, false, api.ErrFingerprintMismatch
	}
	return api.Handle{TaskID: rec.taskID, OrderID: rec.orderID, Status: "queued", Replayed: true}, true, nil
}

func (s *memoryStore) seedWinner(taskID, orderID, status, fingerprint string) {
	keyHash := s.lastKeyHash
	s.idem[keyHash] = memoryIdem{fingerprint: fingerprint, taskID: taskID, orderID: orderID}
	s.tasks[taskID] = api.TaskSnapshot{
		ID: taskID, UserID: "user-1", Type: "canvas_image", ConsumerKind: "workbench",
		TargetKind: "workbench", TargetID: "user-1", Execution: api.Execution{Status: status, Stage: status},
		Billing: api.Billing{OrderID: orderID}, Resources: []api.Resource{},
	}
}

func (s *memoryStore) InsertSubmitted(_ context.Context, txn tx.Tx, draft api.Draft) error {
	s.log.add("insert_submitted")
	s.inserts++
	s.lastDraft = draft
	s.lastTx = txn
	if txn == nil {
		return errors.New("insert submitted without a transaction")
	}
	if draft.Grant.ID == "" || draft.Grant.Subject == "" || len(draft.Grant.Capabilities) == 0 || draft.Grant.ExpiresAt.IsZero() {
		return api.ErrInvalid
	}
	if s.insertErr != nil {
		return s.insertErr
	}
	if _, ok := s.idem[draft.KeyHash]; ok {
		return errUniqueConflict
	}
	s.idem[draft.KeyHash] = memoryIdem{fingerprint: draft.Fingerprint, taskID: draft.TaskID, orderID: draft.OrderID}
	s.tasks[draft.TaskID] = api.TaskSnapshot{
		ID: draft.TaskID, UserID: draft.Principal.UserID, Type: draft.Prepared.TaskType,
		ConsumerKind: draft.Submission.ConsumerKind, TargetKind: draft.Submission.Target.Kind,
		TargetID: draft.Submission.Target.ID, Execution: api.Execution{Status: "queued", Stage: "queued"},
		Billing: api.Billing{OrderID: draft.OrderID}, Resources: []api.Resource{},
		CreatedAt: draft.Now, UpdatedAt: draft.Now,
	}
	return nil
}

func (s *memoryStore) InsertControlTask(_ context.Context, draft api.Draft) error {
	s.log.add("insert_control_task")
	if draft.Prepared.Unbilled != true || draft.Prepared.Reserve.Microcredits != 0 {
		return api.ErrInvalid
	}
	s.inserts++
	s.tasks[draft.TaskID] = api.TaskSnapshot{
		ID: draft.TaskID, UserID: draft.Principal.UserID, Type: draft.Prepared.TaskType,
		ConsumerKind: draft.Submission.ConsumerKind, TargetKind: draft.Submission.Target.Kind,
		TargetID: draft.Submission.Target.ID, Execution: api.Execution{Status: "queued", Stage: "queued", Unbilled: true},
		Resources: []api.Resource{}, CreatedAt: draft.Now, UpdatedAt: draft.Now,
	}
	return nil
}

func (s *memoryStore) ReadTask(_ context.Context, taskID string) (api.TaskSnapshot, error) {
	snap, ok := s.tasks[taskID]
	if !ok {
		return api.TaskSnapshot{}, api.ErrNotFound
	}
	return snap, nil
}

func (s *memoryStore) ClaimNext(_ context.Context, consumerKind, capability, taskType, workerID string, now time.Time, lease time.Duration) (api.Claim, bool, error) {
	if strings.TrimSpace(consumerKind) == "" {
		return api.Claim{}, false, api.ErrInvalid
	}
	if !s.claimOK {
		return api.Claim{}, false, nil
	}
	task := api.ExecutionTask{TaskID: "task-1", UserID: "user-1", OwnerKind: "user",
		ConsumerKind: "workbench", TargetKind: "workbench", TargetID: "user-1", BillingOrderID: "order-1",
		GrantID: "grant-1", GrantSubject: "user-1", CapabilitiesJSON: `["write"]`,
		GrantExpiresAt: now.Add(time.Hour), BindingEpoch: 2, TaskEpoch: 2, LeaseOwner: workerID,
		LeaseExpiresAt: now.Add(lease), Status: "running", Stage: "claimed", AuthorizedMicrocredits: 1000}
	leaseValue := api.Lease{TaskID: task.TaskID, WorkerID: workerID, Epoch: 2, ExpiresAt: task.LeaseExpiresAt,
		GrantExpiresAt: task.GrantExpiresAt, AuthorizedMicrocredits: 1000}
	return api.Claim{Lease: leaseValue, Task: task}, true, nil
}

func (s *memoryStore) LoadExecution(context.Context, string) (api.ExecutionTask, error) {
	if s.loadErr != nil {
		return api.ExecutionTask{}, s.loadErr
	}
	if s.execution.TaskID == "" {
		return api.ExecutionTask{}, api.ErrNotFound
	}
	return s.execution, nil
}

func (s *memoryStore) MarkAccepted(context.Context, string, string, string, int64, time.Time) error {
	s.markCalled++
	return nil
}

func (s *memoryStore) FinishTask(context.Context, string, string, int64, api.Completion, time.Time) error {
	s.finishCalls++
	return nil
}

func (s *memoryStore) ReleaseLease(context.Context, string, string, time.Time) error {
	s.releaseCall++
	return nil
}

func (s *memoryStore) RenewLease(context.Context, string, string, int64, time.Time, time.Duration) (api.Lease, error) {
	return api.Lease{}, api.ErrLeaseLost
}

func (s *memoryStore) FinishCanceled(context.Context, string, int64, string, string, string, time.Time) (bool, error) {
	return false, nil
}

func (s *memoryStore) RequestCancel(context.Context, string, int64, string, string, bool, time.Time) (bool, error) {
	return false, nil
}

func (s *memoryStore) ListInFlightByTarget(context.Context, string, string, string) ([]api.TaskSnapshot, error) {
	return []api.TaskSnapshot{}, nil
}

func (s *memoryStore) ListDueDeliveries(context.Context, time.Time, int) ([]api.TaskSnapshot, error) {
	return nil, nil
}

func (s *memoryStore) ClaimDelivery(context.Context, string, string, time.Time, time.Duration) (bool, error) {
	return false, nil
}

func (s *memoryStore) MarkDelivered(context.Context, string, string, time.Time) (bool, error) {
	return false, nil
}

func (s *memoryStore) RecordDeliveryFailure(context.Context, string, string, string, string, time.Time, time.Time) (bool, error) {
	return false, nil
}

type memorySink struct{ calls int }

func (s *memorySink) Deliver(context.Context, string, string, api.Completion) error {
	s.calls++
	return nil
}

func (s *memoryStore) LoadRetry(context.Context, string, string) (int64, bool, bool, string, bool, error) {
	if !s.retryFound {
		return 0, false, false, "", false, nil
	}
	return 1000, true, false, "order-1", true, nil
}

func (s *memoryStore) TaskFactForOrder(context.Context, string) (string, bool, bool, bool, bool, error) {
	return "", false, false, false, false, nil
}

type memoryAuthorizer struct {
	log   *callLog
	calls int
	now   time.Time
	deny  bool
	err   error
	grant *api.Grant
}

func (a *memoryAuthorizer) Authorize(_ context.Context, principal api.Principal, _ string, _ api.Target, _, _, _ string) (api.Grant, error) {
	a.log.add("authorize")
	a.calls++
	if a.err != nil {
		return api.Grant{}, a.err
	}
	if a.deny {
		return api.Grant{}, fmt.Errorf("%w: target is not owned by principal", api.ErrDenied)
	}
	if a.grant != nil {
		return *a.grant, nil
	}
	return api.Grant{
		ID: "grant-1", ExpiresAt: a.now.Add(time.Hour), Subject: principal.UserID,
		OwnerUserID: principal.UserID, Capabilities: []string{"write"},
	}, nil
}

func (a *memoryAuthorizer) AuthorizeCancel(_ context.Context, principal api.Principal, _ api.Target, consumerKind, capability string) error {
	a.log.add("authorize_cancel")
	if a.err != nil {
		return a.err
	}
	if a.deny {
		return fmt.Errorf("%w: target is not owned by principal", api.ErrDenied)
	}
	if principal.UserID == "" || principal.OwnerKind != "user" || consumerKind == "" || capability == "" {
		return fmt.Errorf("%w: cancel authorization is incomplete", api.ErrDenied)
	}
	return nil
}

type memoryPreparer struct {
	log          *callLog
	calls        int
	afterPrepare func()
	prepared     api.Prepared
	hasPrepared  bool
	err          error
}

func defaultPrepared() api.Prepared {
	return api.Prepared{
		TaskType: "canvas_image", Capability: "image", Operation: "text_to_image",
		LogicalModelID: "model-1", LogicalModelRevisionID: "rev-1", RouteID: "route-1",
		ChannelModelID: "cm-1", ChannelID: "channel-1", Model: "mock-image", Protocol: "image.openai",
		InputJSON:          `{"prompt":"safe token=sk-secret-token-123","api_key":"hidden"}`,
		PlanJSON:           `{"authorization":"Bearer supersecret"}`,
		ChargeMicrocredits: 1000, MultiplierBPS: 10000,
		Reserve: api.ReserveSnapshot{
			Capability: "image", BillingMode: "fixed", Microcredits: 1000,
			ChargeLimitSet: true, ChargeLimitMicrocredits: 1000, MultiplierBPS: 10000,
			PriceTierID: "tier-1", PriceTierVersion: 3, UserGroup: "default", PriceCurrency: "CNY",
			CurrencyRateMicrocredits: 10000, VideoFormulaTokens: 7, ReferenceVideoDurationMillis: 5000,
			ReferenceVideoPixels: 1280, InputTokenPriceMicrocredits: 11, OutputTokenPriceMicrocredits: 22,
			CachedTokenPriceMicrocredits: 3, CacheWriteTokenPriceMicrocredits: 4, UnitPriceMicrocredits: 5,
		},
	}
}

func (p *memoryPreparer) Prepare(context.Context, api.PrepareRequest) (api.Prepared, error) {
	p.log.add("prepare")
	p.calls++
	if p.afterPrepare != nil {
		p.afterPrepare()
	}
	if p.err != nil {
		return api.Prepared{}, p.err
	}
	if p.hasPrepared {
		return p.prepared, nil
	}
	return defaultPrepared(), nil
}

// memoryTx is a non-nil transaction marker. The fake store only checks that
// the callback received a tx.Tx; it performs no SQL.
type memoryTx struct{}

func (memoryTx) Exec(context.Context, string, ...any) (int64, error) {
	return 0, errors.New("memory tx does not execute SQL")
}

func (memoryTx) Query(context.Context, string, ...any) (tx.Rows, error) {
	return nil, errors.New("memory tx does not query SQL")
}

type memoryBilling struct {
	log               *callLog
	orders            map[string]api.Order
	reserveCalls      int
	thenCalls         int
	orderCalls        int
	runningCalls      int
	settleCalls       int
	lastRequest       api.ReserveRequest
	lastUsage         api.Usage
	lastSettleOrderID string
	reserveErr        error
	settleErr         error
	reserveOverride   func(ctx context.Context, request api.ReserveRequest, then func(tx.Tx) error) (string, bool, error)
}

func (b *memoryBilling) Reserve(ctx context.Context, request api.ReserveRequest, then func(tx.Tx) error) (string, bool, error) {
	b.log.add("reserve")
	b.reserveCalls++
	b.lastRequest = request
	if b.reserveOverride != nil {
		return b.reserveOverride(ctx, request, then)
	}
	if b.reserveErr != nil {
		return "", false, b.reserveErr
	}
	b.thenCalls++
	if err := then(memoryTx{}); err != nil {
		// Mirrors the real adapter: Then ran, so wrote is true, but the billing
		// order/hold and the callback rows roll back together.
		return "", true, err
	}
	b.orders[request.OrderID] = api.Order{
		ID: request.OrderID, UserID: request.UserID, Capability: request.Capability, Status: "reserved",
		ReservedMicrocredits: request.Microcredits, ChargeLimitSet: request.ChargeLimitSet,
		ChargeLimitMicrocredits: request.ChargeLimitMicrocredits,
	}
	return request.OrderID, true, nil
}

func (b *memoryBilling) Order(_ context.Context, orderID string) (api.Order, error) {
	b.log.add("order")
	b.orderCalls++
	order, ok := b.orders[orderID]
	if !ok {
		return api.Order{}, errors.New("missing order")
	}
	return order, nil
}

func (b *memoryBilling) MarkRunning(context.Context, string, string) error {
	b.log.add("mark_running")
	b.runningCalls++
	return nil
}

func (b *memoryBilling) Settle(_ context.Context, orderID string, usage api.Usage) error {
	b.log.add("settle")
	b.settleCalls++
	b.lastSettleOrderID = orderID
	b.lastUsage = usage
	return b.settleErr
}

type memoryWake struct {
	log   *callLog
	calls int
	err   error
}

func (w *memoryWake) Wake(context.Context, string) error {
	w.log.add("wake")
	w.calls++
	return w.err
}

type fixture struct {
	deps     api.Deps
	now      time.Time
	log      *callLog
	store    *memoryStore
	auth     *memoryAuthorizer
	preparer *memoryPreparer
	billing  *memoryBilling
	wake     *memoryWake
}

func newFixture() *fixture {
	log := &callLog{}
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	store := newMemoryStore(log)
	auth := &memoryAuthorizer{log: log, now: now}
	prep := &memoryPreparer{log: log}
	billing := &memoryBilling{log: log, orders: map[string]api.Order{}}
	wake := &memoryWake{log: log}
	seq := 0
	deps := api.Deps{
		Store: store, Authorizer: auth, CancelAuthorizer: auth, Preparer: prep, Billing: billing, Wake: wake,
		Sinks: &memorySink{},
		Now:   func() time.Time { return now },
		NewID: func() (string, error) {
			seq++
			switch seq {
			case 1:
				return "task-1", nil
			case 2:
				return "order-1", nil
			default:
				return fmt.Sprintf("id-%d", seq), nil
			}
		},
	}
	return &fixture{deps: deps, now: now, log: log, store: store, auth: auth, preparer: prep, billing: billing, wake: wake}
}

func principal() api.Principal {
	return api.Principal{UserID: "user-1", OwnerKind: "user", Actor: "user", Capabilities: []string{"write"}}
}

func submission() api.Submission {
	return api.Submission{Target: api.Target{Kind: "workbench", ID: "user-1"}, ConsumerKind: "workbench",
		IdempotencyKey: "key-1", Intent: api.Intent{Capability: "image", Model: "image-logical", Prompt: "a cat"}}
}

func mustModule[T controlPlane](t *testing.T, f *fixture, newModule func(api.Deps) (T, error)) T {
	t.Helper()
	svc, err := newModule(f.deps)
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

// Run executes the task contract suite.
func Run[T controlPlane](t *testing.T, newModule func(api.Deps) (T, error)) {
	t.Helper()
	ctx := context.Background()

	t.Run("submit_authorizes_before_preflight", func(t *testing.T) {
		f := newFixture()
		f.auth.deny = true
		svc := mustModule(t, f, newModule)
		if _, err := svc.SubmitForPrincipal(ctx, principal(), submission()); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("want ErrDenied, got %v", err)
		}
		if f.auth.calls != 1 || f.preparer.calls != 0 || f.store.inserts != 0 ||
			f.billing.reserveCalls != 0 || f.wake.calls != 0 {
			t.Fatalf("authorization order violated: auth=%d prep=%d inserts=%d reserve=%d wake=%d",
				f.auth.calls, f.preparer.calls, f.store.inserts, f.billing.reserveCalls, f.wake.calls)
		}
		wantEvents(t, f.log, "authorize")
	})

	t.Run("submit_commits_inside_reserve_callback_and_wakes_once", func(t *testing.T) {
		f := newFixture()
		svc := mustModule(t, f, newModule)
		handle, err := svc.SubmitForPrincipal(ctx, principal(), submission())
		if err != nil {
			t.Fatal(err)
		}
		if handle.TaskID != "task-1" || handle.OrderID != "order-1" || handle.Status != "queued" || handle.Replayed {
			t.Fatalf("handle = %+v", handle)
		}
		wantEvents(t, f.log, "authorize", "check_idempotency", "prepare", "reserve", "insert_submitted", "wake")
		if f.billing.reserveCalls != 1 || f.billing.thenCalls != 1 || f.store.inserts != 1 || f.wake.calls != 1 {
			t.Fatalf("calls reserve=%d then=%d inserts=%d wake=%d",
				f.billing.reserveCalls, f.billing.thenCalls, f.store.inserts, f.wake.calls)
		}
		if f.store.lastTx == nil {
			t.Fatal("InsertSubmitted did not receive the reserve callback transaction")
		}
		draft := f.store.lastDraft
		if draft.TaskID != handle.TaskID || draft.OrderID != handle.OrderID || draft.Grant.ID != "grant-1" ||
			draft.Grant.Subject != "user-1" || draft.Grant.OwnerUserID != "user-1" ||
			len(draft.Grant.Capabilities) != 1 || draft.Grant.Capabilities[0] != "write" {
			t.Fatalf("draft = %+v", draft)
		}
		if strings.Contains(draft.Prepared.InputJSON, "sk-secret") ||
			strings.Contains(draft.Prepared.InputJSON, "hidden") ||
			strings.Contains(draft.Prepared.PlanJSON, "supersecret") {
			t.Fatalf("secret survived redaction: input=%s plan=%s", draft.Prepared.InputJSON, draft.Prepared.PlanJSON)
		}
		request := f.billing.lastRequest
		if request.UserID != "user-1" || request.OrderID != handle.OrderID ||
			request.IdempotencyKey != "task:"+handle.TaskID {
			t.Fatalf("reserve request identity = %+v", request)
		}
		snapshot := api.ReserveSnapshot{
			Capability: request.Capability, BillingMode: request.BillingMode, Microcredits: request.Microcredits,
			ChargeLimitSet: request.ChargeLimitSet, ChargeLimitMicrocredits: request.ChargeLimitMicrocredits,
			MultiplierBPS: request.MultiplierBPS, PriceTierID: request.PriceTierID, PriceTierVersion: request.PriceTierVersion,
			UserGroup: request.UserGroup, PriceCurrency: request.PriceCurrency,
			CurrencyRateMicrocredits: request.CurrencyRateMicrocredits, VideoFormulaTokens: request.VideoFormulaTokens,
			ReferenceVideoDurationMillis:     request.ReferenceVideoDurationMillis,
			ReferenceVideoPixels:             request.ReferenceVideoPixels,
			InputTokenPriceMicrocredits:      request.InputTokenPriceMicrocredits,
			OutputTokenPriceMicrocredits:     request.OutputTokenPriceMicrocredits,
			CachedTokenPriceMicrocredits:     request.CachedTokenPriceMicrocredits,
			CacheWriteTokenPriceMicrocredits: request.CacheWriteTokenPriceMicrocredits,
			UnitPriceMicrocredits:            request.UnitPriceMicrocredits,
		}
		if snapshot != defaultPrepared().Reserve || snapshot != draft.Prepared.Reserve {
			t.Fatalf("reserve snapshot drifted: request=%+v draft=%+v", snapshot, draft.Prepared.Reserve)
		}
		if f.billing.orders[handle.OrderID].Status != "reserved" {
			t.Fatal("reserve did not commit the order")
		}
	})

	t.Run("submit_replay_is_early_and_different_fingerprint_conflicts", func(t *testing.T) {
		f := newFixture()
		svc := mustModule(t, f, newModule)
		first, err := svc.SubmitForPrincipal(ctx, principal(), submission())
		if err != nil {
			t.Fatal(err)
		}
		f.log.reset()
		prepares, inserts, reserves := f.preparer.calls, f.store.inserts, f.billing.reserveCalls
		second, err := svc.SubmitForPrincipal(ctx, principal(), submission())
		if err != nil || !second.Replayed || second.TaskID != first.TaskID || second.OrderID != first.OrderID ||
			second.Status != first.Status {
			t.Fatalf("second=%+v want=%+v err=%v", second, first, err)
		}
		wantEvents(t, f.log, "authorize", "check_idempotency")
		if f.preparer.calls != prepares || f.store.inserts != inserts || f.billing.reserveCalls != reserves || f.wake.calls != 1 {
			t.Fatalf("replay had side effects: prep=%d inserts=%d reserve=%d wake=%d",
				f.preparer.calls, f.store.inserts, f.billing.reserveCalls, f.wake.calls)
		}
		f.log.reset()
		changed := submission()
		changed.Intent.Prompt = "a different cat"
		if _, err := svc.SubmitForPrincipal(ctx, principal(), changed); !errors.Is(err, api.ErrFingerprintMismatch) {
			t.Fatalf("want ErrFingerprintMismatch, got %v", err)
		}
		wantEvents(t, f.log, "authorize", "check_idempotency")
		if f.preparer.calls != prepares {
			t.Fatal("fingerprint conflict reached preflight")
		}
	})

	t.Run("reserve_replay_before_commit_returns_original_handle", func(t *testing.T) {
		f := newFixture()
		f.preparer.afterPrepare = func() { f.store.seedWinner("winner-task", "winner-order", "queued", f.store.lastFprint) }
		f.billing.reserveOverride = func(context.Context, api.ReserveRequest, func(tx.Tx) error) (string, bool, error) {
			return "winner-order", false, nil
		}
		svc := mustModule(t, f, newModule)
		handle, err := svc.SubmitForPrincipal(ctx, principal(), submission())
		if err != nil || !handle.Replayed || handle.TaskID != "winner-task" || handle.OrderID != "winner-order" ||
			handle.Status != "queued" {
			t.Fatalf("handle=%+v err=%v", handle, err)
		}
		wantEvents(t, f.log, "authorize", "check_idempotency", "prepare", "reserve", "check_idempotency")
		if f.store.checkCalls != 2 || f.store.inserts != 0 || f.billing.thenCalls != 0 ||
			f.billing.reserveCalls != 1 || f.wake.calls != 0 {
			t.Fatalf("replay path calls check=%d inserts=%d then=%d reserve=%d wake=%d",
				f.store.checkCalls, f.store.inserts, f.billing.thenCalls, f.billing.reserveCalls, f.wake.calls)
		}
	})

	t.Run("unique_conflict_race_resolves_to_concurrent_winner", func(t *testing.T) {
		f := newFixture()
		f.preparer.afterPrepare = func() { f.store.seedWinner("winner-task", "winner-order", "queued", f.store.lastFprint) }
		svc := mustModule(t, f, newModule)
		handle, err := svc.SubmitForPrincipal(ctx, principal(), submission())
		if err != nil || !handle.Replayed || handle.TaskID != "winner-task" || handle.OrderID != "winner-order" {
			t.Fatalf("handle=%+v err=%v", handle, err)
		}
		wantEvents(t, f.log, "authorize", "check_idempotency", "prepare", "reserve", "insert_submitted", "check_idempotency")
		if f.store.checkCalls != 2 || f.store.inserts != 1 || f.billing.thenCalls != 1 || f.wake.calls != 0 {
			t.Fatalf("race calls check=%d inserts=%d then=%d wake=%d",
				f.store.checkCalls, f.store.inserts, f.billing.thenCalls, f.wake.calls)
		}
		if _, ok := f.billing.orders["order-1"]; ok {
			t.Fatal("losing reserve order survived the rolled-back callback")
		}
	})

	t.Run("unique_conflict_race_with_other_fingerprint_is_rejected", func(t *testing.T) {
		f := newFixture()
		f.preparer.afterPrepare = func() {
			f.store.seedWinner("winner-task", "winner-order", "queued", "different-fingerprint")
		}
		svc := mustModule(t, f, newModule)
		handle, err := svc.SubmitForPrincipal(ctx, principal(), submission())
		if !errors.Is(err, api.ErrFingerprintMismatch) {
			t.Fatalf("want ErrFingerprintMismatch, got %v", err)
		}
		if handle.TaskID != "" || f.wake.calls != 0 {
			t.Fatalf("mismatched race leaked a handle=%+v or woke (%d)", handle, f.wake.calls)
		}
		wantEvents(t, f.log, "authorize", "check_idempotency", "prepare", "reserve", "insert_submitted", "check_idempotency")
	})

	t.Run("reserve_failures_are_not_swallowed", func(t *testing.T) {
		reserveBoom := errors.New("billing unavailable")
		f := newFixture()
		f.billing.reserveErr = reserveBoom
		svc := mustModule(t, f, newModule)
		if _, err := svc.SubmitForPrincipal(ctx, principal(), submission()); !errors.Is(err, reserveBoom) {
			t.Fatalf("reserve error swallowed: %v", err)
		}
		wantEvents(t, f.log, "authorize", "check_idempotency", "prepare", "reserve", "check_idempotency")
		if f.billing.thenCalls != 0 || f.store.inserts != 0 || f.wake.calls != 0 {
			t.Fatalf("failed reserve ran Then or woke: then=%d inserts=%d wake=%d",
				f.billing.thenCalls, f.store.inserts, f.wake.calls)
		}

		insertBoom := errors.New("task insert failed")
		f2 := newFixture()
		f2.store.insertErr = insertBoom
		svc2 := mustModule(t, f2, newModule)
		if _, err := svc2.SubmitForPrincipal(ctx, principal(), submission()); !errors.Is(err, insertBoom) {
			t.Fatalf("Then error swallowed: %v", err)
		}
		if f2.billing.thenCalls != 1 || f2.store.inserts != 1 || f2.wake.calls != 0 || len(f2.billing.orders) != 0 {
			t.Fatalf("Then failure not reported cleanly: then=%d inserts=%d wake=%d orders=%d",
				f2.billing.thenCalls, f2.store.inserts, f2.wake.calls, len(f2.billing.orders))
		}
		wantEvents(t, f2.log, "authorize", "check_idempotency", "prepare", "reserve", "insert_submitted", "check_idempotency")

		f3 := newFixture()
		f3.billing.reserveOverride = func(context.Context, api.ReserveRequest, func(tx.Tx) error) (string, bool, error) {
			return "", false, nil
		}
		svc3 := mustModule(t, f3, newModule)
		if _, err := svc3.SubmitForPrincipal(ctx, principal(), submission()); err == nil {
			t.Fatal("reserve replay without a task record was accepted")
		}
		if f3.wake.calls != 0 {
			t.Fatal("replayed reserve without a task woke the worker")
		}

		f4 := newFixture()
		f4.billing.reserveOverride = func(_ context.Context, request api.ReserveRequest, then func(tx.Tx) error) (string, bool, error) {
			f4.billing.thenCalls++
			if err := then(memoryTx{}); err != nil {
				return "", true, err
			}
			return "unexpected-order", true, nil
		}
		svc4 := mustModule(t, f4, newModule)
		if _, err := svc4.SubmitForPrincipal(ctx, principal(), submission()); !errors.Is(err, api.ErrBillingUnavailable) {
			t.Fatalf("mismatched reserve order id err = %v", err)
		}
		if f4.wake.calls != 0 {
			t.Fatal("mismatched reserve order id woke the worker")
		}
	})

	t.Run("grant_must_be_complete_and_live", func(t *testing.T) {
		cases := []struct {
			name  string
			grant api.Grant
		}{
			{"missing_id", api.Grant{ExpiresAt: time.Date(2026, 12, 14, 13, 0, 0, 0, time.UTC), Subject: "user-1", Capabilities: []string{"write"}}},
			{"missing_subject", api.Grant{ID: "grant-1", ExpiresAt: time.Date(2026, 12, 14, 13, 0, 0, 0, time.UTC), Capabilities: []string{"write"}}},
			{"missing_capabilities", api.Grant{ID: "grant-1", ExpiresAt: time.Date(2026, 12, 14, 13, 0, 0, 0, time.UTC), Subject: "user-1"}},
			{"expired", api.Grant{ID: "grant-1", ExpiresAt: time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC), Subject: "user-1", Capabilities: []string{"write"}}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				f := newFixture()
				grant := tc.grant
				f.auth.grant = &grant
				svc := mustModule(t, f, newModule)
				if _, err := svc.SubmitForPrincipal(ctx, principal(), submission()); !errors.Is(err, api.ErrDenied) {
					t.Fatalf("want ErrDenied, got %v", err)
				}
				wantEvents(t, f.log, "authorize")
				if f.store.checkCalls != 0 || f.preparer.calls != 0 || f.billing.reserveCalls != 0 {
					t.Fatal("invalid grant reached replay check, preflight or billing")
				}
			})
		}
	})

	t.Run("quote_is_no_write_and_authorized", func(t *testing.T) {
		f := newFixture()
		svc := mustModule(t, f, newModule)
		quote, err := svc.QuoteTask(ctx, principal(), api.Target{Kind: "workbench", ID: "user-1"},
			api.Intent{Capability: "image", Model: "image-logical", Prompt: "a cat"})
		if err != nil || quote.AmountMicrocredits != 1000 || quote.MultiplierBPS != 10000 {
			t.Fatalf("quote=%+v err=%v", quote, err)
		}
		wantEvents(t, f.log, "authorize", "prepare")
		if f.store.checkCalls != 0 || f.store.inserts != 0 || f.billing.reserveCalls != 0 ||
			f.wake.calls != 0 || f.auth.calls != 1 || f.preparer.calls != 1 {
			t.Fatalf("quote had side effects: check=%d inserts=%d reserve=%d wake=%d auth=%d prep=%d",
				f.store.checkCalls, f.store.inserts, f.billing.reserveCalls, f.wake.calls, f.auth.calls, f.preparer.calls)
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
		svc := mustModule(t, f, newModule)
		handle, err := svc.SubmitForPrincipal(ctx, principal(), submission())
		if err != nil {
			t.Fatal(err)
		}
		f.billing.orders[handle.OrderID] = api.Order{ID: handle.OrderID, UserID: "user-1", Status: "settled",
			ReservedMicrocredits: 1000, ActualMicrocredits: 900, RefundedMicrocredits: 50}
		snap, err := svc.Snapshot(ctx, principal(), handle.TaskID)
		if err != nil {
			t.Fatal(err)
		}
		if snap.Billing.Status != "settled" || snap.Billing.Amount != 1000 || snap.Billing.Charged != 900 ||
			snap.Billing.Refunded != 50 || snap.Resources == nil || snap.Actions == nil ||
			snap.Execution.Status != "queued" {
			t.Fatalf("snapshot incomplete: %+v", snap)
		}
		other := principal()
		other.UserID = "user-2"
		if _, err := svc.Snapshot(ctx, other, handle.TaskID); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("cross-owner snapshot err=%v", err)
		}
		delete(f.billing.orders, handle.OrderID)
		if _, err := svc.Snapshot(ctx, principal(), handle.TaskID); !errors.Is(err, api.ErrBillingUnavailable) {
			t.Fatalf("missing billing evidence err=%v", err)
		}
	})

	t.Run("type_for_capability_is_the_only_naming_rule", func(t *testing.T) {
		f := newFixture()
		svc := mustModule(t, f, newModule)
		if svc.TypeForCapability("image") != "canvas_image" || svc.TypeForCapability(" VIDEO ") != "canvas_video" {
			t.Fatal("task type naming drifted")
		}
		if svc.TypeForCapability("custom") != "" {
			t.Fatal("unknown capability received a fabricated task type")
		}
	})
}
