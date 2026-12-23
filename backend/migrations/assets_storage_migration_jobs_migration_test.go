package migrations

import (
	"context"
	"database/sql"
	"strings"
	"testing"
)

// TestStorageMigrationJobs_ChecksIndexesAndDefaults runs the full migration set
// twice on a real SQLite database. The storage_migration_jobs table and its
// columns are verified; the status CHECK accepts the four job states and
// rejects anything else; the unique (resource_id, target_location_id) index
// blocks a second queued move to the same target while allowing a different
// target or a different resource; the omitted columns take their empty / 0 /
// pending defaults; the claim and source-location lookup indexes exist. The
// double apply is a no-op and the ledger records 00078 exactly once.
func TestStorageMigrationJobs_ChecksIndexesAndDefaults(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	for run := 1; run <= 2; run++ {
		if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
			t.Fatalf("ApplyDialect run %d: %v", run, err)
		}
	}

	var tableName string
	if err := db.QueryRowContext(ctx,
		`SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'storage_migration_jobs'`).
		Scan(&tableName); err != nil {
		t.Fatalf("storage_migration_jobs table missing: %v", err)
	}

	cols := billingRedeemColumns(t, ctx, db, "storage_migration_jobs")
	for _, want := range []string{
		"id", "resource_id", "user_id", "source_location_id", "target_location_id",
		"source_object_key", "target_object_key", "status", "attempts", "lease_owner",
		"lease_expires_at", "next_attempt_at", "last_error", "created_at", "updated_at",
		"completed_at",
	} {
		if !cols[want] {
			t.Fatalf("storage_migration_jobs columns = %v, want %q", cols, want)
		}
	}

	// Valid job states are accepted; an unknown state is rejected by CHECK.
	for i, status := range []string{"running", "succeeded", "failed"} {
		id := "mig-status-" + string(rune('a'+i))
		if _, err := db.ExecContext(ctx,
			`INSERT INTO storage_migration_jobs (id, resource_id, source_location_id, target_location_id, status, next_attempt_at, created_at, updated_at)
			 VALUES (?, ?, 's1', 't1', ?, 'now', 'now', 'now')`,
			id, "r-status-"+string(rune('a'+i)), status); err != nil {
			t.Fatalf("insert status %s: %v", status, err)
		}
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO storage_migration_jobs (id, resource_id, source_location_id, target_location_id, status, next_attempt_at, created_at, updated_at)
		 VALUES ('mig-bad-status', 'r-bad', 's1', 't1', 'archived', 'now', 'now', 'now')`); err == nil {
		t.Fatal("CHECK status IN ('pending','running','succeeded','failed') was not enforced")
	}

	// Unique (resource_id, target_location_id): the same move to the same target
	// cannot be queued twice; a different target for the same resource, or the
	// same target for another resource, still coexist.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO storage_migration_jobs (id, resource_id, source_location_id, target_location_id, next_attempt_at, created_at, updated_at)
		 VALUES ('mig-1', 'r1', 's1', 't1', 'now', 'now', 'now')`); err != nil {
		t.Fatalf("insert first migration job: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO storage_migration_jobs (id, resource_id, source_location_id, target_location_id, next_attempt_at, created_at, updated_at)
		 VALUES ('mig-1-dup', 'r1', 's1', 't1', 'now', 'now', 'now')`); err == nil {
		t.Fatal("duplicate (resource_id, target_location_id) was accepted")
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO storage_migration_jobs (id, resource_id, source_location_id, target_location_id, next_attempt_at, created_at, updated_at)
		 VALUES ('mig-2', 'r1', 's1', 't2', 'now', 'now', 'now')`); err != nil {
		t.Fatalf("insert second target for the same resource: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO storage_migration_jobs (id, resource_id, source_location_id, target_location_id, next_attempt_at, created_at, updated_at)
		 VALUES ('mig-3', 'r2', 's1', 't1', 'now', 'now', 'now')`); err != nil {
		t.Fatalf("insert same target for another resource: %v", err)
	}

	// Defaults: the row omits every defaultable column; the read-back must
	// show pending / 0 / empty strings and a NULL lease_expires_at.
	var (
		userID, sourceKey, targetKey, status, leaseOwner, lastError, completedAt string
		attempts                                                                 int
		leaseExpiresAt                                                           sql.NullString
	)
	if err := db.QueryRowContext(ctx,
		`SELECT user_id, source_object_key, target_object_key, status, attempts, lease_owner, last_error, completed_at, lease_expires_at
		 FROM storage_migration_jobs WHERE id = 'mig-1'`).
		Scan(&userID, &sourceKey, &targetKey, &status, &attempts, &leaseOwner, &lastError, &completedAt, &leaseExpiresAt); err != nil {
		t.Fatalf("read defaults: %v", err)
	}
	if userID != "" || sourceKey != "" || targetKey != "" || leaseOwner != "" ||
		lastError != "" || completedAt != "" {
		t.Fatalf("empty defaults = user_id %q source_key %q target_key %q lease_owner %q last_error %q completed_at %q, want all ''",
			userID, sourceKey, targetKey, leaseOwner, lastError, completedAt)
	}
	if status != "pending" || attempts != 0 {
		t.Fatalf("status = %q attempts = %d, want 'pending' 0", status, attempts)
	}
	if leaseExpiresAt.Valid {
		t.Fatalf("lease_expires_at = %q, want NULL", leaseExpiresAt.String)
	}

	// Indexes: unique resource-target pair; claim queue; source-location lookup.
	targetIndex := billingIndexSQL(t, ctx, db, "idx_storage_migration_jobs_resource_target")
	if !strings.Contains(targetIndex, "UNIQUE") ||
		!strings.Contains(targetIndex, "resource_id") || !strings.Contains(targetIndex, "target_location_id") {
		t.Fatalf("resource_target index = %q, want UNIQUE (resource_id, target_location_id)", targetIndex)
	}
	claimIndex := billingIndexSQL(t, ctx, db, "idx_storage_migration_jobs_claim")
	if claimIndex == "" ||
		!strings.Contains(claimIndex, "status") || !strings.Contains(claimIndex, "next_attempt_at") {
		t.Fatalf("claim index = %q, want (status, next_attempt_at)", claimIndex)
	}
	sourceIndex := billingIndexSQL(t, ctx, db, "idx_storage_migration_jobs_source_location")
	if sourceIndex == "" || !strings.Contains(sourceIndex, "source_location_id") {
		t.Fatalf("source_location index = %q, want (source_location_id)", sourceIndex)
	}

	// Ledger: 00078 recorded exactly once after the double apply.
	var ledgerRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '00078'`).
		Scan(&ledgerRows); err != nil || ledgerRows != 1 {
		t.Fatalf("00078 ledger rows = %d err %v, want 1", ledgerRows, err)
	}
}
