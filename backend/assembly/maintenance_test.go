package assembly

// Internal tests for the maintenance runtime core: scheduling order, failure
// isolation, lease exclusion, per-job timeout and the per-instance exponential
// backoff. The jobs here are narrow functions; the real sweeps over a migrated
// SQLite graph are covered in maintenance_jobs_test.go.

import (
	"context"
	"errors"
	goruntime "runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	billingapi "bashart/backend/capability/billing/api"
)

// maintenanceClock is the injected clock of the runtime tests.
type maintenanceClock struct {
	mu  sync.Mutex
	now time.Time
}

func newMaintenanceClock(now time.Time) *maintenanceClock {
	return &maintenanceClock{now: now}
}

func (c *maintenanceClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *maintenanceClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// maintenanceKV is the shared lease seam in memory. held simulates another
// instance owning a key; leaseErr simulates a Redis failure; leaseTTLs records
// the TTL every Lease call carried.
type maintenanceKV struct {
	mu         sync.Mutex
	held       map[string]bool
	leaseErr   map[string]error
	leaseCalls map[string]int
	leaseTTLs  map[string]time.Duration
	counts     map[string]int64
	values     map[string]string
}

func newMaintenanceKV() *maintenanceKV {
	return &maintenanceKV{
		held:       map[string]bool{},
		leaseErr:   map[string]error{},
		leaseCalls: map[string]int{},
		leaseTTLs:  map[string]time.Duration{},
		counts:     map[string]int64{},
		values:     map[string]string{},
	}
}

func (k *maintenanceKV) hold(key string)   { k.mu.Lock(); k.held[key] = true; k.mu.Unlock() }
func (k *maintenanceKV) unhold(key string) { k.mu.Lock(); delete(k.held, key); k.mu.Unlock() }

func (k *maintenanceKV) failLease(key string, err error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err == nil {
		delete(k.leaseErr, key)
		return
	}
	k.leaseErr[key] = err
}

func (k *maintenanceKV) leaseCallsFor(key string) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.leaseCalls[key]
}

func (k *maintenanceKV) ttlFor(key string) time.Duration {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.leaseTTLs[key]
}

func (k *maintenanceKV) isHeld(key string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.held[key]
}

func (k *maintenanceKV) Incr(_ context.Context, key string, delta int64, _ time.Duration) (int64, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.counts[key] += delta
	return k.counts[key], nil
}

func (k *maintenanceKV) Remember(_ context.Context, key string, _ time.Duration) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, ok := k.values[key]; ok {
		return false, nil
	}
	k.values[key] = "1"
	return true, nil
}

func (k *maintenanceKV) Lease(_ context.Context, key string, ttl time.Duration) (func() error, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.leaseCalls[key]++
	k.leaseTTLs[key] = ttl
	if err, ok := k.leaseErr[key]; ok {
		return nil, false, err
	}
	if k.held[key] {
		return nil, false, nil
	}
	k.held[key] = true
	return func() error {
		k.mu.Lock()
		defer k.mu.Unlock()
		delete(k.held, key)
		return nil
	}, true, nil
}

func (k *maintenanceKV) Get(_ context.Context, key string) (string, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	value, ok := k.values[key]
	return value, ok, nil
}

func (k *maintenanceKV) Put(_ context.Context, key, value string, _ time.Duration) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.values[key] = value
	return nil
}

func (k *maintenanceKV) Delete(_ context.Context, keys ...string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, key := range keys {
		delete(k.values, key)
	}
	return nil
}

func (k *maintenanceKV) Publish(context.Context, string, string) error { return nil }

func maintenanceTestJob(name string, interval, timeout, leaseTTL, base time.Duration, run func(context.Context) error) Job {
	return Job{
		Name:        name,
		Interval:    interval,
		Timeout:     timeout,
		LeaseKey:    "test:lease:" + name,
		LeaseTTL:    leaseTTL,
		BackoffBase: base,
		Run:         run,
	}
}

