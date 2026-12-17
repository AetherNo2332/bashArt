package workerhttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	agentapi "bashart/backend/capability/agent/api"
	"bashart/backend/capability/agent/snapshot"
	"bashart/backend/capability/agent/store"
	"bashart/backend/foundation/agentprotocol"
)

func countRunEventKind(t *testing.T, st *store.S, runID, kind string) int {
	t.Helper()
	events, err := st.ListRunEventsAfter(context.Background(), "alice", runID, 0, 500)
	if err != nil {
		t.Fatalf("ListRunEventsAfter: %v", err)
	}
	n := 0
	for _, ev := range events {
		if ev.Kind == kind {
			n++
		}
	}
	return n
}

// TestContinuationRecoveryRebasesCheckpointPreservesAssetsAndDedupesFinalText
// covers the cross-Run continuation rebuild: a prior terminal Run's confirmed
// events, durable tool batch, receipt and checkpoint become the new snapshot's
// prior branch. Asset-bearing tool content survives, the final text is not
// duplicated, all prior messages stay injected, and the new Run's confirmation
// watermark is 0 (the carried checkpoint is rebased to that watermark rather
// than mixing the prior Run's event sequence).
func TestContinuationRecoveryRebasesCheckpointPreservesAssetsAndDedupesFinalText(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	env := newTakeoverEnv(t, now)
	started := env.startRun("run_prior", "first question")
	lease := env.claimAs("worker-1")

	if _, err := env.ctrl.Events(ctx, "worker-1", EventsRequest{Lease: lease, Events: []store.WorkerEvent{
		{EventID: "evt_c_text0", Kind: "text_delta", Text: "checking"},
		{EventID: "evt_c_call1", Kind: "tool_call", CallID: "call_1", Name: "critique.report.read"},
	}}); err != nil {
		t.Fatalf("Events step0: %v", err)
	}
	stepID := recoveryStepID(started.RunID, 0)
	batchID := recoveryBatchID(started.RunID, stepID)
	result := takeoverAssetResult("call_1", `{"ok":true}`)
	rawBatch := mustJSON(t, takeoverBatch(batchID, stepID, []map[string]any{
		takeoverCall("call_1", `{"report_id":"r1"}`, true, result),
	}))
	if err := env.store.SaveToolBatch(ctx, "alice", started.RunID, batchID, json.RawMessage(rawBatch)); err != nil {
		t.Fatalf("SaveToolBatch: %v", err)
	}
	env.beginCompleteReceipt(started.RunID, "call_1", mustJSON(t, result))
	// Confirmed tool result event and the final answer text_delta for step 1.
	if _, err := env.ctrl.Events(ctx, "worker-1", EventsRequest{Lease: lease, Events: []store.WorkerEvent{
		{EventID: "evt_c_toolres1", Kind: "tool_result", CallID: "call_1", Name: "critique.report.read", Status: "ok", Text: `{"ok":true}`},
		{EventID: "evt_c_text1", Kind: "text_delta", Text: "final answer"},
	}}); err != nil {
		t.Fatalf("Events step1: %v", err)
	}
	if cr, err := env.ctrl.Compaction(ctx, "worker-1", CompactionRequest{Lease: lease, CompactionID: "cmp_cont", Reason: "manual",
		Checkpoint: CompactionCheckpoint{Summary: "short summary", ReplacesThroughIndex: 0, TokensBefore: 100, TokensAfter: 10}}); err != nil || cr.Status != "accepted" {
		t.Fatalf("Compaction: %+v %v", cr, err)
	}
	priorBefore, _ := env.store.GetRun(ctx, "alice", started.RunID)
	if priorBefore.ConfirmedSeq == 0 {
		t.Fatalf("precondition: prior run confirmed seq = %d", priorBefore.ConfirmedSeq)
	}
	tr, err := env.ctrl.Terminal(ctx, "worker-1", TerminalRequest{Lease: lease, Status: "succeeded", FinalText: "final answer"})
	if err != nil || tr.Status != "succeeded" || tr.Duplicate {
		t.Fatalf("prior Terminal: %+v %v", tr, err)
	}

	target := store.Run{ID: "run_next", SessionID: started.SessionID, UserID: "alice"}
	rec, err := buildContinuationRecovery(ctx, env.store, target)
	if err != nil {
		t.Fatalf("buildContinuationRecovery: %v", err)
	}
	if rec == nil || len(rec.Entries) != 4 {
		t.Fatalf("continuation entries = %+v", rec)
	}
	roles := []string{"user", "assistant", "tool", "assistant"}
	for i, want := range roles {
		if rec.Entries[i].Role != want {
			t.Fatalf("entry %d role = %q want %q", i, rec.Entries[i].Role, want)
		}
	}
	if len(rec.InjectedMessageIDs) != 1 || rec.InjectedMessageIDs[0] != started.MessageID {
		t.Fatalf("continuation injected ids = %v, want [%s]", rec.InjectedMessageIDs, started.MessageID)
	}
	if rec.ConfirmedSeq != 0 {
		t.Fatalf("continuation watermarks must start at the new run's 0, got %d (prior confirmed %d)", rec.ConfirmedSeq, priorBefore.ConfirmedSeq)
	}
	if rec.Checkpoint == nil || rec.Checkpoint.ID != "cmp_cont" || rec.Checkpoint.ThroughEntryID != rec.Entries[0].ID || rec.Checkpoint.ConfirmedSeq != 0 {
		t.Fatalf("rebased continuation checkpoint = %+v", rec.Checkpoint)
	}
	if a := rec.Entries[1].Content[0]; a.Type != "text" || a.Text != "checking" {
		t.Fatalf("assistant text = %+v", a)
	}
	if len(rec.Entries[1].ToolCalls) != 1 || rec.Entries[1].ToolCalls[0].CallID != "call_1" || rec.Entries[1].ToolCalls[0].ReceiptID != "op_receipt_call_1" {
		t.Fatalf("assistant tool calls = %+v", rec.Entries[1].ToolCalls)
	}
	tool := rec.Entries[2]
	if tool.ToolCallID != "call_1" || tool.IsError || len(tool.Content) != 3 {
		t.Fatalf("continued tool entry = %+v", tool)
	}
	if a := tool.Content[1]; a.Type != "asset" || a.Ref != "asset_01" || a.Version != "v3" || a.Kind != "image" || a.MimeType != "image/png" || a.Alt != "cover" {
		t.Fatalf("continued asset part = %+v", a)
	}
	if text := rec.Entries[3].Content; len(text) != 1 || text[0].Text != "final answer" || len(rec.Entries[3].ToolCalls) != 0 {
		t.Fatalf("deduped final assistant = %+v", rec.Entries[3])
	}

	// Feed the rebuilt prior branch into the next Run's frozen snapshot and
	// verify the exact wire shape the worker will decode.
	projector, err := snapshot.New(snapshot.Deps{})
	if err != nil {
		t.Fatal(err)
	}
	body, err := projector.Build(snapshot.Input{
		RunID: "run_next", SessionID: started.SessionID, OwnerUserID: "alice", MessageID: "msg_next",
		ScopeType: "drama", ScopeID: "work_01", Text: "next question", SelectionsJSON: "[]",
		BudgetMicrocredits: 3000, Definition: dispatchTestDefinition(), Recovery: rec,
	})
	if err != nil {
		t.Fatalf("Build continuation snapshot: %v", err)
	}
	view := parseTakeoverView(t, body)
	if len(view.Recovery.Entries) != 5 {
		t.Fatalf("continuation snapshot entries = %d, want 5", len(view.Recovery.Entries))
	}
	if view.Recovery.ConfirmedSeq != 0 || view.Recovery.Checkpoint == nil ||
		view.Recovery.Checkpoint.ConfirmedSeq != 0 || view.Recovery.Checkpoint.ThroughEntryID != view.Recovery.Entries[0].ID {
		t.Fatalf("continuation snapshot watermark/checkpoint = %+v", view.Recovery)
	}
	if len(view.Recovery.InjectedMessageIDs) != 1 || view.Recovery.InjectedMessageIDs[0] != started.MessageID {
		t.Fatalf("continuation snapshot injected ids = %v", view.Recovery.InjectedMessageIDs)
	}
	last := view.Recovery.Entries[4]
	if last.Role != "user" || last.MessageID != "msg_next" || last.RunID != "run_next" || last.Content[0].Text != "next question" ||
		view.Recovery.LeafID == nil || *view.Recovery.LeafID != last.ID {
		t.Fatalf("continuing leaf = %+v", last)
	}
	if a := view.Recovery.Entries[2].Content[1]; a.Type != "asset" || a.Ref != "asset_01" || a.Version != "v3" {
		t.Fatalf("continuation snapshot lost the asset part: %+v", a)
	}
}

