//go:build pg_live

package assembly_test

// PostgreSQL 17 live coverage for the governance hooks wired through the real
// composition root: an admin billing write, a policysettings write and an assets
// delete must each commit their business row together with one admin_audit_events
// row, and a failing audit INSERT (injected by a real BEFORE INSERT trigger)
// must roll the business write back.
//
// Run (dedicated test database; newPGGraph resets the public schema):
//
//	BASHART_TEST_PG_DSN=postgres://postgres:postgres@127.0.0.1:5432/bashart_slice1_test?sslmode=disable \
//	  go test -tags pg_live -p 1 ./assembly -run '^TestPG_Live_(AdminGrant|Policysettings|AssetsDelete)' -count=1 -v

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math/big"
	"testing"

	policysettingsapi "bashart/backend/capability/policysettings/api"
	"bashart/backend/foundation/requestmeta"
)

const pgAuditFailFunction = `CREATE OR REPLACE FUNCTION bashart_audit_fail() RETURNS trigger AS $$
BEGIN
  RAISE EXCEPTION 'audit-fail';
END;
$$ LANGUAGE plpgsql`

func pgAuditCount(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", query, err)
	}
	return n
}

// installPGAuditFailure makes every INSERT into admin_audit_events fail on the
// real database. The caller must call dropPGAuditFailure (or rely on the test's
// schema reset) before expecting writes to succeed again.
func installPGAuditFailure(t *testing.T, db *sql.DB) {
	t.Helper()
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, pgAuditFailFunction); err != nil {
		t.Fatalf("create audit-fail function: %v", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER audit_fail BEFORE INSERT ON admin_audit_events
		FOR EACH ROW EXECUTE FUNCTION bashart_audit_fail()`); err != nil {
		t.Fatalf("create audit-fail trigger: %v", err)
	}
}

func dropPGAuditFailure(t *testing.T, db *sql.DB) {
	t.Helper()
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `DROP TRIGGER IF EXISTS audit_fail ON admin_audit_events`); err != nil {
		t.Fatalf("drop audit-fail trigger: %v", err)
	}
	if _, err := db.ExecContext(ctx, `DROP FUNCTION IF EXISTS bashart_audit_fail()`); err != nil {
		t.Fatalf("drop audit-fail function: %v", err)
	}
}

// TestPG_Live_AdminGrantAuditSameTx: POST-equivalent AdminGrant through the real
// graph writes exactly one audit row with the operator, target, reason and
// correlation ids, and the balance moves in the same transaction.
func TestPG_Live_AdminGrantAuditSameTx(t *testing.T) {
	// Bind a fixed pair of request/trace ids on the harness context. The audit
	// write side fills RequestID/TraceID from this ctx (requestmeta single source);
	// the retired journal fallback no longer mints or copies an entry id, so an
	// unbound ctx would record empty correlation instead of a non-empty pair.
	ctx := requestmeta.Bind(context.Background(), "pg-live-req", "pg-live-trace")
	g := newPGGraph(t)

	account, err := g.graph.Billing.AdminGrant(ctx, g.admin.UserID, g.user.UserID, *big.NewInt(1000), "pg live grant")
	if err != nil {
		t.Fatalf("admin grant: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != 1000 {
		t.Fatalf("available after grant = %s, want 1000", account.AvailableMicrocredits.String())
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM admin_audit_events WHERE action = 'billing.admin_grant' AND target_id = $1`, g.user.UserID); got != 1 {
		t.Fatalf("admin_grant audit rows = %d, want 1", got)
	}
	var actor, targetType, targetID, summary, reason, requestID, traceID, metadata string
	if err := g.db.QueryRowContext(ctx, `SELECT actor_user_id, target_type, target_id, summary, reason, request_id, trace_id, metadata_json
		FROM admin_audit_events WHERE action = 'billing.admin_grant' AND target_id = $1`, g.user.UserID).
		Scan(&actor, &targetType, &targetID, &summary, &reason, &requestID, &traceID, &metadata); err != nil {
		t.Fatalf("read audit row: %v", err)
	}
	if actor != g.admin.UserID || targetType != "billing_user" || targetID != g.user.UserID {
		t.Fatalf("audit identity = %q / %q / %q", actor, targetType, targetID)
	}
	if summary != fmt.Sprintf("admin grant 1000 microcredits to %s", g.user.UserID) || reason != "pg live grant" {
		t.Fatalf("audit text = %q / %q", summary, reason)
	}
	if requestID != "pg-live-req" || traceID != "pg-live-trace" {
		t.Fatalf("correlation ids = %q / %q, want pg-live-req / pg-live-trace bound on the ctx", requestID, traceID)
	}
	var meta map[string]string
	if err := json.Unmarshal([]byte(metadata), &meta); err != nil {
		t.Fatalf("decode metadata %q: %v", metadata, err)
	}
	if meta["amount_microcredits"] != "1000" || meta["user_id"] != g.user.UserID {
		t.Fatalf("audit metadata = %v", meta)
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE user_id = $1 AND entry_type = 'admin_grant'`, g.user.UserID); got != 1 {
		t.Fatalf("admin_grant ledger rows = %d, want 1", got)
	}
}

// TestPG_Live_AdminGrantAuditFailureRollsBack: a real trigger makes the audit
// INSERT fail; the administrative credit must not land and no ledger row or
// audit row may survive.
func TestPG_Live_AdminGrantAuditFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	g := newPGGraph(t)
	installPGAuditFailure(t, g.db)

	beforeLedger := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE user_id = $1`, g.user.UserID)
	if _, err := g.graph.Billing.AdminGrant(ctx, g.admin.UserID, g.user.UserID, *big.NewInt(1000), "must roll back"); err == nil {
		t.Fatal("admin grant succeeded although the audit INSERT failed")
	}
	account, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account after rollback: %v", err)
	}
	if account.AvailableMicrocredits.Sign() != 0 || account.ReservedMicrocredits.Sign() != 0 {
		t.Fatalf("audit failure left money behind: %+v", account)
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE user_id = $1`, g.user.UserID); got != beforeLedger {
		t.Fatalf("ledger rows = %d, want unchanged %d", got, beforeLedger)
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM admin_audit_events`); got != 0 {
		t.Fatalf("audit rows = %d, want 0", got)
	}

	// Dropping the trigger lets the same grant commit both the money and the
	// audit row.
	dropPGAuditFailure(t, g.db)
	if _, err := g.graph.Billing.AdminGrant(ctx, g.admin.UserID, g.user.UserID, *big.NewInt(1000), "after recovery"); err != nil {
		t.Fatalf("admin grant after trigger dropped: %v", err)
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM admin_audit_events WHERE action = 'billing.admin_grant'`); got != 1 {
		t.Fatalf("audit rows after recovery = %d, want 1", got)
	}
}

// TestPG_Live_PolicysettingsSetAuditRollback: a policysettings create and an
// update both roll back their value/revision when the audit INSERT fails; after
// recovery the value and its audit row commit together.
func TestPG_Live_PolicysettingsSetAuditRollback(t *testing.T) {
	ctx := context.Background()
	g := newPGGraph(t)
	// BuildSlice1 seeds allow_user_s3=false; remove that seeded row so this test
	// can exercise the revision-0 create path before the update path. The
	// seeding contract itself is covered by the SQLite assembly test.
	if _, err := g.db.ExecContext(ctx, `DELETE FROM system_settings WHERE key = $1`, policysettingsapi.KeyAllowUserS3); err != nil {
		t.Fatalf("remove seeded allow_user_s3: %v", err)
	}
	installPGAuditFailure(t, g.db)

	if _, err := g.graph.Policy.Set(ctx, g.admin.UserID, policysettingsapi.KeyAllowUserS3, json.RawMessage(`true`), 0); err == nil {
		t.Fatal("policysettings create succeeded although the audit INSERT failed")
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM system_settings WHERE key = $1`, policysettingsapi.KeyAllowUserS3); got != 0 {
		t.Fatalf("failed-audit create left %d settings rows", got)
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM admin_audit_events`); got != 0 {
		t.Fatalf("audit rows = %d, want 0", got)
	}

	dropPGAuditFailure(t, g.db)
	setting, err := g.graph.Policy.Set(ctx, g.admin.UserID, policysettingsapi.KeyAllowUserS3, json.RawMessage(`true`), 0)
	if err != nil || setting.Revision != 1 {
		t.Fatalf("set after recovery: setting=%+v err=%v", setting, err)
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM admin_audit_events WHERE action = 'policysettings.set' AND target_id = $1`, policysettingsapi.KeyAllowUserS3); got != 1 {
		t.Fatalf("policysettings.set audit rows = %d, want 1", got)
	}

	// Update path rollback: revision and value stay at 1 / true.
	installPGAuditFailure(t, g.db)
	if _, err := g.graph.Policy.Set(ctx, g.admin.UserID, policysettingsapi.KeyAllowUserS3, json.RawMessage(`false`), 1); err == nil {
		t.Fatal("policysettings update succeeded although the audit INSERT failed")
	}
	got, ok, err := g.graph.Policy.Get(ctx, policysettingsapi.KeyAllowUserS3)
	if err != nil || !ok {
		t.Fatalf("get after rollback: ok=%v err=%v", ok, err)
	}
	if string(got.Value) != `true` || got.Revision != 1 {
		t.Fatalf("rolled-back update leaked: %+v", got)
	}
}

