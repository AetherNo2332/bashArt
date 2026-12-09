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
	"yingce/backend/internal/storage"
	taskmod "yingce/backend/internal/task"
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
	storedLimit, err := s.StoredFileLimit(userID, policy.Resource.StoredFileGB)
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
	storedLimit, err := s.StoredFileLimit(userID, policy.Resource.StoredFileGB)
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
	if err := taskmod.ValidateStructuredQuota(usage, "asset", true, 0, policy.Resource); err != nil {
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
		return StorageCapacityExceeded(fmt.Sprintf("账号文件容量已达到 %s 上限，请清理素材或购买存储空间后再生成", storage.FormatStorageLimit(storedLimit)))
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

func (s *Service) createTaskWithinStorageQuota(task *model.Task, billingOrder *model.BillingOrder, policy RuntimePolicySetting, hook repository.TaskCreateHook, submission ...*model.PlatformSubmission) error {
	s.storageMu.Lock()
	err := func() error {
		defer s.storageMu.Unlock()
		return createTaskWithStorageQuotaRepository(s.repo, task, billingOrder, policy, hook, submission...)
	}()
	if err == nil {
		s.wakeTaskDispatcher()
	}
	return err
}

func createTaskWithStorageQuotaRepository(repo *repository.Repository, task *model.Task, billingOrder *model.BillingOrder, policy RuntimePolicySetting, hook repository.TaskCreateHook, submission ...*model.PlatformSubmission) error {
	usage, err := repo.UserStorageUsage(task.UserID)
	if err != nil {
		return err
	}
	incomingBytes := int64(len([]byte(task.Prompt)) + len([]byte(task.InputJSON)) + len([]byte(task.Error)))
	if err := taskmod.ValidateTaskQuota(usage, incomingBytes, policy.Resource); err != nil {
		return err
	}
	if billingOrder != nil {
		if hook != nil {
			return repo.CreateTaskWithCreditReservationAndHook(task, billingOrder, policy.Task.ActiveTaskLimit, hook, submission...)
		}
		return repo.CreateTaskWithCreditReservation(task, billingOrder, policy.Task.ActiveTaskLimit, submission...)
	}
	if hook != nil {
		return repo.CreateTaskWithActiveLimitAndHook(task, policy.Task.ActiveTaskLimit, hook, submission...)
	}
	return repo.CreateTaskWithActiveLimit(task, policy.Task.ActiveTaskLimit, submission...)
}

// 任务完成会同时扩张任务历史和画布操作数据，必须在同一临界区核算并原子写入。
func (s *Service) saveTaskCompletionWithinStorageQuota(task *model.Task, resultJSON []byte, opsJSON []byte, hasCanvasOps bool) error {
	policy, err := s.Platform().RuntimePolicy()
	if err != nil {
		return err
	}
	s.storageMu.Lock()
	defer s.storageMu.Unlock()

	usage, err := s.repo.UserStorageUsage(task.UserID)
	if err != nil {
		return err
	}
	publicInputJSON := publicTaskInputJSON(task.InputJSON)
	taskDelta := int64(len(resultJSON) + len(publicInputJSON) - len(task.ResultJSON) - len(task.InputJSON))

	results := make([]model.Result, 0, 2)
	structuredDelta := int64(0)
	if hasCanvasOps {
		results = append(results, model.Result{ID: newID(), UserID: task.UserID, TaskID: task.ID, Kind: "canvas_ops", Payload: string(opsJSON)})
	}
	for index := range results {
		taskDelta += int64(len(results[index].URL) + len(results[index].Payload))
	}
	if err := taskmod.ValidateTaskDataGrowthQuota(usage, taskDelta, policy.Resource); err != nil {
		return err
	}
	if err := taskmod.ValidateStructuredQuota(usage, "canvas", false, structuredDelta, policy.Resource); err != nil {
		return err
	}

	expectedStatus := task.Status
	completed := *task
	completed.Status = model.TaskStatusSucceeded
	completed.Stage = "任务完成"
	completed.Progress = 100
	completed.ResultJSON = string(resultJSON)
	completed.InputJSON = publicInputJSON
	completed.CompletedAt = ptr(time.Now())
	var register func(*repository.Repository) error
	visualImage := strings.Contains(task.InputJSON, "project_asset_image")
	if task.MediaRecoveryJSON != "" || visualImage {
		completed.MediaStage = "completed"
		register = func(repo *repository.Repository) error {
			if s.ResourceWriterForStore == nil {
				return errors.New("task resource transaction writer is not configured")
			}
			scoped, err := s.ResourceWriterForStore(repo)
			if err != nil {
				return err
			}
			if scoped == nil {
				return errors.New("task resource transaction writer is unavailable")
			}
			if s.ProjectWriterForStore == nil {
				return errors.New("task project transaction writer is not configured")
			}
			projectWriter, err := s.ProjectWriterForStore(repo)
			if err != nil {
				return err
			}
			if projectWriter == nil {
				return errors.New("task project transaction writer is unavailable")
			}
			writer := &Service{repo: repo, dataDir: s.dataDir, platform: s.platform, ResourceService: scoped, ProjectRuntime: projectWriter}
			if visualImage {
				finalized, err := projectWriter.FinalizeProjectAssetImageTask(*task, resultJSON)
				if err != nil {
					return err
				}
				encoded := finalized.Result
				if err := taskmod.ValidateTaskDataGrowthQuota(usage, taskDelta+int64(len(encoded)-len(resultJSON)), policy.Resource); err != nil {
					return err
				}
				completed.ResultJSON = string(encoded)
			}
			if task.MediaRecoveryJSON == "" {
				return nil
			}
			if err := writer.RegisterTaskOutputFromTask(completed); err != nil {
				return err
			}
			return writer.registerRecoveredMediaAssets(completed)
		}
	}
	if err := s.repo.SaveTaskCompletionWithRegistration(&completed, expectedStatus, results, register); err != nil {
		return err
	}
	*task = completed
	return nil
}
