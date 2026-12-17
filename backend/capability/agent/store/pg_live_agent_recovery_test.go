//go:build pg_live

package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

// TestPG_Live_AgentRecoveryReadsAndControlLeaseReleaseTrace exercises the SQL
// added for R10 same-Run takeover: the explicit-limit recovery run list, the
// run receipt journal read, and the durable control-lease release trace with
// its latest-row lookup (no FOR UPDATE / advisory lock is used; latest_seq CAS
// and event kind ordering behave identically on PostgreSQL).
func TestPG_Live_AgentRecoveryReadsAndControlLeaseReleaseTrace(t *testing.T) {
	s, db, _ := openPGAgentStore(t)
	ctx := context.Background()
	sent, msg := pgSeedClaimed(t, s, "pg-recovery-reads-1")
	body := fmt.Sprintf(`{"run_id":"run_pg_rec_current","session_id":"%s"}`, sent.SessionID)
	current, err := s.StartRunForMessageWithSnapshot(ctx, "alice", sent.SessionID, msg.ID,
		Run{ID: "run_pg_rec_current"}, body)
	if err != nil {
		t.Fatalf("StartRunForMessageWithSnapshot: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := s.CreateRun(ctx, Run{ID: fmt.Sprintf("run_pg_rec_prior_%d", i), SessionID: sent.SessionID, UserID: "alice",
			ScopeType: "canvas", ScopeID: "canvas_01", MessageID: msg.ID, DefinitionID: "def_canvas", DefinitionVersion: 1}); err != nil {
			t.Fatalf("CreateRun prior %d: %v", i, err)
		}
	}
	// Explicit limit is honored without clamping; owner-scoped.
	runs, err := s.ListSessionRunsForRecovery(ctx, "alice", sent.SessionID, 2)
	if err != nil || len(runs) != 2 {
		t.Fatalf("ListSessionRunsForRecovery limit 2: len=%d err=%v", len(runs), err)
	}
	all, err := s.ListSessionRunsForRecovery(ctx, "alice", sent.SessionID, 202)
	if err != nil || len(all) != 4 {
		t.Fatalf("ListSessionRunsForRecovery all: len=%d err=%v", len(all), err)
	}
	if bob, err := s.ListSessionRunsForRecovery(ctx, "bob", sent.SessionID, 10); err != nil || len(bob) != 0 {
		t.Fatalf("cross-owner recovery list: %+v %v", bob, err)
	}
	if _, err := s.ListSessionRunsForRecovery(ctx, "alice", sent.SessionID, 0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("zero limit: %v", err)
	}

	// Receipts: intent and completed rows are visible for the owner's run only.
	if _, _, err := s.BeginReceipt(ctx, Receipt{OperationKey: "pg_op_1", OwnerUserID: "alice", RunID: current.ID,
		CallID: "call_pg_1", ToolName: "critique.report.read", ToolVersion: 1, RequestDigest: "d1", IntentJSON: "{}"}); err != nil {
		t.Fatalf("BeginReceipt: %v", err)
	}
	if _, err := s.CompleteReceipt(ctx, "alice", "pg_op_1", `{"call_id":"call_pg_1","status":"ok"}`); err != nil {
		t.Fatalf("CompleteReceipt: %v", err)
	}
	if _, _, err := s.BeginReceipt(ctx, Receipt{OperationKey: "pg_op_2", OwnerUserID: "alice", RunID: current.ID,
		CallID: "call_pg_2", ToolName: "critique.report.read", ToolVersion: 1, RequestDigest: "d2", IntentJSON: "{}"}); err != nil {
		t.Fatalf("BeginReceipt intent: %v", err)
	}
	receipts, err := s.ListRunReceipts(ctx, "alice", current.ID)
	if err != nil || len(receipts) != 2 {
		t.Fatalf("ListRunReceipts: len=%d err=%v", len(receipts), err)
	}
	byKey := map[string]Receipt{}
	for _, r := range receipts {
		if r.RunID != current.ID || r.OwnerUserID != "alice" {
			t.Fatalf("receipt leaked: %+v", r)
		}
		byKey[r.OperationKey] = r
	}
	if byKey["pg_op_1"].Status != "succeeded" || byKey["pg_op_2"].Status != "intent" {
		t.Fatalf("receipts = %+v", byKey)
	}
	if bob, err := s.ListRunReceipts(ctx, "bob", current.ID); err != nil || len(bob) != 0 {
		t.Fatalf("cross-owner receipts: %+v %v", bob, err)
	}

	// Control lease release trace: pending -> pending -> released converges,
	// and the latest-row lookup stops reporting it as pending.
	release := ControlLeaseRelease{RunID: current.ID, UserID: "alice", TaskID: "task_pg_rt", WorkerID: "worker-1",
		Fence: 2, Status: "failed", Reason: "boom", State: "pending", LastCode: "finish_failed"}
	if err := s.RecordControlLeaseRelease(ctx, release); !errors.Is(err, ErrConflict) {
		t.Fatalf("release trace on non-terminal run: %v", err)
	}
	if _, err := s.FinishRunTerminal(ctx, "alice", current.ID, TerminalInput{Status: "failed", ErrorCode: "internal", ErrorMessage: "boom"}); err != nil {
		t.Fatalf("FinishRunTerminal: %v", err)
	}
	if err := s.RecordControlLeaseRelease(ctx, release); err != nil {
		t.Fatalf("record pending: %v", err)
	}
	if err := s.RecordControlLeaseRelease(ctx, release); err != nil {
		t.Fatalf("record second pending: %v", err)
	}
	pending, err := s.ListPendingControlLeaseReleases(ctx, 10)
	if err != nil || len(pending) != 1 || pending[0].RunID != current.ID || pending[0].Attempt != 2 || pending[0].TaskID != "task_pg_rt" {
		t.Fatalf("PG pending releases = %+v %v", pending, err)
	}
	released := release
	released.State, released.LastCode = "released", ""
	if err := s.RecordControlLeaseRelease(ctx, released); err != nil {
		t.Fatalf("record released: %v", err)
	}
	if pending, err := s.ListPendingControlLeaseReleases(ctx, 10); err != nil || len(pending) != 0 {
		t.Fatalf("PG pending after convergence = %+v %v", pending, err)
	}
	// Idempotent released record and single terminal state.
	after, _ := s.GetRun(ctx, "alice", current.ID)
	if err := s.RecordControlLeaseRelease(ctx, released); err != nil {
		t.Fatalf("idempotent released: %v", err)
	}
	got, _ := s.GetRun(ctx, "alice", current.ID)
	if got.Status != "failed" || got.LatestSeq != after.LatestSeq {
		t.Fatalf("terminal state/latest seq changed: before=%+v after=%+v", after, got)
	}
	var terminalEvents int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_run_events WHERE run_id=$1 AND kind='terminal'`, current.ID).Scan(&terminalEvents); err != nil || terminalEvents != 1 {
		t.Fatalf("terminal events = %d err=%v", terminalEvents, err)
	}
	// Cross-owner trace is refused.
	if err := s.RecordControlLeaseRelease(ctx, ControlLeaseRelease{RunID: current.ID, UserID: "bob", TaskID: "t", WorkerID: "w", Fence: 1, Status: "failed", State: "released"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner release trace: %v", err)
	}
}
