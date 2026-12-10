package billing

import (
	"context"
	"fmt"
	"testing"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestBillingAutoRefundDefaultsDisabled(t *testing.T) {
	svc := newFinanceScanTestService(t)
	setting, err := svc.BillingAutoRefundSetting(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if setting.Enabled {
		t.Fatal("自动退回默认必须关闭")
	}
	// 关闭时在读取订单之前就返回；测试库未迁移 billing_orders，若误查询会记录告警但仍返回 0。
	if refunded := svc.AutoRefundReviewBilling(t.Context()); refunded != 0 {
		t.Fatalf("关闭时不应退回订单，实际退回 %d", refunded)
	}
}

func TestBillingAutoRefundWorkerKeepsLiveTasksAndCountsChanges(t *testing.T) {
	db := newFinanceScanTestDB(t)
	if err := db.AutoMigrate(&model.SystemSetting{}, &model.Task{}, &model.BillingOrder{}, &model.CreditAccount{}, &model.CreditLedgerEntry{}); err != nil {
		t.Fatal(err)
	}
	svc := newFinanceScanTestRuntime(t, db)
	if err := db.Create(&model.SystemSetting{Key: BillingAutoRefundSettingKey, ValueJSON: `{"enabled":true}`}).Error; err != nil {
		t.Fatal(err)
	}
	for _, status := range []model.TaskStatus{model.TaskStatusRunning, model.TaskStatusFailed} {
		id := string(status)
		for _, value := range []any{
			&model.Task{ID: id, UserID: id, Status: status, BillingOrderID: id},
			&model.CreditAccount{UserID: id, ReservedMicrocredits: 100},
			&model.BillingOrder{ID: id, UserID: id, TaskID: id, IdempotencyKey: id, Status: model.BillingStatusRunning, AmountMicrocredits: 100, UpdatedAt: time.Now().Add(-time.Hour)},
		} {
			if err := db.Create(value).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := svc.AutoRefundReviewBilling(t.Context()); got != 1 {
		t.Fatalf("refunded=%d want 1", got)
	}
	if got := svc.AutoRefundReviewBilling(t.Context()); got != 0 {
		t.Fatalf("repeat refunded=%d want 0", got)
	}
	live, err := svc.deps.Store.BillingOrder(string(model.TaskStatusRunning))
	if err != nil || live.Status != model.BillingStatusRunning {
		t.Fatalf("live order=%+v err=%v", live, err)
	}
	refunded, err := svc.deps.Store.BillingOrder(string(model.TaskStatusFailed))
	if err != nil || refunded.Status != model.BillingStatusRefunded || refunded.ResolutionNote != AutoRefundNote {
		t.Fatalf("refunded order=%+v err=%v", refunded, err)
	}
}

func TestBillingAutoRefundRequiresAdmin(t *testing.T) {
	svc := newFinanceScanTestService(t)
	if _, err := svc.UpdateBillingAutoRefundSetting(&model.User{ID: "user-1", Role: model.UserRoleUser}, BillingAutoRefundSetting{Enabled: true}); err == nil {
		t.Fatal("非管理员不能修改自动退回")
	}
	setting, err := svc.BillingAutoRefundSetting(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if setting.Enabled {
		t.Fatal("被拒绝的请求不能写入开关")
	}
}

func TestBillingAutoRefundScanAdvancesPastFailuresAndBacksOff(t *testing.T) {
	db := newFinanceScanTestDB(t)
	if err := db.AutoMigrate(&model.SystemSetting{}, &model.Task{}, &model.BillingOrder{}, &model.CreditAccount{}, &model.CreditLedgerEntry{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.SystemSetting{Key: BillingAutoRefundSettingKey, ValueJSON: `{"enabled":true}`}).Error; err != nil {
		t.Fatal(err)
	}
	// 相同时间戳覆盖稳定 ID 排序；第一页全部失败，最后一个订单必须仍可被扫描到。
	created := time.Now().Add(-time.Hour)
	for i := 0; i <= AutoRefundBatch; i++ {
		id := fmt.Sprintf("order-%03d", i)
		reserved := int64(0)
		if i == 0 {
			reserved = 100
		}
		for _, value := range []any{
			&model.Task{ID: id, UserID: id, Status: model.TaskStatusFailed},
			&model.CreditAccount{UserID: id, ReservedMicrocredits: reserved},
			&model.BillingOrder{ID: id, UserID: id, TaskID: id, IdempotencyKey: id, Status: model.BillingStatusUncertain, AmountMicrocredits: 100, CreatedAt: created},
		} {
			if err := db.Create(value).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	attempts := 0
	if err := db.Callback().Update().Before("gorm:update").Register("test:refund_attempts", func(tx *gorm.DB) {
		if tx.Statement.Table == "credit_accounts" {
			attempts++
		}
	}); err != nil {
		t.Fatal(err)
	}
	svc := newFinanceScanTestRuntime(t, db)
	if got := svc.AutoRefundReviewBilling(t.Context()); got != 0 || attempts != AutoRefundBatch {
		t.Fatalf("first page refunded=%d attempts=%d", got, attempts)
	}
	if got := svc.AutoRefundReviewBilling(t.Context()); got != 1 || attempts != AutoRefundBatch+1 {
		t.Fatalf("second page refunded=%d attempts=%d", got, attempts)
	}
	if svc.billingAutoRefund.cursor != nil {
		t.Fatal("completed scan must wrap to newest orders")
	}
	if got := svc.AutoRefundReviewBilling(t.Context()); got != 0 || attempts != AutoRefundBatch+1 {
		t.Fatalf("cooling page refunded=%d attempts=%d", got, attempts)
	}
	// 冷却到期后允许重试，而非永久跳过；顺便验证最末页为空时复位。
	for id, failure := range svc.billingAutoRefund.failures {
		failure.retryAt = time.Now().Add(-time.Second)
		svc.billingAutoRefund.failures[id] = failure
	}
	svc.AutoRefundReviewBilling(t.Context())
	svc.AutoRefundReviewBilling(t.Context())
	if attempts != 2*AutoRefundBatch+1 {
		t.Fatalf("retry attempts=%d", attempts)
	}
}

func TestBillingAutoRefundScanSkipsOverlappingRun(t *testing.T) {
	svc := newFinanceScanTestService(t)
	svc.billingAutoRefund.mu.Lock()
	defer svc.billingAutoRefund.mu.Unlock()
	// repo 故意留空：重叠调用必须在访问数据库前返回。
	if got := svc.AutoRefundReviewBilling(t.Context()); got != 0 {
		t.Fatalf("overlapping run refunded=%d", got)
	}
}

func TestBillingAutoRefundBackoffIsBounded(t *testing.T) {
	var scan billingAutoRefundScan
	now := time.Now()
	for i := 0; i < 20; i++ {
		scan.recordFailure("persistent", now)
	}
	if got := scan.failures["persistent"].delay; got != time.Hour {
		t.Fatalf("maximum delay=%s", got)
	}
	for i := 0; i < AutoRefundBatch*20; i++ {
		scan.recordFailure(fmt.Sprint(i), now)
	}
	if len(scan.failures) != AutoRefundBatch*10 {
		t.Fatalf("failure entries=%d", len(scan.failures))
	}
}

func TestBillingAutoRefundCancelledScanDoesNotAdvance(t *testing.T) {
	db := newFinanceScanTestDB(t)
	svc := newFinanceScanTestRuntime(t, db)
	cursor := &AutoRefundCursor{CreatedAt: time.Now(), ID: "previous"}
	svc.billingAutoRefund.cursor = cursor
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := svc.AutoRefundReviewBilling(ctx); got != 0 || svc.billingAutoRefund.cursor != cursor {
		t.Fatalf("cancelled scan refunded=%d cursor=%+v", got, svc.billingAutoRefund.cursor)
	}
}

func newFinanceScanTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}
func newFinanceScanTestService(t *testing.T) *Application {
	t.Helper()
	db := newFinanceScanTestDB(t)
	if err := db.AutoMigrate(&model.SystemSetting{}); err != nil {
		t.Fatal(err)
	}
	return newFinanceScanTestRuntime(t, db)
}
