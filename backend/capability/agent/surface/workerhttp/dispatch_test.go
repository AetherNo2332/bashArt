package workerhttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	agentapi "bashart/backend/capability/agent/api"
	"bashart/backend/capability/agent/api/dto"
	"bashart/backend/capability/agent/store"
	identityapi "bashart/backend/capability/identity/api"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/toolapi"
)

type dispatchDefinitions struct {
	mu    sync.Mutex
	def   agentapi.RunDefinition
	err   error
	calls int
}

func (f *dispatchDefinitions) Resolve(_ context.Context, req agentapi.ResolveDefinitionRequest) (agentapi.RunDefinition, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return agentapi.RunDefinition{}, f.err
	}
	if req.DefinitionID != "" && req.DefinitionID != f.def.ID {
		return agentapi.RunDefinition{}, agentapi.ErrDefinitionNotFound
	}
	if req.Version != 0 && req.Version != f.def.Version {
		return agentapi.RunDefinition{}, fmt.Errorf("%w: requested v%d, current v%d", agentapi.ErrDefinitionMismatch, req.Version, f.def.Version)
	}
	return f.def, nil
}

type dispatchScopes struct {
	mu    sync.Mutex
	err   error
	calls int
}

func (s *dispatchScopes) CheckScope(_ context.Context, _ dto.Caller, _ dto.ScopeRef) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	return s.err
}

func dispatchTestDefinition() agentapi.RunDefinition {
	return agentapi.RunDefinition{
		ID: "def_test", Version: 1, SystemPrompt: "test system", ModelID: "model_a",
		ToolNames: []string{"critique.report.read"},
		Tools: []toolapi.Spec{{Name: "critique.report.read", Version: 3,
			InputSchema: json.RawMessage(`{"type":"object"}`), Write: false, Approval: toolapi.ApprovalNone}},
		MaxSteps: 6, MaxTokensPerStep: 512, MaxCostMicrocredits: 5000, ModelContextWindow: 8192,
	}
}

func dispatchFirstSend(key string) store.SendInput {
	return store.SendInput{
		UserID: "alice", ScopeType: "drama", ScopeID: "work_01", IdempotencyKey: key,
		Fingerprint: "fp-" + key, Text: "hello agent", DefinitionID: "def_test", DefinitionVersion: 1,
		ModelID: "model_a", SelectionsJSON: `[{"id":"sel_1","kind":"node","ref":"node_7"}]`,
		SkillIDsJSON: "[]", BudgetMicrocredits: 3000, Mode: "queue",
	}
}

func activePrincipal(now time.Time) func(context.Context, string) (identityapi.Principal, error) {
	return func(_ context.Context, userID string) (identityapi.Principal, error) {
		return identityapi.Principal{UserID: userID, OwnerKind: "user", Actor: userID, Role: "user", Status: "active",
			Capabilities: []identityapi.Capability{"write"}, IssuedAt: now, ExpiresAt: now.Add(time.Hour)}, nil
	}
}

// taskDouble mimics the only Task guarantee the dispatcher relies on: the
// idempotency key returns the same Task id (Replayed=true) and never creates a
// second Task.
type taskDouble struct {
	mu        sync.Mutex
	handles   map[string]taskapi.Handle
	calls     int
	submitted []taskapi.Submission
	failFirst bool
	failed    bool
}

func newTaskDouble(failFirst bool) *taskDouble {
	return &taskDouble{handles: map[string]taskapi.Handle{}, failFirst: failFirst}
}

func (t *taskDouble) submit(_ context.Context, _ taskapi.Principal, s taskapi.Submission) (taskapi.Handle, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.calls++
	t.submitted = append(t.submitted, s)
	h, ok := t.handles[s.IdempotencyKey]
	if !ok {
		h = taskapi.Handle{TaskID: fmt.Sprintf("task_%d", len(t.handles)+1), Status: "queued"}
		t.handles[s.IdempotencyKey] = h
	}
	h.Replayed = ok
	if t.failFirst && !t.failed {
		t.failed = true
		return taskapi.Handle{}, errors.New("task accepted but response lost")
	}
	return h, nil
}

