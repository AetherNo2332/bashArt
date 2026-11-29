package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

const (
	taskIdempotencyApplication = "tasks"
	maxTaskIdempotencyKeyLen   = 160
)

func recordPreparedRoutedModel(routed *RoutedModel, prep ...*creationTaskPreparation) {
	if len(prep) == 0 || prep[0] == nil || routed == nil {
		return
	}
	prep[0].Routed = routed
	cm := routed.ChannelModel
	prep[0].ChannelModel = &cm
	prep[0].ChannelID = cm.ChannelID
	prep[0].ChannelModelID = cm.ID
}

func recordPreparedSystemChannel(channel model.ModelChannel, channelModel model.ChannelModel, prep ...*creationTaskPreparation) {
	if len(prep) == 0 || prep[0] == nil {
		return
	}
	prep[0].ChannelID = channel.ID
	prep[0].ChannelModelID = channelModel.ID
	prep[0].ChannelModel = &channelModel
	prep[0].ChannelUpdatedAt = channel.UpdatedAt
	prep[0].ModelUpdatedAt = channelModel.UpdatedAt
}

func (s *Service) tryIdempotentTaskCreation(userID string, req CreateTaskRequest) (bool, *model.Task, error) {
	if req.creationPrepare != nil || req.admission != nil || req.idempotencySubmission != nil {
		return false, nil, nil
	}
	key, err := taskSubmissionIdempotencyKey(req)
	if err != nil {
		return true, nil, err
	}
	if key == "" {
		return false, nil, nil
	}
	task, err := s.createTaskIdempotent(userID, req, key)
	return true, task, err
}

func taskSubmissionIdempotencyKey(req CreateTaskRequest) (string, error) {
	key := strings.TrimSpace(req.IdempotencyKey)
	if key == "" {
		key = strings.TrimSpace(req.ClientOperationID)
	}
	if key == "" && req.Input != nil {
		if metadata, ok := req.Input["metadata"].(map[string]any); ok {
			key = strings.TrimSpace(stringValue(metadata["clientOperationId"]))
		}
	}
	if len(key) > maxTaskIdempotencyKeyLen {
		return "", cp.NewError(cp.CodeInvalidRequest, "幂等键不能超过 160 个字符")
	}
	return key, nil
}

