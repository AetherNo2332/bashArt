package workerhttp

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/agent/store"
	"bashart/backend/capability/agent/tasklease"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/agentprotocol"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

type fakeControlTasks struct {
	claim       taskapi.Claim
	claimErr    error
	renewLease  taskapi.Lease
	renewErr    error
	fenceLease  taskapi.Lease
	fenceErr    error
	claimCalls  int
	renewCalls  int
	fenceCalls  int
	finishCalls int
	finishState string
	finishNote  string
	finishErr   error
}

func (f *fakeControlTasks) ClaimScoped(_ context.Context, _, _, _, _ string, _ time.Duration) (taskapi.Claim, error) {
	f.claimCalls++
	if f.claimErr != nil {
		return taskapi.Claim{}, f.claimErr
	}
	return f.claim, nil
}
func (f *fakeControlTasks) RenewClaimed(_ context.Context, _ taskapi.Lease, _ time.Duration) (taskapi.Lease, error) {
	f.renewCalls++
	return f.renewLease, f.renewErr
}
func (f *fakeControlTasks) FenceClaimed(_ context.Context, _, _ string) (taskapi.Lease, error) {
	f.fenceCalls++
	return f.fenceLease, f.fenceErr
}
func (f *fakeControlTasks) CompleteClaimed(_ context.Context, lease taskapi.Lease, completion taskapi.Completion) error {
	f.finishCalls++
	f.finishState = completion.Status
	f.finishNote = lease.TaskID + "/" + lease.WorkerID
	return f.finishErr
}
func (f *fakeControlTasks) FailClaimed(_ context.Context, lease taskapi.Lease, status, reason string) error {
	f.finishCalls++
	f.finishState = status
	f.finishNote = lease.TaskID + "/" + lease.WorkerID + ":" + reason
	return f.finishErr
}