func newDispatcherForTest(t *testing.T, st *store.S, defs *dispatchDefinitions, scopes *dispatchScopes,
	now time.Time, newID func() (string, error), submit func(context.Context, taskapi.Principal, taskapi.Submission) (taskapi.Handle, error)) *Dispatcher {
	t.Helper()
	d, err := NewDispatcher(DispatcherDeps{
		Store: st, Definitions: defs, Scopes: scopes, Now: func() time.Time { return now },
		NewID: newID, TaskPrincipal: activePrincipal(now), SubmitControlLease: submit,
	})
	if err != nil {
		t.Fatalf("NewDispatcher: %v", err)
	}
	return d
}

func TestDispatcherTickBindsRunAndPersistsFrozenSnapshot(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 7, 0, 0, 0, time.UTC)
	_, _, st := newStoreControl(t, now)
	sent, err := st.SendFirst(ctx, dispatchFirstSend("dispatch-key-1"))
	if err != nil {
		t.Fatalf("SendFirst: %v", err)
	}
	defs := &dispatchDefinitions{def: dispatchTestDefinition()}
	scopes := &dispatchScopes{}
	tasks := newTaskDouble(false)
	d := newDispatcherForTest(t, st, defs, scopes, now, func() (string, error) { return "run_disp_01", nil }, tasks.submit)

	processed, err := d.Tick(ctx, 10)
	if err != nil || processed != 1 {
		t.Fatalf("Tick: processed=%d err=%v", processed, err)
	}
	if tasks.calls != 1 || len(tasks.submitted) != 1 {
		t.Fatalf("submit calls = %d", tasks.calls)
	}
	s := tasks.submitted[0]
	if s.ConsumerKind != "agent" || s.BusinessRef != "run_disp_01" || s.IdempotencyKey != "agent.run:run_disp_01" ||
		s.Target.Kind != "agent" || s.Target.ID != "alice" || s.Intent.Capability != "agent.run" || s.Intent.Operation != "run" {
		t.Fatalf("submitted control lease = %+v", s)
	}
	if defs.calls == 0 || scopes.calls == 0 {
		t.Fatalf("definition/scope resolver was not consulted: defs=%d scopes=%d", defs.calls, scopes.calls)
	}
	run, err := st.GetRun(ctx, "alice", "run_disp_01")
	if err != nil || run.SessionID != sent.SessionID || run.MessageID == "" || run.Model != "model_a" ||
		run.DefinitionID != "def_test" || run.DefinitionVersion != 1 {
		t.Fatalf("bound run = %+v %v", run, err)
	}
	raw, err := st.GetRunSnapshot(ctx, "alice", "run_disp_01")
	if err != nil {
		t.Fatalf("GetRunSnapshot: %v", err)
	}
	var snap struct {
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
		Tools []struct {
			Name    string `json:"name"`
			Version int    `json:"version"`
		} `json:"tools"`
		Budget struct {
			MaxSteps            int   `json:"max_steps"`
			MaxCostMicrocredits int64 `json:"max_cost_microcredits"`
		} `json:"budget"`
		Recovery struct {
			Format  string `json:"format"`
			Entries []struct {
				ID        string  `json:"id"`
				ParentID  *string `json:"parent_id"`
				RunID     string  `json:"run_id"`
				Role      string  `json:"role"`
				MessageID string  `json:"message_id"`
			} `json:"entries"`
			LeafID             *string  `json:"leaf_id"`
			InjectedMessageIDs []string `json:"injected_message_ids"`
			ConfirmedSeq       int64    `json:"confirmed_seq"`
		} `json:"recovery"`
	}
	if err := json.Unmarshal([]byte(raw), &snap); err != nil {
		t.Fatalf("snapshot json: %v (%s)", err, raw)
	}
	if snap.RunID != "run_disp_01" || snap.OwnerUserID != "alice" || snap.DefinitionID != "def_test" ||
		snap.DefinitionVersion != 1 || snap.Scope.Type != "drama" || snap.Scope.ID != "work_01" ||
		snap.Model.ID != "model_a" || snap.Model.ContextWindow != 8192 || snap.Model.MaxOutputTokens != 512 ||
		snap.Budget.MaxSteps != 6 || snap.Budget.MaxCostMicrocredits != 3000 {
		t.Fatalf("frozen snapshot = %+v", snap)
	}
	if len(snap.Tools) != 1 || snap.Tools[0].Name != "critique.report.read" || snap.Tools[0].Version != 3 {
		t.Fatalf("frozen tool versions = %+v", snap.Tools)
	}
	if snap.Recovery.Format != "agent-recovery/v1" || snap.Recovery.LeafID == nil || len(snap.Recovery.Entries) != 1 ||
		snap.Recovery.Entries[0].Role != "user" || snap.Recovery.Entries[0].MessageID == "" ||
		snap.Recovery.Entries[0].ID != *snap.Recovery.LeafID || snap.Recovery.ConfirmedSeq != 0 ||
		len(snap.Recovery.InjectedMessageIDs) != 0 {
		t.Fatalf("initial recovery branch = %+v", snap.Recovery)
	}
	if taskID, err := st.GetRunControlTask(ctx, "alice", "run_disp_01"); err != nil || taskID != "task_1" {
		t.Fatalf("durable run-task association = %q %v", taskID, err)
	}
	if q, _, _ := st.GetQueue(ctx, "alice", sent.SessionID); q.ActiveRunID != "run_disp_01" {
		t.Fatalf("queue active run = %q", q.ActiveRunID)
	}
	if n, err := d.Tick(ctx, 10); err != nil || n != 0 || tasks.calls != 1 {
		t.Fatalf("second tick: n=%d err=%v calls=%d", n, err, tasks.calls)
	}
}

