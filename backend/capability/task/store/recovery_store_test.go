package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/task/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
)

func seedFailedTask(ctx context.Context, s *S, now time.Time) {
	draft := sqliteDraft("task-1", "order-1", now, "a cat")
	if err := insertSubmitted(ctx, s, draft); err != nil {
		panic(err)
	}
	if _, _, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", now, time.Minute); err != nil {
		panic(err)
	}
	if err := s.FinishTask(ctx, "task-1", "worker-1", 2, api.Completion{Status: "failed", Error: "upstream down"}, now); err != nil {
		panic(err)
	}
}

func seedCanceledTask(ctx context.Context, s *S, now time.Time) {
	draft := sqliteDraft("task-1", "order-1", now, "a cat")
	if err := insertSubmitted(ctx, s, draft); err != nil {
		panic(err)
	}
	if _, _, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", now, time.Minute); err != nil {
		panic(err)
	}
	if err := s.FinishTask(ctx, "task-1", "worker-1", 2, api.Completion{Status: "canceled", Error: "owner canceled"}, now); err != nil {
		panic(err)
	}
}

func TestSQLite_RecoveryRequestPersistence(t *testing.T) {
	ctx := context.Background()
	s, db, now := newSQLiteStore(t)
	seedFailedTask(ctx, s, now)

	rec := api.RecoveryRecord{
		ID: "rec-1", IdempotencyKey: "k-1", KeyHash: "hash-1", Fingerprint: "fp-1",
		TaskID: "task-1", Actor: "admin-1", Decision: "waive", Reason: "recover",
		Status: "pending", CreatedAt: now, UpdatedAt: now,
	}
	conflict, err := s.InsertRecoveryPending(ctx, rec)
	if err != nil || conflict {
		t.Fatalf("insert conflict=%v err=%v", conflict, err)
	}
	if n := countRows(t, db, "task_recovery_requests"); n != 1 {
		t.Fatalf("recovery rows = %d", n)
	}
	// A repeated key hash is reported as conflict, never a second row.
	conflict, err = s.InsertRecoveryPending(ctx, rec)
	if err != nil || !conflict {
		t.Fatalf("repeated insert conflict=%v err=%v", conflict, err)
	}
	if n := countRows(t, db, "task_recovery_requests"); n != 1 {
		t.Fatalf("recovery rows after duplicate = %d", n)
	}

	loaded, found, err := s.LoadRecoveryRequest(ctx, "hash-1")
	if err != nil || !found {
		t.Fatalf("load found=%v err=%v", found, err)
	}
	if loaded.ID != "rec-1" || loaded.Decision != "waive" || loaded.Reason != "recover" || loaded.Status != "pending" {
		t.Fatalf("loaded=%+v", loaded)
	}

	if err := s.MarkRecoveryRecovered(ctx, "hash-1", `{"task_id":"task-1","status":"recovered"}`, now); err != nil {
		t.Fatal(err)
	}
	loaded, found, err = s.LoadRecoveryRequest(ctx, "hash-1")
	if err != nil || !found || loaded.Status != "recovered" || len(loaded.ResultJSON) == 0 {
		t.Fatalf("after recovered loaded=%+v found=%v err=%v", loaded, found, err)
	}

	if err := s.MarkRecoveryFailed(ctx, "hash-1", "billing failed", now); err != nil {
		t.Fatal(err)
	}
	loaded, _, _ = s.LoadRecoveryRequest(ctx, "hash-1")
	if loaded.Status != "failed" {
		t.Fatalf("status after failed = %q", loaded.Status)
	}
}

