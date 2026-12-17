package workerhttp

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/agent/store"
	identityapi "bashart/backend/capability/identity/api"
	taskapi "bashart/backend/capability/task/api"
)

// ownerSuspensions is the trusted account-status double for dispatch tests.
type ownerSuspensions struct {
	mu        sync.Mutex
	suspended map[string]bool
}

func newOwnerSuspensions() *ownerSuspensions {
	return &ownerSuspensions{suspended: map[string]bool{}}
}

func (s *ownerSuspensions) set(userID string, suspended bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.suspended[userID] = suspended
}

func (s *ownerSuspensions) principal(now time.Time) func(context.Context, string) (identityapi.Principal, error) {
	return func(_ context.Context, userID string) (identityapi.Principal, error) {
		s.mu.Lock()
		suspended := s.suspended[userID]
		s.mu.Unlock()
		if suspended {
			return identityapi.Principal{}, fmt.Errorf("%w: account status suspended", identityapi.ErrDenied)
		}
		return identityapi.Principal{UserID: userID, OwnerKind: "user", Actor: userID, Role: "user", Status: "active",
			Capabilities: []identityapi.Capability{"write"}, IssuedAt: now, ExpiresAt: now.Add(time.Hour)}, nil
	}
}

func newSuspendingDispatcher(t *testing.T, st *store.S, defs *dispatchDefinitions, scopes *dispatchScopes,
	now time.Time, newID func() (string, error), submit func(context.Context, taskapi.Principal, taskapi.Submission) (taskapi.Handle, error),
	owners *ownerSuspensions) *Dispatcher {
	t.Helper()
	d, err := NewDispatcher(DispatcherDeps{
		Store: st, Definitions: defs, Scopes: scopes, Now: func() time.Time { return now }, NewID: newID,
		TaskPrincipal: owners.principal(now), SubmitControlLease: submit,
	})
	if err != nil {
		t.Fatalf("NewDispatcher: %v", err)
	}
	return d
}

