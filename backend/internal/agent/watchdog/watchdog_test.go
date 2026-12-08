package watchdog

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeSweeper struct {
	retired   atomic.Int64
	recovered atomic.Int64
	stalled   atomic.Int64
	unclaimed atomic.Int64
	settled   atomic.Int64
	cleaned   atomic.Int64
	tick      chan struct{}
	fail      bool
}

func newFakeSweeper() *fakeSweeper { return &fakeSweeper{tick: make(chan struct{}, 8)} }

func (f *fakeSweeper) signal() {
	select {
	case f.tick <- struct{}{}:
	default:
	}
}

func (f *fakeSweeper) err() error {
	if f.fail {
		return errors.New("sweep failed")
	}
	return nil
}

func (f *fakeSweeper) SweepRetiredSubagentRuns(context.Context) (int, error) {
	f.retired.Add(1)
	f.signal()
	return 0, f.err()
}
func (f *fakeSweeper) SweepWorkerRecoveries() (int, error) { f.recovered.Add(1); return 0, f.err() }
func (f *fakeSweeper) SweepStalledRuns() (int, error)      { f.stalled.Add(1); return 1, f.err() }
func (f *fakeSweeper) SweepUnclaimedRuns() (int, error)    { f.unclaimed.Add(1); return 1, f.err() }
func (f *fakeSweeper) SettleGenerations() (int, error)     { f.settled.Add(1); return 1, f.err() }
func (f *fakeSweeper) DrainCleanups() (int, error)         { f.cleaned.Add(1); return 1, f.err() }

func TestWatchdogLoopSweepsAndStops(t *testing.T) {
	sweeper := newFakeSweeper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		Loop{Sweeper: sweeper, Interval: time.Millisecond}.Run(ctx)
		close(done)
	}()
	select {
	case <-sweeper.tick:
	case <-time.After(2 * time.Second):
		t.Fatal("watchdog did not sweep")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("watchdog did not stop after cancel")
	}
	if sweeper.recovered.Load() == 0 || sweeper.stalled.Load() == 0 || sweeper.unclaimed.Load() == 0 ||
		sweeper.settled.Load() == 0 || sweeper.cleaned.Load() == 0 {
		t.Fatal("watchdog skipped a sweep stage")
	}
}

func TestWatchdogLoopSkipsWhileDraining(t *testing.T) {
	sweeper := newFakeSweeper()
	var draining atomic.Bool
	draining.Store(true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go Loop{Sweeper: sweeper, Interval: time.Millisecond, Draining: draining.Load}.Run(ctx)
	time.Sleep(30 * time.Millisecond)
	if sweeper.retired.Load() != 0 {
		t.Fatal("draining watchdog swept")
	}
	draining.Store(false)
	select {
	case <-sweeper.tick:
	case <-time.After(2 * time.Second):
		t.Fatal("watchdog did not resume after draining")
	}
}

func TestWatchdogLoopLogsFailures(t *testing.T) {
	sweeper := newFakeSweeper()
	sweeper.fail = true
	var mu sync.Mutex
	var logs []string
	loop := Loop{Sweeper: sweeper, Logf: func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		logs = append(logs, format)
	}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	loop.Run(ctx)
	if len(logs) != 0 {
		t.Fatalf("cancelled watchdog logged %v", logs)
	}
	loop.Run(drainContext(t))
	mu.Lock()
	defer mu.Unlock()
	if len(logs) != 6 {
		t.Fatalf("failure logs = %v", logs)
	}
}

func drainContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(5 * time.Millisecond)
		cancel()
	}()
	return ctx
}

func TestWatchdogLeaseUsable(t *testing.T) {
	now := time.Now()
	future, past := now.Add(time.Minute), now.Add(-time.Minute)
	if !LeaseUsable("worker:slot", &future, now) {
		t.Fatal("live lease rejected")
	}
	if !LeaseUsable("worker:slot", &now, now) {
		t.Fatal("lease expiring now rejected")
	}
	if LeaseUsable("", &future, now) || LeaseUsable("worker:slot", nil, now) || LeaseUsable("worker:slot", &past, now) {
		t.Fatal("unusable lease accepted")
	}
}
