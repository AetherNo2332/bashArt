package store

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/task/api"
	"bashart/backend/foundation/tx"
)

// pendingTaskMigration00080 mirrors the exact DDL returned for
// backend/migrations/00081_task.sql so real SQLite tests exercise requeue and
// attempts before the integrator commits the migration file.
const pendingTaskMigration00080 = `
CREATE TABLE IF NOT EXISTS task_attempts (
  attempt_id     TEXT PRIMARY KEY,
  task_id        TEXT NOT NULL,
  attempt_no     INTEGER NOT NULL,
  worker_id      TEXT NOT NULL DEFAULT '',
  lease_epoch    BIGINT NOT NULL DEFAULT 0,
  status         TEXT NOT NULL,
  error_code     TEXT NOT NULL DEFAULT '',
  error_message  TEXT NOT NULL DEFAULT '',
  started_at     TEXT NOT NULL DEFAULT '',
  finished_at    TEXT NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_task_attempts_task_no
  ON task_attempts (task_id, attempt_no);
CREATE INDEX IF NOT EXISTS idx_task_attempts_task_status
  ON task_attempts (task_id, status);

CREATE TABLE IF NOT EXISTS task_retry_requests (
  request_id       TEXT PRIMARY KEY,
  task_id          TEXT NOT NULL,
  idempotency_key  TEXT NOT NULL,
  actor_user_id    TEXT NOT NULL,
  reason           TEXT NOT NULL DEFAULT '',
  attempt_no       INTEGER NOT NULL,
  lease_epoch      BIGINT NOT NULL,
  created_at       TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_task_retry_requests_task_key
  ON task_retry_requests (task_id, idempotency_key);
CREATE INDEX IF NOT EXISTS idx_task_retry_requests_task_created
  ON task_retry_requests (task_id, created_at);
`

func newRequeueSQLite(t *testing.T) (*S, *sql.DB, *testClock) {
	t.Helper()
	s, db, clock := newControlSQLite(t)
	if _, err := db.ExecContext(context.Background(), pendingTaskMigration00080); err != nil {
		t.Fatalf("apply pending 00080 DDL: %v", err)
	}
	return s, db, clock
}

