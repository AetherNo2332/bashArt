package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

// taskLifecycleCoordinator 负责任务重试与取消这类会改变任务状态的写命令。
// 读模型和 worker 执行细节留在各自边界，避免写命令跨层拼接状态更新。
type taskLifecycleCoordinator struct {
	service *Service
}

func newTaskLifecycleCoordinator(service *Service) *taskLifecycleCoordinator {
	return &taskLifecycleCoordinator{service: service}
}

func (s *Service) taskLifecycle() *taskLifecycleCoordinator {
	if s.taskLifecycleCoordinator != nil {
		return s.taskLifecycleCoordinator
	}
	// 部分单元测试直接构造 Service 字面量；延迟创建保持这些测试和内部工具兼容。
	return newTaskLifecycleCoordinator(s)
}

func (w *taskLifecycleCoordinator) retryTask(userID string, id string) (*model.Task, error) {
	value, err := taskmod.NewRetryer(w.service.repo, retryHost{service: w.service}).Retry(userID, id)
	var life *taskmod.LifecycleError
	if errors.As(err, &life) {
		return nil, &AppError{Status: life.Status, Code: life.Code, Reason: kernel.ErrorReason(life.Reason), Message: life.Message, Retryable: life.Retryable}
	}
	if err != nil {
		return nil, err
	}
	return taskForOutput(*value), nil
}

// retryHost 把 Service 的重试前置能力接到 task 的窄端口，不暴露完整组合根。
type retryHost struct{ service *Service }

func (h retryHost) Draining() bool { return h.service.IsDraining() }

func (h retryHost) DecryptInput(raw string) (string, error) {
	return h.service.decryptTaskInputJSON(raw)
}

func (h retryHost) RequireTaskFeatures(userID, projectID, taskType, operation, workbenchKind string, input map[string]any) error {
	raw, err := json.Marshal(input)
	if err != nil {
		return err
	}
	return h.service.RequireTaskGenerationFeaturesRaw(userID, projectID, taskType, operation, workbenchKind, raw)
}

func (h retryHost) PrepareLogicalRetry(value *model.Task, input map[string]any) error {
	return h.service.prepareLogicalTaskRetry(value, input)
}

func (h retryHost) RequireCustomChannels(input map[string]any) error {
	return h.service.requireCustomChannelsForTaskInput(input)
}

func (h retryHost) CappedRetryBillingOrder(userID string, value *model.Task, input map[string]any) (*model.BillingOrder, error) {
	order, err := h.service.taskBillingOrder(userID, value, input)
	if err != nil {
		return nil, err
	}
	if h.service.CreationGeneration == nil {
		return nil, cpapp.ErrApplicationUnavailable
	}
	return order, h.service.CreationGeneration.ApplyRetryCap(userID, value, order)
}

func (h retryHost) ActiveTaskLimit() (int, error) {
	policy, err := h.service.Platform().RuntimePolicy()
	if err != nil {
		return 0, err
	}
	return policy.Task.ActiveTaskLimit, nil
}

func (h retryHost) EnsureProjectActive(userID, projectID string) error {
	return h.service.ProjectRuntime.EnsureTaskProjectActive(userID, projectID)
}

func (h retryHost) CheckRetryEligibility(orderID string) error {
	return h.service.taskBilling().CheckRetryEligibility(orderID)
}

func (h retryHost) Log(userID, taskID, level, message, payload string) error {
	return h.service.log(userID, taskID, level, message, payload)
}

func taskUpstreamSubmitted(task *model.Task) bool {
	return taskmod.UpstreamSubmitted(task)
}

func taskStageAllowsUserCancellation(status model.TaskStatus, stage string) bool {
	return taskmod.StageAllowsUserCancellation(status, stage)
}

func authorizeRetryBillingRelease(repo *repository.Repository, task *model.Task, order *model.BillingOrder) error {
	return taskmod.AuthorizeRetryBillingRelease(repo, task, order)
}

func (w *taskLifecycleCoordinator) cancelTask(ctx context.Context, userID string, id string) (*model.Task, error) {
	return w.cancelTaskWithIntent(ctx, userID, id, model.TaskCancellationIntent{Source: model.TaskCancellationUserRequest, ActorID: userID})
}

