package repository

import (
	"time"

	"gorm.io/gorm/clause"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (r *Repository) ModerationCase(id string) (*model.ModerationCase, error) {
	var row model.ModerationCase
	err := r.db.First(&row, "id = ?", id).Error
	return &row, err
}

func (r *Repository) ModerationCases(reporter, status string, page, limit int) ([]model.ModerationCase, int64, error) {
	q := r.db.Model(&model.ModerationCase{})
	if reporter != "" {
		q = q.Where("reporter_id = ?", reporter)
	}
	if status != "" {
		q = q.Where("status = ?", status)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []model.ModerationCase{}
	err := q.Order("created_at desc, id desc").Offset((page - 1) * limit).Limit(limit).Find(&rows).Error
	return rows, total, err
}

// CreateModerationCase 落库举报前先锁住举报人：并发标签页无法绕过每日上限。
func (r *Repository) CreateModerationCase(row *model.ModerationCase) error {
	var user model.User
	if err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, "id = ?", row.ReporterID).Error; err != nil {
		return err
	}
	var count int64
	if err := r.db.Model(&model.ModerationCase{}).
		Where("reporter_id = ? AND created_at > ?", row.ReporterID, time.Now().UTC().Add(-24*time.Hour)).
		Count(&count).Error; err != nil {
		return err
	}
	if count >= 20 {
		return kernel.RateLimited("今日举报次数已达上限，请通过公示邮箱联系工作人员")
	}
	return r.db.Create(row).Error
}

// UpdateModerationCase 用版本号做乐观锁：两个管理员同时处理时后者必须刷新重做。
func (r *Repository) UpdateModerationCase(row *model.ModerationCase, version int) error {
	result := r.db.Model(&model.ModerationCase{}).Where("id = ? AND version = ?", row.ID, version).Updates(map[string]any{
		"status": row.Status, "resource_id": row.ResourceID, "resource_snapshot": row.ResourceSnapshot,
		"public_reply": row.PublicReply, "quarantined": row.Quarantined, "version": version + 1, "updated_at": time.Now().UTC(),
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return kernel.NewAppError(409, "记录已被其他管理员更新，请刷新后重新处理")
	}
	row.Version = version + 1
	return nil
}

func (r *Repository) AppendModerationEvent(event *model.ModerationEvent) error {
	return r.db.Create(event).Error
}

func (r *Repository) ModerationEvents(caseID string) ([]model.ModerationEvent, error) {
	rows := []model.ModerationEvent{}
	err := r.db.Where("case_id = ?", caseID).Order("created_at asc, id asc").Find(&rows).Error
	return rows, err
}

// HoldModerationResource 在事务内锁住资源并打上留证/隔离标记。
// 锁同时把「留证保留」和「删除」串行化，避免证据刚标记就被清掉。
func (r *Repository) HoldModerationResource(id string, owner string, blocked *bool) (*model.Resource, error) {
	var resource model.Resource
	q := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id)
	if owner != "" {
		q = q.Where("user_id = ?", owner)
	}
	if err := q.First(&resource).Error; err != nil {
		return nil, kernel.NotFound("资源不存在或不可关联")
	}
	if resource.Status != model.ResourceStatusReady {
		return nil, kernel.BadAuthRequest("只能关联已完成上传的资源")
	}
	values := map[string]any{"evidence_held": true}
	if blocked != nil {
		values["moderation_blocked"] = *blocked
		resource.ModerationBlocked = *blocked
	}
	if err := r.db.Model(&model.Resource{}).Where("id = ?", id).Updates(values).Error; err != nil {
		return nil, err
	}
	resource.EvidenceHeld = true
	return &resource, nil
}

// RequireNoModerationHolds 必须被每个资源删除事务在创建外发任务之前调用。
func (r *Repository) RequireNoModerationHolds(ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	var rows []model.Resource
	if err := r.db.Select("id", "evidence_held", "moderation_blocked").
		Where("id IN ?", ids).Order("id").
		Clauses(clause.Locking{Strength: "UPDATE"}).Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		if row.EvidenceHeld || row.ModerationBlocked {
			return kernel.NewAppError(409, "资源已被审核留证，暂不能删除")
		}
	}
	return nil
}

func (r *Repository) ModerationRecentPatrols() ([]model.ModerationEvent, error) {
	rows := []model.ModerationEvent{}
	err := r.db.Where("case_id = ? AND action = ?", "", "patrol").Order("created_at desc").Limit(30).Find(&rows).Error
	return rows, err
}

// ModerationResourceFlags 只给审核显式读取；普通 SaveResource 不写这两个标记。
func (r *Repository) ModerationResourceFlags(id string) (bool, bool, error) {
	var row model.Resource
	err := r.db.Select("id", "moderation_blocked", "evidence_held").First(&row, "id = ?", id).Error
	return row.ModerationBlocked, row.EvidenceHeld, err
}

func (r *Repository) SetModerationEvidence(row *model.ModerationCase) error {
	return r.db.Model(&model.ModerationCase{}).Where("id = ?", row.ID).
		Updates(map[string]any{"resource_snapshot": row.ResourceSnapshot, "evidence_json": row.EvidenceJSON}).Error
}

// SyncModerationBlock 要求调用方持有资源行锁直到提交，从而把跨案子的处置串行化。
func (r *Repository) SyncModerationBlock(resourceID string) error {
	var count int64
	if err := r.db.Model(&model.ModerationCase{}).
		Where("resource_id = ? AND quarantined = ?", resourceID, true).Count(&count).Error; err != nil {
		return err
	}
	return r.db.Model(&model.Resource{}).Where("id = ?", resourceID).
		Update("moderation_blocked", count > 0).Error
}
