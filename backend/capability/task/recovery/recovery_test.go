package recovery

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"testing"
	"time"

	"bashart/backend/capability/task/api"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

type restoreCall struct {
	orderID   string
	actor     string
	amount    big.Int
	reason    string
	reference string
}

type waiveCall struct {
	orderID   string
	actor     string
	reason    string
	reference string
}

type fakeDecision struct {
	restore []restoreCall
	waive   []waiveCall
	err     error
}

func (d *fakeDecision) RestoreCharge(_ context.Context, orderID, actor string, amount big.Int, reason, reference string) error {
	d.restore = append(d.restore, restoreCall{orderID, actor, amount, reason, reference})
	return d.err
}

func (d *fakeDecision) Waive(_ context.Context, orderID, actor, reason, reference string) error {
	d.waive = append(d.waive, waiveCall{orderID, actor, reason, reference})
	return d.err
}

type fakeSalvage struct {
	calls []api.SalvageRequest
	err   error
}

func (s *fakeSalvage) Salvage(_ context.Context, req api.SalvageRequest) (api.SalvageResult, error) {
	s.calls = append(s.calls, req)
	return api.SalvageResult{Resource: api.Resource{ID: "asset-1"}}, s.err
}

type fakeAudit struct {
	entries []auditmodel.Entry
}

func (a *fakeAudit) AppendTx(_ context.Context, _ tx.Tx, entry auditmodel.Entry) error {
	a.entries = append(a.entries, entry)
	return nil
}

type fakeStore struct {
	tasks        map[string]api.TaskSnapshot
	recovery     map[string]api.RecoveryRecord
	insertErr    error
	requeueMoved bool
	requeueErr   error
}

func (s *fakeStore) ReadTask(_ context.Context, taskID string) (api.TaskSnapshot, error) {
	snap, ok := s.tasks[taskID]
	if !ok {
		return api.TaskSnapshot{}, api.ErrNotFound
	}
	return snap, nil
}

func (s *fakeStore) LoadRecoveryRequest(_ context.Context, keyHash string) (api.RecoveryRecord, bool, error) {
	rec, ok := s.recovery[keyHash]
	return rec, ok, nil
}

func (s *fakeStore) InsertRecoveryPending(_ context.Context, rec api.RecoveryRecord) (bool, error) {
	if s.insertErr != nil {
		return false, s.insertErr
	}
	if _, exists := s.recovery[rec.KeyHash]; exists {
		return true, nil
	}
	s.recovery[rec.KeyHash] = rec
	return false, nil
}

func (s *fakeStore) MarkRecoveryRecovered(_ context.Context, keyHash, resultJSON string, _ time.Time) error {
	rec := s.recovery[keyHash]
	rec.Status = "recovered"
	rec.ResultJSON = resultJSON
	s.recovery[keyHash] = rec
	return nil
}

func (s *fakeStore) MarkRecoveryFailed(_ context.Context, keyHash, _ string, _ time.Time) error {
	rec := s.recovery[keyHash]
	rec.Status = "failed"
	s.recovery[keyHash] = rec
	return nil
}

func (s *fakeStore) RequeueForRecovery(_ context.Context, _, _ string, _ time.Time, then func(tx.Tx) error) (bool, error) {
	if then != nil {
		if err := then(nil); err != nil {
			return false, err
		}
	}
	return s.requeueMoved, s.requeueErr
}

func failedTask(id, userID, orderID string, unbilled bool) api.TaskSnapshot {
	return api.TaskSnapshot{
		ID: id, UserID: userID, Type: "canvas_image", ConsumerKind: "canvas",
		Execution: api.Execution{Status: "failed", Unbilled: unbilled},
		Billing:   api.Billing{OrderID: orderID},
	}
}

type fixture struct {
	svc      *T
	store    *fakeStore
	decision *fakeDecision
	salvage  *fakeSalvage
	audit    *fakeAudit
	seq      int
}