func newStoreControl(t *testing.T, now time.Time) (*StoreControl, *fakeControlTasks, *store.S) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agent-http.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(context.Background(), db, "sqlite"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	idSeq := 0
	st, err := store.New(store.Deps{
		DB: store.WrapSQL(db), Dialect: store.SQLite, Now: func() time.Time { return now },
		NewID: func() (string, error) {
			idSeq++
			return fmt.Sprintf("id-%04d", idSeq), nil
		},
		OwnerGate:    workerOwnerGate{},
		RunOccupancy: workerRunOccupancy{},
	})
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeControlTasks{}
	leases, err := tasklease.New(tasklease.Deps{Tasks: fake,
		Authorize: func(context.Context, string, string, string) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	ctrl, err := NewStoreControl(StoreControlDeps{Store: st, Leases: leases, LeaseTTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	return ctrl, fake, st
}

func TestStoreControlClaimRenewSnapshotCancelUseTrustedLease(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 6, 0, 0, 0, time.UTC)
	ctrl, fake, st := newStoreControl(t, now)
	run := store.Run{ID: "run_01", SessionID: "sess_01", UserID: "alice", ScopeType: "canvas",
		ScopeID: "c1", DefinitionID: "def_canvas", DefinitionVersion: 1}
	if err := st.CreateRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveRunSnapshot(ctx, "alice", "run_01", `{"run_id":"run_01","session_id":"sess_01"}`); err != nil {
		t.Fatal(err)
	}
	expires := now.Add(time.Minute)
	fake.claim = taskapi.Claim{
		Lease: taskapi.Lease{TaskID: "task_01", WorkerID: "worker-1", UserID: "alice", Epoch: 2,
			ExpiresAt: expires, TargetKind: "agent", TargetID: "alice"},
		Task: taskapi.ExecutionTask{TaskID: "task_01", ConsumerKind: "agent", Capability: "agent.run",
			TaskType: "agent_run", BusinessRef: "run_01", TargetKind: "agent", TargetID: "alice"},
	}
	claim, err := ctrl.Claim(ctx, "worker-1", 2)
	if err != nil || claim.Claim == nil {
		t.Fatalf("Claim: %+v %v", claim, err)
	}
	if claim.Claim.RunID != "run_01" || claim.Claim.LeaseID != "task_01" || claim.Claim.Fence != 2 || !claim.Claim.LeaseExpiresAt.Equal(expires) {
		t.Fatalf("claim mapping = %+v", claim.Claim)
	}
	fake.claimErr = taskapi.ErrNoTask
	if empty, err := ctrl.Claim(ctx, "worker-1", 2); err != nil || empty.Claim != nil {
		t.Fatalf("empty claim: %+v %v", empty, err)
	}
	fake.claimErr = nil

	lease := Lease{RunID: "run_01", LeaseID: "task_01", Fence: 2}
	fake.fenceLease = taskapi.Lease{TaskID: "task_01", WorkerID: "worker-1", UserID: "alice", Epoch: 2,
		ExpiresAt: expires, TargetKind: "agent", TargetID: "alice"}
	snap, err := ctrl.Snapshot(ctx, "worker-1", lease)
	if err != nil || string(snap.Snapshot) != `{"run_id":"run_01","session_id":"sess_01"}` {
		t.Fatalf("Snapshot: %s %v", snap.Snapshot, err)
	}
	badLease := lease
	badLease.Fence = 1
	var fe *FrameError
	if _, err := ctrl.Snapshot(ctx, "worker-1", badLease); !errors.As(err, &fe) || fe.Code != agentprotocol.CodeLeaseLost {
		t.Fatalf("stale fence must map lease_lost: %v", err)
	}

	fake.renewLease = taskapi.Lease{TaskID: "task_01", WorkerID: "worker-1", UserID: "alice", Epoch: 2,
		ExpiresAt: now.Add(5 * time.Minute), CancelRequested: true, TargetKind: "agent", TargetID: "alice"}
	renewed, err := ctrl.Renew(ctx, "worker-1", lease)
	if err != nil || !renewed.CancelRequested || !renewed.LeaseExpiresAt.Equal(now.Add(5*time.Minute)) {
		t.Fatalf("Renew: %+v %v", renewed, err)
	}

	result, err := ctrl.Cancel(ctx, "worker-1", lease, "user stopped")
	if err != nil || result.Status != "canceled" {
		t.Fatalf("Cancel: %+v %v", result, err)
	}
	got, _ := st.GetRun(ctx, "alice", "run_01")
	if got.Status != "canceled" {
		t.Fatalf("run status after cancel = %q", got.Status)
	}
	// Second cancel is the same terminal state.
	result, err = ctrl.Cancel(ctx, "worker-1", lease, "again")
	if err != nil || result.Status != "canceled" {
		t.Fatalf("second Cancel: %+v %v", result, err)
	}

	// A claimed control lease must point at an existing run.
	fake.claim.Task.BusinessRef = "run_missing"
	if _, err := ctrl.Claim(ctx, "worker-1", 2); !errors.As(err, &fe) || fe.Code != agentprotocol.CodeRunNotFound {
		t.Fatalf("claim for missing run: %v", err)
	}
}

func TestStoreControlWriteGateRejectsWrongWorkerRunAndTerminalState(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 6, 0, 0, 0, time.UTC)
	ctrl, fake, st := newStoreControl(t, now)
	for _, id := range []string{"run_gate_a", "run_gate_b"} {
		if err := st.CreateRun(ctx, store.Run{ID: id, SessionID: "sess_" + id, UserID: "alice",
			ScopeType: "drama", ScopeID: "w1", DefinitionID: "def_test", DefinitionVersion: 1}); err != nil {
			t.Fatal(err)
		}
		if err := st.SaveRunSnapshot(ctx, "alice", id, `{"run_id":"`+id+`"}`); err != nil {
			t.Fatal(err)
		}
	}
	expires := now.Add(time.Minute)
	fake.claim = taskapi.Claim{
		Lease: taskapi.Lease{TaskID: "task_gate_a", WorkerID: "worker-1", UserID: "alice", Epoch: 4,
			ExpiresAt: expires, TargetKind: "agent", TargetID: "alice"},
		Task: taskapi.ExecutionTask{TaskID: "task_gate_a", ConsumerKind: "agent", Capability: "agent.run",
			TaskType: "agent_run", BusinessRef: "run_gate_a", TargetKind: "agent", TargetID: "alice"},
	}
	claim, err := ctrl.Claim(ctx, "worker-1", 2)
	if err != nil || claim.Claim == nil {
		t.Fatalf("Claim: %+v %v", claim, err)
	}
	run, _ := st.GetRun(ctx, "alice", "run_gate_a")
	if run.Status != "running" || run.StartedAt == nil {
		t.Fatalf("claim must mark the run running once: %+v", run)
	}
	if taskID, err := st.GetRunControlTask(ctx, "alice", "run_gate_a"); err != nil || taskID != "task_gate_a" {
		t.Fatalf("claim must durably bind its control task when the association was missing: %q %v", taskID, err)
	}
	lease := Lease{RunID: "run_gate_a", LeaseID: "task_gate_a", Fence: 4}
	fake.fenceLease = taskapi.Lease{TaskID: "task_gate_a", WorkerID: "worker-1", UserID: "alice", Epoch: 4,
		ExpiresAt: expires, TargetKind: "agent", TargetID: "alice"}
	if err := ctrl.GuardWrite(ctx, "worker-1", lease); err != nil {
		t.Fatalf("valid write gate: %v", err)
	}
	var fe *FrameError
	if err := ctrl.GuardWrite(ctx, "worker-2", lease); !errors.As(err, &fe) || fe.Code != agentprotocol.CodeForbidden {
		t.Fatalf("forged worker must be forbidden: %v", err)
	}
	otherRun := lease
	otherRun.RunID = "run_gate_b"
	if err := ctrl.GuardWrite(ctx, "worker-1", otherRun); !errors.As(err, &fe) || fe.Code != agentprotocol.CodeForbidden {
		t.Fatalf("same-owner other run must be forbidden: %v", err)
	}
	otherLease := lease
	otherLease.LeaseID = "task_other"
	if err := ctrl.GuardWrite(ctx, "worker-1", otherLease); !errors.As(err, &fe) || fe.Code != agentprotocol.CodeForbidden {
		t.Fatalf("a lease id not bound to the run must be forbidden: %v", err)
	}
	// A valid lease stops writing once the run is terminal; the same Terminal
	// CAS keeps a later old-epoch write out via Task's fence.
	if err := st.FinishRun(ctx, "alice", "run_gate_a", "succeeded"); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.GuardWrite(ctx, "worker-1", lease); !errors.As(err, &fe) || fe.Code != agentprotocol.CodeLeaseLost {
		t.Fatalf("write after terminal must be lease_lost: %v", err)
	}
	if _, err := ctrl.Renew(ctx, "worker-1", lease); !errors.As(err, &fe) || fe.Code != agentprotocol.CodeLeaseLost {
		t.Fatalf("renew after terminal must be lease_lost: %v", err)
	}
	if _, err := ctrl.Snapshot(ctx, "worker-1", lease); !errors.As(err, &fe) || fe.Code != agentprotocol.CodeLeaseLost {
		t.Fatalf("snapshot after terminal must be lease_lost: %v", err)
	}
	// Cancel stays idempotent and reports the already-existing terminal.
	result, err := ctrl.Cancel(ctx, "worker-1", lease, "late")
	if err != nil || result.Status != "terminal" {
		t.Fatalf("cancel after terminal: %+v %v", result, err)
	}
}

type recordingModelRunner struct {
	calls int
	in    ModelStepInput
	out   ModelStepOutput
	err   error
}

func (r *recordingModelRunner) ModelStep(_ context.Context, in ModelStepInput) (ModelStepOutput, error) {
	r.calls++
	r.in = in
	if r.err != nil {
		return ModelStepOutput{}, r.err
	}
	return r.out, nil
}

func newRuntimeControl(t *testing.T, now time.Time) (*StoreControl, *fakeControlTasks, *store.S, Lease) {
	t.Helper()
	ctrl, fake, st := newStoreControl(t, now)
	ctx := context.Background()
	if err := st.CreateRun(ctx, store.Run{ID: "run_rt", SessionID: "sess_rt", UserID: "alice",
		ScopeType: "drama", ScopeID: "w1", DefinitionID: "def_test", DefinitionVersion: 1}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveRunSnapshot(ctx, "alice", "run_rt",
		`{"run_id":"run_rt","session_id":"sess_rt","owner_user_id":"alice","model":{"id":"model_a","context_window":8192,"max_output_tokens":512},"tools":[{"name":"critique.report.read","version":1,"input_schema":{"type":"object"},"write":false,"approval":"none"}]}`); err != nil {
		t.Fatal(err)
	}
	expires := now.Add(time.Minute)
	fake.claim = taskapi.Claim{
		Lease: taskapi.Lease{TaskID: "task_rt", WorkerID: "worker-1", UserID: "alice", Epoch: 2,
			ExpiresAt: expires, TargetKind: "agent", TargetID: "alice"},
		Task: taskapi.ExecutionTask{TaskID: "task_rt", ConsumerKind: "agent", Capability: "agent.run",
			TaskType: "agent_run", BusinessRef: "run_rt", TargetKind: "agent", TargetID: "alice"},
	}
	if _, err := ctrl.Claim(ctx, "worker-1", 2); err != nil {
		t.Fatalf("Claim: %v", err)
	}
	fake.fenceLease = taskapi.Lease{TaskID: "task_rt", WorkerID: "worker-1", UserID: "alice", Epoch: 2,
		ExpiresAt: expires, TargetKind: "agent", TargetID: "alice"}
	return ctrl, fake, st, Lease{RunID: "run_rt", LeaseID: "task_rt", Fence: 2}
}

func TestStoreControlModelStepUsesFrozenModelAndValidatesRequest(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 6, 0, 0, 0, time.UTC)
	ctrl, _, st, lease := newRuntimeControl(t, now)
	runner := &recordingModelRunner{out: ModelStepOutput{StepID: "step_1", Text: "hello",
		Usage: ModelUsage{InputTokens: 5, OutputTokens: 2}, StopReason: "stop", CostMicrocredits: 12}}
	ctrl.modelSteps = runner
	raw := json.RawMessage(`{"messages":[{"role":"user","content":"hi"}]}`)
	res, err := ctrl.ModelStep(ctx, "worker-1", ModelStepRequest{Lease: lease, StepID: "step_1", StepIndex: 0, Request: raw})
	if err != nil {
		t.Fatalf("ModelStep: %v", err)
	}
	if res.StepID != "step_1" || res.Status != "completed" || res.Text != "hello" ||
		res.Usage.InputTokens != 5 || res.Usage.OutputTokens != 2 || res.StopReason != "stop" ||
		res.CostMicrocredits != 12 || len(res.ToolCalls) != 0 {
		t.Fatalf("model-step result = %+v", res)
	}
	if runner.calls != 1 || runner.in.OwnerUserID != "alice" || runner.in.RunID != "run_rt" ||
		runner.in.WorkerID != "worker-1" || runner.in.ModelID != "model_a" || runner.in.MaxOutputTokens != 512 ||
		runner.in.StepID != "step_1" || runner.in.StepIndex != 0 {
		t.Fatalf("runner input = %+v calls=%d", runner.in, runner.calls)
	}
	if !strings.Contains(string(runner.in.RequestJSON), `"max_output_tokens":512`) {
		t.Fatalf("frozen max output was not injected into the canonical request: %s", runner.in.RequestJSON)
	}
	// Requested max output above the frozen snapshot limit is refused before
	// any runner/Task/provider work.
	tooBig := json.RawMessage(`{"messages":[{"role":"user","content":"hi"}],"max_output_tokens":513}`)
	if _, err := ctrl.ModelStep(ctx, "worker-1", ModelStepRequest{Lease: lease, StepID: "step_2", StepIndex: 1, Request: tooBig}); !isFrameError(err, agentprotocol.CodeInvalidValue) {
		t.Fatalf("over-limit max_output_tokens: %v", err)
	}
	if runner.calls != 1 {
		t.Fatalf("rejected request reached the runner: %d", runner.calls)
	}
	// The frozen tools list is part of the canonical request passed to the
	// model port (tool-call execution itself belongs to the R09 tool port).
	withTools := json.RawMessage(`{"messages":[{"role":"user","content":"hi"}],"tools":["critique.report.read"]}`)
	runner.out.StepID = "step_3"
	if _, err := ctrl.ModelStep(ctx, "worker-1", ModelStepRequest{Lease: lease, StepID: "step_3", StepIndex: 2, Request: withTools}); err != nil {
		t.Fatalf("tool-name request canonicalization: %v", err)
	}
	if runner.calls != 2 || !strings.Contains(string(runner.in.RequestJSON), `"tools":["critique.report.read"]`) {
		t.Fatalf("tools were not preserved in the canonical request: calls=%d %s", runner.calls, runner.in.RequestJSON)
	}
	stale := lease
	stale.Fence = 1
	if _, err := ctrl.ModelStep(ctx, "worker-1", ModelStepRequest{Lease: stale, StepID: "step_4", StepIndex: 3, Request: raw}); !isFrameError(err, agentprotocol.CodeLeaseLost) {
		t.Fatalf("stale lease model-step: %v", err)
	}
	if err := st.FinishRun(ctx, "alice", "run_rt", "succeeded"); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.ModelStep(ctx, "worker-1", ModelStepRequest{Lease: lease, StepID: "step_5", StepIndex: 4, Request: raw}); !isFrameError(err, agentprotocol.CodeLeaseLost) {
		t.Fatalf("model-step after terminal: %v", err)
	}
	if runner.calls != 2 {
		t.Fatalf("terminal/stale requests reached the runner: %d", runner.calls)
	}
}

func isFrameError(err error, code string) bool {
	var fe *FrameError
	return errors.As(err, &fe) && fe.Code == code
}

func TestStoreControlTerminalEventsCompactionPersist(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 6, 0, 0, 0, time.UTC)
	ctrl, fake, st, lease := newRuntimeControl(t, now)
	events := []store.WorkerEvent{{EventID: "evt_1", Kind: "text_delta", Text: "hi"}}
	ev, err := ctrl.Events(ctx, "worker-1", EventsRequest{Lease: lease, Events: events})
	if err != nil || ev.Accepted != 1 || ev.LatestSeq != 2 { // seq 1 is the control_task association
		t.Fatalf("Events: %+v %v", ev, err)
	}
	if got, _ := st.GetRun(ctx, "alice", "run_rt"); got.ConfirmedSeq != 2 || got.LatestSeq != 2 {
		t.Fatalf("confirmed/latest after events = %+v", got)
	}
	if replay, err := ctrl.Events(ctx, "worker-1", EventsRequest{Lease: lease, Events: events}); err != nil || replay.Accepted != 1 || replay.LatestSeq != 2 {
		t.Fatalf("event replay: %+v %v", replay, err)
	}
	cmp := CompactionRequest{Lease: lease, CompactionID: "cmp_1", Reason: "manual",
		Checkpoint: CompactionCheckpoint{Summary: "short", ReplacesThroughIndex: 2, TokensBefore: 100, TokensAfter: 20}}
	cr, err := ctrl.Compaction(ctx, "worker-1", cmp)
	if err != nil || cr.Status != "accepted" || cr.CheckpointID != "cmp_1" || cr.CompactionID != "cmp_1" {
		t.Fatalf("Compaction: %+v %v", cr, err)
	}
	cmp.Checkpoint.Summary = "changed"
	if stale, err := ctrl.Compaction(ctx, "worker-1", cmp); err != nil || stale.Status != "stale" || stale.CheckpointID != "" {
		t.Fatalf("stale compaction: %+v %v", stale, err)
	}
	if cp, ok, _ := st.GetRunCheckpoint(ctx, "alice", "run_rt"); !ok || cp.CheckpointID != "cmp_1" || cp.Summary != "short" {
		t.Fatalf("checkpoint after stale attempt = %+v ok=%v", cp, ok)
	}
	// Advance confirmed_seq via a new accepted event before a newer checkpoint.
	if _, err := ctrl.Events(ctx, "worker-1", EventsRequest{Lease: lease, Events: []store.WorkerEvent{{EventID: "evt_2", Kind: "status", Status: "running"}}}); err != nil {
		t.Fatal(err)
	}
	cmp2 := CompactionRequest{Lease: lease, CompactionID: "cmp_2", Reason: "overflow",
		Checkpoint: CompactionCheckpoint{Summary: "new", ReplacesThroughIndex: 4, TokensBefore: 120, TokensAfter: 30}}
	if cr, err := ctrl.Compaction(ctx, "worker-1", cmp2); err != nil || cr.Status != "accepted" || cr.CheckpointID != "cmp_2" {
		t.Fatalf("second compaction: %+v %v", cr, err)
	}
	term := TerminalRequest{Lease: lease, Status: "failed", FinalText: "partial",
		Error: &TerminalErr{Code: agentprotocol.CodeInternal, Message: "boom", Retryable: true},
		Usage: &TerminalUse{InputTokens: 10, OutputTokens: 3, CachedTokens: 1, CacheWriteTokens: 2}}
	tr, err := ctrl.Terminal(ctx, "worker-1", term)
	if err != nil || tr.Status != "failed" || tr.Duplicate {
		t.Fatalf("Terminal: %+v %v", tr, err)
	}
	if fake.finishCalls != 1 || fake.finishState != "failed" || !strings.HasPrefix(fake.finishNote, "task_rt/worker-1:") {
		t.Fatalf("terminal did not release the control task lease: %+v", fake)
	}
	got, _ := st.GetRun(ctx, "alice", "run_rt")
	if got.Status != "failed" || got.ErrorCode != agentprotocol.CodeInternal || got.ErrorMessage != "boom" ||
		!got.ErrorRetryable || got.CompletedAt == nil {
		t.Fatalf("terminal run = %+v", got)
	}
	if tr2, err := ctrl.Terminal(ctx, "worker-1", term); err != nil || !tr2.Duplicate || tr2.Status != "failed" {
		t.Fatalf("duplicate terminal: %+v %v", tr2, err)
	}
	if fake.finishCalls != 2 {
		t.Fatalf("duplicate terminal did not retry control lease release: calls=%d", fake.finishCalls)
	}
	// An already-terminal control Task on the duplicate path is harmless.
	fake.finishErr = taskapi.ErrLeaseLost
	if tr3, err := ctrl.Terminal(ctx, "worker-1", term); err != nil || !tr3.Duplicate {
		t.Fatalf("duplicate terminal with released task: %+v %v", tr3, err)
	}
	fake.finishErr = nil
	conflict := term
	conflict.Status = "succeeded"
	conflict.Error = nil
	if _, err := ctrl.Terminal(ctx, "worker-1", conflict); !isFrameError(err, agentprotocol.CodeLeaseLost) {
		t.Fatalf("conflicting terminal: %v", err)
	}
	if _, err := ctrl.Events(ctx, "worker-1", EventsRequest{Lease: lease, Events: events}); !isFrameError(err, agentprotocol.CodeLeaseLost) {
		t.Fatalf("events after terminal: %v", err)
	}
	if _, err := ctrl.Compaction(ctx, "worker-1", cmp2); !isFrameError(err, agentprotocol.CodeLeaseLost) {
		t.Fatalf("compaction after terminal: %v", err)
	}
}

func TestStoreControlClaimOfTerminalRunReleasesControlTaskLease(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 6, 0, 0, 0, time.UTC)
	ctrl, fake, st := newStoreControl(t, now)
	if err := st.CreateRun(ctx, store.Run{ID: "run_term", SessionID: "sess_term", UserID: "alice",
		ScopeType: "drama", ScopeID: "w1", DefinitionID: "def_test", DefinitionVersion: 1, Status: "canceled"}); err != nil {
		t.Fatal(err)
	}
	expires := now.Add(time.Minute)
	fake.claim = taskapi.Claim{
		Lease: taskapi.Lease{TaskID: "task_term", WorkerID: "worker-1", UserID: "alice", Epoch: 3,
			ExpiresAt: expires, TargetKind: "agent", TargetID: "alice"},
		Task: taskapi.ExecutionTask{TaskID: "task_term", ConsumerKind: "agent", Capability: "agent.run",
			TaskType: "agent_run", BusinessRef: "run_term", TargetKind: "agent", TargetID: "alice"},
	}
	if _, err := ctrl.Claim(ctx, "worker-1", 2); !isFrameError(err, agentprotocol.CodeLeaseLost) {
		t.Fatalf("claim of terminal run error = %v, want lease_lost", err)
	}
	if fake.finishCalls != 1 || fake.finishState != "canceled" || !strings.HasPrefix(fake.finishNote, "task_term/worker-1") {
		t.Fatalf("terminal-run claim did not release control task: %+v", fake)
	}
}
