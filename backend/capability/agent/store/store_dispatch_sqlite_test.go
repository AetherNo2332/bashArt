package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func seedClaimedMessage(t *testing.T, s *S, key string) (SendOutput, Message) {
	t.Helper()
	ctx := context.Background()
	out, err := s.SendFirst(ctx, firstSend("alice", key, "fp-"+key))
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

func TestStartRunForMessageWithSnapshotIsAtomic(t *testing.T) {
	s, db, _ := newTestStore(t)
	ctx := context.Background()
	sent, msg := seedClaimedMessage(t, s, "atomic-snapshot-1")
	if _, err := s.StartRunForMessageWithSnapshot(ctx, "alice", sent.SessionID, msg.ID,
		Run{ID: "run_atomic"}, `not-json`); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid snapshot json: %v", err)
	}
	if _, err := s.StartRunForMessageWithSnapshot(ctx, "alice", sent.SessionID, msg.ID,
		Run{ID: "run_atomic"}, `{"run_id":"other","session_id":"`+sent.SessionID+`"}`); !errors.Is(err, ErrInvalid) {
		t.Fatalf("snapshot of another run: %v", err)
	}
	if countRows(t, db, "agent_runs") != 0 || countRows(t, db, "agent_run_snapshots") != 0 {
		t.Fatal("a rejected snapshot must leave neither a run nor a snapshot")
	}
	body := fmt.Sprintf(`{"run_id":"run_atomic","session_id":"%s"}`, sent.SessionID)
	run, err := s.StartRunForMessageWithSnapshot(ctx, "alice", sent.SessionID, msg.ID, Run{ID: "run_atomic"}, body)
	if err != nil {
		t.Fatalf("StartRunForMessageWithSnapshot: %v", err)
	}
	if run.ID != "run_atomic" || run.MessageID != msg.ID {
		t.Fatalf("bound run = %+v", run)
	}
	if got, err := s.GetRunSnapshot(ctx, "alice", run.ID); err != nil || got != body {
		t.Fatalf("snapshot committed with run = %q %v", got, err)
	}
	if _, err := s.GetRunSnapshot(ctx, "bob", run.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner snapshot read: %v", err)
	}
	if q, _, _ := s.GetQueue(ctx, "alice", sent.SessionID); q.ActiveRunID != run.ID {
		t.Fatalf("queue active run = %q", q.ActiveRunID)
	}
	secondBody := fmt.Sprintf(`{"run_id":"run_atomic_2","session_id":"%s"}`, sent.SessionID)
	if _, err := s.StartRunForMessageWithSnapshot(ctx, "alice", sent.SessionID, msg.ID,
		Run{ID: "run_atomic_2"}, secondBody); !errors.Is(err, ErrConflict) {
		t.Fatalf("second run bind must conflict: %v", err)
	}
	if countRows(t, db, "agent_runs") != 1 || countRows(t, db, "agent_run_snapshots") != 1 {
		t.Fatal("a rolled back second bind changed run/snapshot rows")
	}
}

func TestFinishAndCancelCloseMessageAndReleaseQueue(t *testing.T) {
	ctx := context.Background()
	for _, terminal := range []string{"succeeded", "canceled"} {
		t.Run(terminal, func(t *testing.T) {
			s, _, _ := newTestStore(t)
			sent, msg := seedClaimedMessage(t, s, "terminal-"+terminal)
			body := fmt.Sprintf(`{"run_id":"run_%s","session_id":"%s"}`, terminal, sent.SessionID)
			run, err := s.StartRunForMessageWithSnapshot(ctx, "alice", sent.SessionID, msg.ID,
				Run{ID: "run_" + terminal}, body)
			if err != nil {
				t.Fatal(err)
			}
			if terminal == "succeeded" {
				if err := s.FinishRun(ctx, "alice", run.ID, "succeeded"); err != nil {
					t.Fatalf("FinishRun: %v", err)
				}
			} else {
				if status, err := s.CancelRun(ctx, "alice", run.ID, "user"); err != nil || status != "canceled" {
					t.Fatalf("CancelRun: %q %v", status, err)
				}
			}
			got, err := s.GetMessage(ctx, "alice", msg.ID)
			if err != nil || got.Status != "completed" || got.CompletedAt == nil {
				t.Fatalf("terminal message = %+v %v", got, err)
			}
			if q, _, _ := s.GetQueue(ctx, "alice", sent.SessionID); q.ActiveRunID != "" {
				t.Fatalf("terminal run still owns active_run_id=%q", q.ActiveRunID)
			}
			if list, err := s.NextClaimedMessagesWithoutRun(ctx, 10); err != nil || len(list) != 0 {
				t.Fatalf("terminal message is still resumable as claimed: %+v %v", list, err)
			}
		})
	}
}

