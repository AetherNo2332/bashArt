//go:build pg_live

package assembly_test

// PostgreSQL live proof for the S2 Batch 2B schema and stores: the 00018/00019
// migrations applied twice through the real runner, the eight new tables, the
// task store's InsertSubmitted/append-only transitions and lease claim in a real
// caller transaction, the workbench catalog/batch slot round trip, and
// trigger-injected rollbacks inside both stores' transactions.

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	identityapi "bashart/backend/capability/identity/api"
	taskapi "bashart/backend/capability/task/api"
	taskstore "bashart/backend/capability/task/store"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
	"bashart/backend/migrations"
	workbenchapi "bashart/backend/modules/workbench/api"
	workbenchstore "bashart/backend/modules/workbench/store"
)

func s2bPGCount(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", query, err)
	}
	return n
}

func TestPG_Live_S2BStores(t *testing.T) {
	ctx := context.Background()
	dsn := os.Getenv("BASHART_TEST_PG_DSN")
	if dsn == "" {
		t.Fatal("BASHART_TEST_PG_DSN is required for the pg_live tag")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open pgx: %v", err)
	}
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(ctx, `DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations (postgres): %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations second time: %v", err)
	}
	all, err := migrations.All()
	if err != nil {
		t.Fatalf("list migrations: %v", err)
	}
	if got := s2bPGCount(t, db, `SELECT COUNT(*) FROM schema_migrations`); got != len(all) {
		t.Fatalf("schema_migrations rows = %d, want %d", got, len(all))
	}
	if got := s2bPGCount(t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='public' AND table_name IN
		('tasks','task_control_bindings','task_idempotency','task_text_deltas','task_logs',
		 'workbench_tools','workbench_presets','workbench_submissions')`); got != 8 {
		t.Fatalf("S2B tables = %d, want 8", got)
	}

	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	newID := slice2ASeqIDs()
	taskDB, err := sqldb.Open(db, "postgres")
	if err != nil {
		t.Fatalf("sqldb handle: %v", err)
	}
	taskStore, err := taskstore.New(taskstore.Deps{DB: taskDB, Now: func() time.Time { return now }, NewID: newID})
	if err != nil {
		t.Fatalf("new task store: %v", err)
	}
	wbStore, err := workbenchstore.New(workbenchstore.Deps{DB: taskDB, Now: func() time.Time { return now }, NewID: newID})
	if err != nil {
		t.Fatalf("new workbench store: %v", err)
	}

	// --- task: InsertSubmitted writes all three rows inside the caller tx ---
	draft := taskapi.Draft{
		TaskID: "pg-task-1", OrderID: "pg-order-1",
		Principal: taskapi.Principal{UserID: "pg-user", OwnerKind: "user", Actor: "user", Capabilities: []identityapi.Capability{"write"}},
		Submission: taskapi.Submission{
			Target: taskapi.Target{Kind: "workbench", ID: "pg-user"}, ConsumerKind: "workbench",
			WorkbenchKind: "image", IdempotencyKey: "pg-idem-1",
		},
		Prepared: taskapi.Prepared{
			TaskType: "image", Capability: "image", Model: "pg-model", Protocol: "image.openai",
			InputJSON: json.RawMessage(`{"prompt":"pg"}`), PlanJSON: json.RawMessage(`{}`), ChargeMicrocredits: 1000,
			Reserve: taskapi.ReserveSnapshot{Capability: "image", BillingMode: "fixed", Microcredits: 1000},
		},
		Grant: taskapi.TaskControlGrant{ID: "pg-grant-1", Subject: "pg-user", OwnerUserID: "pg-user",
			Capabilities: []identityapi.Capability{"write"}, ExpiresAt: now.Add(time.Hour)},
		KeyHash: "pg-key-1", Fingerprint: "pg-fp-1", Now: now,
	}
	if err := taskDB.Atomic(ctx, func(txn tx.Tx) error {
		return taskStore.InsertSubmitted(ctx, txn, draft)
	}); err != nil {
		t.Fatalf("insert submitted in caller tx: %v", err)
	}
	handle, ok, err := taskStore.CheckIdempotency(ctx, "pg-key-1", "pg-fp-1")
	if err != nil || !ok || handle.TaskID != "pg-task-1" || handle.OrderID != "pg-order-1" {
		t.Fatalf("idempotency after insert = %+v ok=%v err=%v", handle, ok, err)
	}
	if _, _, err := taskStore.CheckIdempotency(ctx, "pg-key-1", "different-fp"); err == nil {
		t.Fatal("fingerprint mismatch was accepted on PG")
	}
	if got := s2bPGCount(t, db, `SELECT COUNT(*) FROM tasks WHERE id = 'pg-task-1'`); got != 1 {
		t.Fatalf("task rows = %d, want 1", got)
	}
	if got := s2bPGCount(t, db, `SELECT COUNT(*) FROM task_control_bindings WHERE task_id = 'pg-task-1'`); got != 1 {
		t.Fatalf("binding rows = %d, want 1", got)
	}
	if got := s2bPGCount(t, db, `SELECT COUNT(*) FROM task_idempotency WHERE key_hash = 'pg-key-1'`); got != 1 {
		t.Fatalf("idempotency rows = %d, want 1", got)
	}

	// Unique slot: the second insert with the same key_hash fails.
	if err := taskDB.Atomic(ctx, func(txn tx.Tx) error {
		dup := draft
		dup.TaskID = "pg-task-dup"
		dup.OrderID = "pg-order-dup"
		return taskStore.InsertSubmitted(ctx, txn, dup)
	}); err == nil {
		t.Fatal("duplicate key_hash was accepted on PG")
	}
	if got := s2bPGCount(t, db, `SELECT COUNT(*) FROM tasks WHERE id = 'pg-task-dup'`); got != 0 {
		t.Fatalf("duplicate task rows after rollback = %d, want 0", got)
	}

	// Claim, mark accepted, finish: real conditional writes on PG.
	claim, claimed, err := taskStore.ClaimNext(ctx, "workbench", "", "", "pg-worker", now, time.Minute)
	if err != nil || !claimed || claim.Task.TaskID != "pg-task-1" {
		t.Fatalf("ClaimNext = %+v claimed=%v err=%v", claim, claimed, err)
	}
	if claim.Lease.Epoch <= 0 || claim.Lease.AuthorizedMicrocredits != 1000 {
		t.Fatalf("claim lease = %+v", claim.Lease)
	}
	if err := taskStore.MarkAccepted(ctx, "pg-task-1", "pg-worker", "pg-provider-1", claim.Lease.Epoch, now.Add(time.Second)); err != nil {
		t.Fatalf("MarkAccepted: %v", err)
	}
	if err := taskStore.FinishTask(ctx, "pg-task-1", "pg-worker", claim.Lease.Epoch,
		taskapi.Completion{Status: "succeeded", ResultJSON: json.RawMessage(`{"resources":[]}`), Usage: taskapi.Usage{OutputTokens: 3}}, now.Add(2*time.Second)); err != nil {
		t.Fatalf("FinishTask: %v", err)
	}
	snap, err := taskStore.ReadTask(ctx, "pg-task-1")
	if err != nil || snap.Execution.Status != "succeeded" || snap.Execution.Progress != 100 {
		t.Fatalf("task snapshot = %+v err=%v", snap, err)
	}
	status, _, providerSucceeded, persistenceFailed, found, err := taskStore.TaskFactForOrder(ctx, "pg-order-1")
	if err != nil || !found || status != "succeeded" || !providerSucceeded || persistenceFailed {
		t.Fatalf("TaskFactForOrder = %q providerSucceeded=%v persistenceFailed=%v found=%v err=%v",
			status, providerSucceeded, persistenceFailed, found, err)
	}

	// InsertSubmitted rollback: the task and binding rows are written, then the
	// task_idempotency trigger aborts. All three must disappear together.
	if _, err := db.ExecContext(ctx, `CREATE OR REPLACE FUNCTION s2b_pg_fail() RETURNS trigger AS $$
BEGIN RAISE EXCEPTION 's2b-pg-trigger-fail'; END; $$ LANGUAGE plpgsql`); err != nil {
		t.Fatalf("create fail function: %v", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER s2b_pg_task_idempotency_fail BEFORE INSERT ON task_idempotency
		FOR EACH ROW EXECUTE FUNCTION s2b_pg_fail()`); err != nil {
		t.Fatalf("create idempotency fail trigger: %v", err)
	}
	rbDraft := draft
	rbDraft.TaskID = "pg-task-rb"
	rbDraft.OrderID = "pg-order-rb"
	rbDraft.KeyHash = "pg-key-rb"
	rbDraft.Fingerprint = "pg-fp-rb"
	if err := taskDB.Atomic(ctx, func(txn tx.Tx) error { return taskStore.InsertSubmitted(ctx, txn, rbDraft) }); err == nil {
		t.Fatal("InsertSubmitted succeeded although the idempotency trigger raised")
	}
	if _, err := db.ExecContext(ctx, `DROP TRIGGER s2b_pg_task_idempotency_fail ON task_idempotency`); err != nil {
		t.Fatalf("drop idempotency trigger: %v", err)
	}
	if got := s2bPGCount(t, db, `SELECT COUNT(*) FROM tasks WHERE id = 'pg-task-rb'`); got != 0 {
		t.Fatalf("rolled back task rows = %d, want 0", got)
	}
	if got := s2bPGCount(t, db, `SELECT COUNT(*) FROM task_control_bindings WHERE task_id = 'pg-task-rb'`); got != 0 {
		t.Fatalf("rolled back binding rows = %d, want 0", got)
	}
	if got := s2bPGCount(t, db, `SELECT COUNT(*) FROM task_idempotency WHERE key_hash = 'pg-key-rb'`); got != 0 {
		t.Fatalf("rolled back idempotency rows = %d, want 0", got)
	}

	// --- workbench: tool/preset CRUD and the partial unique batch slot ---
	tool, err := wbStore.SaveTool(ctx, workbenchapi.Tool{
		ID: "pg-tool-1", Kind: "image", Name: "PG Image", Enabled: true, Version: 1,
		CapabilityJSON: `{"capability":"image"}`, GuideJSON: `{}`,
	}, now)
	if err != nil || tool.ID != "pg-tool-1" {
		t.Fatalf("SaveTool = %+v err=%v", tool, err)
	}
	tools, err := wbStore.ListTools(ctx, false)
	if err != nil || len(tools) != 1 || tools[0].ID != "pg-tool-1" {
		t.Fatalf("ListTools = %+v err=%v", tools, err)
	}
	preset, err := wbStore.SavePreset(ctx, workbenchapi.Preset{
		ID: "pg-preset-1", ToolID: "pg-tool-1", Name: "PG Preset", PromptTemplate: "{{prompt}}",
		DefaultParamsJSON: `{}`, Enabled: true, Version: 1,
	}, now)
	if err != nil || preset.ID != "pg-preset-1" {
		t.Fatalf("SavePreset = %+v err=%v", preset, err)
	}
	sub, created, err := wbStore.SaveSubmission(ctx, workbenchapi.Submission{
		ID: "pg-sub-1", UserID: "pg-user", BatchID: "pg-batch-0001", BatchIndex: 0, BatchCount: 1,
		TaskID: "pg-task-1", ToolID: "pg-tool-1", PresetID: "pg-preset-1", RequestHash: "hash-a", CreatedAt: now,
	})
	if err != nil || !created || sub.ID != "pg-sub-1" {
		t.Fatalf("SaveSubmission = %+v created=%v err=%v", sub, created, err)
	}
	existing, okSlot, err := wbStore.SubmissionByBatch(ctx, "pg-user", "pg-batch-0001", 0)
	if err != nil || !okSlot || existing.TaskID != "pg-task-1" {
		t.Fatalf("SubmissionByBatch = %+v ok=%v err=%v", existing, okSlot, err)
	}
	// A second task on the same batch slot is refused by the partial unique
	// index and the existing winner is returned.
	dupSlot, created, err := wbStore.SaveSubmission(ctx, workbenchapi.Submission{
		ID: "pg-sub-2", UserID: "pg-user", BatchID: "pg-batch-0001", BatchIndex: 0, BatchCount: 1,
		TaskID: "pg-task-other", ToolID: "pg-tool-1", RequestHash: "hash-b", CreatedAt: now,
	})
	if err != nil || created || dupSlot.ID != "pg-sub-1" {
		t.Fatalf("duplicate batch slot = %+v created=%v err=%v", dupSlot, created, err)
	}
	if got := s2bPGCount(t, db, `SELECT COUNT(*) FROM workbench_submissions WHERE user_id = 'pg-user'`); got != 1 {
		t.Fatalf("workbench submissions = %d, want 1", got)
	}

	// DeleteTool deletes presets first; a BEFORE DELETE trigger on the tool then
	// aborts, so the preset deletion must roll back with it.
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER s2b_pg_workbench_tools_fail BEFORE DELETE ON workbench_tools
		FOR EACH ROW EXECUTE FUNCTION s2b_pg_fail()`); err != nil {
		t.Fatalf("create tool delete trigger: %v", err)
	}
	if err := wbStore.DeleteTool(ctx, "pg-tool-1"); err == nil {
		t.Fatal("DeleteTool succeeded although the before-delete trigger raised")
	}
	if _, err := db.ExecContext(ctx, `DROP TRIGGER s2b_pg_workbench_tools_fail ON workbench_tools`); err != nil {
		t.Fatalf("drop tool delete trigger: %v", err)
	}
	if got := s2bPGCount(t, db, `SELECT COUNT(*) FROM workbench_presets WHERE id = 'pg-preset-1'`); got != 1 {
		t.Fatalf("preset rows after rolled back DeleteTool = %d, want 1", got)
	}
	if _, err := db.ExecContext(ctx, `DROP FUNCTION IF EXISTS s2b_pg_fail()`); err != nil {
		t.Fatalf("drop fail function: %v", err)
	}
}
