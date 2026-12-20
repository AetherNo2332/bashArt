package store

// Real-SQLite proof of the governance audit hooks on the three admin billing
// writes. The audit recorder below inserts into the real admin_audit_events
// table through the SAME transaction handle the billing store hands its
// callback, so a SQLite trigger on that table proves the rollback is the real
// database rollback (not a fake returning an error). The governance Module is
// wired over the real store while the remaining ports come from contracttest's
// in-memory doubles and are never exercised by these admin writes.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/billing"
	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/api/contracttest"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

const billingAuditInsertSQL = `INSERT INTO admin_audit_events
	(id, actor_user_id, action, target_type, target_id, summary, metadata_json, created_at, reason, request_id, trace_id)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

// billingAuditRecorder is an audit sink that writes a real row inside the
// caller's transaction. It fails whenever the INSERT fails (for example under
// the audit_fail trigger).
type billingAuditRecorder struct {
	mu      sync.Mutex
	entries []auditmodel.Entry
	seq     int
}

func (a *billingAuditRecorder) AppendTx(ctx context.Context, txn tx.Tx, entry auditmodel.Entry) error {
	if txn == nil {
		return errors.New("billingAuditRecorder: nil transaction")
	}
	a.mu.Lock()
	a.seq++
	id := entry.ID
	if id == "" {
		id = fmt.Sprintf("audit-%04d", a.seq)
	}
	metadata := "{}"
	if entry.Metadata != nil {
		encoded, err := json.Marshal(entry.Metadata)
		if err != nil {
			a.mu.Unlock()
			return err
		}
		metadata = string(encoded)
	}
	createdAt := entry.CreatedAt.UTC()
	if createdAt.IsZero() {
		createdAt = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	}
	_, err := txn.Exec(ctx, billingAuditInsertSQL,
		id, entry.ActorUserID, entry.Action, entry.TargetType, entry.TargetID,
		entry.Summary, metadata, createdAt.Format("2006-01-02T15:04:05.000000000Z07:00"),
		entry.Reason, entry.RequestID, entry.TraceID)
	if err != nil {
		a.mu.Unlock()
		return err
	}
	a.entries = append(a.entries, entry)
	a.mu.Unlock()
	return nil
}

func (a *billingAuditRecorder) Entries() []auditmodel.Entry {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]auditmodel.Entry, len(a.entries))
	copy(out, a.entries)
	return out
}

// newBillingOverSQL wires the real billing Module over the real store and the
// supplied audit sink. Only the persistence ports that are actually exercised
// (ledger, orders, patrol, shop) are replaced; the rest stay on contracttest's
// in-memory doubles.
func newBillingOverSQL(t *testing.T, s *S, audit auditmodel.Sink) *billing.Module {
	t.Helper()
	deps, _ := contracttest.NewDeps()
	deps.Ledger = s
	deps.Orders = s
	deps.Patrol = s
	deps.Shop = s
	deps.Audit = audit
	fixed := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	deps.Now = func() time.Time { return fixed }
	seq := 0
	deps.NewID = func() (string, error) {
		seq++
		return fmt.Sprintf("%032x", seq), nil
	}
	module, err := billing.New(deps)
	if err != nil {
		t.Fatalf("new billing module over the real store: %v", err)
	}
	return module
}

func countAuditRows(t *testing.T, s *S) int {
	t.Helper()
	rows, err := s.db.Query(context.Background(), "SELECT COUNT(*) FROM admin_audit_events")
	if err != nil {
		t.Fatalf("count audit rows: %v", err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatalf("count audit rows: no row")
	}
	var total int64
	if err := rows.Scan(&total); err != nil {
		t.Fatalf("scan audit count: %v", err)
	}
	return int(total)
}

func countTable(t *testing.T, s *S, table string) int {
	t.Helper()
	switch table {
	case "admin_audit_events", "credit_ledger_entries", "redeem_batches", "redeem_codes":
	default:
		t.Fatalf("countTable: unexpected table %q", table)
	}
	rows, err := s.db.Query(context.Background(), "SELECT COUNT(*) FROM "+table)
	if err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatalf("count %s: no row", table)
	}
	var total int64
	if err := rows.Scan(&total); err != nil {
		t.Fatalf("scan %s count: %v", table, err)
	}
	return int(total)
}

func countLedgerRows(t *testing.T, s *S) int {
	t.Helper()
	rows, err := s.db.Query(context.Background(), "SELECT COUNT(*) FROM credit_ledger_entries")
	if err != nil {
		t.Fatalf("count ledger rows: %v", err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatalf("count ledger rows: no row")
	}
	var total int64
	if err := rows.Scan(&total); err != nil {
		t.Fatalf("scan ledger count: %v", err)
	}
	return int(total)
}

// TestAdminGrant_WritesAuditInSameTx: a successful admin grant moves the balance,
// appends one ledger row and writes exactly one audit row naming the actor,
// target, amount, reason and correlation ids.
func TestAdminGrant_WritesAuditInSameTx(t *testing.T) {
	ctx := context.Background()
	s, _ := openAtomicSQLite(t)
	audit := &billingAuditRecorder{}
	module := newBillingOverSQL(t, s, audit)
	beforeLedger := countLedgerRows(t, s)

	account, err := module.AdminGrant(ctx, "admin-1", "user-1", *big.NewInt(500), "goodwill credit")
	if err != nil {
		t.Fatalf("admin grant: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != 500 {
		t.Fatalf("available after grant = %s, want 500", account.AvailableMicrocredits.String())
	}
	if got := countLedgerRows(t, s); got != beforeLedger+1 {
		t.Fatalf("ledger rows = %d, want %d", got, beforeLedger+1)
	}
	entries := audit.Entries()
	if len(entries) != 1 {
		t.Fatalf("audit entries = %d, want exactly 1", len(entries))
	}
	entry := entries[0]
	if entry.ActorUserID != "admin-1" || entry.Action != "billing.admin_grant" ||
		entry.TargetType != "billing_user" || entry.TargetID != "user-1" {
		t.Fatalf("audit identity = %+v", entry)
	}
	if entry.Reason != "goodwill credit" || entry.Summary != "admin grant 500 microcredits to user-1" {
		t.Fatalf("audit text = %q / %q", entry.Reason, entry.Summary)
	}
	if entry.RequestID == "" || entry.RequestID != entry.TraceID {
		t.Fatalf("correlation ids = %q / %q, want a non-empty equal pair", entry.RequestID, entry.TraceID)
	}
	if entry.Metadata["amount_microcredits"] != "500" || entry.Metadata["user_id"] != "user-1" || len(entry.Metadata) != 2 {
		t.Fatalf("audit metadata = %v", entry.Metadata)
	}
	if got := countAuditRows(t, s); got != 1 {
		t.Fatalf("admin_audit_events rows = %d, want 1", got)
	}
	var summary, reason string
	rows, err := s.db.Query(context.Background(), "SELECT summary, reason FROM admin_audit_events")
	if err != nil {
		t.Fatalf("read audit row: %v", err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("read audit row: no row")
	}
	if err := rows.Scan(&summary, &reason); err != nil {
		t.Fatalf("read audit row: %v", err)
	}
	if summary != entry.Summary || reason != entry.Reason {
		t.Fatalf("stored audit row = %q / %q", summary, reason)
	}
}

// TestAdminGrant_AuditFailureRollsBack uses a real SQLite trigger on the audit
// table: the balance, the ledger row and the audit row must all be absent after
// the failed grant.
func TestAdminGrant_AuditFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	s, db := openAtomicSQLite(t)
	audit := &billingAuditRecorder{}
	module := newBillingOverSQL(t, s, audit)

	if _, err := db.ExecContext(ctx, `CREATE TRIGGER audit_fail BEFORE INSERT ON admin_audit_events
		BEGIN SELECT RAISE(ABORT, 'audit-fail'); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	beforeLedger := countLedgerRows(t, s)
	if _, err := module.AdminGrant(ctx, "admin-1", "user-1", *big.NewInt(500), "goodwill credit"); !errors.Is(err, billingapi.ErrStoreUnavailable) {
		t.Fatalf("admin grant with failing audit: err = %v, want ErrStoreUnavailable", err)
	}
	account, err := module.Account(ctx, "user-1")
	if err != nil {
		t.Fatalf("account after rollback: %v", err)
	}
	if account.AvailableMicrocredits.Int64() != 0 || account.ReservedMicrocredits.Int64() != 0 {
		t.Fatalf("audit failure left money behind: %+v", account)
	}
	if got := countLedgerRows(t, s); got != beforeLedger {
		t.Fatalf("ledger rows = %d, want unchanged %d", got, beforeLedger)
	}
	if got := countAuditRows(t, s); got != 0 {
		t.Fatalf("audit rows = %d, want 0", got)
	}

	// Dropping the trigger lets the same grant succeed.
	if _, err := db.ExecContext(ctx, `DROP TRIGGER audit_fail`); err != nil {
		t.Fatalf("drop trigger: %v", err)
	}
	if _, err := module.AdminGrant(ctx, "admin-1", "user-1", *big.NewInt(500), "goodwill credit"); err != nil {
		t.Fatalf("admin grant after trigger dropped: %v", err)
	}
	if got := countAuditRows(t, s); got != 1 {
		t.Fatalf("audit rows after retry = %d, want 1", got)
	}
}

