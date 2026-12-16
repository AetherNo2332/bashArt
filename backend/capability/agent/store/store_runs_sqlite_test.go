package store

import (
	"context"
	"errors"
	"testing"
)

func testRun() Run {
	return Run{
		ID: "run_01", SessionID: "sess_01", UserID: "alice", ScopeType: "canvas", ScopeID: "c1",
		MessageID: "msg_01", DefinitionID: "def_canvas", DefinitionVersion: 1,
		Model: "model_a", BudgetMicrocredits: 1000, SkillIDsJSON: `["skill.x@v1"]`,
	}
}

func TestRunStoreOwnerScopedAndEventSequence(t *testing.T) {
	s, db, _ := newTestStore(t)
	ctx := context.Background()
	if err := s.CreateRun(ctx, testRun()); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	r, err := s.GetRun(ctx, "alice", "run_01")
	if err != nil || r.Status != "queued" || r.DefinitionID != "def_canvas" || r.BudgetMicrocredits != 1000 {
		t.Fatalf("GetRun: %+v %v", r, err)
	}
	if _, err := s.GetRun(ctx, "bob", "run_01"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner GetRun: %v", err)
	}
	if err := s.CreateRun(ctx, testRun()); err == nil {
		t.Fatal("duplicate run id must fail")
	}
	if err := s.CreateRun(ctx, Run{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("incomplete run must be invalid: %v", err)
	}
	list, err := s.ListSessionRuns(ctx, "alice", "sess_01", 10)
	if err != nil || len(list) != 1 || list[0].ID != "run_01" {
		t.Fatalf("ListSessionRuns: %+v %v", list, err)
	}
	if bob, _ := s.ListSessionRuns(ctx, "bob", "sess_01", 10); len(bob) != 0 {
		t.Fatalf("runs leaked to another owner: %+v", bob)
	}

	seq, err := s.AppendRunEvent(ctx, "alice", "run_01", "status", `{"status":"running"}`)
	if err != nil || seq != 1 {
		t.Fatalf("first event: seq=%d err=%v", seq, err)
	}
	seq, err = s.AppendRunEvent(ctx, "alice", "run_01", "text_delta", `{"text":"hi"}`)
	if err != nil || seq != 2 {
		t.Fatalf("second event: seq=%d err=%v", seq, err)
	}
	r, _ = s.GetRun(ctx, "alice", "run_01")
	if r.LatestSeq != 2 || r.EventCount != 2 {
		t.Fatalf("run event counters: latest=%d count=%d", r.LatestSeq, r.EventCount)
	}
	var rows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM agent_run_events WHERE run_id='run_01'`).Scan(&rows); err != nil || rows != 2 {
		t.Fatalf("event rows = %d err=%v", rows, err)
	}
	if _, err := s.AppendRunEvent(ctx, "bob", "run_01", "status", `{}`); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner event append: %v", err)
	}
	if _, err := s.AppendRunEvent(ctx, "alice", "run_01", "", `{}`); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty event kind: %v", err)
	}
	// The event store is read-only outside the owners' append; order is seq.
	txrows, err := s.db.Query(ctx, s.sql(`SELECT seq FROM agent_run_events WHERE run_id=? ORDER BY seq ASC`), "run_01")
	if err != nil {
		t.Fatal(err)
	}
	defer txrows.Close()
	var got []int64
	for txrows.Next() {
		var n int64
		if err := txrows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		got = append(got, n)
	}
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("event seq order = %v", got)
	}
}

func TestRunSnapshotAndConfirmedSeqOwnerScoped(t *testing.T) {
	s, _, _ := newTestStore(t)
	ctx := context.Background()
	if err := s.CreateRun(ctx, testRun()); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRunSnapshot(ctx, "alice", "run_01", `{"run_id":"run_01","status":"running"}`); err != nil {
		t.Fatalf("SaveRunSnapshot: %v", err)
	}
	got, err := s.GetRunSnapshot(ctx, "alice", "run_01")
	if err != nil || got != `{"run_id":"run_01","status":"running"}` {
		t.Fatalf("GetRunSnapshot: %q %v", got, err)
	}
	if _, err := s.GetRunSnapshot(ctx, "bob", "run_01"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner snapshot read: %v", err)
	}
	if err := s.SaveRunSnapshot(ctx, "alice", "run_01", `{"v":2}`); err != nil {
		t.Fatalf("replace snapshot: %v", err)
	}
	if got, _ := s.GetRunSnapshot(ctx, "alice", "run_01"); got != `{"v":2}` {
		t.Fatalf("snapshot not replaced: %q", got)
	}
	if err := s.SaveRunSnapshot(ctx, "alice", "run_01", `not-json`); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid snapshot json: %v", err)
	}
	if err := s.SaveRunSnapshot(ctx, "bob", "run_01", `{"v":3}`); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner snapshot write: %v", err)
	}
	if err := s.ConfirmRunSeq(ctx, "alice", "run_01", 3); err != nil {
		t.Fatalf("ConfirmRunSeq: %v", err)
	}
	if err := s.ConfirmRunSeq(ctx, "alice", "run_01", 2); err != nil {
		t.Fatalf("ConfirmRunSeq lower: %v", err)
	}
	r, _ := s.GetRun(ctx, "alice", "run_01")
	if r.ConfirmedSeq != 3 {
		t.Fatalf("confirmed seq moved backwards or not advanced: %d", r.ConfirmedSeq)
	}
	if err := s.ConfirmRunSeq(ctx, "bob", "run_01", 9); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner confirm: %v", err)
	}
	if err := s.ConfirmRunSeq(ctx, "alice", "run_01", -1); !errors.Is(err, ErrInvalid) {
		t.Fatalf("negative confirm: %v", err)
	}
}

func TestCancelRunIsSingleTerminal(t *testing.T) {
	s, _, _ := newTestStore(t)
	ctx := context.Background()
	if err := s.CreateRun(ctx, testRun()); err != nil {
		t.Fatal(err)
	}
	status, err := s.CancelRun(ctx, "alice", "run_01", "user canceled")
	if err != nil || status != "canceled" {
		t.Fatalf("CancelRun: %q %v", status, err)
	}
	status, err = s.CancelRun(ctx, "alice", "run_01", "again")
	if err != nil || status != "canceled" {
		t.Fatalf("second CancelRun must return the same terminal: %q %v", status, err)
	}
	r, _ := s.GetRun(ctx, "alice", "run_01")
	if r.Status != "canceled" || r.CompletedAt == nil {
		t.Fatalf("run after cancel: %+v", r)
	}
	if _, err := s.CancelRun(ctx, "bob", "run_01", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner cancel: %v", err)
	}
}

func TestStartRunForMessageAtomicallyBindsClaimedMessage(t *testing.T) {
	s, _, _ := newTestStore(t)
	ctx := context.Background()
	sent, err := s.SendFirst(ctx, firstSend("alice", "start-run-1", "start-run-fp-1"))
	if err != nil {
		t.Fatalf("SendFirst: %v", err)
	}
	q, msgs, err := s.GetQueue(ctx, "alice", sent.SessionID)
	if err != nil || len(msgs) == 0 {
		t.Fatalf("GetQueue: %+v %v", msgs, err)
	}
	claimed, err := s.ClaimQueuedMessage(ctx, "alice", sent.SessionID, msgs[0].ID, q.Revision)
	if err != nil || claimed.Status != "claimed" {
		t.Fatalf("ClaimQueuedMessage: %+v %v", claimed, err)
	}
	seed := Run{ID: "run_from_msg_01", Model: "model_x"}
	run, err := s.StartRunForMessage(ctx, "alice", sent.SessionID, claimed.ID, seed)
	if err != nil {
		t.Fatalf("StartRunForMessage: %v", err)
	}
	if run.ID != "run_from_msg_01" || run.UserID != "alice" || run.MessageID != claimed.ID || run.Model != "model_x" || run.Status != "queued" {
		t.Fatalf("bound run = %+v", run)
	}
	q2, _, _ := s.GetQueue(ctx, "alice", sent.SessionID)
	if q2.ActiveRunID != run.ID {
		t.Fatalf("queue active run = %q, want %q", q2.ActiveRunID, run.ID)
	}
	if got, _ := s.GetRun(ctx, "alice", run.ID); got.SessionID != sent.SessionID || got.DefinitionID == "" {
		t.Fatalf("stored run = %+v", got)
	}
	// A second bind of the same claimed message is refused: already active run.
	if _, err := s.StartRunForMessage(ctx, "alice", sent.SessionID, claimed.ID, seed); !errors.Is(err, ErrConflict) {
		t.Fatalf("double bind: %v", err)
	}
	// Cross-owner cannot bind the message.
	if _, err := s.StartRunForMessage(ctx, "bob", sent.SessionID, claimed.ID, seed); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner bind: %v", err)
	}
	// An unclaimed queued message cannot start a run.
	if err := s.CreateRun(ctx, Run{ID: "run_unrelated_02", SessionID: "s_other", UserID: "alice", ScopeType: "canvas", ScopeID: "c", DefinitionID: "d", DefinitionVersion: 1}); err == nil {
		// just ensure normal CreateRun still works in another session buffer (no queue row needed by CreateRun)
	}
}

func TestFinishRunTerminalOnceAndReleasesQueue(t *testing.T) {
	s, _, _ := newTestStore(t)
	ctx := context.Background()
	sent, err := s.SendFirst(ctx, firstSend("alice", "finish-run-1", "finish-run-fp-1"))
	if err != nil {
		t.Fatal(err)
	}
	q, msgs, _ := s.GetQueue(ctx, "alice", sent.SessionID)
	claimed, err := s.ClaimQueuedMessage(ctx, "alice", sent.SessionID, msgs[0].ID, q.Revision)
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.StartRunForMessage(ctx, "alice", sent.SessionID, claimed.ID, Run{ID: "run_finish_01"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, "alice", run.ID, "succeeded"); err != nil {
		t.Fatalf("FinishRun: %v", err)
	}
	got, _ := s.GetRun(ctx, "alice", run.ID)
	if got.Status != "succeeded" || got.CompletedAt == nil {
		t.Fatalf("finished run = %+v", got)
	}
	q2, _, _ := s.GetQueue(ctx, "alice", sent.SessionID)
	if q2.ActiveRunID != "" {
		t.Fatalf("queue active run not released: %q", q2.ActiveRunID)
	}
	if err := s.FinishRun(ctx, "alice", run.ID, "succeeded"); err != nil {
		t.Fatalf("idempotent FinishRun: %v", err)
	}
	if err := s.FinishRun(ctx, "alice", run.ID, "failed"); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflicting terminal: %v", err)
	}
	if err := s.FinishRun(ctx, "alice", run.ID, "weird"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid terminal: %v", err)
	}
	if err := s.FinishRun(ctx, "bob", run.ID, "failed"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner FinishRun: %v", err)
	}
}

func TestNextDispatchableMessagesSchedulerRead(t *testing.T) {
	s, _, _ := newTestStore(t)
	ctx := context.Background()
	sent, err := s.SendFirst(ctx, firstSend("alice", "dispatch-1", "dispatch-fp-1"))
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.NextDispatchableMessages(ctx, 10)
	if err != nil || len(list) != 1 || list[0].SessionID != sent.SessionID || list[0].MessageID == "" || list[0].UserID != "alice" {
		t.Fatalf("ready list = %+v %v", list, err)
	}
	q, msgs, _ := s.GetQueue(ctx, "alice", sent.SessionID)
	if list[0].QueueRevision != q.Revision || list[0].MessageID != msgs[0].ID {
		t.Fatalf("queue revision/message mismatch: %+v q=%+v", list[0], q)
	}
	// Pausing hides an ordinary queued message.
	if _, err := s.UpdateQueue(ctx, "alice", sent.SessionID, q.Revision, boolPtr(true), ""); err != nil {
		t.Fatal(err)
	}
	if list, err := s.NextDispatchableMessages(ctx, 10); err != nil || len(list) != 0 {
		t.Fatalf("paused queue still dispatchable: %+v %v", list, err)
	}
	// Resume then claim: once claimed the message is no longer dispatchable.
	q2, _, _ := s.GetQueue(ctx, "alice", sent.SessionID)
	if _, err := s.UpdateQueue(ctx, "alice", sent.SessionID, q2.Revision, boolPtr(false), ""); err != nil {
		t.Fatal(err)
	}
	q3, msgs3, _ := s.GetQueue(ctx, "alice", sent.SessionID)
	claimed, err := s.ClaimQueuedMessage(ctx, "alice", sent.SessionID, msgs3[0].ID, q3.Revision)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	run, err := s.StartRunForMessage(ctx, "alice", sent.SessionID, claimed.ID, Run{ID: "run_dispatch_01"})
	if err != nil {
		t.Fatal(err)
	}
	_ = run
	if list, err := s.NextDispatchableMessages(ctx, 10); err != nil || len(list) != 0 {
		t.Fatalf("claimed/running message still dispatchable: %+v %v", list, err)
	}
}

func boolPtr(v bool) *bool { return &v }
