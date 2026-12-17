//go:build pg_live

package store

import (
	"context"
	"errors"
	"testing"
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