// seedUncertainOrder grants funds and parks one order in the uncertain state so
// AdminResolve has something to settle or refund.
func seedUncertainOrder(t *testing.T, s *S, module *billing.Module, userID, idempotencyKey string, amount int64) billingapi.Order {
	t.Helper()
	ctx := context.Background()
	reserved, err := module.Reserve(ctx, billingapi.ReserveRequest{
		UserID: userID, Capability: "text", IdempotencyKey: idempotencyKey,
		Microcredits: *big.NewInt(amount),
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	uncertain, err := module.MarkUncertain(ctx, reserved.ID, "needs review")
	if err != nil {
		t.Fatalf("mark uncertain: %v", err)
	}
	return uncertain
}

// TestAdminResolve_WritesAuditInSameTx covers both operator branches: a declared
// settle and a whole refund each write exactly one audit row naming the action,
// order, amount and note.
func TestAdminResolve_WritesAuditInSameTx(t *testing.T) {
	ctx := context.Background()
	s, _ := seedAtomicGrantAt(t, "user-1", 1000, time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC))
	audit := &billingAuditRecorder{}
	module := newBillingOverSQL(t, s, audit)

	settleOrder := seedUncertainOrder(t, s, module, "user-1", "resolve-settle", 400)
	if _, err := module.AdminResolve(ctx, "admin-1", settleOrder.ID, "settle", *big.NewInt(200), "operator override"); err != nil {
		t.Fatalf("admin resolve settle: %v", err)
	}
	entries := audit.Entries()
	if len(entries) != 1 {
		t.Fatalf("audit entries after settle = %d, want 1", len(entries))
	}
	settleEntry := entries[0]
	if settleEntry.Action != "billing.admin_resolve" || settleEntry.ActorUserID != "admin-1" ||
		settleEntry.TargetType != "billing_order" || settleEntry.TargetID != settleOrder.ID {
		t.Fatalf("settle audit identity = %+v", settleEntry)
	}
	if settleEntry.Summary != fmt.Sprintf("admin resolve settle order %s amount=200", settleOrder.ID) || settleEntry.Reason != "operator override" {
		t.Fatalf("settle audit text = %q / %q", settleEntry.Summary, settleEntry.Reason)
	}
	if settleEntry.Metadata["admin_action"] != "settle" || settleEntry.Metadata["amount_microcredits"] != "200" ||
		settleEntry.Metadata["order_id"] != settleOrder.ID || len(settleEntry.Metadata) != 3 {
		t.Fatalf("settle audit metadata = %v", settleEntry.Metadata)
	}
	if settleEntry.RequestID == "" || settleEntry.RequestID != settleEntry.TraceID {
		t.Fatalf("settle correlation ids = %q / %q", settleEntry.RequestID, settleEntry.TraceID)
	}
	settled, err := module.Order(ctx, settleOrder.ID)
	if err != nil || settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 200 {
		t.Fatalf("order after settle = %+v err=%v", settled, err)
	}

	refundOrder := seedUncertainOrder(t, s, module, "user-1", "resolve-refund", 300)
	if _, err := module.AdminResolve(ctx, "admin-1", refundOrder.ID, "refund", *big.NewInt(300), "operator refund"); err != nil {
		t.Fatalf("admin resolve refund: %v", err)
	}
	entries = audit.Entries()
	if len(entries) != 2 {
		t.Fatalf("audit entries after refund = %d, want 2", len(entries))
	}
	refundEntry := entries[1]
	if refundEntry.Action != "billing.admin_resolve" || refundEntry.TargetID != refundOrder.ID ||
		refundEntry.Reason != "operator refund" || refundEntry.Summary != fmt.Sprintf("admin resolve refund order %s amount=300", refundOrder.ID) {
		t.Fatalf("refund audit entry = %+v", refundEntry)
	}
	if refundEntry.Metadata["admin_action"] != "refund" || refundEntry.Metadata["amount_microcredits"] != "300" || refundEntry.Metadata["order_id"] != refundOrder.ID {
		t.Fatalf("refund audit metadata = %v", refundEntry.Metadata)
	}
	refunded, err := module.Order(ctx, refundOrder.ID)
	if err != nil || refunded.Status != "refunded" || refunded.RefundedMicrocredits.Int64() != 300 {
		t.Fatalf("order after refund = %+v err=%v", refunded, err)
	}
	if got := countAuditRows(t, s); got != 2 {
		t.Fatalf("admin_audit_events rows = %d, want 2", got)
	}
}

// TestAdminResolve_AuditFailureRollsBack: with the audit trigger installed the
// order stays uncertain, the hold stays reserved and no ledger or audit row is
// added — for both the settle and the refund branch.
func TestAdminResolve_AuditFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	for _, action := range []string{"settle", "refund"} {
		t.Run(action, func(t *testing.T) {
			s, db := seedAtomicGrantAt(t, "user-1", 1000, time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC))
			audit := &billingAuditRecorder{}
			module := newBillingOverSQL(t, s, audit)
			order := seedUncertainOrder(t, s, module, "user-1", "resolve-rollback-"+action, 400)

			if _, err := db.ExecContext(ctx, `CREATE TRIGGER audit_fail BEFORE INSERT ON admin_audit_events
				BEGIN SELECT RAISE(ABORT, 'audit-fail'); END`); err != nil {
				t.Fatalf("create trigger: %v", err)
			}
			beforeLedger := countLedgerRows(t, s)
			beforeAccount, err := module.Account(ctx, "user-1")
			if err != nil {
				t.Fatalf("account before: %v", err)
			}
			amount := big.NewInt(200)
			if action == "refund" {
				amount = big.NewInt(400)
			}
			if _, err := module.AdminResolve(ctx, "admin-1", order.ID, action, *amount, "operator"); !errors.Is(err, billingapi.ErrStoreUnavailable) {
				t.Fatalf("admin resolve %s with failing audit: err = %v, want ErrStoreUnavailable", action, err)
			}
			after, err := module.Order(ctx, order.ID)
			if err != nil {
				t.Fatalf("order after rollback: %v", err)
			}
			if after.Status != "uncertain" {
				t.Fatalf("order status = %q, want uncertain (rolled back)", after.Status)
			}
			if after.RefundedMicrocredits.Sign() != 0 || after.ActualMicrocredits.Sign() != 0 {
				t.Fatalf("rolled-back order carries a movement: %+v", after)
			}
			account, err := module.Account(ctx, "user-1")
			if err != nil {
				t.Fatalf("account after: %v", err)
			}
			if account.AvailableMicrocredits.Cmp(&beforeAccount.AvailableMicrocredits) != 0 ||
				account.ReservedMicrocredits.Cmp(&beforeAccount.ReservedMicrocredits) != 0 {
				t.Fatalf("audit failure moved money: before=%+v after=%+v", beforeAccount, account)
			}
			if got := countLedgerRows(t, s); got != beforeLedger {
				t.Fatalf("ledger rows = %d, want unchanged %d", got, beforeLedger)
			}
			if got := countAuditRows(t, s); got != 0 {
				t.Fatalf("audit rows = %d, want 0", got)
			}
		})
	}
}

