package workerhttp

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/agent/store"
	"bashart/backend/capability/agent/tasklease"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/agentprotocol"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

// recordingToolRunner proves whether the HTTP gate reached the tool runner.
// It never executes a side effect itself; the real runner is covered by the
// assembly SQLite tests.
type recordingToolRunner struct {
	mu           sync.Mutex
	batchCalls   int
	advanceCalls int
}

func (r *recordingToolRunner) ToolBatch(_ context.Context, in ToolBatchInput) (ToolBatchResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.batchCalls++
	return ToolBatchResult{BatchID: in.BatchID, Decisions: []ToolBatchDecision{}}, nil
}

func (r *recordingToolRunner) ToolAdvance(_ context.Context, in ToolAdvanceInput) (ToolAdvanceResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.advanceCalls++
	return ToolAdvanceResult{BatchID: in.BatchID, Status: "complete", NextIndex: 1,
		Results: []ToolResult{{CallID: "call_1", Status: "ok"}}}, nil
}

func (r *recordingToolRunner) counts() (batch, advance int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.batchCalls, r.advanceCalls
}

type toolAuthorizeGate struct {
	mu            sync.Mutex
	accountActive bool
	targetAllowed bool
	calls         []string
}

func (g *toolAuthorizeGate) authorize(_ context.Context, userID, targetKind, targetID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls = append(g.calls, userID+"/"+targetKind+"/"+targetID)
	if !g.accountActive {
		return errors.New("account is not active")
	}
	if !g.targetAllowed || userID != "alice" || targetKind != "drama" || targetID != "work_1" {
		return errors.New("target permission was withdrawn")
	}
	return nil
}

func (g *toolAuthorizeGate) set(accountActive, targetAllowed bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.accountActive, g.targetAllowed = accountActive, targetAllowed
}

func (g *toolAuthorizeGate) callCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.calls)
}

func TestStoreControlToolFramesRecheckCurrentAuthorizationAtExecutionTime(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agent-tools-gate.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	seq := 0
	st, err := store.New(store.Deps{DB: store.WrapSQL(db), Dialect: store.SQLite,
		Now: func() time.Time { return now }, NewID: func() (string, error) {
			seq++
			return fmt.Sprintf("id-%04d", seq), nil
		},
		OwnerGate:    workerOwnerGate{},
		RunOccupancy: workerRunOccupancy{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateRun(ctx, store.Run{ID: "run_gate", SessionID: "sess_gate", UserID: "alice",
		ScopeType: "drama", ScopeID: "work_1", DefinitionID: "def_tools", DefinitionVersion: 1}); err != nil {
		t.Fatal(err)
	}
	if err := st.BindRunControlTask(ctx, "alice", "run_gate", "task_gate"); err != nil {
		t.Fatal(err)
	}
	gate := &toolAuthorizeGate{accountActive: true, targetAllowed: true}
	fakeTasks := &fakeControlTasks{fenceLease: taskapi.Lease{
		TaskID: "task_gate", WorkerID: "worker-1", Epoch: 1, UserID: "alice",
		TargetKind: "drama", TargetID: "work_1", ExpiresAt: now.Add(time.Hour),
	}}
	leases, err := tasklease.New(tasklease.Deps{Tasks: fakeTasks, Authorize: gate.authorize})
	if err != nil {
		t.Fatal(err)
	}
	runner := &recordingToolRunner{}
	ctrl, err := NewStoreControl(StoreControlDeps{Store: st, Leases: leases, LeaseTTL: time.Minute, Tools: runner})
	if err != nil {
		t.Fatal(err)
	}
	lease := Lease{RunID: "run_gate", LeaseID: "task_gate", Fence: 1}
	batchReq := ToolBatchRequest{Lease: lease, BatchID: "batch_gate", StepID: "ms_1",
		Calls: []ToolCall{{CallID: "call_1", Name: "demo.echo.run", Args: json.RawMessage(`{}`)}}}
	advanceReq := ToolAdvanceRequest{Lease: lease, BatchID: "batch_gate", AfterIndex: 0}

	// 1. Current authorization passes: both frames reach the runner.
	if _, err := ctrl.ToolBatch(ctx, "worker-1", batchReq); err != nil {
		t.Fatalf("ToolBatch with current authorization: %v", err)
	}
	adv, err := ctrl.ToolAdvance(ctx, "worker-1", advanceReq)
	if err != nil || adv.Status != "complete" {
		t.Fatalf("ToolAdvance with current authorization = %+v %v", adv, err)
	}
	if batchCalls, advanceCalls := runner.counts(); batchCalls != 1 || advanceCalls != 1 {
		t.Fatalf("runner calls = batch %d advance %d", batchCalls, advanceCalls)
	}
	if gate.callCount() < 2 {
		t.Fatalf("authorization was not re-checked on every frame: %d", gate.callCount())
	}

	// 2. Target permission withdrawn before resume: the advance is denied at
	// execution time and the tool runner is never reached.
	gate.set(true, false)
	for name, call := range map[string]func() error{
		"tool-advance": func() error { _, err := ctrl.ToolAdvance(ctx, "worker-1", advanceReq); return err },
		"tool-batch":   func() error { _, err := ctrl.ToolBatch(ctx, "worker-1", batchReq); return err },
	} {
		err := call()
		var fe *FrameError
		if !errors.As(err, &fe) || fe.Code != agentprotocol.CodeForbidden {
			t.Fatalf("%s after target withdrawal = %v, want forbidden", name, err)
		}
	}
	if batchCalls, advanceCalls := runner.counts(); batchCalls != 1 || advanceCalls != 1 {
		t.Fatalf("runner reached after target withdrawal: batch %d advance %d", batchCalls, advanceCalls)
	}

	// 3. Account deactivated before resume: same denial, still no execution.
	gate.set(false, true)
	if _, err := ctrl.ToolAdvance(ctx, "worker-1", advanceReq); func() bool {
		var fe *FrameError
		return !errors.As(err, &fe) || fe.Code != agentprotocol.CodeForbidden
	}() {
		t.Fatalf("ToolAdvance after account deactivation = %v, want forbidden", err)
	}
	if batchCalls, advanceCalls := runner.counts(); batchCalls != 1 || advanceCalls != 1 {
		t.Fatalf("runner reached after account deactivation: batch %d advance %d", batchCalls, advanceCalls)
	}

	// 4. Execution-time cancellation (run terminal): an already approved call
	// cannot be started after the run is canceled.
	gate.set(true, true)
	if status, err := st.CancelRun(ctx, "alice", "run_gate", "canceled before tool execution"); err != nil || status != "canceled" {
		t.Fatalf("CancelRun = %q %v", status, err)
	}
	if _, err := ctrl.ToolAdvance(ctx, "worker-1", advanceReq); func() bool {
		var fe *FrameError
		return !errors.As(err, &fe) || fe.Code != agentprotocol.CodeLeaseLost
	}() {
		t.Fatalf("ToolAdvance after cancel = %v, want lease lost", err)
	}
	if batchCalls, advanceCalls := runner.counts(); batchCalls != 1 || advanceCalls != 1 {
		t.Fatalf("runner reached after cancel: batch %d advance %d", batchCalls, advanceCalls)
	}
}