func TestDispatcherRejectsDefinitionDriftBeforeRunCreation(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 7, 0, 0, 0, time.UTC)
	_, _, st := newStoreControl(t, now)
	sent, err := st.SendFirst(ctx, dispatchFirstSend("drift-key-1"))
	if err != nil {
		t.Fatalf("SendFirst: %v", err)
	}
	drifted := dispatchTestDefinition()
	drifted.Version = 2
	defs := &dispatchDefinitions{def: drifted}
	scopes := &dispatchScopes{}
	tasks := newTaskDouble(false)
	d := newDispatcherForTest(t, st, defs, scopes, now, func() (string, error) { return "run_drift_01", nil }, tasks.submit)
	if n, err := d.Tick(ctx, 10); err == nil || !errors.Is(err, agentapi.ErrDefinitionMismatch) || n != 0 {
		t.Fatalf("drift tick: n=%d err=%v", n, err)
	}
	if tasks.calls != 0 {
		t.Fatalf("drift must not submit a control lease: %d", tasks.calls)
	}
	if runs, err := st.ListSessionRuns(ctx, "alice", sent.SessionID, 10); err != nil || len(runs) != 0 {
		t.Fatalf("drift must not create a run: %+v %v", runs, err)
	}
	// Repairing the definition lets the recovery scan finish the already
	// claimed message without needing a new send.
	defs.def = dispatchTestDefinition()
	if n, err := d.Tick(ctx, 10); err != nil || n != 1 {
		t.Fatalf("recovered tick: n=%d err=%v", n, err)
	}
	if runs, _ := st.ListSessionRuns(ctx, "alice", sent.SessionID, 10); len(runs) != 1 {
		t.Fatalf("recovered runs = %+v", runs)
	}
}

