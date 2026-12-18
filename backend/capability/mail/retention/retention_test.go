package retention

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/mail/api"
	"bashart/backend/capability/mail/retention/internal"
)

type fakeLocker struct {
	held     bool
	acquires int
	releases int
	err      error
}

func (f *fakeLocker) TryAcquire(_ context.Context, _ string, _ time.Duration) (func() error, bool, error) {
	if f.err != nil {
		return nil, false, f.err
	}
	f.acquires++
	if f.held {
		return nil, false, nil
	}
	f.held = true
	return func() error {
		f.held = false
		f.releases++
		return nil
	}, true, nil
}

type fakeLogs struct {
	deleted int64
	before  time.Time
	calls   int
	err     error
}

func (f *fakeLogs) PurgeLogs(_ context.Context, before time.Time) (int64, error) {
	f.calls++
	f.before = before
	return f.deleted, f.err
}

// fakePorts is the one value that satisfies the single Ports interface: the lease
// and the log store, exactly as assembly joins the api.Lease and api.Store
// implementations.
type fakePorts struct {
	locker *fakeLocker
	logs   *fakeLogs
}

func (f *fakePorts) TryAcquire(ctx context.Context, key string, ttl time.Duration) (func() error, bool, error) {
	return f.locker.TryAcquire(ctx, key, ttl)
}

func (f *fakePorts) PurgeLogs(ctx context.Context, before time.Time) (int64, error) {
	return f.logs.PurgeLogs(ctx, before)
}

var now = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

func TestSweep_DeletesWithTheNinetyDayCutoff(t *testing.T) {
	locker := &fakeLocker{}
	logs := &fakeLogs{deleted: 3}
	job, err := New(Deps{Ports: &fakePorts{locker: locker, logs: logs}})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	swept, err := job.Sweep(context.Background(), now)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if swept.Skipped || swept.Deleted != 3 {
		t.Fatalf("swept = %+v", swept)
	}
	if want := now.Add(-90 * 24 * time.Hour); !logs.before.Equal(want) {
		t.Fatalf("cutoff = %s, want %s", logs.before, want)
	}
	if locker.releases != 1 {
		t.Fatalf("releases = %d", locker.releases)
	}
}

func TestSweep_SkipsWhenAnotherInstanceHoldsTheLease(t *testing.T) {
	locker := &fakeLocker{held: true}
	logs := &fakeLogs{deleted: 5}
	job, err := New(Deps{Ports: &fakePorts{locker: locker, logs: logs}})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	swept, err := job.Sweep(context.Background(), now)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if !swept.Skipped || swept.Deleted != 0 {
		t.Fatalf("swept = %+v", swept)
	}
	if logs.calls != 0 {
		t.Fatalf("purge ran without the lease (calls=%d)", logs.calls)
	}
}

func TestSweep_WrapsLeaseAndPurgeFailures(t *testing.T) {
	job, err := New(Deps{Ports: &fakePorts{locker: &fakeLocker{err: errors.New("redis down")}, logs: &fakeLogs{}}})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := job.Sweep(context.Background(), now); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("lease failure = %v", err)
	}

	job, err = New(Deps{Ports: &fakePorts{locker: &fakeLocker{}, logs: &fakeLogs{err: errors.New("db down")}}})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := job.Sweep(context.Background(), now); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("purge failure = %v", err)
	}
}

func TestNew_RequiresBothPorts(t *testing.T) {
	if _, err := New(Deps{}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("missing ports accepted: %v", err)
	}
}

func TestWindow_IsNinetyDays(t *testing.T) {
	if internal.Window != 90*24*time.Hour {
		t.Fatalf("window = %s", internal.Window)
	}
	if !internal.Cutoff(now).Equal(now.Add(-internal.Window)) {
		t.Fatal("cutoff does not use the window")
	}
	if internal.LeaseKey == "" || internal.LeaseTTL <= 0 {
		t.Fatal("lease constants are unset")
	}
}