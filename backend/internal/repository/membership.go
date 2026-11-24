package repository

import (
	"time"

	"gorm.io/gorm"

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
