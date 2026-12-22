package assembly_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"bashart/backend/capability/payment"
	paymentapi "bashart/backend/capability/payment/api"
	paymentstore "bashart/backend/capability/payment/store"
	"bashart/backend/capability/storagequota"
	storagequotaapi "bashart/backend/capability/storagequota/api"
	quotastore "bashart/backend/capability/storagequota/store"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

// storageGrantAdapter mirrors assembly.paymentStorageGrant: the payment port maps
// onto the storagequota grant ledger; a reference-key conflict is the idempotent
// replay, not a failure.
type storageGrantAdapter struct{ module *storagequota.Module }

func (a storageGrantAdapter) IssueStorageGrant(ctx context.Context, req paymentapi.StorageGrantRequest) (paymentapi.StorageGrantResult, error) {
	source := req.Source
	if source == "" {
		source = storagequotaapi.GrantSourcePayment
	}
	_, err := a.module.IssueGrant(ctx, storagequotaapi.IssueGrantRequest{
		UserID:         req.UserID,
		Source:         source,
		PaymentOrderID: req.PaymentOrderID,
		ProductID:      req.ProductID,
		ProductName:    req.ProductName,
		Bytes:          req.Bytes,
		DurationDays:   int32(req.DurationDays),
		Note:           req.Note,
		ReferenceKey:   req.ReferenceKey,
		CreatedBy:      req.CreatedBy,
	})
	if err != nil {
		if errors.Is(err, storagequotaapi.ErrGrantReferenceKeyTaken) {
			return paymentapi.StorageGrantResult{AlreadyIssued: true}, nil
		}
		return paymentapi.StorageGrantResult{}, err
	}
	return paymentapi.StorageGrantResult{}, nil
}

// noopCreditor records nothing: a storage order grants capacity and never reaches
// the microcredit ledger.
type noopCreditor struct{}

func (noopCreditor) CreditTopup(context.Context, paymentapi.TopupCredit) (paymentapi.CreditResult, error) {
	return paymentapi.CreditResult{}, nil
}

// noopCommissionSink records nothing: this seam test exercises the storage grant
// axis, not the affiliate commission axis.
type noopCommissionSink struct{}

func (noopCommissionSink) RecordCommission(context.Context, paymentapi.CommissionRequest) error { return nil }

