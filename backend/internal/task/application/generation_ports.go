package application

import (
	"context"
	"encoding/json"
	stdlog "log"
	"strings"
	"time"

	"yingce/backend/internal/analytics/recording"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/generation/polling"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider/legacymedia"
	"yingce/backend/internal/provider/transport"
)

// GenerationProgress adapts task progress persistence and task logging to the
// generation progress port. Both callbacks stay owned by the composition root.
type GenerationProgress struct {
	Update func(taskID string, progress int) error
	Append func(userID, taskID, level, message, payload string) error
}

func (p GenerationProgress) SyncProviderTaskProgress(taskID string, responseBody []byte) {
	progress, ok := generation.ProgressFromResponse(responseBody)
	if !ok || p.Update == nil {
		return
	}
	_ = p.Update(taskID, progress)
}

func (p GenerationProgress) Log(userID, taskID, level, message, payload string) error {
	if p.Append == nil {
		return generation.ErrExecutionUnavailable
	}
	return p.Append(userID, taskID, level, message, payload)
}

// GenerationProviderTaskState is the narrow persistence port used by the
// lifecycle adapter. The repository implements it directly.
type GenerationProviderTaskState interface {
	UpdateTaskProviderState(taskID string, providerRequestID string, pollStage string, nextPollAt *time.Time) error
	UpdateBillingProviderRequestID(orderID string, providerRequestID string) error
}

// GenerationTerminalFailureRecorder records the root provider failure without
// exposing the recording service to the generation domain.
type GenerationTerminalFailureRecorder interface {
	MarkAPICallRootTerminalFailure(model.ApiCallLog, recording.TerminalFailure) error
}

// GenerationLifecycleOptions carries the task-owned effects behind the
// generation lifecycle port.
type GenerationLifecycleOptions struct {
	State       GenerationProviderTaskState
	TerminalLog GenerationTerminalFailureRecorder
	AppendLog   func(userID, taskID, level, message, payload string) error
	PollPolicy  func() polling.Policy
}

// GenerationLifecycle combines the engine lifecycle hook with the transport
// lifecycle effects. One adapter implements both so the composition root can
// publish the same owner without a second wrapper.
type GenerationLifecycle interface {
	generation.TaskLifecycleHook
	generation.LifecycleEffects
}

// NewGenerationLifecycle returns the task lifecycle adapter. It owns the
// detached-task polling record, terminal failure and poll notification rules.
func NewGenerationLifecycle(opts GenerationLifecycleOptions) GenerationLifecycle {
	return generationLifecycle{opts: opts}
}

type generationLifecycle struct {
	opts GenerationLifecycleOptions
}

func (l generationLifecycle) RecordProviderTask(ctx context.Context, providerTaskID string, nextPollAt time.Time) error {
	return l.recordProviderTask(ctx, providerTaskID, nextPollAt)
}

func (l generationLifecycle) ResumedProviderRequestID(ctx context.Context) string {
	return generation.ExecutionProviderRequestID(ctx)
}

func (l generationLifecycle) SubmissionKey(ctx context.Context) string {
	key := generation.SubmissionKeyFromContext(ctx)
	if key == "" {
		metadata, _, _ := generation.ExecutionFromContext(ctx)
		key = metadata.SubmissionKey
	}
	return strings.TrimSpace(key)
}

func (l generationLifecycle) RecordDetachedProviderTask(ctx context.Context, providerTaskID string, nextPollAt time.Time) error {
	return l.recordProviderTask(ctx, providerTaskID, nextPollAt)
}

func (l generationLifecycle) RecordTerminalFailure(ctx context.Context, failure generation.TerminalError) {
	metadata, _, ok := generation.ExecutionFromContext(ctx)
	if !ok || l.opts.TerminalLog == nil {
		return
	}
	probe := model.ApiCallLog{
		TaskID: metadata.TaskID, UserID: metadata.UserID, ChannelID: metadata.ChannelID,
		Capability: metadata.Capability, ProviderRequestID: kernel.FirstNonEmpty(failure.TaskID, metadata.ProviderRequestID),
	}
	if probe.TaskID == "" && probe.ProviderRequestID == "" {
		return
	}
	if err := l.opts.TerminalLog.MarkAPICallRootTerminalFailure(probe, recording.TerminalFailure{Status: failure.Status, Message: failure.Message}); err != nil {
		stdlog.Printf("provider terminal state log update failed: task_id=%s provider_request_id=%s error=%v", probe.TaskID, probe.ProviderRequestID, err)
	}
}