func newMaintenanceTestRuntime(t *testing.T, jobs []Job, kv *maintenanceKV, clock *maintenanceClock) *MaintenanceRuntime {
	t.Helper()
	runtime, err := newMaintenanceRuntime(jobs, MaintenanceDeps{KV: kv, Now: clock.Now, Location: time.UTC})
	if err != nil {
		t.Fatalf("new maintenance runtime: %v", err)
	}
	return runtime
}

// TestMaintenanceRuntime_RunOnceContinuesAfterFailure: one failing job neither
// stops the later jobs in the round nor prevents them from running next time;
// the failed job itself stays in its backoff window.
func TestMaintenanceRuntime_RunOnceContinuesAfterFailure(t *testing.T) {
	clock := newMaintenanceClock(time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC))
	kv := newMaintenanceKV()
	var mu sync.Mutex
	var order []string
	counts := map[string]int{}
	record := func(name string) {
		mu.Lock()
		defer mu.Unlock()
		order = append(order, name)
		counts[name]++
	}
	boom := errors.New("sweep failed")
	jobs := []Job{
		maintenanceTestJob("alpha_fails", time.Hour, time.Second, time.Minute, time.Second, func(context.Context) error {
			record("alpha_fails")
			return boom
		}),
		maintenanceTestJob("beta_ok", time.Hour, time.Second, time.Minute, time.Second, func(context.Context) error {
			record("beta_ok")
			return nil
		}),
		maintenanceTestJob("gamma_ok", time.Hour, time.Second, time.Minute, time.Second, func(context.Context) error {
			record("gamma_ok")
			return nil
		}),
	}
	runtime := newMaintenanceTestRuntime(t, jobs, kv, clock)

	runtime.RunOnce(context.Background())
	mu.Lock()
	first := append([]string(nil), order...)
	mu.Unlock()
	wantFirst := []string{"alpha_fails", "beta_ok", "gamma_ok"}
	if len(first) != len(wantFirst) {
		t.Fatalf("first round order = %v, want %v", first, wantFirst)
	}
	for i := range wantFirst {
		if first[i] != wantFirst[i] {
			t.Fatalf("first round order = %v, want %v", first, wantFirst)
		}
	}

	// The failed job is backing off at the same instant; the healthy jobs run.
	runtime.RunOnce(context.Background())
	mu.Lock()
	second := append([]string(nil), order...)
	mu.Unlock()
	wantSecond := []string{"alpha_fails", "beta_ok", "gamma_ok", "beta_ok", "gamma_ok"}
	if len(second) != len(wantSecond) {
		t.Fatalf("second round order = %v, want %v", second, wantSecond)
	}
	for i := range wantSecond {
		if second[i] != wantSecond[i] {
			t.Fatalf("second round order = %v, want %v", second, wantSecond)
		}
	}
	if counts["alpha_fails"] != 1 {
		t.Fatalf("failed job calls = %d, want 1 (must stay in backoff)", counts["alpha_fails"])
	}
	if kv.isHeld("test:lease:alpha_fails") {
		t.Fatalf("lease alpha_fails still held after the round")
	}
}

