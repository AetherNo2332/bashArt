package database

import (
	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

// Studio 二开扩展迁移接在 fork v110 之后。版本号只追加、不改写：
// v1–v77 是上游历史，v78–v85 与 v108–v110 是 fork 自有迁移，v86–v101 是
// 上游 v78–v93 的映射。二开 5 项从这里起编，对应 Studio 交付的 v72–v75、v82。
const (
	studioMembershipMigrationVersion            int64 = 111
	studioInvitationsMigrationVersion           int64 = 112
	studioSpecialInvitedPricingMigrationVersion int64 = 113
	studioContentModerationMigrationVersion     int64 = 114
	supplierBillReconciliationMigrationVersion  int64 = 115
)

func init() { schemaMigrations = append(schemaMigrations, studioPortMigrations...) }

var studioPortMigrations = []migration{
	{version: studioMembershipMigrationVersion, name: "studio_membership", checksum: "sha256:studio-membership-v111-20261124", apply: migrateStudioMembership},
	{version: studioInvitationsMigrationVersion, name: "studio_invitations", checksum: "sha256:studio-invitations-v112-20261124", apply: migrateStudioInvitations},
	{version: studioSpecialInvitedPricingMigrationVersion, name: "studio_special_invited_pricing", checksum: "sha256:studio-special-invited-pricing-v113-20261124", apply: migrateStudioSpecialInvitedPricing},
	{version: studioContentModerationMigrationVersion, name: "studio_content_moderation", checksum: "sha256:studio-content-moderation-v114-20261124", apply: migrateStudioContentModeration},
	{version: supplierBillReconciliationMigrationVersion, name: "supplier_bill_reconciliation", checksum: "sha256:supplier-bill-reconciliation-v115-20261124", apply: migrateSupplierBillReconciliation},
}

// migrateStudioMembership 只建会员授权与内容两张表。Studio 的同名迁移顺带
// AutoMigrate 了 TopupProduct/PaymentOrder，那两张表在本仓库由 v5 建立，不重复迁移。
func migrateStudioMembership(tx *gorm.DB) error {
	return tx.AutoMigrate(&model.MembershipGrant{}, &model.MembershipContent{})
}

func migrateStudioInvitations(tx *gorm.DB) error {
	return tx.AutoMigrate(&model.Invitation{}, &model.InvitationUse{})
}

// migrateStudioSpecialInvitedPricing 给用户、订单与邀请补计费档位列，并把历史行
// 归一到标准档。旧行没有档位，标准档与既有行为一致，不改动任何金额。
// 表不存在时跳过：部分升级或空库上先建表，档位列由该表的建表语句一并带上。
func migrateStudioSpecialInvitedPricing(tx *gorm.DB) error {
	for _, item := range []any{&model.User{}, &model.Invitation{}, &model.InvitationUse{}, &model.BillingOrder{}} {
		if !tx.Migrator().HasTable(item) {
			continue
		}
		if !tx.Migrator().HasColumn(item, "PricingTier") {
			if err := tx.Migrator().AddColumn(item, "PricingTier"); err != nil {
				return err
			}
		}
		if err := tx.Model(item).
			Where("pricing_tier IS NULL OR pricing_tier = ?", "").
			UpdateColumn("pricing_tier", model.UserPricingTierStandard).Error; err != nil {
			return err
		}
	}
	return nil
}

// migrateStudioContentModeration 给资源补隔离与证据保留列，再建举报案子与事件表。
// 隔离列默认 false，历史资源不受影响。
func migrateStudioContentModeration(tx *gorm.DB) error {
	for _, column := range []string{"ModerationBlocked", "EvidenceHeld"} {
		if !tx.Migrator().HasColumn(&model.Resource{}, column) {
			if err := tx.Migrator().AddColumn(&model.Resource{}, column); err != nil {
				return err
			}
		}
	}
	return tx.AutoMigrate(&model.ModerationCase{}, &model.ModerationEvent{})
}

func migrateSupplierBillReconciliation(tx *gorm.DB) error {
	return tx.AutoMigrate(&model.SupplierBillReconciliation{})
}