// TestPayment_StorageOrderGrantsOnceThroughQuotaLedger proves the cross-capability
// seam on a real migrated SQLite file: a paid storage product order lands exactly
// one row in the storagequota grant ledger — source='payment', reference_key
// 'payment:<orderID>', the product's bytes and duration days — and a redelivered
// callback writes nothing a second time.
func TestPayment_StorageOrderGrantsOnceThroughQuotaLedger(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "payment-storage-grant.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	clock := func() time.Time { return time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC) }
	handle, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatalf("sqldb handle: %v", err)
	}
	paymentStore, err := paymentstore.New(paymentstore.Deps{DB: handle, Now: clock})
	if err != nil {
		t.Fatalf("payment store: %v", err)
	}
	quotaStore, err := quotastore.New(quotastore.Deps{DB: handle, Now: clock})
	if err != nil {
		t.Fatalf("storagequota store: %v", err)
	}
	nextQuotaID := 0
	quotaMod, err := storagequota.New(storagequotaapi.Deps{
		Store: quotaStore,
		Now:   clock,
		NewID: func() (string, error) {
			nextQuotaID++
			return fmt.Sprintf("quota-grant-%04d", nextQuotaID), nil
		},
	})
	if err != nil {
		t.Fatalf("storagequota module: %v", err)
	}

	nextID := 0
	newID := func() (string, error) {
		nextID++
		return fmt.Sprintf("payment-order-%04d", nextID), nil
	}
	paymentMod, err := payment.New(paymentapi.Deps{
		Payments:         paymentStore,
		Shop:             paymentStore,
		Gateway:          affiliateTestGateway{},
		Patrol:           paymentStore,
		Creditor:         noopCreditor{},
		Commissions:      noopCommissionSink{},
		StorageGrant:     storageGrantAdapter{module: quotaMod},
		Audit:            noopBillingAuditSink{},
		ChannelConfigs:   paymentStore,
		ShopProductWrite: paymentStore,
		CredentialKey:    bytes.Repeat([]byte("t"), 32),
		Now:              clock,
		NewID:            newID,
		Provider:         "testpay",
	})
	if err != nil {
		t.Fatalf("payment module: %v", err)
	}

	const storageBytes int64 = 100 << 30
	if _, err := db.ExecContext(ctx,
		`INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, kind, storage_bytes, storage_days, per_user_limit, created_at, updated_at)
		 VALUES ('storage-100gb', '100GB 30天', 0, 100, 'CNY', 10, TRUE, 'storage', ?, 30, 0, ?, ?)`,
		storageBytes, clock().Format(time.RFC3339Nano), clock().Format(time.RFC3339Nano)); err != nil {
		t.Fatalf("seed storage product: %v", err)
	}

	order, err := paymentMod.CreateOrder(ctx, "u1", "storage-100gb", "k-storage-e2e")
	if err != nil {
		t.Fatalf("create storage order: %v", err)
	}
	notification := paymentapi.Notification{
		Provider: "testpay", EventID: "evt-storage-e2e",
		ProviderOrderID: order.ProviderOrderID, TradeNo: "trade-storage-e2e",
		PaidCents: order.AmountCents, Currency: order.Currency, Signature: "good", Raw: []byte(`{}`),
	}
	if _, err := paymentMod.HandleNotify(ctx, notification); err != nil {
		t.Fatalf("handle notify: %v", err)
	}

	referenceKey := "payment:" + order.ID
	var grantCount int64
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM user_storage_grants WHERE reference_key = ?`, referenceKey).Scan(&grantCount); err != nil {
		t.Fatalf("count grants: %v", err)
	}
	if grantCount != 1 {
		t.Fatalf("grant rows = %d, want 1", grantCount)
	}

	var source string
	var bytes int64
	var days int32
	var createdBy string
	var paymentOrderID string
	var productID string
	var productName string
	if err := db.QueryRowContext(ctx,
		`SELECT source, bytes, duration_days, created_by, payment_order_id, product_id, product_name FROM user_storage_grants WHERE reference_key = ?`,
		referenceKey).Scan(&source, &bytes, &days, &createdBy, &paymentOrderID, &productID, &productName); err != nil {
		t.Fatalf("read grant: %v", err)
	}
	if source != "payment" || bytes != storageBytes || days != 30 || createdBy != "payment" {
		t.Fatalf("grant = source %q bytes %d days %d created_by %q, want payment/%d/30/payment",
			source, bytes, days, createdBy, storageBytes)
	}
	// B5b: the ledger row carries the payment order id and the product snapshot
	// at settlement time.
	if paymentOrderID != order.ID {
		t.Fatalf("grant payment_order_id = %q, want %q", paymentOrderID, order.ID)
	}
	if productID != "storage-100gb" || productName != "100GB 30天" {
		t.Fatalf("grant product snapshot = id %q name %q, want storage-100gb / 100GB 30天",
			productID, productName)
	}

	// A storage order grants capacity, not microcredits: no credit ledger entry
	// exists under this order reference.
	var creditCount int64
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM credit_ledger_entries WHERE reference_key = ?`, referenceKey).Scan(&creditCount); err != nil {
		t.Fatalf("count credit entries: %v", err)
	}
	if creditCount != 0 {
		t.Fatalf("credit entries = %d, want 0 (storage product does not credit microcredits)", creditCount)
	}

	// Redelivered callback: the already-paid order returns its row, the grant
	// ledger gains no second row.
	if _, err := paymentMod.HandleNotify(ctx, notification); err != nil {
		t.Fatalf("replay notify: %v", err)
	}
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM user_storage_grants WHERE reference_key = ?`, referenceKey).Scan(&grantCount); err != nil {
		t.Fatalf("count grants after replay: %v", err)
	}
	if grantCount != 1 {
		t.Fatalf("grant rows after replay = %d, want 1 (no double grant)", grantCount)
	}
}
