package application

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
	taskmod "yingce/backend/internal/task"
)

func ProducesStoredFile(kind string) bool {
	switch kind {
	case "canvas_image", "canvas_video", "canvas_audio":
		return true
	}
	return strings.HasPrefix(kind, "video_")
}
func (r *Runtime) requireStorage(user, kind string, policy Policy, held bool) error {
	if held {
		return r.requireStorageLocked(user, kind, policy)
	}
	if !r.lock.TryLock() {
		return r.requireStorageWithoutPending(user, kind, policy)
	}
	defer r.lock.Unlock()
	return r.requireStorageLocked(user, kind, policy)
}
func (r *Runtime) requireStorageWithoutPending(user, kind string, p Policy) error {
	if !ProducesStoredFile(kind) {
		return nil
	}
	limit, err := r.effects.StoredLimit(user, p.Resource.StoredFileGB)
	if err != nil || limit <= 0 {
		return err
	}
	stored, err := r.store.UserStoredFileBytes(user)
	if err != nil {
		return err
	}
	return validateStoredCapacity(stored, 0, limit)
}
func (r *Runtime) requireStorageLocked(user, kind string, p Policy) error {
	if !ProducesStoredFile(kind) {
		return nil
	}
	limit, err := r.effects.StoredLimit(user, p.Resource.StoredFileGB)
	if err != nil || limit <= 0 {
		return err
	}
	stored, err := r.store.UserStoredFileBytes(user)
	if err != nil {
		return err
	}
	if err := validateStoredCapacity(stored, r.effects.PendingBytes(user), limit); err != nil {
		return err
	}
	usage, err := r.store.UserStorageUsage(user)
	if err != nil {
		return err
	}
	if err := validateStructured(usage, true, p.Resource); err != nil {
		return err
	}
	daily, err := r.store.DailyUploadBytes(user, time.Now().UTC().Format("2006-01-02"))
	if err != nil {
		return err
	}
	if kernel.Megabytes(p.Resource.DailyUploadMB)-daily <= kernel.Megabytes(p.Resource.GeneratedFileMB) {
		return kernel.QuotaExceeded(fmt.Sprintf("每个账号 UTC 自然日上传额度不足以容纳一个最大生成文件（%dMB）", p.Resource.GeneratedFileMB))
	}
	return nil
}
func validateStoredCapacity(stored, pending, limit int64) error {
	if limit > 0 && stored+pending >= limit {
		return kernel.StorageCapacityExceeded(fmt.Sprintf("账号文件容量已达到 %s 上限，请清理素材或购买存储空间后再生成", storage.FormatStorageLimit(limit)))
	}
	return nil
}

func ValidateStoredFileCapacity(stored, pending, limit int64) error {
	return validateStoredCapacity(stored, pending, limit)
}

func (r *Runtime) RequireStoredFileCapacity(user, kind string, policy Policy) error {
	if r == nil {
		return ErrUnavailable
	}
	return r.requireStorage(user, kind, policy, false)
}
func validateGrowth(usage StorageUsage, delta int64, p ResourcePolicy) error {
	if usage.TaskBytes+delta > kernel.Gigabytes(p.TaskDataGB) {
		return kernel.QuotaExceeded(fmt.Sprintf("账号任务历史数据已达到 %dGB 上限，请联系管理员归档", p.TaskDataGB))
	}
	return nil
}
func validateStructured(usage StorageUsage, creatingAsset bool, p ResourcePolicy) error {
	if usage.AssetBytes+usage.CanvasBytes > kernel.Megabytes(p.StructuredDataMB) {
		return kernel.QuotaExceeded(fmt.Sprintf("账号画布和素材数据已达到 %dMB 上限，请先删除不需要的内容", p.StructuredDataMB))
	}
	if creatingAsset && usage.AssetCount >= p.AssetCount {
		return kernel.QuotaExceeded(fmt.Sprintf("账号素材数量已达到 %d 个上限", p.AssetCount))
	}
	return nil
}
func (r *Runtime) createWithinQuota(t *model.Task, order *model.BillingOrder, p Policy, effect TaskCreatedEffect, record *model.PlatformSubmission, held bool) error {
	err := func() error {
		if !held {
			r.lock.Lock()
			defer r.lock.Unlock()
		}
		return CommitTransactionTask(r.store, t, order, p, effect, record)
	}()
	if err != nil {
		return err
	}
	r.effects.Wake()
	return nil
}

// SaveTaskCompletionWithinStorageQuota preserves status/lease authority from t;
// it does not reset failed/manual-recovery state before the conditional write.
func (r *Runtime) SaveTaskCompletionWithinStorageQuota(t *model.Task, result, ops json.RawMessage, hasOps bool) error {
	if r == nil || t == nil {
		return ErrUnavailable
	}
	p, err := r.effects.Policy(context.Background())
	if err != nil {
		return err
	}
	r.lock.Lock()
	defer r.lock.Unlock()
	usage, err := r.store.UserStorageUsage(t.UserID)
	if err != nil {
		return err
	}
	publicInput := taskmod.PublicTaskInputJSON(t.InputJSON)
	delta := int64(len(result) + len(publicInput) - len(t.ResultJSON) - len(t.InputJSON))
	results := make([]model.Result, 0, 2)
	if hasOps {
		results = append(results, model.Result{ID: r.effects.NewID(), UserID: t.UserID, TaskID: t.ID, Kind: "canvas_ops", Payload: string(ops)})
	}
	for _, row := range results {
		delta += int64(len(row.URL) + len(row.Payload))
	}
	if err := validateGrowth(usage, delta, p.Resource); err != nil {
		return err
	}
	if err := validateStructured(usage, false, p.Resource); err != nil {
		return err
	}
	completed := *t
	completed.Status = model.TaskStatusSucceeded
	completed.Stage = "任务完成"
	completed.Progress = 100
	completed.ResultJSON = string(result)
	completed.InputJSON = publicInput
	now := time.Now()
	completed.CompletedAt = &now
	register := r.completionRegistration(t, &completed, result, usage, delta, p.Resource)
	if err := r.store.SaveCompletion(&completed, t.Status, results, register); err != nil {
		return err
	}
	*t = completed
	return nil
}
func (r *Runtime) completionRegistration(original, completed *model.Task, result json.RawMessage, usage StorageUsage, delta int64, p ResourcePolicy) func(CompletionTxPort) error {
	// Preserve the original input marker check, including legacy embedded metadata.
	visual := strings.Contains(original.InputJSON, "project_asset_image")
	if original.MediaRecoveryJSON == "" && !visual {
		return nil
	}
	completed.MediaStage = "completed"
	return func(tx CompletionTxPort) error {
		if replayNil(tx) {
			return ErrUnavailable
		}
		if visual {
			raw, err := tx.FinalizeProjectImage(*original, result)
			if err != nil {
				return err
			}
			if err := validateGrowth(usage, delta+int64(len(raw)-len(result)), p); err != nil {
				return err
			}
			completed.ResultJSON = string(raw)
		}
		if original.MediaRecoveryJSON == "" {
			return nil
		}
		return tx.RegisterRecoveredOutputs(*completed)
	}
}
