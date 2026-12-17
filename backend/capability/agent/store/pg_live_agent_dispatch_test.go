//go:build pg_live

package store

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
)

func pgSeedClaimed(t *testing.T, s *S, key string) (SendOutput, Message) {
	t.Helper()
	ctx := context.Background()
	out, err := s.SendFirst(ctx, firstSend("alice", key, "pg-fp-"+key))
	if err != nil {
		t.Fatalf("SendFirst: %v", err)
	}
	q, msgs, err := s.GetQueue(ctx, "alice", out.SessionID)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("GetQueue: %+v %v", msgs, err)
	}
	msg, err := s.ClaimQueuedMessage(ctx, "alice", out.SessionID, msgs[0].ID, q.Revision)
	if err != nil {
		t.Fatalf("ClaimQueuedMessage: %v", err)
	}
	return out, msg
}

func TestPG_Live_AgentDispatchSnapshotAndControlTask(t *testing.T) {
	s, db, _ := openPGAgentStore(t)
	ctx := context.Background()
	sent, msg := pgSeedClaimed(t, s, "pg-recovery-1")
	list, err := s.NextClaimedMessagesWithoutRun(ctx, 10)
	if err != nil || len(list) != 1 || list[0].MessageID != msg.ID {
		t.Fatalf("claimed-without-run = %+v %v", list, err)
	}
	if _, err := s.StartRunForMessageWithSnapshot(ctx, "alice", sent.SessionID, msg.ID,
		Run{ID: "run_pg_atomic"}, `{"run_id":"other","session_id":"x"}`); !errors.Is(err, ErrInvalid) {
		t.Fatalf("mismatched snapshot must be refused: %v", err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_runs WHERE id='run_pg_atomic'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rejected snapshot inserted a run: %d %v", n, err)
	}
	body := fmt.Sprintf(`{"run_id":"run_pg_atomic","session_id":"%s"}`, sent.SessionID)
	run, err := s.StartRunForMessageWithSnapshot(ctx, "alice", sent.SessionID, msg.ID,
		Run{ID: "run_pg_atomic"}, body)
	if err != nil || run.ID != "run_pg_atomic" {
		t.Fatalf("StartRunForMessageWithSnapshot: %+v %v", run, err)
	}
	if got, err := s.GetRunSnapshot(ctx, "alice", run.ID); err != nil || got != body {
		t.Fatalf("snapshot alongside run = %q %v", got, err)
	}
	runs, err := s.NextQueuedRunsWithoutControlTask(ctx, 10)
	if err != nil || len(runs) != 1 || runs[0].ID != run.ID {
		t.Fatalf("queued run without control task = %+v %v", runs, err)
	}
	if err := s.BindRunControlTask(ctx, "alice", run.ID, "task_pg_1"); err != nil {
		t.Fatalf("BindRunControlTask: %v", err)
	}
	if err := s.BindRunControlTask(ctx, "alice", run.ID, "task_pg_1"); err != nil {
		t.Fatalf("idempotent BindRunControlTask: %v", err)
	}
	if err := s.BindRunControlTask(ctx, "alice", run.ID, "task_pg_2"); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflicting BindRunControlTask: %v", err)
	}
	if taskID, err := s.GetRunControlTask(ctx, "alice", run.ID); err != nil || taskID != "task_pg_1" {
		t.Fatalf("GetRunControlTask = %q %v", taskID, err)
	}
	if _, err := s.GetRunControlTask(ctx, "bob", run.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner association read: %v", err)
	}
	if runs, err := s.NextQueuedRunsWithoutControlTask(ctx, 10); err != nil || len(runs) != 0 {
		t.Fatalf("bound run still queued for recovery: %+v %v", runs, err)
	}
	if started, err := s.MarkRunRunning(ctx, "alice", run.ID); err != nil || started.Status != "running" || started.StartedAt == nil {
		t.Fatalf("MarkRunRunning = %+v %v", started, err)
	}
	if err := s.FinishRun(ctx, "alice", run.ID, "succeeded"); err != nil {
		t.Fatalf("FinishRun: %v", err)
	}
	if got, _ := s.GetMessage(ctx, "alice", msg.ID); got.Status != "completed" || got.CompletedAt == nil {
		t.Fatalf("terminal message = %+v", got)
	}
	if q, _, _ := s.GetQueue(ctx, "alice", sent.SessionID); q.ActiveRunID != "" {
		t.Fatalf("terminal run still owns queue: %q", q.ActiveRunID)
	}
	if _, err := s.MarkRunRunning(ctx, "alice", run.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("MarkRunRunning after terminal: %v", err)
	}
}

func TestPG_Live_AgentCancelRunClosesClaimedMessage(t *testing.T) {
	s, _, _ := openPGAgentStore(t)
	ctx := context.Background()
	sent, msg := pgSeedClaimed(t, s, "pg-cancel-msg")
	body := fmt.Sprintf(`{"run_id":"run_pg_cancel_msg","session_id":"%s"}`, sent.SessionID)
	run, err := s.StartRunForMessageWithSnapshot(ctx, "alice", sent.SessionID, msg.ID,
		Run{ID: "run_pg_cancel_msg"}, body)
	if err != nil {
		t.Fatal(err)
	}
	status, err := s.CancelRun(ctx, "alice", run.ID, "user stop")
	if err != nil || status != "canceled" {
		t.Fatalf("CancelRun = %q %v", status, err)
	}
	if got, _ := s.GetMessage(ctx, "alice", msg.ID); got.Status != "completed" || got.CompletedAt == nil {
		t.Fatalf("canceled run message = %+v", got)
	}
	if q, _, _ := s.GetQueue(ctx, "alice", sent.SessionID); q.ActiveRunID != "" {
		t.Fatalf("canceled run still owns queue: %q", q.ActiveRunID)
	}
	if list, err := s.NextClaimedMessagesWithoutRun(ctx, 10); err != nil || len(list) != 0 {
		t.Fatalf("canceled message still resumable: %+v %v", list, err)
	}
}

func TestPG_Live_AgentControlTaskConcurrentBindConverges(t *testing.T) {
	s, db, _ := openPGAgentStore(t)
	ctx := context.Background()
	run := testRun()
	run.ID = "run_pg_bind_race"
	if err := s.CreateRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- s.BindRunControlTask(ctx, "alice", run.ID, "task_pg_race")
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent same-task bind must converge: %v", err)
		}
	}
	if taskID, err := s.GetRunControlTask(ctx, "alice", run.ID); err != nil || taskID != "task_pg_race" {
		t.Fatalf("association after race = %q %v", taskID, err)
	}
	var events int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_run_events WHERE run_id=$1 AND kind='control_task'`, run.ID).Scan(&events); err != nil || events != 1 {
		t.Fatalf("control_task rows after race = %d err=%v", events, err)
	}
	got, _ := s.GetRun(ctx, "alice", run.ID)
	if got.LatestSeq != 1 || got.EventCount != 1 {
		t.Fatalf("race counters = latest %d count %d", got.LatestSeq, got.EventCount)
	}
}
