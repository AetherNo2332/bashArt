//go:build pg_live

package assembly_test

// PostgreSQL live proof for the audited administrator order writes added after
// W4 (AUDIT-1): reserve / running / usage_settle / refund / restore / uncertain
// each write exactly one admin_audit_events row in the same transaction, the
// metadata survives redaction, and a failing audit INSERT rolls the order
// transition back. Run with the dedicated test database (newPGGraph resets the
// public schema).

import (
	"context"
	"math/big"
	"testing"

	billingapi "bashart/backend/capability/billing/api"
)

func pgAdminOrderAuditRows(t *testing.T, g *adminSurfaceGraph, action, orderID string) int {
	t.Helper()
	return pgAuditCount(t, g.db,
		`SELECT COUNT(*) FROM admin_audit_events WHERE action = $1 AND target_id = $2 AND actor_user_id = $3`,
		action, orderID, g.admin.UserID)
}

func TestPG_Live_AdminOrderAuditSameTx(t *testing.T) {
	ctx := context.Background()
	g := newPGGraph(t)
	if _, err := g.graph.Billing.AdminGrant(ctx, g.admin.UserID, g.user.UserID, *big.NewInt(1_000_000), "seed"); err != nil {
		t.Fatalf("seed grant: %v", err)
	}
	reserve := func(key string) billingapi.Order {
		t.Helper()
		order, err := g.graph.Billing.AdminReserve(ctx, g.admin.UserID, billingapi.ReserveRequest{
			UserID: g.user.UserID, Capability: "text", IdempotencyKey: key,
			Microcredits: *big.NewInt(1000), BillingMode: "token",
			InputTokenPriceMicrocredits: *big.NewInt(10), OutputTokenPriceMicrocredits: *big.NewInt(20),
			ChargeLimitSet: true, ChargeLimitMicrocredits: *big.NewInt(500),
		})
		if err != nil {
			t.Fatalf("admin reserve %s: %v", key, err)
		}
		if got := pgAdminOrderAuditRows(t, g, "billing.admin_reserve", order.ID); got != 1 {
			t.Fatalf("billing.admin_reserve audit rows for %s = %d, want 1", order.ID, got)
		}
		if got := pgAuditCount(t, g.db,
			`SELECT COUNT(*) FROM admin_audit_events WHERE action = 'billing.admin_reserve' AND target_id = $1 AND metadata_json LIKE '%[REDACTED]%'`, order.ID); got != 0 {
			t.Fatalf("admin_reserve metadata was redacted for %s", order.ID)
		}
		return order
	}

	// reserve -> running -> usage_settle: three audited writes.
	settledOrder := reserve("pg-admin-audit-settle")
	if _, err := g.graph.Billing.AdminMarkRunning(ctx, g.admin.UserID, settledOrder.ID, "pg-req-1"); err != nil {
		t.Fatalf("admin mark running: %v", err)
	}
	if got := pgAdminOrderAuditRows(t, g, "billing.admin_running", settledOrder.ID); got != 1 {
		t.Fatalf("billing.admin_running audit rows = %d, want 1", got)
	}
	settled, err := g.graph.Billing.AdminSettle(ctx, g.admin.UserID, billingapi.SettleRequest{OrderID: settledOrder.ID, InputTokens: 2, OutputTokens: 3})
	if err != nil {
		t.Fatalf("admin usage settle: %v", err)
	}
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 80 {
		t.Fatalf("settled order = %+v, want settled actual 80", settled)
	}
	if got := pgAdminOrderAuditRows(t, g, "billing.admin_usage_settle", settledOrder.ID); got != 1 {
		t.Fatalf("billing.admin_usage_settle audit rows = %d, want 1", got)
	}
	// The usage counters avoid "token" in metadata keys so the real audit
	// redactor keeps them; both the summary and metadata must survive.
	if got := pgAuditCount(t, g.db,
		`SELECT COUNT(*) FROM admin_audit_events WHERE action = 'billing.admin_usage_settle' AND target_id = $1 AND metadata_json LIKE '%usage_input%' AND metadata_json NOT LIKE '%[REDACTED]%'`, settledOrder.ID); got != 1 {
		t.Fatalf("admin_usage_settle metadata missing/unredacted rows = %d, want 1", got)
	}

	// reserve -> refund -> restore: three more audited writes.
	restoredOrder := reserve("pg-admin-audit-restore")
	refunded, err := g.graph.Billing.Refund(ctx, restoredOrder.ID, *big.NewInt(1000), g.admin.UserID, "pg admin refund", "pg-admin-refund-key")
	if err != nil {
		t.Fatalf("admin refund: %v", err)
	}
	if refunded.Status != "refunded" {
		t.Fatalf("refunded status = %q, want refunded", refunded.Status)
	}
	if got := pgAdminOrderAuditRows(t, g, "billing.admin_refund", restoredOrder.ID); got != 1 {
		t.Fatalf("billing.admin_refund audit rows = %d, want 1", got)
	}
	restored, err := g.graph.Billing.Restore(ctx, g.admin.UserID, billingapi.SettleRequest{OrderID: restoredOrder.ID, InputTokens: 1, OutputTokens: 1})
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restored.Status != "settled" {
		t.Fatalf("restored status = %q, want settled", restored.Status)
	}
	if got := pgAdminOrderAuditRows(t, g, "billing.admin_restore", restoredOrder.ID); got != 1 {
		t.Fatalf("billing.admin_restore audit rows = %d, want 1", got)
	}

	// reserve -> uncertain.
	uncertainOrder := reserve("pg-admin-audit-uncertain")
	if _, err := g.graph.Billing.AdminMarkUncertain(ctx, g.admin.UserID, uncertainOrder.ID, "pg operator review"); err != nil {
		t.Fatalf("admin mark uncertain: %v", err)
	}
	if got := pgAdminOrderAuditRows(t, g, "billing.admin_uncertain", uncertainOrder.ID); got != 1 {
		t.Fatalf("billing.admin_uncertain audit rows = %d, want 1", got)
	}
	if got := pgAuditCount(t, g.db,
		`SELECT COUNT(*) FROM admin_audit_events WHERE action = 'billing.admin_uncertain' AND target_id = $1 AND reason = 'pg operator review'`, uncertainOrder.ID); got != 1 {
		t.Fatalf("billing.admin_uncertain reason rows = %d, want 1", got)
	}

	// Audit failure rolls the transition back (and no audit row appears), then
	// the same transition succeeds once the trigger is dropped.
	rollbackOrder := reserve("pg-admin-audit-rollback")
	beforeAudit := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM admin_audit_events`)
	installPGAuditFailure(t, g.db)
	if _, err := g.graph.Billing.AdminMarkRunning(ctx, g.admin.UserID, rollbackOrder.ID, "pg-req-should-fail"); err == nil {
		t.Fatal("AdminMarkRunning succeeded although the audit INSERT failed")
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM admin_audit_events`); got != beforeAudit {
		t.Fatalf("audit rows after failed transition = %d, want unchanged %d", got, beforeAudit)
	}
	current, err := g.graph.Billing.Order(ctx, rollbackOrder.ID)
	if err != nil {
		t.Fatalf("reload after rollback: %v", err)
	}
	if current.Status != "reserved" || current.ProviderReqID != "" {
		t.Fatalf("order after failed audit = %+v, want still reserved without provider req id", current)
	}
	// A failed AdminReserve must not leave an order or its hold behind either.
	if _, err := g.graph.Billing.AdminReserve(ctx, g.admin.UserID, billingapi.ReserveRequest{
		UserID: g.user.UserID, Capability: "text", IdempotencyKey: "pg-admin-audit-reserve-fail",
		Microcredits: *big.NewInt(1000),
	}); err == nil {
		t.Fatal("AdminReserve succeeded although the audit INSERT failed")
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM billing_orders WHERE idempotency_key = $1`, "pg-admin-audit-reserve-fail"); got != 0 {
		t.Fatalf("orders after failed audited reserve = %d, want 0", got)
	}
	dropPGAuditFailure(t, g.db)
	if _, err := g.graph.Billing.AdminMarkRunning(ctx, g.admin.UserID, rollbackOrder.ID, "pg-req-after-recovery"); err != nil {
		t.Fatalf("AdminMarkRunning after trigger dropped: %v", err)
	}
	if got := pgAdminOrderAuditRows(t, g, "billing.admin_running", rollbackOrder.ID); got != 1 {
		t.Fatalf("billing.admin_running audit rows after recovery = %d, want 1", got)
	}
	t.Logf("PG_LIVE_ADMIN_ORDER_AUDIT_OK six hooks audited in-tx; failure rolled back order/hold; usage metadata unredacted")
}
