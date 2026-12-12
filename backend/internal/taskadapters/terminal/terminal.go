// Package terminal adapts the task terminal coordinator's replay, logging,
// output registration, audio-duration and failed-attempt ports. It keeps the
// provider-attempt row assembly out of the bootstrap composition root while the
// repository stays behind a narrow store interface.
package terminal

import (
	"errors"
	"log"
	"strings"
	"time"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider"
	taskapp "yingce/backend/internal/task/application"
	taskruntime "yingce/backend/internal/task/runtime"
)

// LifecycleOptions is the terminal lifecycle capability set. Replay and media
// stay resolver functions because both runtimes are composed after the terminal
// coordinator and must resolve the same single instance on invocation.
type LifecycleOptions struct {
	Replay         func() *taskapp.ReplayService
	Media          func() *taskapp.MediaRuntime
	Log            func(userID, taskID, level, message, payload string) error
	RegisterOutput func(model.Task) error
	SettleVideo    func(model.Task, string) (bool, error)
}

type lifecycle struct{ options LifecycleOptions }

var (
	_ taskruntime.ReplayLifecycle           = (*lifecycle)(nil)
	_ taskruntime.LifecycleLogger           = (*lifecycle)(nil)
	_ taskruntime.OutputLifecycle           = (*lifecycle)(nil)
	_ taskruntime.AudioDurationOutput       = (*lifecycle)(nil)
	_ taskruntime.VideoProcessingSettlement = (*lifecycle)(nil)
)

// NewLifecycle validates the terminal lifecycle host contract.
func NewLifecycle(o LifecycleOptions) (*lifecycle, error) {
	if o.Replay == nil || o.Media == nil || o.Log == nil || o.RegisterOutput == nil || o.SettleVideo == nil {
		return nil, taskapp.ErrUnavailable
	}
	return &lifecycle{options: o}, nil
}

func (h *lifecycle) FinalizeTaskTextReplay(id string, status model.TaskStatus) error {
	if h.options.Replay() == nil {
		return taskapp.ErrReplayUnavailable
	}
	return h.options.Replay().FinalizeTaskTextReplay(id, status)
}
func (h *lifecycle) Log(user, id, level, message, payload string) error {
	return h.options.Log(user, id, level, message, payload)
}
func (h *lifecycle) RegisterTaskOutputFromTask(t model.Task) error {
	return h.options.RegisterOutput(t)
}
func (h *lifecycle) AudioOutputDurationMs(t model.Task) (int64, error) {
	if h.options.Media() == nil {
		return 0, taskapp.ErrMediaUnavailable
	}
	return h.options.Media().AudioOutputDurationMs(t)
}
func (h *lifecycle) SettleVideoProcessingBilling(t model.Task, id string) (bool, error) {
	return h.options.SettleVideo(t, id)
}

// AttemptStore reports whether a failed provider attempt is already visible.
type AttemptStore interface {
	HasVisibleFailedAPICallLogForTask(string) (bool, error)
}

// AttemptOptions is the failed-attempt logger capability set.
type AttemptOptions struct {
	Store        AttemptStore
	LogAPICall   func(model.ApiCallLog) error
	DecryptInput func(string) (string, error)
	Metadata     func(model.Task) generation.ExecutionMetadata
	Capability   func(string) string
	VisibleError func(error) string
}

type attemptLogger struct{ options AttemptOptions }

// NewAttemptLogger validates the failed-attempt logger contract.
func NewAttemptLogger(o AttemptOptions) (*attemptLogger, error) {
	if o.Store == nil || o.LogAPICall == nil || o.DecryptInput == nil || o.Metadata == nil || o.Capability == nil || o.VisibleError == nil {
		return nil, taskapp.ErrUnavailable
	}
	return &attemptLogger{options: o}, nil
}

// Log writes the synthetic failed provider attempt only when no visible call log
// exists for the task. Lookup or write failures stay logged and never change the
// terminal outcome.
func (l *attemptLogger) Log(t model.Task, cause error) {
	o := l.options
	if strings.TrimSpace(t.ID) == "" || cause == nil {
		return
	}
	visible, err := o.Store.HasVisibleFailedAPICallLogForTask(t.ID)
	if err != nil {
		log.Printf("provider attempt log lookup failed: task_id=%s error=%v", t.ID, err)
		return
	}
	if visible {
		return
	}
	metadata := generation.ExecutionMetadata{UserID: t.UserID, TaskID: t.ID, TraceID: t.TraceID, RequestID: t.RequestID, BillingOrderID: t.BillingOrderID, Capability: o.Capability(t.Type), Operation: t.Operation, Model: t.Model, ProviderRequestID: t.ProviderRequestID}
	if decrypted, e := o.DecryptInput(t.InputJSON); e == nil {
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
	row := model.ApiCallLog{UserID: metadata.UserID, TraceID: metadata.TraceID, RequestID: metadata.RequestID, ChannelID: metadata.ChannelID, TaskID: metadata.TaskID, BillingOrderID: metadata.BillingOrderID, Source: "backend-task", Capability: metadata.Capability, Operation: metadata.Operation, RequestKind: "create", Billable: false, APIFormat: "internal", Method: "INTERNAL", Path: path, Model: metadata.Model, Status: model.ApiCallStatusFailed, StatusCode: status, DurationMs: now.Sub(started).Milliseconds(), ProviderRequestID: metadata.ProviderRequestID, ErrorCode: code, Error: kernel.TruncateRunes(o.VisibleError(cause), 2000), StartedAt: started, CreatedAt: now}
	if err := o.LogAPICall(row); err != nil {
		log.Printf("provider attempt log write failed: task_id=%s error=%v", t.ID, err)
	}
}
