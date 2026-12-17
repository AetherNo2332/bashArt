package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

func TestListSessionRunsForRecoveryDoesNotClampTheExplicitLimit(t *testing.T) {
	s, _, _ := newTestStore(t)
	ctx := context.Background()
	sent, _ := seedClaimedMessage(t, s, "recovery-limit-1")
	for i := 0; i < 5; i++ {
		if err := s.CreateRun(ctx, Run{ID: fmt.Sprintf("run_rec_%02d", i), SessionID: sent.SessionID, UserID: "alice",
			ScopeType: "drama", ScopeID: "work_01", MessageID: sent.MessageID, DefinitionID: "def_test", DefinitionVersion: 1}); err != nil {
			t.Fatalf("CreateRun %d: %v", i, err)
		}
	}
	// The explicit limit is honored exactly (no silent clamp to a different page size).
	got, err := s.ListSessionRunsForRecovery(ctx, "alice", sent.SessionID, 2)
	if err != nil || len(got) != 2 {
		t.Fatalf("limit 2: len=%d err=%v", len(got), err)
	}
	// The recovery builder asks for the cap + 2 rows; all rows come back.
	all, err := s.ListSessionRunsForRecovery(ctx, "alice", sent.SessionID, 202)
	if err != nil || len(all) != 5 {
		t.Fatalf("limit 202: len=%d err=%v", len(all), err)
	}
	// Another page size is honored (e.g. exactly the cap).
	atCap, err := s.ListSessionRunsForRecovery(ctx, "alice", sent.SessionID, 5)
	if err != nil || len(atCap) != 5 {
		t.Fatalf("limit 5: len=%d err=%v", len(atCap), err)
	}
	// Input validation and owner scoping.
	if _, err := s.ListSessionRunsForRecovery(ctx, "alice", sent.SessionID, 0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("zero limit: %v", err)
	}
	if _, err := s.ListSessionRunsForRecovery(ctx, "", sent.SessionID, 1); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty owner: %v", err)
	}
	if bob, err := s.ListSessionRunsForRecovery(ctx, "bob", sent.SessionID, 10); err != nil || len(bob) != 0 {
		t.Fatalf("cross-owner recovery list leaked: %+v %v", bob, err)
	}
}

func TestListRunReceiptsOwnerScopedAndIncludesIntents(t *testing.T) {
	s, _, _ := newTestStore(t)
	ctx := context.Background()
	_, run := seedRunWithSnapshot(t, s, "receipts-list-1", "run_receipts_list")
	_, _ = seedRunWithSnapshot(t, s, "receipts-list-2", "run_receipts_other")
	for i, key := range []string{"op_a", "op_b", "op_c"} {
		if _, _, err := s.BeginReceipt(ctx, Receipt{
			OperationKey: key, OwnerUserID: "alice", RunID: run.ID, CallID: fmt.Sprintf("call_%d", i),
			ToolName: "critique.report.read", ToolVersion: 1, RequestDigest: "d" + key, IntentJSON: "{}",
		}); err != nil {
			t.Fatalf("BeginReceipt %s: %v", key, err)
		}
	}
	if _, err := s.CompleteReceipt(ctx, "alice", "op_b", `{"call_id":"call_1","status":"ok"}`); err != nil {
		t.Fatalf("CompleteReceipt: %v", err)
	}
	rows, err := s.ListRunReceipts(ctx, "alice", run.ID)
	if err != nil || len(rows) != 3 {
		t.Fatalf("ListRunReceipts: len=%d err=%v", len(rows), err)
	}
	byKey := map[string]Receipt{}
	for _, r := range rows {
		if r.RunID != run.ID || r.OwnerUserID != "alice" {
			t.Fatalf("receipt leaked across owners/runs: %+v", r)
		}
		byKey[r.OperationKey] = r
	}
	if byKey["op_a"].Status != "intent" || byKey["op_b"].Status != "succeeded" ||
		byKey["op_b"].ResultJSON != `{"call_id":"call_1","status":"ok"}` || byKey["op_c"].Status != "intent" {
		t.Fatalf("receipts = %+v", byKey)
	}
	// Another owner and another run see nothing.
	if bob, err := s.ListRunReceipts(ctx, "bob", run.ID); err != nil || len(bob) != 0 {
		t.Fatalf("cross-owner receipts leaked: %+v %v", bob, err)
	}
	if other, err := s.ListRunReceipts(ctx, "alice", "run_receipts_other"); err != nil || len(other) != 0 {
		t.Fatalf("other run receipts leaked: %+v %v", other, err)
	}
	if _, err := s.ListRunReceipts(ctx, "", run.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty owner: %v", err)
	}
}

