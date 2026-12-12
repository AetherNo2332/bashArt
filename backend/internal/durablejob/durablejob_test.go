package durablejob_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/database"
	"yingce/backend/internal/durablejob"

	"gorm.io/gorm"
)

type fixtureJob struct {
	ID             string `gorm:"primaryKey;size:64"`
	Kind           string `gorm:"size:32;index"`
	Status         string `gorm:"size:24;index"`
	Attempt        int
	NextAttemptAt  *time.Time
	LeaseOwner     string
	LeaseExpiresAt *time.Time
	ClaimToken     string
	ClaimEpoch     int64
	TaskID         string `gorm:"size:64"`
	PayloadJSON    string `gorm:"type:text"`
	LastErrorCode  string `gorm:"size:64"`
	LastError      string `gorm:"type:text"`
	FinishedAt     *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (fixtureJob) TableName() string { return "durablejob_fixture_jobs" }

var fixtureTable = durablejob.Table{
	Name: "durablejob_fixture_jobs",
	Columns: durablejob.Columns{
		ID:             "id",
		Status:         "status",
		Attempts:       "attempt",
		NextAttemptAt:  "next_attempt_at",
		LeaseOwner:     "lease_owner",
		LeaseExpiresAt: "lease_expires_at",
		ClaimToken:     "claim_token",
		ClaimEpoch:     "claim_epoch",
		UpdatedAt:      "updated_at",
		FinishedAt:     "finished_at",
		LastErrorCode:  "last_error_code",
		LastError:      "last_error",
	},
	Statuses: durablejob.Statuses{
		Claimable: []string{"queued"},
		Running:   "running",
		Retry:     "queued",
		Succeeded: "succeeded",
		Failed:    "failed",
		Cancelled: "cancelled",
	},
	OrderBy: []string{"created_at", "id"},
}

func TestStoreSQLite(t *testing.T) {
	runStoreSuite(t, openSQLite)
}

func TestStorePostgres(t *testing.T) {
	runStoreSuite(t, openPostgres)
}

func TestValidateTable(t *testing.T) {
	if err := durablejob.ValidateTable(fixtureTable); err != nil {
		t.Fatalf("fixture table: %v", err)
	}
	cases := []struct {
		name  string
		table durablejob.Table
	}{
		{"missing_attempts", withTable(func(table *durablejob.Table) { table.Columns.Attempts = "" })},
		{"bad_table_name", withTable(func(table *durablejob.Table) { table.Name = "Jobs" })},
		{"duplicate_column", withTable(func(table *durablejob.Table) { table.Columns.LastError = table.Columns.Status })},
		{"running_claimable", withTable(func(table *durablejob.Table) { table.Statuses.Claimable = append(table.Statuses.Claimable, "running") })},
		{"retry_not_claimable", withTable(func(table *durablejob.Table) { table.Statuses.Retry = "retry" })},
		{"terminal_overlap", withTable(func(table *durablejob.Table) { table.Statuses.Succeeded = "queued" })},
		{"empty_order", withTable(func(table *durablejob.Table) { table.OrderBy = nil })},
		{"bad_order_direction", withTable(func(table *durablejob.Table) { table.OrderBy = []string{"created_at sideways"} })},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := durablejob.ValidateTable(tc.table); !errors.Is(err, durablejob.ErrInvalidTable) {
				t.Fatalf("ValidateTable() = %v, want ErrInvalidTable", err)
			}
		})
	}
}

