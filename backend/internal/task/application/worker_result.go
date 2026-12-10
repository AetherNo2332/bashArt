package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider"
	taskmod "yingce/backend/internal/task"
)

func (w *workerRuntime) finishExecution(ctx context.Context, task *model.Task, routeResult RouteResult, leaseLost <-chan error, finish func(*model.Task, error) error) error {
	s := w.runtime
	terminal := s
	result, canvasOps, err := routeResult.Result, routeResult.CanvasOps, routeResult.Err
	latestMedia, readErr := w.store.Task(task.ID)
	if readErr != nil {
		return readErr
	}
	task.MediaRecoveryJSON, task.MediaStage = latestMedia.MediaRecoveryJSON, latestMedia.MediaStage
	task.ProviderRequestID, task.PollStage = latestMedia.ProviderRequestID, latestMedia.PollStage
	var deliveryFailure *MediaRecoveryError
	if task.MediaRecoveryJSON != "" || errors.As(err, &deliveryFailure) {
		return finish(task, w.effects.FinishMedia(task, result, err))
	}
	providerSucceeded := routeResult.ProviderSucceeded
	if err == nil {
		result, err = w.effects.PersistResourceResult(task.UserID, result)
	}
	if err == nil {
		err = w.effects.FinalizeCharacter(task, result)
	}
	if err != nil {
		return w.finishExecutionError(ctx, task, err, providerSucceeded, leaseLost, finish)
	}
	latest, err := w.store.Task(task.ID)
	if err != nil {
		return err
	}
	if latest.Status == model.TaskStatusCancelled {
		return finish(latest, terminal.HandleCancelledResult(*latest))
	}
	resultJSON, opsJSON := result, canvasOps
	if err := s.SaveTaskCompletionWithinStorageQuota(task, resultJSON, opsJSON, hasCanvasOps(canvasOps)); err != nil {
		_, terminalErr := terminal.HandleResultPersistenceFailure(task, err)
		return finish(task, terminalErr)
	}
	return finish(task, terminal.HandleSuccess(task))
}
func (w *workerRuntime) finishExecutionError(ctx context.Context, task *model.Task, err error, providerSucceeded bool, leaseLost <-chan error, finish func(*model.Task, error) error) error {
	s := w.runtime
	terminal := s
	channelSlotFailedBeforeRequest := false
	if w.host.ChannelSlotFailure(err) {
		channelSlotFailedBeforeRequest = true
	}
	// 续租使用独立 context；执行超时不能覆盖真实租约失效，否则旧 worker
	// 可能在新 worker 接管后继续结算或写入终态。
	deadlineExpired := errors.Is(ctx.Err(), context.DeadlineExceeded)
	select {
	case leaseErr := <-leaseLost:
		_ = s.effects.Log(task.UserID, task.ID, "warn", "任务租约失效，等待其他 worker 恢复", leaseErr.Error())
		return leaseErr
	default:
	}
	decryptedInput, decryptErr := w.effects.DecryptInput(task.InputJSON)
	if decryptErr == nil && w.shouldDeferProviderTask(*task, decryptedInput, err) {
		stage := "后台仍在生成"
		message := "前台等待结束，上游任务仍在生成，将继续回查原任务"
		if strings.HasPrefix(task.Type, "canvas_image") {
			stage = "后台仍在生成图片"
			message = "前台等待结束，上游图片仍在生成，将继续回查原任务"
		}
		delay := 15 * time.Second
		var pendingErr provider.StatePendingError
		if errors.As(err, &pendingErr) {
			stage = "等待上游任务同步"
			message = "上游任务状态暂未同步，将继续回查原任务"
			if pendingErr.Detached {
				stage = kernel.FirstNonEmpty(pendingErr.Stage, "上游排队中")
				message = ""
				if pendingErr.PollDelay > 0 {
					delay = pendingErr.PollDelay
				}
			}
		}
		if deferErr := w.store.DeferRunningTaskForProviderPoll(task.ID, task.LeaseOwner, stage, delay); deferErr != nil {
			return deferErr
		}
		// 分离式回查每 15 秒一轮，逐轮写日志会淹没任务日志；只记录首次进入排队。
		if message != "" || task.PollStage == "accepted" {
			_ = s.effects.Log(task.UserID, task.ID, "info", kernel.FirstNonEmpty(message, "上游已收单，排队期间释放执行位，按间隔回查原任务"), stage)
		}
		return nil
	}
	var detachedErr provider.StatePendingError
	if errors.As(err, &detachedErr) && detachedErr.Detached {
		err = fmt.Errorf("上游任务等待超过 %d 小时仍未完成，已停止自动查询，请在渠道侧确认任务 %s 的状态。", int(generation.DetachedProviderTaskMaxAge.Hours()), detachedErr.TaskID)
	} else if taskmod.IsVideoTaskType(task.Type) && newAPIChannel2TaskSyncExpired(*task, err, time.Now()) {
		err = errors.New("上游任务长时间未同步，已停止自动查询，请确认渠道任务状态后重试。")
	}
	if errors.Is(err, context.DeadlineExceeded) || deadlineExpired {
		// 画布 Agent 的单步超时是可恢复事件（运行期会关思考重试同一步），
		// 因此必须与"任务执行超时"区分开，否则只能整轮判死。
		if w.host.AgentOperation(task) {
			err = errors.New(w.host.AgentTimeoutMessage() + "，已中止这一步")
		} else {
			err = errors.New(taskmod.TimeoutMessage(task.Type))
		}
	}
	return finish(task, terminal.HandleExecutionFailure(task, err, providerSucceeded, channelSlotFailedBeforeRequest))
}

func hasCanvasOps(raw json.RawMessage) bool {
	var ops []json.RawMessage
	return json.Unmarshal(raw, &ops) == nil && len(ops) > 0
}
