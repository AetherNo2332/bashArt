package workerhttp

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"bashart/backend/capability/agent/store"
	"bashart/backend/capability/agent/tasklease"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/agentprotocol"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

// workerOwnerGate is the permissive default for the injected store owner gate.
// Lifecycle tests supply fn to simulate suspension.
type workerOwnerGate struct {
	fn func(ctx context.Context, userID string) error
}

func (g workerOwnerGate) CheckActiveOwner(ctx context.Context, userID string) error {
	if g.fn != nil {
		return g.fn(ctx, userID)
	}
	return nil
}

// workerRunOccupancy is the permissive default for the cleanup occupancy port.
type workerRunOccupancy struct {
	fn func(ctx context.Context, userID, runID string) (bool, error)
}

func (o workerRunOccupancy) InFlightForRun(ctx context.Context, userID, runID string) (bool, error) {
	if o.fn != nil {
		return o.fn(ctx, userID, runID)
	}
	return false, nil
}

// lifecycleModelSteps and lifecycleTools count runner invocations: any call
// while the owner is suspended would be a new upstream side effect / charge.
type lifecycleModelSteps struct {
	mu    sync.Mutex
	calls int
}

func (m *lifecycleModelSteps) ModelStep(_ context.Context, in ModelStepInput) (ModelStepOutput, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	return ModelStepOutput{StepID: in.StepID, Text: "model output", StopReason: "stop"}, nil
}

func (m *lifecycleModelSteps) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

type lifecycleTools struct {
	mu       sync.Mutex
	batches  int
	advances int
}

func (t *lifecycleTools) ToolBatch(context.Context, ToolBatchInput) (ToolBatchResult, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.batches++
	return ToolBatchResult{}, nil
}

func (t *lifecycleTools) ToolAdvance(context.Context, ToolAdvanceInput) (ToolAdvanceResult, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.advances++
	return ToolAdvanceResult{}, nil
}

func (t *lifecycleTools) count() (batches, advances int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.batches, t.advances
}

type lifecycleControlEnv struct {
	t         *testing.T
	ctrl      *StoreControl
	tasks     *fakeControlTasks
	store     *store.S
	suspended *atomic.Bool
	models    *lifecycleModelSteps
	tools     *lifecycleTools
}

