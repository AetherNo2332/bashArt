package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"bashart/backend/migrations"
)

// testOwnerGate is a mutable owner-status fake for the injected identity gate.
// Suspending a user is a local flag change; no request field can affect it.
type testOwnerGate struct {
	mu        sync.Mutex
	suspended map[string]bool
	calls     []string
}

func newTestOwnerGate() *testOwnerGate {
	return &testOwnerGate{suspended: map[string]bool{}}
}

func (g *testOwnerGate) CheckActiveOwner(_ context.Context, userID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls = append(g.calls, userID)
	if g.suspended[userID] {
		return errors.New("identity: denied: account status suspended")
	}
	return nil
}

func (g *testOwnerGate) setSuspended(userID string, suspended bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.suspended[userID] = suspended
}

// testRunOccupancy is the Task-domain occupancy fake for cleanup: per-run busy
// or error answers prove retention, retry and fail-closed behavior.
type testRunOccupancy struct {
	mu    sync.Mutex
	busy  map[string]bool
	errs  map[string]error
	calls []string
}

func newTestRunOccupancy() *testRunOccupancy {
	return &testRunOccupancy{busy: map[string]bool{}, errs: map[string]error{}}
}

func (o *testRunOccupancy) InFlightForRun(_ context.Context, _ string, runID string) (bool, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.calls = append(o.calls, runID)
	if err := o.errs[runID]; err != nil {
		return false, err
	}
	return o.busy[runID], nil
}

func (o *testRunOccupancy) setBusy(runID string, busy bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.busy[runID] = busy
}

func (o *testRunOccupancy) setErr(runID string, err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if err == nil {
		delete(o.errs, runID)
		return
	}
	o.errs[runID] = err
}

func (o *testRunOccupancy) callCount(runID string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := 0
	for _, id := range o.calls {
		if id == runID {
			n++
		}
	}
	return n
}

