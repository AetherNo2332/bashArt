package migrations

import (
	"context"
	"strings"
	"testing"
)

// TestResourcesLocationBinding_LegacyRowBackfill applies every migration before
// 00076, seeds a pre-00076 resources row (no storage_location_id written), then
// runs 00076. The bound location column must take its backfill default ''
// (unbound), which marks the row for legacy resolution rather than a verified
// location.
func TestResourcesLocationBinding_LegacyRowBackfill(t *testing.T) {
	ctx := context.Background()
	all := mustAll(t)
	db := openSQLite(t)
	if _, err := db.ExecContext(ctx, createLedgerSQL); err != nil {
		t.Fatalf("create ledger: %v", err)
	}
	seenNew := false
	for _, migration := range all {
		if migration.Version >= "00076" {
			seenNew = true
			continue
		}
		if _, err := applySQLiteMigration(ctx, db, migration); err != nil {
			t.Fatalf("apply pre-00076 %s: %v", migration.File, err)
		}
	}
	if !seenNew {
		t.Fatal("00076 migration is not embedded")
	}

	// Legacy row: pre-00076 resources schema; the storage_location_id column is
	// not written by the caller.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO resources (id, user_id, upload_key, created_at, updated_at)
		 VALUES ('legacy-loc-1', 'u1', '', '2026-12-21T00:00:00Z', '2026-12-21T00:00:00Z')`); err != nil {
		t.Fatalf("insert legacy resource: %v", err)
	}

	if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("ApplyDialect after legacy rows: %v", err)
	}

	var locationID string
	if err := db.QueryRowContext(ctx,
		`SELECT storage_location_id FROM resources WHERE id = 'legacy-loc-1'`).
		Scan(&locationID); err != nil {
		t.Fatalf("read legacy row binding: %v", err)
	}
	if locationID != "" {
		t.Fatalf("legacy row storage_location_id = %q, want '' (unbound)", locationID)
	}

	// The ledger records 00076 exactly once.
	var ledgerRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '00076'`).
		Scan(&ledgerRows); err != nil || ledgerRows != 1 {
		t.Fatalf("00076 ledger rows = %d err %v, want 1", ledgerRows, err)
	}
}

// TestAssetsLocations_ChecksAndIndexes runs the full migration set twice on a
// real SQLite database: the storage_locations columns, the resources binding
// column, the scope CHECK, the unique (scope, owner_id, provider,
// location_digest) index, the active lookup index, and the resources binding
// index are all verified; a location can be written and bound to a resource.
func TestAssetsLocations_ChecksAndIndexes(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	for run := 1; run <= 2; run++ {
		if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
			t.Fatalf("ApplyDialect run %d: %v", run, err)
		}
	}

	// storage_locations table and its columns exist.
	var tableName string
	if err := db.QueryRowContext(ctx,
		`SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'storage_locations'`).
		Scan(&tableName); err != nil {
		t.Fatalf("storage_locations table missing: %v", err)
	}

	locCols := billingRedeemColumns(t, ctx, db, "storage_locations")
	for _, want := range []string{
		"id", "scope", "owner_id", "provider", "bucket", "location_digest", "value_json",
		"tested_digest", "tested_at", "active", "created_at", "updated_at",
	} {
		if !locCols[want] {
			t.Fatalf("storage_locations columns = %v, want %q", locCols, want)
		}
	}

	// The resources binding column exists on the legacy facts table.
	resCols := billingRedeemColumns(t, ctx, db, "resources")
	if !resCols["storage_location_id"] {
		t.Fatalf("resources columns = %v, want storage_location_id", resCols)
	}

	// Valid scope values are accepted; an invalid scope is rejected by CHECK.
	for i, scope := range []string{"platform", "user"} {
		id := "loc-valid-" + string(rune('a'+i))
		if _, err := db.ExecContext(ctx,
			`INSERT INTO storage_locations (id, scope, owner_id, provider, location_digest, created_at, updated_at)
			 VALUES (?, ?, ?, 's3', 'dig-valid-', 'now', 'now')`,
			id, scope, "u1"); err != nil {
			t.Fatalf("insert scope %s: %v", scope, err)
		}
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO storage_locations (id, scope, owner_id, provider, location_digest, created_at, updated_at)
		 VALUES ('loc-bad-scope', 'team', 'u1', 's3', 'dig-bad', 'now', 'now')`); err == nil {
		t.Fatal("CHECK scope IN ('platform','user') was not enforced")
	}

	// Unique (scope, owner_id, provider, location_digest): an identical snapshot
	// collides; a different digest on the same scope/owner/provider coexists.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO storage_locations (id, scope, owner_id, provider, location_digest, active, created_at, updated_at)
		 VALUES ('loc-p1', 'platform', '', 's3', 'dig-p1', 1, 'now', 'now')`); err != nil {
		t.Fatalf("insert first platform location: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO storage_locations (id, scope, owner_id, provider, location_digest, active, created_at, updated_at)
		 VALUES ('loc-p1-dup', 'platform', '', 's3', 'dig-p1', 0, 'now', 'now')`); err == nil {
		t.Fatal("duplicate (scope, owner_id, provider, location_digest) was accepted")
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO storage_locations (id, scope, owner_id, provider, location_digest, active, created_at, updated_at)
		 VALUES ('loc-p2', 'platform', '', 's3', 'dig-p2', 0, 'now', 'now')`); err != nil {
		t.Fatalf("insert second digest platform location: %v", err)
	}

	// Indexes: unique snapshot fingerprint; active lookup; resources binding.
	digestIndex := billingIndexSQL(t, ctx, db, "idx_storage_locations_scope_owner_provider_digest")
	if !strings.Contains(digestIndex, "UNIQUE") ||
		!strings.Contains(digestIndex, "scope") || !strings.Contains(digestIndex, "owner_id") ||
		!strings.Contains(digestIndex, "provider") || !strings.Contains(digestIndex, "location_digest") {
		t.Fatalf("digest index = %q, want UNIQUE (scope, owner_id, provider, location_digest)", digestIndex)
	}
	activeIndex := billingIndexSQL(t, ctx, db, "idx_storage_locations_scope_owner_active")
	if activeIndex == "" ||
		!strings.Contains(activeIndex, "scope") || !strings.Contains(activeIndex, "owner_id") ||
		!strings.Contains(activeIndex, "active") {
		t.Fatalf("active index = %q, want (scope, owner_id, active)", activeIndex)
	}
	resIndex := billingIndexSQL(t, ctx, db, "idx_resources_storage_location")
	if resIndex == "" || !strings.Contains(resIndex, "storage_location_id") {
		t.Fatalf("resources binding index = %q, want storage_location_id", resIndex)
	}

	// A location can be written and bound to a resource; the binding round-trips.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO resources (id, user_id, storage_location_id, created_at, updated_at)
		 VALUES ('res-bound-1', 'u1', 'loc-p1', 'now', 'now')`); err != nil {
		t.Fatalf("insert bound resource: %v", err)
	}
	var boundID string
	if err := db.QueryRowContext(ctx,
		`SELECT storage_location_id FROM resources WHERE id = 'res-bound-1'`).
		Scan(&boundID); err != nil {
		t.Fatalf("read bound resource: %v", err)
	}
	if boundID != "loc-p1" {
		t.Fatalf("bound resource storage_location_id = %q, want %q", boundID, "loc-p1")
	}

	// Ledger: 00076 recorded exactly once after the double apply.
	var ledgerRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '00076'`).
		Scan(&ledgerRows); err != nil || ledgerRows != 1 {
		t.Fatalf("00076 ledger rows = %d err %v, want 1", ledgerRows, err)
	}
}

