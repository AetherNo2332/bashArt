package migrations

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func openSQLite(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	// modernc's :memory: database is per-connection; a single connection makes the
	// schema visible to every later query in the test.
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestSplitStatements(t *testing.T) {
	script := `-- comment; with a semicolon
CREATE TABLE a (id TEXT);
CREATE TABLE b (note TEXT DEFAULT 'semi;colon');
CREATE TABLE c (quote TEXT DEFAULT 'it''s; fine');
`
	got := SplitStatements(script)
	if len(got) != 3 {
		t.Fatalf("statements = %d: %#v", len(got), got)
	}
	if !strings.Contains(got[1], "semi;colon") {
		t.Fatalf("string literal was split: %q", got[1])
	}
	if !strings.Contains(got[2], "it''s; fine") {
		t.Fatalf("escaped quote was split: %q", got[2])
	}
}

func TestAll_IsOrderedAndUnique(t *testing.T) {
	all, err := All()
	if err != nil {
		t.Fatalf("all: %v", err)
	}
	if len(all) != 10 {
		t.Fatalf("migrations = %d, want 10", len(all))
	}
	wantNames := []string{"audit", "policysettings", "identity", "assets", "billing", "channeladmin", "logicalmodel", "generation", "task", "workbench"}
	for i, migration := range all {
		if migration.Name != wantNames[i] {
			t.Fatalf("migration %d = %q, want %q", i, migration.Name, wantNames[i])
		}
		if len(SplitStatements(migration.SQL)) == 0 {
			t.Fatalf("migration %s has no statements", migration.File)
		}
	}
}

func TestApply_CreatesEveryTableOnSQLite(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	if err := Apply(ctx, db); err != nil {
		t.Fatalf("apply: %v", err)
	}
	for _, table := range []string{
		"admin_audit_events", "system_settings",
		"users", "auth_sessions", "user_identities", "oauth_states", "verification_codes", "email_logs",
		"resources", "resource_deletion_jobs", "resource_offload_jobs", "upload_reservations",
		"chunk_upload_sessions", "user_storage_grants", "user_storage_states",
		"asset_folders", "assets", "asset_versions", "asset_representations",
		"credit_accounts", "credit_ledger_entries", "billing_orders", "redeem_batches", "redeem_codes",
		"model_pricings", "topup_products", "payment_provider_configs", "payment_orders",
		"payment_notifications", "payment_reconciliation_runs", "payment_reconciliation_items",
		"referral_profiles", "referral_bindings", "referral_commissions",
		"model_channels", "channel_models", "channel_model_price_tiers", "api_call_logs",
		"logical_models", "logical_model_revisions", "logical_model_routes",
		"logical_model_price_skus", "route_attempts", "user_groups", "user_group_channels",
		"generation_capability_cache",
		"tasks", "task_control_bindings", "task_idempotency", "task_text_deltas", "task_logs",
		"workbench_tools", "workbench_presets", "workbench_submissions",
		"schema_migrations",
	} {
		var name string
		err := db.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&name)
		if err != nil {
			t.Errorf("table %q missing: %v", table, err)
		}
	}
	var version string
	if err := db.QueryRowContext(ctx, `SELECT version FROM schema_migrations ORDER BY version DESC LIMIT 1`).Scan(&version); err != nil {
		t.Fatalf("ledger: %v", err)
	}
	if version != "00010" {
		t.Fatalf("last version = %q", version)
	}
}

func TestApply_IsIdempotent(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	if err := Apply(ctx, db); err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if err := Apply(ctx, db); err != nil {
		t.Fatalf("second apply must be a no-op: %v", err)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 10 {
		t.Fatalf("ledger rows = %d, want 10", count)
	}
}

func TestRebind_PostgresAndSQLitePlaceholders(t *testing.T) {
	qmark := `UPDATE t SET a = ?, b = ?, note = 'why? still literal' WHERE id = ?`
	if got := Rebind(qmark, "sqlite"); got != qmark {
		t.Fatalf("sqlite changed the statement: %q", got)
	}
	want := `UPDATE t SET a = $1, b = $2, note = 'why? still literal' WHERE id = $3`
	if got := Rebind(qmark, "postgres"); got != want {
		t.Fatalf("postgres rebind = %q, want %q", got, want)
	}
	already := `SELECT $1, '$2'`
	if got := Rebind(already, "postgres"); got != already {
		t.Fatalf("already numbered statement changed: %q", got)
	}
}

// TestUniqueIndexesIgnoreEmptyValues pins the P0 fix: a partial unique index must
// let many rows carry "" while still rejecting real duplicates. This is exactly
// the old-schema bug (a second user without an email used to collide).
func TestUniqueIndexesIgnoreEmptyValues(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	if err := Apply(ctx, db); err != nil {
		t.Fatalf("apply: %v", err)
	}
	for i, id := range []string{"u1", "u2"} {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO users (id, username, email, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			id, "", "", "2026-12-14T00:00:00Z", "2026-12-14T00:00:00Z"); err != nil {
			t.Fatalf("empty email insert %d must succeed: %v", i, err)
		}
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO users (id, username, email, created_at, updated_at) VALUES ('u3','', 'dup@example.com','2026-12-14T00:00:00Z','2026-12-14T00:00:00Z')`); err != nil {
		t.Fatalf("first real email: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO users (id, username, email, created_at, updated_at) VALUES ('u4','', 'dup@example.com','2026-12-14T00:00:00Z','2026-12-14T00:00:00Z')`); err == nil {
		t.Fatal("duplicate real email was accepted")
	}

	for i, id := range []string{"r1", "r2"} {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO resources (id, user_id, upload_key, created_at, updated_at) VALUES (?, 'u1', '', 'now', 'now')`, id); err != nil {
			t.Fatalf("empty upload_key insert %d must succeed: %v", i, err)
		}
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO resources (id, user_id, upload_key, created_at, updated_at) VALUES ('r3','u1','k1','now','now')`); err != nil {
		t.Fatalf("first real upload key: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO resources (id, user_id, upload_key, created_at, updated_at) VALUES ('r4','u1','k1','now','now')`); err == nil {
		t.Fatal("duplicate upload key was accepted")
	}

	for i, id := range []string{"l1", "l2"} {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO credit_ledger_entries (id, user_id, entry_type, amount_microcredits, available_after, reserved_after, reference_key, created_at)
			 VALUES (?, 'u1', 'admin_grant', 1, 1, 0, '', 'now')`, id); err != nil {
			t.Fatalf("empty reference_key insert %d must succeed: %v", i, err)
		}
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO credit_ledger_entries (id, user_id, entry_type, amount_microcredits, available_after, reserved_after, reference_key, created_at)
		 VALUES ('l3','u1','admin_grant',1,1,0,'ref-1','now')`); err != nil {
		t.Fatalf("first reference key: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO credit_ledger_entries (id, user_id, entry_type, amount_microcredits, available_after, reserved_after, reference_key, created_at)
		 VALUES ('l4','u1','admin_grant',1,1,0,'ref-1','now')`); err == nil {
		t.Fatal("duplicate reference key was accepted")
	}
}