// TestContinuationClosesUnfinishedPriorToolCallsWithoutResuming checks that a
// terminal prior Run's still-pending tool call becomes an honest error tool
// entry in the continuation ledger instead of an unresolved pending call that
// a new Run might resume and re-dispatch.
func TestContinuationClosesUnfinishedPriorToolCallsWithoutResuming(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 9, 10, 0, 0, time.UTC)
	env := newTakeoverEnv(t, now)
	started := env.startRun("run_canceled_prior", "do the thing")
	lease := env.claimAs("worker-1")
	if _, err := env.ctrl.Events(ctx, "worker-1", EventsRequest{Lease: lease, Events: []store.WorkerEvent{
		{EventID: "evt_u_call", Kind: "tool_call", CallID: "call_wait", Name: "critique.report.read"},
	}}); err != nil {
		t.Fatal(err)
	}
	stepID := recoveryStepID(started.RunID, 0)
	batchID := recoveryBatchID(started.RunID, stepID)
	pendingCall := map[string]any{
		"call_id": "call_wait", "name": "critique.report.read", "args": json.RawMessage(`{"report_id":"r9"}`),
		"decision": "pending_approval", "approval_id": "ap_wait", "tool_version": 3, "args_digest": "digest-wait",
	}
	if err := env.store.SaveToolBatch(ctx, "alice", started.RunID, batchID, json.RawMessage(mustJSON(t, takeoverBatch(batchID, stepID, []map[string]any{pendingCall})))); err != nil {
		t.Fatal(err)
	}
	// The run terminates without ever executing the pending call.
	if err := env.store.FinishRun(ctx, "alice", started.RunID, "canceled"); err != nil {
		t.Fatal(err)
	}
	rec, err := buildContinuationRecovery(ctx, env.store, store.Run{ID: "run_after_cancel", SessionID: started.SessionID, UserID: "alice"})
	if err != nil {
		t.Fatalf("buildContinuationRecovery: %v", err)
	}
	if len(rec.Entries) != 3 {
		t.Fatalf("entries = %+v", rec.Entries)
	}
	assistant := rec.Entries[1]
	if len(assistant.ToolCalls) != 1 || assistant.ToolCalls[0].CallID != "call_wait" {
		t.Fatalf("assistant calls = %+v", assistant.ToolCalls)
	}
	tool := rec.Entries[2]
	if tool.Role != "tool" || tool.ToolCallID != "call_wait" || !tool.IsError || len(tool.Content) != 1 ||
		!strings.Contains(tool.Content[0].Text, "prior run") {
		t.Fatalf("pending prior call was not closed with an honest error: %+v", tool)
	}
	// No assistant call on the branch is left unresolved.
	for _, e := range rec.Entries {
		if e.Role != "assistant" {
			continue
		}
		for _, c := range e.ToolCalls {
			found := false
			for _, t2 := range rec.Entries {
				if t2.Role == "tool" && t2.ToolCallID == c.CallID {
					found = true
				}
			}
			if !found {
				t.Fatalf("prior call %s is still pending in the continuation ledger", c.CallID)
			}
		}
	}
}