func newFixture() *fixture {
	store := &fakeStore{
		tasks: map[string]api.TaskSnapshot{
			"task-1": failedTask("task-1", "user-1", "order-1", false),
		},
		recovery:     map[string]api.RecoveryRecord{},
		requeueMoved: true,
	}
	fx := &fixture{
		store:    store,
		decision: &fakeDecision{},
		salvage:  &fakeSalvage{},
		audit:    &fakeAudit{},
	}
	svc, err := New(Deps{
		Store: store, Decision: fx.decision, Salvage: fx.salvage, Audit: fx.audit,
		Now:   func() time.Time { return time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC) },
		NewID: func() (string, error) { fx.seq++; return fmt.Sprintf("id-%d", fx.seq), nil },
	})
	if err != nil {
		panic(err)
	}
	fx.svc = svc
	return fx
}

func TestRecover_RestoreChargePath(t *testing.T) {
	fx := newFixture()
	result, err := fx.svc.AdminRecoverMedia(context.Background(), "admin-1", api.MediaRecoveryRequest{
		TaskID: "task-1", Decision: api.MediaRecoveryDecisionRestoreCharge,
		AmountMicrocredits: 500, Reason: "recover media", IdempotencyKey: "key-1",
	})
	if err != nil {
		t.Fatalf("restore_charge recovery err=%v", err)
	}
	if result.Status != "recovered" || result.OrderID != "order-1" || result.Replayed {
		t.Fatalf("result=%+v", result)
	}
	if len(fx.decision.restore) != 1 || fx.decision.restore[0].amount.Int64() != 500 ||
		fx.decision.restore[0].orderID != "order-1" || fx.decision.restore[0].reference == "" {
		t.Fatalf("restore calls=%+v", fx.decision.restore)
	}
	if len(fx.decision.waive) != 0 {
		t.Fatalf("waive should not be called: %+v", fx.decision.waive)
	}
	if len(fx.salvage.calls) != 1 || fx.salvage.calls[0].OwnerUserID != "user-1" ||
		fx.salvage.calls[0].ReferenceKey == "" {
		t.Fatalf("salvage calls=%+v", fx.salvage.calls)
	}
	if len(fx.audit.entries) != 1 {
		t.Fatalf("audit entries=%d", len(fx.audit.entries))
	}
	entry := fx.audit.entries[0]
	if entry.Action != api.AuditActionMediaRecover || entry.TargetType != api.AuditTargetTypeTask ||
		entry.TargetID != "task-1" || entry.ActorUserID != "admin-1" || entry.Reason != "recover media" {
		t.Fatalf("audit entry=%+v", entry)
	}
}

func TestRecover_WaivePath(t *testing.T) {
	fx := newFixture()
	result, err := fx.svc.AdminRecoverMedia(context.Background(), "admin-1", api.MediaRecoveryRequest{
		TaskID: "task-1", Decision: api.MediaRecoveryDecisionWaive,
		Reason: "waive and retry", IdempotencyKey: "key-1",
	})
	if err != nil {
		t.Fatalf("waive recovery err=%v", err)
	}
	if result.Status != "recovered" {
		t.Fatalf("result=%+v", result)
	}
	if len(fx.decision.waive) != 1 || fx.decision.waive[0].orderID != "order-1" {
		t.Fatalf("waive calls=%+v", fx.decision.waive)
	}
	if len(fx.decision.restore) != 0 {
		t.Fatalf("restore should not be called: %+v", fx.decision.restore)
	}
	if len(fx.salvage.calls) != 1 {
		t.Fatalf("salvage calls=%d", len(fx.salvage.calls))
	}
}

func TestRecover_IdempotentReplayRepeatsNothing(t *testing.T) {
	fx := newFixture()
	req := api.MediaRecoveryRequest{
		TaskID: "task-1", Decision: api.MediaRecoveryDecisionWaive,
		Reason: "recover", IdempotencyKey: "key-1",
	}
	if _, err := fx.svc.AdminRecoverMedia(context.Background(), "admin-1", req); err != nil {
		t.Fatalf("first recover err=%v", err)
	}
	result, err := fx.svc.AdminRecoverMedia(context.Background(), "admin-1", req)
	if err != nil {
		t.Fatalf("replay err=%v", err)
	}
	if !result.Replayed || result.Status != "replayed" {
		t.Fatalf("replayed result=%+v", result)
	}
	if len(fx.decision.waive) != 1 || len(fx.decision.restore) != 0 {
		t.Fatalf("decision repeated: waive=%d restore=%d", len(fx.decision.waive), len(fx.decision.restore))
	}
	if len(fx.salvage.calls) != 1 {
		t.Fatalf("salvage repeated: %d calls", len(fx.salvage.calls))
	}
	if len(fx.audit.entries) != 1 {
		t.Fatalf("audit repeated: %d entries", len(fx.audit.entries))
	}
}

