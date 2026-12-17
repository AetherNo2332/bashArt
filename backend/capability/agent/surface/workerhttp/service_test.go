package workerhttp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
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
	claim      taskapi.Claim
	claimErr   error
	renewLease taskapi.Lease
	renewErr   error
	fenceLease taskapi.Lease
	fenceErr   error
	claimCalls int
	renewCalls int
	fenceCalls int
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
