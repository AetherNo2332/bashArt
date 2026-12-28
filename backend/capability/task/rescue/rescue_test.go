package rescue

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	assetsapi "bashart/backend/capability/assets/api"
	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/task/api"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

type rescueStoreFake struct {
	facts         api.RescueFacts
	found         bool
	checkpoint    string
	completeErr   error
	saveErr       error
	moved         bool
	completeTask  string
	completeActor string
	completeRes   api.TaskResource
	thenCalled    bool
	savedCalls    int
}

func (s *rescueStoreFake) LoadRescueFacts(_ context.Context, _, _ string) (api.RescueFacts, bool, error) {
	return s.facts, s.found, nil
}

func (s *rescueStoreFake) SaveRescueCheckpoint(_ context.Context, _, _, checkpointJSON string, _ time.Time) error {
	s.savedCalls++
	s.checkpoint = checkpointJSON
	return s.saveErr
}

func (s *rescueStoreFake) CompleteRecovered(_ context.Context, taskID, actor string, resource api.TaskResource, _ time.Time, then func(tx.Tx) error) (bool, error) {
	s.completeTask, s.completeActor, s.completeRes = taskID, actor, resource
	if then != nil {
		s.thenCalled = true
		if err := then(memoryTx{}); err != nil {
			return false, err
		}
	}
	return s.moved, s.completeErr
}

type memoryTx struct{}

func (memoryTx) Exec(context.Context, string, ...any) (int64, error) { return 0, nil }
func (memoryTx) Query(context.Context, string, ...any) (tx.Rows, error) {
	return nil, nil
}

type billingFake struct {
	order billingapi.Order
	err   error
}

func (b *billingFake) Order(_ context.Context, orderID string) (billingapi.Order, error) {
	return b.order, b.err
}

type salvageFake struct {
	calls []api.TaskSalvageRequest
	res   api.SalvageResult
	err   error
}

func (s *salvageFake) Salvage(_ context.Context, req api.TaskSalvageRequest) (api.SalvageResult, error) {
	s.calls = append(s.calls, req)
	return s.res, s.err
}

type authorizerFake struct {
	deny         bool
	err          error
	lastTarget   api.Target
	lastConsumer string
	lastCap      string
}

func (a *authorizerFake) AuthorizeCancel(_ context.Context, _ api.Principal, target api.Target, consumerKind, capability string) error {
	a.lastTarget, a.lastConsumer, a.lastCap = target, consumerKind, capability
	if a.deny {
		return api.ErrDenied
	}
	return a.err
}

type auditFake struct {
	entries []auditmodel.Entry
}

func (a *auditFake) AppendTx(_ context.Context, _ tx.Tx, entry auditmodel.Entry) error {
	a.entries = append(a.entries, entry)
	return nil
}

func (a *auditFake) Append(_ context.Context, entry auditmodel.Entry) error {
	a.entries = append(a.entries, entry)
	return nil
}

func eligibleFacts() api.RescueFacts {
	return api.RescueFacts{
		Status:              "failed",
		OrderID:             "order-1",
		TargetKind:         "canvas",
		TargetID:           "canvas-1",
		ConsumerKind:       "workbench",
		ProviderSucceeded:   true,
		ResultPersistFailed: true,
		Resources: []api.TaskResource{
			{ID: "asset-1", Kind: "image", Role: "output", Name: "canvas.png"},
		},
	}
}

func user() api.Principal {
	return api.Principal{UserID: "user-1", OwnerKind: "user"}
}

