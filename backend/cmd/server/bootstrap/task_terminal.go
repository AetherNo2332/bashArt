package bootstrap

import (
	"errors"
	"log"
	"strings"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
	taskruntime "yingce/backend/internal/task/runtime"
)

type taskTerminalOptions struct {
	Repository *repository.Repository
	Service    *Host
	Replay     func() *taskapp.ReplayService
	Media      func() *taskapp.MediaRuntime
	Metadata   func(model.Task) generation.ExecutionMetadata
}
type taskTerminalHost struct{ options taskTerminalOptions }

func (h taskTerminalHost) FinalizeTaskTextReplay(id string, status model.TaskStatus) error {
	if h.options.Replay == nil || h.options.Replay() == nil {
		return taskapp.ErrReplayUnavailable
	}
	return h.options.Replay().FinalizeTaskTextReplay(id, status)
}
func (h taskTerminalHost) Log(user, id, level, message, payload string) error {
	return h.options.Service.ProjectLog(user, id, level, message, payload)
}
func (h taskTerminalHost) RegisterTaskOutputFromTask(t model.Task) error {
	return h.options.Service.ProjectRuntime.RegisterTaskOutputFromTask(t)
}
func (h taskTerminalHost) AudioOutputDurationMs(t model.Task) (int64, error) {
	if h.options.Media == nil || h.options.Media() == nil {
		return 0, taskapp.ErrMediaUnavailable
	}
	return h.options.Media().AudioOutputDurationMs(t)
}
func (h taskTerminalHost) SettleVideoProcessingBilling(t model.Task, id string) (bool, error) {
	return h.options.Service.VideoProcessingRuntime.SettleVideoProcessingBilling(t, id)
}
func newTaskTerminal(o taskTerminalOptions) (*taskruntime.TerminalCoordinator, error) {
	if o.Repository == nil || o.Service == nil || o.Service.ProjectRuntime == nil || o.Service.VideoProcessingRuntime == nil || o.Replay == nil || o.Media == nil || o.Metadata == nil {
		return nil, taskapp.ErrUnavailable
	}
	if o.Replay() == nil || o.Media() == nil {
		return nil, taskapp.ErrUnavailable
	}
	host := taskTerminalHost{o}
	return taskruntime.NewTerminalCoordinator(o.Repository, o.Service.TaskBillingRuntime(), host, host, host, generation.UserFacingErrorMessage, func(t model.Task, e error) { ensureFailedAttempt(o, t, e) }, taskmod.CapabilityFromTaskType, generation.ProviderRejectedSubmission), nil
}
func ensureFailedAttempt(o taskTerminalOptions, t model.Task, cause error) {
	if strings.TrimSpace(t.ID) == "" || cause == nil {
		return
	}
	visible, err := o.Repository.HasVisibleFailedAPICallLogForTask(t.ID)
	if err != nil {
		log.Printf("provider attempt log lookup failed: task_id=%s error=%v", t.ID, err)
		return
	}
	if visible {
		return
	}
	metadata := generation.ExecutionMetadata{UserID: t.UserID, TaskID: t.ID, TraceID: t.TraceID, RequestID: t.RequestID, BillingOrderID: t.BillingOrderID, Capability: taskmod.CapabilityFromTaskType(t.Type), Operation: t.Operation, Model: t.Model, ProviderRequestID: t.ProviderRequestID}
	if decrypted, e := o.Service.DecryptTaskInputJSON(t.InputJSON); e == nil {
		snapshot := t
		snapshot.InputJSON = decrypted
		metadata = o.Metadata(snapshot)
	}
	now := time.Now()
	started := now
	if t.StartedAt != nil && !t.StartedAt.IsZero() {
		started = *t.StartedAt
	}
	path, code, status := "/task/provider-preflight", "request_not_sent", 0
	var upstream provider.HTTPError
	if errors.As(cause, &upstream) {
		path, code, status = "/task/provider-request", "provider_request_unlogged", upstream.StatusCode
	} else if strings.TrimSpace(metadata.ProviderRequestID) != "" {
		path, code = "/task/provider-state", "provider_state_unlogged"
	}
	row := model.ApiCallLog{UserID: metadata.UserID, TraceID: metadata.TraceID, RequestID: metadata.RequestID, ChannelID: metadata.ChannelID, TaskID: metadata.TaskID, BillingOrderID: metadata.BillingOrderID, Source: "backend-task", Capability: metadata.Capability, Operation: metadata.Operation, RequestKind: "create", Billable: false, APIFormat: "internal", Method: "INTERNAL", Path: path, Model: metadata.Model, Status: model.ApiCallStatusFailed, StatusCode: status, DurationMs: now.Sub(started).Milliseconds(), ProviderRequestID: metadata.ProviderRequestID, ErrorCode: code, Error: kernel.TruncateRunes(step16VisibleLogError(cause), 2000), StartedAt: started, CreatedAt: now}
	if err := o.Service.LogAPICall(row); err != nil {
		log.Printf("provider attempt log write failed: task_id=%s error=%v", t.ID, err)
	}
}
func step16VisibleLogError(err error) string {
	if err == nil {
		return ""
	}
	return withUserVisibleLogError(err, provider.SafeLogError(err))
}