// TestDispatcherSkipsSuspendedOwnerBeforeClaim proves a suspended owner's
// queued message stays queued (never claimed) while an active owner behind it
// in the durable order is still dispatched in the same tick. The suspended
// owner's work resumes after re-activation with no new Send.
func TestDispatcherSkipsSuspendedOwnerBeforeClaim(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	_, _, st := newStoreControl(t, now)
	alice, err := st.SendFirst(ctx, dispatchFirstSend("disp-susp-alice-1"))
	if err != nil {
		t.Fatal(err)
	}
	bobIn := dispatchFirstSend("disp-susp-bob-1")
	bobIn.UserID = "bob"
	bob, err := st.SendFirst(ctx, bobIn)
	if err != nil {
		t.Fatal(err)
	}
	owners := newOwnerSuspensions()
	owners.set("alice", true)
	defs := &dispatchDefinitions{def: dispatchTestDefinition()}
	scopes := &dispatchScopes{}
	tasks := newTaskDouble(false)
	seq := 0
	newID := func() (string, error) { seq++; return fmt.Sprintf("run_susp_%02d", seq), nil }
	d := newSuspendingDispatcher(t, st, defs, scopes, now, newID, tasks.submit, owners)

	processed, err := d.Tick(ctx, 10)
	if err != nil || processed != 1 {
		t.Fatalf("tick with alice suspended: processed=%d err=%v, want bob only", processed, err)
	}
	if len(tasks.submitted) != 1 || tasks.submitted[0].Target.ID != "bob" {
		t.Fatalf("submitted control tasks = %+v, want only bob's", tasks.submitted)
	}
	aliceRuns, err := st.ListSessionRuns(ctx, "alice", alice.SessionID, 10)
	if err != nil || len(aliceRuns) != 0 {
		t.Fatalf("suspended alice got runs: %+v %v", aliceRuns, err)
	}
	q, items, err := st.GetQueue(ctx, "alice", alice.SessionID)
	if err != nil || q.ActiveRunID != "" || q.Revision != 1 || len(items) != 1 || items[0].Status != "queued" {
		t.Fatalf("suspended alice queue was touched: %+v %+v %v", q, items, err)
	}
	bobRuns, err := st.ListSessionRuns(ctx, "bob", bob.SessionID, 10)
	if err != nil || len(bobRuns) != 1 {
		t.Fatalf("active bob was not dispatched: %+v %v", bobRuns, err)
	}
	if taskID, err := st.GetRunControlTask(ctx, "bob", bobRuns[0].ID); err != nil || taskID == "" {
		t.Fatalf("bob control task association = %q %v", taskID, err)
	}

	// A second tick with alice still suspended must not create a run or claim.
	if processed, err := d.Tick(ctx, 10); err != nil || processed != 0 || len(tasks.submitted) != 1 {
		t.Fatalf("second suspended tick: processed=%d err=%v submitted=%d", processed, err, len(tasks.submitted))
	}
	if q, _, _ := st.GetQueue(ctx, "alice", alice.SessionID); q.Revision != 1 {
		t.Fatalf("suspended ticks changed alice's queue revision: %+v", q)
	}

	// Re-activation lets the same durable queue row dispatch.
	owners.set("alice", false)
	if processed, err := d.Tick(ctx, 10); err != nil || processed != 1 {
		t.Fatalf("reactivated tick: processed=%d err=%v", processed, err)
	}
	aliceRuns, err = st.ListSessionRuns(ctx, "alice", alice.SessionID, 10)
	if err != nil || len(aliceRuns) != 1 {
		t.Fatalf("reactivated alice runs = %+v %v", aliceRuns, err)
	}
	if len(tasks.submitted) != 2 || tasks.submitted[1].Target.ID != "alice" ||
		tasks.submitted[1].IdempotencyKey != "agent.run:"+aliceRuns[0].ID {
		t.Fatalf("reactivated control task = %+v", tasks.submitted)
	}
	q, items, _ = st.GetQueue(ctx, "alice", alice.SessionID)
	if q.ActiveRunID != aliceRuns[0].ID || items[0].Status != "claimed" {
		t.Fatalf("reactivated alice queue = %+v %+v", q, items)
	}
}

// TestDispatcherSkipsClaimedMessageWhenSuspendedBeforeRunBinding covers the
// crash window where a message was already claimed before suspension: the
// claimed row is preserved, no Run or control Task is created, and a later
// reactivated tick finishes the same bind.
func TestDispatcherSkipsClaimedMessageWhenSuspendedBeforeRunBinding(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	_, _, st := newStoreControl(t, now)
	sent, err := st.SendFirst(ctx, dispatchFirstSend("disp-susp-claimed-1"))
	if err != nil {
		t.Fatal(err)
	}
	q, items, err := st.GetQueue(ctx, "alice", sent.SessionID)
	if err != nil || len(items) != 1 {
		t.Fatalf("GetQueue: %+v %v", items, err)
	}
	if _, err := st.ClaimQueuedMessage(ctx, "alice", sent.SessionID, items[0].ID, q.Revision); err != nil {
		t.Fatalf("ClaimQueuedMessage: %v", err)
	}
	owners := newOwnerSuspensions()
	owners.set("alice", true)
	defs := &dispatchDefinitions{def: dispatchTestDefinition()}
	tasks := newTaskDouble(false)
	seq := 0
	newID := func() (string, error) { seq++; return fmt.Sprintf("run_claimed_%02d", seq), nil }
	d := newSuspendingDispatcher(t, st, defs, &dispatchScopes{}, now, newID, tasks.submit, owners)

	if processed, err := d.Tick(ctx, 10); err != nil || processed != 0 {
		t.Fatalf("tick with suspended claimed message: processed=%d err=%v", processed, err)
	}
	if runs, err := st.ListSessionRuns(ctx, "alice", sent.SessionID, 10); err != nil || len(runs) != 0 {
		t.Fatalf("suspended claimed message created a run: %+v %v", runs, err)
	}
	if tasks.calls != 0 {
		t.Fatalf("suspended claimed message submitted %d control tasks", tasks.calls)
	}
	msg, err := st.GetMessage(ctx, "alice", sent.MessageID)
	if err != nil || msg.Status != "claimed" {
		t.Fatalf("claimed message was not preserved: %+v %v", msg, err)
	}
	q, _, _ = st.GetQueue(ctx, "alice", sent.SessionID)
	if q.ActiveRunID != "" || q.Revision != 2 {
		t.Fatalf("suspended tick changed queue: %+v", q)
	}

	owners.set("alice", false)
	if processed, err := d.Tick(ctx, 10); err != nil || processed != 1 {
		t.Fatalf("reactivated tick: processed=%d err=%v", processed, err)
	}
	runs, err := st.ListSessionRuns(ctx, "alice", sent.SessionID, 10)
	if err != nil || len(runs) != 1 || tasks.calls != 1 {
		t.Fatalf("reactivated runs=%+v calls=%d err=%v", runs, tasks.calls, err)
	}
	if _, err := st.GetRunSnapshot(ctx, "alice", runs[0].ID); err != nil {
		t.Fatalf("reactivated run has no frozen snapshot: %v", err)
	}
}