func TestSQLite_RequeueFailedTaskBumpsEpochRecordsAttemptAndRejectsStaleLease(t *testing.T) {
	ctx := context.Background()
	s, db, clock := newRequeueSQLite(t)
	base := clock.now
	mustInsertControl(t, s, controlDraft("rq-1", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))

	claim, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", base, time.Minute)
	if err != nil || !ok || claim.Lease.Epoch != 2 {
		t.Fatalf("claim = %+v ok=%v err=%v", claim, ok, err)
	}
	if err := s.MarkAccepted(ctx, "rq-1", "worker-1", "prov-1", 2, base.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishTask(ctx, "rq-1", "worker-1", 2, api.Completion{
		Status: "failed", Error: "upstream timeout",
	}, base.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}

	requeueAt := base.Add(5 * time.Second)
	res, err := s.RequeueTask(ctx, api.RequeueDraft{
		TaskID: "rq-1", UserID: "user-1", IdempotencyKey: "req-1",
		ActorUserID: "user-1", Reason: "retry after timeout", Now: requeueAt,
	})
	if err != nil {
		t.Fatalf("requeue: %v", err)
	}
	if res != (api.RequeueResult{TaskID: "rq-1", Status: "queued", AttemptNo: 2, LeaseEpoch: 3, Replayed: false}) {
		t.Fatalf("requeue result = %+v", res)
	}

	exec, err := s.LoadExecution(ctx, "rq-1")
	if err != nil {
		t.Fatal(err)
	}
	if exec.Status != "queued" || exec.Stage != "requeued" || exec.TaskEpoch != 3 || exec.BindingEpoch != 3 ||
		exec.LeaseOwner != "" || !exec.LeaseExpiresAt.IsZero() || exec.ProviderRequestID != "" ||
		exec.ProviderCancelStatus != "" || !exec.CancelRequestedAt.IsZero() || exec.Attempts != 1 {
		t.Fatalf("execution after requeue = %+v", exec)
	}
	snap, err := s.ReadTask(ctx, "rq-1")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Execution.Status != "queued" || snap.Execution.Error != "" || snap.Execution.DeliveryState != "" ||
		!snap.CompletedAt.IsZero() || snap.Execution.Progress != 0 {
		t.Fatalf("snapshot after requeue = %+v", snap)
	}

	// Stale lease from attempt 1 (epoch 2) is rejected by every fenced write.
	if _, err := s.RenewLease(ctx, "rq-1", "worker-1", 2, requeueAt, time.Minute); !errors.Is(err, api.ErrLeaseLost) {
		t.Fatalf("stale renew err = %v, want ErrLeaseLost", err)
	}
	if err := s.MarkAccepted(ctx, "rq-1", "worker-1", "prov-stale", 2, requeueAt); !errors.Is(err, api.ErrLeaseLost) {
		t.Fatalf("stale mark accepted err = %v, want ErrLeaseLost", err)
	}
	if err := s.FinishTask(ctx, "rq-1", "worker-1", 2, api.Completion{Status: "succeeded"}, requeueAt); !errors.Is(err, api.ErrLeaseLost) {
		t.Fatalf("stale finish err = %v, want ErrLeaseLost", err)
	}

	// Durable attempt and retry request rows were written: attempt 1 records the
	// failed execution and attempt 2 is pre-inserted as queued for the requeue.
	attempts, err := s.ListAttempts(ctx, "rq-1")
	if err != nil || len(attempts) != 2 {
		t.Fatalf("attempts = %+v err=%v", attempts, err)
	}
	if attempts[0].TaskID != "rq-1" || attempts[0].AttemptNo != 1 || attempts[0].LeaseEpoch != 2 ||
		attempts[0].Status != "failed" || attempts[0].WorkerID != "worker-1" ||
		attempts[0].ErrorMessage != "upstream timeout" || attempts[0].StartedAt.IsZero() || attempts[0].FinishedAt.IsZero() {
		t.Fatalf("attempt[0] = %+v", attempts[0])
	}
	if attempts[1].TaskID != "rq-1" || attempts[1].AttemptNo != 2 || attempts[1].LeaseEpoch != 3 ||
		attempts[1].Status != "queued" || attempts[1].WorkerID != "" ||
		!attempts[1].StartedAt.IsZero() || !attempts[1].FinishedAt.IsZero() {
		t.Fatalf("attempt[1] = %+v", attempts[1])
	}
	queuedAttemptID := attempts[1].AttemptID
	if n := countRows(t, db, "task_retry_requests"); n != 1 {
		t.Fatalf("task_retry_requests = %d, want 1", n)
	}

	// Requeued task is claimable again (proving binding epoch stayed aligned).
	reclaim, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-2", requeueAt.Add(time.Second), time.Minute)
	if err != nil || !ok || reclaim.Task.TaskID != "rq-1" || reclaim.Lease.Epoch != 4 || reclaim.Task.Attempts != 2 {
		t.Fatalf("reclaim = %+v ok=%v err=%v", reclaim, ok, err)
	}

	// Idempotent replay after reclaim returns the stored result with Replayed=true
	// without bumping epoch or inserting a second attempt.
	replay, err := s.RequeueTask(ctx, api.RequeueDraft{
		TaskID: "rq-1", UserID: "user-1", IdempotencyKey: "req-1", ActorUserID: "user-1", Now: requeueAt.Add(2 * time.Second),
	})
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if replay != (api.RequeueResult{TaskID: "rq-1", Status: "queued", AttemptNo: 2, LeaseEpoch: 3, Replayed: true}) {
		t.Fatalf("replay result = %+v", replay)
	}
	execAfterReplay, _ := s.LoadExecution(ctx, "rq-1")
	if execAfterReplay.TaskEpoch != 4 || execAfterReplay.Status != "running" {
		t.Fatalf("replay mutated live task: %+v", execAfterReplay)
	}
	if n := countRows(t, db, "task_attempts"); n != 2 {
		t.Fatalf("task_attempts after replay = %d, want 2", n)
	}
	attemptsAfterReclaim, err := s.ListAttempts(ctx, "rq-1")
	if err != nil || len(attemptsAfterReclaim) != 2 ||
		attemptsAfterReclaim[1].AttemptID != queuedAttemptID ||
		attemptsAfterReclaim[1].Status != "running" ||
		attemptsAfterReclaim[1].WorkerID != "worker-2" ||
		attemptsAfterReclaim[1].LeaseEpoch != 4 {
		t.Fatalf("attempts after reclaim = %+v err=%v", attemptsAfterReclaim, err)
	}
	if n := countRows(t, db, "task_retry_requests"); n != 1 {
		t.Fatalf("task_retry_requests after replay = %d, want 1", n)
	}

	// Second failure + second requeue advances attempt_no to 3.
	if err := s.FinishTask(ctx, "rq-1", "worker-2", 4, api.Completion{Status: "failed", Error: "boom 2"},
		requeueAt.Add(3*time.Second)); err != nil {
		t.Fatal(err)
	}
	res2, err := s.RequeueTask(ctx, api.RequeueDraft{
		TaskID: "rq-1", UserID: "user-1", IdempotencyKey: "req-2", ActorUserID: "user-1", Now: requeueAt.Add(4 * time.Second),
	})
	if err != nil || res2.AttemptNo != 3 || res2.LeaseEpoch != 5 || res2.Replayed {
		t.Fatalf("second requeue = %+v err=%v", res2, err)
	}
	attempts, err = s.ListAttempts(ctx, "rq-1")
	if err != nil || len(attempts) != 3 ||
		attempts[0].AttemptNo != 1 || attempts[0].Status != "failed" ||
		attempts[1].AttemptNo != 2 || attempts[1].Status != "failed" ||
		attempts[2].AttemptNo != 3 || attempts[2].Status != "queued" {
		t.Fatalf("attempts after second requeue = %+v err=%v", attempts, err)
	}
}

func TestSQLite_RequeueCanceledTaskClearsCancelFieldsAndRefusesActiveOrForeign(t *testing.T) {
	ctx := context.Background()
	s, db, clock := newRequeueSQLite(t)
	base := clock.now
	mustInsertControl(t, s, controlDraft("rq-cancel", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))
	if changed, err := s.FinishCanceled(ctx, "rq-cancel", 1, "queued", "user-1", "stop", base); err != nil || !changed {
		t.Fatalf("cancel changed=%v err=%v", changed, err)
	}
	res, err := s.RequeueTask(ctx, api.RequeueDraft{
		TaskID: "rq-cancel", UserID: "user-1", IdempotencyKey: "c-1", Now: base.Add(time.Second),
	})
	if err != nil || res.AttemptNo != 1 || res.LeaseEpoch != 3 || res.Status != "queued" || res.Replayed {
		t.Fatalf("canceled requeue = %+v err=%v", res, err)
	}
	exec, err := s.LoadExecution(ctx, "rq-cancel")
	if err != nil || !exec.CancelRequestedAt.IsZero() || exec.CancelReason != "" || exec.Status != "queued" {
		t.Fatalf("execution after canceled requeue = %+v err=%v", exec, err)
	}

	// Refuse queued task.
	if _, err := s.RequeueTask(ctx, api.RequeueDraft{
		TaskID: "rq-cancel", UserID: "user-1", IdempotencyKey: "c-queued", Now: base.Add(2 * time.Second),
	}); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("queued requeue err = %v, want ErrConflict", err)
	}
	// Refuse running task.
	claim, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", base.Add(2*time.Second), time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim ok=%v err=%v", ok, err)
	}
	if _, err := s.RequeueTask(ctx, api.RequeueDraft{
		TaskID: "rq-cancel", UserID: "user-1", IdempotencyKey: "c-running", Now: base.Add(3 * time.Second),
	}); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("running requeue err = %v, want ErrConflict", err)
	}
	// Refuse succeeded task.
	if err := s.FinishTask(ctx, "rq-cancel", "worker-1", claim.Lease.Epoch,
		api.Completion{Status: "succeeded"}, base.Add(4*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RequeueTask(ctx, api.RequeueDraft{
		TaskID: "rq-cancel", UserID: "user-1", IdempotencyKey: "c-succeeded", Now: base.Add(5 * time.Second),
	}); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("succeeded requeue err = %v, want ErrConflict", err)
	}
	// Refuse non-owner and mismatched actor.
	if _, err := s.RequeueTask(ctx, api.RequeueDraft{
		TaskID: "rq-cancel", UserID: "user-2", IdempotencyKey: "c-foreign", Now: base.Add(5 * time.Second),
	}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign requeue err = %v, want ErrNotFound", err)
	}
	if _, err := s.RequeueTask(ctx, api.RequeueDraft{
		TaskID: "rq-cancel", UserID: "user-1", ActorUserID: "user-2", IdempotencyKey: "c-actor", Now: base.Add(5 * time.Second),
	}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("mismatched actor err = %v, want ErrDenied", err)
	}
	if n := countRows(t, db, "task_retry_requests"); n != 1 {
		t.Fatalf("retry requests = %d, want 1", n)
	}
}