// TestContinuationFailsClosedOnInvalidPriorCheckpoint proves an invalid or
// unbound prior checkpoint is an explicit failure, never silently skipped.
func TestContinuationFailsClosedOnInvalidPriorCheckpoint(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 9, 20, 0, 0, time.UTC)

	t.Run("out-of-range through index", func(t *testing.T) {
		env := newTakeoverEnv(t, now)
		started := env.startRun("run_bad_prior_cp", "hi")
		lease := env.claimAs("worker-1")
		if _, err := env.ctrl.Events(ctx, "worker-1", EventsRequest{Lease: lease, Events: []store.WorkerEvent{
			{EventID: "evt_bp_text", Kind: "text_delta", Text: "answer"},
		}}); err != nil {
			t.Fatal(err)
		}
		if cr, err := env.ctrl.Compaction(ctx, "worker-1", CompactionRequest{Lease: lease, CompactionID: "cmp_bad_prior", Reason: "manual",
			Checkpoint: CompactionCheckpoint{Summary: "bad", ReplacesThroughIndex: 99, TokensBefore: 10, TokensAfter: 1}}); err != nil || cr.Status != "accepted" {
			t.Fatalf("precondition compaction: %+v %v", cr, err)
		}
		if _, err := env.ctrl.Terminal(ctx, "worker-1", TerminalRequest{Lease: lease, Status: "succeeded", FinalText: "answer"}); err != nil {
			t.Fatalf("Terminal: %v", err)
		}
		_, err := buildContinuationRecovery(ctx, env.store, store.Run{ID: "run_next2", SessionID: started.SessionID, UserID: "alice"})
		if !errors.Is(err, agentapi.ErrRecoveryUnavailable) || !strings.Contains(err.Error(), "checkpoint") {
			t.Fatalf("out-of-range prior checkpoint must fail closed: %v", err)
		}
	})

	t.Run("confirmed seq not bound to the run", func(t *testing.T) {
		env := newTakeoverEnv(t, now)
		started := env.startRun("run_unbound_prior_cp", "hi")
		lease := env.claimAs("worker-1")
		if _, err := env.ctrl.Events(ctx, "worker-1", EventsRequest{Lease: lease, Events: []store.WorkerEvent{
			{EventID: "evt_ub_text", Kind: "text_delta", Text: "answer"},
		}}); err != nil {
			t.Fatal(err)
		}
		if cr, err := env.ctrl.Compaction(ctx, "worker-1", CompactionRequest{Lease: lease, CompactionID: "cmp_unbound", Reason: "manual",
			Checkpoint: CompactionCheckpoint{Summary: "ok", ReplacesThroughIndex: 0, TokensBefore: 10, TokensAfter: 1}}); err != nil || cr.Status != "accepted" {
			t.Fatalf("precondition compaction: %+v %v", cr, err)
		}
		if err := env.store.FinishRun(ctx, "alice", started.RunID, "succeeded"); err != nil {
			t.Fatal(err)
		}
		if _, err := env.db.Exec(`UPDATE agent_run_checkpoints SET confirmed_seq=? WHERE run_id=?`, 999, started.RunID); err != nil {
			t.Fatal(err)
		}
		_, err := buildContinuationRecovery(ctx, env.store, store.Run{ID: "run_next3", SessionID: started.SessionID, UserID: "alice"})
		if !errors.Is(err, agentapi.ErrRecoveryUnavailable) || !strings.Contains(err.Error(), "not bound") {
			t.Fatalf("unbound prior checkpoint seq must fail closed: %v", err)
		}
	})
}

