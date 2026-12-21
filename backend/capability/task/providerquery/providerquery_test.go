package providerquery

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/task/api"
)

type fakeStore struct {
	snapshot  api.TaskSnapshot
	err       error
	calls     int
	lastTask  string
	lastCalls int
}

func (s *fakeStore) ReadTask(_ context.Context, taskID string) (api.TaskSnapshot, error) {
	s.calls++
	s.lastTask = taskID
	if s.err != nil {
		return api.TaskSnapshot{}, s.err
	}
	return s.snapshot, nil
}

func fixture() (*T, *fakeStore) {
	store := &fakeStore{snapshot: api.TaskSnapshot{
		ID: "task-1", UserID: "user-1",
		Execution: api.Execution{
			Status: "running", Stage: "provider_accepted", Attempts: 2,
			ProviderRequestID: "prov-1", ProviderCancelStatus: "requested",
			CancelRequested: true, CancelReason: "owner changed mind", Error: "poll failed once",
			CancelRequestedAt: time.Date(2026, 12, 21, 2, 0, 0, 0, time.UTC),
		},
		UpdatedAt:   time.Date(2026, 12, 21, 2, 1, 0, 0, time.UTC),
		CompletedAt: time.Date(2026, 12, 21, 2, 2, 0, 0, time.UTC),
	}}
	svc, err := New(Deps{Store: store})
	if err != nil {
		panic(err)
	}
	return svc, store
}

func owner() api.Principal {
	return api.Principal{UserID: "user-1", OwnerKind: "user"}
}

// TestQuery_ProjectsDurableSnapshotFacts proves the provider view is the
// existing snapshot projection: recorded provider facts, no billing join, no
// write port and no upstream dependency.
func TestQuery_ProjectsDurableSnapshotFacts(t *testing.T) {
	svc, store := fixture()
	got, err := svc.Query(context.Background(), owner(), " task-1 ")
	if err != nil {
		t.Fatal(err)
	}
	if store.calls != 1 || store.lastTask != "task-1" {
		t.Fatalf("store calls = %d task=%q", store.calls, store.lastTask)
	}
	if got.TaskID != "task-1" || got.Source != api.ProviderQuerySourceLocal ||
		got.Status != "running" || got.Stage != "provider_accepted" || got.Attempts != 2 ||
		got.ProviderRequestID != "prov-1" || got.ProviderCancelStatus != "requested" ||
		!got.CancelRequested || got.CancelReason != "owner changed mind" || got.Error != "poll failed once" {
		t.Fatalf("provider query = %+v", got)
	}
	if !got.UpdatedAt.Equal(time.Date(2026, 12, 21, 2, 1, 0, 0, time.UTC)) ||
		!got.CompletedAt.Equal(time.Date(2026, 12, 21, 2, 2, 0, 0, time.UTC)) ||
		!got.CancelRequestedAt.Equal(time.Date(2026, 12, 21, 2, 0, 0, 0, time.UTC)) {
		t.Fatalf("provider query timestamps = %+v", got)
	}
}

func TestQuery_OwnerIsolationAndErrors(t *testing.T) {
	svc, store := fixture()
	if _, err := svc.Query(context.Background(), api.Principal{UserID: "user-2", OwnerKind: "user"}, "task-1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign task err = %v, want ErrNotFound", err)
	}
	store.err = api.ErrNotFound
	if _, err := svc.Query(context.Background(), owner(), "missing"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing task err = %v, want ErrNotFound", err)
	}
	boom := errors.New("snapshot store down")
	store.err = boom
	if _, err := svc.Query(context.Background(), owner(), "task-1"); !errors.Is(err, boom) {
		t.Fatalf("store error = %v, want wrapped boom", err)
	}
}

func TestQuery_InvalidInputFailsClosedBeforeStore(t *testing.T) {
	svc, store := fixture()
	cases := []struct {
		name      string
		principal api.Principal
		taskID    string
	}{
		{"blank_principal", api.Principal{}, "task-1"},
		{"non_user_principal", api.Principal{UserID: "user-1", OwnerKind: "org"}, "task-1"},
		{"blank_task", owner(), "  "},
	}
	for _, tc := range cases {
		if _, err := svc.Query(context.Background(), tc.principal, tc.taskID); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("%s err = %v, want ErrInvalid", tc.name, err)
		}
	}
	if store.calls != 0 {
		t.Fatalf("invalid input reached store %d times", store.calls)
	}
}

func TestNew_RequiresStore(t *testing.T) {
	if _, err := New(Deps{}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("New without store err = %v, want ErrInvalid", err)
	}
}
