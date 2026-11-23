package app

import (
	"errors"
	"net/http"
	"testing"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newSupplierBillTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&model.User{}, &model.ApiCallLog{}, &model.SupplierBillReconciliation{}, &model.AdminAuditEvent{},
	); err != nil {
		t.Fatal(err)
	}
	return db
}

func supplierBillFixture(t *testing.T) (*Service, *gorm.DB, *model.User, *model.ApiCallLog) {
	t.Helper()
	db := newSupplierBillTestDB(t)
	admin := model.User{ID: "admin-1", Username: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	if err := db.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	callLog := model.ApiCallLog{ID: "log-1", UserID: "admin-1", ChannelID: "channel-1", RequestID: "req-1", Status: model.ApiCallStatusSucceeded}
	if err := db.Create(&callLog).Error; err != nil {
		t.Fatal(err)
	}
	return &Service{repo: repository.New(db)}, db, &admin, &callLog
}

func supplierBillStatus(err error) int {
	var appErr *kernel.AppError
	if errors.As(err, &appErr) {
		return appErr.Status
	}
	return 0
}

func TestCreateSupplierBillRejectsDuplicateIdentity(t *testing.T) {
	svc, db, admin, callLog := supplierBillFixture(t)
	input := SupplierBillInput{BillReference: "bill-1", Currency: "cny", ActualCostMicros: 1_250_000}
	first, err := svc.CreateSupplierBill(admin, callLog.ID, input)
	if err != nil {
		t.Fatalf("first create error = %v", err)
	}
	if first.ProviderRequestID != "req-1" {
		t.Fatalf("provider request id = %q, want the log request id", first.ProviderRequestID)
	}
	if first.Currency != "CNY" {
		t.Fatalf("currency = %q, want normalised CNY", first.Currency)
	}
	if _, err := svc.CreateSupplierBill(admin, callLog.ID, input); supplierBillStatus(err) != http.StatusConflict {
		t.Fatalf("duplicate create status = %d (%v), want 409", supplierBillStatus(err), err)
	}
	var count int64
	if err := db.Model(&model.SupplierBillReconciliation{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("stored rows = %d, want 1 (history must not be overwritten)", count)
	}
}

func TestCreateSupplierBillValidatesInput(t *testing.T) {
	svc, _, admin, callLog := supplierBillFixture(t)
	cases := []struct {
		name  string
		input SupplierBillInput
	}{
		{"missing identity", SupplierBillInput{Currency: "CNY"}},
		{"short currency", SupplierBillInput{BillReference: "b", Currency: "CN"}},
		{"non letter currency", SupplierBillInput{BillReference: "b", Currency: "C1Y"}},
		{"negative actual", SupplierBillInput{BillReference: "b", Currency: "CNY", ActualCostMicros: -1}},
		{"negative estimate", SupplierBillInput{BillReference: "b", Currency: "CNY", EstimatedCostMicros: -1}},
		{"bad sha", SupplierBillInput{BillReference: "b", Currency: "CNY", EvidenceSHA256: "zz"}},
	}
	for _, tc := range cases {
		if _, err := svc.CreateSupplierBill(admin, callLog.ID, tc.input); supplierBillStatus(err) != http.StatusBadRequest {
			t.Fatalf("%s: status = %d (%v), want 400", tc.name, supplierBillStatus(err), err)
		}
	}
}

func TestCreateSupplierBillRequiresAdminAndKnownLog(t *testing.T) {
	svc, db, _, callLog := supplierBillFixture(t)
	member := model.User{ID: "user-1", Username: "member", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	input := SupplierBillInput{BillReference: "bill-1", Currency: "CNY"}
	if _, err := svc.CreateSupplierBill(&member, callLog.ID, input); supplierBillStatus(err) != http.StatusForbidden {
		t.Fatalf("non-admin status = %d (%v), want 403", supplierBillStatus(err), err)
	}
	if _, err := svc.CreateSupplierBill(&member, "missing-log", input); supplierBillStatus(err) != http.StatusForbidden {
		t.Fatalf("non-admin on missing log status = %d (%v), want 403", supplierBillStatus(err), err)
	}
	admin := model.User{ID: "admin-2", Username: "admin2", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	if err := db.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateSupplierBill(&admin, "missing-log", input); supplierBillStatus(err) != http.StatusNotFound {
		t.Fatalf("missing log status = %d (%v), want 404", supplierBillStatus(err), err)
	}
}

func TestSupplierBillsListNewestFirst(t *testing.T) {
	svc, _, admin, callLog := supplierBillFixture(t)
	for _, ref := range []string{"bill-a", "bill-b"} {
		if _, err := svc.CreateSupplierBill(admin, callLog.ID, SupplierBillInput{BillReference: ref, Currency: "USD"}); err != nil {
			t.Fatalf("create %s: %v", ref, err)
		}
	}
	rows, err := svc.AdminSupplierBills(admin, callLog.ID)
	if err != nil {
		t.Fatalf("list error = %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
}
