package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/shortplay"
	shortplayadapter "yingce/backend/internal/taskadapters/shortplay"

	"yingce/backend/internal/kernel"
)

// 产出媒体文件的任务类型：这些任务成功后必须把结果回存为资源文件。
// 文本任务只增长任务历史数据，不占用账号文件容量。
func taskTypeProducesStoredFile(taskType string) bool {
	switch taskType {
	case "canvas_image", "canvas_video", "canvas_audio":
		return true
	}
	return strings.HasPrefix(taskType, "video_")
}

// requireStoredFileCapacityForTask 是生成任务 admission 阶段的账号文件容量校验。
//
// 账号文件容量此前只在产物回存时校验，上游调用已经发出并扣费，失败只能表现为
// 媒体无法入库。生成任务必须在扣费前确认账号还有可用容量，容量已满时直接拒绝。
func (s *Service) requireStoredFileCapacityForTask(userID string, taskType string, policy RuntimePolicySetting) error {
	// 本仓库的云端 Agent 在已持有 storageMu 的审批与入队事务里也会调用 CreateTask，
	// 并非每条路径都能标记 callerHoldsStorageMu。拿不到锁时退化为只按已存储字节复核：
	// 该任务的容量已在未持锁的干跑 admission 阶段校验过，pending 计数由持锁方继续维护。
	if !s.storageMu.TryLock() {
		return s.requireStoredFileCapacityWithoutPending(userID, taskType, policy)
	}
	defer s.storageMu.Unlock()
	return s.requireStoredFileCapacityWhileLocked(userID, taskType, policy)
}

func (s *Service) requireStoredFileCapacityWithoutPending(userID string, taskType string, policy RuntimePolicySetting) error {
	if !taskTypeProducesStoredFile(taskType) {
		return nil
	}
	storedLimit, err := s.storedFileLimit(userID, policy)
	if err != nil || storedLimit <= 0 {
		return err
	}
	storedBytes, err := s.repo.UserStoredFileBytes(userID)
	if err != nil {
		return err
	}
	return validateStoredFileCapacity(storedBytes, 0, storedLimit)
}

// requireStoredFileCapacityWhileLocked 与上面相同，但调用方必须已经持有 storageMu。
// sync.Mutex 不可重入；审批改参数的干跑 admission 发生在 DecideCloudAgentApproval
// 的临界区内，再次加锁会把测试和线上审批一起卡死。
func (s *Service) requireStoredFileCapacityWhileLocked(userID string, taskType string, policy RuntimePolicySetting) error {
	if !taskTypeProducesStoredFile(taskType) {
		return nil
	}
	storedLimit, err := s.storedFileLimit(userID, policy)
	if err != nil {
		return err
	}
	if storedLimit <= 0 {
		return nil
	}
	storedBytes, err := s.repo.UserStoredFileBytes(userID)
	if err != nil {
		return err
	}
	if err := validateStoredFileCapacity(storedBytes, s.pendingStorage[userID], storedLimit); err != nil {
		return err
	}

	usage, err := s.repo.UserStorageUsage(userID)
	if err != nil {
		return err
	}
	if err := validateStructuredStorageQuotaWithPolicy(usage, "asset", true, 0, policy.Resource); err != nil {
		return err
	}

	day := time.Now().UTC().Format("2006-01-02")
	dailyBytes, err := s.repo.DailyUploadBytes(userID, day)
	if err != nil {
		return err
	}
	dailyLimit := kernel.Megabytes(policy.Resource.DailyUploadMB)
	generatedFileBytes := kernel.Megabytes(policy.Resource.GeneratedFileMB)
	if dailyLimit-dailyBytes <= generatedFileBytes {
		return QuotaExceeded(fmt.Sprintf("每个账号 UTC 自然日上传额度不足以容纳一个最大生成文件（%dMB）", policy.Resource.GeneratedFileMB))
	}
	return nil
}

func validateStoredFileCapacity(storedBytes int64, pendingBytes int64, storedLimit int64) error {
	if storedLimit > 0 && storedBytes+pendingBytes >= storedLimit {
		return StorageCapacityExceeded(fmt.Sprintf("账号文件容量已达到 %s 上限，请清理素材或购买存储空间后再生成", formatStorageLimit(storedLimit)))
	}
	return nil
}

// CreateTaskWithCommit runs a consumer's semantic effect inside the existing
// task admission transaction. The consumer never receives the repository.
func (s *Service) CreateTaskWithCommit(userID string, raw json.RawMessage, effect shortplayadapter.TaskCreatedEffect) (*model.Task, error) {
	if s == nil || s.repo == nil || effect == nil {
		return nil, errors.New("task creation: commit effect is not configured")
	}
	var req CreateTaskRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	if err := restoreShortplayTaskInput(raw, req.Input); err != nil {
		return nil, err
	}
	applied := false
	req.afterTaskCreate = func(tx *repository.Repository, task *model.Task) error {
		if err := effect(tx, task); err != nil {
			return err
		}
		applied = true
		return nil
	}
	s.shortplayTaskMu.Lock()
	hook := s.shortplayTaskHook
	s.shortplayTaskMu.Unlock()
	var task *model.Task
	var err error
	if hook != nil {
		task, err = hook(userID, req)
	} else {
		task, err = s.CreateTask(userID, req)
	}
	if err != nil {
		return nil, err
	}
	if !applied && hook != nil && task != nil {
		err = s.repo.Transaction(func(tx *repository.Repository) error { return req.afterTaskCreate(tx, task) })
		if err != nil {
			return nil, err
		}
	}
	if !applied || task == nil {
		return nil, errors.New("短剧任务创建未在同一事务内绑定 job")
	}
	if hook == nil {
		s.wakeTaskDispatcher()
	}
	return task, nil
}

// Restore domain-produced integers after crossing the JSON admission boundary.
// In particular, resource byte counts must never retain a rounded float64 value.
func restoreShortplayTaskInput(raw json.RawMessage, input map[string]any) error {
	var envelope struct {
		Input json.RawMessage `json:"input"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return err
	}
	values, err := shortplay.DecodeTaskInputValues(envelope.Input)
	if err != nil {
		return err
	}
	if metadata, ok := input["metadata"].(map[string]any); ok && values.AssetID != nil {
		metadata["assetId"] = *values.AssetID
	}
	if options, ok := input["textOptions"].(map[string]any); ok && values.MaxOutputTokens != nil {
		options["maxOutputTokens"] = *values.MaxOutputTokens
	}
	references, _ := input["referenceImages"].([]any)
	for i, value := range values.References {
		if i >= len(references) {
			break
		}
		reference, ok := references[i].(map[string]any)
		if !ok {
			continue
		}
		if value.Bytes != nil {
			reference["bytes"] = *value.Bytes
		}
		if value.Width != nil {
			reference["width"] = *value.Width
		}
		if value.Height != nil {
			reference["height"] = *value.Height
		}
	}
	return nil
}

// SetShortplayTaskHook is the existing test admission hook; production uses CreateTask.
func (s *Service) SetShortplayTaskHook(hook func(userID string, req CreateTaskRequest) (*model.Task, error)) {
	s.shortplayTaskMu.Lock()
	defer s.shortplayTaskMu.Unlock()
	s.shortplayTaskHook = hook
}
