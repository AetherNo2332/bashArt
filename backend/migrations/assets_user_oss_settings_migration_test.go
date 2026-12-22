package migrations

import (
	"context"
	"strings"
	"testing"
)

// TestUserOSSSettings_ChecksIndexesAndAppendOnly runs the full migration set
// twice on a real SQLite database. The user_oss_settings table and its
// (user_id, created_at DESC) index are verified; the provider CHECK accepts the
// five user vendors and rejects anything else; the non-sensitive placement
// snapshot id and credential ciphertext columns take their empty defaults; and
// the append-only shape holds several rows for the same user, with the newest
// row first when ordered by created_at. The double apply is a no-op and the
// ledger records 00077 exactly once.
func TestUserOSSSettings_ChecksIndexesAndAppendOnly(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	for run := 1; run <= 2; run++ {
		if err := ApplyDialect(ctx, db, "sqlite"); err != nil {
			t.Fatalf("ApplyDialect run %d: %v", run, err)
		}
	}

	var tableName string
	if err := db.QueryRowContext(ctx,
		`SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'user_oss_settings'`).
		Scan(&tableName); err != nil {
		t.Fatalf("user_oss_settings table missing: %v", err)
	}

	cols := billingRedeemColumns(t, ctx, db, "user_oss_settings")
	for _, want := range []string{
		"id", "user_id", "version", "provider", "enabled",
		"location_id", "credentials_enc", "created_at", "updated_at",
	} {
		if !cols[want] {
			t.Fatalf("user_oss_settings columns = %v, want %q", cols, want)
		}
	}

	// The five user vendors are accepted; local is not a user choice and an
	// unknown vendor is rejected by the CHECK.
	for i, provider := range []string{"aliyun", "tencent", "qiniu", "volcengine", "s3"} {
		id := "oss-valid-" + string(rune('a'+i))
		if _, err := db.ExecContext(ctx,
			`INSERT INTO user_oss_settings (id, user_id, version, provider, created_at, updated_at)
			 VALUES (?, 'u1', 1, ?, '2026-12-21T00:00:00Z', '2026-12-21T00:00:00Z')`,
			id, provider); err != nil {
			t.Fatalf("insert provider %s: %v", provider, err)
		}
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO user_oss_settings (id, user_id, version, provider, created_at, updated_at)
		 VALUES ('oss-bad-provider', 'u1', 1, 'local', '2026-12-21T00:00:00Z', '2026-12-21T00:00:00Z')`); err == nil {
		t.Fatal("CHECK provider IN (...) was not enforced for 'local'")
	}

	// Append-only: two saved revisions for the same user coexist. The row that
	// omits location_id / credentials_enc / enabled takes the empty / 0 defaults.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO user_oss_settings (id, user_id, version, provider, created_at, updated_at)
		 VALUES ('oss-rev-1', 'u2', 1, 's3', '2026-12-20T00:00:00Z', '2026-12-20T00:00:00Z')`); err != nil {
		t.Fatalf("insert first revision: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO user_oss_settings (id, user_id, version, provider, enabled, location_id, credentials_enc, created_at, updated_at)
		 VALUES ('oss-rev-2', 'u2', 2, 'aliyun', 1, 'loc-user-1', 'enc:v1:secret', '2026-12-21T00:00:00Z', '2026-12-21T00:00:00Z')`); err != nil {
		t.Fatalf("insert second revision: %v", err)
	}

	var locationID, credentialsEnc string
	var enabled int
	if err := db.QueryRowContext(ctx,
		`SELECT location_id, credentials_enc, enabled FROM user_oss_settings WHERE id = 'oss-rev-1'`).
		Scan(&locationID, &credentialsEnc, &enabled); err != nil {
		t.Fatalf("read first revision defaults: %v", err)
	}
	if locationID != "" || credentialsEnc != "" || enabled != 0 {
		t.Fatalf("first revision defaults = location_id %q credentials_enc %q enabled %d, want '' '' 0",
			locationID, credentialsEnc, enabled)
	}

	// created_at DESC ordering: the newer revision resolves first for the user.
	rows, err := db.QueryContext(ctx,
		`SELECT id, version FROM user_oss_settings WHERE user_id = 'u2' ORDER BY created_at DESC`)
	if err != nil {
		t.Fatalf("query revisions: %v", err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var id string
		var version int
		if err := rows.Scan(&id, &version); err != nil {
			t.Fatalf("scan revision: %v", err)
		}
		got = append(got, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("revision rows: %v", err)
	}
	if len(got) != 2 || got[0] != "oss-rev-2" || got[1] != "oss-rev-1" {
		t.Fatalf("revision order = %v, want [oss-rev-2 oss-rev-1]", got)
	}

	// Index: (user_id, created_at DESC).
	idx := billingIndexSQL(t, ctx, db, "idx_user_oss_settings_user_created")
	if idx == "" ||
		!strings.Contains(idx, "user_id") || !strings.Contains(idx, "created_at") {
		t.Fatalf("user_created index = %q, want (user_id, created_at DESC)", idx)
	}

	// Ledger: 00077 recorded exactly once after the double apply.
	var ledgerRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '00077'`).
		Scan(&ledgerRows); err != nil || ledgerRows != 1 {
		t.Fatalf("00077 ledger rows = %d err %v, want 1", ledgerRows, err)
	}
}