func TestSQLite_RequeueTxRollsBackWithCallerAndConcurrentReplayResolvesOnce(t *testing.T) {
	ctx := context.Background()
	s, db, clock := newRequeueSQLite(t)
	base := clock.now
	mustInsertControl(t, s, controlDraft("rq-tx", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))
	claim, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", base, time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim ok=%v err=%v", ok, err)
	}
	if err := s.FinishTask(ctx, "rq-tx", "worker-1", claim.Lease.Epoch,
		api.Completion{Status: "failed", Error: "err"}, base.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	if _, err := s.RequeueTx(ctx, nil, api.RequeueDraft{
		TaskID: "rq-tx", UserID: "user-1", IdempotencyKey: "nil-tx", Now: base.Add(2 * time.Second),
	}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("nil tx err = %v, want ErrInvalid", err)
	}

	abort := errors.New("billing prepare aborted")
	err = s.db.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := s.RequeueTx(ctx, txn, api.RequeueDraft{
			TaskID: "rq-tx", UserID: "user-1", IdempotencyKey: "tx-rollback", Now: base.Add(2 * time.Second),
		}); err != nil {
			return err
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatalf("rollback err = %v, want abort", err)
	}
	exec, _ := s.LoadExecution(ctx, "rq-tx")
	if exec.Status != "failed" || exec.TaskEpoch != claim.Lease.Epoch || exec.BindingEpoch != claim.Lease.Epoch {
		t.Fatalf("rollback leaked task state: %+v", exec)
	}
	if n := countRows(t, db, "task_retry_requests"); n != 0 {
		t.Fatalf("rollback leaked retry request: %d", n)
	}
	if n := countRows(t, db, "task_attempts"); n != 1 {
		t.Fatalf("rollback leaked attempt (expected only failed attempt 1): %d", n)
	}

	// Concurrent requeues with the same idempotency key produce exactly one
	// transition and one replay with identical attempt_no and lease_epoch.
	start := make(chan struct{})
	results := make([]api.RequeueResult, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			results[idx], errs[idx] = s.RequeueTask(ctx, api.RequeueDraft{
				TaskID: "rq-tx", UserID: "user-1", IdempotencyKey: "tx-race", Now: base.Add(3 * time.Second),
			})
		}(i)
	}
	close(start)
	wg.Wait()
	if errs[0] != nil || errs[1] != nil {
		t.Fatalf("concurrent errs = %v", errs)
	}
	if results[0].Replayed == results[1].Replayed {
		t.Fatalf("expected exactly one replay, got %+v", results)
	}
	if results[0].AttemptNo != results[1].AttemptNo || results[0].LeaseEpoch != results[1].LeaseEpoch {
		t.Fatalf("concurrent results disagreed: %+v", results)
	}
	if n := countRows(t, db, "task_retry_requests"); n != 1 {
		t.Fatalf("retry requests after race = %d, want 1", n)
	}
	if n := countRows(t, db, "task_attempts"); n != 2 {
		t.Fatalf("attempts after race = %d, want 2", n)
	}
}