func TestDispatcherRejectsModelOutsideDefinition(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 7, 0, 0, 0, time.UTC)
	_, _, st := newStoreControl(t, now)
	in := dispatchFirstSend("model-key-1")
	in.ModelID = "model_other"
	if _, err := st.SendFirst(ctx, in); err != nil {
		t.Fatalf("SendFirst: %v", err)
	}
	defs := &dispatchDefinitions{def: dispatchTestDefinition()}
	tasks := newTaskDouble(false)
	d := newDispatcherForTest(t, st, defs, &dispatchScopes{}, now, func() (string, error) { return "run_model_01", nil }, tasks.submit)
	if n, err := d.Tick(ctx, 10); err == nil || !errors.Is(err, agentapi.ErrDefinitionMismatch) || n != 0 {
		t.Fatalf("model drift tick: n=%d err=%v", n, err)
	}
	if tasks.calls != 0 {
		t.Fatalf("model mismatch must not submit: %d", tasks.calls)
	}
}

func TestDispatcherResumesClaimedMessageWithoutRun(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 7, 0, 0, 0, time.UTC)
	_, _, st := newStoreControl(t, now)
	sent, err := st.SendFirst(ctx, dispatchFirstSend("claim-crash-1"))
	if err != nil {
		t.Fatal(err)
	}
	q, msgs, err := st.GetQueue(ctx, "alice", sent.SessionID)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("GetQueue: %+v %v", msgs, err)
	}
	if _, err := st.ClaimQueuedMessage(ctx, "alice", sent.SessionID, msgs[0].ID, q.Revision); err != nil {
		t.Fatalf("ClaimQueuedMessage: %v", err)
	}
	if runs, _ := st.ListSessionRuns(ctx, "alice", sent.SessionID, 10); len(runs) != 0 {
		t.Fatalf("precondition: claimed message has no run: %+v", runs)
	}
	defs := &dispatchDefinitions{def: dispatchTestDefinition()}
	tasks := newTaskDouble(false)
	var ids []string
	d := newDispatcherForTest(t, st, defs, &dispatchScopes{}, now, func() (string, error) {
		ids = append(ids, fmt.Sprintf("run_recover_%d", len(ids)+1))
		return ids[len(ids)-1], nil
	}, tasks.submit)
	if n, err := d.Tick(ctx, 10); err != nil || n != 1 {
		t.Fatalf("Tick: n=%d err=%v", n, err)
	}
	runs, _ := st.ListSessionRuns(ctx, "alice", sent.SessionID, 10)
	if len(runs) != 1 || runs[0].ID != "run_recover_1" || tasks.calls != 1 {
		t.Fatalf("runs=%+v calls=%d", runs, tasks.calls)
	}
	if _, err := st.GetRunSnapshot(ctx, "alice", "run_recover_1"); err != nil {
		t.Fatalf("snapshot missing after recovery: %v", err)
	}
	if n, err := d.Tick(ctx, 10); err != nil || n != 0 || tasks.calls != 1 {
		t.Fatalf("second tick: n=%d err=%v calls=%d", n, err, tasks.calls)
	}
}

func TestDispatcherRetriesLostTaskResponseWithSameIdempotencyKey(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 7, 0, 0, 0, time.UTC)
	_, _, st := newStoreControl(t, now)
	sent, err := st.SendFirst(ctx, dispatchFirstSend("lost-response-1"))
	if err != nil {
		t.Fatal(err)
	}
	defs := &dispatchDefinitions{def: dispatchTestDefinition()}
	tasks := newTaskDouble(true)
	d := newDispatcherForTest(t, st, defs, &dispatchScopes{}, now, func() (string, error) { return "run_lost_01", nil }, tasks.submit)

	if n, err := d.Tick(ctx, 10); err == nil || n != 0 {
		t.Fatalf("first tick must return the lost-response error after binding the run: n=%d err=%v", n, err)
	}
	runs, _ := st.ListSessionRuns(ctx, "alice", sent.SessionID, 10)
	if len(runs) != 1 || runs[0].ID != "run_lost_01" {
		t.Fatalf("run must exist exactly once after lost response: %+v", runs)
	}
	if _, err := st.GetRunSnapshot(ctx, "alice", "run_lost_01"); err != nil {
		t.Fatalf("snapshot must precede the claimable task: %v", err)
	}
	if _, err := st.GetRunControlTask(ctx, "alice", "run_lost_01"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("task association should be missing before the retry: %v", err)
	}
	if n, err := d.Tick(ctx, 10); err != nil || n != 1 {
		t.Fatalf("second tick: n=%d err=%v", n, err)
	}
	if tasks.calls != 2 {
		t.Fatalf("Task submit calls = %d, want 2 (retry same key)", tasks.calls)
	}
	if len(tasks.handles) != 1 {
		t.Fatalf("idempotent Task keys = %d, want 1: %+v", len(tasks.handles), tasks.handles)
	}
	if tasks.submitted[0].IdempotencyKey != tasks.submitted[1].IdempotencyKey ||
		tasks.submitted[0].BusinessRef != tasks.submitted[1].BusinessRef {
		t.Fatalf("retry changed the idempotency key/business ref: %+v", tasks.submitted)
	}
	if taskID, err := st.GetRunControlTask(ctx, "alice", "run_lost_01"); err != nil || taskID != "task_1" {
		t.Fatalf("association after retry = %q %v", taskID, err)
	}
	runs, _ = st.ListSessionRuns(ctx, "alice", sent.SessionID, 10)
	if len(runs) != 1 {
		t.Fatalf("retry must not create a second run: %+v", runs)
	}
	if n, err := d.Tick(ctx, 10); err != nil || n != 0 || tasks.calls != 2 {
		t.Fatalf("after association bound: n=%d err=%v calls=%d", n, err, tasks.calls)
	}
}

