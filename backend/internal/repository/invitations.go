package repository

import (
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// 邀请码只存摘要，原文只在创建时返回一次；校验一律按摘要比对。
var ErrInvitationInvalid = errors.New("邀请码无效、已过期或已用完，请联系管理员")

// ActiveInvitation 判断摘要对应的邀请码当前可用（未撤销、未过期、未用完）。
func (r *Repository) ActiveInvitation(hash string, now time.Time) error {
	var count int64
	err := r.db.Model(&model.Invitation{}).
		Where("code_hash = ? AND revoked_at IS NULL AND expires_at > ? AND used_count < max_uses", hash, now).
		Count(&count).Error
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrInvitationInvalid
	}
	return nil
}

func (r *Repository) Invitations(limit, offset int) ([]model.Invitation, int64, error) {
	items := []model.Invitation{}
	var count int64
	if err := r.db.Model(&model.Invitation{}).Count(&count).Error; err != nil {
		return nil, 0, err
	}
	err := r.db.Order("created_at desc, id desc").Limit(limit).Offset(offset).Find(&items).Error
	for i := range items {
		items[i].PricingTier = model.NormalizeUserPricingTier(items[i].PricingTier)
	}
	return items, count, err
}

func (r *Repository) InvitationUses(id string) ([]model.InvitationUse, error) {
	items := []model.InvitationUse{}
	err := r.db.Where("invitation_id = ?", id).Order("created_at desc").Limit(1000).Find(&items).Error
	for i := range items {
		items[i].PricingTier = model.NormalizeUserPricingTier(items[i].PricingTier)
	}
	return items, err
}

func (r *Repository) CreateInvitation(invite *model.Invitation, event *model.AdminAuditEvent) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(invite).Error; err != nil {
			return err
		}
		return tx.Create(event).Error
	})
}

func (r *Repository) RevokeInvitation(id string, event *model.AdminAuditEvent) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&model.Invitation{}).Where("id = ? AND revoked_at IS NULL", id).Update("revoked_at", time.Now())
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		var invite model.Invitation
		if err := tx.First(&invite, "id = ?", id).Error; err != nil {
			return err
		}
		metadata, err := json.Marshal(map[string]string{"pricingTier": model.NormalizeUserPricingTier(invite.PricingTier)})
		if err != nil {
			return err
		}
		event.MetadataJSON = string(metadata)
		return tx.Create(event).Error
	})
}

// CreateInvitedUser 在同一个事务里扣减邀请码用量、创建用户并记录使用明细。
//
// 条件 UPDATE 让并发兑换在 PostgreSQL 上串行化：只有把 used_count 从「未满」推到
// 「已满」的那一次能拿到 RowsAffected=1，其余立刻失败，不会超发。邀请码上的计费档位
// 在这里覆盖用户自带的值——兑换邀请码是这个档位唯一的公开来源。
func (r *Repository) CreateInvitedUser(user *model.User, hash, verificationID, emailCodeID string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		result := tx.Model(&model.Invitation{}).
			Where("code_hash = ? AND revoked_at IS NULL AND expires_at > ? AND used_count < max_uses", hash, now).
			UpdateColumn("used_count", gorm.Expr("used_count + 1"))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrInvitationInvalid
		}
		var invite model.Invitation
		if err := tx.Where("code_hash = ?", hash).First(&invite).Error; err != nil {
			return err
		}
		if invite.PricingTier != "" && invite.PricingTier != model.UserPricingTierStandard && invite.PricingTier != model.UserPricingTierSpecialInvited {
			return ErrInvitationInvalid
		}
		user.PricingTier = model.NormalizeUserPricingTier(invite.PricingTier)
		repo := New(tx)
		var err error
		switch {
		case verificationID != "":
			err = repo.CreateUserWithVerification(user, verificationID)
		case emailCodeID != "":
			err = repo.CreateUserWithEmailVerification(user, emailCodeID, now)
		default:
			err = repo.CreateRegisteredUser(user)
		}
		if err != nil {
			return err
		}
		return tx.Create(&model.InvitationUse{
			ID: kernel.NewID(), InvitationID: invite.ID, UserID: user.ID, PricingTier: user.PricingTier, CreatedAt: now,
		}).Error
	})
}
