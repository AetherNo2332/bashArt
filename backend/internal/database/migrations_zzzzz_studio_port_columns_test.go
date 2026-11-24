package database

import (
	"testing"

	"yingce/backend/internal/model"
)

// TestStudioMembershipPurchaseColumnsUpgrade 覆盖真实副本发现的缺口：v115 的支付表
// 没有会员权益列，升级到 v116 必须补列且不动历史行。
func TestStudioMembershipPurchaseColumnsUpgrade(t *testing.T) {
	db := openStudioPortDB(t, "studio-port-membership-columns")
	migrateFixtureToVersion(t, db, studioMembershipPurchaseColumnsVersion-1)

	if err := db.Exec("ALTER TABLE topup_products DROP COLUMN membership_tier").Error; err != nil {
		t.Fatalf("drop product tier: %v", err)
	}
	if err := db.Exec("ALTER TABLE topup_products DROP COLUMN membership_days").Error; err != nil {
		t.Fatalf("drop product days: %v", err)
	}
	if err := db.Exec("ALTER TABLE payment_orders DROP COLUMN membership_tier").Error; err != nil {
		t.Fatalf("drop order tier: %v", err)
	}
	if err := db.Exec("ALTER TABLE payment_orders DROP COLUMN membership_days").Error; err != nil {
		t.Fatalf("drop order days: %v", err)
	}
	if err := db.Exec(
		"INSERT INTO topup_products (id, name, kind, amount_fen, currency, credits_microcredits) VALUES (?, ?, ?, ?, ?, ?)",
		"product-legacy", "旧积分包", "credits", 600, "CNY", 6_000_000,
	).Error; err != nil {
		t.Fatalf("insert legacy product: %v", err)
	}

	if err := MigrateSchema(db); err != nil {
		t.Fatalf("MigrateSchema() error = %v", err)
	}
	status, err := ReadSchemaStatus(db)
	if err != nil {
		t.Fatalf("ReadSchemaStatus() error = %v", err)
	}
	if !status.Ready || status.Current != CurrentSchemaVersion {
		t.Fatalf("unexpected status after upgrade: %#v", status)
	}
	if status.Current < studioMembershipPurchaseColumnsVersion {
		t.Fatalf("schema %d is below the membership column migration %d", status.Current, studioMembershipPurchaseColumnsVersion)
	}
	for _, item := range []struct {
		model  any
		column string
	}{
		{&model.TopupProduct{}, "MembershipTier"},
		{&model.TopupProduct{}, "MembershipDays"},
		{&model.PaymentOrder{}, "MembershipTier"},
		{&model.PaymentOrder{}, "MembershipDays"},
	} {
		if !db.Migrator().HasColumn(item.model, item.column) {
			t.Fatalf("upgrade did not restore %s on %T", item.column, item.model)
		}
	}

	var tier string
	var days int
	if err := db.Table("topup_products").
		Select("membership_tier, membership_days").
		Where("id = ?", "product-legacy").
		Row().Scan(&tier, &days); err != nil {
		t.Fatalf("read legacy product: %v", err)
	}
	if tier != "" || days != 0 {
		t.Fatalf("legacy product membership = (%q, %d), want empty and 0", tier, days)
	}

	// 重复执行仍幂等。
	if err := MigrateSchema(db); err != nil {
		t.Fatalf("second MigrateSchema() error = %v", err)
	}
}
