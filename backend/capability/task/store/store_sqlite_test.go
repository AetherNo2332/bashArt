package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/task/api"
	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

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
	handle, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Deps{
		DB:  handle,
		Now: func() time.Time { return now },
		NewID: func() (string, error) {
			seq++
			return "idem-" + strconv.Itoa(seq), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, db, now
}

func sqliteDraft(taskID, orderID string, now time.Time, prompt string) api.Draft {
	return api.Draft{
		TaskID:    taskID,
		OrderID:   orderID,
		Principal: api.Principal{UserID: "user-1", OwnerKind: "user", Actor: "user", Capabilities: []identity.Capability{"write"}},
		Submission: api.Submission{
			Target: api.Target{Kind: "workbench", ID: "user-1"}, ConsumerKind: "workbench",
			IdempotencyKey: "key-1", Intent: api.Intent{Capability: "image", Model: "image-logical", Prompt: prompt},
		},
		Prepared: api.Prepared{TaskType: "canvas_image", Capability: "image", Operation: "text_to_image",
			LogicalModelID: "model-1", LogicalModelRevisionID: "rev-1", RouteID: "route-1",
			ChannelModelID: "cm-1", ChannelID: "channel-1", Model: "mock-image",
			Protocol: "image.openai", InputJSON: json.RawMessage(`{"prompt":"` + prompt + `"}`), PlanJSON: json.RawMessage(`{}`),
			ChargeMicrocredits: 1000, MultiplierBPS: 10000,
			Reserve: api.ReserveSnapshot{Capability: "image", BillingMode: "fixed", Microcredits: 1000,
				ChargeLimitSet: true, ChargeLimitMicrocredits: 1000, MultiplierBPS: 10000,
				PriceTierID: "tier-1", PriceTierVersion: 1, UserGroup: "default", PriceCurrency: "CNY",
				CurrencyRateMicrocredits: 10000, UnitPriceMicrocredits: 1000}},
		Grant: api.TaskControlGrant{ID: "grant-1", ExpiresAt: now.Add(time.Hour), Subject: "user-1",
			OwnerUserID: "user-1", Capabilities: []identity.Capability{"write", "read"}},
		KeyHash: "keyhash-1", Fingerprint: "fp-" + prompt, Now: now,
	}
}

func insertSubmitted(ctx context.Context, s *S, draft api.Draft) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		return s.InsertSubmitted(ctx, txn, draft)
	})
}