func newLifecycleStore(t *testing.T, now time.Time) (*S, *sql.DB, *testOwnerGate, *testRunOccupancy) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agent-lifecycle.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(context.Background(), db, "sqlite"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	gate := newTestOwnerGate()
	occ := newTestRunOccupancy()
	seq := 0
	s, err := New(Deps{
		DB: WrapSQL(db), Dialect: SQLite,
		Now:          func() time.Time { return now },
		NewID:        func() (string, error) { seq++; return fmt.Sprintf("lc_%04d", seq), nil },
		OwnerGate:    gate,
		RunOccupancy: occ,
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, db, gate, occ
}

// lifecycleSession creates a live queued first send and returns its session and
// message ids.
func lifecycleSession(t *testing.T, s *S, user, key string) (sessionID, messageID string) {
	t.Helper()
	out, err := s.SendFirst(context.Background(), firstSend(user, key, "fp-"+key))
	if err != nil {
		t.Fatalf("SendFirst(%s): %v", key, err)
	}
	return out.SessionID, out.MessageID
}

// lifecycleRun inserts a run bound to the session (no Task control association).
func lifecycleRun(t *testing.T, s *S, user, sessionID, messageID, runID string) {
	t.Helper()
	if err := s.CreateRun(context.Background(), Run{
		ID: runID, SessionID: sessionID, UserID: user, MessageID: messageID,
		ScopeType: "drama", ScopeID: "work_01", DefinitionID: "platform.agent", DefinitionVersion: 1,
	}); err != nil {
		t.Fatalf("CreateRun(%s): %v", runID, err)
	}
}

func lifecycleFinish(t *testing.T, s *S, user, runID, status string) {
	t.Helper()
	if err := s.FinishRun(context.Background(), user, runID, status); err != nil {
		t.Fatalf("FinishRun(%s): %v", runID, err)
	}
}

func lifecycleDelete(t *testing.T, s *S, user, sessionID string) {
	t.Helper()
	deleted, err := s.SoftDeleteSession(context.Background(), user, sessionID)
	if err != nil || deleted.DeletedAt == nil {
		t.Fatalf("SoftDeleteSession: %+v %v", deleted, err)
	}
}

func TestSuspendedOwnerCannotSendOrContinueAndReplayStillAnswers(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	s, db, gate, _ := newLifecycleStore(t, now)

	in := firstSend("alice", "susp-send-1", "fp-susp-1")
	gate.setSuspended("alice", true)
	if _, err := s.SendFirst(ctx, in); !errors.Is(err, ErrOwnerInactive) {
		t.Fatalf("SendFirst for suspended owner = %v, want ErrOwnerInactive", err)
	}
	if countRows(t, db, "agent_sessions") != 0 || countRows(t, db, "agent_messages") != 0 ||
		countRows(t, db, "agent_send_requests") != 0 || countRows(t, db, "agent_runs") != 0 {
		t.Fatal("a suspended first send wrote durable rows")
	}

	// The gate is owner-scoped: bob can still send while alice is suspended.
	if _, err := s.SendFirst(ctx, firstSend("bob", "bob-send-1", "fp-bob-1")); err != nil {
		t.Fatalf("bob SendFirst: %v", err)
	}
	if countRows(t, db, "agent_sessions") != 1 {
		t.Fatal("bob's send was not persisted")
	}

	// An active alice sends; suspending her then blocks a continuation while
	// keeping the original queued message untouched.
	gate.setSuspended("alice", false)
	first, err := s.SendFirst(ctx, in)
	if err != nil {
		t.Fatalf("active SendFirst: %v", err)
	}
	gate.setSuspended("alice", true)
	cont := firstSend("alice", "susp-cont-1", "fp-susp-cont-1")
	cont.SessionID, cont.ScopeType, cont.ScopeID, cont.DefinitionID, cont.DefinitionVersion = first.SessionID, "", "", "", 0
	if _, err := s.SendFirst(ctx, cont); !errors.Is(err, ErrOwnerInactive) {
		t.Fatalf("continuation for suspended owner = %v, want ErrOwnerInactive", err)
	}
	_, messages, err := s.GetQueue(ctx, "alice", first.SessionID)
	if err != nil || len(messages) != 1 {
		t.Fatalf("suspended continuation changed the queue: %+v %v", messages, err)
	}

	// A retry of the already committed send is a durable replay, not new work:
	// it still answers the original receipt and creates no second message.
	replay, err := s.SendFirst(ctx, in)
	if err != nil || !replay.Replayed || replay.SessionID != first.SessionID || replay.MessageID != first.MessageID {
		t.Fatalf("suspended replay = %+v %v", replay, err)
	}
	if _, messages, _ := s.GetQueue(ctx, "alice", first.SessionID); len(messages) != 1 {
		t.Fatalf("suspended replay enqueued a message: %+v", messages)
	}
}

func TestSuspendedOwnerCannotPromoteResumeOrClaimQueuedWork(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	s, db, gate, _ := newLifecycleStore(t, now)
	first, err := s.SendFirst(ctx, firstSend("alice", "susp-queue-1", "fp-susp-queue-1"))
	if err != nil {
		t.Fatal(err)
	}
	paused := true
	q, err := s.UpdateQueue(ctx, "alice", first.SessionID, 1, &paused, "")
	if err != nil || !q.Paused || q.Revision != 2 {
		t.Fatalf("pause while active: %+v %v", q, err)
	}
	gate.setSuspended("alice", true)

	if _, err := s.UpdateQueue(ctx, "alice", first.SessionID, 2, nil, first.MessageID); !errors.Is(err, ErrOwnerInactive) {
		t.Fatalf("suspended promote = %v, want ErrOwnerInactive", err)
	}
	// Suspended pause stays allowed (it never dispatches); resume does not.
	if _, err := s.UpdateQueue(ctx, "alice", first.SessionID, 2, &paused, ""); err != nil {
		t.Fatalf("suspended pause should remain allowed: %v", err)
	}
	resume := false
	if _, err := s.UpdateQueue(ctx, "alice", first.SessionID, 3, &resume, ""); !errors.Is(err, ErrOwnerInactive) {
		t.Fatalf("suspended resume = %v, want ErrOwnerInactive", err)
	}
	if _, err := s.ClaimQueuedMessage(ctx, "alice", first.SessionID, first.MessageID, 3); !errors.Is(err, ErrOwnerInactive) {
		t.Fatalf("suspended claim = %v, want ErrOwnerInactive", err)
	}
	got, items, err := s.GetQueue(ctx, "alice", first.SessionID)
	if err != nil || got.Revision != 3 || !got.Paused || len(items) != 1 || items[0].Status != "queued" || items[0].Promoted {
		t.Fatalf("suspended promote/claim/resume changed durable state: %+v %+v %v", got, items, err)
	}
	if countRows(t, db, "agent_runs") != 0 {
		t.Fatal("suspended queue operations created a run")
	}

	// Re-activation restores the normal path for the same rows.
	gate.setSuspended("alice", false)
	if _, err := s.UpdateQueue(ctx, "alice", first.SessionID, 3, nil, first.MessageID); err != nil {
		t.Fatalf("promote after reactivation: %v", err)
	}
	if _, err := s.ClaimQueuedMessage(ctx, "alice", first.SessionID, first.MessageID, 4); err != nil {
		t.Fatalf("claim after reactivation: %v", err)
	}
}

func TestSuspendedOwnerCannotCreateOrStartARun(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	s, db, gate, _ := newLifecycleStore(t, now)
	sessionID, messageID := lifecycleSession(t, s, "alice", "susp-run-1")
	paused := true
	if _, err := s.UpdateQueue(ctx, "alice", sessionID, 1, &paused, ""); err != nil {
		t.Fatal(err)
	}

	gate.setSuspended("alice", true)
	run := Run{ID: "run_susp_1", SessionID: sessionID, UserID: "alice", MessageID: messageID,
		ScopeType: "drama", ScopeID: "work_01", DefinitionID: "platform.agent", DefinitionVersion: 1}
	if err := s.CreateRun(ctx, run); !errors.Is(err, ErrOwnerInactive) {
		t.Fatalf("CreateRun for suspended owner = %v, want ErrOwnerInactive", err)
	}
	snap := `{"run_id":"run_susp_1","session_id":"` + sessionID + `"}`
	if _, err := s.StartRunForMessageWithSnapshot(ctx, "alice", sessionID, messageID, run, snap); !errors.Is(err, ErrOwnerInactive) {
		t.Fatalf("StartRunForMessageWithSnapshot for suspended owner = %v, want ErrOwnerInactive", err)
	}
	if countRows(t, db, "agent_runs") != 0 || countRows(t, db, "agent_run_snapshots") != 0 {
		t.Fatal("suspended run creation wrote run rows")
	}

	// Seeded outside the gate, an existing queued Run may not be marked running.
	if _, err := db.ExecContext(ctx, `INSERT INTO agent_runs
 (id, session_id, user_id, scope_type, scope_id, message_id, status, model, skill_ids_json, budget_microcredits,
  definition_id, definition_version, latest_seq, event_count, confirmed_seq, cleanup_pending, error_code,
  error_message, error_retryable, created_at, updated_at)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,0,0,0,0,'','',0,?,?)`,
		"run_susp_2", sessionID, "alice", "drama", "work_01", messageID, "queued", "model_a", "[]", 0,
		"platform.agent", 1, stamp(now), stamp(now)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MarkRunRunning(ctx, "alice", "run_susp_2"); !errors.Is(err, ErrOwnerInactive) {
		t.Fatalf("MarkRunRunning for suspended owner = %v, want ErrOwnerInactive", err)
	}
	runRow, err := s.GetRun(ctx, "alice", "run_susp_2")
	if err != nil || runRow.Status != "queued" || runRow.StartedAt != nil {
		t.Fatalf("suspended MarkRunRunning changed the run: %+v %v", runRow, err)
	}

	gate.setSuspended("alice", false)
	if _, err := s.MarkRunRunning(ctx, "alice", "run_susp_2"); err != nil {
		t.Fatalf("MarkRunRunning after reactivation: %v", err)
	}
}

// TestCleanupPurgesOnlyTerminalCleanSessions verifies a terminal run with a
// settled receipt, a decided approval and a converged control-lease release is
// purged exactly once and repeated cleanup never deletes again.
func TestCleanupPurgesOnlyTerminalCleanSessions(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	s, db, gate, occ := newLifecycleStore(t, now)
	sessionID, messageID := lifecycleSession(t, s, "alice", "clean-1")
	lifecycleRun(t, s, "alice", sessionID, messageID, "run_clean_1")
	if _, _, err := s.BeginReceipt(ctx, Receipt{OperationKey: "op_clean", OwnerUserID: "alice", RunID: "run_clean_1",
		CallID: "call_1", ToolName: "critique.review.start", ToolVersion: 1, RequestDigest: "sha256:clean"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompleteReceipt(ctx, "alice", "op_clean", `{"ok":true}`); err != nil {
		t.Fatal(err)
	}
	approval, err := s.CreateApproval(ctx, Approval{ID: "appr_clean", OwnerUserID: "alice", RunID: "run_clean_1",
		OperationID: "op_1", TargetKind: "drama", TargetID: "work_01", DefinitionID: "platform.agent",
		DefinitionVersion: 1, ToolName: "critique.review.start", ToolVersion: 1, CallDigest: "call-digest",
		BindingDigest: "binding-digest", ExpiresAt: now.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DecideApproval(ctx, "alice", approval.ID, "approve", "decide-clean-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendRunEvent(ctx, "alice", "run_clean_1", "control_task", `{"task_id":"task_clean_1"}`); err != nil {
		t.Fatal(err)
	}
	lifecycleFinish(t, s, "alice", "run_clean_1", "succeeded")
	if err := s.RecordControlLeaseRelease(ctx, ControlLeaseRelease{RunID: "run_clean_1", UserID: "alice",
		TaskID: "task_clean_1", WorkerID: "worker-1", Fence: 1, Status: "succeeded", State: "released"}); err != nil {
		t.Fatal(err)
	}
	lifecycleDelete(t, s, "alice", sessionID)

	// Cleaning must still work after the account was suspended: cleanup never
	// re-authorizes the owner.
	gate.setSuspended("alice", true)
	cleaned, err := s.CleanupDeletedSessions(ctx, 10)
	if err != nil || cleaned != 1 {
		t.Fatalf("clean terminal session: cleaned=%d err=%v", cleaned, err)
	}
	if _, err := s.GetSession(ctx, "alice", sessionID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session after cleanup = %v, want ErrNotFound", err)
	}
	if _, err := s.GetRun(ctx, "alice", "run_clean_1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("run after cleanup = %v, want ErrNotFound", err)
	}
	for _, table := range []string{"agent_receipts", "agent_approvals", "agent_approval_decisions", "agent_run_events", "agent_run_snapshots"} {
		if n := countRows(t, db, table); n != 0 {
			t.Fatalf("%s rows after cleanup = %d, want 0", table, n)
		}
	}
	// Re-running is idempotent: nothing left to clean and no second purge.
	if cleaned, err := s.CleanupDeletedSessions(ctx, 10); err != nil || cleaned != 0 {
		t.Fatalf("second cleanup: cleaned=%d err=%v", cleaned, err)
	}
	if n := occ.callCount("run_clean_1"); n != 1 {
		t.Fatalf("occupancy checked %d times for the purged run, want 1 (no re-purge)", n)
	}
}

func TestCleanupRetainsLiveRunAndUnresolvedReceiptIntent(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	s, db, _, _ := newLifecycleStore(t, now)

	// 1. A live (non-terminal) run keeps the session marker and all rows.
	liveSession, liveMessage := lifecycleSession(t, s, "alice", "live-1")
	lifecycleRun(t, s, "alice", liveSession, liveMessage, "run_live")
	lifecycleDelete(t, s, "alice", liveSession)
	if cleaned, err := s.CleanupDeletedSessions(ctx, 10); err != nil || cleaned != 0 {
		t.Fatalf("live run cleanup: cleaned=%d err=%v", cleaned, err)
	}
	sess, err := s.GetSession(ctx, "alice", liveSession)
	if err != nil || sess.DeletedAt == nil {
		t.Fatalf("live session marker lost: %+v %v", sess, err)
	}
	if _, err := s.GetRun(ctx, "alice", "run_live"); err != nil {
		t.Fatalf("live run dropped: %v", err)
	}
	lifecycleFinish(t, s, "alice", "run_live", "succeeded")
	if cleaned, err := s.CleanupDeletedSessions(ctx, 10); err != nil || cleaned != 1 {
		t.Fatalf("cleanup after run became terminal: cleaned=%d err=%v", cleaned, err)
	}
	if n := countRows(t, db, "agent_runs"); n != 0 {
		t.Fatalf("terminal run not purged: %d", n)
	}

	// 2. An unresolved receipt intent (for example provider_succeeded but the
	// result could not be persisted) blocks cleanup until it is reconciled.
	intentSession, intentMessage := lifecycleSession(t, s, "alice", "intent-1")
	lifecycleRun(t, s, "alice", intentSession, intentMessage, "run_intent")
	if _, _, err := s.BeginReceipt(ctx, Receipt{OperationKey: "op_intent", OwnerUserID: "alice", RunID: "run_intent",
		CallID: "call_1", ToolName: "critique.review.start", ToolVersion: 1, RequestDigest: "sha256:intent"}); err != nil {
		t.Fatal(err)
	}
	lifecycleFinish(t, s, "alice", "run_intent", "failed")
	lifecycleDelete(t, s, "alice", intentSession)
	if cleaned, err := s.CleanupDeletedSessions(ctx, 10); err != nil || cleaned != 0 {
		t.Fatalf("receipt intent cleanup: cleaned=%d err=%v", cleaned, err)
	}
	if got, err := s.GetReceipt(ctx, "alice", "op_intent"); err != nil || got.Status != "intent" {
		t.Fatalf("receipt intent evidence lost: %+v %v", got, err)
	}
	if sess, err := s.GetSession(ctx, "alice", intentSession); err != nil || sess.DeletedAt == nil {
		t.Fatalf("intent session marker lost: %+v %v", sess, err)
	}
	if _, err := s.GetRun(ctx, "alice", "run_intent"); err != nil {
		t.Fatalf("run with unresolved receipt dropped: %v", err)
	}
	// Reconciling the intent lets the next pass purge.
	if _, err := s.CompleteReceipt(ctx, "alice", "op_intent", `{"reconciled":true}`); err != nil {
		t.Fatal(err)
	}
	if cleaned, err := s.CleanupDeletedSessions(ctx, 10); err != nil || cleaned != 1 {
		t.Fatalf("cleanup after receipt reconcilation: cleaned=%d err=%v", cleaned, err)
	}
	if _, err := s.GetReceipt(ctx, "alice", "op_intent"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reconciled receipt after cleanup = %v, want ErrNotFound", err)
	}
}

func TestCleanupRetainsPendingApprovalUntilDecided(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	s, _, _, _ := newLifecycleStore(t, now)
	sessionID, messageID := lifecycleSession(t, s, "alice", "approval-1")
	lifecycleRun(t, s, "alice", sessionID, messageID, "run_approval")
	approval, err := s.CreateApproval(ctx, Approval{ID: "appr_pending", OwnerUserID: "alice", RunID: "run_approval",
		OperationID: "op_1", TargetKind: "drama", TargetID: "work_01", DefinitionID: "platform.agent",
		DefinitionVersion: 1, ToolName: "critique.review.start", ToolVersion: 1, CallDigest: "call-digest",
		BindingDigest: "binding-digest", ExpiresAt: now.Add(time.Hour)})
	if err != nil || approval.Status != "pending" {
		t.Fatalf("CreateApproval: %+v %v", approval, err)
	}
	// Canceling the run makes it terminal while the approval is still pending.
	lifecycleFinish(t, s, "alice", "run_approval", "canceled")
	lifecycleDelete(t, s, "alice", sessionID)

	if cleaned, err := s.CleanupDeletedSessions(ctx, 10); err != nil || cleaned != 0 {
		t.Fatalf("pending approval cleanup: cleaned=%d err=%v", cleaned, err)
	}
	if got, err := s.GetApproval(ctx, "alice", "appr_pending"); err != nil || got.Status != "pending" {
		t.Fatalf("pending approval evidence lost: %+v %v", got, err)
	}
	if sess, err := s.GetSession(ctx, "alice", sessionID); err != nil || sess.DeletedAt == nil {
		t.Fatalf("pending-approval session marker lost: %+v %v", sess, err)
	}

	// Once the owner decides, the evidence is resolved and the next pass purges.
	// (An expired/denied/approved approval no longer blocks; a still-pending
	// one is the unresolved case.)
	if _, err := s.DecideApproval(ctx, "alice", "appr_pending", "deny", "deny-1"); err != nil {
		t.Fatal(err)
	}
	if cleaned, err := s.CleanupDeletedSessions(ctx, 10); err != nil || cleaned != 1 {
		t.Fatalf("cleanup after decision: cleaned=%d err=%v", cleaned, err)
	}
	if _, err := s.GetApproval(ctx, "alice", "appr_pending"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("decided approval after cleanup = %v, want ErrNotFound", err)
	}
}

func TestCleanupRetainsUnconvergedControlLeaseRelease(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	s, _, _, _ := newLifecycleStore(t, now)

	cases := []struct {
		name    string
		trace   *ControlLeaseRelease
		wantRun bool
	}{
		{name: "bound without release trace", trace: nil, wantRun: true},
		{name: "pending release", trace: &ControlLeaseRelease{RunID: "run_ctl", UserID: "alice", TaskID: "task_ctl",
			WorkerID: "worker-1", Fence: 1, Status: "succeeded", State: "pending", LastCode: "finish_failed"}, wantRun: true},
		{name: "abandoned release", trace: &ControlLeaseRelease{RunID: "run_ctl", UserID: "alice", TaskID: "task_ctl",
			WorkerID: "worker-1", Fence: 1, Status: "succeeded", State: "abandoned", LastCode: "finish_failed"}, wantRun: true},
		{name: "released trace for another task", trace: &ControlLeaseRelease{RunID: "run_ctl", UserID: "alice", TaskID: "task_other",
			WorkerID: "worker-1", Fence: 1, Status: "succeeded", State: "released"}, wantRun: true},
		{name: "released release", trace: &ControlLeaseRelease{RunID: "run_ctl", UserID: "alice", TaskID: "task_ctl",
			WorkerID: "worker-1", Fence: 1, Status: "succeeded", State: "released"}, wantRun: false},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			key := fmt.Sprintf("ctl-%d", i)
			sessionID, messageID := lifecycleSession(t, s, "alice", key)
			runID := fmt.Sprintf("run_ctl_%d", i)
			lifecycleRun(t, s, "alice", sessionID, messageID, runID)
			if _, err := s.AppendRunEvent(ctx, "alice", runID, "control_task", fmt.Sprintf(`{"task_id":"task_ctl"}`)); err != nil {
				t.Fatal(err)
			}
			// The release trace is only valid for a terminal Run.
			lifecycleFinish(t, s, "alice", runID, "succeeded")
			if tc.trace != nil {
				rec := *tc.trace
				rec.RunID = runID
				if err := s.RecordControlLeaseRelease(ctx, rec); err != nil {
					t.Fatal(err)
				}
			}
			lifecycleDelete(t, s, "alice", sessionID)
			cleaned, err := s.CleanupDeletedSessions(ctx, 10)
			if err != nil {
				t.Fatalf("cleanup: %v", err)
			}
			_, runErr := s.GetRun(ctx, "alice", runID)
			if tc.wantRun {
				if cleaned != 0 || runErr != nil {
					t.Fatalf("retained case cleaned=%d runErr=%v, want retained", cleaned, runErr)
				}
				if _, err := s.GetSession(ctx, "alice", sessionID); err != nil {
					t.Fatalf("session marker lost: %v", err)
				}
			} else {
				if cleaned != 1 || !errors.Is(runErr, ErrNotFound) {
					t.Fatalf("released case cleaned=%d runErr=%v", cleaned, runErr)
				}
				if _, err := s.GetSession(ctx, "alice", sessionID); !errors.Is(err, ErrNotFound) {
					t.Fatalf("session after purge = %v, want ErrNotFound", err)
				}
			}
		})
	}
}

func TestCleanupRetainsWhenTaskOccupancyIsBusyOrUnknownAndRetries(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	s, db, _, occ := newLifecycleStore(t, now)

	// Two soft-deleted sessions: A is older, B is newer. A's Task occupancy is
	// unknown; the pass must report the error, keep A's marker, and still clean B.
	sessionA, messageA := lifecycleSession(t, s, "alice", "occ-a")
	lifecycleRun(t, s, "alice", sessionA, messageA, "run_occ_a")
	lifecycleFinish(t, s, "alice", "run_occ_a", "succeeded")
	lifecycleDelete(t, s, "alice", sessionA)

	sessionB, messageB := lifecycleSession(t, s, "alice", "occ-b")
	lifecycleRun(t, s, "alice", sessionB, messageB, "run_occ_b")
	lifecycleFinish(t, s, "alice", "run_occ_b", "succeeded")
	lifecycleDelete(t, s, "alice", sessionB)

	occ.setErr("run_occ_a", errors.New("task store unavailable"))
	cleaned, err := s.CleanupDeletedSessions(ctx, 10)
	if err == nil || cleaned != 1 {
		t.Fatalf("partial failure pass: cleaned=%d err=%v, want 1 and an error", cleaned, err)
	}
	// A keeps its marker and run; B is gone.
	if _, err := s.GetSession(ctx, "alice", sessionA); err != nil {
		t.Fatalf("A session lost after failed occupancy: %v", err)
	}
	if _, err := s.GetRun(ctx, "alice", "run_occ_a"); err != nil {
		t.Fatalf("A run lost after failed occupancy: %v", err)
	}
	if _, err := s.GetSession(ctx, "alice", sessionB); !errors.Is(err, ErrNotFound) {
		t.Fatalf("B session after cleanup = %v, want ErrNotFound", err)
	}

	// An unknown occupancy is never treated as clear: retrying with the error
	// still present keeps A and returns the error again.
	if cleaned, err := s.CleanupDeletedSessions(ctx, 10); err == nil || cleaned != 0 {
		t.Fatalf("retry with unknown occupancy: cleaned=%d err=%v", cleaned, err)
	}
	// Once occupancy is known clear, the same durable marker is cleaned. This is
	// the restart/rescan path: no in-memory progress was needed.
	occ.setErr("run_occ_a", nil)
	if cleaned, err := s.CleanupDeletedSessions(ctx, 10); err != nil || cleaned != 1 {
		t.Fatalf("retry after occupancy recovered: cleaned=%d err=%v", cleaned, err)
	}
	if _, err := s.GetRun(ctx, "alice", "run_occ_a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("A run after recovered cleanup = %v, want ErrNotFound", err)
	}
	if n := countRows(t, db, "agent_runs"); n != 0 {
		t.Fatalf("runs left after cleanup = %d", n)
	}

	// A busy Task (for example an in-flight control lease or model-step) also
	// retains the marker; clearing it lets a later pass purge.
	sessionC, messageC := lifecycleSession(t, s, "alice", "occ-c")
	lifecycleRun(t, s, "alice", sessionC, messageC, "run_occ_c")
	lifecycleFinish(t, s, "alice", "run_occ_c", "succeeded")
	lifecycleDelete(t, s, "alice", sessionC)
	occ.setBusy("run_occ_c", true)
	if cleaned, err := s.CleanupDeletedSessions(ctx, 10); err != nil || cleaned != 0 {
		t.Fatalf("busy occupancy cleanup: cleaned=%d err=%v", cleaned, err)
	}
	if _, err := s.GetRun(ctx, "alice", "run_occ_c"); err != nil {
		t.Fatalf("busy run dropped: %v", err)
	}
	occ.setBusy("run_occ_c", false)
	if cleaned, err := s.CleanupDeletedSessions(ctx, 10); err != nil || cleaned != 1 {
		t.Fatalf("cleanup after occupancy cleared: cleaned=%d err=%v", cleaned, err)
	}
}

// TestCleanupScansPastRetainedRowsAndHonorsLimit pins keyset pagination: a
// permanently retained older row must not hide a newer clean session from the
// limited pass, and a limited pass stops after the requested clean count.
func TestCleanupScansPastRetainedRowsAndHonorsLimit(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	s, db, _, _ := newLifecycleStore(t, now)

	for i := 0; i < 3; i++ {
		sessionID, messageID := lifecycleSession(t, s, "alice", fmt.Sprintf("retained-%d", i))
		runID := fmt.Sprintf("run_retained_%d", i)
		lifecycleRun(t, s, "alice", sessionID, messageID, runID)
		if _, _, err := s.BeginReceipt(ctx, Receipt{OperationKey: "op_ret_" + runID, OwnerUserID: "alice", RunID: runID,
			CallID: "call_1", ToolName: "t", ToolVersion: 1, RequestDigest: "sha256:x"}); err != nil {
			t.Fatal(err)
		}
		lifecycleFinish(t, s, "alice", runID, "failed")
		lifecycleDelete(t, s, "alice", sessionID)
	}
	cleanSession, cleanMessage := lifecycleSession(t, s, "alice", "newer-clean")
	lifecycleRun(t, s, "alice", cleanSession, cleanMessage, "run_newer_clean")
	lifecycleFinish(t, s, "alice", "run_newer_clean", "succeeded")
	lifecycleDelete(t, s, "alice", cleanSession)

	cleaned, err := s.CleanupDeletedSessions(ctx, 1)
	if err != nil || cleaned != 1 {
		t.Fatalf("limited cleanup past retained rows: cleaned=%d err=%v", cleaned, err)
	}
	if _, err := s.GetSession(ctx, "alice", cleanSession); !errors.Is(err, ErrNotFound) {
		t.Fatalf("newer clean session not purged: %v", err)
	}
	if n := countRows(t, db, "agent_sessions"); n != 3 {
		t.Fatalf("retained sessions = %d, want 3", n)
	}
	if n := countRows(t, db, "agent_receipts"); n != 3 {
		t.Fatalf("retained receipt intents = %d, want 3", n)
	}
}