// TestContinuationRecoveryPriorRunCapBoundaries pins the 199/200/201 boundary:
// up to 200 prior Runs are accepted, 201 fails closed and is never silently
// truncated to the first page.
func TestContinuationRecoveryPriorRunCapBoundaries(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 9, 30, 0, 0, time.UTC)

	for _, tc := range []struct {
		prior    int
		accepted bool
	}{
		{prior: 199, accepted: true},
		{prior: 200, accepted: true},
		{prior: 201, accepted: false},
	} {
		t.Run(fmt.Sprintf("prior_%d", tc.prior), func(t *testing.T) {
			env := newTakeoverEnv(t, now)
			sent, err := env.store.SendFirst(ctx, store.SendInput{
				UserID: "alice", ScopeType: "drama", ScopeID: "work_01", IdempotencyKey: "k-limit", Fingerprint: "fp-limit",
				Text: "history message", DefinitionID: "def_test", DefinitionVersion: 1, ModelID: "model_a", Mode: "queue",
			})
			if err != nil {
				t.Fatalf("SendFirst: %v", err)
			}
			for i := 0; i < tc.prior; i++ {
				if err := env.store.CreateRun(ctx, store.Run{
					ID: fmt.Sprintf("run_limit_%03d", i), SessionID: sent.SessionID, UserID: "alice",
					ScopeType: "drama", ScopeID: "work_01", MessageID: sent.MessageID, Model: "model_a",
					DefinitionID: "def_test", DefinitionVersion: 1, Status: "succeeded",
				}); err != nil {
					t.Fatalf("CreateRun prior %d: %v", i, err)
				}
			}
			current := store.Run{
				ID: "run_limit_current", SessionID: sent.SessionID, UserID: "alice",
				ScopeType: "drama", ScopeID: "work_01", MessageID: sent.MessageID, Model: "model_a",
				DefinitionID: "def_test", DefinitionVersion: 1, Status: "queued",
			}
			if err := env.store.CreateRun(ctx, current); err != nil {
				t.Fatalf("CreateRun current: %v", err)
			}
			rec, err := buildContinuationRecovery(ctx, env.store, current)
			if tc.accepted {
				if err != nil {
					t.Fatalf("prior=%d must be accepted: %v", tc.prior, err)
				}
				if len(rec.Entries) != tc.prior || len(rec.InjectedMessageIDs) != tc.prior || rec.ConfirmedSeq != 0 {
					t.Fatalf("prior=%d rebuilt entries=%d injected=%d confirmed=%d", tc.prior, len(rec.Entries), len(rec.InjectedMessageIDs), rec.ConfirmedSeq)
				}
				// Every prior entry is preserved in chronological order with no page drop.
				for i, e := range rec.Entries {
					if e.Role != "user" || e.RunID == "run_limit_current" {
						t.Fatalf("prior=%d entry %d = %+v", tc.prior, i, e)
					}
				}
			} else {
				if !errors.Is(err, agentapi.ErrRecoveryUnavailable) || !strings.Contains(err.Error(), "200") ||
					!strings.Contains(err.Error(), "truncated") {
					t.Fatalf("prior=%d must fail closed without silent truncation: %v", tc.prior, err)
				}
				if rec != nil {
					t.Fatalf("prior=%d returned a partial recovery ledger", tc.prior)
				}
			}
		})
	}
}

