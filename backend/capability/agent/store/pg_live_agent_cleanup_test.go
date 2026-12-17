//go:build pg_live

package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPG_Live_AgentRunEventsSSEAndCleanup(t *testing.T) {
	s, db, _ := openPGAgentStore(t)
	ctx := context.Background()
	sent, err := s.SendFirst(ctx, SendInput{
		UserID: "alice", ScopeType: "drama", ScopeID: "work_pg", IdempotencyKey: "pg-k1", Fingerprint: "pg-fp1",
		Text: "hello pg", DefinitionID: "platform.agent", DefinitionVersion: 1,
	})
	if err != nil {
		t.Fatalf("SendFirst: %v", err)
	}
	sid := sent.SessionID
	if err := s.CreateRun(ctx, Run{ID: "run_pg_events", SessionID: sid, UserID: "alice",
		ScopeType: "drama", ScopeID: "work_pg", DefinitionID: "platform.agent", DefinitionVersion: 1}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	if _, err := s.AppendRunEvent(ctx, "alice", "run_pg_events", "text", `{"text":"a"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendRunEvent(ctx, "alice", "run_pg_events", "tool_call", `{"call_id":"c1","name":"critique.report.read"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishRunTerminal(ctx, "alice", "run_pg_events", TerminalInput{Status: "succeeded", FinalText: "done"}); err != nil {
		t.Fatal(err)
	}
	events, err := s.ListRunEventsAfter(ctx, "alice", "run_pg_events", 1, 100)
	if err != nil || len(events) != 2 || events[0].Seq != 2 || events[1].Seq != 3 || events[1].Kind != "terminal" {
		t.Fatalf("ListRunEventsAfter = %+v err=%v", events, err)
	}
	if _, err := s.ListRunEventsAfter(ctx, "bob", "run_pg_events", 0, 100); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign owner events error = %v, want ErrNotFound", err)
	}
	if _, err := s.ListRunEventsAfter(ctx, "alice", "run_pg_events", -1, 100); !errors.Is(err, ErrInvalid) {
		t.Fatalf("negative after error = %v, want ErrInvalid", err)
	}
	// Soft delete marks the run cleanup_pending; the terminal run is then purged
	// with all dependents and cleanup is re-entrant.
	deleted, err := s.SoftDeleteSession(ctx, "alice", sid)
	if err != nil || deleted.DeletedAt == nil {
		t.Fatalf("SoftDeleteSession: %+v %v", deleted, err)
	}
	cleaned, err := s.CleanupDeletedSessions(ctx, 10)
	if err != nil || cleaned != 1 {
		t.Fatalf("CleanupDeletedSessions cleaned=%d err=%v", cleaned, err)
	}
	if _, err := s.GetSession(ctx, "alice", sid); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session after cleanup error = %v, want ErrNotFound", err)
	}
	if _, err := s.GetRun(ctx, "alice", "run_pg_events"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("run after cleanup error = %v, want ErrNotFound", err)
	}
	var eventsLeft, runsLeft, receiptsLeft, approvalsLeft int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_run_events WHERE run_id='run_pg_events'`).Scan(&eventsLeft); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_runs WHERE id='run_pg_events'`).Scan(&runsLeft); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_receipts WHERE run_id='run_pg_events'`).Scan(&receiptsLeft); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_approvals WHERE run_id='run_pg_events'`).Scan(&approvalsLeft); err != nil {
		t.Fatal(err)
	}
	if eventsLeft != 0 || runsLeft != 0 || receiptsLeft != 0 || approvalsLeft != 0 {
		t.Fatalf("leftover rows events=%d runs=%d receipts=%d approvals=%d", eventsLeft, runsLeft, receiptsLeft, approvalsLeft)
	}
	if cleaned, err := s.CleanupDeletedSessions(ctx, 10); err != nil || cleaned != 0 {
		t.Fatalf("second cleanup cleaned=%d err=%v", cleaned, err)
	}

	// An unresolved receipt intent keeps the session's marker and receipt.
	sent2, err := s.SendFirst(ctx, SendInput{
		UserID: "alice", ScopeType: "drama", ScopeID: "work_pg", IdempotencyKey: "pg-k2", Fingerprint: "pg-fp2",
		Text: "intent", DefinitionID: "platform.agent", DefinitionVersion: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateRun(ctx, Run{ID: "run_pg_intent", SessionID: sent2.SessionID, UserID: "alice",
		ScopeType: "drama", ScopeID: "work_pg", DefinitionID: "platform.agent", DefinitionVersion: 1}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.BeginReceipt(ctx, Receipt{OperationKey: "pg-op-1", OwnerUserID: "alice",
		RunID: "run_pg_intent", CallID: "call_1", ToolName: "critique.review.start", ToolVersion: 1,
		RequestDigest: "sha256:pg", IntentJSON: "{}"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishRunTerminal(ctx, "alice", "run_pg_intent", TerminalInput{Status: "failed"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SoftDeleteSession(ctx, "alice", sent2.SessionID); err != nil {
		t.Fatal(err)
	}
	if cleaned, err := s.CleanupDeletedSessions(ctx, 10); err != nil || cleaned != 0 {
		t.Fatalf("cleanup with intent cleaned=%d err=%v", cleaned, err)
	}
	if _, err := s.GetReceipt(ctx, "alice", "pg-op-1"); err != nil {
		t.Fatalf("intent receipt dropped: %v", err)
	}
	if _, err := s.GetSession(ctx, "alice", sent2.SessionID); err != nil {
		t.Fatalf("marked session dropped: %v", err)
	}
}

// TestPG_Live_AgentCleanupRetainsUnresolvedEvidenceAndScansPastIt covers the
// new cleanup SQL on PostgreSQL: keyset pagination over soft-deleted sessions,
// the unresolved receipt/approval/control-release subqueries and boundary
// behavior with mixed retained and clean rows.
func TestPG_Live_AgentCleanupRetainsUnresolvedEvidenceAndScansPastIt(t *testing.T) {
	s, db, _ := openPGAgentStore(t)
	ctx := context.Background()

	// A pending receipt intent on a terminal failed run keeps the marker.
	retained, err := s.SendFirst(ctx, firstSend("alice", "pg-retained-1", "pg-retained-fp1"))
	if err != nil {
		t.Fatalf("SendFirst retained: %v", err)
	}
	if err := s.CreateRun(ctx, Run{ID: "run_pg_retained", SessionID: retained.SessionID, UserID: "alice",
		MessageID: retained.MessageID, ScopeType: "drama", ScopeID: "work_pg", DefinitionID: "platform.agent",
		DefinitionVersion: 1}); err != nil {
		t.Fatalf("CreateRun retained: %v", err)
	}
	if _, _, err := s.BeginReceipt(ctx, Receipt{OperationKey: "pg-intent-op", OwnerUserID: "alice",
		RunID: "run_pg_retained", CallID: "call_1", ToolName: "critique.review.start", ToolVersion: 1,
		RequestDigest: "sha256:pg-intent"}); err != nil {
		t.Fatalf("BeginReceipt: %v", err)
	}
	if err := s.FinishRun(ctx, "alice", "run_pg_retained", "failed"); err != nil {
		t.Fatalf("FinishRun retained: %v", err)
	}
	if _, err := s.SoftDeleteSession(ctx, "alice", retained.SessionID); err != nil {
		t.Fatalf("SoftDeleteSession retained: %v", err)
	}

	// A newer clean terminal run is purged even though the older retained row
	// comes first in the keyset order (limit 1 still makes progress).
	clean, err := s.SendFirst(ctx, firstSend("alice", "pg-clean-1", "pg-clean-fp1"))
	if err != nil {
		t.Fatalf("SendFirst clean: %v", err)
	}
	if err := s.CreateRun(ctx, Run{ID: "run_pg_clean", SessionID: clean.SessionID, UserID: "alice",
		MessageID: clean.MessageID, ScopeType: "drama", ScopeID: "work_pg", DefinitionID: "platform.agent",
		DefinitionVersion: 1}); err != nil {
		t.Fatalf("CreateRun clean: %v", err)
	}
	if err := s.FinishRun(ctx, "alice", "run_pg_clean", "succeeded"); err != nil {
		t.Fatalf("FinishRun clean: %v", err)
	}
	if _, err := s.SoftDeleteSession(ctx, "alice", clean.SessionID); err != nil {
		t.Fatalf("SoftDeleteSession clean: %v", err)
	}
	cleaned, err := s.CleanupDeletedSessions(ctx, 1)
	if err != nil || cleaned != 1 {
		t.Fatalf("limited cleanup past retained row: cleaned=%d err=%v", cleaned, err)
	}
	if _, err := s.GetSession(ctx, "alice", clean.SessionID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("clean session after cleanup = %v, want ErrNotFound", err)
	}
	if _, err := s.GetSession(ctx, "alice", retained.SessionID); err != nil {
		t.Fatalf("retained session dropped: %v", err)
	}
	if got, err := s.GetReceipt(ctx, "alice", "pg-intent-op"); err != nil || got.Status != "intent" {
		t.Fatalf("retained receipt intent = %+v %v", got, err)
	}

	// Reconciling the receipt resolves the evidence; the next pass purges it.
	if _, err := s.CompleteReceipt(ctx, "alice", "pg-intent-op", `{"reconciled":true}`); err != nil {
		t.Fatalf("CompleteReceipt: %v", err)
	}
	if cleaned, err := s.CleanupDeletedSessions(ctx, 10); err != nil || cleaned != 1 {
		t.Fatalf("cleanup after reconciliation: cleaned=%d err=%v", cleaned, err)
	}
	if _, err := s.GetReceipt(ctx, "alice", "pg-intent-op"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("receipt after purge = %v, want ErrNotFound", err)
	}

	// A pending approval blocks cleanup even on a terminal canceled run; a
	// decided approval releases it. The pending-control-release path is covered
	// by the SQLite lifecycle test and shares the same queries.
	pending, err := s.SendFirst(ctx, firstSend("alice", "pg-approval-1", "pg-approval-fp1"))
	if err != nil {
		t.Fatalf("SendFirst approval: %v", err)
	}
	if err := s.CreateRun(ctx, Run{ID: "run_pg_approval", SessionID: pending.SessionID, UserID: "alice",
		MessageID: pending.MessageID, ScopeType: "drama", ScopeID: "work_pg", DefinitionID: "platform.agent",
		DefinitionVersion: 1}); err != nil {
		t.Fatalf("CreateRun approval: %v", err)
	}
	expires := time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC)
	approval, err := s.CreateApproval(ctx, Approval{ID: "pg_appr_1", OwnerUserID: "alice", RunID: "run_pg_approval",
		OperationID: "op_1", TargetKind: "drama", TargetID: "work_pg", DefinitionID: "platform.agent",
		DefinitionVersion: 1, ToolName: "critique.review.start", ToolVersion: 1, CallDigest: "pg-call",
		BindingDigest: "pg-binding", ExpiresAt: expires})
	if err != nil || approval.Status != "pending" {
		t.Fatalf("CreateApproval: %+v %v", approval, err)
	}
	if err := s.FinishRun(ctx, "alice", "run_pg_approval", "canceled"); err != nil {
		t.Fatalf("FinishRun approval: %v", err)
	}
	if _, err := s.SoftDeleteSession(ctx, "alice", pending.SessionID); err != nil {
		t.Fatalf("SoftDeleteSession approval: %v", err)
	}
	if cleaned, err := s.CleanupDeletedSessions(ctx, 10); err != nil || cleaned != 0 {
		t.Fatalf("pending approval cleanup: cleaned=%d err=%v", cleaned, err)
	}
	if got, err := s.GetApproval(ctx, "alice", "pg_appr_1"); err != nil || got.Status != "pending" {
		t.Fatalf("pending approval evidence = %+v %v", got, err)
	}
	if _, err := s.DecideApproval(ctx, "alice", "pg_appr_1", "deny", "pg-deny-1"); err != nil {
		t.Fatalf("DecideApproval: %v", err)
	}
	if cleaned, err := s.CleanupDeletedSessions(ctx, 10); err != nil || cleaned != 1 {
		t.Fatalf("cleanup after decision: cleaned=%d err=%v", cleaned, err)
	}
	if _, err := s.GetApproval(ctx, "alice", "pg_appr_1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("approval after purge = %v, want ErrNotFound", err)
	}
	// The pass is idempotent on PostgreSQL too: nothing is deleted twice.
	if cleaned, err := s.CleanupDeletedSessions(ctx, 10); err != nil || cleaned != 0 {
		t.Fatalf("repeated cleanup: cleaned=%d err=%v", cleaned, err)
	}
	var sessionsLeft int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_sessions WHERE deleted_at IS NOT NULL`).Scan(&sessionsLeft); err != nil {
		t.Fatal(err)
	}
	if sessionsLeft != 0 {
		t.Fatalf("soft-deleted sessions left after cleanup = %d", sessionsLeft)
	}
}