func TestRecover_IdempotencyConflictOnDifferentRequest(t *testing.T) {
	fx := newFixture()
	first := api.MediaRecoveryRequest{
		TaskID: "task-1", Decision: api.MediaRecoveryDecisionRestoreCharge,
		AmountMicrocredits: 500, Reason: "recover", IdempotencyKey: "key-1",
	}
	if _, err := fx.svc.AdminRecoverMedia(context.Background(), "admin-1", first); err != nil {
		t.Fatalf("first recover err=%v", err)
	}
	second := first
	second.AmountMicrocredits = 900
	if _, err := fx.svc.AdminRecoverMedia(context.Background(), "admin-1", second); !errors.Is(err, api.ErrRecoveryIdempotencyConflict) {
		t.Fatalf("replay err=%v, want ErrRecoveryIdempotencyConflict", err)
	}
}

func TestRecover_InvalidRequestsRejected(t *testing.T) {
	cases := []api.MediaRecoveryRequest{
		{TaskID: "task-1", Decision: "drop", Reason: "x", IdempotencyKey: "k1"},
		{TaskID: "task-1", Decision: api.MediaRecoveryDecisionRestoreCharge, AmountMicrocredits: 0, Reason: "x", IdempotencyKey: "k2"},
		{TaskID: "task-1", Decision: api.MediaRecoveryDecisionWaive, Reason: "", IdempotencyKey: "k3"},
		{TaskID: "", Decision: api.MediaRecoveryDecisionWaive, Reason: "x", IdempotencyKey: "k4"},
	}
	for i, req := range cases {
		fx := newFixture()
		if _, err := fx.svc.AdminRecoverMedia(context.Background(), "admin-1", req); !errors.Is(err, api.ErrRecoveryInvalidRequest) {
			t.Fatalf("case %d err=%v, want ErrRecoveryInvalidRequest", i, err)
		}
		if len(fx.decision.waive)+len(fx.decision.restore) != 0 {
			t.Fatalf("case %d reached billing", i)
		}
	}
}

func TestRecover_StateConflictForSucceededTask(t *testing.T) {
	fx := newFixture()
	fx.store.tasks["task-1"] = api.TaskSnapshot{
		ID: "task-1", UserID: "user-1", Type: "canvas_image",
		Execution: api.Execution{Status: "succeeded"}, Billing: api.Billing{OrderID: "order-1"},
	}
	_, err := fx.svc.AdminRecoverMedia(context.Background(), "admin-1", api.MediaRecoveryRequest{
		TaskID: "task-1", Decision: api.MediaRecoveryDecisionWaive, Reason: "x", IdempotencyKey: "k-1",
	})
	if !errors.Is(err, api.ErrRecoveryStateConflict) {
		t.Fatalf("err=%v, want ErrRecoveryStateConflict", err)
	}
}

func TestRecover_RefundedTaskWithDecisionReruns(t *testing.T) {
	fx := newFixture()
	// The refunded order fact lives in billing; the recovery axis accepts the
	// terminal task as long as the request carries an explicit decision. The
	// owner self-service retry gate still refuses this case.
	refunded := failedTask("task-1", "user-1", "order-1", false)
	refunded.Billing.Status = "refunded"
	fx.store.tasks["task-1"] = refunded
	result, err := fx.svc.AdminRecoverMedia(context.Background(), "admin-1", api.MediaRecoveryRequest{
		TaskID: "task-1", Decision: api.MediaRecoveryDecisionWaive, Reason: "recover refunded", IdempotencyKey: "k-1",
	})
	if err != nil {
		t.Fatalf("refunded with decision err=%v", err)
	}
	if result.Status != "recovered" {
		t.Fatalf("result=%+v", result)
	}
	if len(fx.decision.waive) != 1 {
		t.Fatalf("waive calls=%d", len(fx.decision.waive))
	}
}