func TestSQLite_InsertSubmittedWritesThreeRowsInsideCallerTransaction(t *testing.T) {
	ctx := context.Background()
	s, db, now := newSQLiteStore(t)
	draft := sqliteDraft("task-1", "order-1", now, "a cat")
	if err := insertSubmitted(ctx, s, draft); err != nil {
		t.Fatal(err)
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
	var billingOrderID, grantSubject, grantID string
	if err := db.QueryRow(`SELECT billing_order_id, grant_subject, grant_id FROM tasks WHERE id = ?`, "task-1").
		Scan(&billingOrderID, &grantSubject, &grantID); err != nil {
		t.Fatal(err)
	}
	if billingOrderID != "order-1" || grantSubject != "user-1" || grantID != "grant-1" {
		t.Fatalf("task row = order=%q subject=%q grant=%q", billingOrderID, grantSubject, grantID)
	}
	var bindingSubject, capabilities string
	if err := db.QueryRow(`SELECT grant_subject, capabilities_json FROM task_control_bindings WHERE task_id = ?`, "task-1").
		Scan(&bindingSubject, &capabilities); err != nil {
		t.Fatal(err)
	}
	if bindingSubject != "user-1" || capabilities != `["write","read"]` {
		t.Fatalf("binding = subject=%q capabilities=%q", bindingSubject, capabilities)
	}
	var maxCharge int64
	var maxChargeSet bool
	if err := db.QueryRow(`SELECT max_charge_microcredits, max_charge_set FROM task_idempotency WHERE key_hash = ?`, "keyhash-1").
		Scan(&maxCharge, &maxChargeSet); err != nil {
		t.Fatal(err)
	}
	if maxCharge != 1000 || !maxChargeSet {
		t.Fatalf("idempotency cap max=%d set=%v", maxCharge, maxChargeSet)
	}
	handle, ok, err := s.CheckIdempotency(ctx, draft.KeyHash, draft.Fingerprint)
	if err != nil || !ok || handle.TaskID != "task-1" || handle.OrderID != "order-1" || !handle.Replayed {
		t.Fatalf("check replay = %+v ok=%v err=%v", handle, ok, err)
	}
	if _, _, err := s.CheckIdempotency(ctx, draft.KeyHash, "different"); !errors.Is(err, api.ErrFingerprintMismatch) {
		t.Fatalf("mismatch err = %v", err)
	}
}

func TestSQLite_InsertSubmittedRollsBackWhenCallerAborts(t *testing.T) {
	ctx := context.Background()
	s, db, now := newSQLiteStore(t)
	draft := sqliteDraft("task-rollback", "order-rollback", now, "rollback")
	abort := errors.New("caller aborted after characterisation insert")
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		if err := s.InsertSubmitted(ctx, txn, draft); err != nil {
			return err
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatalf("atomic err = %v", err)
	}
	for _, table := range []string{"tasks", "task_control_bindings", "task_idempotency"} {
		if n := countRows(t, db, table); n != 0 {
			t.Fatalf("%s survived caller rollback: %d", table, n)
		}
	}
	if _, ok, err := s.CheckIdempotency(ctx, draft.KeyHash, draft.Fingerprint); err != nil || ok {
		t.Fatalf("rolled-back idempotency = ok=%v err=%v", ok, err)
	}
}

func TestSQLite_InsertSubmittedRejectsIncompleteGrantWithoutWrites(t *testing.T) {
	ctx := context.Background()
	s, db, now := newSQLiteStore(t)
	base := sqliteDraft("task-grant", "order-grant", now, "grant")
	cases := map[string]func(api.Draft) api.Draft{
		"missing_grant_id": func(d api.Draft) api.Draft { d.Grant.ID = ""; return d },
		"missing_subject":  func(d api.Draft) api.Draft { d.Grant.Subject = ""; return d },
		"empty_caps":       func(d api.Draft) api.Draft { d.Grant.Capabilities = nil; return d },
		"zero_expiry":      func(d api.Draft) api.Draft { d.Grant.ExpiresAt = time.Time{}; return d },
		"missing_order_id": func(d api.Draft) api.Draft { d.OrderID = ""; return d },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			draft := mutate(base)
			if err := insertSubmitted(ctx, s, draft); err == nil {
				t.Fatal("incomplete draft was accepted")
			}
		})
	}
	for _, table := range []string{"tasks", "task_control_bindings", "task_idempotency"} {
		if n := countRows(t, db, table); n != 0 {
			t.Fatalf("%s written by rejected drafts: %d", table, n)
		}
	}
}

func TestSQLite_UniqueConflictIsResolvedByCheckIdempotency(t *testing.T) {
	ctx := context.Background()
	s, db, now := newSQLiteStore(t)
	first := sqliteDraft("task-1", "order-1", now, "same prompt")
	if err := insertSubmitted(ctx, s, first); err != nil {
		t.Fatal(err)
	}
	second := sqliteDraft("task-2", "order-2", now, "same prompt")
	if err := insertSubmitted(ctx, s, second); err == nil {
		t.Fatal("second insert with the same key hash succeeded")
	}
	handle, ok, err := s.CheckIdempotency(ctx, second.KeyHash, second.Fingerprint)
	if err != nil || !ok || handle.TaskID != "task-1" || handle.OrderID != "order-1" || !handle.Replayed {
		t.Fatalf("resolved replay = %+v ok=%v err=%v", handle, ok, err)
	}
	changed := sqliteDraft("task-3", "order-3", now, "different prompt")
	changed.KeyHash = first.KeyHash
	if err := insertSubmitted(ctx, s, changed); err == nil {
		t.Fatal("conflicting fingerprint insert succeeded")
	}
	if _, _, err := s.CheckIdempotency(ctx, changed.KeyHash, changed.Fingerprint); !errors.Is(err, api.ErrFingerprintMismatch) {
		t.Fatalf("conflict err = %v", err)
	}
	if n := countRows(t, db, "tasks"); n != 1 {
		t.Fatalf("tasks after losing inserts = %d", n)
	}
	if n := countRows(t, db, "task_control_bindings"); n != 1 {
		t.Fatalf("bindings after losing inserts = %d", n)
	}
	if n := countRows(t, db, "task_idempotency"); n != 1 {
		t.Fatalf("idempotency after losing inserts = %d", n)
	}
}

