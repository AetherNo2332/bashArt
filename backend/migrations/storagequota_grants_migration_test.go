package migrations

import (
	"context"
	"strings"
	"testing"
)

// TestStoragequotaGrantsLedger_SchemaChecksIndexesAndIdempotency runs the full
// migration set twice on a real SQLite database: the ledger columns, the
// source/bytes CHECK constraints, the partial unique reference_key index, the
// (user_id, expires_at) index, and the single 00074 ledger row are all verified
// on the fresh schema.
func TestStoragequotaGrantsLedger_SchemaChecksIndexesAndIdempotency(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	for run := 1; run <= 2; run++ {
		if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
			t.Fatalf("ApplyDialect run %d: %v", run, err)
		}
	}

	cols := billingRedeemColumns(t, ctx, db, "user_storage_grants")
	for _, want := range []string{
		"id", "user_id", "source", "payment_order_id", "product_id", "product_name",
		"bytes", "duration_days", "starts_at", "expires_at", "revoked_at", "revoked_by",
		"revoke_reason", "reference_key", "note", "created_by", "created_at",
	} {
		if !cols[want] {
			t.Fatalf("user_storage_grants columns = %v, want %q", cols, want)
		}
	}

	// CHECK: source must be payment|admin; bytes must be > 0.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO user_storage_grants (id, user_id, source, bytes, starts_at, created_at)
		 VALUES ('bad-source', 'u1', 'evil', 100, 'now', 'now')`); err == nil {
		t.Fatal("CHECK source IN ('payment','admin') was not enforced")
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO user_storage_grants (id, user_id, source, bytes, starts_at, created_at)
		 VALUES ('bad-bytes', 'u1', 'admin', 0, 'now', 'now')`); err == nil {
		t.Fatal("CHECK bytes > 0 was not enforced")
	}

	// Unique reference_key: two real keys collide; two NULLs coexist.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO user_storage_grants (id, user_id, source, bytes, starts_at, created_at, reference_key)
		 VALUES ('g1', 'u1', 'payment', 100, 'now', 'now', 'rk-1')`); err != nil {
		t.Fatalf("insert first reference key: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO user_storage_grants (id, user_id, source, bytes, starts_at, created_at, reference_key)
		 VALUES ('g2', 'u1', 'payment', 100, 'now', 'now', 'rk-1')`); err == nil {
		t.Fatal("duplicate non-empty reference_key was accepted")
	}
	for _, id := range []string{"g3", "g4"} {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO user_storage_grants (id, user_id, source, bytes, starts_at, created_at)
			 VALUES (?, 'u1', 'admin', 100, 'now', 'now')`, id); err != nil {
			t.Fatalf("insert NULL reference_key row %s: %v", id, err)
		}
	}

	// Indexes: active-grant lookup on (user_id, expires_at); unique reference key.
	userExpires := billingIndexSQL(t, ctx, db, "idx_user_storage_grants_user_expires")
	if userExpires == "" || !strings.Contains(userExpires, "user_id") || !strings.Contains(userExpires, "expires_at") {
		t.Fatalf("user_id/expires_at index = %q, want columns user_id, expires_at", userExpires)
	}
	refIndex := billingIndexSQL(t, ctx, db, "idx_user_storage_grants_reference_key")
	if !strings.Contains(refIndex, "UNIQUE") || !strings.Contains(refIndex, "reference_key <> ''") {
		t.Fatalf("reference_key index = %q, want UNIQUE ... WHERE reference_key <> ''", refIndex)
	}

	// Ledger: 00074 recorded exactly once after the double apply.
	var ledgerRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '00074'`).Scan(&ledgerRows); err != nil || ledgerRows != 1 {
		t.Fatalf("00074 ledger rows = %d err %v, want 1", ledgerRows, err)
	}
}

// TestStoragequotaStatesAndReservations_Schema verifies the usage state and
// reservation tables created by 00074: their columns, defaults and indexes.
func TestStoragequotaStatesAndReservations_Schema(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("ApplyDialect: %v", err)
	}

	stateCols := billingRedeemColumns(t, ctx, db, "user_storage_states")
	for _, want := range []string{"user_id", "used_bytes", "over_limit_since", "updated_at"} {
		if !stateCols[want] {
			t.Fatalf("user_storage_states columns = %v, want %q", stateCols, want)
		}
	}

	resCols := billingRedeemColumns(t, ctx, db, "upload_reservations")
	for _, want := range []string{"id", "user_id", "size", "day", "upload_key", "expires_at", "created_at"} {
		if !resCols[want] {
			t.Fatalf("upload_reservations columns = %v, want %q", resCols, want)
		}
	}

	// Reservation defaults: an omitted upload_key takes the '' default.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO upload_reservations (id, user_id, size, day, expires_at, created_at)
		 VALUES ('r1', 'u1', 100, '2026-12-22', '2026-12-22T00:00:00Z', '2026-12-22T00:00:00Z')`); err != nil {
		t.Fatalf("insert reservation with defaults: %v", err)
	}

	for _, idx := range []string{
		"idx_upload_reservations_user_day",
		"idx_upload_reservations_expires_at",
		"idx_upload_reservations_user_upload_key",
	} {
		if stmt := billingIndexSQL(t, ctx, db, idx); stmt == "" {
			t.Fatalf("index %q missing", idx)
		}
	}
	uniqueRes := billingIndexSQL(t, ctx, db, "idx_upload_reservations_user_upload_key")
	if !strings.Contains(uniqueRes, "UNIQUE") || !strings.Contains(uniqueRes, "upload_key <> ''") {
		t.Fatalf("reservation upload_key index = %q, want UNIQUE ... WHERE upload_key <> ''", uniqueRes)
	}
}