func runStoreSuite(t *testing.T, open func(*testing.T) *gorm.DB) {
	t.Run("claim_two_claimants", func(t *testing.T) {
		db := open(t)
		store := newStore(t, db)
		seed(t, db, "job-a", "alpha", "queued", nil)
		seed(t, db, "job-b", "alpha", "queued", nil)
		now := time.Now().UTC()
		first := claimNext(t, store, "worker-1", now, kind("alpha"))
		second := claimNext(t, store, "worker-2", now, kind("alpha"))
		if first.JobID == second.JobID {
			t.Fatalf("both claimants received %q", first.JobID)
		}
		if first.Attempt != 1 || second.Attempt != 1 || first.Epoch != 1 || second.Epoch != 1 {
			t.Fatalf("claim metadata first=%+v second=%+v", first, second)
		}
		if _, err := store.ClaimNext(context.Background(), fixtureTable, durablejob.ClaimOptions{Owner: "worker-3", LeaseTTL: time.Minute, Now: now, Filter: kind("alpha")}); !errors.Is(err, durablejob.ErrNoJob) {
			t.Fatalf("third claim error = %v, want ErrNoJob", err)
		}
		assertRow(t, db, first.JobID, "running", 1)
		assertRow(t, db, second.JobID, "running", 1)
	})

	t.Run("claim_respects_filter_and_due", func(t *testing.T) {
		db := open(t)
		store := newStore(t, db)
		now := time.Now().UTC()
		future := now.Add(time.Hour)
		seed(t, db, "job-alpha", "alpha", "queued", nil)
		seed(t, db, "job-alpha-future", "alpha", "queued", &future)
		seed(t, db, "job-beta", "beta", "queued", nil)
		first := claimNext(t, store, "worker", now, kind("alpha"))
		if first.JobID != "job-alpha" {
			t.Fatalf("claimed %q, want job-alpha", first.JobID)
		}
		if _, err := store.ClaimNext(context.Background(), fixtureTable, durablejob.ClaimOptions{Owner: "worker", LeaseTTL: time.Minute, Now: now, Filter: kind("alpha")}); !errors.Is(err, durablejob.ErrNoJob) {
			t.Fatalf("future job error = %v, want ErrNoJob", err)
		}
		beta := claimNext(t, store, "worker", now, kind("beta"))
		if beta.JobID != "job-beta" {
			t.Fatalf("claimed %q, want job-beta", beta.JobID)
		}
	})

	t.Run("claim_by_id_is_single_shot", func(t *testing.T) {
		db := open(t)
		store := newStore(t, db)
		now := time.Now().UTC()
		seed(t, db, "job-a", "alpha", "queued", nil)
		seed(t, db, "job-b", "alpha", "queued", nil)
		lease, err := store.Claim(context.Background(), fixtureTable, "job-b", durablejob.ClaimOptions{Owner: "worker", LeaseTTL: time.Minute, Now: now})
		if err != nil {
			t.Fatalf("claim by id: %v", err)
		}
		if lease.JobID != "job-b" || lease.Attempt != 1 || lease.Epoch != 1 {
			t.Fatalf("claim = %+v", lease)
		}
		if _, err := store.Claim(context.Background(), fixtureTable, "job-b", durablejob.ClaimOptions{Owner: "other", LeaseTTL: time.Minute, Now: now}); !errors.Is(err, durablejob.ErrNotClaimable) {
			t.Fatalf("second claim = %v, want ErrNotClaimable", err)
		}
		if _, err := store.Claim(context.Background(), fixtureTable, "job-missing", durablejob.ClaimOptions{Owner: "worker", LeaseTTL: time.Minute, Now: now}); !errors.Is(err, durablejob.ErrNotClaimable) {
			t.Fatalf("missing claim = %v, want ErrNotClaimable", err)
		}
		assertRow(t, db, "job-a", "queued", 0)
		assertRow(t, db, "job-b", "running", 1)
	})

	t.Run("renew_and_stale_takeover", func(t *testing.T) {
		db := open(t)
		store := newStore(t, db)
		now := time.Now().UTC()
		seed(t, db, "job", "alpha", "queued", nil)
		lease := claimNext(t, store, "worker-1", now, nil)
		renewed, err := store.Renew(context.Background(), fixtureTable, lease, time.Minute, now.Add(30*time.Second))
		if err != nil {
			t.Fatalf("renew: %v", err)
		}
		if !renewed.ExpiresAt.After(lease.ExpiresAt) {
			t.Fatalf("renew did not extend lease: %+v", renewed)
		}
		takeover := claimNext(t, store, "worker-2", now.Add(2*time.Minute), nil)
		if takeover.JobID != lease.JobID || takeover.Epoch != lease.Epoch+1 || takeover.Attempt != lease.Attempt+1 {
			t.Fatalf("takeover = %+v, old = %+v", takeover, lease)
		}
		_, renewErr := store.Renew(context.Background(), fixtureTable, lease, time.Minute, now.Add(2*time.Minute))
		assertStale(t, renewErr)
		assertStale(t, store.Update(context.Background(), fixtureTable, lease, []durablejob.Assignment{{Column: "payload_json", Value: "old"}}, nil, now.Add(2*time.Minute)))
		assertStale(t, store.Retry(context.Background(), fixtureTable, lease, now.Add(3*time.Minute), "old", "old", nil, now.Add(2*time.Minute)))
		assertStale(t, store.Finish(context.Background(), fixtureTable, lease, durablejob.OutcomeSucceeded, nil, now.Add(2*time.Minute)))
		assertStale(t, store.Fail(context.Background(), fixtureTable, lease, "old", "old", nil, now.Add(2*time.Minute)))
		if err := store.Finish(context.Background(), fixtureTable, takeover, durablejob.OutcomeSucceeded, nil, now.Add(2*time.Minute)); err != nil {
			t.Fatalf("takeover finish: %v", err)
		}
		assertRow(t, db, "job", "succeeded", 2)
	})

	t.Run("expired_lease_rejected_before_takeover", func(t *testing.T) {
		db := open(t)
		store := newStore(t, db)
		now := time.Now().UTC()
		seed(t, db, "job", "alpha", "queued", nil)
		lease := claimNext(t, store, "worker", now, nil)
		later := now.Add(2 * time.Minute)
		_, err := store.Renew(context.Background(), fixtureTable, lease, time.Minute, later)
		if !errors.Is(err, durablejob.ErrLeaseExpired) {
			t.Fatalf("renew error = %v, want ErrLeaseExpired", err)
		}
		if err := store.Update(context.Background(), fixtureTable, lease, []durablejob.Assignment{{Column: "payload_json", Value: "x"}}, nil, later); !errors.Is(err, durablejob.ErrLeaseExpired) {
			t.Fatalf("update error = %v, want ErrLeaseExpired", err)
		}
		if err := store.Retry(context.Background(), fixtureTable, lease, later, "x", "x", nil, later); !errors.Is(err, durablejob.ErrLeaseExpired) {
			t.Fatalf("retry error = %v, want ErrLeaseExpired", err)
		}
		if err := store.Finish(context.Background(), fixtureTable, lease, durablejob.OutcomeSucceeded, nil, later); !errors.Is(err, durablejob.ErrLeaseExpired) {
			t.Fatalf("finish error = %v, want ErrLeaseExpired", err)
		}
		if err := store.Fail(context.Background(), fixtureTable, lease, "x", "x", nil, later); !errors.Is(err, durablejob.ErrLeaseExpired) {
			t.Fatalf("fail error = %v, want ErrLeaseExpired", err)
		}
	})

	t.Run("terminal_cas_and_idempotency", func(t *testing.T) {
		db := open(t)
		store := newStore(t, db)
		now := time.Now().UTC()
		seed(t, db, "job-success", "alpha", "queued", nil)
		lease := claimNext(t, store, "worker", now, nil)
		if err := store.Finish(context.Background(), fixtureTable, lease, durablejob.OutcomeSucceeded, nil, now); err != nil {
			t.Fatalf("first finish: %v", err)
		}
		if err := store.Finish(context.Background(), fixtureTable, lease, durablejob.OutcomeSucceeded, nil, now); err != nil {
			t.Fatalf("idempotent finish: %v", err)
		}
		if err := store.Fail(context.Background(), fixtureTable, lease, "x", "x", nil, now); !errors.Is(err, durablejob.ErrTerminalConflict) {
			t.Fatalf("fail after success = %v, want ErrTerminalConflict", err)
		}
		if err := store.Finish(context.Background(), fixtureTable, lease, durablejob.OutcomeCancelled, nil, now); !errors.Is(err, durablejob.ErrTerminalConflict) {
			t.Fatalf("cancelled after success = %v, want ErrTerminalConflict", err)
		}

		seed(t, db, "job-retry", "alpha", "queued", nil)
		retryLease := claimNext(t, store, "worker", now, nil)
		next := now.Add(5 * time.Minute)
		if err := store.Retry(context.Background(), fixtureTable, retryLease, next, "transient", "try later", nil, now); err != nil {
			t.Fatalf("retry: %v", err)
		}
		if err := store.Retry(context.Background(), fixtureTable, retryLease, next.Add(time.Hour), "other", "other", nil, now); err != nil {
			t.Fatalf("idempotent retry: %v", err)
		}
		if _, err := store.ClaimNext(context.Background(), fixtureTable, durablejob.ClaimOptions{Owner: "worker", LeaseTTL: time.Minute, Now: now.Add(time.Minute), Filter: jobID("job-retry")}); !errors.Is(err, durablejob.ErrNoJob) {
			t.Fatalf("early retry claim = %v, want ErrNoJob", err)
		}
		second := claimNext(t, store, "worker", next, jobID("job-retry"))
		if second.Attempt != 2 || second.Epoch != 2 {
			t.Fatalf("retry claim = %+v", second)
		}
		if err := store.Fail(context.Background(), fixtureTable, second, "terminal", "stop", nil, next); err != nil {
			t.Fatalf("fail: %v", err)
		}
		if err := store.Fail(context.Background(), fixtureTable, second, "terminal", "stop", nil, next); err != nil {
			t.Fatalf("idempotent fail: %v", err)
		}
		if err := store.Finish(context.Background(), fixtureTable, second, durablejob.OutcomeSucceeded, nil, next); !errors.Is(err, durablejob.ErrTerminalConflict) {
			t.Fatalf("finish after fail = %v, want ErrTerminalConflict", err)
		}
	})

	t.Run("update_fences_business_fields", func(t *testing.T) {
		db := open(t)
		store := newStore(t, db)
		now := time.Now().UTC()
		seed(t, db, "job", "alpha", "queued", nil)
		lease := claimNext(t, store, "worker", now, nil)
		if err := store.Update(context.Background(), fixtureTable, lease, []durablejob.Assignment{{Column: "task_id", Value: "task-1"}, {Column: "payload_json", Value: `{"ok":true}`}}, nil, now); err != nil {
			t.Fatalf("update: %v", err)
		}
		var row fixtureJob
		if err := db.First(&row, "id = ?", "job").Error; err != nil {
			t.Fatal(err)
		}
		if row.TaskID != "task-1" || row.PayloadJSON != `{"ok":true}` {
			t.Fatalf("row = %+v", row)
		}
		if err := store.Update(context.Background(), fixtureTable, lease, []durablejob.Assignment{{Column: "status", Value: "succeeded"}}, nil, now); !errors.Is(err, durablejob.ErrInvalidTable) {
			t.Fatalf("core update = %v, want ErrInvalidTable", err)
		}
		if err := store.Update(context.Background(), fixtureTable, lease, []durablejob.Assignment{{Column: "task_id", Value: "task-2"}}, jobID("other"), now); !errors.Is(err, durablejob.ErrConditionNotMet) {
			t.Fatalf("filtered update = %v, want ErrConditionNotMet", err)
		}
	})

	t.Run("reap_expired_is_idempotent", func(t *testing.T) {
		db := open(t)
		store := newStore(t, db)
		now := time.Now().UTC()
		seed(t, db, "job", "alpha", "queued", nil)
		_ = claimNext(t, store, "worker", now, nil)
		later := now.Add(2 * time.Minute)
		count, err := store.ReapExpired(context.Background(), fixtureTable, later, 10)
		if err != nil {
			t.Fatalf("reap: %v", err)
		}
		if count != 1 {
			t.Fatalf("reap count = %d, want 1", count)
		}
		count, err = store.ReapExpired(context.Background(), fixtureTable, later, 10)
		if err != nil || count != 0 {
			t.Fatalf("second reap = %d, %v", count, err)
		}
		var row fixtureJob
		if err := db.First(&row, "id = ?", "job").Error; err != nil {
			t.Fatal(err)
		}
		if row.Status != "queued" || row.LeaseOwner != "" || row.LeaseExpiresAt != nil || row.LastErrorCode != "lease_expired" {
			t.Fatalf("reaped row = %+v", row)
		}
		second := claimNext(t, store, "worker", later, nil)
		if second.Attempt != 2 || second.Epoch != 2 {
			t.Fatalf("claim after reap = %+v", second)
		}
		count, err = store.ReapExpired(context.Background(), fixtureTable, later.Add(time.Second), 10)
		if err != nil || count != 0 {
			t.Fatalf("reap active lease = %d, %v", count, err)
		}
	})

	t.Run("contract_consumer_shortplay_like", func(t *testing.T) {
		db := open(t)
		store := newStore(t, db)
		now := time.Now().UTC()
		seed(t, db, "job-extract", "extract", "queued", nil)
		seed(t, db, "job-image", "asset_image", "queued", nil)
		lease := claimNext(t, store, "shortplay-worker", now, kind("extract"))
		if lease.JobID != "job-extract" {
			t.Fatalf("claimed %q, want job-extract", lease.JobID)
		}
		if err := store.Update(context.Background(), fixtureTable, lease, []durablejob.Assignment{{Column: "task_id", Value: "task-extract"}, {Column: "payload_json", Value: `{"cursor":1}`}}, kind("extract"), now); err != nil {
			t.Fatalf("bind task: %v", err)
		}
		if err := store.Finish(context.Background(), fixtureTable, lease, durablejob.OutcomeSucceeded, []durablejob.Assignment{{Column: "payload_json", Value: `{"cursor":2}`}}, now); err != nil {
			t.Fatalf("finish: %v", err)
		}
		assertRow(t, db, "job-extract", "succeeded", 1)
		assertRow(t, db, "job-image", "queued", 0)
	})
}

