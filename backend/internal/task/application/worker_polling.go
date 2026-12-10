package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/provider/legacymedia"
	taskmod "yingce/backend/internal/task"
)

const NewAPIChannel2TaskSyncMaxAge = 5 * time.Minute
const newAPIChannel2TaskSyncMaxAge = NewAPIChannel2TaskSyncMaxAge

type ProviderPollPolicy struct {
	ResolveConfig func(generation.Config) (generation.Config, error)
	ProtocolFacts func(string) (ProtocolFacts, bool)
}

func (w *workerRuntime) shouldDeferProviderTask(t model.Task, input string, err error) bool {
	return (ProviderPollPolicy{ResolveConfig: w.effects.ResolveConfig, ProtocolFacts: w.effects.ProtocolFacts}).ShouldDefer(t, input, err)
}
func (w ProviderPollPolicy) ShouldDefer(task model.Task, decryptedInput string, err error) bool {
	if w.ResolveConfig == nil || w.ProtocolFacts == nil {
		return false
	}
	providerRequestID := strings.TrimSpace(task.ProviderRequestID)
	if providerRequestID == "" {
		return false
	}
	deferSignal := errors.Is(err, context.DeadlineExceeded)
	var pendingErr provider.StatePendingError
	detachedPending := false
	if errors.As(err, &pendingErr) {
		deferSignal = strings.TrimSpace(pendingErr.TaskID) == providerRequestID
		detachedPending = pendingErr.Detached
		if deferSignal && taskmod.IsVideoTaskType(task.Type) && !detachedPending {
			deferSignal = !newAPIChannel2TaskSyncExpired(task, err, time.Now())
		}
	}
	if !deferSignal {
		return false
	}
	var input generation.Input
	if json.Unmarshal([]byte(decryptedInput), &input) != nil {
		return false
	}
	resolved, resolveErr := w.ResolveConfig(input.Config)
	if resolveErr != nil {
		return false
	}
	if w.protocolDetachedPolling(resolved.InterfaceType) {
		// 分离式回查只看总等待时长：上游候车/出片中按间隔回查，超过上限才交给失败处理。
		return task.StartedAt == nil || time.Since(*task.StartedAt) < generation.DetachedProviderTaskMaxAge
	}
	if detachedPending {
		return false
	}
	if taskmod.IsVideoTaskType(task.Type) || input.Mode == "video" {
		// 总等待时长与分离式回查共用上限，上游丢单时不会无限回查。
		return w.videoProviderSupportsTaskResume(resolved.InterfaceType) && (task.StartedAt == nil || time.Since(*task.StartedAt) < generation.DetachedProviderTaskMaxAge)
	}
	if input.Mode != "image" && !strings.HasPrefix(task.Type, "canvas_image") {
		return false
	}
	return w.imageProviderSupportsTaskResume(resolved.InterfaceType)
}

func (w ProviderPollPolicy) protocolDetachedPolling(interfaceType string) bool {
	metadata, ok := w.ProtocolFacts(strings.TrimSpace(interfaceType))
	return ok && metadata.DetachedPolling
}

func (w ProviderPollPolicy) imageProviderSupportsTaskResume(interfaceType string) bool {
	interfaceType = strings.TrimSpace(interfaceType)
	if legacymedia.IsVolcengineJiMengProtocol(interfaceType) || workflowProtocol(interfaceType) {
		return true
	}
	return w.protocolSupportsTaskResume(interfaceType)
}

// protocolSupportsTaskResume 判断协议是否声明了按上游任务 ID 回查的 poll 操作。
func (w ProviderPollPolicy) protocolSupportsTaskResume(interfaceType string) bool {
	metadata, ok := w.ProtocolFacts(strings.TrimSpace(interfaceType))
	return ok && strings.TrimSpace(metadata.Poll) != ""
}

// videoProviderSupportsTaskResume 决定视频任务超过单次执行时限后能否继续回查原任务。
// 声明式插件带着上游任务 ID 恢复时只走 poll、不会再次 create（见 runProtocolAdapterTaskWithPolicy），
// 所以声明了 poll 即可续查；手写协议只保留已核实只读回查的 NewAPI Channel 2。
func (w ProviderPollPolicy) videoProviderSupportsTaskResume(interfaceType string) bool {
	interfaceType = strings.TrimSpace(interfaceType)
	metadata, ok := w.ProtocolFacts(interfaceType)
	if ok && metadata.Execution == "declarative" && strings.TrimSpace(metadata.Poll) != "" {
		return true
	}
	return interfaceType == string(model.ChannelInterfaceNewAPIChannel2)
}

func newAPIChannel2TaskSyncExpired(task model.Task, err error, now time.Time) bool {
	var pendingErr provider.StatePendingError
	if !errors.As(err, &pendingErr) || strings.TrimSpace(pendingErr.TaskID) == "" || strings.TrimSpace(pendingErr.TaskID) != strings.TrimSpace(task.ProviderRequestID) {
		return false
	}
	if task.StartedAt == nil {
		return true
	}
	return !now.Before(task.StartedAt.Add(newAPIChannel2TaskSyncMaxAge))
}

func (w *workerRuntime) executionTimeout(t *model.Task, p Timeouts) time.Duration {
	return ExecutionTimeout(t, p, t != nil && w.host.AgentOperation(t))
}

func ExecutionTimeout(t *model.Task, p Timeouts, agentOperation bool) time.Duration {
	if t != nil && agentOperation && p.AgentStepTimeoutSeconds > 0 {
		return time.Duration(p.AgentStepTimeoutSeconds) * time.Second
	}
	if t == nil {
		return time.Duration(p.DefaultTimeoutMinutes) * time.Minute
	}
	switch {
	case strings.HasPrefix(t.Type, "canvas_video") || strings.HasPrefix(t.Type, "video_"):
		return max(time.Duration(p.VideoTimeoutMinutes)*time.Minute, 5*time.Minute)
	case strings.HasPrefix(t.Type, "canvas_image"):
		return time.Duration(p.ImageTimeoutMinutes) * time.Minute
	case strings.HasPrefix(t.Type, "canvas_audio"):
		return time.Duration(p.AudioTimeoutMinutes) * time.Minute
	case strings.HasPrefix(t.Type, "canvas_text"):
		return time.Duration(p.TextTimeoutMinutes) * time.Minute
	case t.Type == model.TaskTypeTimelineTranscription:
		return 20 * time.Minute
	case t.Type == model.TaskTypeTimelineRender:
		return 60 * time.Minute
	default:
		return time.Duration(p.DefaultTimeoutMinutes) * time.Minute
	}
}
