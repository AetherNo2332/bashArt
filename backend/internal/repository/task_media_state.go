package repository

import (
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
)

var ErrTaskMediaCleaned = errors.New("task media has been cleaned")

func (r *Repository) rejectCleanedAsset(asset model.Asset) error {
	taskID := assets.GenerationAssetTaskID(asset)
	if taskID == "" {
		return nil
	}
	state, err := r.TaskMediaState(asset.UserID, taskID, asset.ID)
	if err == nil && state == assets.MediaStateCleaned {
		return ErrTaskMediaCleaned
	}
	return err
}

func (r *Repository) TaskMediaState(owner, taskID, outputID string) (string, error) {
	setting, err := r.SystemSettingOptional(assets.MediaStateKey(owner, taskID, outputID))
	if err != nil || setting == nil {
		return "", err
	}
	var state string
	err = json.Unmarshal([]byte(setting.ValueJSON), &state)
	return state, err
}

func (r *Repository) TaskForDirectOutput(owner, outputID string) (*model.Task, error) {
	var rows []model.Task
	// Historical direct references only carry the deterministic output ID.
	// Filter by owner and image type before checking exact descriptor identity.
	err := r.db.Select("id", "user_id", "status", "result_json").Where(
		"user_id = ? AND owner_kind = ? AND type = ? AND status = ? AND result_json LIKE ?", owner, "user", "canvas_image", model.TaskStatusSucceeded, `%"`+outputID+`"%`,
	).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	for i := range rows {
		for _, descriptor := range assets.DirectTaskOutputs(rows[i].ResultJSON) {
			if descriptor.ResourceID == outputID {
				return &rows[i], nil
			}
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (r *Repository) DeleteTaskMediaMirror(owner, taskID, outputID string, keepLocal bool, resource *model.Resource, jobs []model.ResourceDeletionJob) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockUploadStorage(tx, owner); err != nil {
			return err
		}
		repo := New(tx)
		key := assets.MediaStateKey(owner, taskID, outputID)
		state := assets.MediaStateCleaned
		if keepLocal {
			state = assets.MediaStateLocalOnly
		}
		if resource != nil {
			if err := repo.DeleteDetachedResources([]model.Resource{*resource}, jobs); err != nil {
				return err
			}
		} else {
			var existing int64
			if err := tx.Model(&model.Resource{}).Where("user_id = ? AND upload_key = ?", owner, *assets.MediaMirrorUploadKey(taskID, outputID)).Count(&existing).Error; err != nil {
				return err
			}
			if existing != 0 {
				return ErrResourceCleanupSetChanged
			}
		}
		return saveTaskMediaState(tx, key, state)
	})
}

func saveTaskMediaState(tx *gorm.DB, key, state string) error {
	value, err := json.Marshal(state)
	if err != nil {
		return err
	}
	setting := model.SystemSetting{Key: key, ValueJSON: string(value), UpdatedAt: time.Now()}
	if state == assets.MediaStateLocalOnly {
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&setting).Error
	}
	return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "key"}}, DoUpdates: clause.AssignmentColumns([]string{"value_json", "updated_at"})}).Create(&setting).Error
}

func blockCleanedMirrorWrite(tx *gorm.DB, resource *model.Resource) error {
	if resource.IngestMode != model.ResourceIngestModeDirectMirror || resource.UploadKey == nil {
		return nil
	}
	setting, err := New(tx).SystemSettingOptional(assets.MediaStateKeyForUpload(resource.UserID, *resource.UploadKey))
	if err != nil {
		return err
	}
	if setting != nil && setting.ValueJSON == `"cleaned"` {
		return ErrTaskMediaCleaned
	}
	return nil
}

func tombstoneDeletedTaskMedia(tx *gorm.DB, owner string, rows []model.Asset) error {
	for _, row := range rows {
		taskID := assets.GenerationAssetTaskID(row)
		if taskID == "" {
			continue
		}
		if err := saveTaskMediaState(tx, assets.MediaStateKey(owner, taskID, row.ID), assets.MediaStateCleaned); err != nil {
			return err
		}
	}
	return nil
}

func prepareAssetDeletion(tx, query *gorm.DB, owner string, ids []string, rows *[]model.Asset) error {
	if err := lockUploadStorage(tx, owner); err != nil {
		return err
	}
	if err := query.Find(rows).Error; err != nil {
		return err
	}
	if len(ids) == 0 || len(*rows) != len(ids) {
		return gorm.ErrRecordNotFound
	}
	return tombstoneDeletedTaskMedia(tx, owner, *rows)
}