// TestCreateRedeemBatch_WritesAuditInSameTx: the pre-generated batch id is the
// audit target, and no redeem code appears anywhere in the audit entry.
func TestCreateRedeemBatch_WritesAuditInSameTx(t *testing.T) {
	ctx := context.Background()
	s, _ := openAtomicSQLite(t)
	audit := &billingAuditRecorder{}
	module := newBillingOverSQL(t, s, audit)

	batch, err := module.CreateRedeemBatch(ctx, "admin-1", *big.NewInt(100), 2, "promo", time.Time{})
	if err != nil {
		t.Fatalf("create redeem batch: %v", err)
	}
	if batch.ID == "" || len(batch.Codes) != 2 || batch.Count != 2 {
		t.Fatalf("batch = %+v", batch)
	}
	entries := audit.Entries()
	if len(entries) != 1 {
		t.Fatalf("audit entries = %d, want exactly 1", len(entries))
	}
	entry := entries[0]
	if entry.Action != "billing.redeem_batch_create" || entry.ActorUserID != "admin-1" ||
		entry.TargetType != "redeem_batch" || entry.TargetID != batch.ID {
		t.Fatalf("audit identity = %+v", entry)
	}
	if entry.Summary != "create redeem batch 2 codes x 100 microcredits" || entry.Reason != "promo" {
		t.Fatalf("audit text = %q / %q", entry.Summary, entry.Reason)
	}
	if entry.Metadata["count"] != "2" || entry.Metadata["amount_microcredits"] != "100" ||
		entry.Metadata["batch_id"] != batch.ID || len(entry.Metadata) != 3 {
		t.Fatalf("audit metadata = %v", entry.Metadata)
	}
	if entry.RequestID == "" || entry.RequestID != entry.TraceID {
		t.Fatalf("correlation ids = %q / %q", entry.RequestID, entry.TraceID)
	}
	for _, code := range batch.Codes {
		if strings.Contains(entry.Summary, code) {
			t.Fatalf("audit summary leaked a redeem code")
		}
		for key, value := range entry.Metadata {
			if strings.Contains(value, code) && key != "batch_id" {
				t.Fatalf("audit metadata %q leaked a redeem code", key)
			}
		}
	}
	batches, codes, audits := countTable(t, s, "redeem_batches"), countTable(t, s, "redeem_codes"), countTable(t, s, "admin_audit_events")
	if batches != 1 || codes != 2 || audits != 1 {
		t.Fatalf("rows batches=%d codes=%d audits=%d, want 1/2/1", batches, codes, audits)
	}
}

