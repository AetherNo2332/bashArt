package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"bashart/backend/capability/task/api"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

type sqliteTestReserve struct {
	next int
}

func (r *sqliteTestReserve) Reserve(_ context.Context, _ *sql.Tx, req ReserveRequest) (string, error) {
	r.next++
	return "order-" + req.IdempotencyKey + "-" + string(rune('0'+r.next)), nil
}

func newSQLiteStore(t *testing.T) (*S, *sql.DB, time.Time) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "task.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	seq := 0
	s, err := New(Deps{
		DB: db, Dialect: SQLite,
		Now: func() time.Time { return now },
		NewID: func() (string, error) {
			seq++
			return "id-" + string(rune('a'+seq)), nil
		},
		Reserve: &sqliteTestReserve{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, db, now
}

func sqliteDraft(taskID string, now time.Time, prompt string) api.Draft {
	return api.Draft{
		TaskID:    taskID,
		Principal: api.Principal{UserID: "user-1", OwnerKind: "user", Actor: "user", Capabilities: []string{"write"}},
		Submission: api.Submission{
			Target: api.Target{Kind: "workbench", ID: "user-1"}, ConsumerKind: "workbench",
			IdempotencyKey: "key-1", Intent: api.Intent{Capability: "image", Model: "image-logical", Prompt: prompt},
		},
		Prepared: api.Prepared{TaskType: "canvas_image", Capability: "image", Operation: "text_to_image",
			LogicalModelID: "model-1", LogicalModelRevisionID: "rev-1", RouteID: "route-1",
			ChannelModelID: "cm-1", ChannelID: "channel-1", Model: "mock-image",
			Protocol: "image.openai", InputJSON: `{"prompt":"` + prompt + `"}`, PlanJSON: `{}`,
			ChargeMicrocredits: 1000, MultiplierBPS: 10000},
		Grant:   api.Grant{ID: "grant-1", ExpiresAt: now.Add(time.Hour)},
		KeyHash: "keyhash-1", Fingerprint: "fp-1", Now: now,
	}
}

func TestSQLite_SubmitReplayConflictAndClaimFence(t *testing.T) {
	ctx := context.Background()
	s, db, now := newSQLiteStore(t)
	draft := sqliteDraft("task-1", now, "a cat")
	handle, replayed, err := s.Submit(ctx, draft)
	if err != nil || replayed || handle.TaskID != "task-1" || handle.OrderID == "" {
		t.Fatalf("submit = %+v replayed=%v err=%v", handle, replayed, err)
	}
	if n := countRows(t, db, "tasks"); n != 1 {
		t.Fatalf("tasks = %d", n)
	}
	if n := countRows(t, db, "task_control_bindings"); n != 1 {
		t.Fatalf("bindings = %d", n)
	}
	if n := countRows(t, db, "task_idempotency"); n != 1 {
		t.Fatalf("idempotency = %d", n)
	}
	again, ok, err := s.CheckIdempotency(ctx, draft.KeyHash, draft.Fingerprint)
	if err != nil || !ok || again.TaskID != "task-1" {
		t.Fatalf("check replay = %+v ok=%v err=%v", again, ok, err)
	}
	if _, _, err := s.CheckIdempotency(ctx, draft.KeyHash, "different"); !errorsIs(err, api.ErrFingerprintMismatch) {
		t.Fatalf("mismatch err = %v", err)
	}
	replayDraft := draft
	replayDraft.TaskID = "task-other"
	replayedHandle, replayed, err := s.Submit(ctx, replayDraft)
	if err != nil || !replayed || replayedHandle.TaskID != "task-1" {
		t.Fatalf("submit replay = %+v replayed=%v err=%v", replayedHandle, replayed, err)
	}

	snap, err := s.ReadTask(ctx, "task-1")
	if err != nil || snap.Execution.Status != "queued" || snap.Billing.OrderID != handle.OrderID {
		t.Fatalf("read task = %+v err=%v", snap, err)
	}

	claim, ok, err := s.ClaimNext(ctx, "worker-1", now, time.Minute)
	if err != nil || !ok || claim.Lease.Epoch != 2 || claim.Task.LeaseOwner != "worker-1" {
		t.Fatalf("claim = %+v ok=%v err=%v", claim, ok, err)
	}
	if _, ok, err := s.ClaimNext(ctx, "worker-2", now, time.Minute); err != nil || ok {
		t.Fatalf("second claim before expiry: ok=%v err=%v", ok, err)
	}
	loaded, err := s.LoadExecution(ctx, "task-1")
	if err != nil || loaded.BindingEpoch != 2 || loaded.TaskEpoch != 2 || loaded.ProviderRequestID != "" {
		t.Fatalf("loaded execution = %+v err=%v", loaded, err)
	}
	if err := s.MarkAccepted(ctx, "task-1", "worker-1", "provider-1", 2, now); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, _, err := s.LoadRetry(ctx, "user-1", "task-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishTask(ctx, "task-1", "worker-1", 2, api.Completion{Status: "failed", Error: "upstream down"}, now); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishTask(ctx, "task-1", "worker-1", 2, api.Completion{Status: "failed"}, now); !errorsIs(err, api.ErrLeaseLost) {
		t.Fatalf("finish after terminal err = %v", err)
	}
	status, restored, found, err := s.TaskFactForOrder(ctx, handle.OrderID)
	if err != nil || !found || status != "failed" || restored {
		t.Fatalf("fact = %q restored=%v found=%v err=%v", status, restored, found, err)
	}
}

func TestSQLite_FenceFailureReleasesLeaseAndRetryCapIsFailClosed(t *testing.T) {
	ctx := context.Background()
	s, db, now := newSQLiteStore(t)
	draft := sqliteDraft("task-2", now, "a dog")
	if _, _, err := s.Submit(ctx, draft); err != nil {
		t.Fatal(err)
	}
	claim, ok, err := s.ClaimNext(ctx, "worker-1", now, time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim ok=%v err=%v", ok, err)
	}
	// Simulate a corrupted authority binding; the task epoch is bumped by
	// ReleaseLease, so the stale claim can never be reused.
	if _, err := db.ExecContext(ctx, `UPDATE task_control_bindings SET epoch = epoch + 9 WHERE task_id = ?`, claim.Task.TaskID); err != nil {
		t.Fatal(err)
	}
	loaded, _ := s.LoadExecution(ctx, claim.Task.TaskID)
	if loaded.BindingEpoch == loaded.TaskEpoch {
		t.Fatal("test setup did not break the binding epoch")
	}
	if err := s.ReleaseLease(ctx, "task-2", "worker-1", now); err != nil {
		t.Fatal(err)
	}
	after, err := s.LoadExecution(ctx, "task-2")
	if err != nil || after.Status != "queued" || after.LeaseOwner != "" || !after.LeaseExpiresAt.IsZero() {
		t.Fatalf("after release = %+v err=%v", after, err)
	}
	if after.BindingEpoch != after.TaskEpoch {
		t.Fatalf("binding epoch = %d task epoch = %d", after.BindingEpoch, after.TaskEpoch)
	}

	if _, _, _, _, found, err := s.LoadRetry(ctx, "user-1", "missing"); err != nil || found {
		t.Fatalf("missing retry found=%v err=%v", found, err)
	}
	max, set, recovered, orderID, found, err := s.LoadRetry(ctx, "user-1", "task-2")
	if err != nil || !found || !set || max != 1000 || recovered || orderID == "" {
		t.Fatalf("retry evidence max=%d set=%v recovered=%v order=%q found=%v err=%v", max, set, recovered, orderID, found, err)
	}
}

func errorsIs(err, target error) bool {
	for err != nil {
		if err == target {
			return true
		}
		type unwrapper interface{ Unwrap() error }
		u, ok := err.(unwrapper)
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

func countRows(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
