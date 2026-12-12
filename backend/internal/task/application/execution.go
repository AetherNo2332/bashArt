package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider"
	taskmod "yingce/backend/internal/task"
)

func (w *workerRuntime) processTask(ctx context.Context, t model.Task) (json.RawMessage, json.RawMessage, error) {
	if err := taskmod.ValidateType(t.Type); err != nil {
		return nil, nil, err
	}
	raw, err := w.effects.DecryptInput(t.InputJSON)
	if err != nil {
		return nil, nil, err
	}
	t.InputJSON = raw
	ctx = w.host.ExecutionContext(ctx, t)
	switch t.Type {
	case "canvas_text", "canvas_image", "canvas_video", "canvas_audio":
		return w.effects.ProcessGeneration(ctx, t)
	}
	if strings.HasPrefix(t.Type, "video_") {
		input, err := decodeObject(json.RawMessage(t.InputJSON))
		if err != nil || !executableVideo(input) {
			return nil, nil, errors.New("视频任务缺少可执行的模型配置")
		}
		return w.effects.ProcessGeneration(ctx, t)
	}
	return nil, nil, errors.New("任务类型没有可用的执行分支")
}
func (r *Runtime) ExecuteRoute(ctx context.Context, t *model.Task, attempt *model.RouteAttempt) (RouteResult, error) {
	if r == nil || r.worker == nil {
		return RouteResult{}, ErrUnavailable
	}
	return (&RouteExecutor{models: r.models, effects: RouteExecutionEffects{Process: r.worker.processTask, Refresh: r.RefreshTaskProviderState, Log: r.effects.Log}}).Execute(ctx, t, attempt)
}

// RouteExecutor owns fallback and provider acceptance semantics. Hosts supply
// typed execution and persistence effects, never a second route policy.
type RouteModelPort interface {
	MarkRouteAttemptDispatching(*model.RouteAttempt) error
	NextRouteAttemptAfterFailure(*model.Task, *model.RouteAttempt, error) (*model.RouteAttempt, error)
	FinishTaskRouteAttempt(*model.RouteAttempt, *model.Task, error)
}
type RouteExecutionEffects struct {
	Process func(context.Context, model.Task) (json.RawMessage, json.RawMessage, error)
	Refresh func(*model.Task) error
	Log     func(string, string, string, string, string) error
}
type RouteExecutor struct {
	models  RouteModelPort
	effects RouteExecutionEffects
}

func NewRouteExecutor(models RouteModelPort, effects RouteExecutionEffects) (*RouteExecutor, error) {
	if replayNil(models) || effects.Process == nil || effects.Refresh == nil || effects.Log == nil {
		return nil, ErrUnavailable
	}
	return &RouteExecutor{models: models, effects: effects}, nil
}
func (r *RouteExecutor) Execute(ctx context.Context, t *model.Task, attempt *model.RouteAttempt) (RouteResult, error) {
	if r == nil || t == nil || ctx == nil {
		return RouteResult{}, ErrUnavailable
	}
	var out RouteResult
	for {
		if err := r.models.MarkRouteAttemptDispatching(attempt); err != nil {
			out.Err = err
			break
		}
		keyed := ctx
		if attempt != nil {
			metadata, _, _ := generation.ExecutionFromContext(ctx)
			metadata.SubmissionKey = provider.SubmissionKey(attempt.TaskID, attempt.ID)
			keyed = generation.WithExecutionMetadata(ctx, metadata)
		}
		out.Result, out.CanvasOps, out.Err = r.effects.Process(keyed, *t)
		if err := r.effects.Refresh(t); err != nil {
			return RouteResult{}, err
		}
		var delivery *MediaRecoveryError
		if errors.As(out.Err, &delivery) {
			r.models.FinishTaskRouteAttempt(attempt, t, nil)
			out.ProviderSucceeded = true
			return out, nil
		}
		r.models.FinishTaskRouteAttempt(attempt, t, out.Err)
		if out.Err == nil {
			break
		}
		next, err := r.models.NextRouteAttemptAfterFailure(t, attempt, out.Err)
		if err != nil {
			_ = r.effects.Log(t.UserID, t.ID, "warn", "备用路由不可用，保留原始失败", err.Error())
			break
		}
		if next == nil {
			break
		}
		t.RouteID = next.RouteID
		attempt = next
		_ = r.effects.Log(t.UserID, t.ID, "warn", "上游未创建任务，切换备用能力路由", next.RouteID)
	}
	out.ProviderSucceeded = out.Err == nil
	return out, nil
}
func (r *Runtime) RefreshTaskProviderState(t *model.Task) error {
	if r == nil || t == nil || t.ID == "" {
		return errors.New("任务状态无效")
	}
	latest, err := r.store.Task(t.ID)
	if err != nil {
		return fmt.Errorf("刷新任务上游状态失败：%w", err)
	}
	if latest.ProviderRequestID != "" {
		t.ProviderRequestID = latest.ProviderRequestID
	}
	t.PollStage = latest.PollStage
	t.NextPollAt = latest.NextPollAt
	t.ProviderCancelStatus = latest.ProviderCancelStatus
	t.ProviderCancelError = latest.ProviderCancelError
	t.ProviderCancelAttempts = latest.ProviderCancelAttempts
	t.ProviderCancelRequestedAt = latest.ProviderCancelRequestedAt
	t.ProviderCancelledAt = latest.ProviderCancelledAt
	t.ProviderCancelNextCheckAt = latest.ProviderCancelNextCheckAt
	return nil
}
func TruncateLogPayload(payload string, limit int) string {
	if len(payload) <= limit {
		return payload
	}
	end := limit
	for end > 0 && !utf8.ValidString(payload[:end]) {
		end--
	}
	return payload[:end] + fmt.Sprintf("\n...（日志内容已截断，原始长度 %d 字符）", len(payload))
}
func FailureMessage(err error) string {
	if err == nil {
		return "任务处理失败"
	}
	message := err.Error()
	if denied := provider.SpeechResourceDeniedUserMessage(message); denied != "" {
		return denied
	}
	return kernel.TruncateRunes(taskmod.SanitizeUserVisibleError(message), 2000)
}
