//go:build pg_live

package assembly_test

// PostgreSQL live proof for the task control batch: migration 00020 applied
// twice, the new cancellation columns, scoped claims whose eligibility is
// filtered before LIMIT, fenced renewal with a row lock, the expire-vs-renew
// race, queued/running cancellation and a trigger-injected rollback of the
// multi-row cancellation write.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	identityapi "bashart/backend/capability/identity/api"
	taskapi "bashart/backend/capability/task/api"
	taskstore "bashart/backend/capability/task/store"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
	"bashart/backend/migrations"
)

func pgTaskControlCount(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", query, err)
	}
	return n
}

func pgTaskControlDraft(taskID, consumer, capability, taskType string, now, grantExpiry time.Time) taskapi.Draft {
	return taskapi.Draft{
		TaskID: taskID, OrderID: "order-" + taskID,
		Principal: taskapi.Principal{UserID: "pg-user", OwnerKind: "user", Actor: "user", Capabilities: []identityapi.Capability{"write"}},
		Submission: taskapi.Submission{
			Target: taskapi.Target{Kind: "workbench", ID: "pg-user"}, ConsumerKind: consumer,
			IdempotencyKey: "key-" + taskID, Intent: taskapi.Intent{Capability: capability, Model: "pg-model", Prompt: taskID},
		},
		Prepared: taskapi.Prepared{
			TaskType: taskType, Capability: capability, Model: "pg-model", Protocol: "image.openai",
			InputJSON: json.RawMessage(`{"prompt":"pg"}`), PlanJSON: json.RawMessage(`{}`), ChargeMicrocredits: 1000,
			Reserve: taskapi.ReserveSnapshot{Capability: capability, BillingMode: "fixed", Microcredits: 1000},
		},
		Grant: taskapi.TaskControlGrant{ID: "grant-" + taskID, Subject: "pg-user", OwnerUserID: "pg-user",
			Capabilities: []identityapi.Capability{"write"}, ExpiresAt: grantExpiry},
		KeyHash: "kh-" + taskID, Fingerprint: "fp-" + taskID, Now: now,
	}
}

