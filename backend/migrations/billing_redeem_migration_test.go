package migrations

import (
	"context"
	"database/sql"
	"strings"
	"testing"
)

// billingRedeemColumns returns the real column names PRAGMA table_info reports
// for one SQLite table on an already-opened database.
func billingRedeemColumns(t *testing.T, ctx context.Context, db *sql.DB, table string) map[string]bool {
	t.Helper()
	rows, err := db.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		t.Fatalf("table_info %s: %v", table, err)
	}
	defer rows.Close()
	columns := map[string]bool{}
	for rows.Next() {
		var (
			cid        int
			name       string
			ctype      string
			notNull    int
			defaultVal any
			primaryKey int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &defaultVal, &primaryKey); err != nil {
			t.Fatalf("scan table_info %s: %v", table, err)
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("table_info %s rows: %v", table, err)
	}
	return columns
}

// billingIndexSQL returns the stored CREATE INDEX statement of one table index
// (empty when it does not exist).
func billingIndexSQL(t *testing.T, ctx context.Context, db *sql.DB, name string) string {
	t.Helper()
	var stmt string
	err := db.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type = 'index' AND name = ?`, name).Scan(&stmt)
	if err == sql.ErrNoRows {
		return ""
	}
	if err != nil {
		t.Fatalf("lookup index %s: %v", name, err)
	}
	return stmt
}

// TestBillingRedeemMigration_DoublesAsNoOpAndMovesTheSchema pins the 00072
// migration on a real SQLite database: ApplyDialect run twice is a no-op, the
// plaintext column and its unique index are gone, code_hash/code_suffix and the
// partial unique hash index exist, and redeem_batches gains expires_at.
func TestBillingRedeemMigration_DoublesAsNoOpAndMovesTheSchema(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	for run := 1; run <= 2; run++ {
		if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
			t.Fatalf("ApplyDialect run %d: %v", run, err)
		}
	}
	var ledgerRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '00072'`).Scan(&ledgerRows); err != nil {
		t.Fatalf("ledger count: %v", err)
	}
	if ledgerRows != 1 {
		t.Fatalf("00072 ledger rows = %d, want exactly 1 after a double apply", ledgerRows)
	}

	codeColumns := billingRedeemColumns(t, ctx, db, "redeem_codes")
	if codeColumns["code"] {
		t.Fatal("redeem_codes still has the plaintext code column after 00072")
	}
	if !codeColumns["code_hash"] || !codeColumns["code_suffix"] {
		t.Fatalf("redeem_codes columns = %v, want code_hash and code_suffix", codeColumns)
	}
	batchColumns := billingRedeemColumns(t, ctx, db, "redeem_batches")
	if !batchColumns["expires_at"] {
		t.Fatalf("redeem_batches columns = %v, want expires_at", batchColumns)
	}
	if got := billingIndexSQL(t, ctx, db, "idx_redeem_codes_code"); got != "" {
		t.Fatalf("plaintext index survived 00072: %q", got)
	}
	hashIndex := billingIndexSQL(t, ctx, db, "idx_redeem_codes_code_hash")
	if !strings.Contains(hashIndex, "UNIQUE") || !strings.Contains(hashIndex, "code_hash <> ''") {
		t.Fatalf("code_hash index = %q, want UNIQUE ... WHERE code_hash <> ''", hashIndex)
	}

	// The partial unique hash index allows many empty (legacy, fail-closed) rows
	// while refusing two rows with the same non-empty hash.
	if _, err := db.ExecContext(ctx, `INSERT INTO redeem_batches (id, created_by, code_count, amount_microcredits, note, created_at)
		VALUES ('mb', '', 2, 10, '', '2026-12-14T00:00:00Z')`); err != nil {
		t.Fatalf("insert batch: %v", err)
	}
	for _, id := range []string{"empty-1", "empty-2"} {
		if _, err := db.ExecContext(ctx, `INSERT INTO redeem_codes (id, batch_id, code_hash, code_suffix, amount_microcredits, created_at)
			VALUES (?, 'mb', '', '', 10, '2026-12-14T00:00:00Z')`, id); err != nil {
			t.Fatalf("insert empty-hash row %s: %v", id, err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO redeem_codes (id, batch_id, code_hash, code_suffix, amount_microcredits, created_at)
		VALUES ('h1', 'mb', 'hash-1', 'abcd', 10, '2026-12-14T00:00:00Z')`); err != nil {
		t.Fatalf("insert first real hash: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO redeem_codes (id, batch_id, code_hash, code_suffix, amount_microcredits, created_at)
		VALUES ('h2', 'mb', 'hash-1', 'abcd', 10, '2026-12-14T00:00:00Z')`); err == nil {
		t.Fatal("duplicate non-empty code_hash was accepted")
	}
}

// TestBillingRedeemMigration_DropsLegacyPlaintextWithoutBackfill simulates an
// existing row written before 00072: its plaintext code is not retained, no
// backfill invents a hash, and the row fails closed (code_hash = ”) instead of
// remaining claimable.
func TestBillingRedeemMigration_DropsLegacyPlaintextWithoutBackfill(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	all := mustAll(t)
	if _, err := db.ExecContext(ctx, createLedgerSQL); err != nil {
		t.Fatalf("create ledger: %v", err)
	}
	seenNew := false
	for _, migration := range all {
		if migration.Version >= "00072" {
			seenNew = true
			continue
		}
		if _, err := applySQLiteMigration(ctx, db, migration); err != nil {
			t.Fatalf("apply pre-00072 %s: %v", migration.File, err)
		}
	}
	if !seenNew {
		t.Fatal("00072 migration is not embedded")
	}
	legacyCode := "0123456789abcdef0123456789abcdef"
	legacyCode2 := "fedcba9876543210fedcba9876543210"
	if _, err := db.ExecContext(ctx, `INSERT INTO redeem_batches (id, created_by, code_count, amount_microcredits, note, created_at)
		VALUES ('legacy-batch', 'admin', 2, 100, 'legacy', '2026-12-14T00:00:00Z')`); err != nil {
		t.Fatalf("insert legacy batch: %v", err)
	}
	for i, id := range []string{"legacy-1", "legacy-2"} {
		code := legacyCode
		if i == 1 {
			code = legacyCode2
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO redeem_codes (id, batch_id, code, amount_microcredits, created_at)
			VALUES (?, 'legacy-batch', ?, 100, '2026-12-14T00:00:00Z')`, id, code); err != nil {
			t.Fatalf("insert legacy code %s: %v", id, err)
		}
	}

	if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("ApplyDialect after legacy rows: %v", err)
	}
	if billingRedeemColumns(t, ctx, db, "redeem_codes")["code"] {
		t.Fatal("legacy plaintext column survived 00072")
	}
	var (
		hash, suffix string
		count        int
	)
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM redeem_codes WHERE batch_id = 'legacy-batch' AND code_hash = '' AND code_suffix = ''`).Scan(&count); err != nil {
		t.Fatalf("legacy row count: %v", err)
	}
	if count != 2 {
		t.Fatalf("legacy rows with empty hash/suffix = %d, want 2 (no backfill, fail closed)", count)
	}
	if err := db.QueryRowContext(ctx, `SELECT code_hash, code_suffix FROM redeem_codes WHERE id = 'legacy-1'`).Scan(&hash, &suffix); err != nil {
		t.Fatalf("read legacy row: %v", err)
	}
	if hash != "" || suffix != "" {
		t.Fatalf("legacy row = hash %q suffix %q, want empty (no plaintext backfill)", hash, suffix)
	}
	// The legacy plaintext must not remain anywhere in the row.
	rows, err := db.QueryContext(ctx, `SELECT id || '|' || batch_id || '|' || code_hash || '|' || code_suffix || '|' ||
		redeemed_by || '|' || COALESCE(redeemed_at, '') || '|' || created_at || '|' || disabled_at || '|' || disabled_by
		FROM redeem_codes WHERE batch_id = 'legacy-batch'`)
	if err != nil {
		t.Fatalf("dump legacy rows: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var row string
		if err := rows.Scan(&row); err != nil {
			t.Fatalf("scan legacy dump: %v", err)
		}
		if strings.Contains(row, legacyCode) || strings.Contains(row, legacyCode2) {
			t.Fatalf("legacy plaintext is still stored: %q", row)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("legacy dump rows: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '00072'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("00072 ledger rows = %d err %v, want 1", count, err)
	}
}