func TestRecover_MissingDependencyIsUnavailable(t *testing.T) {
	t.Run("decision_port_nil", func(t *testing.T) {
		store := &fakeStore{tasks: map[string]api.TaskSnapshot{"task-1": failedTask("task-1", "user-1", "order-1", false)}, recovery: map[string]api.RecoveryRecord{}}
		svc, err := New(Deps{Store: store, Now: func() time.Time { return time.Now() }, NewID: func() (string, error) { return "x", nil }})
		if err != nil {
			t.Fatal(err)
		}
		_, err = svc.AdminRecoverMedia(context.Background(), "admin-1", api.MediaRecoveryRequest{
			TaskID: "task-1", Decision: api.MediaRecoveryDecisionWaive, Reason: "x", IdempotencyKey: "k-1",
		})
		if !errors.Is(err, api.ErrRecoveryUnavailable) {
			t.Fatalf("err=%v, want ErrRecoveryUnavailable", err)
		}
	})
	t.Run("salvage_port_nil", func(t *testing.T) {
		fx := newFixture()
		svc, err := New(Deps{
			Store: fx.store, Decision: fx.decision, Now: fx.svc.now, NewID: fx.svc.newID,
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = svc.AdminRecoverMedia(context.Background(), "admin-1", api.MediaRecoveryRequest{
			TaskID: "task-1", Decision: api.MediaRecoveryDecisionWaive, Reason: "x", IdempotencyKey: "k-1",
		})
		if !errors.Is(err, api.ErrRecoveryUnavailable) {
			t.Fatalf("err=%v, want ErrRecoveryUnavailable", err)
		}
	})
}

func TestRecover_BatchPartialSuccess(t *testing.T) {
	fx := newFixture()
	fx.store.tasks["task-2"] = api.TaskSnapshot{
		ID: "task-2", UserID: "user-1", Type: "canvas_image",
		Execution: api.Execution{Status: "succeeded"}, Billing: api.Billing{OrderID: "order-2"},
	}
	result, err := fx.svc.RecoverMediaBatch(context.Background(), "admin-1", api.MediaRecoveryBatchRequest{
		Items: []api.MediaRecoveryRequest{
			{TaskID: "task-1", Decision: api.MediaRecoveryDecisionWaive, Reason: "recover", IdempotencyKey: "batch-1"},
			{TaskID: "task-2", Decision: api.MediaRecoveryDecisionWaive, Reason: "recover", IdempotencyKey: "batch-2"},
		},
	})
	if err != nil {
		t.Fatalf("batch err=%v", err)
	}
	if len(result.Items) != 2 {
		t.Fatalf("receipts=%+v", result.Items)
	}
	if result.Items[0].Result == nil || result.Items[0].Error != "" {
		t.Fatalf("receipt 0=%+v", result.Items[0])
	}
	if result.Items[1].Result != nil || result.Items[1].Error == "" {
		t.Fatalf("receipt 1=%+v", result.Items[1])
	}
	if result.Items[1].Error != "task.recovery_state_conflict" {
		t.Fatalf("receipt 1 code=%q", result.Items[1].Error)
	}
}

func TestRecover_BatchRejectsEmptyAndOversize(t *testing.T) {
	fx := newFixture()
	if _, err := fx.svc.RecoverMediaBatch(context.Background(), "admin-1", api.MediaRecoveryBatchRequest{}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("empty batch err=%v", err)
	}
	items := make([]api.MediaRecoveryRequest, api.MaxMediaRecoveryBatchSize+1)
	for i := range items {
		items[i] = api.MediaRecoveryRequest{TaskID: "task-1", Decision: api.MediaRecoveryDecisionWaive, Reason: "x", IdempotencyKey: "x"}
	}
	if _, err := fx.svc.RecoverMediaBatch(context.Background(), "admin-1", api.MediaRecoveryBatchRequest{Items: items}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("oversize batch err=%v", err)
	}
}
