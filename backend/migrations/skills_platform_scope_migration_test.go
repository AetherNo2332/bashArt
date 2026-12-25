package migrations

import (
	"context"
	"testing"
)

// TestSkillsPlatformScopeMigration_ExpandsCheckAndPreservesRows verifies
// migration 00084 widens skill_agent_defaults.scope to accept 'platform' while
// keeping existing rows intact, rejecting unknown scopes, and re-running
// idempotently.
func TestSkillsPlatformScopeMigration_ExpandsCheckAndPreservesRows(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("ApplyDialect run 1: %v", err)
	}
	// Seed rows across all valid scopes including the new 'platform' scope.
	for _, scope := range []string{"global", "canvas", "drama", "platform"} {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO skill_agent_defaults (scope, skill_id, version_id, sort_order, enabled, revision, updated_by, updated_at)
			 VALUES (?, 'skill-1', 'v1', 1, 1, 1, 'admin-1', '2026-12-26T00:00:00Z')`, scope); err != nil {
			t.Fatalf("insert scope %q: %v", scope, err)
		}
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO skill_agent_defaults (scope, skill_id, version_id, sort_order, enabled, revision, updated_by, updated_at)
		 VALUES ('invalid', 'skill-1', 'v1', 1, 1, 1, 'admin-1', '2026-12-26T00:00:00Z')`); err == nil {
		t.Fatal("expected CHECK constraint to reject scope 'invalid'")
	}
	// Re-applying migrations must be idempotent and keep the platform row.
	if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("ApplyDialect run 2: %v", err)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM skill_agent_defaults WHERE scope = 'platform'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("platform default rows = %d err %v, want 1", count, err)
	}
	var ledgerRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '00084'`).Scan(&ledgerRows); err != nil || ledgerRows != 1 {
		t.Fatalf("00084 ledger rows = %d err %v, want 1", ledgerRows, err)
	}
}