func TestSQLite_ConcurrentInsertResolvesToOneWinner(t *testing.T) {
	ctx := context.Background()
	s, db, now := newSQLiteStore(t)
	first := sqliteDraft("task-a", "order-a", now, "concurrent")
	second := sqliteDraft("task-b", "order-b", now, "concurrent")

	start := make(chan struct{})
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i, draft := range []api.Draft{first, second} {
		wg.Add(1)
		go func(index int, d api.Draft) {
			defer wg.Done()
			<-start
			errs[index] = insertSubmitted(ctx, s, d)
		}(i, draft)
	}
	close(start)
	wg.Wait()

	var winner api.Draft
	succeeded := 0
	for i, err := range errs {
		if err == nil {
			succeeded++
			winner = []api.Draft{first, second}[i]
		}
	}
	if succeeded != 1 {
		t.Fatalf("succeeded=%d errs=%v", succeeded, errs)
	}
	handle, ok, err := s.CheckIdempotency(ctx, first.KeyHash, first.Fingerprint)
	if err != nil || !ok || handle.TaskID != winner.TaskID || handle.OrderID != winner.OrderID {
		t.Fatalf("winner handle = %+v ok=%v err=%v (winner=%s/%s)", handle, ok, err, winner.TaskID, winner.OrderID)
	}
	for _, table := range []string{"tasks", "task_control_bindings", "task_idempotency"} {
		if n := countRows(t, db, table); n != 1 {
			t.Fatalf("%s rows after concurrent race = %d", table, n)
		}
	}
}

func TestSQLite_InsertReplayConflictAndClaimFence(t *testing.T) {
	ctx := context.Background()
	s, _, now := newSQLiteStore(t)
	draft := sqliteDraft("task-1", "order-1", now, "a cat")
	if err := insertSubmitted(ctx, s, draft); err != nil {
		t.Fatal(err)
	}
	again, ok, err := s.CheckIdempotency(ctx, draft.KeyHash, draft.Fingerprint)
	if err != nil || !ok || again.TaskID != "task-1" || again.OrderID != "order-1" {
		t.Fatalf("check replay = %+v ok=%v err=%v", again, ok, err)
	}

	snap, err := s.ReadTask(ctx, "task-1")
	if err != nil || snap.Execution.Status != "queued" || snap.Billing.OrderID != "order-1" {
		t.Fatalf("read task = %+v err=%v", snap, err)
	}

	claim, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", now, time.Minute)
	if err != nil || !ok || claim.Lease.Epoch != 2 || claim.Task.LeaseOwner != "worker-1" {
		t.Fatalf("claim = %+v ok=%v err=%v", claim, ok, err)
	}
	// PollCount projects the persisted attempts counter after one claim; the
	// task row has no upstream status fact, so ProviderStatus stays empty.
	afterClaim, err := s.ReadTask(ctx, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if afterClaim.Execution.PollCount != 1 {
		t.Fatalf("poll_count = %d, want 1 (attempts)", afterClaim.Execution.PollCount)
	}
	if afterClaim.Execution.ProviderStatus != "" {
		t.Fatalf("provider_status = %q, want empty (no upstream status fact source)", afterClaim.Execution.ProviderStatus)
	}
	if _, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-2", now, time.Minute); err != nil || ok {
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
	if err := s.FinishTask(ctx, "task-1", "worker-1", 2, api.Completion{Status: "failed"}, now); !errors.Is(err, api.ErrLeaseLost) {
		t.Fatalf("finish after terminal err = %v", err)
	}
	status, restored, providerSucceeded, persistenceFailed, found, err := s.TaskFactForOrder(ctx, "order-1")
	if err != nil || !found || status != "failed" || restored || providerSucceeded || persistenceFailed {
		t.Fatalf("fact = %q restored=%v providerSucceeded=%v persistenceFailed=%v found=%v err=%v",
			status, restored, providerSucceeded, persistenceFailed, found, err)
	}
}

func TestSQLite_FenceFailureReleasesLeaseAndRetryCapIsFailClosed(t *testing.T) {
	ctx := context.Background()
	s, db, now := newSQLiteStore(t)
	draft := sqliteDraft("task-2", "order-2", now, "a dog")
	if err := insertSubmitted(ctx, s, draft); err != nil {
		t.Fatal(err)
	}
	claim, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", now, time.Minute)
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
	if err != nil || !found || !set || max != 1000 || recovered || orderID != "order-2" {
		t.Fatalf("retry evidence max=%d set=%v recovered=%v order=%q found=%v err=%v", max, set, recovered, orderID, found, err)
	}
}

func countRows(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
