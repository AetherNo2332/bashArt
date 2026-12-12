package bootstrap

import (
	"context"
	"errors"
	"strings"
	"time"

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

// These test ports preserve real accounting/coordination for service fixtures;
// standalone protocol tests have no persistence owner to invoke.
type step16FixtureTransportEffects struct{ s *Host }

func (h step16FixtureTransportEffects) ResponseLimit(context.Context) (int64, error) {
	if h.s == nil || h.s.repo == nil {
		return transport.MaxResponseBytes, nil
	}
	policy, err := h.s.Platform().RuntimePolicy()
	return kernel.Megabytes(policy.Resource.GeneratedFileMB), err
}
func (h step16FixtureTransportEffects) CircuitOpen(ctx context.Context, id string) (bool, error) {
	if h.s == nil || h.s.PlatformCoordinator() == nil {
		return false, nil
	}
	return h.s.PlatformCoordinator().CircuitOpen(ctx, id)
}
func (h step16FixtureTransportEffects) AcquireChannelSlot(ctx context.Context, id, slot string, timeout time.Duration) (func(), int, error) {
	if h.s == nil || h.s.PlatformCoordinator() == nil {
		return nil, 0, nil
	}
	return h.s.Platform().AcquireChannelSlot(ctx, id, slot, timeout)
}
func (h step16FixtureTransportEffects) RecordChannelResult(ctx context.Context, id string, failed bool) error {
	if h.s == nil || h.s.PlatformCoordinator() == nil {
		return nil
	}
	return h.s.Platform().RecordChannelResult(ctx, id, failed)
}
func (h step16FixtureTransportEffects) RecordRequest(ctx context.Context, m generation.ExecutionMetadata, o generation.RequestObservation) {
	_, effects, _ := generation.ExecutionFromContext(ctx)
	if effects.SuppressTransportEffects || h.s == nil || h.s.repo == nil || o.Request == nil {
		return
	}
	req := o.Request
	kind := generation.ExecutionRequestKind(ctx)
	if kind == "" {
		kind = provider.RequestKind(req.Method, req.URL.Path)
	}
	status := model.ApiCallStatusSucceeded
	code, message := legacyFixtureProviderRequestErrorDetails(o.Err)
	if o.Err != nil || o.StatusCode < 200 || o.StatusCode >= 300 {
		status = model.ApiCallStatusFailed
	} else if businessCode, businessMessage, failed := provider.ResponseBusinessFailure(o.Body); failed {
		status, code, message = model.ApiCallStatusFailed, businessCode, businessMessage
	}
	format := "openai"
	if req.Header.Get("x-goog-api-key") != "" {
		format = "gemini"
	}
	row := model.ApiCallLog{UserID: m.UserID, TaskID: m.TaskID, TraceID: m.TraceID, RequestID: m.RequestID, BillingOrderID: m.BillingOrderID, ChannelID: m.ChannelID,
		Source: "backend-task", Capability: m.Capability, Operation: m.Operation, Model: m.Model, ProviderRequestID: m.ProviderRequestID,
		RequestKind: kind, Billable: provider.RequestIsBillable(req.Method, kind), APIFormat: format, Method: req.Method, Path: req.URL.Path,
		Status: status, StatusCode: o.StatusCode, DurationMs: time.Since(o.StartedAt).Milliseconds(), ConcurrencyLimit: m.ConcurrencyLimit,
		UpstreamURL: req.URL.Scheme + "://" + req.URL.Host + req.URL.Path, ErrorCode: code, Error: legacyFixtureWithUserVisibleLogError(o.Err, message),
		RequestContentType: req.Header.Get("Content-Type"), RequestBody: platform.RequestPayloadForLog(req), ResponseBody: platform.SanitizeAPICallPayload(o.Body, "")}
	if kind == "create" && m.Capability == "video" {
		row.VideoSeconds = m.VideoSeconds
		if row.VideoSeconds <= 0 {
			row.VideoSeconds = 6
			if strings.Contains(strings.ToLower(m.Model), "seedance") || strings.Contains(req.URL.Path, "/contents/generations/tasks") {
				row.VideoSeconds = 5
			}
		}
	}
	channelSlotFailure := false
	if code, message := platform.ChannelSlotFailureDetails(o.Err); code != "" {
		channelSlotFailure = true
		row.ErrorCode, row.Error = code, message
	}
	if status == model.ApiCallStatusSucceeded && (kind == "create" || kind == "poll") && (m.Capability == "image" || m.Capability == "video") {
		if progress, ok := generation.ProgressFromResponse(o.Body); ok {
			_ = h.s.repo.UpdateTaskProviderProgress(m.TaskID, progress)
		}
	}
	h.s.EnrichAPICallLog(&row, o.Body)
	if err := h.s.LogAPICall(row); err != nil && !channelSlotFailure {
		_ = h.s.TaskBillingRuntime().MarkBillingUncertain(m.BillingOrderID, "上游调用日志写入失败，费用状态待核对")
	}
}

func legacyFixtureProviderRequestErrorDetails(err error) (string, string) {
	if err == nil {
		return "", ""
	}
	if errors.Is(err, context.Canceled) {
		return "request_cancelled", "任务取消，中断上游请求"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "upstream_timeout", "等待上游响应超时"
	}
	return "", provider.SafeLogError(err)
}
func legacyFixtureWithUserVisibleLogError(cause error, stored string) string {
	stored = strings.TrimSpace(stored)
	texts := []string{stored}
	if cause != nil {
		texts = append(texts, taskapp.FailureMessage(cause), cause.Error())
	}
	visible := ""
	for _, text := range texts {
		if provider.SpeechResourceDeniedUserMessage(text) != "" {
			visible = provider.VolcengineSpeechResourceDeniedMessage
			break
		}
		label := taskmod.UserFacingError(text)
		if label == taskmod.NetworkErrorMessage {
			visible = label
		} else if visible == "" && label == taskmod.UnavailableErrorMessage {
			visible = label
		}
	}
	if visible != "" && !strings.Contains(stored, visible) {
		stored = strings.TrimSpace(visible + " " + stored)
	}
	return kernel.TruncateRunes(stored, 2000)
}

func step16FixturePollError(err error) error {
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
