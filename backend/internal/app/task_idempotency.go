package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
	"yingce/backend/internal/logicalmodel"

	"yingce/backend/internal/agent/queue"
	cp "yingce/backend/internal/creationplatform"
	cpapp "yingce/backend/internal/creationplatform/application"
	agentapp "yingce/backend/internal/ecommerceagent/application"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

const taskIdempotencyApplication = "tasks"

func recordPreparedRoutedModel(routed *logicalmodel.RoutedModel, prep ...*creationTaskPreparation) {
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
	if s.CreationGeneration == nil {
		return nil, cpapp.ErrApplicationUnavailable
	}
	fingerprint, err := taskSubmissionFingerprint(req)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(req.Input)
	if err != nil {
		return nil, err
	}
	metadata, _ := req.Input["metadata"].(map[string]any)
	nodeID := stringValue(metadata["nodeId"])
	task, _, err := s.CreationGeneration.SubmitResolved(cpapp.ResolvedSubmission{
		UserID:      userID,
		Key:         key,
		Fingerprint: fingerprint,
		Request: cpapp.TaskRequest{
			ProjectID: req.ProjectID, Type: req.Type, Operation: req.Operation, Prompt: req.Prompt,
			Provider: req.Provider, Model: req.Model, LogicalModelID: req.LogicalModelID, RouteKind: req.RouteKind,
			IdempotencyKey: req.IdempotencyKey, ClientOperationID: req.ClientOperationID,
			Input: raw, TraceID: req.TraceID, RequestID: req.RequestID, WorkbenchKind: req.workbenchKind,
		},
		Prepare: func() (cpapp.PreparedTask, error) {
			// Copy the actual request, not its JSON projection: admission, control,
			// transaction hooks and lock ownership are process-local authority.
			original := req
			prepared := &creationTaskPreparation{}
			if req.creationPrepare != nil {
				prepared.PinnedRoute = req.creationPrepare.PinnedRoute
			}
			original.creationPrepare = prepared
			value, err := s.CreateTask(userID, original)
			if err != nil {
				return cpapp.PreparedTask{}, err
			}
			return cpapp.PreparedTask{Task: value, Order: prepared.Order, Routed: prepared.Routed,
				PinnedRoute: prepared.PinnedRoute, ChannelID: prepared.ChannelID,
				ChannelModelID: prepared.ChannelModelID, ChannelModel: prepared.ChannelModel,
				ChannelUpdatedAt: prepared.ChannelUpdatedAt, ModelUpdatedAt: prepared.ModelUpdatedAt}, nil
		},
		Commit: func(task *model.Task, order *model.BillingOrder, record *model.PlatformSubmission, drama *model.DramaJob) error {
			return s.commitResolvedTaskRequest(req, task, order, record, drama)
		},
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

// canvasTaskControl is a pure declaration; authorization remains in the shared control plane.
func canvasTaskControl(canvasID string) *taskControlSpec {
	canvasID = strings.TrimSpace(canvasID)
	if canvasID == "" {
		return nil
	}
	return &taskControlSpec{
		Target:   taskmod.TargetRef{Kind: identity.ResourceKind("canvas"), ID: canvasID},
		Consumer: taskmod.ConsumerKind("canvas"),
	}
}

// GenerationRuntime has already protected task.InputJSON before invoking Commit.
func (s *Service) commitResolvedTaskRequest(req CreateTaskRequest, task *model.Task, order *model.BillingOrder, record *model.PlatformSubmission, drama *model.DramaJob) error {
	if req.afterTaskCreate == nil && req.control == nil && !req.callerHoldsStorageMu {
		return s.CommitCreationPlatformTask(task, order, record, drama)
	}
	if drama != nil {
		// SubmitTask does not supply drama jobs. Reject an invalid combined
		// authority instead of silently dropping its private transaction hooks.
		return errors.New("resolved task request cannot combine private hooks with a drama job")
	}
	hook, err := s.resolvedTaskCreateHook(req, task)
	if err != nil {
		return err
	}
	if order != nil {
		task.BillingOrderID = order.ID
	}
	policy, err := s.Platform().RuntimePolicy()
	if err != nil {
		return err
	}
	if req.callerHoldsStorageMu {
		err = createTaskWithStorageQuotaRepository(s.repo, task, order, policy, hook, record)
		if err == nil {
			s.wakeTaskDispatcher()
		}
	} else {
		err = s.createTaskWithinStorageQuota(task, order, policy, hook, record)
	}
	if err != nil {
		return err
	}
	s.AnalyticsApplication.RecordActivity(task.UserID, "task", 1)
	if task.Status == model.TaskStatusTextReplay {
		_ = s.log(task.UserID, task.ID, "info", "文本持久化任务已创建（前端自管）", "")
	} else {
		_ = s.log(task.UserID, task.ID, "info", "任务已进入队列", "")
	}
	return nil
}

func (s *Service) resolvedTaskCreateHook(req CreateTaskRequest, task *model.Task) (repository.TaskCreateHook, error) {
	hook := req.afterTaskCreate
	if hook == nil {
		var err error
		hook, err = s.EcommercePlatformTaskHook(task)
		if err != nil {
			return nil, err
		}
	}
	if req.control == nil {
		return hook, nil
	}
	if s.taskControl == nil {
		return nil, errTaskControlUnavailable
	}
	principal, err := s.TaskPrincipal(task.UserID)
	if err != nil {
		return nil, err
	}
	grant, err := s.taskControl.GrantForTarget(context.Background(), principal, req.control.Target)
	if err != nil {
		return nil, err
	}
	binding, err := taskmod.NewControlBinding(task, principal.Owner, req.control.Target, req.control.Consumer, grant, time.Now())
	if err != nil {
		return nil, err
	}
	return func(tx *repository.Repository, created *model.Task) error {
		if hook != nil {
			if err := hook(tx, created); err != nil {
				return err
			}
		}
		return tx.CreateTaskControlBinding(binding)
	}, nil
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
	return taskmod.SerializeInput(func(input map[string]any) error { return s.protectTaskSecrets(input) }, normalizedInput, req.ClientOperationID)
}

func (s *Service) persistAdmittedTask(userID string, req CreateTaskRequest, task *model.Task, normalizedInput map[string]any, billingOrder *model.BillingOrder, policy RuntimePolicySetting) (*model.Task, error) {
	// Ecommerce-agent 策划提交在同一事务里写控制面绑定；其他任务返回 nil 钩子。
	if req.afterTaskCreate == nil {
		hook, err := s.EcommerceCreateTaskHook(userID, task.ProjectID, normalizedInput)
		if err != nil {
			return nil, err
		}
		req.afterTaskCreate = hook
	}
	value, err := taskmod.PersistAdmitted(persistHost{service: s, req: req, policy: policy}, taskmod.PersistRequest{
		UserID: userID, Task: task, Input: normalizedInput, Order: billingOrder,
		ClientOperationID: req.ClientOperationID, ActiveTaskLimit: policy.Task.ActiveTaskLimit,
		AfterCreate: req.afterTaskCreate,
	})
	if err != nil {
		return nil, taskRuleError(err)
	}
	return taskForOutput(*value), nil
}

// persistHost 把 Service 的密钥保护、配额写入、admission 回放与审计接到 task 端口。
type persistHost struct {
	service *Service
	req     CreateTaskRequest
	policy  RuntimePolicySetting
}

func (h persistHost) ProtectSecrets(input map[string]any) error {
	return h.service.protectTaskSecrets(input)
}

func (h persistHost) CreateTaskWithinQuota(value *model.Task, order *model.BillingOrder, after repository.TaskCreateHook) error {
	return h.service.createTaskWithinStorageQuota(value, order, h.policy, after)
}

func (h persistHost) AdmissionTaskForID(userID, taskID string) *model.Task {
	if h.service == nil || h.service.repo == nil || h.req.admission == nil || taskID != h.req.admission.ID {
		return nil
	}
	return queue.TaskForAdmission(h.service.repo, userID, queue.TaskAdmission{
		ID: h.req.admission.ID, AgentRunID: h.req.admission.AgentRunID,
	})
}

func (h persistHost) RecordActivity(userID, activity string, count int) {
	h.service.AnalyticsApplication.RecordActivity(userID, activity, count)
}

func (h persistHost) Log(userID, taskID, level, message, payload string) error {
	return h.service.log(userID, taskID, level, message, payload)
}

func taskInputClientOperationID(raw string) string {
	return taskmod.InputClientOperationID(raw)
}

func (s *Service) EcommerceTaskSubmissionControl(userID, projectID string) (repository.TaskCreateHook, error) {
	if s == nil || s.EcommerceAgentRuntime == nil {
		return nil, agentapp.ErrUnavailable
	}
	hook, err := s.EcommerceAgentRuntime.EcommerceTaskSubmissionControl(userID, projectID)
	if err != nil || hook == nil {
		return nil, err
	}
	if s.EcommerceTaskHookFactory == nil {
		return nil, errors.New("ecommerce task transaction adapter is not configured")
	}
	return s.EcommerceTaskHookFactory(hook), nil
}
func (s *Service) EcommercePlatformTaskHook(row *model.Task) (repository.TaskCreateHook, error) {
	if row == nil {
		return nil, nil
	}
	if s == nil || s.EcommerceAgentRuntime == nil {
		return nil, agentapp.ErrUnavailable
	}
	hook, err := s.EcommerceAgentRuntime.EcommercePlatformTaskHook(row)
	if err != nil || hook == nil {
		return nil, err
	}
	if s.EcommerceTaskHookFactory == nil {
		return nil, errors.New("ecommerce task transaction adapter is not configured")
	}
	return s.EcommerceTaskHookFactory(hook), nil
}
func (s *Service) EcommerceCreateTaskHook(userID, projectID string, input map[string]any) (repository.TaskCreateHook, error) {
	if s == nil || s.EcommerceAgentRuntime == nil {
		return nil, agentapp.ErrUnavailable
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	hook, err := s.EcommerceAgentRuntime.EcommerceCreateTaskHook(userID, projectID, raw)
	if err != nil || hook == nil {
		return nil, err
	}
	if s.EcommerceTaskHookFactory == nil {
		return nil, errors.New("ecommerce task transaction adapter is not configured")
	}
	return s.EcommerceTaskHookFactory(hook), nil
}

// Preserve the typed request and its internal hooks through creative admission.
func (s *Service) CreateEcommercePlanningTask(userID, projectID string, req CreateTaskRequest) (*model.Task, error) {
	raw, err := json.Marshal(req.Input)
	if err != nil {
		return nil, err
	}
	updated, err := s.PreparePlanningAdmission(userID, projectID, req.Type, raw)
	if err != nil {
		return nil, err
	}
	var values map[string]any
	decoder := json.NewDecoder(bytes.NewReader(updated))
	decoder.UseNumber()
	if err := decoder.Decode(&values); err != nil {
		return nil, err
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return nil, errors.New("JSON contains trailing data")
		}
		return nil, err
	}
	values, err = taskmod.NormalizeInput(values)
	if err != nil {
		return nil, err
	}
	req.Input, req.ProjectID = values, projectID
	return s.CreateTask(userID, req)
}

// RequireUserAccess validates the account and its current group snapshot.
func (s *Service) RequireUserAccess(userID string) error {
	if s == nil || s.repo == nil {
		return errTaskPrincipalUnavailable
	}
	_, err := s.userGroupAccess(userID)
	return err
}