func TestDispatchRecoveryQueriesAndControlTaskAssociation(t *testing.T) {
	s, db, _ := newTestStore(t)
	ctx := context.Background()
	sent, msg := seedClaimedMessage(t, s, "recovery-query-1")
	list, err := s.NextClaimedMessagesWithoutRun(ctx, 10)
	if err != nil || len(list) != 1 || list[0].UserID != "alice" || list[0].SessionID != sent.SessionID ||
		list[0].MessageID != msg.ID {
		t.Fatalf("claimed-without-run = %+v %v", list, err)
	}
	// A paused queue hides a claimed message unless it was explicitly promoted.
	q, _, _ := s.GetQueue(ctx, "alice", sent.SessionID)
	paused := true
	if _, err := s.UpdateQueue(ctx, "alice", sent.SessionID, q.Revision, &paused, ""); err != nil {
		t.Fatal(err)
	}
	if list, err := s.NextClaimedMessagesWithoutRun(ctx, 10); err != nil || len(list) != 0 {
		t.Fatalf("paused recovery scan = %+v %v", list, err)
	}
	q, _, _ = s.GetQueue(ctx, "alice", sent.SessionID)
	if _, err := s.UpdateQueue(ctx, "alice", sent.SessionID, q.Revision, nil, msg.ID); err != nil {
		t.Fatal(err)
	}
	if list, err := s.NextClaimedMessagesWithoutRun(ctx, 10); err != nil || len(list) != 1 {
		t.Fatalf("promoted recovery scan = %+v %v", list, err)
	}
	body := fmt.Sprintf(`{"run_id":"run_recovery","session_id":"%s"}`, sent.SessionID)
	run, err := s.StartRunForMessageWithSnapshot(ctx, "alice", sent.SessionID, msg.ID, Run{ID: "run_recovery"}, body)
	if err != nil {
		t.Fatal(err)
	}
	if list, _ := s.NextClaimedMessagesWithoutRun(ctx, 10); len(list) != 0 {
		t.Fatal("a message with an active run is not a claimed-without-run candidate")
	}
	runs, err := s.NextQueuedRunsWithoutControlTask(ctx, 10)
	if err != nil || len(runs) != 1 || runs[0].ID != run.ID {
		t.Fatalf("queued runs without control task = %+v %v", runs, err)
	}
	if err := s.BindRunControlTask(ctx, "alice", run.ID, "task_1"); err != nil {
		t.Fatalf("BindRunControlTask: %v", err)
	}
	if taskID, err := s.GetRunControlTask(ctx, "alice", run.ID); err != nil || taskID != "task_1" {
		t.Fatalf("GetRunControlTask = %q %v", taskID, err)
	}
	if err := s.BindRunControlTask(ctx, "alice", run.ID, "task_1"); err != nil {
		t.Fatalf("idempotent bind: %v", err)
	}
	if err := s.BindRunControlTask(ctx, "alice", run.ID, "task_other"); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflicting task bind: %v", err)
	}
	if taskID, _ := s.GetRunControlTask(ctx, "alice", run.ID); taskID != "task_1" {
		t.Fatalf("conflicting bind overwrote the association: %q", taskID)
	}
	if err := s.BindRunControlTask(ctx, "bob", run.ID, "task_1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner bind: %v", err)
	}
	if _, err := s.GetRunControlTask(ctx, "bob", run.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner association read: %v", err)
	}
	if runs, err := s.NextQueuedRunsWithoutControlTask(ctx, 10); err != nil || len(runs) != 0 {
		t.Fatalf("associated run is still recovered: %+v %v", runs, err)
	}
	got, _ := s.GetRun(ctx, "alice", run.ID)
	if got.LatestSeq != 1 || got.EventCount != 1 {
		t.Fatalf("association event counters = latest %d count %d", got.LatestSeq, got.EventCount)
	}
	var events int
	if err := db.QueryRow(`SELECT COUNT(*) FROM agent_run_events WHERE run_id=? AND kind='control_task'`, run.ID).Scan(&events); err != nil || events != 1 {
		t.Fatalf("control_task events = %d err=%v", events, err)
	}
	started, err := s.MarkRunRunning(ctx, "alice", run.ID)
	if err != nil || started.Status != "running" || started.StartedAt == nil {
		t.Fatalf("MarkRunRunning = %+v %v", started, err)
	}
	if again, err := s.MarkRunRunning(ctx, "alice", run.ID); err != nil || again.Status != "running" {
		t.Fatalf("MarkRunRunning idempotent = %+v %v", again, err)
	}
	if err := s.FinishRun(ctx, "alice", run.ID, "succeeded"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MarkRunRunning(ctx, "alice", run.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("MarkRunRunning after terminal: %v", err)
	}
	if _, err := s.MarkRunRunning(ctx, "bob", run.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("MarkRunRunning cross-owner: %v", err)
	}
}