// TestPG_Live_AssetsDeleteAuditRollback: a real resource row is deleted through
// the real assets Module. With the audit trigger installed the physical object
// and failed outbox job exist, but the row (and its usage) must remain; after
// recovery the delete commits the row removal together with one audit row.
// No row is written for the no-op second pass.
func TestPG_Live_AssetsDeleteAuditRollback(t *testing.T) {
	ctx := context.Background()
	g := newPGGraph(t)

	// Seed one resource row directly: these tests exercise the delete
	// transaction, not the upload pipeline. All other columns take migration
	// defaults.
	const resourceID = "res-pg-audit"
	if _, err := g.db.ExecContext(ctx, `INSERT INTO resources
		(id, user_id, kind, object_key, stored_bytes, ingest_mode, playback_status, upload_key, created_at, updated_at)
		VALUES ($1, $2, 'file', '', 0, 'direct', 'none', '', '2026-12-15T09:00:00.000000000Z', '2026-12-15T09:00:00.000000000Z')`,
		resourceID, g.user.UserID); err != nil {
		t.Fatalf("seed resource row: %v", err)
	}
	installPGAuditFailure(t, g.db)

	result, err := g.graph.Assets.DeleteResources(ctx, g.user.UserID, []string{resourceID})
	if err != nil {
		t.Fatalf("delete with failing audit returned a top-level error: %v", err)
	}
	if len(result.Deleted) != 0 || len(result.Failed) != 1 || result.Failed[0] != resourceID {
		t.Fatalf("result = %+v, want the resource reported failed and not deleted", result)
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM resources WHERE id = $1`, resourceID); got != 1 {
		t.Fatalf("resource rows after audit failure = %d, want 1 (deleted must roll back)", got)
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM resource_deletion_jobs WHERE resource_id = $1`, resourceID); got != 1 {
		t.Fatalf("failed deletion jobs = %d, want 1", got)
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM admin_audit_events WHERE action = 'assets.resource_delete'`); got != 0 {
		t.Fatalf("assets audit rows after failure = %d, want 0", got)
	}

	dropPGAuditFailure(t, g.db)
	retried, err := g.graph.Assets.DeleteResources(ctx, g.user.UserID, []string{resourceID})
	if err != nil {
		t.Fatalf("delete after recovery: %v", err)
	}
	if len(retried.Deleted) != 1 || retried.Deleted[0] != resourceID {
		var lastErr string
		_ = g.db.QueryRowContext(ctx, `SELECT COALESCE(last_error, '') FROM resource_deletion_jobs WHERE resource_id = $1 ORDER BY attempts DESC LIMIT 1`, resourceID).Scan(&lastErr)
		t.Fatalf("retry result = %+v (last_error=%q), want the resource deleted", retried, lastErr)
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM resources WHERE id = $1`, resourceID); got != 0 {
		t.Fatalf("resource rows after recovery = %d, want 0", got)
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM admin_audit_events WHERE action = 'assets.resource_delete' AND target_id = $1`, resourceID); got != 1 {
		t.Fatalf("assets audit rows after recovery = %d, want 1", got)
	}
	// A second delete of the now-missing row is a no-op: no second audit row.
	if _, err := g.graph.Assets.DeleteResources(ctx, g.user.UserID, []string{resourceID}); err != nil {
		t.Fatalf("second delete: %v", err)
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM admin_audit_events WHERE action = 'assets.resource_delete'`); got != 1 {
		t.Fatalf("assets audit rows after no-op retry = %d, want 1", got)
	}
}