func openSQLite(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:durablejob-%d?mode=memory&cache=shared&_busy_timeout=5000&_txlock=immediate", time.Now().UnixNano())
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: dsn})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	prepare(t, db)
	return db
}

func openPostgres(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("CANVAS_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("CANVAS_TEST_POSTGRES_DSN is not set")
	}
	base, err := database.Open(database.Config{Driver: "postgres", DSN: dsn})
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	schema := fmt.Sprintf("durablejob_test_%d", time.Now().UnixNano())
	if err := base.Exec(`CREATE SCHEMA "` + schema + `"`).Error; err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		if err := base.Exec(`DROP SCHEMA IF EXISTS "` + schema + `" CASCADE`).Error; err != nil {
			t.Errorf("drop schema: %v", err)
		}
	})
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	db, err := database.Open(database.Config{Driver: "postgres", DSN: parsed.String()})
	if err != nil {
		t.Fatalf("open scoped postgres: %v", err)
	}
	prepare(t, db)
	return db
}

func prepare(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.AutoMigrate(&fixtureJob{}); err != nil {
		t.Fatalf("migrate fixture: %v", err)
	}
}

func newStore(t *testing.T, db *gorm.DB) *durablejob.Store {
	t.Helper()
	store, err := durablejob.New(db)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return store
}

