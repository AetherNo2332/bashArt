// Package contracttest holds api-only fake consumers for the Slice 2 intake
// contracts. Nothing here imports a capability implementation: the fakes and
// the consumer code only use the exported api types, so a passing file proves
// that an S2-style consumer can express the behaviour through the contract.
//
// These tests are not persistence evidence. Real transaction, audit, quota and
// HTTP behaviour is proven by the capability tests and the assembly graph tests;
// this package only pins "the api is sufficient to write the consumer".
package contracttest

import (
	"context"
	"errors"
	"math/big"
	"strings"
	"testing"

	auditapi "bashart/backend/capability/audit/api"
	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/foundation/tx"
)

// errRetryDenied is a consumer-side classification: ApplyRetryCap must fail
// closed (deny the retry) when the order snapshot is missing or has no cap.
var errRetryDenied = errors.New("consumer: retry cap cannot be established")

type taskBillingSnapshot struct {
	Status   string
	Amount   int64
	Charged  int64
	Refunded int64
}

type taskUsage struct {
	InputTokens          int64
	OutputTokens         int64
	CachedTokens         int64
	CacheWriteTokens     int64
	ActualDurationMillis int64
}

// orderManagerFake implements only the methods a consumer needs; the embedded
// interface keeps it compiling when unrelated methods are added to the port.
type orderManagerFake struct {
	billingapi.OrderManager

	order   billingapi.Order
	readErr error

	reserveResult billingapi.Order
	reserveReq    *billingapi.ReserveRequest
	settleReq     *billingapi.SettleRequest
	restoreActor  string
	restoreReq    *billingapi.SettleRequest
	refundCalls   int
}

func (f *orderManagerFake) Order(_ context.Context, orderID string) (billingapi.Order, error) {
	if f.readErr != nil {
		return billingapi.Order{}, f.readErr
	}
	if f.order.ID == "" || f.order.ID != orderID {
		return billingapi.Order{}, billingapi.ErrNotFound
	}
	return f.order, nil
}

func (f *orderManagerFake) Reserve(_ context.Context, req billingapi.ReserveRequest) (billingapi.Order, error) {
	f.reserveReq = &req
	if f.reserveResult.ID != "" {
		return f.reserveResult, nil
	}
	return billingapi.Order{
		ID:                   "ord-1",
		UserID:               req.UserID,
		Capability:           req.Capability,
		Status:               "reserved",
		BillingMode:          req.BillingMode,
		ReservedMicrocredits: req.Microcredits,
		IdempotencyKey:       req.IdempotencyKey,
	}, nil
}

func (f *orderManagerFake) Settle(_ context.Context, req billingapi.SettleRequest) (billingapi.Order, error) {
	f.settleReq = &req
	return f.order, nil
}

func (f *orderManagerFake) Restore(_ context.Context, actorUserID string, req billingapi.SettleRequest) (billingapi.Order, error) {
	f.restoreActor = actorUserID
	f.restoreReq = &req
	return f.order, nil
}

func (f *orderManagerFake) Refund(context.Context, string, big.Int, string, string, string) (billingapi.Order, error) {
	f.refundCalls++
	return billingapi.Order{}, errors.New("consumer must not call Refund for a settled order")
}

func credits(n int64) big.Int {
	var v big.Int
	v.SetInt64(n)
	return v
}

// snapshotBilling maps the billing read model to the task snapshot shape
// (TSK-04: Billing{Status, Amount, Charged, Refunded}). Amount is the hold,
// Charged is the settled actual, Refunded carries both difference refunds and
// whole-order refunds.
func snapshotBilling(ctx context.Context, orders billingapi.OrderManager, orderID string) (taskBillingSnapshot, error) {
	order, err := orders.Order(ctx, orderID)
	if err != nil {
		return taskBillingSnapshot{}, err
	}
	return taskBillingSnapshot{
		Status:   order.Status,
		Amount:   order.ReservedMicrocredits.Int64(),
		Charged:  order.ActualMicrocredits.Int64(),
		Refunded: order.RefundedMicrocredits.Int64(),
	}, nil
}

