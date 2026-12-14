package assembly

import (
	"context"
	"errors"
	"testing"
	"time"
)

type maintenanceAssetsSpy struct {
	deleteCalls int
	drainCalls  int
	owner       string
	limit       int
	deleteErr   error
	drainErr    error
}

func (s *maintenanceAssetsSpy) RetryDeletions(_ context.Context, owner string, limit int) (int, error) {
	s.deleteCalls++
	s.owner = owner
	s.limit = limit
	return 0, s.deleteErr
}

func (s *maintenanceAssetsSpy) DrainOffloads(_ context.Context, owner string, limit int) (int, error) {
	s.drainCalls++
	s.owner = owner
	s.limit = limit
	return 0, s.drainErr
}

type maintenanceLogsSpy struct {
	calls int
	now   time.Time
	err   error
}

func (s *maintenanceLogsSpy) Sweep(_ context.Context, now time.Time) (int64, bool, error) {
	s.calls++
	s.now = now
	return 0, false, s.err
}

func TestMaintenanceRunOnceRunsEveryDurableSweep(t *testing.T) {
	now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	assets := &maintenanceAssetsSpy{}
	logs := &maintenanceLogsSpy{}
	running := &MaintenanceRuntime{Deletions: assets, Offloads: assets, Logs: logs,
		Owner: "worker-a", Now: func() time.Time { return now }}

	if err := running.RunOnce(context.Background()); err != nil {
		t.Fatalf("run once: %v", err)
	}
	if assets.deleteCalls != 1 || assets.drainCalls != 1 || logs.calls != 1 {
		t.Fatalf("calls: delete=%d drain=%d logs=%d", assets.deleteCalls, assets.drainCalls, logs.calls)
	}
	if assets.owner != "worker-a" || assets.limit != 0 {
		t.Fatalf("asset sweeps owner=%q limit=%d", assets.owner, assets.limit)
	}
	if !logs.now.Equal(now) {
		t.Fatalf("retention now = %v, want %v", logs.now, now)
	}
}

func TestMaintenanceRunOnceKeepsGoingAfterAnError(t *testing.T) {
	assets := &maintenanceAssetsSpy{deleteErr: errors.New("delete store down"), drainErr: errors.New("offload store down")}
	logs := &maintenanceLogsSpy{err: errors.New("retention store down")}
	running := &MaintenanceRuntime{Deletions: assets, Offloads: assets, Logs: logs, Owner: "worker-a"}
	if err := running.RunOnce(context.Background()); err == nil {
		t.Fatal("errors were swallowed")
	}
	if assets.deleteCalls != 1 || assets.drainCalls != 1 || logs.calls != 1 {
		t.Fatalf("later jobs were skipped: delete=%d drain=%d logs=%d", assets.deleteCalls, assets.drainCalls, logs.calls)
	}
}