// TestCreateRedeemBatch_ExpiryAuditMetadata pins that an optional batch expiry
// is recorded as a governance instant in the same audit entry, and that the
// audit entry carries no plaintext code.
func TestCreateRedeemBatch_ExpiryAuditMetadata(t *testing.T) {
	ctx := context.Background()
	s, _ := openAtomicSQLite(t)
	audit := &billingAuditRecorder{}
	module := newBillingOverSQL(t, s, audit)

	expiresAt := fixedAt.Add(24 * time.Hour)
	batch, err := module.CreateRedeemBatch(ctx, "admin-1", *big.NewInt(100), 1, "promo", expiresAt)
	if err != nil {
		t.Fatalf("create redeem batch with expiry: %v", err)
	}
	entries := audit.Entries()
	if len(entries) != 1 {
		t.Fatalf("audit entries = %d, want exactly 1", len(entries))
	}
	entry := entries[0]
	if got := entry.Metadata["expires_at"]; got != expiresAt.UTC().Format(time.RFC3339) {
		t.Fatalf("audit expires_at = %q, want %q", got, expiresAt.UTC().Format(time.RFC3339))
	}
	for _, code := range batch.Codes {
		if strings.Contains(entry.Summary, code) {
			t.Fatal("audit summary leaked a redeem code")
		}
		for key, value := range entry.Metadata {
			if strings.Contains(value, code) {
				t.Fatalf("audit metadata %q leaked a redeem code", key)
			}
		}
	}
}