// TestMaintenanceRuntime_StopOnContextCancel: cancelling the run context cancels
// every in-flight job, Run waits for each job goroutine to return, and no
// goroutine is left behind.
func TestMaintenanceRuntime_StopOnContextCancel(t *testing.T) {
	names := []string{"blocking_a", "blocking_b", "blocking_c"}
	started := make(chan string, len(names))
	finished := make(chan string, len(names))
	jobs := make([]Job, 0, len(names))
	for _, name := range names {
		name := name
		jobs = append(jobs, maintenanceTestJob(name, time.Hour, time.Minute, 2*time.Minute, time.Second, func(ctx context.Context) error {
			started <- name
			<-ctx.Done()
			time.Sleep(5 * time.Millisecond)
			finished <- name
			return ctx.Err()
		}))
	}
	kv := newMaintenanceKV()
	clock := newMaintenanceClock(time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC))
	runtime := newMaintenanceTestRuntime(t, jobs, kv, clock)

	before := goruntime.NumGoroutine()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		runtime.Run(ctx)
		close(done)
	}()

	for range names {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			cancel()
			t.Fatal("jobs did not start after Run")
		}
	}
	select {
	case <-done:
		t.Fatal("Run returned before its context was cancelled")
	default:
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after context cancellation")
	}
	// Every job ran its post-cancel cleanup before Run returned (WaitGroup).
	if got := len(finished); got != len(names) {
		t.Fatalf("finished jobs after Run returned = %d, want %d", got, len(names))
	}
	deadline := time.Now().Add(2 * time.Second)
	for goruntime.NumGoroutine() > before {
		if time.Now().After(deadline) {
			t.Fatalf("goroutine count %d did not settle back to %d after Run returned", goruntime.NumGoroutine(), before)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestMaintenanceRuntime_LeaseExclusion: a lease held elsewhere skips the job
// without running it (and without treating the skip as a failure). Once the
// lease is free the job runs and releases it. A lease error is a failure that
// starts the backoff window.
func TestMaintenanceRuntime_LeaseExclusion(t *testing.T) {
	clock := newMaintenanceClock(time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC))
	kv := newMaintenanceKV()
	var calls atomic.Int64
	job := maintenanceTestJob("leased_job", time.Hour, time.Second, time.Minute, 5*time.Second, func(context.Context) error {
		calls.Add(1)
		return nil
	})
	runtime := newMaintenanceTestRuntime(t, []Job{job}, kv, clock)

	kv.hold(job.LeaseKey)
	runtime.RunOnce(context.Background())
	if got := calls.Load(); got != 0 {
		t.Fatalf("job ran %d time(s) while another instance held the lease", got)
	}
	if got := kv.leaseCallsFor(job.LeaseKey); got != 1 {
		t.Fatalf("lease calls = %d, want 1", got)
	}
	if got := kv.ttlFor(job.LeaseKey); got != job.LeaseTTL {
		t.Fatalf("lease TTL = %s, want %s", got, job.LeaseTTL)
	}

	kv.unhold(job.LeaseKey)
	runtime.RunOnce(context.Background())
	if got := calls.Load(); got != 1 {
		t.Fatalf("job calls after the lease was released = %d, want 1", got)
	}
	if kv.isHeld(job.LeaseKey) {
		t.Fatal("lease was not released after the job succeeded")
	}

	leaseErr := errors.New("redis down")
	kv.failLease(job.LeaseKey, leaseErr)
	runtime.RunOnce(context.Background())
	if got := calls.Load(); got != 1 {
		t.Fatalf("job calls after a lease error = %d, want 1 (must not run)", got)
	}
	afterError := kv.leaseCallsFor(job.LeaseKey)
	if afterError != 3 {
		t.Fatalf("lease calls after the error = %d, want 3", afterError)
	}
	// A lease error is a failure: the same clock must skip the retry window.
	runtime.RunOnce(context.Background())
	if got := kv.leaseCallsFor(job.LeaseKey); got != afterError {
		t.Fatalf("lease calls inside the backoff window = %d, want %d", got, afterError)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("job calls inside the backoff window = %d, want 1", got)
	}

	clock.Advance(5 * time.Second)
	kv.failLease(job.LeaseKey, nil)
	runtime.RunOnce(context.Background())
	if got := calls.Load(); got != 2 {
		t.Fatalf("job calls after the backoff elapsed = %d, want 2", got)
	}
}

// TestMaintenanceRuntime_FailureBacksOff: consecutive failures double the
// window from the job's base up to its interval; success clears the window.
func TestMaintenanceRuntime_FailureBacksOff(t *testing.T) {
	base := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	clock := newMaintenanceClock(base)
	kv := newMaintenanceKV()
	var calls atomic.Int64
	var failing atomic.Bool
	failing.Store(true)
	job := maintenanceTestJob("failing_job", time.Minute, time.Second, time.Minute, 10*time.Second, func(context.Context) error {
		calls.Add(1)
		if failing.Load() {
			return errors.New("boom")
		}
		return nil
	})
	runtime := newMaintenanceTestRuntime(t, []Job{job}, kv, clock)

	step := func(advance time.Duration, want int64) {
		t.Helper()
		if advance > 0 {
			clock.Advance(advance)
		}
		runtime.RunOnce(context.Background())
		if got := calls.Load(); got != want {
			t.Fatalf("at %s calls = %d, want %d", clock.Now().Format(time.RFC3339), got, want)
		}
	}
	// Windows: 10s, 20s, 40s, then capped at the 1m interval.
	step(0, 1)
	step(9*time.Second, 1)
	step(time.Second, 2)
	step(19*time.Second, 2)
	step(time.Second, 3)
	step(39*time.Second, 3)
	step(time.Second, 4)
	step(59*time.Second, 4)
	step(time.Second, 5)
	step(59*time.Second, 5)
	step(time.Second, 6)

	// The next failure's window is the capped 1m again; once it elapses the job
	// runs and succeeds, and that success clears the window so the same instant
	// runs again instead of waiting another interval.
	failing.Store(false)
	step(59*time.Second, 6)
	step(time.Second, 7)
	step(0, 8)
}

// TestMaintenanceRuntime_RunDoesNotHotLoopOnFailure: with the clock frozen at
// the failure instant the job stays inside its backoff window, so the interval
// ticker skips it instead of retrying on every tick.
func TestMaintenanceRuntime_RunDoesNotHotLoopOnFailure(t *testing.T) {
	kv := newMaintenanceKV()
	clock := newMaintenanceClock(time.Now())
	var calls atomic.Int64
	job := maintenanceTestJob("guard_job", 10*time.Millisecond, time.Second, time.Minute, 500*time.Millisecond, func(context.Context) error {
		calls.Add(1)
		return errors.New("boom")
	})
	runtime := newMaintenanceTestRuntime(t, []Job{job}, kv, clock)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		runtime.Run(ctx)
		close(done)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for calls.Load() == 0 {
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("job did not run immediately after Run")
		}
		time.Sleep(time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	if got := calls.Load(); got != 1 {
		cancel()
		<-done
		t.Fatalf("job ran %d times inside its backoff window (ticks must skip; hot loop)", got)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after cancellation")
	}
}

// TestMaintenanceRuntime_RunsEachJobInitially: Run launches every job once
// immediately (no waiting for the first interval), and cancels them all.
func TestMaintenanceRuntime_RunsEachJobInitially(t *testing.T) {
	names := []string{"job_h", "job_b", "job_g", "job_a", "job_f", "job_c", "job_e", "job_d"}
	started := make(chan string, len(names))
	var mu sync.Mutex
	counts := map[string]int{}
	jobs := make([]Job, 0, len(names))
	for _, name := range names {
		name := name
		jobs = append(jobs, maintenanceTestJob(name, time.Hour, time.Second, time.Minute, time.Second, func(context.Context) error {
			mu.Lock()
			counts[name]++
			mu.Unlock()
			started <- name
			return nil
		}))
	}
	kv := newMaintenanceKV()
	clock := newMaintenanceClock(time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC))
	runtime := newMaintenanceTestRuntime(t, jobs, kv, clock)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		runtime.Run(ctx)
		close(done)
	}()
	seen := map[string]bool{}
	for range names {
		select {
		case name := <-started:
			seen[name] = true
		case <-time.After(2 * time.Second):
			t.Fatalf("only %d of %d jobs ran after Run", len(seen), len(names))
		}
	}
	for _, name := range names {
		if !seen[name] {
			t.Fatalf("job %q did not run immediately after Run", name)
		}
	}
	select {
	case <-done:
		t.Fatal("Run returned before cancellation")
	default:
	}
	// Jobs return in name order from Jobs(), independent of the construction order.
	sorted := runtime.Jobs()
	for i := 1; i < len(sorted); i++ {
		if sorted[i-1] > sorted[i] {
			t.Fatalf("Jobs() is not sorted: %v", sorted)
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after cancellation")
	}
	mu.Lock()
	defer mu.Unlock()
	for _, name := range names {
		if counts[name] != 1 {
			t.Fatalf("job %q ran %d times, want exactly once before the 1h interval", name, counts[name])
		}
	}
}

// TestMaintenanceRuntime_JobTimeoutCancelsJob: a slow job receives a cancelled
// context at its timeout, the round continues with the next job, and the
// timeout counts as a failure (the job backs off).
func TestMaintenanceRuntime_JobTimeoutCancelsJob(t *testing.T) {
	kv := newMaintenanceKV()
	clock := newMaintenanceClock(time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC))
	timeoutErr := make(chan error, 1)
	var fallback atomic.Int64
	jobs := []Job{
		maintenanceTestJob("a_times_out", time.Hour, 20*time.Millisecond, time.Minute, time.Second, func(ctx context.Context) error {
			<-ctx.Done()
			timeoutErr <- ctx.Err()
			// A capability sweep may stop its loop on ctx.Err() and return nil;
			// the runtime must still classify the expired attempt as a failure.
			return nil
		}),
		maintenanceTestJob("b_runs_after_timeout", time.Hour, time.Second, time.Minute, time.Second, func(context.Context) error {
			fallback.Add(1)
			return nil
		}),
	}
	runtime := newMaintenanceTestRuntime(t, jobs, kv, clock)

	startedAt := time.Now()
	runtime.RunOnce(context.Background())
	if elapsed := time.Since(startedAt); elapsed > 2*time.Second {
		t.Fatalf("RunOnce took %s; the 20ms timeout did not bound the slow job", elapsed)
	}
	if got := fallback.Load(); got != 1 {
		t.Fatalf("job after the timed-out job ran %d time(s), want 1", got)
	}
	select {
	case err := <-timeoutErr:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("slow job context error = %v, want context.DeadlineExceeded", err)
		}
	default:
		t.Fatal("slow job was not cancelled by its per-job timeout")
	}

	// The timeout is a failure: the same clock skips this job, but the other
	// job still runs in the next round.
	runtime.RunOnce(context.Background())
	if got := fallback.Load(); got != 2 {
		t.Fatalf("healthy job calls after a skipped timeout = %d, want 2", got)
	}
}

