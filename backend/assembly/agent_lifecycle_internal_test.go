package assembly

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	agentapi "bashart/backend/capability/agent/api"
	"bashart/backend/capability/agent/api/dto"
	"bashart/backend/capability/agent/store"
	"bashart/backend/capability/agent/surface/workerhttp"
	"bashart/backend/capability/agent/tasklease"
	identityapi "bashart/backend/capability/identity/api"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

// agentUnitOwnerGate and agentUnitOccupancy are the default test doubles for
// the agent store trust gates used by internal assembly tests. The zero values
// allow new work and report clear Task occupancy; lifecycle tests may set fn.
type agentUnitOwnerGate struct {
	fn func(ctx context.Context, userID string) error
}

func (g agentUnitOwnerGate) CheckActiveOwner(ctx context.Context, userID string) error {
	if g.fn != nil {
		return g.fn(ctx, userID)
	}
	return nil
}

type agentUnitOccupancy struct {
	fn func(ctx context.Context, userID, runID string) (bool, error)
}

func (o agentUnitOccupancy) InFlightForRun(ctx context.Context, userID, runID string) (bool, error) {
	if o.fn != nil {
		return o.fn(ctx, userID, runID)
	}
	return false, nil
}

// maintenanceLeaseTasks is the minimal Task lease port for maintenance tests.
// Finish is the only method exercised by the pending-release sweep.
type maintenanceLeaseTasks struct {
	mu          sync.Mutex
	finishCalls int
	finishErr   error
}

func (f *maintenanceLeaseTasks) ClaimScoped(context.Context, string, string, string, string, time.Duration) (taskapi.Claim, error) {
	return taskapi.Claim{}, taskapi.ErrNoTask
}
func (f *maintenanceLeaseTasks) RenewClaimed(context.Context, taskapi.Lease, time.Duration) (taskapi.Lease, error) {
	return taskapi.Lease{}, taskapi.ErrLeaseLost
}
func (f *maintenanceLeaseTasks) FenceClaimed(context.Context, string, string) (taskapi.Lease, error) {
	return taskapi.Lease{}, taskapi.ErrLeaseLost
}
func (f *maintenanceLeaseTasks) CompleteClaimed(context.Context, taskapi.Lease, taskapi.Completion) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finishCalls++
	return f.finishErr
}
func (f *maintenanceLeaseTasks) FailClaimed(context.Context, taskapi.Lease, string, string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finishCalls++
	return f.finishErr
}

func (f *maintenanceLeaseTasks) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finishErr = err
}

func (f *maintenanceLeaseTasks) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.finishCalls
}

func newAgentMaintenanceDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agent-maintenance.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(context.Background(), db, "sqlite"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func newAgentMaintenanceStore(t *testing.T, db *sql.DB, now time.Time, occ store.RunOccupancy, seq *int) *store.S {
	t.Helper()
	st, err := store.New(store.Deps{
		DB: store.WrapSQL(db), Dialect: store.SQLite, Now: func() time.Time { return now },
		NewID: func() (string, error) {
			*seq = *seq + 1
			return fmt.Sprintf("maint_%04d", *seq), nil
		},
		OwnerGate: agentUnitOwnerGate{}, RunOccupancy: occ,
	})
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	return st
}

func newAgentMaintenanceControl(t *testing.T, st *store.S, tasks *maintenanceLeaseTasks) *workerhttp.StoreControl {
	t.Helper()
	leases, err := tasklease.New(tasklease.Deps{Tasks: tasks,
		Authorize: func(context.Context, string, string, string) error { return nil }})
	if err != nil {
		t.Fatalf("tasklease.New: %v", err)
	}
	ctrl, err := workerhttp.NewStoreControl(workerhttp.StoreControlDeps{
		Store: st, Leases: leases, LeaseTTL: time.Minute,
	})
	if err != nil {
		t.Fatalf("NewStoreControl: %v", err)
	}
	return ctrl
}

func maintenanceSendInput(user, key string) store.SendInput {
	return store.SendInput{
		UserID: user, ScopeType: "drama", ScopeID: "work_01", IdempotencyKey: key, Fingerprint: "fp-" + key,
		Text: "hello maintenance", DefinitionID: "platform.agent", DefinitionVersion: 1,
		ModelID: "model_a", SelectionsJSON: "[]", SkillIDsJSON: "[]", Mode: "queue",
	}
}

// maintenanceSeedSession creates a soft-deleted session with one terminal run
// whose control Task release is still pending. It returns the session id and run
// id. The caller can build runtime(s) over the same DB to model a restart.
func maintenanceSeedPendingRelease(t *testing.T, st *store.S, user, key, runID string) (string, string) {
	t.Helper()
	ctx := context.Background()
	sent, err := st.SendFirst(ctx, maintenanceSendInput(user, key))
	if err != nil {
		t.Fatalf("SendFirst: %v", err)
	}
	if err := st.CreateRun(ctx, store.Run{ID: runID, SessionID: sent.SessionID, UserID: user,
		MessageID: sent.MessageID, ScopeType: "drama", ScopeID: "work_01",
		DefinitionID: "platform.agent", DefinitionVersion: 1}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	if _, err := st.AppendRunEvent(ctx, user, runID, "control_task", fmt.Sprintf(`{"task_id":"%s"}`, "task_"+runID)); err != nil {
		t.Fatalf("AppendRunEvent control_task: %v", err)
	}
	if _, err := st.FinishRunTerminal(ctx, user, runID, store.TerminalInput{Status: "succeeded"}); err != nil {
		t.Fatalf("FinishRunTerminal: %v", err)
	}
	if err := st.RecordControlLeaseRelease(ctx, store.ControlLeaseRelease{RunID: runID, UserID: user,
		TaskID: "task_" + runID, WorkerID: "worker-1", Fence: 1, Status: "succeeded", State: "pending",
		LastCode: "finish_failed"}); err != nil {
		t.Fatalf("RecordControlLeaseRelease: %v", err)
	}
	if _, err := st.SoftDeleteSession(ctx, user, sent.SessionID); err != nil {
		t.Fatalf("SoftDeleteSession: %v", err)
	}
	return sent.SessionID, runID
}

// TestRunMaintenanceRetriesReleaseThenCleansAndIsRestartIdempotent drives the
// exported AgentRuntime.RunMaintenance sweep through a durable pending release:
// a failing Finish keeps the marker, a restarted runtime retries the same row,
// converges the release and then purges the session in the same pass. Repeating
// the pass never calls Finish or deletes again.
func TestRunMaintenanceRetriesReleaseThenCleansAndIsRestartIdempotent(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	db := newAgentMaintenanceDB(t)
	seq := 0
	tasks := &maintenanceLeaseTasks{}
	st1 := newAgentMaintenanceStore(t, db, now, agentUnitOccupancy{}, &seq)
	ctrl1 := newAgentMaintenanceControl(t, st1, tasks)
	runtime1 := &AgentRuntime{Store: st1, Control: ctrl1}

	sessionID, runID := maintenanceSeedPendingRelease(t, st1, "alice", "maint-release-1", "run_maint_1")

	// First pass: the Task lease release still fails. It is recorded as pending
	// (attempt 2) and the session's marker + evidence stay intact.
	tasks.setErr(errors.New("task store unavailable"))
	report, err := runtime1.RunMaintenance(ctx, 10)
	if err != nil || report.PendingReleasesConverged != 0 || report.CleanedSessions != 0 {
		t.Fatalf("failing maintenance pass: report=%+v err=%v", report, err)
	}
	if _, err := st1.GetSession(ctx, "alice", sessionID); err != nil {
		t.Fatalf("session marker was dropped after failed release: %v", err)
	}
	if _, err := st1.GetRun(ctx, "alice", runID); err != nil {
		t.Fatalf("run evidence was dropped after failed release: %v", err)
	}
	pending, err := st1.ListPendingControlLeaseReleases(ctx, 10)
	if err != nil || len(pending) != 1 || pending[0].Attempt != 2 {
		t.Fatalf("pending release trace after failure = %+v %v", pending, err)
	}
	if tasks.calls() != 1 {
		t.Fatalf("finish calls after failed pass = %d, want 1", tasks.calls())
	}

	// "Restart": build a fresh store and runtime over the same DB. Durable
	// markers are the only progress state, so the new runtime re-scans them.
	st2 := newAgentMaintenanceStore(t, db, now, agentUnitOccupancy{}, &seq)
	ctrl2 := newAgentMaintenanceControl(t, st2, tasks)
	runtime2 := &AgentRuntime{Store: st2, Control: ctrl2}
	tasks.setErr(nil)
	report, err = runtime2.RunMaintenance(ctx, 10)
	if err != nil || report.PendingReleasesConverged != 1 || report.CleanedSessions != 1 {
		t.Fatalf("recovered maintenance pass: report=%+v err=%v, want both 1", report, err)
	}
	if _, err := st2.GetSession(ctx, "alice", sessionID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("session after convergence+cleanup = %v, want ErrNotFound", err)
	}
	if _, err := st2.GetRun(ctx, "alice", runID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("run after convergence+cleanup = %v, want ErrNotFound", err)
	}
	if pending, err := st2.ListPendingControlLeaseReleases(ctx, 10); err != nil || len(pending) != 0 {
		t.Fatalf("pending releases after convergence = %+v %v", pending, err)
	}
	if tasks.calls() != 2 {
		t.Fatalf("finish calls after convergence = %d, want 2", tasks.calls())
	}

	// Idempotent repeat: nothing pending, nothing deleted, no extra Finish.
	report, err = runtime2.RunMaintenance(ctx, 10)
	if err != nil || report.PendingReleasesConverged != 0 || report.CleanedSessions != 0 {
		t.Fatalf("idempotent maintenance pass: report=%+v err=%v", report, err)
	}
	if tasks.calls() != 2 {
		t.Fatalf("idempotent pass called Finish again: calls=%d", tasks.calls())
	}
}

// TestRunMaintenanceCleanupFailureRetainsRowUntilRestart proves an unknown Task
// occupancy keeps the durable marker and is not lost: a new runtime over the
// same DB (restart) re-scans and purges once occupancy is clear.
func TestRunMaintenanceCleanupFailureRetainsRowUntilRestart(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	db := newAgentMaintenanceDB(t)
	seq := 0
	failing := agentUnitOccupancy{fn: func(_ context.Context, _, runID string) (bool, error) {
		return false, errors.New("task module unavailable for " + runID)
	}}
	tasks := &maintenanceLeaseTasks{}
	st1 := newAgentMaintenanceStore(t, db, now, failing, &seq)
	runtime1 := &AgentRuntime{Store: st1, Control: newAgentMaintenanceControl(t, st1, tasks)}

	sent, err := st1.SendFirst(ctx, maintenanceSendInput("alice", "maint-cleanup-1"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st1.CreateRun(ctx, store.Run{ID: "run_maint_cleanup", SessionID: sent.SessionID, UserID: "alice",
		MessageID: sent.MessageID, ScopeType: "drama", ScopeID: "work_01", DefinitionID: "platform.agent", DefinitionVersion: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := st1.FinishRunTerminal(ctx, "alice", "run_maint_cleanup", store.TerminalInput{Status: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st1.SoftDeleteSession(ctx, "alice", sent.SessionID); err != nil {
		t.Fatal(err)
	}

	report, err := runtime1.RunMaintenance(ctx, 10)
	if err == nil || report.CleanedSessions != 0 {
		t.Fatalf("cleanup with unknown occupancy: report=%+v err=%v, want an error and no clean", report, err)
	}
	if _, err := st1.GetSession(ctx, "alice", sent.SessionID); err != nil {
		t.Fatalf("session marker lost after failed cleanup: %v", err)
	}
	if _, err := st1.GetRun(ctx, "alice", "run_maint_cleanup"); err != nil {
		t.Fatalf("run evidence lost after failed cleanup: %v", err)
	}

	// Restart with a working occupancy read: durable marker is re-scanned.
	st2 := newAgentMaintenanceStore(t, db, now, agentUnitOccupancy{}, &seq)
	runtime2 := &AgentRuntime{Store: st2, Control: newAgentMaintenanceControl(t, st2, tasks)}
	report, err = runtime2.RunMaintenance(ctx, 10)
	if err != nil || report.CleanedSessions != 1 {
		t.Fatalf("cleanup after restart: report=%+v err=%v", report, err)
	}
	if _, err := st2.GetSession(ctx, "alice", sent.SessionID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("session after restart cleanup = %v, want ErrNotFound", err)
	}
}

// maintenanceDefinitions / maintenanceScopes keep the dispatch tick in the loop
// test a no-op: the loop test seeds pre-finished terminal runs and no queued
// messages, so the dispatcher must never resolve or submit anything.
type maintenanceDefinitions struct{}

func (maintenanceDefinitions) Resolve(context.Context, agentapi.ResolveDefinitionRequest) (agentapi.RunDefinition, error) {
	return agentapi.RunDefinition{}, agentapi.ErrDefinitionNotFound
}

type maintenanceScopes struct{}

func (maintenanceScopes) CheckScope(context.Context, dto.Caller, dto.ScopeRef) error { return nil }

// TestRunDispatchLoopRunsMaintenanceAndRescansAfterRestart pins the periodic
// wiring: RunDispatchLoop runs a maintenance sweep on its first tick, so a
// soft-deleted session is cleaned without any external call; a second loop
// invocation (process restart) re-scans and cleans work deleted while stopped.
func TestRunDispatchLoopRunsMaintenanceAndRescansAfterRestart(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	db := newAgentMaintenanceDB(t)
	seq := 0
	tasks := &maintenanceLeaseTasks{}
	st := newAgentMaintenanceStore(t, db, now, agentUnitOccupancy{}, &seq)
	ctrl := newAgentMaintenanceControl(t, st, tasks)
	dispatcher, err := workerhttp.NewDispatcher(workerhttp.DispatcherDeps{
		Store: st, Definitions: maintenanceDefinitions{}, Scopes: maintenanceScopes{},
		Now: func() time.Time { return now }, NewID: func() (string, error) { return "id_unused", nil },
		TaskPrincipal: func(_ context.Context, userID string) (identityapi.Principal, error) {
			return identityapi.Principal{UserID: userID, OwnerKind: "user", Actor: userID, Role: "user", Status: "active",
				Capabilities: []identityapi.Capability{"write"}, IssuedAt: now, ExpiresAt: now.Add(time.Hour)}, nil
		},
		SubmitControlLease: func(context.Context, taskapi.Principal, taskapi.Submission) (taskapi.Handle, error) {
			t.Fatal("dispatcher submitted a control lease during the maintenance loop test")
			return taskapi.Handle{}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewDispatcher: %v", err)
	}
	runtime := &AgentRuntime{Store: st, Control: ctrl, Dispatcher: dispatcher,
		MaintenanceInterval: 5 * time.Millisecond, MaintenanceLimit: 10}

	seed := func(key, runID string) string {
		sent, err := st.SendFirst(ctx, maintenanceSendInput("alice", key))
		if err != nil {
			t.Fatalf("SendFirst(%s): %v", key, err)
		}
		if err := st.CreateRun(ctx, store.Run{ID: runID, SessionID: sent.SessionID, UserID: "alice",
			MessageID: sent.MessageID, ScopeType: "drama", ScopeID: "work_01",
			DefinitionID: "platform.agent", DefinitionVersion: 1}); err != nil {
			t.Fatalf("CreateRun(%s): %v", runID, err)
		}
		if _, err := st.FinishRunTerminal(ctx, "alice", runID, store.TerminalInput{Status: "succeeded"}); err != nil {
			t.Fatalf("FinishRunTerminal(%s): %v", runID, err)
		}
		if _, err := st.SoftDeleteSession(ctx, "alice", sent.SessionID); err != nil {
			t.Fatalf("SoftDeleteSession(%s): %v", key, err)
		}
		return sent.SessionID
	}
	waitCleaned := func(sessionID string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := st.GetSession(ctx, "alice", sessionID); errors.Is(err, store.ErrNotFound) {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("session %s was not cleaned by RunDispatchLoop", sessionID)
	}
	runLoop := func() (context.CancelFunc, <-chan error) {
		loopCtx, cancel := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() { done <- runtime.RunDispatchLoop(loopCtx, 2*time.Millisecond) }()
		return cancel, done
	}
	stopLoop := func(cancel context.CancelFunc, done <-chan error) {
		t.Helper()
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("RunDispatchLoop returned %v on stop", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("RunDispatchLoop did not stop after cancel")
		}
	}

	// Seed while no loop is running so the dispatcher part of the loop never
	// sees a live queued message; only the maintenance sweep should act on the
	// soft-deleted session.
	firstSession := seed("maint-loop-1", "run_maint_loop_1")
	cancel, done := runLoop()
	waitCleaned(firstSession)
	stopLoop(cancel, done)

	// Work soft-deleted while the loop is stopped is picked up by a restarted
	// loop's first maintenance tick (no persisted cursor is needed).
	secondSession := seed("maint-loop-2", "run_maint_loop_2")
	cancel, done = runLoop()
	waitCleaned(secondSession)
	stopLoop(cancel, done)

	if tasks.calls() != 0 {
		t.Fatalf("loop maintenance called Finish unexpectedly: %d", tasks.calls())
	}
}

type occupancyTasksFake struct {
	mu        sync.Mutex
	snapshots []taskapi.TaskSnapshot
	err       error
	principal taskapi.Principal
	target    taskapi.Target
	calls     int
}

func (f *occupancyTasksFake) InFlight(_ context.Context, principal taskapi.Principal, target taskapi.Target) ([]taskapi.TaskSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.principal = principal
	f.target = target
	return f.snapshots, f.err
}

// TestAgentTaskRunOccupancyUsesOwnerScopedReadAndMatchesRunBusinessRef pins the
// Task-domain cleanup port: the owner comes only from the store's durable owner
// field, the read is owner-scoped, only a non-terminal Task with this run's
// BusinessRef blocks cleanup, and an error stays unknown (never clear).
func TestAgentTaskRunOccupancyUsesOwnerScopedReadAndMatchesRunBusinessRef(t *testing.T) {
	ctx := context.Background()
	fake := &occupancyTasksFake{}
	occ := agentTaskRunOccupancy{tasks: fake}

	busy, err := occ.InFlightForRun(ctx, "alice", "run_a")
	if err != nil || busy {
		t.Fatalf("clear occupancy = %v %v, want false/nil", busy, err)
	}
	if fake.calls != 1 || fake.principal.UserID != "alice" || fake.principal.OwnerKind != "user" ||
		fake.target.Kind != "agent" || fake.target.ID != "alice" {
		t.Fatalf("occupancy read was not owner-scoped: calls=%d principal=%+v target=%+v", fake.calls, fake.principal, fake.target)
	}

	// A different run's in-flight Task does not retain this run.
	fake.snapshots = []taskapi.TaskSnapshot{{BusinessRef: "run_b"}}
	if busy, err := occ.InFlightForRun(ctx, "alice", "run_a"); err != nil || busy {
		t.Fatalf("other run's in-flight task = %v %v, want clear", busy, err)
	}
	// The matching BusinessRef blocks, even alongside other in-flight Tasks.
	fake.snapshots = []taskapi.TaskSnapshot{{BusinessRef: "run_b"}, {BusinessRef: "run_a"}}
	if busy, err := occ.InFlightForRun(ctx, "alice", "run_a"); err != nil || !busy {
		t.Fatalf("matching in-flight task = %v %v, want busy", busy, err)
	}
	// An error from the Task read is unknown, never a clear answer.
	fake.err = errors.New("task store down")
	if busy, err := occ.InFlightForRun(ctx, "alice", "run_a"); err == nil || busy {
		t.Fatalf("occupancy error = %v %v, want error and not busy", busy, err)
	}
	fake.err = nil
	// Missing owner/run refuse before reading.
	if _, err := (agentTaskRunOccupancy{tasks: fake}).InFlightForRun(ctx, "", "run_a"); err == nil {
		t.Fatal("occupancy accepted an empty owner")
	}
	if _, err := (agentTaskRunOccupancy{}).InFlightForRun(ctx, "alice", "run_a"); err == nil {
		t.Fatal("occupancy accepted a nil task reader")
	}
}

// TestAgentMaintenanceBackoffDoublesAndCaps pins the bounded backoff helper used
// by RunDispatchLoop for consecutive maintenance failures.
func TestAgentMaintenanceBackoffDoublesAndCaps(t *testing.T) {
	cap := 5 * time.Minute
	base := 30 * time.Second
	want := []time.Duration{
		30 * time.Second, 60 * time.Second, 120 * time.Second, 240 * time.Second,
		5 * time.Minute, 5 * time.Minute, 5 * time.Minute,
	}
	for i, expected := range want {
		if got := agentMaintenanceBackoff(base, i+1, cap); got != expected {
			t.Fatalf("backoff(base=%s, failures=%d) = %s, want %s", base, i+1, got, expected)
		}
	}
	if got := agentMaintenanceBackoff(0, 0, cap); got != time.Second {
		t.Fatalf("backoff with zero base/failures = %s, want 1s", got)
	}
	// A cap below the base is raised to the base: the delay never shrinks below
	// the configured interval.
	if got := agentMaintenanceBackoff(time.Minute, 4, 10*time.Second); got != time.Minute {
		t.Fatalf("backoff with cap below base = %s, want the base minute", got)
	}
	// Very large failure counts stay bounded.
	if got := agentMaintenanceBackoff(base, 100, cap); got != cap {
		t.Fatalf("backoff at 100 failures = %s, want cap %s", got, cap)
	}
}
