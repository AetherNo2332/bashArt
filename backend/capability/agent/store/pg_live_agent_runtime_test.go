//go:build pg_live

package store

import (
	"context"
	"errors"
	"testing"
)

func TestPG_Live_AgentTerminalEventsAndConfirmedCheckpoint(t *testing.T) {
	s, _, _ := openPGAgentStore(t)
	ctx := context.Background()
	_, run := seedRunWithSnapshot(t, s, "pg-runtime-1", "run_pg_runtime_1")
	accepted, latest, err := s.AppendWorkerEvents(ctx, "alice", run.ID, []WorkerEvent{
		{EventID: "evt_1", Kind: "text_delta", Text: "hi"},
		{EventID: "evt_2", Kind: "status", Status: "running"},
	})
	if err != nil || accepted != 2 || latest != 2 {
		t.Fatalf("AppendWorkerEvents: accepted=%d latest=%d err=%v", accepted, latest, err)
	}
	if accepted, latest, err = s.AppendWorkerEvents(ctx, "alice", run.ID, []WorkerEvent{
		{EventID: "evt_1", Kind: "text_delta", Text: "hi"},
		{EventID: "evt_3", Kind: "tool_call", CallID: "call_1"},
	}); err != nil || accepted != 2 || latest != 3 {
		t.Fatalf("mixed replay: accepted=%d latest=%d err=%v", accepted, latest, err)
	}
	got, _ := s.GetRun(ctx, "alice", run.ID)
	if got.LatestSeq != 3 || got.ConfirmedSeq != 3 || got.EventCount != 3 {
		t.Fatalf("event watermarks = %+v", got)
	}
	if status, id, err := s.SaveRunCheckpoint(ctx, "alice", run.ID, CheckpointInput{
		CompactionID: "cmp_1", Summary: "short", ReplacesThroughIndex: 2, TokensBefore: 100, TokensAfter: 20,
	}); err != nil || status != "accepted" || id != "cmp_1" {
		t.Fatalf("SaveRunCheckpoint: %s %s %v", status, id, err)
	}
	if status, _, err := s.SaveRunCheckpoint(ctx, "alice", run.ID, CheckpointInput{
		CompactionID: "cmp_1", Summary: "changed", ReplacesThroughIndex: 2, TokensBefore: 100, TokensAfter: 20,
	}); err != nil || status != "stale" {
		t.Fatalf("same-id changed checkpoint: %s %v", status, err)
	}
	if status, _, err := s.SaveRunCheckpoint(ctx, "alice", run.ID, CheckpointInput{
		CompactionID: "cmp_2", Summary: "newer", ReplacesThroughIndex: 3, TokensBefore: 90, TokensAfter: 10,
	}); err != nil || status != "stale" {
		t.Fatalf("same confirmed seq replacement: %s %v", status, err)
	}
	if cp, ok, err := s.GetRunCheckpoint(ctx, "alice", run.ID); err != nil || !ok ||
		cp.CheckpointID != "cmp_1" || cp.Summary != "short" || cp.ConfirmedSeq != 3 {
		t.Fatalf("checkpoint after stale attempts = %+v ok=%v err=%v", cp, ok, err)
	}
	usage := &TerminalUsage{InputTokens: 10, OutputTokens: 5, CachedTokens: 2, CacheWriteTokens: 1}
	duplicate, err := s.FinishRunTerminal(ctx, "alice", run.ID, TerminalInput{
		Status: "failed", FinalText: "partial", ErrorCode: "internal", ErrorMessage: "boom",
		ErrorRetryable: true, Usage: usage,
	})
	if err != nil || duplicate {
		t.Fatalf("FinishRunTerminal: duplicate=%v err=%v", duplicate, err)
	}
	got, _ = s.GetRun(ctx, "alice", run.ID)
	if got.Status != "failed" || got.ErrorCode != "internal" || got.ErrorMessage != "boom" ||
		!got.ErrorRetryable || got.CompletedAt == nil || got.LatestSeq != 5 || got.EventCount != 5 {
		t.Fatalf("terminal run = %+v", got)
	}
	if duplicate, err = s.FinishRunTerminal(ctx, "alice", run.ID, TerminalInput{Status: "failed"}); err != nil || !duplicate {
		t.Fatalf("idempotent terminal: duplicate=%v err=%v", duplicate, err)
	}
	if _, err = s.FinishRunTerminal(ctx, "alice", run.ID, TerminalInput{Status: "succeeded"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflicting terminal: %v", err)
	}
	if _, _, err = s.AppendWorkerEvents(ctx, "alice", run.ID, []WorkerEvent{{EventID: "late", Kind: "status"}}); !errors.Is(err, ErrConflict) {
		t.Fatalf("event after terminal: %v", err)
	}
	if _, _, err = s.SaveRunCheckpoint(ctx, "alice", run.ID, CheckpointInput{CompactionID: "cmp_late", Summary: "late"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("checkpoint after terminal: %v", err)
	}
	if cp, _, _ := s.GetRunCheckpoint(ctx, "alice", run.ID); cp.CheckpointID != "cmp_1" {
		t.Fatalf("late operations replaced the checkpoint: %+v", cp)
	}
}