func TestDispatcherPauseRejectsClaimAndExplicitPromotionAllowsIt(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 7, 0, 0, 0, time.UTC)
	_, _, st := newStoreControl(t, now)
	sent, err := st.SendFirst(ctx, dispatchFirstSend("pause-key-1"))
	if err != nil {
		t.Fatal(err)
	}
	q, msgs, err := st.GetQueue(ctx, "alice", sent.SessionID)
	if err != nil || len(msgs) != 1 {
		t.Fatal(err)
	}
	paused := true
	if _, err := st.UpdateQueue(ctx, "alice", sent.SessionID, q.Revision, &paused, ""); err != nil {
		t.Fatalf("pause: %v", err)
	}
	defs := &dispatchDefinitions{def: dispatchTestDefinition()}
	tasks := newTaskDouble(false)
	d := newDispatcherForTest(t, st, defs, &dispatchScopes{}, now, func() (string, error) { return "run_pause_01", nil }, tasks.submit)
	if n, err := d.Tick(ctx, 10); err != nil || n != 0 {
		t.Fatalf("paused tick: n=%d err=%v", n, err)
	}
	if runs, _ := st.ListSessionRuns(ctx, "alice", sent.SessionID, 10); len(runs) != 0 || tasks.calls != 0 {
		t.Fatalf("paused queue created run/task: runs=%+v calls=%d", runs, tasks.calls)
	}
	q2, _, _ := st.GetQueue(ctx, "alice", sent.SessionID)
	if _, err := st.UpdateQueue(ctx, "alice", sent.SessionID, q2.Revision, nil, msgs[0].ID); err != nil {
		t.Fatalf("promote: %v", err)
	}
	if n, err := d.Tick(ctx, 10); err != nil || n != 1 {
		t.Fatalf("promoted tick: n=%d err=%v", n, err)
	}
	if runs, _ := st.ListSessionRuns(ctx, "alice", sent.SessionID, 10); len(runs) != 1 || tasks.calls != 1 {
		t.Fatalf("promoted runs=%+v calls=%d", runs, tasks.calls)
	}
}