// TestCreateRedeemBatch_AuditFailureRollsBack: a failing audit INSERT rolls the
// batch and every generated code back; no half-published batch remains.
func TestCreateRedeemBatch_AuditFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	s, db := openAtomicSQLite(t)
	audit := &billingAuditRecorder{}
	module := newBillingOverSQL(t, s, audit)

	if _, err := db.ExecContext(ctx, `CREATE TRIGGER audit_fail BEFORE INSERT ON admin_audit_events
		BEGIN SELECT RAISE(ABORT, 'audit-fail'); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	if _, err := module.CreateRedeemBatch(ctx, "admin-1", *big.NewInt(100), 3, "promo", time.Time{}); !errors.Is(err, billingapi.ErrStoreUnavailable) {
		t.Fatalf("create batch with failing audit: err = %v, want ErrStoreUnavailable", err)
	}
	batches, codes, audits := countTable(t, s, "redeem_batches"), countTable(t, s, "redeem_codes"), countTable(t, s, "admin_audit_events")
	if batches != 0 || codes != 0 || audits != 0 {
		t.Fatalf("rows batches=%d codes=%d audits=%d, want 0/0/0", batches, codes, audits)
	}

	if _, err := db.ExecContext(ctx, `DROP TRIGGER audit_fail`); err != nil {
		t.Fatalf("drop trigger: %v", err)
	}
	if _, err := module.CreateRedeemBatch(ctx, "admin-1", *big.NewInt(100), 3, "promo", time.Time{}); err != nil {
		t.Fatalf("create batch after trigger dropped: %v", err)
	}
	if got := countAuditRows(t, s); got != 1 {
		t.Fatalf("audit rows after retry = %d, want 1", got)
	}
}

// TestAdminGrant_ValidationFailureWritesNoAudit: a zero amount is refused by
// the wallet validation before any store call; the audit table stays empty.
func TestAdminGrant_ValidationFailureWritesNoAudit(t *testing.T) {
	ctx := context.Background()
	s, _ := openAtomicSQLite(t)
	audit := &billingAuditRecorder{}
	module := newBillingOverSQL(t, s, audit)

	if _, err := module.AdminGrant(ctx, "admin-1", "user-1", *big.NewInt(0), "zero"); err == nil {
		t.Fatal("zero-amount admin grant accepted")
	}
	if _, err := module.AdminGrant(ctx, "", "user-1", *big.NewInt(100), "no actor"); err == nil {
		t.Fatal("admin grant without actor accepted")
	}
	if _, err := module.AdminResolve(ctx, "admin-1", "order-x", "merge", *big.NewInt(1), "bogus action"); err == nil {
		t.Fatal("unknown AdminResolve action accepted")
	}
	if _, err := module.CreateRedeemBatch(ctx, "admin-1", *big.NewInt(100), 0, "zero count", time.Time{}); err == nil {
		t.Fatal("zero-count redeem batch accepted")
	}
	if entries := audit.Entries(); len(entries) != 0 {
		t.Fatalf("rejected writes audited: %+v", entries)
	}
	if got := countAuditRows(t, s); got != 0 {
		t.Fatalf("admin_audit_events rows = %d, want 0", got)
	}
	if got := countLedgerRows(t, s); got != 0 {
		t.Fatalf("rejected writes moved the ledger: %d rows", got)
	}
}

// TestAdminGrant_NonAdminForbiddenWritesNoAudit lives with the HTTP surface: a
// 403 never reaches the Module, so the admin_audit_events table stays empty.
// This store-level companion asserts the same property for a Module call that
// fails authorization-adjacent validation (empty actor).
func TestAdminGrant_EmptyActorWritesNoAudit(t *testing.T) {
	ctx := context.Background()
	s, _ := openAtomicSQLite(t)
	audit := &billingAuditRecorder{}
	module := newBillingOverSQL(t, s, audit)
	if _, err := module.AdminGrant(ctx, "", "user-1", *big.NewInt(100), "x"); err == nil {
		t.Fatal("empty actor accepted")
	}
	if got := countAuditRows(t, s); got != 0 {
		t.Fatalf("admin_audit_events rows = %d, want 0", got)
	}
}