// TestDispatcherSuspendsBeforeQueuedRunControlTaskSubmit covers the third crash
// window: an already-frozen queued Run whose control Task was not yet bound.
// While suspended no control Task is submitted; after reactivation the same Run
// (no second Run) is submitted with the same deterministic idempotency key.
func TestDispatcherSuspendsBeforeQueuedRunControlTaskSubmit(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	_, _, st := newStoreControl(t, now)
	sent, err := st.SendFirst(ctx, dispatchFirstSend("disp-susp-run-1"))
	if err != nil {
		t.Fatal(err)
	}
	owners := newOwnerSuspensions()
	defs := &dispatchDefinitions{def: dispatchTestDefinition()}
	tasks := newTaskDouble(true) // first submit loses its response after the Task was recorded
	d := newSuspendingDispatcher(t, st, defs, &dispatchScopes{}, now,
		func() (string, error) { return "run_queued_01", nil }, tasks.submit, owners)

	if processed, err := d.Tick(ctx, 10); err == nil || processed != 0 {
		t.Fatalf("lost-response tick: processed=%d err=%v, want an error", processed, err)
	}
	runs, err := st.ListSessionRuns(ctx, "alice", sent.SessionID, 10)
	if err != nil || len(runs) != 1 || runs[0].ID != "run_queued_01" {
		t.Fatalf("queued run after lost response = %+v %v", runs, err)
	}
	if _, err := st.GetRunControlTask(ctx, "alice", "run_queued_01"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("control task association before retry = %v, want ErrNotFound", err)
	}
	owners.set("alice", true)
	if processed, err := d.Tick(ctx, 10); err != nil || processed != 0 {
		t.Fatalf("suspended tick for queued run without control task: processed=%d err=%v", processed, err)
	}
	if tasks.calls != 1 {
		t.Fatalf("suspended tick submitted a new control task: calls=%d", tasks.calls)
	}
	if _, err := st.GetRunControlTask(ctx, "alice", "run_queued_01"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("suspended tick bound a control task: %v", err)
	}

	owners.set("alice", false)
	if processed, err := d.Tick(ctx, 10); err != nil || processed != 1 {
		t.Fatalf("reactivated tick: processed=%d err=%v", processed, err)
	}
	if tasks.calls != 2 || len(tasks.handles) != 1 {
		t.Fatalf("reactivated submit calls=%d distinct keys=%d", tasks.calls, len(tasks.handles))
	}
	if taskID, err := st.GetRunControlTask(ctx, "alice", "run_queued_01"); err != nil || taskID != "task_1" {
		t.Fatalf("reactivated association = %q %v", taskID, err)
	}
	runs, _ = st.ListSessionRuns(ctx, "alice", sent.SessionID, 10)
	if len(runs) != 1 {
		t.Fatalf("reactivation created a second run: %+v", runs)
	}
}
