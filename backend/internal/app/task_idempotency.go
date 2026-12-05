package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

const taskIdempotencyApplication = "tasks"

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

// SubmitTask 是普通画布与 HTTP /tasks 入口的统一提交门面：全部通过 creationPlatform 提交并记录平台事件，
// 携带幂等键时自动回放同键请求或拦截异内容冲突。
func (s *Service) SubmitTask(userID string, req CreateTaskRequest) (*model.Task, error) {
	key, err := taskSubmissionIdempotencyKey(req)
	if err != nil {
		return nil, err
	}
	return s.submitTaskThroughPlatform(userID, req, key)
}

func (s *Service) tryIdempotentTaskCreation(userID string, req CreateTaskRequest) (bool, *model.Task, error) {
	if req.creationPrepare != nil || req.admission != nil {
		return false, nil, nil
	}
	key, err := taskSubmissionIdempotencyKey(req)
	if err != nil {
		return true, nil, err
	}
	if key == "" {
		return false, nil, nil
	}
	task, err := s.submitTaskThroughPlatform(userID, req, key)
	return true, task, err
}

func (s *Service) submitTaskThroughPlatform(userID string, req CreateTaskRequest, key string) (*model.Task, error) {
	if s.IsDraining() {
		return nil, &AppError{Status: 503, Code: 503, Message: "服务正在维护，暂不接受新的生成任务", Retryable: true}
	}
	if req.admission == nil && (strings.HasPrefix(req.Operation, "cloud_agent") || req.Input["cloudAgent"] != nil) {
		return nil, BadAuthRequest("Agent 任务必须通过 Agent 接口创建")
	}
	metadata, _ := req.Input["metadata"].(map[string]any)
	nodeID := stringValue(metadata["nodeId"])
	task, _, err := (&creationPlatform{s: s}).submitResolved(adapterSubmission{
		UserID:  userID,
		Key:     key,
		TaskReq: req,
		Business: cp.BusinessRef{
			Application: taskIdempotencyApplication,
			ProjectID:   strings.TrimSpace(req.ProjectID),
			ObjectType:  "task",
			ObjectID:    nodeID,
			OperationID: key,
		},
	})
	return task, err
}

func taskSubmissionIdempotencyKey(req CreateTaskRequest) (string, error) {
	return taskmod.SubmissionKey(req.IdempotencyKey, req.ClientOperationID, req.Input)
}

func taskSubmissionFingerprint(req CreateTaskRequest) (string, error) {
	normalizedInput, err := normalizeTaskInput(req.Input)
	if err != nil {
		return "", err
	}
	return taskmod.Fingerprint(taskmod.FingerprintInput{
		ProjectID: req.ProjectID, Type: req.Type, Operation: req.Operation, Prompt: req.Prompt,
		Provider: req.Provider, Model: req.Model, LogicalModelID: req.LogicalModelID, RouteKind: req.RouteKind,
		Input: normalizedInput,
	})
}

func ensureTaskInputClientOperationID(normalizedInput map[string]any, clientOperationID string) {
	taskmod.EnsureInputClientOperationID(normalizedInput, clientOperationID)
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
	err = s.createTaskWithinStorageQuota(task, billingOrder, policy, req.afterTaskCreate)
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

func taskInputClientOperationID(raw string) string {
	return taskmod.InputClientOperationID(raw)
}
