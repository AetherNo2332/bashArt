package retry

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/task/api"
)

type fakeStore struct {
	max        int64
	set, media bool
	orderID    string
	found      bool
	err        error
}

func (s *fakeStore) LoadRetry(context.Context, string, string) (int64, bool, bool, string, bool, error) {
	return s.max, s.set, s.media, s.orderID, s.found, s.err
}

type fakeBilling struct {
	order api.Order
	err   error
}

func (b *fakeBilling) Order(context.Context, string) (api.Order, error) {
	return b.order, b.err
}

func retryFixture() (*T, *fakeStore, *fakeBilling) {
	store := &fakeStore{max: 1000, set: true, orderID: "order-1", found: true}
	billing := &fakeBilling{order: api.Order{ID: "order-1", UserID: "user-1", Status: "reserved",
		ReservedMicrocredits: 1000, ChargeLimitSet: true, ChargeLimitMicrocredits: 1000}}
	svc, err := New(Deps{Store: store, Billing: billing})
	if err != nil {
		panic(err)
	}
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