func newLifecycleControlEnv(t *testing.T, now time.Time) *lifecycleControlEnv {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agent-worker-lifecycle.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	suspended := &atomic.Bool{}
	gates := workerOwnerGate{fn: func(context.Context, string) error {
		if suspended.Load() {
			return errors.New("identity: denied: account status suspended")
		}
		return nil
	}}
	st, err := store.New(store.Deps{
		DB: store.WrapSQL(db), Dialect: store.SQLite, Now: func() time.Time { return now },
		NewID:     func() (string, error) { return "id_fixed", nil },
		OwnerGate: gates, RunOccupancy: workerRunOccupancy{},
	})
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeControlTasks{}
	leases, err := tasklease.New(tasklease.Deps{Tasks: fake, Authorize: func(context.Context, string, string, string) error {
		if suspended.Load() {
			return errors.New("identity: denied: account status suspended")
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	models := &lifecycleModelSteps{}
	tools := &lifecycleTools{}
	ctrl, err := NewStoreControl(StoreControlDeps{
		Store: st, Leases: leases, LeaseTTL: time.Minute, ModelSteps: models, Tools: tools,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &lifecycleControlEnv{t: t, ctrl: ctrl, tasks: fake, store: st, suspended: suspended, models: models, tools: tools}
}

// TestSuspendedOwnerWorkerFramesAreRefusedWithoutSideEffectOrCharge proves that
// after an owner is suspended a still-held worker lease cannot renew, snapshot,
// model-step, tool-batch/advance, event/compaction or terminal-write: every
// frame is refused by the Task fence/identity gate before any runner, upstream
// call, charge or durable write. Pending approval and receipt evidence stay
// intact and cleanup retains the live run's marker.
func TestSuspendedOwnerWorkerFramesAreRefusedWithoutSideEffectOrCharge(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	env := newLifecycleControlEnv(t, now)
	st := env.store

	sent, err := st.SendFirst(ctx, store.SendInput{
		UserID: "alice", ScopeType: "drama", ScopeID: "work_01", IdempotencyKey: "susp-worker-1",
		Fingerprint: "fp-susp-worker-1", Text: "hello", DefinitionID: "platform.agent", DefinitionVersion: 1,
		ModelID: "model_a", SkillIDsJSON: "[]", SelectionsJSON: "[]", Mode: "queue",
	})
	if err != nil {
		t.Fatalf("SendFirst: %v", err)
	}
	if err := st.CreateRun(ctx, store.Run{ID: "run_susp_worker", SessionID: sent.SessionID, UserID: "alice",
		MessageID: sent.MessageID, ScopeType: "drama", ScopeID: "work_01", DefinitionID: "platform.agent", DefinitionVersion: 1}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	snapshot := `{"run_id":"run_susp_worker","session_id":"` + sent.SessionID + `","owner_user_id":"alice","model":{"id":"model_a","max_output_tokens":128},"tools":[]}`
	if err := st.SaveRunSnapshot(ctx, "alice", "run_susp_worker", snapshot); err != nil {
		t.Fatalf("SaveRunSnapshot: %v", err)
	}
	expires := now.Add(time.Minute)
	env.tasks.claim = taskapi.Claim{
		Lease: taskapi.Lease{TaskID: "task_susp_worker", WorkerID: "worker-1", UserID: "alice", Epoch: 2,
			ExpiresAt: expires, TargetKind: "agent", TargetID: "alice"},
		Task: taskapi.ExecutionTask{TaskID: "task_susp_worker", ConsumerKind: "agent", Capability: "agent.run",
			TaskType: "agent_run", BusinessRef: "run_susp_worker", TargetKind: "agent", TargetID: "alice"},
	}
	claim, err := env.ctrl.Claim(ctx, "worker-1", 2)
	if err != nil || claim.Claim == nil {
		t.Fatalf("active Claim: %+v %v", claim, err)
	}
	lease := Lease{RunID: "run_susp_worker", LeaseID: "task_susp_worker", Fence: 2}
	env.tasks.fenceLease = taskapi.Lease{TaskID: "task_susp_worker", WorkerID: "worker-1", UserID: "alice", Epoch: 2,
		ExpiresAt: expires, TargetKind: "agent", TargetID: "alice"}
	env.tasks.renewLease = taskapi.Lease{TaskID: "task_susp_worker", WorkerID: "worker-1", UserID: "alice", Epoch: 2,
		ExpiresAt: now.Add(2 * time.Minute), TargetKind: "agent", TargetID: "alice"}

	// The run is running with a pending approval and an unresolved receipt
	// intent when the owner is suspended.
	approval, err := st.CreateApproval(ctx, store.Approval{ID: "appr_susp_worker", OwnerUserID: "alice",
		RunID: "run_susp_worker", OperationID: "op_1", TargetKind: "drama", TargetID: "work_01",
		DefinitionID: "platform.agent", DefinitionVersion: 1, ToolName: "critique.review.start",
		ToolVersion: 1, CallDigest: "call-digest", BindingDigest: "binding-digest", ExpiresAt: now.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.BeginReceipt(ctx, store.Receipt{OperationKey: "op_susp_worker", OwnerUserID: "alice",
		RunID: "run_susp_worker", CallID: "call_1", ToolName: "critique.review.start", ToolVersion: 1,
		RequestDigest: "sha256:susp-worker"}); err != nil {
		t.Fatal(err)
	}
	env.suspended.Store(true)

	assertForbidden := func(name string, err error) {
		t.Helper()
		var fe *FrameError
		if !errors.As(err, &fe) || fe.Code != agentprotocol.CodeForbidden {
			t.Fatalf("%s after suspension = %v, want forbidden frame", name, err)
		}
	}

	// Control Task claim must not hand a lease to the worker.
	claimAfter, err := env.ctrl.Claim(ctx, "worker-1", 2)
	assertForbidden("Claim", err)
	if claimAfter.Claim != nil {
		t.Fatalf("suspended Claim returned a lease: %+v", claimAfter.Claim)
	}
	_, err = env.ctrl.Renew(ctx, "worker-1", lease)
	assertForbidden("Renew", err)
	_, err = env.ctrl.Snapshot(ctx, "worker-1", lease)
	assertForbidden("Snapshot", err)
	assertForbidden("GuardWrite", env.ctrl.GuardWrite(ctx, "worker-1", lease))
	_, err = env.ctrl.Cancel(ctx, "worker-1", lease, "stop")
	assertForbidden("Cancel", err)

	_, err = env.ctrl.ModelStep(ctx, "worker-1", ModelStepRequest{Lease: lease, StepID: "step_1",
		Request: json.RawMessage(`{"messages":[{"role":"user","content":"hi"}]}`)})
	assertForbidden("ModelStep", err)
	_, err = env.ctrl.ToolBatch(ctx, "worker-1", ToolBatchRequest{Lease: lease, BatchID: "batch_1", StepID: "step_1",
		Calls: []ToolCall{{CallID: "call_1", Name: "critique.review.start", Args: json.RawMessage(`{"text":"x"}`)}}})
	assertForbidden("ToolBatch", err)
	_, err = env.ctrl.ToolAdvance(ctx, "worker-1", ToolAdvanceRequest{Lease: lease, BatchID: "batch_1", AfterIndex: 0})
	assertForbidden("ToolAdvance", err)
	_, err = env.ctrl.Events(ctx, "worker-1", EventsRequest{Lease: lease, Events: []store.WorkerEvent{
		{EventID: "evt_1", Kind: "text", Text: "late"}}})
	assertForbidden("Events", err)
	_, err = env.ctrl.Compaction(ctx, "worker-1", CompactionRequest{Lease: lease, CompactionID: "cmp_1",
		Checkpoint: CompactionCheckpoint{Summary: "s"}})
	assertForbidden("Compaction", err)
	_, err = env.ctrl.Terminal(ctx, "worker-1", TerminalRequest{Lease: lease, Status: "succeeded", FinalText: "done"})
	assertForbidden("Terminal", err)

	if env.models.count() != 0 || env.tasks.finishCalls != 0 || env.tasks.renewCalls != 0 {
		t.Fatalf("suspended frames reached side effects: model calls=%d finishes=%d renews=%d",
			env.models.count(), env.tasks.finishCalls, env.tasks.renewCalls)
	}
	if batches, advances := env.tools.count(); batches != 0 || advances != 0 {
		t.Fatalf("suspended tool frames reached the runner: batches=%d advances=%d", batches, advances)
	}
	run, err := st.GetRun(ctx, "alice", "run_susp_worker")
	if err != nil || run.Status != "running" || run.LatestSeq == 0 {
		t.Fatalf("suspended frames changed the run: %+v %v", run, err)
	}
	if got, err := st.GetApproval(ctx, "alice", approval.ID); err != nil || got.Status != "pending" {
		t.Fatalf("pending approval evidence changed: %+v %v", got, err)
	}
	if got, err := st.GetReceipt(ctx, "alice", "op_susp_worker"); err != nil || got.Status != "intent" {
		t.Fatalf("receipt intent evidence changed: %+v %v", got, err)
	}

	// Cleanup must retain the live run, its pending approval and its intent
	// while the account is suspended (cleanup never re-authorizes the owner).
	if _, err := st.SoftDeleteSession(ctx, "alice", sent.SessionID); err != nil {
		t.Fatalf("SoftDeleteSession: %v", err)
	}
	if cleaned, err := st.CleanupDeletedSessions(ctx, 10); err != nil || cleaned != 0 {
		t.Fatalf("cleanup while live with pending evidence: cleaned=%d err=%v", cleaned, err)
	}
	if _, err := st.GetRun(ctx, "alice", "run_susp_worker"); err != nil {
		t.Fatalf("cleanup dropped the live run: %v", err)
	}
	if _, err := st.GetReceipt(ctx, "alice", "op_susp_worker"); err != nil {
		t.Fatalf("cleanup dropped the receipt intent: %v", err)
	}
	if _, err := st.GetApproval(ctx, "alice", approval.ID); err != nil {
		t.Fatalf("cleanup dropped the pending approval: %v", err)
	}

	// Re-activation restores the normal worker path: the same lease can model
	// step again, proving the suspension gate (not a lost lease) was the block.
	env.suspended.Store(false)
	out, err := env.ctrl.ModelStep(ctx, "worker-1", ModelStepRequest{Lease: lease, StepID: "step_1",
		Request: json.RawMessage(`{"messages":[{"role":"user","content":"hi"}]}`)})
	if err != nil || out.StepID != "step_1" || env.models.count() != 1 {
		t.Fatalf("reactivated ModelStep = %+v err=%v model calls=%d", out, err, env.models.count())
	}
}

// TestRetryPendingControlLeaseReleasesConvergesIdempotently drives the exported
// maintenance sweep: a failed Finish stays durably pending, the next pass
// converges it once, and repeated passes write no further task terminal.
func TestRetryPendingControlLeaseReleasesConvergesIdempotently(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	env := newLifecycleControlEnv(t, now)
	st := env.store
	if err := st.CreateRun(ctx, store.Run{ID: "run_release_1", SessionID: "sess_r1", UserID: "alice",
		ScopeType: "drama", ScopeID: "work_01", DefinitionID: "platform.agent", DefinitionVersion: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.FinishRunTerminal(ctx, "alice", "run_release_1", store.TerminalInput{Status: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordControlLeaseRelease(ctx, store.ControlLeaseRelease{RunID: "run_release_1", UserID: "alice",
		TaskID: "task_release_1", WorkerID: "worker-1", Fence: 1, Status: "succeeded", State: "pending",
		LastCode: "finish_failed"}); err != nil {
		t.Fatal(err)
	}

	// First pass: Finish still fails. The failure is recorded as pending (attempt
	// 2), not dropped, and no Task terminal is reachable yet.
	env.tasks.finishErr = errors.New("task store unavailable")
	converged, err := env.ctrl.RetryPendingControlLeaseReleases(ctx, 10)
	if err != nil || converged != 0 {
		t.Fatalf("failing pass: converged=%d err=%v", converged, err)
	}
	pending, err := st.ListPendingControlLeaseReleases(ctx, 10)
	if err != nil || len(pending) != 1 || pending[0].Attempt != 2 || pending[0].RunID != "run_release_1" {
		t.Fatalf("pending trace after failed release = %+v %v", pending, err)
	}
	if env.tasks.finishCalls != 1 {
		t.Fatalf("finish calls after failing pass = %d, want 1", env.tasks.finishCalls)
	}

	// Second pass: Finish succeeds once and the durable trace converges.
	env.tasks.finishErr = nil
	converged, err = env.ctrl.RetryPendingControlLeaseReleases(ctx, 10)
	if err != nil || converged != 1 {
		t.Fatalf("converging pass: converged=%d err=%v", converged, err)
	}
	if pending, err := st.ListPendingControlLeaseReleases(ctx, 10); err != nil || len(pending) != 0 {
		t.Fatalf("pending traces after convergence = %+v %v", pending, err)
	}
	if env.tasks.finishCalls != 2 {
		t.Fatalf("finish calls after convergence = %d, want 2", env.tasks.finishCalls)
	}
	events, err := st.ListRunEventsAfter(ctx, "alice", "run_release_1", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	releases := 0
	lastRelease := ""
	for _, ev := range events {
		if ev.Kind == "control_lease_release" {
			releases++
			lastRelease = ev.PayloadJSON
		}
	}
	if releases != 3 || !jsonHasString(lastRelease, "state", "released") {
		t.Fatalf("release trace releases=%d last=%s, want pending,pending,released", releases, lastRelease)
	}

	// Third pass has nothing pending: it must not call Finish again or append a
	// second terminal/release trace (no double settle/refund writes exist here).
	converged, err = env.ctrl.RetryPendingControlLeaseReleases(ctx, 10)
	if err != nil || converged != 0 || env.tasks.finishCalls != 2 {
		t.Fatalf("idempotent pass: converged=%d err=%v finishCalls=%d", converged, err, env.tasks.finishCalls)
	}
	eventsAfter, err := st.ListRunEventsAfter(ctx, "alice", "run_release_1", 0, 100)
	if err != nil || len(eventsAfter) != len(events) {
		t.Fatalf("idempotent pass appended events: %d -> %d (%v)", len(events), len(eventsAfter), err)
	}
}

// TestRetryPendingControlLeaseReleasesIsBounded pins the attempt budget: a
// permanently failing release becomes "abandoned" exactly at the bound, leaves
// the pending set, and a later sweep never calls Finish again.
func TestRetryPendingControlLeaseReleasesIsBounded(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	env := newLifecycleControlEnv(t, now)
	st := env.store
	if err := st.CreateRun(ctx, store.Run{ID: "run_release_bounded", SessionID: "sess_rb", UserID: "alice",
		ScopeType: "drama", ScopeID: "work_01", DefinitionID: "platform.agent", DefinitionVersion: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.FinishRunTerminal(ctx, "alice", "run_release_bounded", store.TerminalInput{Status: "failed"}); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordControlLeaseRelease(ctx, store.ControlLeaseRelease{RunID: "run_release_bounded", UserID: "alice",
		TaskID: "task_release_bounded", WorkerID: "worker-1", Fence: 1, Status: "failed", State: "pending",
		LastCode: "finish_failed"}); err != nil {
		t.Fatal(err)
	}
	env.tasks.finishErr = errors.New("task store unavailable")
	// The seeded trace is attempt 1; attempts 2..7 stay pending and the eighth
	// attempt records the bounded "abandoned" outcome.
	for i := 0; i < 6; i++ {
		if converged, err := env.ctrl.RetryPendingControlLeaseReleases(ctx, 10); err != nil || converged != 0 {
			t.Fatalf("bounded retry %d: converged=%d err=%v", i+1, converged, err)
		}
	}
	if converged, err := env.ctrl.RetryPendingControlLeaseReleases(ctx, 10); err != nil || converged != 1 {
		t.Fatalf("attempt-budget pass: converged=%d err=%v, want 1 abandoned", converged, err)
	}
	if pending, err := st.ListPendingControlLeaseReleases(ctx, 10); err != nil || len(pending) != 0 {
		t.Fatalf("pending after attempt budget = %+v %v", pending, err)
	}
	// The seeded trace was attempt 1; the loop above made seven Finish calls
	// (attempts 2..8), the last of which recorded "abandoned".
	if env.tasks.finishCalls != 7 {
		t.Fatalf("finish calls after 7 retry passes = %d, want 7", env.tasks.finishCalls)
	}
	events, err := st.ListRunEventsAfter(ctx, "alice", "run_release_bounded", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	lastRelease := ""
	for _, ev := range events {
		if ev.Kind == "control_lease_release" {
			lastRelease = ev.PayloadJSON
		}
	}
	if !jsonHasString(lastRelease, "state", "abandoned") || !jsonHasString(lastRelease, "last_code", "finish_failed") {
		t.Fatalf("final bounded trace = %s, want abandoned/finish_failed", lastRelease)
	}
	// A later sweep finds no pending row and never calls Finish again.
	if converged, err := env.ctrl.RetryPendingControlLeaseReleases(ctx, 10); err != nil || converged != 0 || env.tasks.finishCalls != 7 {
		t.Fatalf("post-budget sweep: converged=%d err=%v finishCalls=%d", converged, err, env.tasks.finishCalls)
	}
}

func jsonHasString(payload, key, want string) bool {
	var doc map[string]any
	if err := json.Unmarshal([]byte(payload), &doc); err != nil {
		return false
	}
	got, ok := doc[key].(string)
	return ok && got == want
}