func (w *taskLifecycleCoordinator) cancelTaskWithIntent(ctx context.Context, userID string, id string, intent model.TaskCancellationIntent) (*model.Task, error) {
	value, err := taskmod.NewCanceller(w.service.repo, cancelHost{service: w.service}).Cancel(ctx, userID, id, intent)
	var life *taskmod.LifecycleError
	if errors.As(err, &life) {
		return nil, &AppError{Status: life.Status, Code: life.Code, Reason: kernel.ErrorReason(life.Reason), Message: life.Message, Retryable: life.Retryable}
	}
	if err != nil {
		return nil, err
	}
	return taskForOutput(*value), nil
}

// cancelHost 把 Service 的取消收尾能力接到 task 的窄端口。
type cancelHost struct{ service *Service }

func (h cancelHost) CancelActiveTask(taskID string) { h.service.cancelActiveTask(taskID) }

func (h cancelHost) FinalizeTextReplay(taskID string, status model.TaskStatus) error {
	return h.service.finalizeTaskTextReplay(taskID, status)
}

func (h cancelHost) Log(userID, taskID, level, message, payload string) error {
	return h.service.log(userID, taskID, level, message, payload)
}

func (h cancelHost) RunWorkerTask(run func()) bool { return h.service.runWorkerTask(run) }

func (h cancelHost) RequestProviderCancellation(ctx context.Context, value *model.Task) error {
	return h.service.requestProviderCancellation(ctx, value)
}

func (h cancelHost) RefundBilling(orderID, reason string) error {
	return h.service.taskBilling().RefundBilling(orderID, reason)
}

func (h cancelHost) MarkBillingUncertain(orderID, reason string) error {
	return h.service.taskBilling().MarkBillingUncertain(orderID, reason)
}

func (s *Service) Tasks(userID string, limit int) ([]TaskSummary, error) {
	return s.TasksWithOptions(userID, TaskListOptions{Limit: limit})
}

func (s *Service) TasksWithOptions(userID string, options TaskListOptions) ([]TaskSummary, error) {
	page, err := taskmod.New(s.repo).List(context.Background(), userID, taskmod.ListFilter{
		Limit: options.Limit, ProjectID: options.ProjectID, ActiveOnly: options.ActiveOnly, WorkbenchKind: options.WorkbenchKind,
	})
	if err != nil {
		return nil, err
	}
	return taskSummariesForOutputWithBilling(page.Tasks, page.Orders), nil
}

func (s *Service) Task(userID string, id string) (*model.Task, error) {
	value, err := taskmod.New(s.repo).Query(context.Background(), userID, id)
	if err != nil {
		return nil, err
	}
	return taskForOutput(*value), nil
}

func (s *Service) hydrateTaskProviderRequestID(task *model.Task) {
	taskmod.HydrateProviderRequestID(s.repo, task)
}

// 上游请求日志会在任务执行期间更新 provider 状态，终态保存前必须重新合并，避免旧任务对象覆盖可恢复 ID。
func (s *Service) refreshTaskProviderState(task *model.Task) error {
	if task == nil || task.ID == "" {
		return errors.New("任务状态无效")
	}
	latest, err := s.repo.Task(task.ID)
	if err != nil {
		return fmt.Errorf("刷新任务上游状态失败：%w", err)
	}
	if latest.ProviderRequestID != "" {
		task.ProviderRequestID = latest.ProviderRequestID
	}
	task.PollStage = latest.PollStage
	task.NextPollAt = latest.NextPollAt
	task.ProviderCancelStatus = latest.ProviderCancelStatus
	task.ProviderCancelError = latest.ProviderCancelError
	task.ProviderCancelAttempts = latest.ProviderCancelAttempts
	task.ProviderCancelRequestedAt = latest.ProviderCancelRequestedAt
	task.ProviderCancelledAt = latest.ProviderCancelledAt
	task.ProviderCancelNextCheckAt = latest.ProviderCancelNextCheckAt
	return nil
}

func (s *Service) RetryTask(userID string, id string) (*model.Task, error) {
	return s.taskLifecycle().retryTask(userID, id)
}

func (s *Service) CancelTask(ctx context.Context, userID string, id string) (*model.Task, error) {
	return s.taskLifecycle().cancelTask(ctx, userID, id)
}

func (s *Service) TaskLogs(userID string, id string) ([]model.TaskLog, error) {
	return s.repo.TaskLogs(userID, id)
}

func (s *Service) RegisterActiveTask(id string, cancel context.CancelFunc) {
	s.registerActiveTask(id, cancel)
}
func (s *Service) UnregisterActiveTask(id string) { s.unregisterActiveTask(id) }
func (s *Service) CancelActiveTask(id string)     { s.cancelActiveTask(id) }
