//go:build pg_live

package store

import (
	"context"
	"testing"
)

func TestPG_Live_AgentRunEvents(t *testing.T) {
	s, db, _ := openPGAgentStore(t)
	ctx := context.Background()
	run := testRun()
	if err := s.CreateRun(ctx, run); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	if _, err := s.GetRun(ctx, "bob", run.ID); err == nil {
		t.Fatal("cross-owner run visible")
	}
	seq1, err := s.AppendRunEvent(ctx, "alice", run.ID, "status", `{"s":"running"}`)
	if err != nil || seq1 != 1 {
		t.Fatalf("first event: %d %v", seq1, err)
	}
	seq2, err := s.AppendRunEvent(ctx, "alice", run.ID, "text_delta", `{"text":"x"}`)
	if err != nil || seq2 != 2 {
		t.Fatalf("second event: %d %v", seq2, err)
	}
	got, err := s.GetRun(ctx, "alice", run.ID)
	if err != nil || got.LatestSeq != 2 || got.EventCount != 2 {
		t.Fatalf("run counters: %+v %v", got, err)
	}
	var rows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_run_events WHERE run_id=$1`, run.ID).Scan(&rows); err != nil || rows != 2 {
		t.Fatalf("event rows = %d err=%v", rows, err)
	}
}

func TestPG_Live_AgentRunSnapshotAndConfirm(t *testing.T) {
	s, _, _ := openPGAgentStore(t)
	ctx := context.Background()
	run := testRun()
	run.ID = "run_pg_snap"
	if err := s.CreateRun(ctx, run); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	if err := s.SaveRunSnapshot(ctx, "alice", run.ID, `{"run_id":"run_pg_snap"}`); err != nil {
		t.Fatalf("SaveRunSnapshot: %v", err)
	}
	if got, err := s.GetRunSnapshot(ctx, "alice", run.ID); err != nil || got != `{"run_id":"run_pg_snap"}` {
		t.Fatalf("GetRunSnapshot: %q %v", got, err)
	}
	if err := s.ConfirmRunSeq(ctx, "alice", run.ID, 5); err != nil {
		t.Fatalf("ConfirmRunSeq: %v", err)
	}
	if err := s.ConfirmRunSeq(ctx, "alice", run.ID, 2); err != nil {
		t.Fatalf("ConfirmRunSeq lower: %v", err)
	}
	if got, _ := s.GetRun(ctx, "alice", run.ID); got.ConfirmedSeq != 5 {
		t.Fatalf("confirmed seq = %d, want 5", got.ConfirmedSeq)
	}
}

func TestPG_Live_AgentStartRunForMessage(t *testing.T) {
	s, _, _ := openPGAgentStore(t)
	ctx := context.Background()
	sent, err := s.SendFirst(ctx, firstSend("alice", "pg-start-run-1", "pg-start-run-fp-1"))
	if err != nil {
		t.Fatalf("SendFirst: %v", err)
	}
	q, msgs, err := s.GetQueue(ctx, "alice", sent.SessionID)
	if err != nil || len(msgs) == 0 {
		t.Fatalf("GetQueue: %+v %v", msgs, err)
	}
	claimed, err := s.ClaimQueuedMessage(ctx, "alice", sent.SessionID, msgs[0].ID, q.Revision)
	if err != nil {
		t.Fatalf("ClaimQueuedMessage: %v", err)
	}
	run, err := s.StartRunForMessage(ctx, "alice", sent.SessionID, claimed.ID, Run{ID: "run_pg_from_msg"})
	if err != nil {
		t.Fatalf("StartRunForMessage: %v", err)
	}
	if run.MessageID != claimed.ID || run.Status != "queued" {
		t.Fatalf("bound run = %+v", run)
	}
	q2, _, _ := s.GetQueue(ctx, "alice", sent.SessionID)
	if q2.ActiveRunID != run.ID {
		t.Fatalf("active run = %q", q2.ActiveRunID)
	}
	if _, err := s.StartRunForMessage(ctx, "alice", sent.SessionID, claimed.ID, Run{ID: "run_pg_from_msg_2"}); err == nil {
		t.Fatal("second bind must conflict")
	}
}

func TestPG_Live_AgentFinishRunTerminalOnce(t *testing.T) {
	s, _, _ := openPGAgentStore(t)
	ctx := context.Background()
	run := testRun()
	run.ID = "run_pg_finish"
	if err := s.CreateRun(ctx, run); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	if err := s.FinishRun(ctx, "alice", run.ID, "failed"); err != nil {
		t.Fatalf("FinishRun: %v", err)
	}
	got, _ := s.GetRun(ctx, "alice", run.ID)
	if got.Status != "failed" || got.CompletedAt == nil {
		t.Fatalf("finished run = %+v", got)
	}
	if err := s.FinishRun(ctx, "alice", run.ID, "failed"); err != nil {
		t.Fatalf("idempotent FinishRun: %v", err)
	}
	if err := s.FinishRun(ctx, "alice", run.ID, "succeeded"); err == nil {
		t.Fatal("conflicting terminal must fail")
	}
}

func TestPG_Live_AgentDispatchableMessages(t *testing.T) {
	s, _, _ := openPGAgentStore(t)
	ctx := context.Background()
	sent, err := s.SendFirst(ctx, firstSend("alice", "pg-dispatch-1", "pg-dispatch-fp-1"))
	if err != nil {
		t.Fatalf("SendFirst: %v", err)
	}
	list, err := s.NextDispatchableMessages(ctx, 10)
	if err != nil || len(list) != 1 || list[0].SessionID != sent.SessionID || list[0].UserID != "alice" {
		t.Fatalf("dispatchable = %+v %v", list, err)
	}
}