// TestMaintenanceRuntime_JobSchedule pins the per-job schedule table: every
// registered job carries its own interval, timeout, lease key/TTL and backoff
// base, including the durable payment-notification retry sweep and the storage
// migration drain sweep. The assertion compares each job's schedule fields
// against the entries in the want map below; the count of registered sweeps is
// a data fact covered by TestMaintenance_JobTableMatchesRegisteredSweepNames.
func TestMaintenanceRuntime_JobSchedule(t *testing.T) {
	deps := MaintenanceDeps{
		Now:      time.Now,
		Location: time.UTC,
		NewID:    func() (string, error) { return "runtime-1", nil },
	}
	jobs := buildMaintenanceJobs(&Slice1{}, deps, "maint:runtime-1")
	want := map[string]struct {
		interval, timeout, ttl, base time.Duration
		key                          string
	}{
		"mail_sweep":                  {time.Hour, 5 * time.Minute, 6 * time.Minute, 10 * time.Second, "bashart:maintenance:mail_sweep"},
		"assets_retry_deletions":      {15 * time.Second, 30 * time.Second, time.Minute, 5 * time.Second, "bashart:maintenance:assets_retry_deletions"},
		"assets_reclaim_trash":        {time.Hour, 5 * time.Minute, 6 * time.Minute, 30 * time.Second, "bashart:maintenance:assets_reclaim_trash"},
		"assets_reclaim_unreferenced": {time.Hour, 5 * time.Minute, 6 * time.Minute, 30 * time.Second, "bashart:maintenance:assets_reclaim_unreferenced"},
		"assets_drain_offloads":       {30 * time.Second, time.Minute, 2 * time.Minute, 10 * time.Second, "bashart:maintenance:assets_drain_offloads"},
		"assets_drain_migrations":     {30 * time.Second, time.Minute, 2 * time.Minute, 10 * time.Second, "bashart:maintenance:assets_drain_migrations"},
		"assets_backfill_probe":       {6 * time.Hour, 10 * time.Minute, 15 * time.Minute, 30 * time.Second, "bashart:maintenance:assets_backfill_probe"},
		"billing_patrol":              {15 * time.Minute, 2 * time.Minute, 3 * time.Minute, 10 * time.Second, "bashart:maintenance:billing_patrol"},
		"billing_auto_refund":         {time.Minute, 2 * time.Minute, 3 * time.Minute, 10 * time.Second, "bashart:maintenance:billing_auto_refund"},
		"billing_close_expired":       {time.Minute, time.Minute, 2 * time.Minute, 10 * time.Second, "bashart:maintenance:billing_close_expired"},
		"billing_reconcile":           {time.Hour, 5 * time.Minute, 6 * time.Minute, time.Minute, "bashart:maintenance:billing_reconcile"},
		"billing_notify_retry":        {15 * time.Second, 30 * time.Second, time.Minute, 5 * time.Second, "bashart:maintenance:billing_notify_retry"},
	}
	if len(jobs) != len(want) {
		t.Fatalf("job count = %d, want %d", len(jobs), len(want))
	}
	seen := map[string]bool{}
	for _, job := range jobs {
		expected, ok := want[job.Name]
		if !ok {
			t.Fatalf("unexpected job %q in the schedule", job.Name)
		}
		seen[job.Name] = true
		if job.Interval != expected.interval || job.Timeout != expected.timeout || job.LeaseTTL != expected.ttl ||
			job.BackoffBase != expected.base || job.LeaseKey != expected.key {
			t.Fatalf("job %q schedule = interval %s timeout %s ttl %s base %s key %q; want %+v",
				job.Name, job.Interval, job.Timeout, job.LeaseTTL, job.BackoffBase, job.LeaseKey, expected)
		}
		if job.Run == nil {
			t.Fatalf("job %q has no Run function", job.Name)
		}
		if job.Timeout > job.LeaseTTL {
			t.Fatalf("job %q timeout %s exceeds its lease TTL %s", job.Name, job.Timeout, job.LeaseTTL)
		}
	}
	for name := range want {
		if !seen[name] {
			t.Fatalf("job %q missing from the schedule", name)
		}
	}
	for _, name := range []string{"mail_sweep", "assets_retry_deletions", "assets_reclaim_trash", "assets_drain_offloads", "assets_drain_migrations", "assets_backfill_probe", "billing_patrol", "billing_auto_refund", "billing_close_expired", "billing_reconcile", "billing_notify_retry"} {
		if !seen[name] {
			t.Fatalf("real job %q missing", name)
		}
	}
}