func (l generationLifecycle) NotifyPoll(ctx context.Context, event string, eventErr error) {
	metadata, _, ok := generation.ExecutionFromContext(ctx)
	if !ok || metadata.TaskID == "" || l.opts.AppendLog == nil {
		return
	}
	message, level := "上游视频查询暂时异常，将继续轮询原任务", "warn"
	payload := ""
	if eventErr != nil {
		payload = eventErr.Error()
	}
	if event == string(polling.Recovered) {
		message, level = "上游视频查询已恢复", "info"
	}
	_ = l.opts.AppendLog(metadata.UserID, metadata.TaskID, level, message, payload)
}

func (l generationLifecycle) RecoverProtocolMedia(ctx context.Context, config generation.Config, mode string, references []protocol.MediaReference) (map[string]interface{}, bool, error) {
	return legacymedia.RecoverProtocolMedia(ctx, config, mode, references)
}

func (l generationLifecycle) DefaultVideoPollPolicy() polling.Policy {
	if l.opts.PollPolicy == nil {
		return polling.Policy{}
	}
	return l.opts.PollPolicy()
}

func (l generationLifecycle) recordProviderTask(ctx context.Context, providerTaskID string, nextPollAt time.Time) error {
	metadata, _, ok := generation.ExecutionFromContext(ctx)
	if !ok || metadata.TaskID == "" || strings.TrimSpace(providerTaskID) == "" {
		return nil
	}
	if l.opts.State == nil {
		return generation.ErrExecutionUnavailable
	}
	if err := l.opts.State.UpdateTaskProviderState(metadata.TaskID, providerTaskID, "accepted", &nextPollAt); err != nil {
		return err
	}
	if metadata.BillingOrderID == "" {
		return nil
	}
	return l.opts.State.UpdateBillingProviderRequestID(metadata.BillingOrderID, strings.TrimSpace(providerTaskID))
}

// GenerationPersister adapts generated media persistence to the generation
// media persister port. Raw JSON keeps every number token during conversion.
type GenerationPersister struct {
	Resources MediaResourcePort
}

func (p GenerationPersister) PersistGeneratedMediaResult(_ context.Context, userID, _ string, result map[string]interface{}) (map[string]interface{}, error) {
	if p.Resources == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	raw, err = p.Resources.PersistGeneratedMediaResultRaw(userID, raw, false)
	if err != nil {
		return nil, err
	}
	var value map[string]interface{}
	err = logicalmodel.DecodeStateJSON(raw, &value)
	return value, err
}

// ChannelSlotPlatform is the platform-owned channel slot surface.
type ChannelSlotPlatform interface {
	AcquireChannelSlot(ctx context.Context, channelID string, fallbackScope string, ttl time.Duration) (func(), int, error)
	RecordChannelResult(ctx context.Context, channelID string, failed bool) error
}

// GenerationChannelLimiter implements the generation channel limiter port over
// the platform service.
type GenerationChannelLimiter struct {
	Platform ChannelSlotPlatform
}

func (l GenerationChannelLimiter) AcquireChannelSlot(ctx context.Context, channelID string) (func(), error) {
	if l.Platform == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	timeout := transport.HTTPTimeout + time.Minute
	if deadline, ok := ctx.Deadline(); ok {
		if remaining := time.Until(deadline); remaining > 0 {
			timeout = remaining + time.Minute
		}
	}
	slotID := channelID
	if slotID == "" {
		slotID = "custom"
	}
	release, _, err := l.Platform.AcquireChannelSlot(ctx, channelID, slotID, timeout)
	return release, err
}

func (l GenerationChannelLimiter) RecordChannelResult(channelID string, success bool) {
	if l.Platform == nil {
		return
	}
	_ = l.Platform.RecordChannelResult(context.Background(), channelID, !success)
}

var (
	_ generation.TaskProgress      = GenerationProgress{}
	_ GenerationLifecycle          = generationLifecycle{}
	_ generation.TaskLifecycleHook = generationLifecycle{}
	_ generation.LifecycleEffects  = generationLifecycle{}
	_ generation.MediaPersister    = GenerationPersister{}
	_ generation.ChannelLimiter    = GenerationChannelLimiter{}
)