func TestPG_Live_TaskControl(t *testing.T) {
	ctx := context.Background()
	dsn := os.Getenv("BASHART_TEST_PG_DSN")
	if dsn == "" {
		t.Fatal("BASHART_TEST_PG_DSN is required for the pg_live tag")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open pgx: %v", err)
	}
	db.SetMaxOpenConns(6)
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
	if got := pgTaskControlCount(t, db, `SELECT COUNT(*) FROM schema_migrations`); got != len(all) {
		t.Fatalf("schema_migrations rows = %d, want %d", got, len(all))
	}
	if got := pgTaskControlCount(t, db, `SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema='public' AND table_name='tasks' AND column_name IN
		('cancel_requested_at','cancel_reason','cancel_requested_by','billing_kind')`); got != 4 {
		t.Fatalf("task cancellation/control columns = %d, want 4", got)
	}
	if got := pgTaskControlCount(t, db, `SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema='public' AND table_name='tasks' AND column_name='delivery_state'`); got != 1 {
		t.Fatalf("task delivery_state column = %d, want 1", got)
	}

	base := time.Date(2025, 12, 17, 9, 0, 0, 0, time.UTC)
	now := base
	seq := slice2ASeqIDs()
	taskDB, err := sqldb.Open(db, "postgres")
	if err != nil {
		t.Fatalf("sqldb handle: %v", err)
	}
	store, err := taskstore.New(taskstore.Deps{DB: taskDB,
		Now: func() time.Time { return now }, NewID: seq})
	if err != nil {
		t.Fatalf("new task store: %v", err)
	}
	insert := func(d taskapi.Draft) {
		t.Helper()
		if err := taskDB.Atomic(ctx, func(txn tx.Tx) error { return store.InsertSubmitted(ctx, txn, d) }); err != nil {
			t.Fatalf("insert %s: %v", d.TaskID, err)
		}
	}

	// --- G1 on PG: eligibility and consumer scope are in WHERE before LIMIT ---
	for i := 0; i < 50; i++ {
		id := fmt.Sprintf("pg-agent-live-%02d", i)
		insert(pgTaskControlDraft(id, "agent", "agent.model_step", "agent_model_step",
			base.Add(time.Duration(i)*time.Second), base.Add(time.Hour)))
		claim, ok, err := store.ClaimNext(ctx, "agent", "", "", "seed-worker", base, 2*time.Hour)
		if err != nil || !ok || claim.Task.TaskID != id {
			t.Fatalf("PG seed claim %d = %+v ok=%v err=%v", i, claim, ok, err)
		}
	}
	for i := 0; i < 10; i++ {
		id := fmt.Sprintf("pg-agent-expired-%02d", i)
		insert(pgTaskControlDraft(id, "agent", "agent.model_step", "agent_model_step",
			base.Add(time.Duration(50+i)*time.Second), base.Add(-time.Hour)))
	}
	insert(pgTaskControlDraft("pg-workbench-valid", "workbench", "image", "canvas_image", base.Add(90*time.Second), base.Add(time.Hour)))
	insert(pgTaskControlDraft("pg-agent-valid", "agent", "agent.model_step", "agent_model_step", base.Add(100*time.Second), base.Add(time.Hour)))

	claim, ok, err := store.ClaimNext(ctx, "agent", "", "", "new-worker", base, time.Hour)
	if err != nil || !ok || claim.Task.TaskID != "pg-agent-valid" {
		t.Fatalf("PG scoped agent claim = %+v ok=%v err=%v", claim, ok, err)
	}
	wbClaim, ok, err := store.ClaimNext(ctx, "workbench", "", "", "wb-worker", base, time.Hour)
	if err != nil || !ok || wbClaim.Task.TaskID != "pg-workbench-valid" {
		t.Fatalf("PG workbench claim = %+v ok=%v err=%v", wbClaim, ok, err)
	}
	if _, ok, err := store.ClaimNext(ctx, "agent", "", "", "new-worker", base, time.Hour); err != nil || ok {
		t.Fatalf("PG agent claimed a non-agent task: ok=%v err=%v", ok, err)
	}

	// --- G2 on PG: fenced renewal, takeover, expiry and concurrent re-claim ---
	now = base
	insert(pgTaskControlDraft("pg-renew-1", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))
	claim1, ok, err := store.ClaimNext(ctx, "workbench", "", "", "worker-1", base, time.Minute)
	if err != nil || !ok || claim1.Lease.Epoch != 2 {
		t.Fatalf("PG claim for renew = %+v ok=%v err=%v", claim1, ok, err)
	}
	now = base.Add(30 * time.Second)
	renewed, err := store.RenewLease(ctx, "pg-renew-1", "worker-1", 2, now, 5*time.Minute)
	if err != nil {
		t.Fatalf("PG renew: %v", err)
	}
	if !renewed.ExpiresAt.Equal(now.Add(5*time.Minute)) || renewed.Epoch != 2 {
		t.Fatalf("PG renewed lease = %+v", renewed)
	}
	if _, err := store.RenewLease(ctx, "pg-renew-1", "worker-2", 2, now, time.Minute); err == nil {
		t.Fatal("PG renew by another worker succeeded")
	}
	if _, err := store.RenewLease(ctx, "pg-renew-1", "worker-1", 1, now, time.Minute); err == nil {
		t.Fatal("PG renew at the old epoch succeeded")
	}
	expiredAt := renewed.ExpiresAt
	now = expiredAt
	if _, err := store.RenewLease(ctx, "pg-renew-1", "worker-1", 2, now, time.Hour); err == nil {
		t.Fatal("PG expired lease renewed itself")
	}
	now = expiredAt.Add(time.Second)
	takeover, ok, err := store.ClaimNext(ctx, "workbench", "", "", "worker-2", now, time.Hour)
	if err != nil || !ok || takeover.Task.TaskID != "pg-renew-1" || takeover.Lease.Epoch != 3 {
		t.Fatalf("PG takeover = %+v ok=%v err=%v", takeover, ok, err)
	}
	if _, err := store.RenewLease(ctx, "pg-renew-1", "worker-1", 2, now, time.Minute); err == nil {
		t.Fatal("PG stale epoch renewed after takeover")
	}
	if err := store.FinishTask(ctx, "pg-renew-1", "worker-1", 2, taskapi.Completion{Status: "succeeded"}, now); err == nil {
		t.Fatal("PG stale epoch wrote a terminal state")
	}
	if _, err := store.RenewLease(ctx, "pg-renew-1", "worker-2", 3, now, time.Minute); err != nil {
		t.Fatalf("PG current holder renew: %v", err)
	}

	// Two concurrent claimants of one queued task: exactly one wins.
	now = base
	insert(pgTaskControlDraft("pg-race-claim", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]bool, 2)
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			_, ok, err := store.ClaimNext(ctx, "workbench", "", "", fmt.Sprintf("racer-%d", index), now, time.Minute)
			results[index], errs[index] = ok, err
		}(i)
	}
	close(start)
	wg.Wait()
	wins := 0
	for i := range results {
		if errs[i] != nil {
			t.Fatalf("PG concurrent claim err=%v", errs[i])
		}
		if results[i] {
			wins++
		}
	}
	if wins != 1 {
		t.Fatalf("PG concurrent claim winners = %d, want exactly 1 (%v)", wins, results)
	}

	// Concurrent renewal just before expiry versus a claim just after expiry:
	// never both. The locked read plus the conditional reclaim leave one owner.
	now = base
	insert(pgTaskControlDraft("pg-renew-race", "workbench", "race_only", "race_only", base, base.Add(time.Hour)))
	raceClaim, ok, err := store.ClaimNext(ctx, "workbench", "race_only", "", "race-owner-1", base, time.Minute)
	if err != nil || !ok {
		t.Fatalf("PG race claim ok=%v err=%v", ok, err)
	}
	expiry := raceClaim.Lease.ExpiresAt
	start = make(chan struct{})
	var wg2 sync.WaitGroup
	var renewErr, claimErr error
	var renewOK, claimOK bool
	wg2.Add(2)
	go func() {
		defer wg2.Done()
		<-start
		_, renewErr = store.RenewLease(ctx, "pg-renew-race", "race-owner-1", raceClaim.Lease.Epoch, expiry.Add(-time.Second), 10*time.Minute)
		renewOK = renewErr == nil
	}()
	go func() {
		defer wg2.Done()
		<-start
		_, claimOK, claimErr = store.ClaimNext(ctx, "workbench", "race_only", "", "race-owner-2", expiry.Add(time.Second), time.Hour)
	}()
	close(start)
	wg2.Wait()
	if renewOK && claimOK {
		t.Fatalf("PG renew-vs-reclaim both succeeded: renewErr=%v claimErr=%v", renewErr, claimErr)
	}
	if !renewOK && !claimOK {
		t.Fatalf("PG renew-vs-reclaim neither succeeded: renewErr=%v claimErr=%v", renewErr, claimErr)
	}
	execAfter, err := store.LoadExecution(ctx, "pg-renew-race")
	if err != nil {
		t.Fatal(err)
	}
	owners := map[string]bool{execAfter.LeaseOwner: true}
	if len(owners) != 1 || execAfter.LeaseOwner == "" {
		t.Fatalf("PG renew-vs-reclaim left owner %+v", execAfter)
	}

	// --- G3 on PG: queued cancel, live-lease request, completion race ---
	now = base
	insert(pgTaskControlDraft("pg-cancel-queued", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))
	changed, err := store.FinishCanceled(ctx, "pg-cancel-queued", 1, "queued", "pg-user", "owner canceled", base)
	if err != nil || !changed {
		t.Fatalf("PG queued cancel changed=%v err=%v", changed, err)
	}
	execQueued, err := store.LoadExecution(ctx, "pg-cancel-queued")
	if err != nil || execQueued.Status != "canceled" || execQueued.TaskEpoch != 2 || execQueued.BindingEpoch != 2 ||
		execQueued.LeaseOwner != "" || execQueued.CancelRequestedAt.IsZero() {
		t.Fatalf("PG canceled execution = %+v err=%v", execQueued, err)
	}
	if _, ok, err := store.ClaimNext(ctx, "workbench", "", "", "w", base, time.Minute); err != nil || ok {
		t.Fatalf("PG canceled task claimed: ok=%v err=%v", ok, err)
	}

	insert(pgTaskControlDraft("pg-cancel-running", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))
	runClaim, ok, err := store.ClaimNext(ctx, "workbench", "", "", "worker-1", base, time.Minute)
	if err != nil || !ok {
		t.Fatalf("PG running claim ok=%v err=%v", ok, err)
	}
	if err := store.MarkAccepted(ctx, "pg-cancel-running", "worker-1", "provider-1", runClaim.Lease.Epoch, base); err != nil {
		t.Fatalf("PG mark accepted: %v", err)
	}
	changed, err = store.RequestCancel(ctx, "pg-cancel-running", runClaim.Lease.Epoch, "pg-user", "stop", true, base)
	if err != nil || !changed {
		t.Fatalf("PG request cancel changed=%v err=%v", changed, err)
	}
	execRunning, err := store.LoadExecution(ctx, "pg-cancel-running")
	if err != nil || execRunning.CancelRequestedAt.IsZero() || execRunning.ProviderCancelStatus != "requested" {
		t.Fatalf("PG running cancel evidence = %+v err=%v", execRunning, err)
	}
	renewedCancel, err := store.RenewLease(ctx, "pg-cancel-running", "worker-1", runClaim.Lease.Epoch, base, time.Minute)
	if err != nil || !renewedCancel.CancelRequested || renewedCancel.ProviderCancelStatus != "requested" {
		t.Fatalf("PG renewed lease did not expose cancel request: %+v err=%v", renewedCancel, err)
	}
	if err := store.FinishTask(ctx, "pg-cancel-running", "worker-1", runClaim.Lease.Epoch,
		taskapi.Completion{Status: "succeeded"}, base.Add(time.Second)); err != nil {
		t.Fatalf("PG completion after cancel request: %v", err)
	}
	if changed, err := store.FinishCanceled(ctx, "pg-cancel-running", runClaim.Lease.Epoch, "running",
		"pg-user", "stop", base.Add(2*time.Second)); err != nil || changed {
		t.Fatalf("PG cancel after completion changed=%v err=%v", changed, err)
	}
	snapFinal, err := store.ReadTask(ctx, "pg-cancel-running")
	if err != nil || snapFinal.Execution.Status != "succeeded" || !snapFinal.Execution.CancelRequested ||
		snapFinal.Execution.ProviderCancelStatus != "requested" {
		t.Fatalf("PG final snapshot = %+v err=%v", snapFinal.Execution, err)
	}

	// --- rollback: failing binding update rolls the task cancel write back ---
	insert(pgTaskControlDraft("pg-cancel-rollback", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))
	if _, err := db.ExecContext(ctx, `CREATE OR REPLACE FUNCTION pg_task_control_fail() RETURNS trigger AS $$
BEGIN RAISE EXCEPTION 'pg-task-control-trigger-fail'; END; $$ LANGUAGE plpgsql`); err != nil {
		t.Fatalf("create fail function: %v", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER pg_task_control_bindings_fail BEFORE UPDATE ON task_control_bindings
		FOR EACH ROW EXECUTE FUNCTION pg_task_control_fail()`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	if changed, err := store.FinishCanceled(ctx, "pg-cancel-rollback", 1, "queued", "pg-user", "rollback", base); err == nil || changed {
		t.Fatalf("PG cancel with failing binding update changed=%v err=%v", changed, err)
	}
	execRollback, err := store.LoadExecution(ctx, "pg-cancel-rollback")
	if err != nil || execRollback.Status != "queued" || execRollback.TaskEpoch != 1 || execRollback.BindingEpoch != 1 ||
		!execRollback.CancelRequestedAt.IsZero() {
		t.Fatalf("PG cancel rollback leaked state: %+v err=%v", execRollback, err)
	}
	if _, err := db.ExecContext(ctx, `DROP TRIGGER pg_task_control_bindings_fail ON task_control_bindings`); err != nil {
		t.Fatalf("drop trigger: %v", err)
	}
	if changed, err := store.FinishCanceled(ctx, "pg-cancel-rollback", 1, "queued", "pg-user", "rollback", base); err != nil || !changed {
		t.Fatalf("PG cancel after trigger removed changed=%v err=%v", changed, err)
	}

	// --- task incident facts for billing's refund rule (migration 00040) ---
	now = base
	insert(pgTaskControlDraft("pg-evidence-1", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))
	evClaim, ok, err := store.ClaimNext(ctx, "workbench", "", "", "worker-1", base, time.Minute)
	if err != nil || !ok {
		t.Fatalf("PG evidence claim ok=%v err=%v", ok, err)
	}
	if err := store.FinishTask(ctx, "pg-evidence-1", "worker-1", evClaim.Lease.Epoch, taskapi.Completion{
		Status: "failed", Error: "provider result could not be stored as assets",
		ProviderSucceeded: true, ResultPersistenceFailed: true,
	}, base.Add(time.Second)); err != nil {
		t.Fatalf("PG evidence finish: %v", err)
	}
	evStatus, evRestored, evProviderSucceeded, evPersistenceFailed, evFound, err := store.TaskFactForOrder(ctx, "order-pg-evidence-1")
	if err != nil || !evFound || evStatus != "failed" || evRestored || !evProviderSucceeded || !evPersistenceFailed {
		t.Fatalf("PG evidence fact = status %q restored=%v providerSucceeded=%v persistenceFailed=%v found=%v err=%v",
			evStatus, evRestored, evProviderSucceeded, evPersistenceFailed, evFound, err)
	}

	// --- unbilled control lease: no order, claimable by its own scope only ---
	control := pgTaskControlDraft("pg-control-1", "agent", "agent.run", "agent_run", base, base.Add(time.Hour))
	control.OrderID = ""
	control.Prepared.Unbilled = true
	control.Prepared.ChargeMicrocredits = 0
	control.Prepared.MultiplierBPS = 0
	control.Prepared.Reserve = taskapi.ReserveSnapshot{}
	if err := store.InsertControlTask(ctx, control); err != nil {
		t.Fatalf("PG insert control task: %v", err)
	}
	controlClaim, ok, err := store.ClaimNext(ctx, "agent", "agent.run", "agent_run", "worker-run", base, time.Minute)
	if err != nil || !ok || controlClaim.Task.TaskID != "pg-control-1" || !controlClaim.Task.Unbilled ||
		controlClaim.Lease.BillingOrderID != "" {
		t.Fatalf("PG control claim = %+v ok=%v err=%v", controlClaim, ok, err)
	}
	if err := store.FinishTask(ctx, "pg-control-1", "worker-run", controlClaim.Lease.Epoch,
		taskapi.Completion{Status: "succeeded"}, base.Add(time.Second)); err != nil {
		t.Fatalf("PG finish control lease: %v", err)
	}

	// --- durable delivery outbox round-trip on PostgreSQL ---
	due, err := store.ListDueDeliveries(ctx, base.Add(time.Hour), 100)
	if err != nil || len(due) == 0 {
		t.Fatalf("PG due deliveries = %d err=%v", len(due), err)
	}
	deliveryID := due[0].ID
	if ok, err := store.ClaimDelivery(ctx, deliveryID, "pg-dispatcher", base.Add(time.Hour), time.Minute); err != nil || !ok {
		t.Fatalf("PG claim delivery ok=%v err=%v", ok, err)
	}
	if ok, err := store.ClaimDelivery(ctx, deliveryID, "pg-dispatcher-2", base.Add(time.Hour), time.Minute); err != nil || ok {
		t.Fatalf("PG second delivery claim ok=%v err=%v", ok, err)
	}
	if ok, err := store.MarkDelivered(ctx, deliveryID, "pg-dispatcher", base.Add(time.Hour)); err != nil || !ok {
		t.Fatalf("PG mark delivered ok=%v err=%v", ok, err)
	}
	delivered, err := store.ReadTask(ctx, deliveryID)
	if err != nil || delivered.Execution.DeliveryState != "delivered" {
		t.Fatalf("PG delivery state = %q err=%v", delivered.Execution.DeliveryState, err)
	}
}