// TestMaintenanceRuntime_ValidatesWiring: NewMaintenance fails at construction
// for a missing graph or capability instead of at first run. The per-dependency
// checks over a complete graph live in the real-graph test.
func TestMaintenanceRuntime_ValidatesWiring(t *testing.T) {
	validDeps := MaintenanceDeps{
		KV:       newMaintenanceKV(),
		Now:      time.Now,
		Location: time.UTC,
		NewID:    func() (string, error) { return "runtime-1", nil },
	}
	if _, err := NewMaintenance(nil, validDeps); err == nil {
		t.Fatal("NewMaintenance accepted a nil graph")
	}
	if _, err := NewMaintenance(&Slice1{}, validDeps); err == nil {
		t.Fatal("NewMaintenance accepted a graph without identity/assets/billing")
	}

	// The owner id is minted once, validated and prefixed for the whole runtime.
	if _, err := maintenanceOwner(func() (string, error) { return "", errors.New("rng down") }); err == nil {
		t.Fatal("maintenanceOwner accepted a failed id source")
	}
	if _, err := maintenanceOwner(func() (string, error) { return "   ", nil }); err == nil {
		t.Fatal("maintenanceOwner accepted an empty id")
	}
	owner, err := maintenanceOwner(func() (string, error) { return "abc", nil })
	if err != nil || owner != "maint:abc" {
		t.Fatalf("owner = %q, %v; want maint:abc", owner, err)
	}

	// A job definition with a zero field fails at construction.
	kv := newMaintenanceKV()
	clock := newMaintenanceClock(time.Now())
	bad := []Job{
		maintenanceTestJob("", time.Hour, time.Second, time.Minute, time.Second, func(context.Context) error { return nil }),
		maintenanceTestJob("zero_interval", 0, time.Second, time.Minute, time.Second, func(context.Context) error { return nil }),
		maintenanceTestJob("zero_timeout", time.Hour, 0, time.Minute, time.Second, func(context.Context) error { return nil }),
		maintenanceTestJob("zero_ttl", time.Hour, time.Second, 0, time.Second, func(context.Context) error { return nil }),
		maintenanceTestJob("zero_base", time.Hour, time.Second, time.Minute, 0, func(context.Context) error { return nil }),
		maintenanceTestJob("nil_run", time.Hour, time.Second, time.Minute, time.Second, nil),
	}
	for _, job := range bad {
		if _, err := newMaintenanceRuntime([]Job{job}, MaintenanceDeps{KV: kv, Now: clock.Now}); err == nil {
			t.Fatalf("newMaintenanceRuntime accepted invalid job %q", job.Name)
		}
	}
	duplicate := maintenanceTestJob("same", time.Hour, time.Second, time.Minute, time.Second, func(context.Context) error { return nil })
	if _, err := newMaintenanceRuntime([]Job{duplicate, duplicate}, MaintenanceDeps{KV: kv, Now: clock.Now}); err == nil {
		t.Fatal("newMaintenanceRuntime accepted duplicate job names")
	}
}