func seed(t *testing.T, db *gorm.DB, id, kindValue, status string, next *time.Time) {
	t.Helper()
	row := fixtureJob{ID: id, Kind: kindValue, Status: status, NextAttemptAt: next, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("seed %s: %v", id, err)
	}
}

func claimNext(t *testing.T, store *durablejob.Store, owner string, now time.Time, filter durablejob.Filter) durablejob.Lease {
	t.Helper()
	lease, err := store.ClaimNext(context.Background(), fixtureTable, durablejob.ClaimOptions{Owner: owner, LeaseTTL: time.Minute, Now: now, Filter: filter})
	if err != nil {
		t.Fatalf("claim next: %v", err)
	}
	return lease
}

func kind(value string) durablejob.Filter {
	return func(query *gorm.DB) *gorm.DB { return query.Where("kind = ?", value) }
}

func jobID(value string) durablejob.Filter {
	return func(query *gorm.DB) *gorm.DB { return query.Where("id = ?", value) }
}

func assertRow(t *testing.T, db *gorm.DB, id, status string, attempts int) {
	t.Helper()
	var row fixtureJob
	if err := db.First(&row, "id = ?", id).Error; err != nil {
		t.Fatalf("read %s: %v", id, err)
	}
	if row.Status != status || row.Attempt != attempts {
		t.Fatalf("%s = status %q attempts %d, want %q/%d", id, row.Status, row.Attempt, status, attempts)
	}
}

func assertStale(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, durablejob.ErrStaleClaim) && !errors.Is(err, durablejob.ErrLeaseExpired) {
		t.Fatalf("error = %v, want stale claim or expired lease", err)
	}
}

func withTable(mutate func(*durablejob.Table)) durablejob.Table {
	table := fixtureTable
	table.Statuses.Claimable = append([]string(nil), fixtureTable.Statuses.Claimable...)
	table.OrderBy = append([]string(nil), fixtureTable.OrderBy...)
	mutate(&table)
	return table
}