func TestControlLeaseReleaseTraceIsPendingUntilConverged(t *testing.T) {
	s, db, _ := newTestStore(t)
	ctx := context.Background()
	_, run := seedRunWithSnapshot(t, s, "release-trace-1", "run_release_trace")
	release := ControlLeaseRelease{RunID: run.ID, UserID: "alice", TaskID: "task_rt", WorkerID: "worker-1",
		Fence: 2, Status: "succeeded", Reason: "succeeded", State: "pending", LastCode: "finish_failed"}
	// A non-terminal run cannot have a control lease release trace.
	if err := s.RecordControlLeaseRelease(ctx, release); !errors.Is(err, ErrConflict) {
		t.Fatalf("release trace before terminal: %v", err)
	}
	if _, err := s.FinishRunTerminal(ctx, "alice", run.ID, TerminalInput{Status: "succeeded", FinalText: "done"}); err != nil {
		t.Fatalf("FinishRunTerminal: %v", err)
	}
	before, _ := s.GetRun(ctx, "alice", run.ID)
	if err := s.RecordControlLeaseRelease(ctx, release); err != nil {
		t.Fatalf("record pending release: %v", err)
	}
	pending, err := s.ListPendingControlLeaseReleases(ctx, 10)
	if err != nil || len(pending) != 1 || pending[0].TaskID != "task_rt" || pending[0].Attempt != 1 ||
		pending[0].State != "pending" || pending[0].LastCode != "finish_failed" || pending[0].UserID != "alice" {
		t.Fatalf("pending releases = %+v err=%v", pending, err)
	}
	// A failed retry is another pending attempt, not a second terminal state.
	if err := s.RecordControlLeaseRelease(ctx, release); err != nil {
		t.Fatalf("record second pending release: %v", err)
	}
	pending, err = s.ListPendingControlLeaseReleases(ctx, 10)
	if err != nil || len(pending) != 1 || pending[0].Attempt != 2 {
		t.Fatalf("pending releases after retry = %+v %v", pending, err)
	}
	// Convergence records one released trace and drops out of the pending list.
	released := release
	released.State, released.LastCode = "released", "already_released"
	if err := s.RecordControlLeaseRelease(ctx, released); err != nil {
		t.Fatalf("record released: %v", err)
	}
	pending, err = s.ListPendingControlLeaseReleases(ctx, 10)
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending releases after convergence = %+v %v", pending, err)
	}
	// Recording the same released fact again is idempotent (no new event/attempt).
	afterRelease, _ := s.GetRun(ctx, "alice", run.ID)
	if err := s.RecordControlLeaseRelease(ctx, released); err != nil {
		t.Fatalf("idempotent released: %v", err)
	}
	if got, _ := s.GetRun(ctx, "alice", run.ID); got.LatestSeq != afterRelease.LatestSeq {
		t.Fatalf("idempotent released trace appended an event: %d -> %d", afterRelease.LatestSeq, got.LatestSeq)
	}
	trace, err := s.ListRunEventsAfter(ctx, "alice", run.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var releaseEvents int
	var lastAttempt int
	for _, ev := range trace {
		if ev.Kind != "control_lease_release" {
			continue
		}
		releaseEvents++
		var payload struct {
			Attempt int    `json:"attempt"`
			State   string `json:"state"`
		}
		if err := json.Unmarshal([]byte(ev.PayloadJSON), &payload); err != nil {
			t.Fatal(err)
		}
		lastAttempt = payload.Attempt
	}
	if releaseEvents != 3 || lastAttempt != 3 {
		t.Fatalf("release trace events=%d lastAttempt=%d", releaseEvents, lastAttempt)
	}
	// The terminal state and its single terminal event are untouched by tracing.
	got, _ := s.GetRun(ctx, "alice", run.ID)
	if got.Status != "succeeded" || got.LatestSeq != before.LatestSeq+3 {
		t.Fatalf("run after release traces = %+v (before seq %d)", got, before.LatestSeq)
	}
	if n := countRows(t, db, "agent_run_events"); n != 4 {
		t.Fatalf("run events = %d, want 4 (1 terminal + 3 release trace)", n)
	}
	// Abandonment: a further pending record reaches the abandoned state, which
	// is no longer retried as pending.
	abandoned := ControlLeaseRelease{RunID: run.ID, UserID: "alice", TaskID: "task_rt", WorkerID: "worker-2",
		Fence: 3, Status: "succeeded", State: "pending", LastCode: "finish_failed"}
	if err := s.RecordControlLeaseRelease(ctx, abandoned); err != nil {
		t.Fatal(err)
	}
	abandoned.State = "abandoned"
	if err := s.RecordControlLeaseRelease(ctx, abandoned); err != nil {
		t.Fatal(err)
	}
	if pending, _ := s.ListPendingControlLeaseReleases(ctx, 10); len(pending) != 0 {
		t.Fatalf("abandoned release still pending: %+v", pending)
	}
	// Validation and connection to a terminal Run.
	if err := s.RecordControlLeaseRelease(ctx, ControlLeaseRelease{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty release: %v", err)
	}
	if err := s.RecordControlLeaseRelease(ctx, ControlLeaseRelease{RunID: run.ID, UserID: "alice",
		TaskID: "t", WorkerID: "w", Fence: 1, Status: "bogus", State: "pending"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad terminal status: %v", err)
	}
	if err := s.RecordControlLeaseRelease(ctx, ControlLeaseRelease{RunID: run.ID, UserID: "alice",
		TaskID: "t", WorkerID: "w", Fence: 1, Status: "succeeded", State: "bogus"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad release state: %v", err)
	}
	if err := s.RecordControlLeaseRelease(ctx, ControlLeaseRelease{RunID: run.ID, UserID: "bob",
		TaskID: "t", WorkerID: "w", Fence: 1, Status: "succeeded", State: "released"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner release trace: %v", err)
	}
}

func TestListPendingControlLeaseReleasesOnlyLatestPendingAcrossRuns(t *testing.T) {
	s, _, _ := newTestStore(t)
	ctx := context.Background()
	_, pendingRun := seedRunWithSnapshot(t, s, "release-list-1", "run_release_pending")
	_, convergedRun := seedRunWithSnapshot(t, s, "release-list-2", "run_release_done")
	_, runningRun := seedRunWithSnapshot(t, s, "release-list-3", "run_release_running")
	for _, id := range []string{pendingRun.ID, convergedRun.ID} {
		if err := s.FinishRun(ctx, "alice", id, "failed"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.RecordControlLeaseRelease(ctx, ControlLeaseRelease{RunID: pendingRun.ID, UserID: "alice",
		TaskID: "task_p", WorkerID: "worker-1", Fence: 1, Status: "failed", State: "pending", LastCode: "finish_failed"}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordControlLeaseRelease(ctx, ControlLeaseRelease{RunID: convergedRun.ID, UserID: "alice",
		TaskID: "task_c", WorkerID: "worker-1", Fence: 1, Status: "failed", State: "pending"}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordControlLeaseRelease(ctx, ControlLeaseRelease{RunID: convergedRun.ID, UserID: "alice",
		TaskID: "task_c", WorkerID: "worker-1", Fence: 1, Status: "failed", State: "released"}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordControlLeaseRelease(ctx, ControlLeaseRelease{RunID: runningRun.ID, UserID: "alice",
		TaskID: "task_r", WorkerID: "worker-1", Fence: 1, Status: "failed", State: "pending"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("non-terminal run trace: %v", err)
	}
	pending, err := s.ListPendingControlLeaseReleases(ctx, 10)
	if err != nil || len(pending) != 1 || pending[0].RunID != pendingRun.ID || pending[0].Status != "failed" {
		t.Fatalf("latest pending only = %+v %v", pending, err)
	}
	if none, err := s.ListPendingControlLeaseReleases(ctx, 0); err != nil || len(none) != 1 {
		t.Fatalf("default limit list = %+v %v", none, err)
	}
}
