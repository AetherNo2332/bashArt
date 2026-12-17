package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

func seedRunWithSnapshot(t *testing.T, s *S, key, runID string) (SendOutput, Run) {
	t.Helper()
	ctx := context.Background()
	sent, msg := seedClaimedMessage(t, s, key)
	body := fmt.Sprintf(`{"run_id":"%s","session_id":"%s"}`, runID, sent.SessionID)
	run, err := s.StartRunForMessageWithSnapshot(ctx, "alice", sent.SessionID, msg.ID, Run{ID: runID}, body)
	if err != nil {
		t.Fatalf("StartRunForMessageWithSnapshot: %v", err)
	}
	return sent, run
}

func TestFinishRunTerminalPersistsOneTerminalStateAndUsage(t *testing.T) {
	s, db, _ := newTestStore(t)
	ctx := context.Background()
	_, run := seedRunWithSnapshot(t, s, "terminal-1", "run_terminal_01")
	usage := &TerminalUsage{InputTokens: 10, OutputTokens: 2, CachedTokens: 1}
	duplicate, err := s.FinishRunTerminal(ctx, "alice", run.ID, TerminalInput{
		Status: "failed", FinalText: "partial", ErrorCode: "provider_error", ErrorMessage: "upstream failed",
		ErrorRetryable: true, Usage: usage,
	})
	if err != nil || duplicate {
		t.Fatalf("FinishRunTerminal: duplicate=%v err=%v", duplicate, err)
	}
	got, _ := s.GetRun(ctx, "alice", run.ID)
	if got.Status != "failed" || got.ErrorCode != "provider_error" || got.ErrorMessage != "upstream failed" ||
		!got.ErrorRetryable || got.CompletedAt == nil || got.LatestSeq != 1 || got.EventCount != 1 {
		t.Fatalf("terminal run = %+v", got)
	}
	msg, _ := s.GetMessage(ctx, "alice", run.MessageID)
	if msg.Status != "completed" || msg.CompletedAt == nil {
		t.Fatalf("terminal message = %+v", msg)
	}
	if q, _, _ := s.GetQueue(ctx, "alice", run.SessionID); q.ActiveRunID != "" {
		t.Fatalf("terminal run still owns queue: %q", q.ActiveRunID)
	}
	// Same status is a duplicate with no second event or overwrite.
	duplicate, err = s.FinishRunTerminal(ctx, "alice", run.ID, TerminalInput{
		Status: "failed", FinalText: "other", ErrorCode: "other_code", ErrorMessage: "other",
	})
	if err != nil || !duplicate {
		t.Fatalf("idempotent terminal: duplicate=%v err=%v", duplicate, err)
	}
	if got2, _ := s.GetRun(ctx, "alice", run.ID); got2.ErrorCode != "provider_error" || got2.LatestSeq != 1 {
		t.Fatalf("duplicate terminal overwrote state: %+v", got2)
	}
	// A different terminal loses to the first terminal.
	if _, err := s.FinishRunTerminal(ctx, "alice", run.ID, TerminalInput{Status: "succeeded"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflicting terminal status: %v", err)
	}
	if _, err := s.FinishRunTerminal(ctx, "alice", run.ID, TerminalInput{Status: "bogus"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid terminal status: %v", err)
	}
	if _, err := s.FinishRunTerminal(ctx, "bob", run.ID, TerminalInput{Status: "failed"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner terminal: %v", err)
	}
	var payload string
	if err := db.QueryRow(`SELECT payload_json FROM agent_run_events WHERE run_id=? AND seq=1 AND kind='terminal'`, run.ID).Scan(&payload); err != nil {
		t.Fatalf("terminal event missing: %v", err)
	}
	var event struct {
		Status    string `json:"status"`
		FinalText string `json:"final_text"`
		Error     struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			Retryable bool   `json:"retryable"`
		} `json:"error"`
		Usage TerminalUsage `json:"usage"`
	}
	if err := json.Unmarshal([]byte(payload), &event); err != nil {
		t.Fatal(err)
	}
	if event.Status != "failed" || event.FinalText != "partial" || event.Error.Code != "provider_error" ||
		!event.Error.Retryable || event.Usage.InputTokens != 10 || event.Usage.OutputTokens != 2 ||
		event.Usage.CachedTokens != 1 {
		t.Fatalf("terminal event payload = %+v", event)
	}
}

func TestAppendWorkerEventsDeduplicatesAndConfirms(t *testing.T) {
	s, db, _ := newTestStore(t)
	ctx := context.Background()
	_, run := seedRunWithSnapshot(t, s, "events-1", "run_events_01")
	events := []WorkerEvent{
		{EventID: "e_1", Kind: "text_delta", Text: "hi"},
		{EventID: "e_2", Kind: "status", Status: "running"},
	}
	accepted, latest, err := s.AppendWorkerEvents(ctx, "alice", run.ID, events)
	if err != nil || accepted != 2 || latest != 2 {
		t.Fatalf("AppendWorkerEvents: accepted=%d latest=%d err=%v", accepted, latest, err)
	}
	got, _ := s.GetRun(ctx, "alice", run.ID)
	if got.LatestSeq != 2 || got.ConfirmedSeq != 2 || got.EventCount != 2 {
		t.Fatalf("run event counters = %+v", got)
	}
	// Replaying the same batch confirms the same ids again (accepted counts the
	// confirmed batch prefix for the worker outbox) without appending or advancing.
	accepted, latest, err = s.AppendWorkerEvents(ctx, "alice", run.ID, events)
	if err != nil || accepted != 2 || latest != 2 {
		t.Fatalf("event replay: accepted=%d latest=%d err=%v", accepted, latest, err)
	}
	if got2, _ := s.GetRun(ctx, "alice", run.ID); got2.LatestSeq != 2 || got2.EventCount != 2 {
		t.Fatalf("replay changed counters: %+v", got2)
	}
	// A mixed batch confirms its full prefix: one duplicate plus one new id.
	accepted, latest, err = s.AppendWorkerEvents(ctx, "alice", run.ID, []WorkerEvent{
		{EventID: "e_2", Kind: "status", Status: "running"},
		{EventID: "e_3", Kind: "tool_call", CallID: "call_1", Name: "critique.report.read"},
	})
	if err != nil || accepted != 2 || latest != 3 {
		t.Fatalf("mixed replay: accepted=%d latest=%d err=%v", accepted, latest, err)
	}
	if got3, _ := s.GetRun(ctx, "alice", run.ID); got3.ConfirmedSeq != 3 || got3.EventCount != 3 {
		t.Fatalf("mixed replay counters = %+v", got3)
	}
	rows, err := db.Query(`SELECT seq, kind, payload_json FROM agent_run_events WHERE run_id=? ORDER BY seq`, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var kinds []string
	for rows.Next() {
		var seq int64
		var kind, payload string
		if err := rows.Scan(&seq, &kind, &payload); err != nil {
			t.Fatal(err)
		}
		if seq < 1 {
			t.Fatalf("bad seq %d", seq)
		}
		kinds = append(kinds, kind)
	}
	if len(kinds) != 3 || kinds[0] != "text_delta" || kinds[1] != "status" || kinds[2] != "tool_call" {
		t.Fatalf("stored event kinds = %v", kinds)
	}
	if _, _, err := s.AppendWorkerEvents(ctx, "alice", run.ID, []WorkerEvent{
		{EventID: "e_1", Kind: "text_delta", Text: "changed content"},
	}); !errors.Is(err, ErrDuplicateEvent) {
		t.Fatalf("same event id with different content: %v", err)
	}
	if _, _, err := s.AppendWorkerEvents(ctx, "alice", run.ID, []WorkerEvent{{EventID: "", Kind: "status"}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty event id: %v", err)
	}
	if _, _, err := s.AppendWorkerEvents(ctx, "bob", run.ID, events); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner events: %v", err)
	}
	if err := s.FinishRun(ctx, "alice", run.ID, "succeeded"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AppendWorkerEvents(ctx, "alice", run.ID, []WorkerEvent{{EventID: "late", Kind: "status", Status: "done"}}); !errors.Is(err, ErrConflict) {
		t.Fatalf("event after terminal: %v", err)
	}
}

func TestSaveRunCheckpointStaleKeepsOldAndOnlyAcceptsConfirmedAdvance(t *testing.T) {
	s, _, _ := newTestStore(t)
	ctx := context.Background()
	_, run := seedRunWithSnapshot(t, s, "checkpoint-1", "run_checkpoint_01")
	status, id, err := s.SaveRunCheckpoint(ctx, "alice", run.ID, CheckpointInput{
		CompactionID: "cmp_1", Summary: "first", ReplacesThroughIndex: 3, TokensBefore: 100, TokensAfter: 20,
	})
	if err != nil || status != "accepted" || id != "cmp_1" {
		t.Fatalf("SaveRunCheckpoint: %s %s %v", status, id, err)
	}
	cp, ok, err := s.GetRunCheckpoint(ctx, "alice", run.ID)
	if err != nil || !ok || cp.CheckpointID != "cmp_1" || cp.Summary != "first" ||
		cp.ThroughEntry != "index:3" || cp.ConfirmedSeq != 0 {
		t.Fatalf("checkpoint = %+v ok=%v err=%v", cp, ok, err)
	}
	// Same id + same content is accepted idempotently without changing the row.
	status, id, err = s.SaveRunCheckpoint(ctx, "alice", run.ID, CheckpointInput{
		CompactionID: "cmp_1", Summary: "first", ReplacesThroughIndex: 3, TokensBefore: 999, TokensAfter: 1,
	})
	if err != nil || status != "accepted" || id != "cmp_1" {
		t.Fatalf("idempotent checkpoint: %s %s %v", status, id, err)
	}
	// Same id + different content is stale and keeps the old checkpoint.
	status, id, err = s.SaveRunCheckpoint(ctx, "alice", run.ID, CheckpointInput{
		CompactionID: "cmp_1", Summary: "changed", ReplacesThroughIndex: 3, TokensBefore: 100, TokensAfter: 20,
	})
	if err != nil || status != "stale" || id != "" {
		t.Fatalf("same-id different checkpoint: %s %s %v", status, id, err)
	}
	if got, _, _ := s.GetRunCheckpoint(ctx, "alice", run.ID); got.CheckpointID != "cmp_1" || got.Summary != "first" {
		t.Fatalf("stale compaction overwrote checkpoint: %+v", got)
	}
	// A different id cannot replace a checkpoint at the same confirmed seq.
	status, _, err = s.SaveRunCheckpoint(ctx, "alice", run.ID, CheckpointInput{
		CompactionID: "cmp_2", Summary: "second", ReplacesThroughIndex: 4, TokensBefore: 90, TokensAfter: 10,
	})
	if err != nil || status != "stale" {
		t.Fatalf("same confirmed seq replacement: %s %v", status, err)
	}
	// A confirmed worker event advances confirmed_seq, unlocking a newer checkpoint.
	if accepted, latest, err := s.AppendWorkerEvents(ctx, "alice", run.ID, []WorkerEvent{
		{EventID: "ev_1", Kind: "status", Status: "running"},
	}); err != nil || accepted != 1 || latest != 2 {
		t.Fatalf("events before checkpoint: %d %d %v", accepted, latest, err)
	}
	status, id, err = s.SaveRunCheckpoint(ctx, "alice", run.ID, CheckpointInput{
		CompactionID: "cmp_2", Summary: "second", ReplacesThroughIndex: 4, TokensBefore: 90, TokensAfter: 10,
	})
	if err != nil || status != "accepted" || id != "cmp_2" {
		t.Fatalf("new checkpoint after confirm: %s %s %v", status, id, err)
	}
	cp, _, _ = s.GetRunCheckpoint(ctx, "alice", run.ID)
	if cp.CheckpointID != "cmp_2" || cp.Summary != "second" || cp.ConfirmedSeq != 2 || cp.ThroughEntry != "index:4" {
		t.Fatalf("replaced checkpoint = %+v", cp)
	}
	if _, _, err := s.SaveRunCheckpoint(ctx, "alice", run.ID, CheckpointInput{
		CompactionID: "", Summary: "x",
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid checkpoint input: %v", err)
	}
	if _, _, err := s.SaveRunCheckpoint(ctx, "bob", run.ID, CheckpointInput{
		CompactionID: "cmp_x", Summary: "x",
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner checkpoint: %v", err)
	}
	if err := s.FinishRun(ctx, "alice", run.ID, "failed"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SaveRunCheckpoint(ctx, "alice", run.ID, CheckpointInput{
		CompactionID: "cmp_late", Summary: "late",
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("checkpoint after terminal: %v", err)
	}
	if got, _, _ := s.GetRunCheckpoint(ctx, "alice", run.ID); got.CheckpointID != "cmp_2" {
		t.Fatalf("late checkpoint replaced old: %+v", got)
	}
}

func TestToolBatchStateIsOwnerScopedAndAppendOnly(t *testing.T) {
	s, _, _ := newTestStore(t)
	ctx := context.Background()
	_, run := seedRunWithSnapshot(t, s, "tool-batch-1", "run_tool_batch_01")
	first := json.RawMessage(`{"batch_id":"b1","next_index":0,"value":1}`)
	if err := s.SaveToolBatch(ctx, "alice", run.ID, "b1", first); err != nil {
		t.Fatalf("SaveToolBatch: %v", err)
	}
	if got, ok, err := s.GetToolBatch(ctx, "alice", run.ID, "b1"); err != nil || !ok || string(got) != string(first) {
		t.Fatalf("GetToolBatch = %s ok=%v err=%v", got, ok, err)
	}
	second := json.RawMessage(`{"batch_id":"b1","next_index":1,"value":2}`)
	if err := s.SaveToolBatch(ctx, "alice", run.ID, "b1", second); err != nil {
		t.Fatalf("SaveToolBatch second: %v", err)
	}
	if got, ok, _ := s.GetToolBatch(ctx, "alice", run.ID, "b1"); !ok || string(got) != string(second) {
		t.Fatalf("latest tool batch = %s ok=%v", got, ok)
	}
	if _, ok, err := s.GetToolBatch(ctx, "alice", run.ID, "missing"); err != nil || ok {
		t.Fatalf("missing batch: ok=%v err=%v", ok, err)
	}
	if _, _, err := s.GetToolBatch(ctx, "bob", run.ID, "b1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner tool batch read: %v", err)
	}
	if err := s.SaveToolBatch(ctx, "alice", run.ID, "b1", json.RawMessage(`{"batch_id":"other"}`)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("mismatched batch payload: %v", err)
	}
	if err := s.SaveToolBatch(ctx, "alice", run.ID, "b1", json.RawMessage(`not-json`)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid batch payload: %v", err)
	}
	if err := s.FinishRun(ctx, "alice", run.ID, "succeeded"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveToolBatch(ctx, "alice", run.ID, "b1", second); !errors.Is(err, ErrConflict) {
		t.Fatalf("tool batch after terminal: %v", err)
	}
}