// TestClaimOfTerminalRunReleaseFailureIsTracedAndRetried covers service.go's
// previously ignored leases.Finish error: claiming a control Task whose Run is
// already terminal records a pending release trace, surfaces the failed release
// instead of claiming, and a later Claim tick retries the same fenced release
// until the Task lease converges (while the Run keeps its single terminal
// canceled state).
func TestClaimOfTerminalRunReleaseFailureIsTracedAndRetried(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	env := newTakeoverEnv(t, now)
	started := env.startRun("run_term_claim", "hello")
	if status, err := env.store.CancelRun(ctx, "alice", started.RunID, "canceled before any worker claimed"); err != nil || status != "canceled" {
		t.Fatalf("precondition CancelRun: %q %v", status, err)
	}
	env.broker.finishFailures = 1
	if res, err := env.ctrl.Claim(ctx, "worker-1", 2); err == nil {
		t.Fatalf("Claim must surface the failed control lease release (got claim %+v)", res.Claim)
	} else if isFrameError(err, agentprotocol.CodeLeaseLost) {
		t.Fatalf("a pending release failure must not masquerade as a converged lease_lost: %v", err)
	}
	trace := releaseTrace(t, env.store, started.RunID)
	if len(trace) != 1 || trace[0]["state"] != "pending" || trace[0]["attempt"] != float64(1) ||
		trace[0]["task_id"] != started.TaskID || trace[0]["last_code"] != "finish_failed" {
		t.Fatalf("pending release trace = %+v", trace)
	}
	task := env.broker.tasks[started.TaskID]
	if task.Status != "running" || env.broker.finishCalls != 1 {
		t.Fatalf("precondition: task=%+v finishCalls=%d", task, env.broker.finishCalls)
	}
	// No claim is handed out: the run is terminal and the release is pending.
	if run, _ := env.store.GetRun(ctx, "alice", started.RunID); run.Status != "canceled" {
		t.Fatalf("run status changed by failed release: %+v", run)
	}

	// The next Claim tick (any worker) retries the pending release and converges.
	claim, err := env.ctrl.Claim(ctx, "worker-1", 2)
	if err != nil || claim.Claim != nil || claim.RetryAfterMS != 1000 {
		t.Fatalf("next Claim after release retry: %+v %v", claim, err)
	}
	if env.broker.finishCalls != 2 || env.broker.tasks[started.TaskID].Status != "canceled" {
		t.Fatalf("pending release did not converge: calls=%d task=%+v", env.broker.finishCalls, env.broker.tasks[started.TaskID])
	}
	trace = releaseTrace(t, env.store, started.RunID)
	if len(trace) != 2 || trace[1]["state"] != "released" || trace[1]["attempt"] != float64(2) || trace[1]["task_id"] != started.TaskID {
		t.Fatalf("converged release trace = %+v", trace)
	}
	// The terminal state stays single and unchanged.
	if run, _ := env.store.GetRun(ctx, "alice", started.RunID); run.Status != "canceled" {
		t.Fatalf("run status after release = %+v", run)
	}
	if n := countRunEventKind(t, env.store, started.RunID, "terminal"); n != 0 {
		t.Fatalf("canceling a never-claimed run wrote %d terminal events", n)
	}
	// A further Claim has nothing left to retry and nothing to hand out.
	if claim, err := env.ctrl.Claim(ctx, "worker-2", 2); err != nil || claim.Claim != nil {
		t.Fatalf("idle Claim after convergence: %+v %v", claim, err)
	}
	if traceAfter := releaseTrace(t, env.store, started.RunID); len(traceAfter) != 2 {
		t.Fatalf("converged release trace was appended again: %+v", traceAfter)
	}
}