func TestSQLite_RequeueForRecoveryMovesFailedTaskToQueued(t *testing.T) {
	ctx := context.Background()
	s, _, now := newSQLiteStore(t)
	seedFailedTask(ctx, s, now)

	hookCalled := false
	moved, err := s.RequeueForRecovery(ctx, "task-1", "admin-1", now, func(txn tx.Tx) error {
		hookCalled = true
		return nil
	})
	if err != nil || !moved {
		t.Fatalf("moved=%v err=%v", moved, err)
	}
	if !hookCalled {
		t.Fatal("audit hook was not called inside the requeue transaction")
	}
	snap, err := s.ReadTask(ctx, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Execution.Status != "queued" || snap.Execution.Stage != "recovery" || snap.Execution.Error != "" {
		t.Fatalf("snapshot=%+v", snap.Execution)
	}
	loaded, err := s.LoadExecution(ctx, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.BindingEpoch != loaded.TaskEpoch || loaded.LeaseOwner != "" {
		t.Fatalf("epoch/lease = %d/%d owner=%q", loaded.BindingEpoch, loaded.TaskEpoch, loaded.LeaseOwner)
	}
}

func TestSQLite_CompleteRecoveredSealsFailedTaskWithResource(t *testing.T) {
	ctx := context.Background()
	s, _, now := newSQLiteStore(t)
	seedFailedTask(ctx, s, now)

	hookCalled := false
	moved, err := s.CompleteRecovered(ctx, "task-1", "admin-1", api.TaskResource{ID: "asset-1", Kind: "video"}, now, func(txn tx.Tx) error {
		hookCalled = true
		return nil
	})
	if err != nil || !moved {
		t.Fatalf("moved=%v err=%v", moved, err)
	}
	if !hookCalled {
		t.Fatal("audit hook was not called inside the seal transaction")
	}
	snap, err := s.ReadTask(ctx, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Execution.Status != "succeeded" || snap.Execution.Stage != "completed" || snap.Execution.Error != "" {
		t.Fatalf("snapshot=%+v", snap.Execution)
	}
	if len(snap.Resources) != 1 || snap.Resources[0].ID != "asset-1" {
		t.Fatalf("resources=%+v", snap.Resources)
	}
}

func TestSQLite_CompleteRecoveredSkipsNonTerminal(t *testing.T) {
	ctx := context.Background()
	s, _, now := newSQLiteStore(t)
	draft := sqliteDraft("task-1", "order-1", now, "a cat")
	if err := insertSubmitted(ctx, s, draft); err != nil {
		t.Fatal(err)
	}
	hookCalled := false
	moved, err := s.CompleteRecovered(ctx, "task-1", "admin-1", api.TaskResource{ID: "asset-1"}, now, func(txn tx.Tx) error {
		hookCalled = true
		return nil
	})
	if err != nil || moved {
		t.Fatalf("moved=%v err=%v", moved, err)
	}
	if hookCalled {
		t.Fatal("non-terminal task ran the seal hook")
	}
	snap, err := s.ReadTask(ctx, "task-1")
	if err != nil || snap.Execution.Status != "queued" {
		t.Fatalf("snapshot=%+v err=%v", snap.Execution, err)
	}
}

func TestSQLite_CompleteRecoveredSkipsCanceledTask(t *testing.T) {
	ctx := context.Background()
	s, _, now := newSQLiteStore(t)
	seedCanceledTask(ctx, s, now)

	hookCalled := false
	moved, err := s.CompleteRecovered(ctx, "task-1", "admin-1", api.TaskResource{ID: "asset-1", Kind: "video"}, now, func(txn tx.Tx) error {
		hookCalled = true
		return nil
	})
	if err != nil || moved {
		t.Fatalf("moved=%v err=%v", moved, err)
	}
	if hookCalled {
		t.Fatal("canceled task ran the seal hook")
	}
	snap, err := s.ReadTask(ctx, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Execution.Status != "canceled" || len(snap.Resources) != 0 {
		t.Fatalf("snapshot=%+v", snap)
	}
}

func TestSQLite_CompleteRecoveredMissingTask(t *testing.T) {
	ctx := context.Background()
	s, _, now := newSQLiteStore(t)
	moved, err := s.CompleteRecovered(ctx, "missing", "admin-1", api.TaskResource{ID: "asset-1"}, now, func(txn tx.Tx) error {
		return nil
	})
	if err != nil || moved {
		t.Fatalf("moved=%v err=%v", moved, err)
	}
}

func TestSQLite_RequeueForRecoverySkipsNonTerminal(t *testing.T) {
	ctx := context.Background()
	s, _, now := newSQLiteStore(t)
	// The seeded draft is queued, not failed: recovery must not move it.
	draft := sqliteDraft("task-1", "order-1", now, "a cat")
	if err := insertSubmitted(ctx, s, draft); err != nil {
		t.Fatal(err)
	}
	moved, err := s.RequeueForRecovery(ctx, "task-1", "admin-1", now, func(txn tx.Tx) error { return nil })
	if err != nil || moved {
		t.Fatalf("moved=%v err=%v", moved, err)
	}
	snap, err := s.ReadTask(ctx, "task-1")
	if err != nil || snap.Execution.Status != "queued" {
		t.Fatalf("snapshot=%+v err=%v", snap, err)
	}
}

func TestSQLite_RequeueForRecoveryMissingTask(t *testing.T) {
	ctx := context.Background()
	s, _, now := newSQLiteStore(t)
	moved, err := s.RequeueForRecovery(ctx, "missing", "admin-1", now, func(txn tx.Tx) error { return nil })
	if err != nil || moved {
		t.Fatalf("moved=%v err=%v", moved, err)
	}
	if _, err := s.ReadTask(ctx, "missing"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("read missing err=%v", err)
	}
}

func TestSQLite_ClaimRecoverySuccess(t *testing.T) {
	ctx := context.Background()
	s, _, now := newSQLiteStore(t)
	seedFailedTask(ctx, s, now)

	claimed, err := s.ClaimRecovery(ctx, "task-1", "admin-a", now, 5*time.Minute)
	if err != nil || !claimed {
		t.Fatalf("claimed=%v err=%v", claimed, err)
	}
	exec, err := s.LoadExecution(ctx, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if exec.LeaseOwner != "admin-a" || exec.LeaseExpiresAt.Before(now.Add(4*time.Minute)) {
		t.Fatalf("lease owner=%q expires=%v", exec.LeaseOwner, exec.LeaseExpiresAt)
	}
}

func TestSQLite_ClaimRecoveryOccupiedByAnother(t *testing.T) {
	ctx := context.Background()
	s, _, now := newSQLiteStore(t)
	seedFailedTask(ctx, s, now)

	if claimed, err := s.ClaimRecovery(ctx, "task-1", "admin-a", now, 5*time.Minute); err != nil || !claimed {
		t.Fatalf("first claimed=%v err=%v", claimed, err)
	}
	claimed, err := s.ClaimRecovery(ctx, "task-1", "admin-b", now, 5*time.Minute)
	if err != nil || claimed {
		t.Fatalf("second claimed=%v err=%v, want held", claimed, err)
	}
	exec, err := s.LoadExecution(ctx, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if exec.LeaseOwner != "admin-a" {
		t.Fatalf("lease owner=%q, still admin-a", exec.LeaseOwner)
	}
}

func TestSQLite_ClaimRecoveryExpiredLeaseCanBeReclaimed(t *testing.T) {
	ctx := context.Background()
	s, db, now := newSQLiteStore(t)
	seedFailedTask(ctx, s, now)

	if claimed, err := s.ClaimRecovery(ctx, "task-1", "admin-a", now, 5*time.Minute); err != nil || !claimed {
		t.Fatalf("first claimed=%v err=%v", claimed, err)
	}
	// Force the previous recovery lease into the past so a second claim may win.
	if _, err := db.Exec(`UPDATE tasks SET lease_expires_at = ? WHERE id = ?`,
		sqldb.TimeText(now.Add(-time.Minute)), "task-1"); err != nil {
		t.Fatal(err)
	}
	claimed, err := s.ClaimRecovery(ctx, "task-1", "admin-b", now, 5*time.Minute)
	if err != nil || !claimed {
		t.Fatalf("reclaim claimed=%v err=%v", claimed, err)
	}
	exec, err := s.LoadExecution(ctx, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if exec.LeaseOwner != "admin-b" {
		t.Fatalf("lease owner=%q, want admin-b", exec.LeaseOwner)
	}
}

func TestSQLite_ClaimRecoveryRejectsNonFailedTask(t *testing.T) {
	ctx := context.Background()
	s, _, now := newSQLiteStore(t)
	seedCanceledTask(ctx, s, now)

	claimed, err := s.ClaimRecovery(ctx, "task-1", "admin-a", now, 5*time.Minute)
	if err != nil || claimed {
		t.Fatalf("claimed=%v err=%v, want rejected", claimed, err)
	}
	exec, err := s.LoadExecution(ctx, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if exec.LeaseOwner != "" {
		t.Fatalf("lease owner=%q on canceled task", exec.LeaseOwner)
	}
}

func TestSQLite_ReleaseRecoveryLeaseOnlyClearsOwner(t *testing.T) {
	ctx := context.Background()
	s, _, now := newSQLiteStore(t)
	seedFailedTask(ctx, s, now)

	if claimed, err := s.ClaimRecovery(ctx, "task-1", "admin-a", now, 5*time.Minute); err != nil || !claimed {
		t.Fatalf("claimed=%v err=%v", claimed, err)
	}
	// A foreign owner cannot clear the lease.
	if err := s.ReleaseRecoveryLease(ctx, "task-1", "admin-b"); err != nil {
		t.Fatal(err)
	}
	exec, err := s.LoadExecution(ctx, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if exec.LeaseOwner != "admin-a" {
		t.Fatalf("foreign release cleared lease: owner=%q", exec.LeaseOwner)
	}
	if err := s.ReleaseRecoveryLease(ctx, "task-1", "admin-a"); err != nil {
		t.Fatal(err)
	}
	exec, err = s.LoadExecution(ctx, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if exec.LeaseOwner != "" || !exec.LeaseExpiresAt.IsZero() {
		t.Fatalf("lease after owner release: owner=%q expires=%v", exec.LeaseOwner, exec.LeaseExpiresAt)
	}
}

func TestSQLite_CompleteRecoveredClearsRecoveryLease(t *testing.T) {
	ctx := context.Background()
	s, _, now := newSQLiteStore(t)
	seedFailedTask(ctx, s, now)

	if claimed, err := s.ClaimRecovery(ctx, "task-1", "admin-a", now, 5*time.Minute); err != nil || !claimed {
		t.Fatalf("claimed=%v err=%v", claimed, err)
	}
	moved, err := s.CompleteRecovered(ctx, "task-1", "admin-a", api.TaskResource{ID: "asset-1", Kind: "video"}, now, func(txn tx.Tx) error { return nil })
	if err != nil || !moved {
		t.Fatalf("moved=%v err=%v", moved, err)
	}
	exec, err := s.LoadExecution(ctx, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if exec.LeaseOwner != "" || !exec.LeaseExpiresAt.IsZero() {
		t.Fatalf("seal left lease: owner=%q expires=%v", exec.LeaseOwner, exec.LeaseExpiresAt)
	}
}
