package workerhttp

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/agent/snapshot"
	"bashart/backend/capability/agent/store"
	"bashart/backend/capability/agent/tasklease"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/agentprotocol"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

// takeoverBroker is a fenced Task double that follows the real scoped lease
// protocol the adapter relies on: claim increments the epoch, any stale worker
// or stale epoch is refused, terminal tasks are not claimable again, and a
// Finish failure leaves the lease live (so it is retried, not silently lost).
type takeoverBroker struct {
	mu             sync.Mutex
	now            time.Time
	order          []string
	tasks          map[string]*takeoverTask
	finishFailures int
	finishCalls    int
}

type takeoverTask struct {
	ID        string
	RunID     string
	UserID    string
	Owner     string
	Epoch     int64
	ExpiresAt time.Time
	Status    string // queued | running | completed | failed | canceled
}

func newTakeoverBroker(now time.Time) *takeoverBroker {
	return &takeoverBroker{now: now, tasks: map[string]*takeoverTask{}}
}

func (b *takeoverBroker) add(taskID, runID, userID string) {
	b.tasks[taskID] = &takeoverTask{ID: taskID, RunID: runID, UserID: userID, Status: "queued"}
	b.order = append(b.order, taskID)
}

func (b *takeoverBroker) leaseOf(t *takeoverTask) taskapi.Lease {
	return taskapi.Lease{
		TaskID: t.ID, WorkerID: t.Owner, UserID: t.UserID, Epoch: t.Epoch,
		ExpiresAt: t.ExpiresAt, TargetKind: "agent", TargetID: t.UserID,
	}
}

func (b *takeoverBroker) ClaimScoped(_ context.Context, consumerKind, capability, taskType, workerID string, lease time.Duration) (taskapi.Claim, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, id := range b.order {
		t := b.tasks[id]
		if t == nil || consumerKind != "agent" || capability != tasklease.CapabilityRun || taskType != "agent_run" {
			continue
		}
		claimable := t.Status == "queued" || (t.Status == "running" && !b.now.Before(t.ExpiresAt))
		if !claimable {
			continue
		}
		t.Epoch++
		t.Owner = workerID
		t.ExpiresAt = b.now.Add(lease)
		t.Status = "running"
		return taskapi.Claim{
			Lease: b.leaseOf(t),
			Task: taskapi.ExecutionTask{
				TaskID: t.ID, ConsumerKind: "agent", Capability: capability, TaskType: taskType,
				BusinessRef: t.RunID, UserID: t.UserID, TargetKind: "agent", TargetID: t.UserID,
				Status: "running", TaskEpoch: t.Epoch,
			},
		}, nil
	}
	return taskapi.Claim{}, taskapi.ErrNoTask
}

func (b *takeoverBroker) RenewClaimed(_ context.Context, lease taskapi.Lease, extend time.Duration) (taskapi.Lease, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := b.tasks[lease.TaskID]
	if t == nil || t.Status != "running" || t.Owner != lease.WorkerID || t.Epoch != lease.Epoch || !b.now.Before(t.ExpiresAt) {
		return taskapi.Lease{}, taskapi.ErrLeaseLost
	}
	t.ExpiresAt = b.now.Add(extend)
	return b.leaseOf(t), nil
}

func (b *takeoverBroker) FenceClaimed(_ context.Context, taskID, workerID string) (taskapi.Lease, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := b.tasks[taskID]
	if t == nil || t.Status != "running" || t.Owner != workerID || !b.now.Before(t.ExpiresAt) {
		return taskapi.Lease{}, taskapi.ErrLeaseLost
	}
	return b.leaseOf(t), nil
}

func (b *takeoverBroker) CompleteClaimed(_ context.Context, lease taskapi.Lease, completion taskapi.Completion) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.finishCalls++
	if b.finishFailures > 0 {
		b.finishFailures--
		return errors.New("control task store is temporarily unavailable")
	}
	t := b.tasks[lease.TaskID]
	if t == nil || t.Status != "running" || t.Owner != lease.WorkerID || t.Epoch != lease.Epoch {
		return taskapi.ErrLeaseLost
	}
	t.Status = "completed"
	t.Owner = ""
	return nil
}

func (b *takeoverBroker) FailClaimed(_ context.Context, lease taskapi.Lease, status, reason string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.finishCalls++
	if b.finishFailures > 0 {
		b.finishFailures--
		return errors.New("control task store is temporarily unavailable")
	}
	t := b.tasks[lease.TaskID]
	if t == nil || t.Status != "running" || t.Owner != lease.WorkerID || t.Epoch != lease.Epoch {
		return taskapi.ErrLeaseLost
	}
	if status == "" {
		status = "failed"
	}
	t.Status = status
	t.Owner = ""
	return nil
}

type takeoverEnv struct {
	t        *testing.T
	ctx      context.Context
	now      time.Time
	db       *sql.DB
	store    *store.S
	broker   *takeoverBroker
	ctrl     *StoreControl
	leaseTTL time.Duration
}