// TestMaintenanceBackoff_DoublesAndCaps pins the pure window calculation.
func TestMaintenanceBackoff_DoublesAndCaps(t *testing.T) {
	cases := []struct {
		base, limit time.Duration
		failures    int
		want        time.Duration
	}{
		{10 * time.Second, time.Minute, 1, 10 * time.Second},
		{10 * time.Second, time.Minute, 2, 20 * time.Second},
		{10 * time.Second, time.Minute, 3, 40 * time.Second},
		{10 * time.Second, time.Minute, 4, time.Minute},
		{10 * time.Second, time.Minute, 5, time.Minute},
		{10 * time.Second, time.Minute, 60, time.Minute},
		{5 * time.Minute, time.Minute, 1, time.Minute},
		{time.Second, time.Minute, 0, time.Second},
		{0, time.Minute, 3, 0},
	}
	for _, tc := range cases {
		if got := maintenanceBackoff(tc.base, tc.limit, tc.failures); got != tc.want {
			t.Fatalf("maintenanceBackoff(%s, %s, %d) = %s, want %s", tc.base, tc.limit, tc.failures, got, tc.want)
		}
	}
}

// TestBillingThresholdsFromDurations: the config seam passes both clocks through
// the existing resolver, and zero values still normalize to billing's contract
// defaults (15m / 40m).
func TestBillingThresholdsFromDurations(t *testing.T) {
	override := BillingThresholdsFromDurations(20*time.Minute, 55*time.Minute)
	got := billingThresholds(nil, override)("text")
	if got.ReviewStaleAfter != 20*time.Minute || got.AutoRefundCutoff != 55*time.Minute {
		t.Fatalf("configured thresholds = %+v, want 20m / 55m", got)
	}
	if !got.AutoRefundDisabled {
		t.Fatalf("nil policy must keep the auto-refund switch fail-closed: %+v", got)
	}
	defaults := billingThresholds(nil, BillingThresholdsFromDurations(0, 0))("text")
	if defaults.ReviewStaleAfter != billingapi.BillingReviewStaleAfter {
		t.Fatalf("ReviewStaleAfter = %s, want the contract default %s", defaults.ReviewStaleAfter, billingapi.BillingReviewStaleAfter)
	}
	if defaults.AutoRefundCutoff != billingapi.AutoRefundRunningCutoff {
		t.Fatalf("AutoRefundCutoff = %s, want the contract default %s", defaults.AutoRefundCutoff, billingapi.AutoRefundRunningCutoff)
	}
}
