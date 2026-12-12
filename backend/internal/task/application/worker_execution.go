package application

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

func (w *workerRuntime) processClaimedTask(task *model.Task, globalSlot WorkerLease, finish func(*model.Task, error) error) error {
	s := w.runtime
	terminal := s
	policyCtx, cancelPolicy := context.WithTimeout(context.Background(), 3*time.Second)
	policy, err := s.effects.Policy(policyCtx)
	cancelPolicy()
	if err != nil {
		return workerPhaseError("policy", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), w.executionTimeout(task, policy.Timeouts))
	defer cancel()
	leaseDone := make(chan struct{})
	leaseLost := make(chan error, 1)
	taskID, leaseOwner := task.ID, task.LeaseOwner
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				renewCtx, cancelRenew := LeaseRenewContext(ctx)
				var err error
				if globalSlot != nil {
					err = globalSlot.Renew(renewCtx)
				}
				if err == nil {
					err = w.store.RenewTaskLease(renewCtx, taskID, leaseOwner, 45*time.Second)
				}
				cancelRenew()
				if err != nil {
					leaseLost <- err
					cancel()
					return
				}
			case <-leaseDone:
				return
			}
		}
	}()
	defer close(leaseDone)
	// 回查已提交的上游任务（分离式回查每 15 秒领取一次）不再重复记“开始处理”，避免淹没任务日志。
	if task.ProviderRequestID == "" || task.PollStage != "poll" {
		_ = s.effects.Log(task.UserID, task.ID, "info", "后端任务开始处理", "")
	}
	s.RegisterActiveTask(task.ID, cancel)
	defer s.UnregisterActiveTask(task.ID)
	// 取消请求可能在任务领取和注册 worker context 之间到达；再次读取终态
	// 可以避免这种极窄窗口仍然向上游发起调用。
	if latest, latestErr := w.store.Task(task.ID); latestErr == nil && latest.Status == model.TaskStatusCancelled {
		return workerPhaseError("already-cancelled", finish(latest, terminal.HandleAlreadyCancelled(*latest)))
	}

	// 时间线任务由本地执行器处理，不经计费与模型渠道路由。
	if task.Type == model.TaskTypeTimelineTranscription {
		return workerPhaseError("timeline-transcription", finish(task, w.effects.Timeline(ctx, task)))
	}
	if task.Type == model.TaskTypeTimelineRender {
		return workerPhaseError("timeline-render", finish(task, w.effects.Timeline(ctx, task)))
	}
	if task.MediaRecoveryJSON != "" {
		result, recoveryErr := w.effects.ResumeMedia(ctx, task)
		return workerPhaseError("media-recovery", finish(task, w.effects.FinishMedia(task, result, recoveryErr)))
	}

	// Creation and manual retry admission can precede execution by a long time.
	// Re-read the feature policy before preparing or dispatching a model route.
	decryptedInput, err := w.effects.DecryptInput(task.InputJSON)
	if err != nil {
		return workerPhaseError("decrypt-input", err)
	}
	var admissionInput map[string]any
	if err := json.Unmarshal([]byte(decryptedInput), &admissionInput); err != nil {
		return workerPhaseError("decode-input", err)
	}
	if handled, err := w.enforceClaimedTaskFeaturePolicy(task, admissionInput, terminal); handled {
		return workerPhaseError("feature-policy", finish(task, err))
	}
	if handled, err := w.enforceClaimedTaskChannelPolicy(task, admissionInput, terminal); handled {
		return workerPhaseError("channel-policy", finish(task, err))
	}

	routeResult, stateErr := w.dispatchClaimed(ctx, task)
	if stateErr != nil {
		return workerPhaseError("dispatch", finish(task, stateErr))
	}
	select {
	case leaseErr := <-leaseLost:
		return workerPhaseError("lease", fmt.Errorf("任务租约失效，停止保存上游结果：%w", leaseErr))
	default:
	}
	return workerPhaseError("finish-execution", w.finishExecution(ctx, task, routeResult, leaseLost, finish))
}

func workerPhaseError(phase string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("task worker %s: %w", phase, err)
}
func (w *workerRuntime) dispatchClaimed(ctx context.Context, task *model.Task) (RouteResult, error) {
	s := w.runtime
	terminal := s
	// 回查已提交的上游任务：领取时保留了上一轮的上游阶段与进度，这里不重置为“作品创作中”。
	resumedStage, resumedProgress := "", task.Progress
	if task.ProviderRequestID != "" {
		resumedStage = strings.TrimSpace(task.Stage)
	}
	task.Stage = "调用生成模型"
	task.Progress = 35
	if taskmod.UsesUpstreamReportedProgress(task.Type) {
		// 图片/视频百分比只能来自供应商状态响应。连接和提交阶段只展示文案，
		// 不能再用统一的 35% 冒充真实生成进度。
		task.Stage = "作品创作中"
		task.Progress = 0
	}
	if resumedStage != "" {
		task.Stage, task.Progress = resumedStage, resumedProgress
	}
	if err := w.store.UpdateTaskProgressForLease(task.ID, task.LeaseOwner, task.Stage, task.Progress); err != nil {
		return RouteResult{}, workerPhaseError("update-progress", fmt.Errorf("更新任务进度失败，任务暂未调用上游：%w", err))
	}
	routeAttempt, err := s.models.BeginTaskRouteAttempt(task)
	if err != nil {
		return RouteResult{}, workerPhaseError("route-attempt", terminal.MarkPreparationFailure(task, "路由准备失败", err, logicalmodel.IsRouteDispatchUncertain(err), "路由准备失败，上游请求未发出"))
	}
	if err := w.effects.MarkBillingRunning(task.BillingOrderID); err != nil {
		uncertain := task.ProviderRequestID != "" || w.effects.BillingReview(task.BillingOrderID, task.ID, err)
		if routeAttempt != nil && (routeAttempt.DispatchState == "accepted" || routeAttempt.DispatchState == "submission_unknown") {
			uncertain = true
		}
		return RouteResult{}, workerPhaseError("billing-running", terminal.MarkPreparationFailure(task, "计费准备失败", err, uncertain, "计费准备失败，上游请求未发出"))
	}
	routeResult, stateErr := s.ExecuteRoute(ctx, task, routeAttempt)
	if stateErr != nil {
		return RouteResult{}, workerPhaseError("execute-route", stateErr)
	}
	return routeResult, nil
}