func newTakeoverEnv(t *testing.T, now time.Time) *takeoverEnv {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agent-takeover.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	idSeq := 0
	st, err := store.New(store.Deps{
		DB: store.WrapSQL(db), Dialect: store.SQLite, Now: func() time.Time { return now },
		NewID: func() (string, error) {
			idSeq++
			return fmt.Sprintf("id_%04d", idSeq), nil
		},
		OwnerGate:    workerOwnerGate{},
		RunOccupancy: workerRunOccupancy{},
	})
	if err != nil {
		t.Fatal(err)
	}
	broker := newTakeoverBroker(now)
	leases, err := tasklease.New(tasklease.Deps{Tasks: broker,
		Authorize: func(context.Context, string, string, string) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	ctrl, err := NewStoreControl(StoreControlDeps{Store: st, Leases: leases, LeaseTTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	return &takeoverEnv{t: t, ctx: ctx, now: now, db: db, store: st, broker: broker, ctrl: ctrl, leaseTTL: time.Hour}
}

func takeoverSnapshotInput(run store.Run, msg store.Message) snapshot.Input {
	return snapshot.Input{
		RunID: run.ID, SessionID: run.SessionID, OwnerUserID: run.UserID,
		MessageID: msg.ID, ScopeType: run.ScopeType, ScopeID: run.ScopeID, Text: msg.Text,
		SelectionsJSON: msg.SelectionsJSON, BudgetMicrocredits: msg.BudgetMicrocredits,
		Definition: dispatchTestDefinition(),
	}
}

type takeoverStarted struct {
	RunID       string
	SessionID   string
	MessageID   string
	MessageText string
	TaskID      string
	Snapshot    []byte
}

// startRun creates a queued frozen Run with a persisted initial snapshot and a
// queued control Task in the broker (no worker has claimed it yet).
func (e *takeoverEnv) startRun(runID, text string) takeoverStarted {
	e.t.Helper()
	key := "k-" + runID
	in := store.SendInput{
		UserID: "alice", ScopeType: "drama", ScopeID: "work_01", IdempotencyKey: key,
		Fingerprint: "fp-" + key, Text: text, DefinitionID: "def_test", DefinitionVersion: 1,
		ModelID: "model_a", SelectionsJSON: `[]`, SkillIDsJSON: "[]", BudgetMicrocredits: 3000, Mode: "queue",
	}
	sent, err := e.store.SendFirst(e.ctx, in)
	if err != nil {
		e.t.Fatalf("SendFirst: %v", err)
	}
	q, _, err := e.store.GetQueue(e.ctx, "alice", sent.SessionID)
	if err != nil {
		e.t.Fatalf("GetQueue: %v", err)
	}
	if _, err := e.store.ClaimQueuedMessage(e.ctx, "alice", sent.SessionID, sent.MessageID, q.Revision); err != nil {
		e.t.Fatalf("ClaimQueuedMessage: %v", err)
	}
	msg, err := e.store.GetMessage(e.ctx, "alice", sent.MessageID)
	if err != nil {
		e.t.Fatalf("GetMessage: %v", err)
	}
	tentative := store.Run{ID: runID, SessionID: sent.SessionID, UserID: "alice", ScopeType: "drama", ScopeID: "work_01",
		MessageID: msg.ID, Model: "model_a", DefinitionID: "def_test", DefinitionVersion: 1, BudgetMicrocredits: 3000}
	projector, err := snapshot.New(snapshot.Deps{})
	if err != nil {
		e.t.Fatal(err)
	}
	body, err := projector.Build(takeoverSnapshotInput(tentative, msg))
	if err != nil {
		e.t.Fatalf("Build initial snapshot: %v", err)
	}
	run, err := e.store.StartRunForMessageWithSnapshot(e.ctx, "alice", sent.SessionID, msg.ID,
		store.Run{ID: runID, Model: "model_a"}, string(body))
	if err != nil {
		e.t.Fatalf("StartRunForMessageWithSnapshot: %v", err)
	}
	taskID := "task_" + runID
	e.broker.add(taskID, run.ID, "alice")
	return takeoverStarted{RunID: runID, SessionID: sent.SessionID, MessageID: msg.ID, MessageText: text, TaskID: taskID, Snapshot: body}
}

// claimAs claims the single queued control task for workerID and returns the
// fenced Lease the worker presents on every later frame.
func (e *takeoverEnv) claimAs(workerID string) Lease {
	e.t.Helper()
	res, err := e.ctrl.Claim(e.ctx, workerID, 2)
	if err != nil || res.Claim == nil {
		e.t.Fatalf("Claim(%s): %+v %v", workerID, res, err)
	}
	return Lease{RunID: res.Claim.RunID, LeaseID: res.Claim.LeaseID, Fence: res.Claim.Fence}
}

// takeoverBatch builds a persisted tool_batch state payload in the exact shape
// the real tool runner stores (toolBatchState / toolCallState).
func takeoverBatch(batchID, stepID string, calls []map[string]any) map[string]any {
	return map[string]any{"batch_id": batchID, "step_id": stepID, "next_index": len(calls), "calls": calls}
}

func takeoverCall(callID, argsJSON string, done bool, result any) map[string]any {
	m := map[string]any{
		"call_id": callID, "name": "critique.report.read", "args": json.RawMessage(argsJSON),
		"decision": "execute", "tool_version": 3, "args_digest": "digest-" + callID,
	}
	if done {
		m["done"] = true
		m["result"] = result
	}
	return m
}

func takeoverAssetResult(callID, text string) map[string]any {
	return map[string]any{
		"call_id": callID, "status": "ok",
		"content": []any{
			map[string]any{"kind": "json", "text": text},
			map[string]any{"type": "asset", "ref": "asset_01", "version": "v3", "kind": "image", "mime_type": "image/png", "alt": "cover"},
			map[string]any{"kind": "text", "text": "see image"},
		},
	}
}

func (e *takeoverEnv) beginCompleteReceipt(runID, callID, resultJSON string) {
	e.t.Helper()
	key := "op_receipt_" + callID
	if _, _, err := e.store.BeginReceipt(e.ctx, store.Receipt{
		OperationKey: key, OwnerUserID: "alice", RunID: runID, CallID: callID,
		ToolName: "critique.report.read", ToolVersion: 3, RequestDigest: "digest-" + callID, IntentJSON: "{}",
	}); err != nil {
		e.t.Fatalf("BeginReceipt(%s): %v", callID, err)
	}
	if _, err := e.store.CompleteReceipt(e.ctx, "alice", key, resultJSON); err != nil {
		e.t.Fatalf("CompleteReceipt(%s): %v", callID, err)
	}
}

type takeoverSnapshotView struct {
	RunID             string `json:"run_id"`
	SessionID         string `json:"session_id"`
	DefinitionID      string `json:"definition_id"`
	DefinitionVersion int    `json:"definition_version"`
	OwnerUserID       string `json:"owner_user_id"`
	Scope             struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	} `json:"scope"`
	Model struct {
		ID              string `json:"id"`
		ContextWindow   int    `json:"context_window"`
		MaxOutputTokens int    `json:"max_output_tokens"`
	} `json:"model"`
	Input struct {
		Text string `json:"text"`
	} `json:"input"`
	History []any `json:"history"`
	Tools   []struct {
		Name    string `json:"name"`
		Version int    `json:"version"`
	} `json:"tools"`
	Budget struct {
		MaxSteps int   `json:"max_steps"`
		MaxCost  int64 `json:"max_cost_microcredits"`
	} `json:"budget"`
	Recovery struct {
		Format  string `json:"format"`
		Entries []struct {
			ID         string  `json:"id"`
			ParentID   *string `json:"parent_id"`
			RunID      string  `json:"run_id"`
			Role       string  `json:"role"`
			MessageID  string  `json:"message_id"`
			ToolCallID string  `json:"tool_call_id"`
			Name       string  `json:"name"`
			IsError    bool    `json:"is_error"`
			ReceiptID  string  `json:"receipt_id"`
			Content    []struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				Ref      string `json:"ref"`
				Version  string `json:"version"`
				Kind     string `json:"kind"`
				MimeType string `json:"mime_type"`
				Alt      string `json:"alt"`
			} `json:"content"`
			ToolCalls []struct {
				CallID    string          `json:"call_id"`
				Name      string          `json:"name"`
				Args      json.RawMessage `json:"args"`
				ReceiptID string          `json:"receipt_id"`
			} `json:"tool_calls"`
		} `json:"entries"`
		LeafID             *string  `json:"leaf_id"`
		InjectedMessageIDs []string `json:"injected_message_ids"`
		ConfirmedSeq       int64    `json:"confirmed_seq"`
		Checkpoint         *struct {
			ID             string `json:"id"`
			Summary        string `json:"summary"`
			ThroughEntryID string `json:"through_entry_id"`
			ConfirmedSeq   int64  `json:"confirmed_seq"`
		} `json:"checkpoint"`
	} `json:"recovery"`
}

func parseTakeoverView(t *testing.T, raw []byte) takeoverSnapshotView {
	t.Helper()
	// The returned snapshot must satisfy the shared protocol frame contract.
	frame, err := json.Marshal(map[string]any{
		"type": agentprotocol.TypeSnapshotResult, "protocol": agentprotocol.Protocol,
		"snapshot": json.RawMessage(raw),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := agentprotocol.Validate(frame); err != nil {
		t.Fatalf("snapshot violates agentprotocol: %v\n%s", err, raw)
	}
	var view takeoverSnapshotView
	if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	return view
}

func releaseTrace(t *testing.T, st *store.S, runID string) []map[string]any {
	t.Helper()
	events, err := st.ListRunEventsAfter(context.Background(), "alice", runID, 0, 500)
	if err != nil {
		t.Fatalf("ListRunEventsAfter: %v", err)
	}
	out := make([]map[string]any, 0, 2)
	for _, ev := range events {
		if ev.Kind != "control_lease_release" {
			continue
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(ev.PayloadJSON), &payload); err != nil {
			t.Fatalf("decode release trace: %v", err)
		}
		out = append(out, payload)
	}
	return out
}

// TestSameRunTakeoverSnapshotReadsConfirmedPositionAndRejectsStaleWorker is the
// fault-injection scenario: worker 1 injects the input, runs a model step,
// completes an approve-classified tool batch (including a receipt-only
// completion and an asset-bearing result) and checkpoints; it then loses its
// lease before reporting terminal. Worker 2 claims the same Run, reads a
// takeover snapshot that preserves the frozen definition, marks the input as
// already injected and carries the completed tool results, and worker 1's old
// lease can no longer read or write anything.
func TestSameRunTakeoverSnapshotReadsConfirmedPositionAndRejectsStaleWorker(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	env := newTakeoverEnv(t, now)
	started := env.startRun("run_takeover", "please read the report")
	lease1 := env.claimAs("worker-1")

	// Confirmed model-step output: text + one tool call for the first step.
	ev, err := env.ctrl.Events(ctx, "worker-1", EventsRequest{Lease: lease1, Events: []store.WorkerEvent{
		{EventID: "evt_step0_text", Kind: "text_delta", Text: "checking the report"},
		{EventID: "evt_step0_call1", Kind: "tool_call", CallID: "call_1", Name: "critique.report.read"},
		{EventID: "evt_step0_call2", Kind: "tool_call", CallID: "call_2", Name: "critique.report.read"},
	}})
	if err != nil || ev.Accepted != 3 {
		t.Fatalf("confirm model-step events: %+v %v", ev, err)
	}
	stepID := recoveryStepID(started.RunID, 0)
	batchID := recoveryBatchID(started.RunID, stepID)
	batch := takeoverBatch(batchID, stepID, []map[string]any{
		takeoverCall("call_1", `{"report_id":"r1"}`, true, takeoverAssetResult("call_1", `{"ok":true}`)),
		takeoverCall("call_2", `{"report_id":"r2"}`, false, nil),
	})
	// Receipts: call_1 completed before the batch state was saved; call_2's
	// success exists only in the receipt journal (crash between CompleteReceipt
	// and SaveToolBatch) and must be reconciled as completed from it.
	env.beginCompleteReceipt(started.RunID, "call_1", mustJSON(t, takeoverAssetResult("call_1", `{"ok":true}`)))
	call2Result := map[string]any{"call_id": "call_2", "status": "ok", "content": []any{
		map[string]any{"kind": "json", "text": `{"receipt":"only"}`},
	}}
	env.beginCompleteReceipt(started.RunID, "call_2", mustJSON(t, call2Result))
	rawBatch := mustJSON(t, batch)
	if err := env.store.SaveToolBatch(ctx, "alice", started.RunID, batchID, json.RawMessage(rawBatch)); err != nil {
		t.Fatalf("SaveToolBatch: %v", err)
	}
	// The worker consumed call_1's result and reported the tool_result event.
	if _, err := env.ctrl.Events(ctx, "worker-1", EventsRequest{Lease: lease1, Events: []store.WorkerEvent{
		{EventID: "evt_toolres_1", Kind: "tool_result", CallID: "call_1", Name: "critique.report.read", Status: "ok", Text: `{"ok":true}`},
	}}); err != nil {
		t.Fatalf("confirm tool_result event: %v", err)
	}
	// The worker confirmed a compaction checkpoint before crashing.
	cr, err := env.ctrl.Compaction(ctx, "worker-1", CompactionRequest{Lease: lease1, CompactionID: "cmp_takeover", Reason: "manual",
		Checkpoint: CompactionCheckpoint{Summary: "short summary", ReplacesThroughIndex: 0, TokensBefore: 100, TokensAfter: 10}})
	if err != nil || cr.Status != "accepted" || cr.CheckpointID != "cmp_takeover" {
		t.Fatalf("Compaction: %+v %v", cr, err)
	}
	runBefore, _ := env.store.GetRun(ctx, "alice", started.RunID)
	if runBefore.Status != "running" || runBefore.ConfirmedSeq == 0 {
		t.Fatalf("precondition: run = %+v", runBefore)
	}

	// Worker 1 disappears; its lease expires and worker 2 claims the same Run.
	env.broker.mu.Lock()
	env.broker.now = now.Add(2 * env.leaseTTL)
	env.broker.mu.Unlock()
	lease2 := env.claimAs("worker-2")
	if lease2.RunID != started.RunID || lease2.LeaseID != started.TaskID || lease2.Fence != lease1.Fence+1 {
		t.Fatalf("worker 2 did not take over the same control task: %+v", lease2)
	}

	snap, err := env.ctrl.Snapshot(ctx, "worker-2", lease2)
	if err != nil {
		t.Fatalf("takeover Snapshot: %v", err)
	}
	view := parseTakeoverView(t, snap.Snapshot)
	// Frozen definition/model/tools/scope/owner/input are preserved from the stored snapshot.
	var stored takeoverSnapshotView
	if err := json.Unmarshal(started.Snapshot, &stored); err != nil {
		t.Fatal(err)
	}
	if view.RunID != stored.RunID || view.SessionID != stored.SessionID || view.DefinitionID != stored.DefinitionID ||
		view.DefinitionVersion != stored.DefinitionVersion || view.OwnerUserID != stored.OwnerUserID ||
		view.Scope != stored.Scope || view.Model != stored.Model || len(view.History) != 0 ||
		view.Input.Text != started.MessageText || len(view.Tools) != len(stored.Tools) || view.Tools[0] != stored.Tools[0] ||
		view.Budget.MaxSteps != 6 || view.Budget.MaxCost != 3000 {
		t.Fatalf("frozen facts drifted:\n stored=%+v\n view=%+v", stored, view)
	}
	rec := view.Recovery
	if rec.Format != agentprotocol.RecoveryFormat {
		t.Fatalf("recovery format = %q", rec.Format)
	}
	// Ledger: user message, assistant text+tool calls, tool call_1, tool call_2.
	if len(rec.Entries) != 4 {
		t.Fatalf("takeover ledger = %+v", rec.Entries)
	}
	first := rec.Entries[0]
	if first.Role != "user" || first.RunID != started.RunID || first.MessageID != started.MessageID ||
		len(first.Content) != 1 || first.Content[0].Text != started.MessageText {
		t.Fatalf("user entry = %+v", first)
	}
	assistant := rec.Entries[1]
	if assistant.Role != "assistant" || len(assistant.Content) != 1 || assistant.Content[0].Text != "checking the report" || len(assistant.ToolCalls) != 2 {
		t.Fatalf("assistant entry = %+v", assistant)
	}
	if assistant.ToolCalls[0].CallID != "call_1" || assistant.ToolCalls[0].ReceiptID != "op_receipt_call_1" ||
		string(assistant.ToolCalls[0].Args) != `{"report_id":"r1"}` || assistant.ToolCalls[1].CallID != "call_2" {
		t.Fatalf("assistant tool calls = %+v", assistant.ToolCalls)
	}
	if assistant.ParentID == nil || *assistant.ParentID != first.ID || rec.LeafID == nil || *rec.LeafID != rec.Entries[3].ID {
		t.Fatalf("ledger chain/leaf is wrong: parent=%v leaf=%v", assistant.ParentID, rec.LeafID)
	}
	// Already injected input is marked; completed tools are never pending.
	if len(rec.InjectedMessageIDs) != 1 || rec.InjectedMessageIDs[0] != started.MessageID {
		t.Fatalf("injected_message_ids = %v, want [%s]", rec.InjectedMessageIDs, started.MessageID)
	}
	tool1 := rec.Entries[2]
	if tool1.Role != "tool" || tool1.ToolCallID != "call_1" || tool1.Name != "critique.report.read" || tool1.IsError ||
		tool1.ReceiptID != "op_receipt_call_1" || len(tool1.Content) != 3 {
		t.Fatalf("tool call_1 entry = %+v", tool1)
	}
	if tool1.Content[0].Type != "text" || tool1.Content[0].Text != `{"ok":true}` {
		t.Fatalf("tool text/json content = %+v", tool1.Content[0])
	}
	if a := tool1.Content[1]; a.Type != "asset" || a.Ref != "asset_01" || a.Version != "v3" || a.Kind != "image" ||
		a.MimeType != "image/png" || a.Alt != "cover" {
		t.Fatalf("asset content = %+v", a)
	}
	if tool1.Content[2].Type != "text" || tool1.Content[2].Text != "see image" {
		t.Fatalf("trailing text content = %+v", tool1.Content[2])
	}
	tool2 := rec.Entries[3]
	if tool2.Role != "tool" || tool2.ToolCallID != "call_2" || tool2.IsError || len(tool2.Content) != 1 ||
		tool2.Content[0].Text != `{"receipt":"only"}` {
		t.Fatalf("receipt-reconciled call_2 entry = %+v", tool2)
	}
	// Per-Run watermark and checkpoint: confirmed seq is the Run's own; the
	// checkpoint's through entry was resolved to a real entry id on the branch.
	if rec.ConfirmedSeq != runBefore.ConfirmedSeq {
		t.Fatalf("recovery confirmed_seq = %d, want this run's confirmed %d", rec.ConfirmedSeq, runBefore.ConfirmedSeq)
	}
	if rec.Checkpoint == nil || rec.Checkpoint.ID != "cmp_takeover" || rec.Checkpoint.ThroughEntryID != first.ID ||
		rec.Checkpoint.ConfirmedSeq != runBefore.ConfirmedSeq {
		t.Fatalf("takeover checkpoint = %+v (run confirmed %d)", rec.Checkpoint, runBefore.ConfirmedSeq)
	}
	// The stored initial snapshot is not mutated by the takeover view.
	storedAfter, err := env.store.GetRunSnapshot(ctx, "alice", started.RunID)
	if err != nil || string(storedAfter) != string(started.Snapshot) {
		t.Fatalf("takeover mutated the stored frozen snapshot: %v", err)
	}

	// Stale worker writes with the old lease/epoch are all rejected.
	for name, call := range map[string]func() error{
		"snapshot": func() error { _, err := env.ctrl.Snapshot(ctx, "worker-1", lease1); return err },
		"renew":    func() error { _, err := env.ctrl.Renew(ctx, "worker-1", lease1); return err },
		"events": func() error {
			_, err := env.ctrl.Events(ctx, "worker-1", EventsRequest{Lease: lease1, Events: []store.WorkerEvent{{EventID: "evt_stale", Kind: "status", Status: "late"}}})
			return err
		},
		"compaction": func() error {
			_, err := env.ctrl.Compaction(ctx, "worker-1", CompactionRequest{Lease: lease1, CompactionID: "cmp_stale", Reason: "manual",
				Checkpoint: CompactionCheckpoint{Summary: "stale", ReplacesThroughIndex: 1, TokensBefore: 1, TokensAfter: 1}})
			return err
		},
		"terminal": func() error {
			_, err := env.ctrl.Terminal(ctx, "worker-1", TerminalRequest{Lease: lease1, Status: "succeeded", FinalText: "stale"})
			return err
		},
		"cancel": func() error { _, err := env.ctrl.Cancel(ctx, "worker-1", lease1, "stale"); return err },
		"guard":  func() error { return env.ctrl.GuardWrite(ctx, "worker-1", lease1) },
	} {
		if err := call(); !isFrameError(err, agentprotocol.CodeLeaseLost) {
			t.Fatalf("stale worker %s was not rejected as lease_lost: %v", name, err)
		}
	}
	after, _ := env.store.GetRun(ctx, "alice", started.RunID)
	if after.Status != "running" || after.LatestSeq != runBefore.LatestSeq || after.ConfirmedSeq != runBefore.ConfirmedSeq {
		t.Fatalf("stale worker changed the run: %+v (before %+v)", after, runBefore)
	}
	// The new worker's lease still works: it can confirm a further event.
	nextEv, err := env.ctrl.Events(ctx, "worker-2", EventsRequest{Lease: lease2, Events: []store.WorkerEvent{
		{EventID: "evt_worker2_status", Kind: "status", Status: "running"},
	}})
	if err != nil || nextEv.LatestSeq != after.LatestSeq+1 {
		t.Fatalf("new worker could not write after takeover: %+v %v", nextEv, err)
	}
}

// TestTakeoverPendingApprovalBatchStaysResumable checks the partial batch
// case: an approved, completed call is a real tool entry (never replayed),
// while a still-pending approval call remains an unresolved pending call whose
// deterministic step/batch id matches what the worker derives on resume.
func TestTakeoverPendingApprovalBatchStaysResumable(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 8, 10, 0, 0, time.UTC)
	env := newTakeoverEnv(t, now)
	started := env.startRun("run_pending", "write the title")
	lease1 := env.claimAs("worker-1")
	if _, err := env.ctrl.Events(ctx, "worker-1", EventsRequest{Lease: lease1, Events: []store.WorkerEvent{
		{EventID: "evt_p_text", Kind: "text_delta", Text: "calling tools"},
		{EventID: "evt_p_call1", Kind: "tool_call", CallID: "call_1", Name: "critique.report.read"},
		{EventID: "evt_p_call2", Kind: "tool_call", CallID: "call_2", Name: "critique.report.read"},
	}}); err != nil {
		t.Fatalf("Events: %v", err)
	}
	stepID := recoveryStepID(started.RunID, 0)
	batchID := recoveryBatchID(started.RunID, stepID)
	pendingCall := map[string]any{
		"call_id": "call_2", "name": "critique.report.read", "args": json.RawMessage(`{"report_id":"r2"}`),
		"decision": "pending_approval", "approval_id": "ap_2", "tool_version": 3, "args_digest": "digest-call_2",
	}
	raw := mustJSON(t, takeoverBatch(batchID, stepID, []map[string]any{
		takeoverCall("call_1", `{"report_id":"r1"}`, true, map[string]any{
			"call_id": "call_1", "status": "ok", "content": []any{map[string]any{"kind": "json", "text": "first"}},
		}),
		pendingCall,
	}))
	if err := env.store.SaveToolBatch(ctx, "alice", started.RunID, batchID, json.RawMessage(raw)); err != nil {
		t.Fatalf("SaveToolBatch: %v", err)
	}
	snap, err := env.ctrl.Snapshot(ctx, "worker-1", lease1)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	view := parseTakeoverView(t, snap.Snapshot)
	rec := view.Recovery
	if len(rec.Entries) != 3 {
		t.Fatalf("partial batch ledger = %+v", rec.Entries)
	}
	assistant := rec.Entries[1]
	if assistant.Role != "assistant" || assistant.Content[0].Text != "calling tools" || len(assistant.ToolCalls) != 2 {
		t.Fatalf("assistant entry = %+v", assistant)
	}
	// Only call_1 has a result: its result is durable so it is not pending.
	if rec.Entries[2].Role != "tool" || rec.Entries[2].ToolCallID != "call_1" || rec.Entries[2].IsError {
		t.Fatalf("completed prefix tool entry = %+v", rec.Entries[2])
	}
	if rec.LeafID == nil || *rec.LeafID != rec.Entries[2].ID {
		t.Fatalf("leaf must be the last completed tool result, got %v", rec.LeafID)
	}
	// Resume compatibility: the pending assistant is the only pending owner,
	// and the worker derives exactly the stored step/batch ids for its index.
	assistantIndex := 0
	owner := -1
	for _, e := range rec.Entries {
		if e.Role == "assistant" {
			hasPending := false
			for _, c := range e.ToolCalls {
				done := false
				for _, t := range rec.Entries {
					if t.Role == "tool" && t.ToolCallID == c.CallID {
						done = true
					}
				}
				if !done {
					hasPending = true
				}
			}
			if hasPending {
				owner = assistantIndex
			}
			assistantIndex++
		}
	}
	if owner != 0 {
		t.Fatalf("pending tool-call owner index = %d, want 0", owner)
	}
	if gotStep := recoveryStepID(started.RunID, owner); gotStep != stepID {
		t.Fatalf("derived step id %q != stored %q", gotStep, stepID)
	}
	if gotBatch := recoveryBatchID(started.RunID, recoveryStepID(started.RunID, owner)); gotBatch != batchID {
		t.Fatalf("derived batch id %q != stored %q", gotBatch, batchID)
	}
	// The second call is unresolved and has no fabricated result.
	for _, e := range rec.Entries {
		if e.Role == "tool" && e.ToolCallID == "call_2" {
			t.Fatalf("pending approval call unexpectedly has a tool result: %+v", e)
		}
	}
}

// TestTakeoverDeniedCallClosesRestOfBatchWithoutResuming: Go's ordered batch
// stops at a denied call and never executes later calls. The takeover ledger
// must keep the denied result and close the later calls with the same honest
// "not executed" error the worker showed the model, so a resumed worker does
// not execute calls that the original batch had already terminally skipped.
func TestTakeoverDeniedCallClosesRestOfBatchWithoutResuming(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 8, 50, 0, 0, time.UTC)
	env := newTakeoverEnv(t, now)
	started := env.startRun("run_denied_stop", "write")
	lease := env.claimAs("worker-1")
	if _, err := env.ctrl.Events(ctx, "worker-1", EventsRequest{Lease: lease, Events: []store.WorkerEvent{
		{EventID: "evt_d_call1", Kind: "tool_call", CallID: "call_deny", Name: "critique.report.read"},
		{EventID: "evt_d_call2", Kind: "tool_call", CallID: "call_after", Name: "critique.report.read"},
	}}); err != nil {
		t.Fatal(err)
	}
	stepID := recoveryStepID(started.RunID, 0)
	batchID := recoveryBatchID(started.RunID, stepID)
	denied := map[string]any{"call_id": "call_deny", "status": "denied", "error": map[string]any{"class": "denied", "message": "approval was denied"}}
	afterCall := map[string]any{
		"call_id": "call_after", "name": "critique.report.read", "args": json.RawMessage(`{"report_id":"r2"}`),
		"decision": "execute", "tool_version": 3, "args_digest": "digest-after",
	}
	raw := mustJSON(t, takeoverBatch(batchID, stepID, []map[string]any{
		takeoverCall("call_deny", `{"report_id":"r1"}`, true, denied),
		afterCall,
	}))
	if err := env.store.SaveToolBatch(ctx, "alice", started.RunID, batchID, json.RawMessage(raw)); err != nil {
		t.Fatal(err)
	}
	snap, err := env.ctrl.Snapshot(ctx, "worker-1", lease)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	view := parseTakeoverView(t, snap.Snapshot)
	rec := view.Recovery
	if len(rec.Entries) != 4 {
		t.Fatalf("denied-stop ledger = %+v", rec.Entries)
	}
	if rec.Entries[1].Role != "assistant" || len(rec.Entries[1].ToolCalls) != 2 {
		t.Fatalf("assistant entry = %+v", rec.Entries[1])
	}
	if rec.Entries[2].Role != "tool" || rec.Entries[2].ToolCallID != "call_deny" || !rec.Entries[2].IsError {
		t.Fatalf("denied call entry = %+v", rec.Entries[2])
	}
	closed := rec.Entries[3]
	if closed.Role != "tool" || closed.ToolCallID != "call_after" || !closed.IsError || len(closed.Content) != 1 ||
		closed.Content[0].Text != deniedNotExecutedText {
		t.Fatalf("call after denied stop was not closed honestly: %+v", closed)
	}
	if rec.LeafID == nil || *rec.LeafID != closed.ID {
		t.Fatalf("leaf = %v, want closed call %s", rec.LeafID, closed.ID)
	}
	// Every call on the branch now has a tool entry: none is left pending.
	for _, e := range rec.Entries {
		if e.Role != "assistant" {
			continue
		}
		for _, c := range e.ToolCalls {
			found := false
			for _, te := range rec.Entries {
				if te.Role == "tool" && te.ToolCallID == c.CallID {
					found = true
				}
			}
			if !found {
				t.Fatalf("call %s after a denied stop is still pending and resumable", c.CallID)
			}
		}
	}
}

// TestTakeoverFailsClosedOnUnrecoverableProgress covers states where the
// durable evidence cannot be reconstructed faithfully: a checkpoint whose
// index is out of range / whose through entry is off the branch (previously
// silently skipped), and confirmed tool calls that never got a durable batch
// state (their arguments are unrecoverable and must never be guessed/replayed).
func TestTakeoverFailsClosedOnUnrecoverableProgress(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 8, 20, 0, 0, time.UTC)

	t.Run("checkpoint index out of range", func(t *testing.T) {
		env := newTakeoverEnv(t, now)
		started := env.startRun("run_bad_cp", "hello")
		lease := env.claimAs("worker-1")
		if _, err := env.ctrl.Events(ctx, "worker-1", EventsRequest{Lease: lease, Events: []store.WorkerEvent{
			{EventID: "evt_bc_text", Kind: "text_delta", Text: "hi"},
		}}); err != nil {
			t.Fatal(err)
		}
		if cr, err := env.ctrl.Compaction(ctx, "worker-1", CompactionRequest{Lease: lease, CompactionID: "cmp_bad", Reason: "manual",
			Checkpoint: CompactionCheckpoint{Summary: "bad", ReplacesThroughIndex: 99, TokensBefore: 10, TokensAfter: 1}}); err != nil || cr.Status != "accepted" {
			t.Fatalf("precondition compaction: %+v %v", cr, err)
		}
		if _, err := env.ctrl.Snapshot(ctx, "worker-1", lease); !isFrameError(err, agentprotocol.CodeInternal) ||
			!strings.Contains(err.Error(), "checkpoint") {
			t.Fatalf("out-of-range checkpoint must fail closed: %v", err)
		}
		_ = started
	})

	t.Run("checkpoint through entry off the branch", func(t *testing.T) {
		env := newTakeoverEnv(t, now)
		started := env.startRun("run_bad_cp_ref", "hello")
		lease := env.claimAs("worker-1")
		if _, err := env.ctrl.Events(ctx, "worker-1", EventsRequest{Lease: lease, Events: []store.WorkerEvent{
			{EventID: "evt_bc2_text", Kind: "text_delta", Text: "hi"},
		}}); err != nil {
			t.Fatal(err)
		}
		if cr, err := env.ctrl.Compaction(ctx, "worker-1", CompactionRequest{Lease: lease, CompactionID: "cmp_ref", Reason: "manual",
			Checkpoint: CompactionCheckpoint{Summary: "ok", ReplacesThroughIndex: 0, TokensBefore: 10, TokensAfter: 1}}); err != nil || cr.Status != "accepted" {
			t.Fatalf("precondition compaction: %+v %v", cr, err)
		}
		if _, err := env.db.Exec(`UPDATE agent_run_checkpoints SET through_entry_id=? WHERE run_id=?`, "e_999", started.RunID); err != nil {
			t.Fatal(err)
		}
		if _, err := env.ctrl.Snapshot(ctx, "worker-1", lease); !isFrameError(err, agentprotocol.CodeInternal) ||
			!strings.Contains(err.Error(), "not on the active branch") {
			t.Fatalf("dangling checkpoint through entry must fail closed: %v", err)
		}
	})

	t.Run("confirmed tool call without durable batch state", func(t *testing.T) {
		env := newTakeoverEnv(t, now)
		env.startRun("run_no_batch", "hello")
		lease := env.claimAs("worker-1")
		if _, err := env.ctrl.Events(ctx, "worker-1", EventsRequest{Lease: lease, Events: []store.WorkerEvent{
			{EventID: "evt_nb_call", Kind: "tool_call", CallID: "call_1", Name: "critique.report.read"},
		}}); err != nil {
			t.Fatal(err)
		}
		if _, err := env.ctrl.Snapshot(ctx, "worker-1", lease); !isFrameError(err, agentprotocol.CodeInternal) ||
			!strings.Contains(err.Error(), "no durable tool batch state") {
			t.Fatalf("tool calls without batch state must fail closed: %v", err)
		}
	})

	t.Run("checkpoint confirmed seq ahead of the run", func(t *testing.T) {
		env := newTakeoverEnv(t, now)
		started := env.startRun("run_cp_ahead", "hello")
		lease := env.claimAs("worker-1")
		if _, err := env.ctrl.Events(ctx, "worker-1", EventsRequest{Lease: lease, Events: []store.WorkerEvent{
			{EventID: "evt_cpa_text", Kind: "text_delta", Text: "hi"},
		}}); err != nil {
			t.Fatal(err)
		}
		if cr, err := env.ctrl.Compaction(ctx, "worker-1", CompactionRequest{Lease: lease, CompactionID: "cmp_ahead", Reason: "manual",
			Checkpoint: CompactionCheckpoint{Summary: "ok", ReplacesThroughIndex: 0, TokensBefore: 10, TokensAfter: 1}}); err != nil || cr.Status != "accepted" {
			t.Fatalf("precondition compaction: %+v %v", cr, err)
		}
		if _, err := env.db.Exec(`UPDATE agent_run_checkpoints SET confirmed_seq=999 WHERE run_id=?`, started.RunID); err != nil {
			t.Fatal(err)
		}
		if _, err := env.ctrl.Snapshot(ctx, "worker-1", lease); !isFrameError(err, agentprotocol.CodeInternal) ||
			!strings.Contains(err.Error(), "ahead of the run's confirmed position") {
			t.Fatalf("checkpoint ahead of the run's confirmed position must fail closed: %v", err)
		}
	})

	t.Run("fresh run with no progress is the stored snapshot", func(t *testing.T) {
		env := newTakeoverEnv(t, now)
		started := env.startRun("run_fresh", "hello")
		lease := env.claimAs("worker-1")
		snap, err := env.ctrl.Snapshot(ctx, "worker-1", lease)
		if err != nil {
			t.Fatalf("Snapshot: %v", err)
		}
		if string(snap.Snapshot) != string(started.Snapshot) {
			t.Fatalf("fresh run snapshot changed before any confirmed progress:\n got=%s\nwant=%s", snap.Snapshot, started.Snapshot)
		}
	})
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	body, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(body)
}
