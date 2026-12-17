package view

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/task/api"
)

type fakeStore struct {
	snapshot api.TaskSnapshot
	err      error
	inFlight []api.TaskSnapshot
}

func (s *fakeStore) ReadTask(context.Context, string) (api.TaskSnapshot, error) {
	return s.snapshot, s.err
}

func (s *fakeStore) ListInFlightByTarget(context.Context, string, string, string) ([]api.TaskSnapshot, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.inFlight, nil
}

type fakeBilling struct {
	order api.Order
	err   error
}

func (b *fakeBilling) Order(context.Context, string) (api.Order, error) {
	return b.order, b.err
}

func viewFixture() (*T, *fakeStore, *fakeBilling) {
	store := &fakeStore{snapshot: api.TaskSnapshot{
		ID: "task-1", UserID: "user-1", Execution: api.Execution{Status: "succeeded", Stage: "completed", Progress: 100},
		Billing:   api.Billing{OrderID: "order-1"},
		Resources: []api.Resource{{ID: "res-1", Kind: "image"}},
	}}
	billing := &fakeBilling{order: api.Order{ID: "order-1", UserID: "user-1", Status: "settled",
		ReservedMicrocredits: 1000, ActualMicrocredits: 900}}
	svc, err := New(Deps{Store: store, Billing: billing})
	if err != nil {
		panic(err)
	}
	return svc, store, billing
}

func TestSnapshot_JoinsBillingResourcesAndActions(t *testing.T) {
	svc, _, _ := viewFixture()
	snap, err := svc.Snapshot(context.Background(), api.Principal{UserID: "user-1", OwnerKind: "user"}, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Billing.Status != "settled" || snap.Billing.Amount != 1000 || snap.Billing.Charged != 900 ||
		snap.Billing.Refunded != 0 {
		t.Fatalf("billing snapshot = %+v", snap.Billing)
	}
	if len(snap.Resources) != 1 || len(snap.Actions) == 0 {
		t.Fatalf("snapshot missing resources/actions: %+v", snap)
	}
}

func TestSnapshot_OwnerIsolationAndMissingBillFailClosed(t *testing.T) {
	svc, store, billing := viewFixture()
	if _, err := svc.Snapshot(context.Background(), api.Principal{UserID: "user-2", OwnerKind: "user"}, "task-1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("cross-owner err=%v", err)
	}
	billing.err = errors.New("missing")
	if _, err := svc.Snapshot(context.Background(), api.Principal{UserID: "user-1", OwnerKind: "user"}, "task-1"); !errors.Is(err, api.ErrBillingUnavailable) {
		t.Fatalf("missing bill err=%v", err)
	}
	store.snapshot.Billing.OrderID = ""
	billing.err = nil
	if _, err := svc.Snapshot(context.Background(), api.Principal{UserID: "user-1", OwnerKind: "user"}, "task-1"); !errors.Is(err, api.ErrBillingUnavailable) {
		t.Fatalf("empty order id err=%v", err)
	}
}

func TestSnapshot_RefundedFailedMediaRecoveryCannotAutomaticallyRetry(t *testing.T) {
	svc, store, billing := viewFixture()
	store.snapshot.Execution.Status = "failed"
	billing.order.Status = "refunded"
	billing.order.RefundedMicrocredits = 1000
	snap, err := svc.Snapshot(context.Background(), api.Principal{UserID: "user-1", OwnerKind: "user"}, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range snap.Actions {
		if action.Name == "retry" {
			if action.Enabled {
				t.Fatal("refunded failed task advertised automatic retry")
			}
			return
		}
	}
	t.Fatal("failed snapshot has no retry action explaining the gate")
}

func TestInFlight_ReturnsOccupancyAndFailsClosed(t *testing.T) {
	svc, store, _ := viewFixture()
	principal := api.Principal{UserID: "user-1", OwnerKind: "user"}
	target := api.Target{Kind: "workbench", ID: "user-1"}
	store.inFlight = []api.TaskSnapshot{{ID: "task-running", Execution: api.Execution{Status: "running"}}}
	got, err := svc.InFlight(context.Background(), principal, target)
	if err != nil || len(got) != 1 || got[0].ID != "task-running" {
		t.Fatalf("occupied in-flight = %+v err=%v", got, err)
	}
	store.inFlight = nil
	got, err = svc.InFlight(context.Background(), principal, target)
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("clear in-flight = %+v err=%v, want non-nil empty", got, err)
	}
	store.err = errors.New("store unavailable")
	if _, err := svc.InFlight(context.Background(), principal, target); err == nil {
		t.Fatal("in-flight store error was treated as clear")
	}
	if _, err := svc.InFlight(context.Background(), principal, api.Target{}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("blank target err=%v", err)
	}
	if _, err := svc.InFlight(context.Background(), api.Principal{}, target); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("blank principal err=%v", err)
	}
}
