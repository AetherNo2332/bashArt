package migrations

import (
	"context"
	"testing"
)

// TestAuditMigration_SnapshotColumns checks 00084_audit.sql on a real SQLite
// database: the three append-time snapshot columns exist with empty-string
// defaults, the migration is embedded and recorded exactly once after a double
// apply, and an existing row written without snapshots keeps empty columns
// rather than NULL.
func TestAuditMigration_SnapshotColumns(t *testing.T) {
	ctx := context.Background()

	embedded := map[string]bool{}
	for _, migration := range mustAll(t) {
		if migration.Name == "audit" {
			embedded[migration.Version] = true
		}
	}
	if !embedded["00084"] {
		t.Fatal("00084_audit.sql is not embedded")
	}

	db := openSQLite(t)
	for run := 1; run <= 2; run++ {
		if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
			t.Fatalf("ApplyDialect run %d: %v", run, err)
		}
	}

	cols := billingRedeemColumns(t, ctx, db, "admin_audit_events")
	for _, want := range []string{"snapshot_username", "snapshot_display_name", "snapshot_account"} {
		if !cols[want] {
			t.Fatalf("admin_audit_events columns = %v, want %q", cols, want)
		}
	}

	// A legacy-style row (no snapshot supplied) keeps empty-string defaults.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO admin_audit_events (id, actor_user_id, action, target_type, created_at)
		 VALUES ('audit-defaults', 'u1', 'x', 'user', '2026-12-24T00:00:00Z')`); err != nil {
		t.Fatalf("insert row with defaults: %v", err)
	}
	var username, displayName, account string
	if err := db.QueryRowContext(ctx,
		`SELECT snapshot_username, snapshot_display_name, snapshot_account
		 FROM admin_audit_events WHERE id = 'audit-defaults'`).
		Scan(&username, &displayName, &account); err != nil {
		t.Fatalf("read snapshot defaults: %v", err)
	}
	if username != "" || displayName != "" || account != "" {
		t.Fatalf("snapshot defaults = %q %q %q, want empty strings", username, displayName, account)
	}

	var ledgerRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '00084'`).
		Scan(&ledgerRows); err != nil {
		t.Fatalf("ledger count: %v", err)
	}
	if ledgerRows != 1 {
		t.Fatalf("00084 ledger rows = %d, want exactly 1 after a double apply", ledgerRows)
	}
}
