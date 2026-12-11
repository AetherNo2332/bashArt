package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	"yingce/backend/internal/analytics"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/generation/polling"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/provider/transport"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
)

func (r *generationRuntime) Metadata(task model.Task) generation.ExecutionMetadata {
	metadata := generation.ExecutionMetadata{Task: &task, UserID: task.UserID, TaskID: task.ID, TraceID: task.TraceID, RequestID: task.RequestID, BillingOrderID: task.BillingOrderID, Capability: taskmod.CapabilityFromTaskType(task.Type), Operation: task.Operation, Model: task.Model, ProviderRequestID: task.ProviderRequestID}
	if r == nil || r.svc == nil || r.svc.HostRepository() == nil {
		return metadata
	}
	svc := r.svc
	// 账单模式随请求上下文传递，流式协议据此只为 Token 计费开启 usage 终态块。
	if task.BillingOrderID != "" {
		if order, err := svc.HostRepository().BillingOrder(task.BillingOrderID); err == nil {
			metadata.BillingMode = order.BillingMode
		}
	}
	var input struct {
		Mode   string            `json:"mode"`
		Config generation.Config `json:"config"`
	}
	if json.Unmarshal([]byte(task.InputJSON), &input) == nil {
		metadata.ChannelID = kernel.FirstNonEmpty(input.Config.ChannelID, transport.SystemChannelIDFromBaseURL(input.Config.BaseURL))
		metadata.Model = kernel.FirstNonEmpty(input.Config.ChannelModelKey, input.Config.Model, metadata.Model)
		metadata.VideoSeconds, _ = strconv.Atoi(input.Config.VideoSeconds)
		if normalized := analytics.NormalizeCapability(input.Mode); normalized != "" {
			metadata.Capability = normalized
		}
		if metadata.ChannelID != "" {
			if ch, err := svc.HostRepository().SystemChannel(metadata.ChannelID); err == nil {
				metadata.ProxyURL = ch.ProxyURL
			}
		}
	}
	return metadata
}

func defaultVideoPollPolicy() polling.Policy {
	return polling.Policy{
		InitialDelay:          polling.DefaultInterval,
		Interval:              polling.DefaultInterval,
		MaxNotFoundMisses:     3,
		MaxMalformedResponses: 3,
		MaxDownloadTries:      3,
		RetryTransient:        true,
		Sleep:                 polling.SleepContext,
		Notify:                notifyTaskVideoPollEvent,
		Translate:             translateVideoPollError,
	}
}

func translateVideoPollError(err error) error {
	var recovery *taskapp.MediaRecoveryError
	if errors.As(err, &recovery) {
		return &polling.UnretryableSignal{Cause: err}
	}
	var httpErr provider.HTTPError
	if errors.As(err, &httpErr) {
		return &polling.HTTPStatusError{StatusCode: httpErr.StatusCode, Status: httpErr.Status, Body: httpErr.Body, RetryAfter: httpErr.RetryAfter, Cause: err}
	}
	var decode provider.ResponseDecodeError
	if errors.As(err, &decode) {
		return &polling.ResponseDecodeError{Cause: err}
	}
	var circuit provider.CircuitOpenError
	if errors.As(err, &circuit) {
		return &polling.RetryableSignal{Cause: err}
	}
	if code, _ := platform.ChannelSlotFailureDetails(err); code != "" {
		return &polling.RetryableSignal{Cause: err}
	}
	return err
}

func notifyTaskVideoPollEvent(ctx context.Context, _ string, event polling.Event, eventErr error) {
	_, effects, ok := generation.ExecutionFromContext(ctx)
	if !ok || effects.Lifecycle == nil {
		return
	}
	effects.Lifecycle.NotifyPoll(ctx, string(event), eventErr)
}
