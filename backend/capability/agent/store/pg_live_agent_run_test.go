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