func TestFakeConsumer_TaskSnapshotBilling(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name  string
		order billingapi.Order
		want  taskBillingSnapshot
	}{
		{
			name: "reserved hold",
			order: billingapi.Order{
				ID: "ord-1", Status: "reserved",
				ReservedMicrocredits: credits(1000),
			},
			want: taskBillingSnapshot{Status: "reserved", Amount: 1000, Charged: 0, Refunded: 0},
		},
		{
			name: "settled with a difference refund",
			order: billingapi.Order{
				ID: "ord-1", Status: "settled",
				ReservedMicrocredits: credits(1000), ActualMicrocredits: credits(80),
				RefundedMicrocredits: credits(920),
			},
			want: taskBillingSnapshot{Status: "settled", Amount: 1000, Charged: 80, Refunded: 920},
		},
		{
			name: "settled capped at the charge limit",
			order: billingapi.Order{
				ID: "ord-1", Status: "settled", ChargeLimitSet: true,
				ChargeLimitMicrocredits: credits(500), ReservedMicrocredits: credits(1000),
				ActualMicrocredits: credits(500), RefundedMicrocredits: credits(500),
			},
			want: taskBillingSnapshot{Status: "settled", Amount: 1000, Charged: 500, Refunded: 500},
		},
		{
			name: "whole-order refunded",
			order: billingapi.Order{
				ID: "ord-1", Status: "refunded",
				ReservedMicrocredits: credits(1000), RefundedMicrocredits: credits(1000),
			},
			want: taskBillingSnapshot{Status: "refunded", Amount: 1000, Charged: 0, Refunded: 1000},
		},
		{
			name: "uncertain",
			order: billingapi.Order{
				ID: "ord-1", Status: "uncertain", UncertainReason: "provider result unknown",
				ReservedMicrocredits: credits(600),
			},
			want: taskBillingSnapshot{Status: "uncertain", Amount: 600, Charged: 0, Refunded: 0},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			orders := &orderManagerFake{order: tc.order}
			got, err := snapshotBilling(ctx, orders, "ord-1")
			if err != nil {
				t.Fatalf("snapshotBilling: %v", err)
			}
			if got != tc.want {
				t.Fatalf("snapshot = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestFakeConsumer_TaskSettleSendsUsage: a consumer sends measured usage, not
// a computed amount. The compile-time absence of a money field on
// SettleRequest plus the captured request proves the consumer expresses the
// task-level equation without recomputing the price.
func TestFakeConsumer_TaskSettleSendsUsage(t *testing.T) {
	ctx := context.Background()
	orders := &orderManagerFake{order: billingapi.Order{
		ID: "ord-1", Status: "settled",
		ReservedMicrocredits: credits(1000), ActualMicrocredits: credits(80),
		RefundedMicrocredits: credits(920), UsageAvailable: true,
	}}
	usage := taskUsage{InputTokens: 1000, OutputTokens: 400, CachedTokens: 100, CacheWriteTokens: 50, ActualDurationMillis: 12000}
	req := billingapi.SettleRequest{
		OrderID:              "ord-1",
		InputTokens:          usage.InputTokens,
		OutputTokens:         usage.OutputTokens,
		CachedTokens:         usage.CachedTokens,
		CacheWriteTokens:     usage.CacheWriteTokens,
		ActualDurationMillis: usage.ActualDurationMillis,
	}
	settled, err := orders.Settle(ctx, req)
	if err != nil {
		t.Fatalf("Settle: %v", err)
	}
	if orders.settleReq == nil {
		t.Fatal("Settle was not called")
	}
	if *orders.settleReq != req {
		t.Fatalf("captured SettleRequest = %+v, want %+v", *orders.settleReq, req)
	}
	if settled.Status != "settled" {
		t.Fatalf("settled status = %q, want settled", settled.Status)
	}
}

// TestFakeConsumer_BillingChargeLimitAndDifference: the difference below the
// hold is already refunded by Settle and the order stays settled; a consumer
// reads one snapshot and must not issue a Refund for the difference.
func TestFakeConsumer_BillingChargeLimitAndDifference(t *testing.T) {
	ctx := context.Background()
	orders := &orderManagerFake{order: billingapi.Order{
		ID: "ord-1", Status: "settled", ChargeLimitSet: true,
		ChargeLimitMicrocredits: credits(500), ReservedMicrocredits: credits(1000),
		ActualMicrocredits: credits(500), RefundedMicrocredits: credits(500),
		UsageAvailable: true,
	}}
	snapshot, err := snapshotBilling(ctx, orders, "ord-1")
	if err != nil {
		t.Fatalf("snapshotBilling: %v", err)
	}
	if snapshot.Status != "settled" {
		t.Fatalf("status = %q, want settled (a capped settle is not a refund)", snapshot.Status)
	}
	if snapshot.Charged != 500 || snapshot.Refunded != 500 || snapshot.Amount != 1000 {
		t.Fatalf("snapshot = %+v, want Amount 1000, Charged 500, Refunded 500", snapshot)
	}
	if orders.refundCalls != 0 {
		t.Fatalf("consumer called Refund %d time(s); the difference is part of Settle", orders.refundCalls)
	}
}

// reserveSnapshotRequest returns the full frozen price snapshot a consumer
// would build from its trusted quote. Every field is non-zero so a dropped
// field is visible in the capture assertion below.
func reserveSnapshotRequest() billingapi.ReserveRequest {
	return billingapi.ReserveRequest{
		UserID: "u1", Capability: "video", IdempotencyKey: "task-1-reserve",
		Microcredits: credits(1000), ChargeLimitSet: true, ChargeLimitMicrocredits: credits(800),
		MultiplierBPS: 9500, BillingMode: "token", PriceTierID: "tier-video-1080", PriceTierVersion: 3,
		UserGroup: "default", PriceCurrency: "CNY", CurrencyRateMicrocredits: credits(140000),
		VideoFormulaTokens: 250, ReferenceVideoDurationMillis: 3000, ReferenceVideoPixels: 1920 * 1080,
		InputTokenPriceMicrocredits: credits(2), OutputTokenPriceMicrocredits: credits(20),
		CachedTokenPriceMicrocredits: credits(1), CacheWriteTokenPriceMicrocredits: credits(5),
		UnitPriceMicrocredits: credits(9),
	}
}

func TestFakeConsumer_OrderPriceSnapshotComplete(t *testing.T) {
	ctx := context.Background()
	want := reserveSnapshotRequest()
	orders := &orderManagerFake{}
	if _, err := orders.Reserve(ctx, want); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if orders.reserveReq == nil {
		t.Fatal("Reserve was not called")
	}
	got := *orders.reserveReq
	if got.UserID != want.UserID || got.Capability != want.Capability ||
		got.IdempotencyKey != want.IdempotencyKey || got.Microcredits.Cmp(&want.Microcredits) != 0 {
		t.Fatalf("reserve identity fields = %+v, want user/capability/key/hold from request", got)
	}
	if got.BillingMode != want.BillingMode || got.PriceTierID != want.PriceTierID ||
		got.PriceTierVersion != want.PriceTierVersion || got.UserGroup != want.UserGroup ||
		got.PriceCurrency != want.PriceCurrency || got.MultiplierBPS != want.MultiplierBPS ||
		got.VideoFormulaTokens != want.VideoFormulaTokens ||
		got.ReferenceVideoDurationMillis != want.ReferenceVideoDurationMillis ||
		got.ReferenceVideoPixels != want.ReferenceVideoPixels || !got.ChargeLimitSet ||
		got.ChargeLimitMicrocredits.Cmp(&want.ChargeLimitMicrocredits) != 0 {
		t.Fatalf("reserve snapshot scalar fields lost: %+v", got)
	}
	if got.CurrencyRateMicrocredits.Cmp(&want.CurrencyRateMicrocredits) != 0 ||
		got.InputTokenPriceMicrocredits.Cmp(&want.InputTokenPriceMicrocredits) != 0 ||
		got.OutputTokenPriceMicrocredits.Cmp(&want.OutputTokenPriceMicrocredits) != 0 ||
		got.CachedTokenPriceMicrocredits.Cmp(&want.CachedTokenPriceMicrocredits) != 0 ||
		got.CacheWriteTokenPriceMicrocredits.Cmp(&want.CacheWriteTokenPriceMicrocredits) != 0 ||
		got.UnitPriceMicrocredits.Cmp(&want.UnitPriceMicrocredits) != 0 {
		t.Fatalf("reserve snapshot price fields lost: %+v", got)
	}
}

// chargeRecoveredTask is the consumer side of refunded-media recovery: only an
// explicit administrator charge calls Restore. A missing actor is refused before
// the call (the capability enforces it too).
func chargeRecoveredTask(ctx context.Context, orders billingapi.OrderManager, actorUserID string, req billingapi.SettleRequest) (billingapi.Order, error) {
	if actorUserID == "" {
		return billingapi.Order{}, errRetryDenied
	}
	return orders.Restore(ctx, actorUserID, req)
}

func TestFakeConsumer_RestoreRefundedOrder(t *testing.T) {
	ctx := context.Background()
	orders := &orderManagerFake{order: billingapi.Order{
		ID: "ord-1", Status: "refunded", ReservedMicrocredits: credits(1000), RefundedMicrocredits: credits(1000),
	}}
	req := billingapi.SettleRequest{OrderID: "ord-1", InputTokens: 800, OutputTokens: 300}

	if _, err := chargeRecoveredTask(ctx, orders, "", req); !errors.Is(err, errRetryDenied) {
		t.Fatalf("empty actor err = %v, want consumer denial", err)
	}
	if orders.restoreActor != "" {
		t.Fatalf("Restore was called with an empty actor")
	}
	restored := billingapi.Order{
		ID: "ord-1", Status: "settled", ReservedMicrocredits: credits(1000),
		ActualMicrocredits: credits(60), RefundedMicrocredits: credits(940), UsageAvailable: true,
	}
	orders.order = restored
	got, err := chargeRecoveredTask(ctx, orders, "admin-1", req)
	if err != nil {
		t.Fatalf("chargeRecoveredTask: %v", err)
	}
	if orders.restoreActor != "admin-1" || orders.restoreReq == nil || *orders.restoreReq != req {
		t.Fatalf("Restore capture = actor %q req %+v, want admin-1 and %+v", orders.restoreActor, orders.restoreReq, req)
	}
	if got.Status != "settled" || got.ActualMicrocredits.Int64() != 60 || got.RefundedMicrocredits.Int64() != 940 {
		t.Fatalf("restored order = %+v, want settled/60/940", got)
	}
}

// retryCapDecision is the S2-side ApplyRetryCap read rule expressed only over
// the billing Order snapshot: missing record, missing cap or an unbounded
// request denies; an explicit charge limit bounds the retry charge.
func retryCapDecision(ctx context.Context, orders billingapi.OrderManager, orderID string, requestedMicrocredits int64) error {
	if requestedMicrocredits <= 0 {
		return errRetryDenied
	}
	order, err := orders.Order(ctx, orderID)
	if err != nil {
		if errors.Is(err, billingapi.ErrNotFound) {
			return errRetryDenied
		}
		return err
	}
	if !order.ChargeLimitSet {
		return errRetryDenied
	}
	if requestedMicrocredits > order.ChargeLimitMicrocredits.Int64() {
		return errRetryDenied
	}
	if order.Status == "refunded" {
		return errRetryDenied
	}
	return nil
}

func TestFakeConsumer_ApplyRetryCapFromOrderSnapshot(t *testing.T) {
	ctx := context.Background()
	t.Run("missing record denies", func(t *testing.T) {
		orders := &orderManagerFake{readErr: billingapi.ErrNotFound}
		if err := retryCapDecision(ctx, orders, "missing", 100); !errors.Is(err, errRetryDenied) {
			t.Fatalf("err = %v, want denial (fail closed)", err)
		}
	})
	t.Run("missing charge limit denies", func(t *testing.T) {
		orders := &orderManagerFake{order: billingapi.Order{
			ID: "ord-1", Status: "reserved", ChargeLimitSet: false, ReservedMicrocredits: credits(1000),
		}}
		if err := retryCapDecision(ctx, orders, "ord-1", 100); !errors.Is(err, errRetryDenied) {
			t.Fatalf("err = %v, want denial for an order without a charge limit", err)
		}
	})
	t.Run("refunded order denies", func(t *testing.T) {
		orders := &orderManagerFake{order: billingapi.Order{
			ID: "ord-1", Status: "refunded", ChargeLimitSet: true,
			ChargeLimitMicrocredits: credits(500), ReservedMicrocredits: credits(1000),
		}}
		if err := retryCapDecision(ctx, orders, "ord-1", 100); !errors.Is(err, errRetryDenied) {
			t.Fatalf("err = %v, want denial for a refunded order", err)
		}
	})
	t.Run("above the charge limit denies", func(t *testing.T) {
		orders := &orderManagerFake{order: billingapi.Order{
			ID: "ord-1", Status: "reserved", ChargeLimitSet: true,
			ChargeLimitMicrocredits: credits(500), ReservedMicrocredits: credits(1000),
		}}
		if err := retryCapDecision(ctx, orders, "ord-1", 501); !errors.Is(err, errRetryDenied) {
			t.Fatalf("err = %v, want denial above the cap", err)
		}
	})
	t.Run("bounded request allowed", func(t *testing.T) {
		orders := &orderManagerFake{order: billingapi.Order{
			ID: "ord-1", Status: "reserved", ChargeLimitSet: true,
			ChargeLimitMicrocredits: credits(500), ReservedMicrocredits: credits(1000),
		}}
		if err := retryCapDecision(ctx, orders, "ord-1", 500); err != nil {
			t.Fatalf("err = %v, want allowed at the charge limit", err)
		}
	})
}

// fakeTx is a minimal in-memory transaction handle for the api-only consumer:
// it records statements so the test can show that task/binding/idempotency and
// audit writes go through the same transaction the Reserve callback receives.
type fakeTx struct {
	writes     []string
	failSubstr string
}

func (f *fakeTx) Exec(_ context.Context, statement string, _ ...any) (int64, error) {
	if f.failSubstr != "" && strings.Contains(statement, f.failSubstr) {
		return 0, errors.New("injected transaction failure")
	}
	f.writes = append(f.writes, statement)
	return 1, nil
}

func (f *fakeTx) Query(context.Context, string, ...any) (tx.Rows, error) {
	return nil, errors.New("fakeTx query is not used by this consumer")
}

// reserveOrderManagerFake mimics the ReserveRequest.Then contract: on create it
// runs Then on the transaction and commits only when Then succeeds; on replay
// it returns the stored order without running Then; an up-front refusal never
// runs Then.
type reserveOrderManagerFake struct {
	billingapi.OrderManager
	tx         *fakeTx
	created    bool
	committed  bool
	thenCalls  int
	reserveErr error
}

func (f *reserveOrderManagerFake) Reserve(_ context.Context, req billingapi.ReserveRequest) (billingapi.Order, error) {
	if f.reserveErr != nil {
		return billingapi.Order{}, f.reserveErr
	}
	if f.created {
		return billingapi.Order{ID: "ord-1", Status: "reserved", IdempotencyKey: req.IdempotencyKey}, nil
	}
	if req.Then != nil {
		f.thenCalls++
		if err := req.Then(f.tx); err != nil {
			return billingapi.Order{}, err
		}
	}
	f.created = true
	f.committed = true
	return billingapi.Order{
		ID: "ord-1", UserID: req.UserID, Capability: req.Capability,
		Status: "reserved", ReservedMicrocredits: req.Microcredits,
		IdempotencyKey: req.IdempotencyKey,
	}, nil
}

// taskIntake is a fake S2 consumer: it reserves the hold and, only inside the
// Reserve callback, writes the task rows through the provided tx.Tx. The local
// `wrote` flag distinguishes a fresh create from an idempotent replay.
type taskIntake struct {
	orders billingapi.OrderManager
	byKey  map[string]string
}

func (t *taskIntake) submit(ctx context.Context, req billingapi.ReserveRequest, taskID string) (string, bool, error) {
	wrote := false
	req.Then = func(tn tx.Tx) error {
		if _, err := tn.Exec(ctx, "INSERT INTO tasks (id, idem_key) VALUES (?, ?)", taskID, req.IdempotencyKey); err != nil {
			return err
		}
		if _, err := tn.Exec(ctx, "INSERT INTO task_bindings (task_id) VALUES (?)", taskID); err != nil {
			return err
		}
		if _, err := tn.Exec(ctx, "INSERT INTO task_idempotency (key, task_id) VALUES (?, ?)", req.IdempotencyKey, taskID); err != nil {
			return err
		}
		wrote = true
		return nil
	}
	if _, err := t.orders.Reserve(ctx, req); err != nil {
		return "", false, err
	}
	if wrote {
		t.byKey[req.IdempotencyKey] = taskID
		return taskID, true, nil
	}
	existing, ok := t.byKey[req.IdempotencyKey]
	if !ok {
		return "", false, errors.New("consumer: replay has no stored task to reload")
	}
	return existing, false, nil
}

func TestFakeConsumer_ReserveJoinsCallerTransaction(t *testing.T) {
	ctx := context.Background()
	req := billingapi.ReserveRequest{
		UserID: "u1", Capability: "text", IdempotencyKey: "task-1-reserve", Microcredits: credits(100),
	}
	t.Run("task writes share the reserve transaction", func(t *testing.T) {
		orders := &reserveOrderManagerFake{tx: &fakeTx{}}
		intake := &taskIntake{orders: orders, byKey: map[string]string{}}
		taskID, wrote, err := intake.submit(ctx, req, "task-1")
		if err != nil {
			t.Fatalf("submit: %v", err)
		}
		if taskID != "task-1" || !wrote {
			t.Fatalf("submit = task %q wrote=%v, want task-1 and a fresh write", taskID, wrote)
		}
		if orders.thenCalls != 1 || !orders.committed {
			t.Fatalf("Then calls=%d committed=%v, want 1 and true", orders.thenCalls, orders.committed)
		}
		if len(orders.tx.writes) != 3 {
			t.Fatalf("task writes in the reserve tx = %d, want 3 (task, binding, idempotency)", len(orders.tx.writes))
		}
		for _, statement := range orders.tx.writes {
			if !strings.HasPrefix(statement, "INSERT INTO task") {
				t.Fatalf("unexpected statement inside the reserve tx: %q", statement)
			}
		}
	})
	t.Run("replay returns the original task without rerunning Then", func(t *testing.T) {
		orders := &reserveOrderManagerFake{tx: &fakeTx{}}
		intake := &taskIntake{orders: orders, byKey: map[string]string{}}
		if _, _, err := intake.submit(ctx, req, "task-1"); err != nil {
			t.Fatalf("first submit: %v", err)
		}
		writesAfterFirst := len(orders.tx.writes)
		taskID, wrote, err := intake.submit(ctx, req, "task-2")
		if err != nil {
			t.Fatalf("replay submit: %v", err)
		}
		if taskID != "task-1" || wrote {
			t.Fatalf("replay submit = task %q wrote=%v, want original task-1 from a reload, not a new write", taskID, wrote)
		}
		if orders.thenCalls != 1 || len(orders.tx.writes) != writesAfterFirst {
			t.Fatalf("replay reran Then: calls=%d writes=%d, want 1 and %d", orders.thenCalls, len(orders.tx.writes), writesAfterFirst)
		}
	})
	t.Run("callback failure aborts the reserve", func(t *testing.T) {
		orders := &reserveOrderManagerFake{tx: &fakeTx{failSubstr: "task_bindings"}}
		intake := &taskIntake{orders: orders, byKey: map[string]string{}}
		if _, _, err := intake.submit(ctx, req, "task-3"); err == nil {
			t.Fatal("submit succeeded although a task write failed inside Then")
		}
		if orders.committed {
			t.Fatal("reserve committed although Then returned an error")
		}
		if _, ok := intake.byKey[req.IdempotencyKey]; ok {
			t.Fatal("consumer recorded a task after the reserve transaction failed")
		}
	})
	t.Run("up-front reserve refusal never runs Then", func(t *testing.T) {
		orders := &reserveOrderManagerFake{tx: &fakeTx{}, reserveErr: billingapi.ErrInsufficientCredits}
		intake := &taskIntake{orders: orders, byKey: map[string]string{}}
		if _, _, err := intake.submit(ctx, req, "task-4"); !errors.Is(err, billingapi.ErrInsufficientCredits) {
			t.Fatalf("submit err = %v, want ErrInsufficientCredits", err)
		}
		if orders.thenCalls != 0 {
			t.Fatalf("Then ran %d time(s) after an up-front refusal, want 0", orders.thenCalls)
		}
	})
}

// fakeAuditRecorder records AppendTx calls and the transaction handle they used.
type fakeAuditRecorder struct {
	auditapi.Recorder
	entries []auditapi.Entry
	tx      tx.Tx
	fail    bool
}

func (f *fakeAuditRecorder) AppendTx(_ context.Context, txn tx.Tx, entry auditapi.Entry) error {
	if f.fail {
		return errors.New("injected audit failure")
	}
	f.tx = txn
	f.entries = append(f.entries, entry)
	return nil
}

// submitTaskWithAudit writes the task row and its audit entry through the same
// Reserve transaction handle; an audit failure makes the reserve fail.
func submitTaskWithAudit(ctx context.Context, orders billingapi.OrderManager, audit auditapi.Recorder, req billingapi.ReserveRequest, actor, taskID string) (billingapi.Order, bool, error) {
	wrote := false
	req.Then = func(tn tx.Tx) error {
		if _, err := tn.Exec(ctx, "INSERT INTO tasks (id) VALUES (?)", taskID); err != nil {
			return err
		}
		if err := audit.AppendTx(ctx, tn, auditapi.Entry{
			ActorUserID: actor, Action: "task.create", TargetType: "task", TargetID: taskID,
			Summary: "task created",
		}); err != nil {
			return err
		}
		wrote = true
		return nil
	}
	order, err := orders.Reserve(ctx, req)
	if err != nil {
		return billingapi.Order{}, false, err
	}
	return order, wrote, nil
}

func TestFakeConsumer_AuditJoinsBusinessTx(t *testing.T) {
	ctx := context.Background()
	req := billingapi.ReserveRequest{
		UserID: "u1", Capability: "text", IdempotencyKey: "task-audit-reserve", Microcredits: credits(100),
	}
	t.Run("audit and task share one transaction handle", func(t *testing.T) {
		orders := &reserveOrderManagerFake{tx: &fakeTx{}}
		audit := &fakeAuditRecorder{}
		if _, wrote, err := submitTaskWithAudit(ctx, orders, audit, req, "admin-1", "task-1"); err != nil || !wrote {
			t.Fatalf("submit = wrote %v err %v, want a committed write", wrote, err)
		}
		if len(audit.entries) != 1 || audit.entries[0].Action != "task.create" || audit.entries[0].ActorUserID != "admin-1" {
			t.Fatalf("audit entries = %+v, want one task.create by admin-1", audit.entries)
		}
		if audit.tx != orders.tx {
			t.Fatal("audit.AppendTx did not receive the Reserve transaction handle")
		}
		if len(orders.tx.writes) != 1 || !strings.Contains(orders.tx.writes[0], "INSERT INTO tasks") {
			t.Fatalf("transaction writes = %v, want just the task insert", orders.tx.writes)
		}
	})
	t.Run("audit failure rolls the reserve back", func(t *testing.T) {
		orders := &reserveOrderManagerFake{tx: &fakeTx{}}
		audit := &fakeAuditRecorder{fail: true}
		if _, wrote, err := submitTaskWithAudit(ctx, orders, audit, req, "admin-1", "task-2"); err == nil || wrote {
			t.Fatalf("submit = wrote %v err %v, want an error and no write", wrote, err)
		}
		if orders.committed {
			t.Fatal("reserve committed although AppendTx failed")
		}
		if len(audit.entries) != 0 {
			t.Fatalf("audit entries = %d, want 0", len(audit.entries))
		}
	})
}
