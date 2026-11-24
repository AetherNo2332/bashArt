package repository

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"yingce/backend/internal/model"
)

func (r *Repository) MembershipGrants(userID string) ([]model.MembershipGrant, error) {
	rows := make([]model.MembershipGrant, 0)
	err := r.db.Where("user_id = ?", userID).Order("expires_at desc").Find(&rows).Error
	return rows, err
}

// MembershipContents 永远不取正文：目录接口不序列化 Body，这里连读都不读。
func (r *Repository) MembershipContents(admin bool) ([]model.MembershipContent, error) {
	rows := make([]model.MembershipContent, 0)
	q := r.db.Omit("body").Order("created_at desc")
	if !admin {
		q = q.Where("enabled = ?", true)
	}
	err := q.Find(&rows).Error
	return rows, err
}

func (r *Repository) MembershipContent(id string) (*model.MembershipContent, error) {
	var row model.MembershipContent
	return &row, r.db.First(&row, "id = ?", id).Error
}

func (r *Repository) SaveMembershipContent(row *model.MembershipContent, create bool) error {
	if create {
		return r.db.Create(row).Error
	}
	result := r.db.Model(&model.MembershipContent{}).Where("id = ?", row.ID).Updates(map[string]any{
		"title": row.Title, "summary": row.Summary, "tier": row.Tier, "body": row.Body,
		"enabled": row.Enabled, "updated_at": time.Now(),
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// grantPaymentMembership 在支付成功事务里发放会员权益。
//
// 续费语义：同等级未过期的会员从当前到期时间顺延，而不是从支付时刻重新计时；
// 用户行加锁保证同一用户的并发回调串行化。会员商品可以附带积分与存储空间，
// 两者分别复用已有的发放函数，保证账本与容量记录的唯一来源。
func grantPaymentMembership(tx *gorm.DB, order *model.PaymentOrder, reference string, now time.Time) error {
	if model.MembershipRank(order.MembershipTier) == 0 || order.MembershipDays < 1 || order.MembershipDays > 366 || order.CreditsMicrocredits < 0 {
		return ErrPaymentOrderStateConflict
	}
	var user model.User
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, "id = ?", order.UserID).Error; err != nil {
		return err
	}
	start := now
	var grants []model.MembershipGrant
	if err := tx.Where("user_id = ? AND tier = ? AND expires_at > ?", order.UserID, order.MembershipTier, now).Find(&grants).Error; err != nil {
		return err
	}
	for _, grant := range grants {
		if grant.ExpiresAt.After(start) {
			start = grant.ExpiresAt
		}
	}
	expires := start.Add(time.Duration(order.MembershipDays) * 24 * time.Hour)
	grant := model.MembershipGrant{
		ID: newRepositoryID(), UserID: order.UserID, PaymentOrderID: order.ID, ProductName: order.ProductName,
		Tier: order.MembershipTier, StartsAt: start, ExpiresAt: expires, CreatedAt: now,
	}
	if err := tx.Create(&grant).Error; err != nil {
		return err
	}
	if order.CreditsMicrocredits > 0 {
		if err := creditPaymentTopup(tx, order, reference, now); err != nil {
			return err
		}
	}
	if order.StorageBytes > 0 {
		storage := model.UserStorageGrant{
			ID: newRepositoryID(), UserID: order.UserID, Source: model.UserStorageGrantSourcePayment,
			PaymentOrderID: order.ID, Bytes: order.StorageBytes, ExpiresAt: &expires, CreatedAt: now,
		}
		if err := tx.Create(&storage).Error; err != nil {
			return err
		}
	}
	return nil
}
