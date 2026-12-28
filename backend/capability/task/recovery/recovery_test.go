package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	assetsapi "bashart/backend/capability/assets/api"
	billingapi "bashart/backend/capability/billing/api"
	providerapi "bashart/backend/capability/provider/api"
	"bashart/backend/capability/task/api"
	auditmodel "bashart/backend/foundation/audit"
	outbound "bashart/backend/foundation/outbound"
	"bashart/backend/foundation/tx"
)

type restoreCall struct {
	orderID   string
	actor     string
	amount    int64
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

func (d *fakeDecision) RestoreCharge(_ context.Context, orderID, actor string, amount int64, reason, reference string) error {
	d.restore = append(d.restore, restoreCall{orderID, actor, amount, reason, reference})
	return d.err
}

func (d *fakeDecision) Waive(_ context.Context, orderID, actor, reason, reference string) error {
	d.waive = append(d.waive, waiveCall{orderID, actor, reason, reference})
	return d.err
}

type fakeSalvage struct {
	calls []api.TaskSalvageRequest
	err   error
}

func (s *fakeSalvage) Salvage(_ context.Context, req api.TaskSalvageRequest) (api.SalvageResult, error) {
	s.calls = append(s.calls, req)
	return api.SalvageResult{Resource: assetsapi.Resource{ID: "asset-1", Kind: "image"}}, s.err
}

type fakeAudit struct {
	entries []auditmodel.Entry
}

func (a *fakeAudit) AppendTx(_ context.Context, _ tx.Tx, entry auditmodel.Entry) error {
	a.entries = append(a.entries, entry)
	return nil
}

func (a *fakeAudit) Append(_ context.Context, entry auditmodel.Entry) error {
	a.entries = append(a.entries, entry)
	return nil
}

type fakeOrder struct {
	order billingapi.Order
	err   error
}

func (o *fakeOrder) Order(_ context.Context, _ string) (billingapi.Order, error) {
	return o.order, o.err
}

type fakeUpstream struct {
	result api.UpstreamQueryResult
	err    error
	calls  []api.UpstreamQueryRequest
}

func (u *fakeUpstream) QueryTask(_ context.Context, req api.UpstreamQueryRequest) (api.UpstreamQueryResult, error) {
	u.calls = append(u.calls, req)
	return u.result, u.err
}

type completeCall struct {
	taskID   string
	actor    string
	resource api.TaskResource
}

type fakeStore struct {
	tasks         map[string]api.TaskSnapshot
	executions    map[string]api.ExecutionTask
	recovery      map[string]api.RecoveryRecord
	insertErr     error
	requeueMoved  bool
	requeueErr    error
	completeMoved bool
	completed     []completeCall
	claimMoved    bool
	claimCalls    int
	claimErr      error
	released      []string
}

func (s *fakeStore) ReadTask(_ context.Context, taskID string) (api.TaskSnapshot, error) {
	snap, ok := s.tasks[taskID]
	if !ok {
		return api.TaskSnapshot{}, api.ErrNotFound
	}
	return snap, nil
}

func (s *fakeStore) LoadExecution(_ context.Context, taskID string) (api.ExecutionTask, error) {
	exec, ok := s.executions[taskID]
	if !ok {
		return api.ExecutionTask{}, api.ErrNotFound
	}
	return exec, nil
}

func (s *fakeStore) ClaimRecovery(_ context.Context, _, _ string, _ time.Time, _ time.Duration) (bool, error) {
	s.claimCalls++
	if s.claimErr != nil {
		return false, s.claimErr
	}
	return s.claimMoved, nil
}

func (s *fakeStore) ReleaseRecoveryLease(_ context.Context, _, owner string) error {
	s.released = append(s.released, owner)
	return nil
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
	rec.ResultJSON = json.RawMessage(resultJSON)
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

func (s *fakeStore) CompleteRecovered(_ context.Context, taskID, actor string, resource api.TaskResource, _ time.Time, then func(tx.Tx) error) (bool, error) {
	if !s.completeMoved {
		return false, nil
	}
	if then != nil {
		if err := then(nil); err != nil {
			return false, err
		}
	}
	s.completed = append(s.completed, completeCall{taskID: taskID, actor: actor, resource: resource})
	snap := s.tasks[taskID]
	snap.Execution.Status = "succeeded"
	snap.Resources = []api.TaskResource{resource}
	s.tasks[taskID] = snap
	return true, nil
}

func failedTask(id, userID, orderID string, unbilled bool) api.TaskSnapshot {
	return api.TaskSnapshot{
		ID: id, UserID: userID, Type: "canvas_image", ConsumerKind: "canvas",
		Execution: api.Execution{Status: "failed", Unbilled: unbilled},
		Billing:   api.Billing{OrderID: orderID},
	}
}

func videoTask(id, userID, orderID string) api.TaskSnapshot {
	snap := failedTask(id, userID, orderID, false)
	snap.Type = "canvas_video"
	return snap
}

type fixture struct {
	svc      *T
	store    *fakeStore
	decision *fakeDecision
	salvage  *fakeSalvage
	audit    *fakeAudit
	order    *fakeOrder
	upstream *fakeUpstream
	seq      int
}

func newFixture() *fixture {
	store := &fakeStore{
		tasks: map[string]api.TaskSnapshot{
			"task-1": failedTask("task-1", "user-1", "order-1", false),
		},
		executions:    map[string]api.ExecutionTask{},
		recovery:      map[string]api.RecoveryRecord{},
		requeueMoved:  true,
		completeMoved: true,
		claimMoved:    true,
	}
	fx := &fixture{
		store:    store,
		decision: &fakeDecision{},
		salvage:  &fakeSalvage{},
		audit:    &fakeAudit{},
		order:    &fakeOrder{order: billingapi.Order{ID: "order-1", Status: "paid"}},
		upstream: &fakeUpstream{},
	}
	svc, err := New(Deps{
		Store: store, Decision: fx.decision, Salvage: fx.salvage, Audit: fx.audit,
		Order: fx.order, UpstreamQuery: fx.upstream,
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
	if len(fx.decision.restore) != 1 || fx.decision.restore[0].amount != 500 ||
		fx.decision.restore[0].orderID != "order-1" || fx.decision.restore[0].reference == "" {
		t.Fatalf("restore calls=%+v", fx.decision.restore)
	}
	if len(fx.decision.waive) != 0 {
		t.Fatalf("waive should not be called: %+v", fx.decision.waive)
	}
	if len(fx.salvage.calls) != 1 || fx.salvage.calls[0].OwnerUserID != "user-1" ||
		fx.salvage.calls[0].ReferenceKey == "" || fx.salvage.calls[0].Kind != "image" {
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
	if len(fx.salvage.calls) != 1 || fx.salvage.calls[0].Kind != "image" {
		t.Fatalf("salvage calls=%+v", fx.salvage.calls)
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

const recoverURLFixture = "https://cdn.example.com/videos/clip.mp4?token=abc123&x=1#frag"

func urlRecoveryReq(taskID, sourceURL, decision, reason, key string, amount int64) api.MediaRecoverByURLRequest {
	return api.MediaRecoverByURLRequest{
		TaskID: taskID, SourceURL: sourceURL, Decision: decision,
		AmountMicrocredits: amount, Reason: reason, IdempotencyKey: key,
	}
}

func TestRecoverURL_RestoreChargePathSealsTaskWithResource(t *testing.T) {
	fx := newFixture()
	fx.store.tasks["task-1"] = videoTask("task-1", "user-1", "order-1")
	result, err := fx.svc.AdminRecoverMediaByURL(context.Background(), "admin-1", urlRecoveryReq(
		"task-1", recoverURLFixture, api.MediaRecoveryDecisionRestoreCharge, "recover by url", "key-1", 500))
	if err != nil {
		t.Fatalf("recover url err=%v", err)
	}
	if result.Status != "recovered" || result.OrderID != "order-1" || result.Replayed {
		t.Fatalf("result=%+v", result)
	}
	if result.Resource.ID != "asset-1" {
		t.Fatalf("resource=%+v", result.Resource)
	}
	if len(fx.decision.restore) != 1 || fx.decision.restore[0].amount != 500 ||
		fx.decision.restore[0].orderID != "order-1" || fx.decision.restore[0].reference == "" {
		t.Fatalf("restore calls=%+v", fx.decision.restore)
	}
	if len(fx.decision.waive) != 0 {
		t.Fatalf("waive should not be called: %+v", fx.decision.waive)
	}
	if len(fx.salvage.calls) != 1 || fx.salvage.calls[0].SourceURL != recoverURLFixture ||
		fx.salvage.calls[0].OwnerUserID != "user-1" || fx.salvage.calls[0].ReferenceKey == "" ||
		fx.salvage.calls[0].Kind != "video" {
		t.Fatalf("salvage calls=%+v", fx.salvage.calls)
	}
	if len(fx.store.completed) != 1 || fx.store.completed[0].taskID != "task-1" ||
		fx.store.completed[0].resource.ID != "asset-1" {
		t.Fatalf("completed=%+v", fx.store.completed)
	}
	if len(fx.audit.entries) != 1 {
		t.Fatalf("audit entries=%d", len(fx.audit.entries))
	}
	entry := fx.audit.entries[0]
	if entry.Action != api.AuditActionMediaRecoverURL || entry.TargetType != api.AuditTargetTypeTask ||
		entry.TargetID != "task-1" || entry.ActorUserID != "admin-1" || entry.Reason != "recover by url" {
		t.Fatalf("audit entry=%+v", entry)
	}
	if got := entry.Metadata[api.MetadataRecoverySourceURL]; got != "https://cdn.example.com/videos/clip.mp4" {
		t.Fatalf("redacted url=%q", got)
	}
	for _, leaked := range []string{"token=abc123", "#frag", "x=1"} {
		if strings.Contains(entry.Metadata[api.MetadataRecoverySourceURL], leaked) {
			t.Fatalf("audit url leaked %q: %q", leaked, entry.Metadata[api.MetadataRecoverySourceURL])
		}
	}
	if entry.Metadata[auditmodel.MetadataResult] != auditmodel.ResultSuccess ||
		entry.Metadata["decision"] != api.MediaRecoveryDecisionRestoreCharge {
		t.Fatalf("audit metadata=%+v", entry.Metadata)
	}
}

func TestRecoverURL_RedactURLStripsUserinfoQueryFragment(t *testing.T) {
	// The shared outbound redaction seam strips userinfo, query and fragment;
	// the audit ledger never sees credentials or the raw query string.
	got := outbound.RedactURL("https://admin:secret@cdn.example.com/videos/clip.mp4?token=abc123&x=1#frag")
	if got != "https://cdn.example.com/videos/clip.mp4" {
		t.Fatalf("redacted=%q", got)
	}
	for _, leaked := range []string{"admin:secret", "token=abc123", "#frag", "x=1"} {
		if strings.Contains(got, leaked) {
			t.Fatalf("redact leaked %q: %q", leaked, got)
		}
	}
}

func TestRecoverURL_WaivePathSealsTaskWithResource(t *testing.T) {
	fx := newFixture()
	fx.store.tasks["task-1"] = videoTask("task-1", "user-1", "order-1")
	result, err := fx.svc.AdminRecoverMediaByURL(context.Background(), "admin-1", urlRecoveryReq(
		"task-1", recoverURLFixture, api.MediaRecoveryDecisionWaive, "waive and seal", "key-1", 0))
	if err != nil {
		t.Fatalf("recover url err=%v", err)
	}
	if result.Status != "recovered" || result.Resource.ID != "asset-1" {
		t.Fatalf("result=%+v", result)
	}
	if len(fx.decision.waive) != 1 || len(fx.decision.restore) != 0 {
		t.Fatalf("decision calls waive=%d restore=%d", len(fx.decision.waive), len(fx.decision.restore))
	}
	if len(fx.salvage.calls) != 1 || fx.salvage.calls[0].Kind != "video" {
		t.Fatalf("salvage calls=%+v", fx.salvage.calls)
	}
	if len(fx.store.completed) != 1 {
		t.Fatalf("completed=%+v", fx.store.completed)
	}
}

func TestRecoverURL_IdempotentReplayRepeatsNothing(t *testing.T) {
	fx := newFixture()
	fx.store.tasks["task-1"] = videoTask("task-1", "user-1", "order-1")
	req := urlRecoveryReq("task-1", recoverURLFixture, api.MediaRecoveryDecisionWaive, "recover", "key-1", 0)
	if _, err := fx.svc.AdminRecoverMediaByURL(context.Background(), "admin-1", req); err != nil {
		t.Fatalf("first recover err=%v", err)
	}
	result, err := fx.svc.AdminRecoverMediaByURL(context.Background(), "admin-1", req)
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
	if len(fx.store.completed) != 1 {
		t.Fatalf("seal repeated: %d calls", len(fx.store.completed))
	}
	if len(fx.audit.entries) != 1 {
		t.Fatalf("audit repeated: %d entries", len(fx.audit.entries))
	}
}

func TestRecoverURL_IdempotencyConflictOnDifferentRequest(t *testing.T) {
	fx := newFixture()
	fx.store.tasks["task-1"] = videoTask("task-1", "user-1", "order-1")
	first := urlRecoveryReq("task-1", recoverURLFixture, api.MediaRecoveryDecisionWaive, "recover", "key-1", 0)
	if _, err := fx.svc.AdminRecoverMediaByURL(context.Background(), "admin-1", first); err != nil {
		t.Fatalf("first recover err=%v", err)
	}
	second := first
	second.SourceURL = "https://cdn.example.com/videos/other.mp4"
	if _, err := fx.svc.AdminRecoverMediaByURL(context.Background(), "admin-1", second); !errors.Is(err, api.ErrRecoveryIdempotencyConflict) {
		t.Fatalf("replay err=%v, want ErrRecoveryIdempotencyConflict", err)
	}
}

func TestRecoverURL_SucceededTaskReplaysWithoutWrite(t *testing.T) {
	fx := newFixture()
	fx.store.tasks["task-1"] = api.TaskSnapshot{
		ID: "task-1", UserID: "user-1", Type: "canvas_video",
		Execution: api.Execution{Status: "succeeded"}, Billing: api.Billing{OrderID: "order-1"},
	}
	result, err := fx.svc.AdminRecoverMediaByURL(context.Background(), "admin-1", urlRecoveryReq(
		"task-1", recoverURLFixture, api.MediaRecoveryDecisionWaive, "recover", "key-1", 0))
	if err != nil {
		t.Fatalf("succeeded replay err=%v", err)
	}
	if !result.Replayed || result.Status != "replayed" || result.OrderID != "order-1" {
		t.Fatalf("result=%+v", result)
	}
	if len(fx.decision.waive)+len(fx.decision.restore) != 0 || len(fx.salvage.calls) != 0 ||
		len(fx.store.completed) != 0 || len(fx.audit.entries) != 0 {
		t.Fatalf("succeeded replay wrote side effects: decision=%d salvage=%d seal=%d audit=%d",
			len(fx.decision.waive)+len(fx.decision.restore), len(fx.salvage.calls), len(fx.store.completed), len(fx.audit.entries))
	}
}

func TestRecoverURL_StateConflictForNonFailedTask(t *testing.T) {
	fx := newFixture()
	fx.store.tasks["task-1"] = api.TaskSnapshot{
		ID: "task-1", UserID: "user-1", Type: "canvas_video",
		Execution: api.Execution{Status: "running"}, Billing: api.Billing{OrderID: "order-1"},
	}
	_, err := fx.svc.AdminRecoverMediaByURL(context.Background(), "admin-1", urlRecoveryReq(
		"task-1", recoverURLFixture, api.MediaRecoveryDecisionWaive, "recover", "key-1", 0))
	if !errors.Is(err, api.ErrRecoveryStateConflict) {
		t.Fatalf("err=%v, want ErrRecoveryStateConflict", err)
	}
	if len(fx.decision.waive)+len(fx.decision.restore) != 0 || len(fx.salvage.calls) != 0 {
		t.Fatal("state conflict reached billing or salvage")
	}
	if len(fx.audit.entries) != 1 || fx.audit.entries[0].Metadata[auditmodel.MetadataResult] != auditmodel.ResultFailure {
		t.Fatalf("failure audit=%+v", fx.audit.entries)
	}
}

func TestRecoverURL_StateConflictForNonVideoFailedTask(t *testing.T) {
	fx := newFixture()
	fx.store.tasks["task-1"] = api.TaskSnapshot{
		ID: "task-1", UserID: "user-1", Type: "canvas_image",
		Execution: api.Execution{Status: "failed"}, Billing: api.Billing{OrderID: "order-1"},
	}
	_, err := fx.svc.AdminRecoverMediaByURL(context.Background(), "admin-1", urlRecoveryReq(
		"task-1", recoverURLFixture, api.MediaRecoveryDecisionWaive, "recover", "key-1", 0))
	if !errors.Is(err, api.ErrRecoveryStateConflict) {
		t.Fatalf("err=%v, want ErrRecoveryStateConflict", err)
	}
	if len(fx.decision.waive)+len(fx.decision.restore) != 0 || len(fx.salvage.calls) != 0 ||
		len(fx.store.completed) != 0 {
		t.Fatal("non-video failed task reached billing, salvage or seal")
	}
	if len(fx.audit.entries) != 1 || fx.audit.entries[0].Metadata[auditmodel.MetadataResult] != auditmodel.ResultFailure {
		t.Fatalf("failure audit=%+v", fx.audit.entries)
	}
}

func TestRecoverURL_StateConflictForCanceledVideoTask(t *testing.T) {
	fx := newFixture()
	fx.store.tasks["task-1"] = api.TaskSnapshot{
		ID: "task-1", UserID: "user-1", Type: "canvas_video",
		Execution: api.Execution{Status: "canceled"}, Billing: api.Billing{OrderID: "order-1"},
	}
	_, err := fx.svc.AdminRecoverMediaByURL(context.Background(), "admin-1", urlRecoveryReq(
		"task-1", recoverURLFixture, api.MediaRecoveryDecisionWaive, "recover", "key-1", 0))
	if !errors.Is(err, api.ErrRecoveryStateConflict) {
		t.Fatalf("err=%v, want ErrRecoveryStateConflict", err)
	}
	if len(fx.decision.waive)+len(fx.decision.restore) != 0 || len(fx.salvage.calls) != 0 ||
		len(fx.store.completed) != 0 {
		t.Fatal("canceled video task reached billing, salvage or seal")
	}
	if len(fx.audit.entries) != 1 || fx.audit.entries[0].Metadata[auditmodel.MetadataResult] != auditmodel.ResultFailure {
		t.Fatalf("failure audit=%+v", fx.audit.entries)
	}
}

func TestRecoverURL_AcceptsVideoPrefixedTaskType(t *testing.T) {
	fx := newFixture()
	fx.store.tasks["task-1"] = api.TaskSnapshot{
		ID: "task-1", UserID: "user-1", Type: " video_webm ",
		Execution: api.Execution{Status: "failed"}, Billing: api.Billing{OrderID: "order-1"},
	}
	result, err := fx.svc.AdminRecoverMediaByURL(context.Background(), "admin-1", urlRecoveryReq(
		"task-1", recoverURLFixture, api.MediaRecoveryDecisionWaive, "recover", "key-1", 0))
	if err != nil {
		t.Fatalf("recover url err=%v", err)
	}
	if result.Status != "recovered" || len(fx.salvage.calls) != 1 {
		t.Fatalf("result=%+v salvage=%+v", result, fx.salvage.calls)
	}
	if fx.salvage.calls[0].Kind != "video" {
		t.Fatalf("salvage kind=%q", fx.salvage.calls[0].Kind)
	}
}

func TestRecoverURL_InvalidURLsRejected(t *testing.T) {
	cases := []string{
		"ftp://example.com/clip.mp4",
		"https:///videos/clip.mp4",
		"example.com/clip.mp4",
		"https://",
	}
	for i, raw := range cases {
		fx := newFixture()
		_, err := fx.svc.AdminRecoverMediaByURL(context.Background(), "admin-1", urlRecoveryReq(
			"task-1", raw, api.MediaRecoveryDecisionWaive, "recover", fmt.Sprintf("k-%d", i), 0))
		if !errors.Is(err, api.ErrRecoveryInvalidRequest) {
			t.Fatalf("case %d err=%v, want ErrRecoveryInvalidRequest", i, err)
		}
		if len(fx.decision.waive)+len(fx.decision.restore) != 0 || len(fx.salvage.calls) != 0 {
			t.Fatalf("case %d reached billing or salvage", i)
		}
		if len(fx.audit.entries) != 1 || fx.audit.entries[0].Metadata[auditmodel.MetadataResult] != auditmodel.ResultFailure {
			t.Fatalf("case %d failure audit=%+v", i, fx.audit.entries)
		}
	}
}

func TestRecoverURL_SealConflictReturnsStateConflict(t *testing.T) {
	fx := newFixture()
	fx.store.tasks["task-1"] = videoTask("task-1", "user-1", "order-1")
	fx.store.completeMoved = false
	_, err := fx.svc.AdminRecoverMediaByURL(context.Background(), "admin-1", urlRecoveryReq(
		"task-1", recoverURLFixture, api.MediaRecoveryDecisionWaive, "recover", "key-1", 0))
	if !errors.Is(err, api.ErrRecoveryStateConflict) {
		t.Fatalf("err=%v, want ErrRecoveryStateConflict", err)
	}
	if len(fx.decision.waive) != 1 || len(fx.salvage.calls) != 1 {
		t.Fatalf("decision=%d salvage=%d, want both ran before seal conflict", len(fx.decision.waive), len(fx.salvage.calls))
	}
	if len(fx.audit.entries) != 1 || fx.audit.entries[0].Metadata[auditmodel.MetadataResult] != auditmodel.ResultFailure {
		t.Fatalf("failure audit=%+v", fx.audit.entries)
	}
}

func TestRecoverURL_MissingDependencyIsUnavailable(t *testing.T) {
	t.Run("salvage_port_nil", func(t *testing.T) {
		fx := newFixture()
		fx.store.tasks["task-1"] = videoTask("task-1", "user-1", "order-1")
		svc, err := New(Deps{
			Store: fx.store, Decision: fx.decision, Now: fx.svc.now, NewID: fx.svc.newID,
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = svc.AdminRecoverMediaByURL(context.Background(), "admin-1", urlRecoveryReq(
			"task-1", recoverURLFixture, api.MediaRecoveryDecisionWaive, "recover", "k-1", 0))
		if !errors.Is(err, api.ErrRecoveryUnavailable) {
			t.Fatalf("err=%v, want ErrRecoveryUnavailable", err)
		}
	})
	t.Run("decision_port_nil", func(t *testing.T) {
		store := &fakeStore{tasks: map[string]api.TaskSnapshot{"task-1": videoTask("task-1", "user-1", "order-1")},
			recovery: map[string]api.RecoveryRecord{}, completeMoved: true}
		svc, err := New(Deps{Store: store, Now: func() time.Time { return time.Now() }, NewID: func() (string, error) { return "x", nil }})
		if err != nil {
			t.Fatal(err)
		}
		_, err = svc.AdminRecoverMediaByURL(context.Background(), "admin-1", urlRecoveryReq(
			"task-1", recoverURLFixture, api.MediaRecoveryDecisionWaive, "recover", "k-1", 0))
		if !errors.Is(err, api.ErrRecoveryUnavailable) {
			t.Fatalf("err=%v, want ErrRecoveryUnavailable", err)
		}
	})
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

// --- query-upstream axis ---------------------------------------------------

func seedQueryUpstream(fx *fixture, taskID, orderStatus, providerReqID string) {
	fx.store.tasks[taskID] = videoTask(taskID, "user-1", "order-1")
	fx.store.executions[taskID] = api.ExecutionTask{
		TaskID: taskID, ChannelID: "ch-1", Model: "model-1", Protocol: "http",
		Capability: "video", Operation: "generate", TaskType: "canvas_video",
		ProviderRequestID: providerReqID, Status: "failed",
	}
	fx.order.order = billingapi.Order{ID: "order-1", Status: orderStatus}
}

func upstreamSuccess(mediaURL string) api.UpstreamQueryResult {
	return api.UpstreamQueryResult{
		Status: "succeeded", Stage: "done",
		Media: []api.UpstreamQueryMedia{{URL: mediaURL, Kind: "video"}},
	}
}

func queryUpstreamReq(taskID, decision, reason, key string, amount int64) api.MediaQueryUpstreamRequest {
	return api.MediaQueryUpstreamRequest{
		TaskID: taskID, Decision: decision, AmountMicrocredits: amount,
		Reason: reason, IdempotencyKey: key,
	}
}

func TestQueryUpstream_SuccessSealsTask(t *testing.T) {
	fx := newFixture()
	seedQueryUpstream(fx, "task-1", "paid", "req-1")
	fx.upstream.result = upstreamSuccess("https://cdn.example.com/videos/clip.mp4?token=abc")

	result, err := fx.svc.AdminQueryUpstreamTask(context.Background(), "admin-1", queryUpstreamReq("task-1", "", "recover", "key-1", 0))
	if err != nil {
		t.Fatalf("query upstream err=%v", err)
	}
	if !result.Recovered || result.TaskStatus != "succeeded" || result.UpstreamStatus != "succeeded" ||
		result.Replayed || result.Resource == nil || result.Resource.ID != "asset-1" || result.OrderID != "order-1" {
		t.Fatalf("result=%+v", result)
	}
	if len(fx.upstream.calls) != 1 {
		t.Fatalf("upstream calls=%d", len(fx.upstream.calls))
	}
	if fx.upstream.calls[0].ProviderRequestID != "req-1" || fx.upstream.calls[0].ChannelID != "ch-1" ||
		fx.upstream.calls[0].TaskType != "canvas_video" {
		t.Fatalf("upstream request=%+v", fx.upstream.calls[0])
	}
	if len(fx.decision.waive)+len(fx.decision.restore) != 0 {
		t.Fatal("non-refunded task reached billing decision")
	}
	if len(fx.salvage.calls) != 1 || fx.salvage.calls[0].Kind != "video" ||
		fx.salvage.calls[0].SourceURL != "https://cdn.example.com/videos/clip.mp4?token=abc" {
		t.Fatalf("salvage calls=%+v", fx.salvage.calls)
	}
	if len(fx.store.completed) != 1 || fx.store.completed[0].taskID != "task-1" {
		t.Fatalf("completed=%+v", fx.store.completed)
	}
	if len(fx.audit.entries) != 1 {
		t.Fatalf("audit entries=%d", len(fx.audit.entries))
	}
	entry := fx.audit.entries[0]
	if entry.Action != api.AuditActionMediaQueryUpstream || entry.TargetID != "task-1" || entry.ActorUserID != "admin-1" {
		t.Fatalf("audit entry=%+v", entry)
	}
	if entry.Metadata[auditmodel.MetadataResult] != auditmodel.ResultSuccess ||
		entry.Metadata[api.MetadataQueryUpstreamProviderStatus] != "succeeded" ||
		entry.Metadata[api.MetadataQueryUpstreamProviderRequestID] != "req-1" {
		t.Fatalf("audit metadata=%+v", entry.Metadata)
	}
}

func TestQueryUpstream_RefundedRestoreCharge(t *testing.T) {
	fx := newFixture()
	seedQueryUpstream(fx, "task-1", "refunded", "req-1")
	fx.upstream.result = upstreamSuccess("https://cdn.example.com/videos/clip.mp4")

	result, err := fx.svc.AdminQueryUpstreamTask(context.Background(), "admin-1",
		queryUpstreamReq("task-1", api.MediaRecoveryDecisionRestoreCharge, "recover", "key-1", 500))
	if err != nil {
		t.Fatalf("query upstream err=%v", err)
	}
	if !result.Recovered || result.Resource == nil {
		t.Fatalf("result=%+v", result)
	}
	if len(fx.decision.restore) != 1 || fx.decision.restore[0].amount != 500 ||
		fx.decision.restore[0].orderID != "order-1" || fx.decision.restore[0].reference == "" {
		t.Fatalf("restore calls=%+v", fx.decision.restore)
	}
	if len(fx.decision.waive) != 0 {
		t.Fatalf("waive should not run: %+v", fx.decision.waive)
	}
	if len(fx.salvage.calls) != 1 || len(fx.store.completed) != 1 {
		t.Fatalf("salvage=%d seal=%d", len(fx.salvage.calls), len(fx.store.completed))
	}
	entry := fx.audit.entries[0]
	if entry.Metadata["decision"] != api.MediaRecoveryDecisionRestoreCharge {
		t.Fatalf("audit decision=%+v", entry.Metadata)
	}
}

func TestQueryUpstream_RefundedWaive(t *testing.T) {
	fx := newFixture()
	seedQueryUpstream(fx, "task-1", "refunded", "req-1")
	fx.upstream.result = upstreamSuccess("https://cdn.example.com/videos/clip.mp4")

	result, err := fx.svc.AdminQueryUpstreamTask(context.Background(), "admin-1",
		queryUpstreamReq("task-1", api.MediaRecoveryDecisionWaive, "waive and seal", "key-1", 0))
	if err != nil {
		t.Fatalf("query upstream err=%v", err)
	}
	if !result.Recovered {
		t.Fatalf("result=%+v", result)
	}
	if len(fx.decision.waive) != 1 || len(fx.decision.restore) != 0 {
		t.Fatalf("decision waive=%d restore=%d", len(fx.decision.waive), len(fx.decision.restore))
	}
	if len(fx.salvage.calls) != 1 || len(fx.store.completed) != 1 {
		t.Fatalf("salvage=%d seal=%d", len(fx.salvage.calls), len(fx.store.completed))
	}
}

func TestQueryUpstream_ProcessingLeavesTaskAlone(t *testing.T) {
	fx := newFixture()
	seedQueryUpstream(fx, "task-1", "paid", "req-1")
	fx.upstream.result = api.UpstreamQueryResult{Status: "processing", Stage: "running"}

	result, err := fx.svc.AdminQueryUpstreamTask(context.Background(), "admin-1", queryUpstreamReq("task-1", "", "recover", "key-1", 0))
	if err != nil {
		t.Fatalf("processing err=%v", err)
	}
	if result.Recovered || result.TaskStatus != "failed" || result.UpstreamStatus != "processing" {
		t.Fatalf("result=%+v", result)
	}
	if len(fx.salvage.calls) != 0 || len(fx.decision.waive)+len(fx.decision.restore) != 0 || len(fx.store.completed) != 0 {
		t.Fatalf("processing wrote task/order: salvage=%d decision=%d seal=%d", len(fx.salvage.calls),
			len(fx.decision.waive)+len(fx.decision.restore), len(fx.store.completed))
	}
	if len(fx.audit.entries) != 1 || fx.audit.entries[0].Metadata[auditmodel.MetadataResult] != auditmodel.ResultFailure ||
		fx.audit.entries[0].Metadata[api.MetadataQueryUpstreamProviderStatus] != "processing" {
		t.Fatalf("processing audit=%+v", fx.audit.entries)
	}

	// A replay under the same failed record is a state conflict, not a second
	// upstream query.
	_, err = fx.svc.AdminQueryUpstreamTask(context.Background(), "admin-1", queryUpstreamReq("task-1", "", "recover", "key-1", 0))
	if !errors.Is(err, api.ErrRecoveryStateConflict) {
		t.Fatalf("failed replay err=%v, want ErrRecoveryStateConflict", err)
	}
	if len(fx.upstream.calls) != 1 {
		t.Fatalf("upstream re-queried: %d calls", len(fx.upstream.calls))
	}
}

func TestQueryUpstream_FailedUpstreamLeavesTaskAlone(t *testing.T) {
	for _, status := range []string{"failed", "cancelled"} {
		fx := newFixture()
		seedQueryUpstream(fx, "task-1", "paid", "req-1")
		fx.upstream.result = api.UpstreamQueryResult{Status: status, Stage: "done"}

		result, err := fx.svc.AdminQueryUpstreamTask(context.Background(), "admin-1", queryUpstreamReq("task-1", "", "recover", "key-1", 0))
		if err != nil {
			t.Fatalf("status %s err=%v", status, err)
		}
		if result.Recovered || result.TaskStatus != "failed" || result.UpstreamStatus != status {
			t.Fatalf("status %s result=%+v", status, result)
		}
		if len(fx.salvage.calls) != 0 || len(fx.store.completed) != 0 {
			t.Fatalf("status %s wrote salvage=%d seal=%d", status, len(fx.salvage.calls), len(fx.store.completed))
		}
	}
}

func TestQueryUpstream_StateConflictForNonFailedTask(t *testing.T) {
	fx := newFixture()
	seedQueryUpstream(fx, "task-1", "paid", "req-1")
	fx.store.tasks["task-1"] = api.TaskSnapshot{
		ID: "task-1", UserID: "user-1", Type: "canvas_video",
		Execution: api.Execution{Status: "running"}, Billing: api.Billing{OrderID: "order-1"},
	}
	_, err := fx.svc.AdminQueryUpstreamTask(context.Background(), "admin-1", queryUpstreamReq("task-1", "", "recover", "key-1", 0))
	if !errors.Is(err, api.ErrRecoveryStateConflict) {
		t.Fatalf("err=%v, want ErrRecoveryStateConflict", err)
	}
	if len(fx.upstream.calls) != 0 || len(fx.salvage.calls) != 0 {
		t.Fatal("non-failed task reached upstream or salvage")
	}
	if len(fx.audit.entries) != 1 || fx.audit.entries[0].Metadata[auditmodel.MetadataResult] != auditmodel.ResultFailure {
		t.Fatalf("failure audit=%+v", fx.audit.entries)
	}
}

func TestQueryUpstream_StateConflictForNonVideoFailedTask(t *testing.T) {
	fx := newFixture()
	seedQueryUpstream(fx, "task-1", "paid", "req-1")
	fx.store.tasks["task-1"] = api.TaskSnapshot{
		ID: "task-1", UserID: "user-1", Type: "canvas_image",
		Execution: api.Execution{Status: "failed"}, Billing: api.Billing{OrderID: "order-1"},
	}
	_, err := fx.svc.AdminQueryUpstreamTask(context.Background(), "admin-1", queryUpstreamReq("task-1", "", "recover", "key-1", 0))
	if !errors.Is(err, api.ErrRecoveryStateConflict) {
		t.Fatalf("err=%v, want ErrRecoveryStateConflict", err)
	}
	if len(fx.upstream.calls) != 0 || len(fx.salvage.calls) != 0 || len(fx.store.completed) != 0 {
		t.Fatal("non-video failed task reached upstream, salvage or seal")
	}
}

func TestQueryUpstream_StateConflictForCanceledTask(t *testing.T) {
	fx := newFixture()
	seedQueryUpstream(fx, "task-1", "paid", "req-1")
	fx.store.tasks["task-1"] = api.TaskSnapshot{
		ID: "task-1", UserID: "user-1", Type: "canvas_video",
		Execution: api.Execution{Status: "canceled"}, Billing: api.Billing{OrderID: "order-1"},
	}
	_, err := fx.svc.AdminQueryUpstreamTask(context.Background(), "admin-1", queryUpstreamReq("task-1", "", "recover", "key-1", 0))
	if !errors.Is(err, api.ErrRecoveryStateConflict) {
		t.Fatalf("err=%v, want ErrRecoveryStateConflict", err)
	}
	if len(fx.upstream.calls) != 0 || len(fx.salvage.calls) != 0 {
		t.Fatal("canceled task reached upstream or salvage")
	}
}

func TestQueryUpstream_IdempotentReplayRepeatsNothing(t *testing.T) {
	fx := newFixture()
	seedQueryUpstream(fx, "task-1", "paid", "req-1")
	fx.upstream.result = upstreamSuccess("https://cdn.example.com/videos/clip.mp4")
	req := queryUpstreamReq("task-1", "", "recover", "key-1", 0)
	if _, err := fx.svc.AdminQueryUpstreamTask(context.Background(), "admin-1", req); err != nil {
		t.Fatalf("first err=%v", err)
	}
	result, err := fx.svc.AdminQueryUpstreamTask(context.Background(), "admin-1", req)
	if err != nil {
		t.Fatalf("replay err=%v", err)
	}
	if !result.Replayed || !result.Recovered || result.Resource == nil {
		t.Fatalf("replayed result=%+v", result)
	}
	if len(fx.upstream.calls) != 1 || len(fx.salvage.calls) != 1 || len(fx.store.completed) != 1 {
		t.Fatalf("repeated: upstream=%d salvage=%d seal=%d", len(fx.upstream.calls), len(fx.salvage.calls), len(fx.store.completed))
	}
}

func TestQueryUpstream_FingerprintConflictOnDifferentRequest(t *testing.T) {
	fx := newFixture()
	seedQueryUpstream(fx, "task-1", "paid", "req-1")
	fx.upstream.result = upstreamSuccess("https://cdn.example.com/videos/clip.mp4")
	first := queryUpstreamReq("task-1", "", "recover", "key-1", 0)
	if _, err := fx.svc.AdminQueryUpstreamTask(context.Background(), "admin-1", first); err != nil {
		t.Fatalf("first err=%v", err)
	}
	second := queryUpstreamReq("task-1", "", "other reason", "key-1", 0)
	if _, err := fx.svc.AdminQueryUpstreamTask(context.Background(), "admin-1", second); !errors.Is(err, api.ErrRecoveryIdempotencyConflict) {
		t.Fatalf("replay err=%v, want ErrRecoveryIdempotencyConflict", err)
	}
}

func TestQueryUpstream_ClaimConflictBlocksSeal(t *testing.T) {
	fx := newFixture()
	seedQueryUpstream(fx, "task-1", "paid", "req-1")
	fx.upstream.result = upstreamSuccess("https://cdn.example.com/videos/clip.mp4")
	fx.store.claimMoved = false

	_, err := fx.svc.AdminQueryUpstreamTask(context.Background(), "admin-1", queryUpstreamReq("task-1", "", "recover", "key-1", 0))
	if !errors.Is(err, api.ErrRecoveryStateConflict) {
		t.Fatalf("err=%v, want ErrRecoveryStateConflict", err)
	}
	if len(fx.salvage.calls) != 0 || len(fx.store.completed) != 0 {
		t.Fatalf("claim conflict ran salvage=%d seal=%d", len(fx.salvage.calls), len(fx.store.completed))
	}
	if len(fx.store.released) != 0 {
		t.Fatalf("lease released though claim never held: %+v", fx.store.released)
	}
}

func TestQueryUpstream_MissingProviderRequestID(t *testing.T) {
	fx := newFixture()
	seedQueryUpstream(fx, "task-1", "paid", "")
	_, err := fx.svc.AdminQueryUpstreamTask(context.Background(), "admin-1", queryUpstreamReq("task-1", "", "recover", "key-1", 0))
	if !errors.Is(err, api.ErrRecoveryInvalidRequest) {
		t.Fatalf("err=%v, want ErrRecoveryInvalidRequest", err)
	}
	if len(fx.upstream.calls) != 0 {
		t.Fatal("missing provider request id reached upstream")
	}
}

func TestQueryUpstream_NilUpstreamPortIsUnavailable(t *testing.T) {
	fx := newFixture()
	seedQueryUpstream(fx, "task-1", "paid", "req-1")
	svc, err := New(Deps{
		Store: fx.store, Decision: fx.decision, Salvage: fx.salvage, Audit: fx.audit, Order: fx.order,
		Now: fx.svc.now, NewID: fx.svc.newID,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.AdminQueryUpstreamTask(context.Background(), "admin-1", queryUpstreamReq("task-1", "", "recover", "key-1", 0))
	if !errors.Is(err, api.ErrRecoveryUnavailable) {
		t.Fatalf("err=%v, want ErrRecoveryUnavailable", err)
	}
	if len(fx.audit.entries) != 1 || fx.audit.entries[0].Metadata[auditmodel.MetadataResult] != auditmodel.ResultFailure {
		t.Fatalf("failure audit=%+v", fx.audit.entries)
	}
}

func TestQueryUpstream_UpstreamErrorIsUnavailable(t *testing.T) {
	fx := newFixture()
	seedQueryUpstream(fx, "task-1", "paid", "req-1")
	fx.upstream.err = errors.New("provider boom")

	_, err := fx.svc.AdminQueryUpstreamTask(context.Background(), "admin-1", queryUpstreamReq("task-1", "", "recover", "key-1", 0))
	if !errors.Is(err, api.ErrRecoveryUnavailable) {
		t.Fatalf("err=%v, want ErrRecoveryUnavailable", err)
	}
	if len(fx.salvage.calls) != 0 || len(fx.decision.waive)+len(fx.decision.restore) != 0 || len(fx.store.completed) != 0 {
		t.Fatal("upstream error wrote salvage/decision/seal")
	}
	if len(fx.audit.entries) != 1 {
		t.Fatalf("failure audit=%+v", fx.audit.entries)
	}
}

func TestQueryUpstream_UpstreamNotFoundIsExplicitResult(t *testing.T) {
	fx := newFixture()
	seedQueryUpstream(fx, "task-1", "paid", "req-1")
	fx.upstream.err = fmt.Errorf("%w: gone", providerapi.ErrTaskNotFound)

	result, err := fx.svc.AdminQueryUpstreamTask(context.Background(), "admin-1", queryUpstreamReq("task-1", "", "recover", "key-1", 0))
	if err != nil {
		t.Fatalf("not_found err=%v", err)
	}
	if result.UpstreamStatus != "not_found" || result.TaskStatus != "failed" || result.Recovered ||
		result.Resource != nil || result.OrderID != "order-1" {
		t.Fatalf("result=%+v", result)
	}
	if fx.store.claimCalls != 0 || len(fx.store.completed) != 0 || len(fx.salvage.calls) != 0 ||
		len(fx.decision.waive)+len(fx.decision.restore) != 0 {
		t.Fatalf("not_found wrote claim=%d seal=%d salvage=%d decision=%d",
			fx.store.claimCalls, len(fx.store.completed), len(fx.salvage.calls),
			len(fx.decision.waive)+len(fx.decision.restore))
	}
	entry := fx.audit.entries[len(fx.audit.entries)-1]
	if entry.Metadata[api.MetadataQueryUpstreamProviderStatus] != "not_found" ||
		entry.Metadata[auditmodel.MetadataResult] != auditmodel.ResultFailure {
		t.Fatalf("audit=%+v", entry.Metadata)
	}
}

func TestQueryUpstream_NotFoundStatusIsExplicitResult(t *testing.T) {
	fx := newFixture()
	seedQueryUpstream(fx, "task-1", "paid", "req-1")
	fx.upstream.result = api.UpstreamQueryResult{Status: "not_found", Stage: "done"}

	result, err := fx.svc.AdminQueryUpstreamTask(context.Background(), "admin-1", queryUpstreamReq("task-1", "", "recover", "key-1", 0))
	if err != nil {
		t.Fatalf("not_found status err=%v", err)
	}
	if result.UpstreamStatus != "not_found" || result.TaskStatus != "failed" || result.Recovered ||
		result.Resource != nil || result.OrderID != "order-1" {
		t.Fatalf("result=%+v", result)
	}
	if fx.store.claimCalls != 0 || len(fx.store.completed) != 0 || len(fx.salvage.calls) != 0 ||
		len(fx.decision.waive)+len(fx.decision.restore) != 0 {
		t.Fatalf("not_found status wrote claim/seal/salvage/decision")
	}
	entry := fx.audit.entries[len(fx.audit.entries)-1]
	if entry.Metadata[api.MetadataQueryUpstreamProviderStatus] != "not_found" ||
		entry.Metadata[auditmodel.MetadataResult] != auditmodel.ResultFailure {
		t.Fatalf("audit=%+v", entry.Metadata)
	}
}

func TestNormalizeUpstreamStatusNotFound(t *testing.T) {
	for _, raw := range []string{"not_found", "Not Found", "not found"} {
		if got := normalizeUpstreamStatus(raw); got != "not_found" {
			t.Fatalf("normalize(%q)=%q", raw, got)
		}
	}
}

func TestQueryUpstream_SuccessWithoutMediaIsUnavailable(t *testing.T) {
	fx := newFixture()
	seedQueryUpstream(fx, "task-1", "paid", "req-1")
	fx.upstream.result = api.UpstreamQueryResult{Status: "succeeded", Stage: "done", Media: []api.UpstreamQueryMedia{{URL: ""}}}

	_, err := fx.svc.AdminQueryUpstreamTask(context.Background(), "admin-1", queryUpstreamReq("task-1", "", "recover", "key-1", 0))
	if !errors.Is(err, api.ErrRecoveryUnavailable) {
		t.Fatalf("err=%v, want ErrRecoveryUnavailable", err)
	}
	if len(fx.salvage.calls) != 0 || len(fx.store.completed) != 0 {
		t.Fatalf("no-media ran salvage=%d seal=%d", len(fx.salvage.calls), len(fx.store.completed))
	}
}

func TestQueryUpstream_SucceededTaskReplaysWithoutWrite(t *testing.T) {
	fx := newFixture()
	fx.store.tasks["task-1"] = api.TaskSnapshot{
		ID: "task-1", UserID: "user-1", Type: "canvas_video",
		Execution: api.Execution{Status: "succeeded"}, Billing: api.Billing{OrderID: "order-1"},
	}
	fx.store.executions["task-1"] = api.ExecutionTask{TaskID: "task-1", ProviderRequestID: "req-1", Status: "succeeded"}
	result, err := fx.svc.AdminQueryUpstreamTask(context.Background(), "admin-1", queryUpstreamReq("task-1", "", "recover", "key-1", 0))
	if err != nil {
		t.Fatalf("succeeded replay err=%v", err)
	}
	if !result.Replayed || !result.Recovered || result.UpstreamStatus != "succeeded" {
		t.Fatalf("result=%+v", result)
	}
	if len(fx.upstream.calls) != 0 || len(fx.salvage.calls) != 0 || len(fx.store.completed) != 0 || len(fx.audit.entries) != 0 {
		t.Fatalf("succeeded replay wrote: upstream=%d salvage=%d seal=%d audit=%d",
			len(fx.upstream.calls), len(fx.salvage.calls), len(fx.store.completed), len(fx.audit.entries))
	}
}

func TestQueryUpstream_NonRefundedRejectsDecision(t *testing.T) {
	fx := newFixture()
	seedQueryUpstream(fx, "task-1", "paid", "req-1")
	_, err := fx.svc.AdminQueryUpstreamTask(context.Background(), "admin-1",
		queryUpstreamReq("task-1", api.MediaRecoveryDecisionRestoreCharge, "recover", "key-1", 500))
	if !errors.Is(err, api.ErrRecoveryInvalidRequest) {
		t.Fatalf("err=%v, want ErrRecoveryInvalidRequest", err)
	}
	if len(fx.upstream.calls) != 0 || len(fx.salvage.calls) != 0 {
		t.Fatal("non-refunded decision reached upstream or salvage")
	}
}

func TestRecoveryErrorCode(t *testing.T) {
	cases := []struct {
		err  error
		code string
	}{
		{api.ErrFingerprintMismatch, api.RecoveryErrorCodeIdempotencyConflict},
		{api.ErrRecoveryIdempotencyConflict, api.RecoveryErrorCodeIdempotencyConflict},
		{api.ErrConflict, api.RecoveryErrorCodeStateConflict},
		{api.ErrRecoveryStateConflict, api.RecoveryErrorCodeStateConflict},
		{api.ErrNotFound, api.RecoveryErrorCodeNotFound},
		{api.ErrMediaRecoveryRefunded, api.RecoveryErrorCodeInvalid},
		{api.ErrRecoveryInvalidRequest, api.RecoveryErrorCodeInvalid},
		{api.ErrInvalid, api.RecoveryErrorCodeInvalid},
		{api.ErrRecoveryUnavailable, api.RecoveryErrorCodeUnavailable},
		{errors.New("boom"), api.RecoveryErrorCodeInternal},
	}
	for _, tc := range cases {
		if got := recoveryErrorCode(tc.err); got != tc.code {
			t.Fatalf("recoveryErrorCode(%v)=%q, want %q", tc.err, got, tc.code)
		}
	}
	// Wrapped errors resolve to the narrowest sentinel class.
	wrapped := fmt.Errorf("%w: more detail", api.ErrFingerprintMismatch)
	if got := recoveryErrorCode(wrapped); got != api.RecoveryErrorCodeIdempotencyConflict {
		t.Fatalf("wrapped fingerprint code=%q", got)
	}
}
