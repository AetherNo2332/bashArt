package migrations

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// TestResourcesFactColumns_LegacyRowBackfill applies every migration before
// 00075, seeds a pre-00075 resources row (no fact columns written), then runs
// 00075. The new columns must take their backfill defaults: empty string for
// mime_type/provider/bucket/public_url, 0 for size_bytes, 'ready' for status.
func TestResourcesFactColumns_LegacyRowBackfill(t *testing.T) {
	ctx := context.Background()
	all := mustAll(t)
	db := openSQLite(t)
	if _, err := db.ExecContext(ctx, createLedgerSQL); err != nil {
		t.Fatalf("create ledger: %v", err)
	}
	seenNew := false
	for _, migration := range all {
		if migration.Version >= "00075" {
			seenNew = true
			continue
		}
		if _, err := applySQLiteMigration(ctx, db, migration); err != nil {
			t.Fatalf("apply pre-00075 %s: %v", migration.File, err)
		}
	}
	if !seenNew {
		t.Fatal("00075 migration is not embedded")
	}

	// Legacy row: pre-00075 resources schema; none of the 00075 fact columns is
	// written by the caller.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO resources (id, user_id, upload_key, created_at, updated_at)
		 VALUES ('legacy-1', 'u1', '', '2026-12-20T00:00:00Z', '2026-12-20T00:00:00Z')`); err != nil {
		t.Fatalf("insert legacy resource: %v", err)
	}

	if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("ApplyDialect after legacy rows: %v", err)
	}

	var mime, provider, bucket, publicURL, status string
	var sizeBytes int64
	if err := db.QueryRowContext(ctx,
		`SELECT mime_type, size_bytes, provider, bucket, public_url, status
		 FROM resources WHERE id = 'legacy-1'`).
		Scan(&mime, &sizeBytes, &provider, &bucket, &publicURL, &status); err != nil {
		t.Fatalf("read legacy row facts: %v", err)
	}
	if mime != "" || provider != "" || bucket != "" || publicURL != "" {
		t.Fatalf("legacy row empty facts = mime %q provider %q bucket %q public_url %q, want all empty",
			mime, provider, bucket, publicURL)
	}
	if sizeBytes != 0 {
		t.Fatalf("legacy row size_bytes = %d, want 0", sizeBytes)
	}
	if status != "ready" {
		t.Fatalf("legacy row status = %q, want 'ready'", status)
	}

	// The ledger records 00075 exactly once.
	var ledgerRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '00075'`).
		Scan(&ledgerRows); err != nil || ledgerRows != 1 {
		t.Fatalf("00075 ledger rows = %d err %v, want 1", ledgerRows, err)
	}
}

// TestResourcesFactColumns_ChecksAndIndex runs the full migration set twice on a
// real SQLite database: the six fact columns exist, every CHECK-valid status
// value writes, an invalid status is rejected, and the (provider, status) index
// is present.
func TestResourcesFactColumns_ChecksAndIndex(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	for run := 1; run <= 2; run++ {
		if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
			t.Fatalf("ApplyDialect run %d: %v", run, err)
		}
	}

	cols := billingRedeemColumns(t, ctx, db, "resources")
	for _, want := range []string{
		"mime_type", "size_bytes", "provider", "bucket", "public_url", "status",
	} {
		if !cols[want] {
			t.Fatalf("resources columns = %v, want %q", cols, want)
		}
	}

	// Valid status values are accepted; the other fact columns write freely.
	for i, status := range []string{"ready", "uploading", "blocked"} {
		id := fmt.Sprintf("r-valid-%d", i)
		if _, err := db.ExecContext(ctx,
			`INSERT INTO resources (id, user_id, status, mime_type, size_bytes, provider, bucket, public_url, created_at, updated_at)
			 VALUES (?, 'u1', ?, ?, ?, ?, ?, ?, 'now', 'now')`,
			id, status, "image/png", int64(1024), "s3", "bk", "https://example/obj"); err != nil {
			t.Fatalf("insert status %s: %v", status, err)
		}
	}

	// An invalid status must be rejected by the CHECK constraint.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO resources (id, user_id, status, created_at, updated_at)
		 VALUES ('r-bad', 'u1', 'archived', 'now', 'now')`); err == nil {
		t.Fatal("CHECK status IN ('ready','uploading','blocked') was not enforced")
	}

	// Index on (provider, status) exists.
	idx := billingIndexSQL(t, ctx, db, "idx_resources_provider_status")
	if idx == "" || !strings.Contains(idx, "provider") || !strings.Contains(idx, "status") {
		t.Fatalf("provider/status index = %q, want columns provider, status", idx)
	}
}