// TestAssetsLocations_BucketColumn pins migration 00096: the typed bucket
// column exists on storage_locations, legacy rows keep the empty default ''
// (the value_json snapshot remains the read fallback), a rewritten row
// round-trips its bucket, and the ledger records 00096 exactly once.
// This locks the data fact (column presence and default), not a behaviour.
func TestAssetsLocations_BucketColumn(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	for run := 1; run <= 2; run++ {
		if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
			t.Fatalf("ApplyDialect run %d: %v", run, err)
		}
	}

	locCols := billingRedeemColumns(t, ctx, db, "storage_locations")
	if !locCols["bucket"] {
		t.Fatalf("storage_locations columns = %v, want bucket", locCols)
	}

	// Legacy row written before the typed column: the bucket fact still lives only
	// in value_json, so the column keeps its empty default, never a fabricated name.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO storage_locations (id, scope, owner_id, provider, location_digest, value_json, active, created_at, updated_at)
		 VALUES ('loc-legacy-bucket', 'platform', '', 'oss-cn', 'dig-legacy', '{"bucket":"legacy-doc-bucket"}', 1, 'now', 'now')`); err != nil {
		t.Fatalf("insert legacy location: %v", err)
	}
	var legacyBucket string
	if err := db.QueryRowContext(ctx,
		`SELECT bucket FROM storage_locations WHERE id = 'loc-legacy-bucket'`).Scan(&legacyBucket); err != nil {
		t.Fatalf("read legacy bucket: %v", err)
	}
	if legacyBucket != "" {
		t.Fatalf("legacy row bucket = %q, want '' (column default, JSON fallback on read)", legacyBucket)
	}

	// Rewritten snapshot: the typed column round-trips the recorded bucket.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO storage_locations (id, scope, owner_id, provider, bucket, location_digest, active, created_at, updated_at)
		 VALUES ('loc-typed-bucket', 'platform', '', 'oss-cn', 'typed-bucket', 'dig-typed', 1, 'now', 'now')`); err != nil {
		t.Fatalf("insert typed location: %v", err)
	}
	var typedBucket string
	if err := db.QueryRowContext(ctx,
		`SELECT bucket FROM storage_locations WHERE id = 'loc-typed-bucket'`).Scan(&typedBucket); err != nil {
		t.Fatalf("read typed bucket: %v", err)
	}
	if typedBucket != "typed-bucket" {
		t.Fatalf("typed bucket = %q, want %q", typedBucket, "typed-bucket")
	}

	var ledgerRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '00096'`).
		Scan(&ledgerRows); err != nil || ledgerRows != 1 {
		t.Fatalf("00096 ledger rows = %d err %v, want 1", ledgerRows, err)
	}
}