func taskSubmissionFingerprint(req CreateTaskRequest) (string, error) {
	normalizedInput, err := normalizeTaskInput(req.Input)
	if err != nil {
		return "", err
	}
	encoded, err := json.Marshal([]any{
		strings.TrimSpace(req.ProjectID),
		strings.TrimSpace(req.Type),
		strings.TrimSpace(req.Operation),
		strings.TrimSpace(req.Prompt),
		strings.TrimSpace(req.Provider),
		strings.TrimSpace(req.Model),
		strings.TrimSpace(req.LogicalModelID),
		normalizedInput,
	})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func (s *Service) existingTaskIdempotentReplay(userID, key, fingerprint string) (*model.Task, error) {
	existing, err := s.repo.PlatformSubmissionByKey(userID, taskIdempotencyApplication, key)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if existing.Fingerprint != fingerprint {
		return nil, cp.NewError(cp.CodeIdempotencyConflict, "同一幂等键已用于不同内容的请求")
	}
	task, err := s.repo.TaskForUser(userID, existing.TaskID)
	if err != nil {
		return nil, err
	}
	return taskForOutput(*task), nil
}

func (s *Service) createTaskIdempotent(userID string, req CreateTaskRequest, key string) (*model.Task, error) {
	fingerprint, err := taskSubmissionFingerprint(req)
	if err != nil {
		return nil, err
	}
	if replay, err := s.existingTaskIdempotentReplay(userID, key, fingerprint); replay != nil || err != nil {
		return replay, err
	}
	metadata, _ := req.Input["metadata"].(map[string]any)
	nodeID := stringValue(metadata["nodeId"])
	business, _ := json.Marshal(cp.BusinessRef{
		Application: taskIdempotencyApplication,
		ProjectID:   strings.TrimSpace(req.ProjectID),
		ObjectType:  "task",
		ObjectID:    nodeID,
		OperationID: key,
	})
	submission := &model.PlatformSubmission{
		UserID:         userID,
		Application:    taskIdempotencyApplication,
		IdempotencyKey: key,
		Fingerprint:    fingerprint,
		Capability:     capabilityFromTaskType(strings.TrimSpace(req.Type)),
		BusinessJSON:   string(business),
		ProjectRef:     strings.TrimSpace(req.ProjectID),
		ObjectType:     "task",
		ObjectID:       nodeID,
		OperationID:    key,
	}
	nextReq := req
	nextReq.idempotencySubmission = submission
	task, err := s.CreateTask(userID, nextReq)
	if err != nil {
		if replay, lookupErr := s.existingTaskIdempotentReplay(userID, key, fingerprint); replay != nil || lookupErr != nil {
			return replay, lookupErr
		}
		return nil, err
	}
	return task, nil
}

func ensureTaskInputClientOperationID(normalizedInput map[string]any, clientOperationID string) {
	id := strings.TrimSpace(clientOperationID)
	if id == "" || normalizedInput == nil {
		return
	}
	metadata, _ := normalizedInput["metadata"].(map[string]any)
	if metadata == nil {
		metadata = map[string]any{}
		normalizedInput["metadata"] = metadata
	}
	if stringValue(metadata["clientOperationId"]) == "" {
		metadata["clientOperationId"] = id
	}
}

func (s *Service) serializeAdmittedTaskInput(req CreateTaskRequest, normalizedInput map[string]any) (string, error) {
	ensureTaskInputClientOperationID(normalizedInput, req.ClientOperationID)
	if err := s.protectTaskSecrets(normalizedInput); err != nil {
		return "", err
	}
	inputJSON, err := json.Marshal(normalizedInput)
	if err != nil {
		return "", fmt.Errorf("序列化任务输入失败：%w", err)
	}
	return string(inputJSON), nil
}

func (s *Service) persistAdmittedTask(userID string, req CreateTaskRequest, task *model.Task, normalizedInput map[string]any, billingOrder *model.BillingOrder, policy RuntimePolicySetting) (*model.Task, error) {
	inputJSON, err := s.serializeAdmittedTaskInput(req, normalizedInput)
	if err != nil {
		return nil, err
	}
	task.InputJSON = inputJSON
	if billingOrder != nil {
		task.BillingOrderID = billingOrder.ID
	}
	var submissions []*model.PlatformSubmission
	if req.idempotencySubmission != nil {
		submissions = append(submissions, req.idempotencySubmission)
	}
	err = s.createTaskWithinStorageQuota(task, billingOrder, policy, req.afterTaskCreate, submissions...)
	if errors.Is(err, repository.ErrActiveTaskLimit) {
		return nil, BadAuthRequest(fmt.Sprintf("同时排队或运行的任务最多 %d 个，请等待已有任务完成", policy.Task.ActiveTaskLimit))
	}
	if errors.Is(err, repository.ErrInsufficientCredits) {
		return nil, BadAuthRequest("积分不足，请先使用兑换码充值")
	}
	if errors.Is(err, repository.ErrLogicalModelUnavailable) {
		return nil, BadAuthRequest("所选模型已停用、归档或配置已更新，请重新选择")
	}
	if err != nil {
		// 幂等准入：Agent 的 admission ID 是确定性任务 ID，worker 在"任务已落库、
		// 但运行检查点未落库"之间崩溃后必然用同一 ID 重投。此时任务与计费都已存在，
		// 必须返回既有任务，而不是把它当成准入失败再回写一条假失败工具结果。
		if existing := s.cloudAgentTaskForAdmissionID(userID, req); existing != nil {
			return taskForOutput(*existing), nil
		}
		return nil, err
	}
	s.recordActivity(userID, "task", 1)
	_ = s.log(userID, task.ID, "info", "任务已进入队列", "")
	return taskForOutput(*task), nil
}

func optionalSubmissionSlice(submission *model.PlatformSubmission) []*model.PlatformSubmission {
	if submission == nil {
		return nil
	}
	return []*model.PlatformSubmission{submission}
}

func taskInputClientOperationID(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	var input struct {
		Metadata struct {
			ClientOperationID string `json:"clientOperationId"`
		} `json:"metadata"`
	}
	if json.Unmarshal([]byte(raw), &input) != nil {
		return ""
	}
	return strings.TrimSpace(input.Metadata.ClientOperationID)
}
