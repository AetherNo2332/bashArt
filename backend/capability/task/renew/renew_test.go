package renew

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/task/api"
)

type fakeStore struct {
	calls   int
	lastID  string
	lastWk  string
	lastEp  int64
	lastNow time.Time
	lastExt time.Duration
	lease   api.Lease
	err     error
}

func (s *fakeStore) RenewLease(_ context.Context, taskID, workerID string, epoch int64, now time.Time, extend time.Duration) (api.Lease, error) {
	s.calls++
	s.lastID, s.lastWk, s.lastEp, s.lastNow, s.lastExt = taskID, workerID, epoch, now, extend
	return s.lease, s.err
}

func fixture() (*T, *fakeStore, time.Time) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	store := &fakeStore{lease: api.Lease{TaskID: "task-1", WorkerID: "worker-1", Epoch: 4,
		ExpiresAt: now.Add(time.Minute)}}
	svc, err := New(Deps{Store: store, Now: func() time.Time { return now }})
	if err != nil {
		panic(err)
	}
	return svc, store, now
}

func TestRenew_ValidatesShapeBeforeStore(t *testing.T) {
	svc, store, _ := fixture()
	if _, err := svc.Renew(context.Background(), api.Lease{}, time.Minute); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("empty lease err=%v", err)
	}
	good := api.Lease{TaskID: "task-1", WorkerID: "worker-1", Epoch: 4}
	if _, err := svc.Renew(context.Background(), good, 0); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("zero extension err=%v", err)
	}
	badEpoch := good
	badEpoch.Epoch = 0
	if _, err := svc.Renew(context.Background(), badEpoch, time.Minute); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("zero epoch err=%v", err)
	}
	if store.calls != 0 {
		t.Fatalf("invalid renew reached store %d times", store.calls)
	}
}

func TestRenew_PassesOriginalHolderAndEpochAndSurfacesStoreError(t *testing.T) {
	svc, store, now := fixture()
	good := api.Lease{TaskID: "task-1", WorkerID: "worker-1", Epoch: 4}
	renewed, err := svc.Renew(context.Background(), good, 90*time.Second)
	if err != nil || renewed.TaskID != "task-1" || renewed.WorkerID != "worker-1" {
		t.Fatalf("renewed=%+v err=%v", renewed, err)
	}
	if store.calls != 1 || store.lastID != "task-1" || store.lastWk != "worker-1" ||
		store.lastEp != 4 || !store.lastNow.Equal(now) || store.lastExt != 90*time.Second {
		t.Fatalf("store call = %+v", store)
	}
	store.err = api.ErrLeaseLost
	if _, err := svc.Renew(context.Background(), good, time.Minute); !errors.Is(err, api.ErrLeaseLost) {
		t.Fatalf("lease lost err=%v", err)
	}
}
