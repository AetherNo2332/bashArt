package database

import (
	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

// Studio 会员购买需要给既有商品与订单补会员权益列。版本接在 v115 之后；v111 只建了
// 会员授权与内容两张新表，没有覆盖 Studio 对既有支付表的列扩展（真实副本实测发现）。
const studioMembershipPurchaseColumnsVersion int64 = 116

func init() {
	schemaMigrations = append(schemaMigrations, migration{
		version:  studioMembershipPurchaseColumnsVersion,
		name:     "studio_membership_purchase_columns",
		checksum: "sha256:studio-membership-purchase-columns-v116-20261124",
		apply:    migrateStudioMembershipPurchaseColumns,
	})
}

// migrateStudioMembershipPurchaseColumns 给商品与订单补 membership_tier / membership_days。
// 历史行保持空串与 0（非会员商品），不改变任何金额或订单状态。
func migrateStudioMembershipPurchaseColumns(tx *gorm.DB) error {
	for _, item := range []any{&model.TopupProduct{}, &model.PaymentOrder{}} {
		if !tx.Migrator().HasTable(item) {
			continue
		}
		for _, column := range []string{"MembershipTier", "MembershipDays"} {
			if tx.Migrator().HasColumn(item, column) {
				continue
			}
			if err := tx.Migrator().AddColumn(item, column); err != nil {
				return err
			}
		}
	}
	return nil
}