// TestTerminalReleaseFailurePendingConvergesWithoutSecondTerminal covers the
// other side of the same invariant: a terminal state written while the control
// lease release failed leaves a pending trace; retrying the same terminal
// request converges the release without writing a second terminal state or
// terminal event.
func TestTerminalReleaseFailurePendingConvergesWithoutSecondTerminal(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 10, 10, 0, 0, time.UTC)
	env := newTakeoverEnv(t, now)
	started := env.startRun("run_term_retry", "hello")
	lease := env.claimAs("worker-1")
	env.broker.finishFailures = 1
	if _, err := env.ctrl.Terminal(ctx, "worker-1", TerminalRequest{Lease: lease, Status: "succeeded", FinalText: "done"}); err == nil {
		t.Fatal("Terminal must surface the pending control lease release")
	}
	run, _ := env.store.GetRun(ctx, "alice", started.RunID)
	if run.Status != "succeeded" || run.CompletedAt == nil || run.LatestSeq == 0 {
		t.Fatalf("terminal state was not durable: %+v", run)
	}
	if n := countRunEventKind(t, env.store, started.RunID, "terminal"); n != 1 {
		t.Fatalf("terminal events after first terminal = %d, want 1", n)
	}
	trace := releaseTrace(t, env.store, started.RunID)
	if len(trace) != 1 || trace[0]["state"] != "pending" || trace[0]["attempt"] != float64(1) || trace[0]["last_code"] != "finish_failed" {
		t.Fatalf("pending terminal release trace = %+v", trace)
	}

	// Repeating the same terminal request (same run + lease) retries the fenced
	// release through the duplicate path; the Task converges while the Run keeps
	// exactly one terminal state/event.
	res, err := env.ctrl.Terminal(ctx, "worker-1", TerminalRequest{Lease: lease, Status: "succeeded", FinalText: "done"})
	if err != nil || res.Status != "succeeded" || !res.Duplicate {
		t.Fatalf("duplicate Terminal retry: %+v %v", res, err)
	}
	if env.broker.finishCalls != 2 || env.broker.tasks[started.TaskID].Status != "completed" {
		t.Fatalf("duplicate terminal did not converge the Task release: calls=%d task=%+v", env.broker.finishCalls, env.broker.tasks[started.TaskID])
	}
	trace = releaseTrace(t, env.store, started.RunID)
	if len(trace) != 2 || trace[1]["state"] != "released" || trace[1]["attempt"] != float64(2) {
		t.Fatalf("released terminal trace = %+v", trace)
	}
	after, _ := env.store.GetRun(ctx, "alice", started.RunID)
	if after.Status != "succeeded" || after.ErrorCode != run.ErrorCode || after.CompletedAt == nil {
		t.Fatalf("terminal state changed on retry: before=%+v after=%+v", run, after)
	}
	if n := countRunEventKind(t, env.store, started.RunID, "terminal"); n != 1 {
		t.Fatalf("duplicate terminal wrote another terminal event: %d", n)
	}
	// The converged, released lease is no longer writable by the old worker.
	if _, err := env.ctrl.Terminal(ctx, "worker-1", TerminalRequest{Lease: lease, Status: "failed"}); !isFrameError(err, agentprotocol.CodeLeaseLost) {
		t.Fatalf("old lease after release must be rejected: %v", err)
	}
	if n := countRunEventKind(t, env.store, started.RunID, "terminal"); n != 1 {
		t.Fatalf("rejected stale terminal wrote a terminal event: %d", n)
	}
}