func TestTwoDispatchersRaceForOneRun(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 7, 0, 0, 0, time.UTC)
	_, _, st := newStoreControl(t, now)
	sent, err := st.SendFirst(ctx, dispatchFirstSend("race-key-1"))
	if err != nil {
		t.Fatal(err)
	}
	defs := &dispatchDefinitions{def: dispatchTestDefinition()}
	tasks := newTaskDouble(false)
	var idMu sync.Mutex
	idSeq := 0
	newID := func() (string, error) {
		idMu.Lock()
		defer idMu.Unlock()
		idSeq++
		return fmt.Sprintf("run_race_%d", idSeq), nil
	}
	first := newDispatcherForTest(t, st, defs, &dispatchScopes{}, now, newID, tasks.submit)
	second := newDispatcherForTest(t, st, defs, &dispatchScopes{}, now, newID, tasks.submit)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Add(2)
	go func() { defer wg.Done(); _, err := first.Tick(ctx, 10); errs <- err }()
	go func() { defer wg.Done(); _, err := second.Tick(ctx, 10); errs <- err }()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("racing Tick: %v", err)
		}
	}
	runs, _ := st.ListSessionRuns(ctx, "alice", sent.SessionID, 10)
	if len(runs) != 1 {
		t.Fatalf("two dispatchers created %d runs, want 1: %+v", len(runs), runs)
	}
	if len(tasks.handles) != 1 {
		t.Fatalf("two dispatchers submitted %d distinct Task idempotency keys: %+v", len(tasks.handles), tasks.handles)
	}
	if taskID, err := st.GetRunControlTask(ctx, "alice", runs[0].ID); err != nil || taskID == "" {
		t.Fatalf("association after race = %q %v", taskID, err)
	}
}

func TestDispatcherRefusesContinuationWithoutPersistedRecoveryLedger(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 7, 0, 0, 0, time.UTC)
	_, _, st := newStoreControl(t, now)
	first, err := st.SendFirst(ctx, dispatchFirstSend("cont-dispatch-1"))
	if err != nil {
		t.Fatal(err)
	}
	defs := &dispatchDefinitions{def: dispatchTestDefinition()}
	tasks := newTaskDouble(false)
	seq := 0
	d := newDispatcherForTest(t, st, defs, &dispatchScopes{}, now, func() (string, error) {
		seq++
		return fmt.Sprintf("run_cont_%02d", seq), nil
	}, tasks.submit)
	if n, err := d.Tick(ctx, 10); err != nil || n != 1 {
		t.Fatalf("first tick: n=%d err=%v", n, err)
	}
	if err := st.FinishRun(ctx, "alice", "run_cont_01", "succeeded"); err != nil {
		t.Fatal(err)
	}
	cont := dispatchFirstSend("cont-dispatch-2")
	cont.SessionID = first.SessionID
	cont.ScopeType, cont.ScopeID = "drama", "work_01"
	cont.DefinitionID, cont.DefinitionVersion = "def_test", 1
	cont.ModelID = "model_a"
	if _, err := st.SendFirst(ctx, cont); err != nil {
		t.Fatalf("continuation SendFirst: %v", err)
	}
	before := tasks.calls
	if n, err := d.Tick(ctx, 10); err != nil || n != 1 {
		t.Fatalf("continuation tick: n=%d err=%v", n, err)
	}
	if tasks.calls != before+1 {
		t.Fatalf("continuation must submit one control task: %d -> %d", before, tasks.calls)
	}
	runs, _ := st.ListSessionRuns(ctx, "alice", first.SessionID, 10)
	if len(runs) != 2 {
		t.Fatalf("continuation created %d runs, want 2", len(runs))
	}
	var contRun store.Run
	for _, r := range runs {
		if r.ID != "run_cont_01" {
			contRun = r
		}
	}
	raw, err := st.GetRunSnapshot(ctx, "alice", contRun.ID)
	if err != nil {
		t.Fatalf("continuation snapshot: %v", err)
	}
	var doc struct {
		Recovery struct {
			Entries []struct {
				ID        string `json:"id"`
				Role      string `json:"role"`
				MessageID string `json:"message_id"`
			} `json:"entries"`
			InjectedMessageIDs []string `json:"injected_message_ids"`
			LeafID             *string  `json:"leaf_id"`
		} `json:"recovery"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Recovery.Entries) != 2 || doc.Recovery.Entries[0].Role != "user" ||
		len(doc.Recovery.InjectedMessageIDs) != 1 || doc.Recovery.InjectedMessageIDs[0] == doc.Recovery.Entries[1].MessageID {
		t.Fatalf("continuation recovery ledger = %+v", doc.Recovery)
	}
}