func newTestRescue(t *testing.T, store *rescueStoreFake, order billingapi.Order, salvage *salvageFake, authorizer *authorizerFake, audit *auditFake, now time.Time) (*T, *billingFake, *salvageFake, *authorizerFake) {
	t.Helper()
	billingFake := &billingFake{order: order}
	auth := authorizerFake{}
	if authorizer != nil {
		auth = *authorizer
	}
	auditSink := audit
	if auditSink == nil {
		auditSink = &auditFake{}
	}
	svc, err := New(Deps{
		Store: store, Billing: billingFake, Salvage: salvage,
		Authorizer: &auth, Audit: auditSink, Now: func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return svc, billingFake, salvage, &auth
}

func TestRescue_SealSuccess(t *testing.T) {
	store := &rescueStoreFake{facts: eligibleFacts(), found: true, moved: true}
	salvage := &salvageFake{res: api.SalvageResult{Resource: assetsapi.Resource{ID: "asset-1", Kind: "image"}}}
	audit := &auditFake{}
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	svc, _, salvageFake, _ := newTestRescue(t, store, billingapi.Order{ID: "order-1", UserID: "user-1", Status: "settled"}, salvage, nil, audit, now)

	result, err := svc.Rescue(context.Background(), user(), "task-1")
	if err != nil {
		t.Fatalf("Rescue: %v", err)
	}
	if result.Status != "recovered" || result.Replayed {
		t.Fatalf("result = %+v", result)
	}
	if result.Resource == nil || result.Resource.ID != "asset-1" || result.Resource.Kind != "image" {
		t.Fatalf("resource = %+v", result.Resource)
	}
	if len(salvageFake.calls) != 1 {
		t.Fatalf("salvage calls = %d", len(salvageFake.calls))
	}
	req := salvageFake.calls[0]
	if req.ResourceID != "asset-1" || req.Kind != "image" || req.OwnerUserID != "user-1" || req.ReferenceKey != "rescue:task-1" {
		t.Fatalf("salvage request = %+v", req)
	}
	if !store.thenCalled || store.completeTask != "task-1" || store.completeActor != "user-1" {
		t.Fatalf("completeRecovered = %+v", store)
	}
	if store.savedCalls != 1 {
		t.Fatalf("checkpoint saves = %d", store.savedCalls)
	}
	var checkpoint rescueCheckpoint
	if err := json.Unmarshal([]byte(store.checkpoint), &checkpoint); err != nil {
		t.Fatalf("checkpoint decode: %v", err)
	}
	if checkpoint.ManualAttempts != 1 {
		t.Fatalf("manual attempts = %d", checkpoint.ManualAttempts)
	}
	if len(audit.entries) != 1 || audit.entries[0].Action != api.AuditActionMediaRescue {
		t.Fatalf("audit entries = %+v", audit.entries)
	}
}

func TestRescue_SucceededReplay(t *testing.T) {
	facts := eligibleFacts()
	facts.Status = "succeeded"
	store := &rescueStoreFake{facts: facts, found: true, moved: true}
	salvage := &salvageFake{}
	svc, _, salvageFake, _ := newTestRescue(t, store, billingapi.Order{ID: "order-1", UserID: "user-1", Status: "settled"}, salvage, nil, nil, time.Now())

	result, err := svc.Rescue(context.Background(), user(), "task-1")
	if err != nil {
		t.Fatalf("Rescue: %v", err)
	}
	if !result.Replayed || result.Status != "replayed" {
		t.Fatalf("result = %+v", result)
	}
	if len(salvageFake.calls) != 0 || store.thenCalled || store.savedCalls != 0 {
		t.Fatalf("replay must not salvage/seal/write: salvage=%d seal=%v saves=%d", len(salvageFake.calls), store.thenCalled, store.savedCalls)
	}
}

func TestRescue_StateConflicts(t *testing.T) {
	cases := map[string]api.RescueFacts{
		"running":  func() api.RescueFacts { f := eligibleFacts(); f.Status = "running"; return f }(),
		"canceled": func() api.RescueFacts { f := eligibleFacts(); f.Status = "canceled"; return f }(),
		"no media": func() api.RescueFacts { f := eligibleFacts(); f.Resources = nil; return f }(),
		"not provider succeeded": func() api.RescueFacts { f := eligibleFacts(); f.ProviderSucceeded = false; return f }(),
		"persist ok": func() api.RescueFacts { f := eligibleFacts(); f.ResultPersistFailed = false; return f }(),
	}
	for name, facts := range cases {
		t.Run(name, func(t *testing.T) {
			store := &rescueStoreFake{facts: facts, found: true}
			svc, _, _, _ := newTestRescue(t, store, billingapi.Order{ID: "order-1", UserID: "user-1", Status: "settled"}, &salvageFake{}, nil, nil, time.Now())
			_, err := svc.Rescue(context.Background(), user(), "task-1")
			if !errors.Is(err, api.ErrRecoveryStateConflict) {
				t.Fatalf("err = %v, want ErrRecoveryStateConflict", err)
			}
		})
	}
}

func TestRescue_RefundedOrderRefused(t *testing.T) {
	store := &rescueStoreFake{facts: eligibleFacts(), found: true}
	svc, _, _, _ := newTestRescue(t, store, billingapi.Order{ID: "order-1", UserID: "user-1", Status: "refunded"}, &salvageFake{}, nil, nil, time.Now())
	_, err := svc.Rescue(context.Background(), user(), "task-1")
	if !errors.Is(err, api.ErrMediaRecoveryRefunded) {
		t.Fatalf("err = %v, want ErrMediaRecoveryRefunded", err)
	}
}

func TestRescue_OrderMismatch(t *testing.T) {
	store := &rescueStoreFake{facts: eligibleFacts(), found: true}
	svc, _, _, _ := newTestRescue(t, store, billingapi.Order{ID: "order-1", UserID: "user-2", Status: "settled"}, &salvageFake{}, nil, nil, time.Now())
	_, err := svc.Rescue(context.Background(), user(), "task-1")
	if !errors.Is(err, api.ErrConflict) {
		t.Fatalf("err = %v, want ErrConflict", err)
	}
}

func TestRescue_NotFound(t *testing.T) {
	store := &rescueStoreFake{found: false}
	svc, _, _, _ := newTestRescue(t, store, billingapi.Order{}, &salvageFake{}, nil, nil, time.Now())
	_, err := svc.Rescue(context.Background(), user(), "task-1")
	if !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestRescue_Denied(t *testing.T) {
	store := &rescueStoreFake{facts: eligibleFacts(), found: true}
	svc, _, _, auth := newTestRescue(t, store, billingapi.Order{ID: "order-1", UserID: "user-1", Status: "settled"}, &salvageFake{}, &authorizerFake{deny: true}, nil, time.Now())
	_, err := svc.Rescue(context.Background(), user(), "task-1")
	if !errors.Is(err, api.ErrDenied) {
		t.Fatalf("err = %v, want ErrDenied", err)
	}
	if auth.lastCap != "write" {
		t.Fatalf("capability = %q", auth.lastCap)
	}
}

func TestRescue_AttemptsExhausted(t *testing.T) {
	facts := eligibleFacts()
	facts.CheckpointJSON = `{"manual_attempts":3,"last_manual_at":"2026-12-28T09:00:00Z"}`
	store := &rescueStoreFake{facts: facts, found: true}
	svc, _, _, _ := newTestRescue(t, store, billingapi.Order{ID: "order-1", UserID: "user-1", Status: "settled"}, &salvageFake{}, nil, nil, time.Now())
	_, err := svc.Rescue(context.Background(), user(), "task-1")
	if !errors.Is(err, api.ErrConflict) {
		t.Fatalf("err = %v, want ErrConflict", err)
	}
}

func TestRescue_IntervalTooSoon(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 30, 0, time.UTC)
	facts := eligibleFacts()
	facts.CheckpointJSON = `{"manual_attempts":1,"last_manual_at":"2026-12-28T10:00:00Z"}`
	store := &rescueStoreFake{facts: facts, found: true}
	svc, _, _, _ := newTestRescue(t, store, billingapi.Order{ID: "order-1", UserID: "user-1", Status: "settled"}, &salvageFake{}, nil, nil, now)
	_, err := svc.Rescue(context.Background(), user(), "task-1")
	if !errors.Is(err, api.ErrConflict) {
		t.Fatalf("err = %v, want ErrConflict", err)
	}
}

func TestRescue_IntervalAfterOneMinute(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 1, 0, 0, time.UTC)
	facts := eligibleFacts()
	facts.CheckpointJSON = `{"manual_attempts":1,"last_manual_at":"2026-12-28T10:00:00Z"}`
	store := &rescueStoreFake{facts: facts, found: true, moved: true}
	salvage := &salvageFake{}
	svc, _, _, _ := newTestRescue(t, store, billingapi.Order{ID: "order-1", UserID: "user-1", Status: "settled"}, salvage, nil, nil, now)

	result, err := svc.Rescue(context.Background(), user(), "task-1")
	if err != nil {
		t.Fatalf("Rescue: %v", err)
	}
	if !result.Replayed && store.savedCalls != 1 {
		t.Fatalf("checkpoint saves = %d", store.savedCalls)
	}
}

func TestRescue_InvalidPrincipal(t *testing.T) {
	store := &rescueStoreFake{facts: eligibleFacts(), found: true}
	svc, _, _, _ := newTestRescue(t, store, billingapi.Order{}, &salvageFake{}, nil, nil, time.Now())
	for _, principal := range []api.Principal{{}, {UserID: "", OwnerKind: "user"}, {UserID: "user-1", OwnerKind: "agent"}} {
		if _, err := svc.Rescue(context.Background(), principal, "task-1"); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("principal %+v err = %v", principal, err)
		}
	}
}