// TestCancelAndFinishRaceYieldsOneTerminalState drives Terminal and Cancel
// concurrently on the same fenced lease: exactly one terminal state is durable
// (one terminal event only when succeeded; none for cancellation), the loser
// gets a classified lease_lost, and the control Task release converges once.
func TestCancelAndFinishRaceYieldsOneTerminalState(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 10, 20, 0, 0, time.UTC)
	for i := 0; i < 12; i++ {
		t.Run(fmt.Sprintf("race_%02d", i), func(t *testing.T) {
			env := newTakeoverEnv(t, now)
			started := env.startRun(fmt.Sprintf("run_race_%02d", i), "hello")
			lease := env.claimAs("worker-1")
			var wg sync.WaitGroup
			var termRes TerminalResult
			var termErr error
			var cancelRes CancelResult
			var cancelErr error
			wg.Add(2)
			go func() {
				defer wg.Done()
				termRes, termErr = env.ctrl.Terminal(ctx, "worker-1", TerminalRequest{Lease: lease, Status: "succeeded", FinalText: "done"})
			}()
			go func() {
				defer wg.Done()
				cancelRes, cancelErr = env.ctrl.Cancel(ctx, "worker-1", lease, "user cancellation")
			}()
			wg.Wait()

			run, _ := env.store.GetRun(ctx, "alice", started.RunID)
			terminalEvents := countRunEventKind(t, env.store, started.RunID, "terminal")
			switch run.Status {
			case "succeeded":
				if terminalEvents != 1 || termErr != nil || termRes.Status != "succeeded" || termRes.Duplicate {
					t.Fatalf("succeeded winner inconsistent: events=%d term=%+v/%v cancel=%+v/%v", terminalEvents, termRes, termErr, cancelRes, cancelErr)
				}
				if cancelErr != nil && !isFrameError(cancelErr, agentprotocol.CodeLeaseLost) {
					t.Fatalf("losing cancel must be classified lease_lost: %v", cancelErr)
				}
				if cancelErr == nil && cancelRes.Status != "terminal" {
					t.Fatalf("losing cancel reported %+v", cancelRes)
				}
			case "canceled":
				if terminalEvents != 0 || cancelErr != nil || cancelRes.Status != "canceled" {
					t.Fatalf("canceled winner inconsistent: events=%d cancel=%+v/%v term=%+v/%v", terminalEvents, cancelRes, cancelErr, termRes, termErr)
				}
				if !isFrameError(termErr, agentprotocol.CodeLeaseLost) || termRes.Status != "" {
					t.Fatalf("losing terminal must be classified lease_lost and write nothing: %+v %v", termRes, termErr)
				}
			default:
				t.Fatalf("unexpected run status %q", run.Status)
			}
			if run.CompletedAt == nil {
				t.Fatalf("winner did not set completed_at: %+v", run)
			}
			// The control Task release converged to the single winning status.
			task := env.broker.tasks[started.TaskID]
			wantTaskStatus := "canceled"
			if run.Status == "succeeded" {
				wantTaskStatus = "completed"
			}
			if task.Status != wantTaskStatus || env.broker.finishCalls != 1 {
				t.Fatalf("task release = %+v calls=%d run=%s", task, env.broker.finishCalls, run.Status)
			}
			trace := releaseTrace(t, env.store, started.RunID)
			if len(trace) != 1 || trace[0]["state"] != "released" || trace[0]["status"] != run.Status {
				t.Fatalf("release trace = %+v (run=%s)", trace, run.Status)
			}
			// The terminal state is stable on a later read.
			again, _ := env.store.GetRun(ctx, "alice", started.RunID)
			if again.Status != run.Status || again.LatestSeq != run.LatestSeq || again.CompletedAt == nil {
				t.Fatalf("terminal state changed after the race: before=%+v after=%+v", run, again)
			}
		})
	}
}
