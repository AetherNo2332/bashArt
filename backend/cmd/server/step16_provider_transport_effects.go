package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/service"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
)

type step16TransportEffects struct{ svc *service.Service }

func (h *step16TransportEffects) ResponseLimit(context.Context) (int64, error) {
	if h == nil || h.svc == nil || h.svc.Platform() == nil {
		return 0, generation.ErrExecutionUnavailable
	}
	policy, err := h.svc.Platform().RuntimePolicy()
	return kernel.Megabytes(policy.Resource.GeneratedFileMB), err
}
func (h *step16TransportEffects) CircuitOpen(ctx context.Context, id string) (bool, error) {
	if h == nil || h.svc == nil || h.svc.PlatformCoordinator() == nil {
		return false, generation.ErrExecutionUnavailable
	}
	return h.svc.PlatformCoordinator().CircuitOpen(ctx, id)
}
func (h *step16TransportEffects) AcquireChannelSlot(ctx context.Context, id, slot string, timeout time.Duration) (func(), int, error) {
	if h == nil || h.svc == nil || h.svc.Platform() == nil {
		return nil, 0, generation.ErrExecutionUnavailable
	}
	return h.svc.Platform().AcquireChannelSlot(ctx, id, slot, timeout)
}
func (h *step16TransportEffects) RecordChannelResult(ctx context.Context, id string, failed bool) error {
	if h == nil || h.svc == nil || h.svc.Platform() == nil {
		return generation.ErrExecutionUnavailable
	}
	return h.svc.Platform().RecordChannelResult(ctx, id, failed)
}
func (h *step16TransportEffects) RecordRequest(ctx context.Context, metadata generation.ExecutionMetadata, observation generation.RequestObservation) {
	if h == nil || h.svc == nil || observation.Request == nil || observation.Request.URL == nil {
		return
	}
	_, effects, _ := generation.ExecutionFromContext(ctx)
	if effects.SuppressTransportEffects {
		return
	}
	req, startedAt, statusCode, responseBody, requestErr := observation.Request, observation.StartedAt, observation.StatusCode, observation.Body, observation.Err
	status, errorCode, errorText, requestKind := providerRequestOutcome(req, statusCode, responseBody, requestErr)
	if status == model.ApiCallStatusSucceeded && (requestKind == "create" || requestKind == "poll") && (metadata.Capability == "image" || metadata.Capability == "video") {
		if engine := h.svc.GenerationEngine(); engine != nil {
			engine.SyncProgress(metadata.TaskID, responseBody)
		}
	}
	callLog := providerCallLogFor(req, metadata, startedAt, statusCode, status, errorCode, errorText, requestKind, responseBody)
	channelSlotFailure := false
	if code, message := platform.ChannelSlotFailureDetails(requestErr); code != "" {
		channelSlotFailure = true
		callLog.ErrorCode = code
		callLog.Error = message
	}
	applyProviderCallLogVideoSeconds(&callLog, req, metadata, requestKind)
	h.svc.EnrichAPICallLog(&callLog, responseBody)
	callLog.Error = withUserVisibleLogError(requestErr, callLog.Error)
	h.logProviderCall(metadata, callLog, channelSlotFailure)
}
func providerRequestOutcome(req *http.Request, statusCode int, responseBody []byte, requestErr error) (model.ApiCallStatus, string, string, string) {
	status := model.ApiCallStatusSucceeded
	errorCode := ""
	errorText := ""
	if requestErr != nil || statusCode < 200 || statusCode >= 300 {
		status = model.ApiCallStatusFailed
		errorCode, errorText = providerRequestErrorDetails(requestErr)
	} else if businessCode, businessMessage, failed := provider.ResponseBusinessFailure(responseBody); failed {
		status = model.ApiCallStatusFailed
		errorCode = businessCode
		errorText = businessMessage
	}
	requestKind := generation.ExecutionRequestKind(req.Context())
	if requestKind == "" {
		requestKind = provider.RequestKind(req.Method, req.URL.Path)
	}
	return status, errorCode, errorText, requestKind
}
func providerCallLogFor(req *http.Request, metadata generation.ExecutionMetadata, startedAt time.Time, statusCode int, status model.ApiCallStatus, errorCode string, errorText string, requestKind string, responseBody []byte) model.ApiCallLog {
	apiFormat := "openai"
	if req.Header.Get("x-goog-api-key") != "" {
		apiFormat = "gemini"
	}
	return model.ApiCallLog{
		UserID: metadata.UserID, TraceID: metadata.TraceID, RequestID: metadata.RequestID, ChannelID: metadata.ChannelID, TaskID: metadata.TaskID, BillingOrderID: metadata.BillingOrderID,
		Source: "backend-task", Capability: metadata.Capability, Operation: metadata.Operation,
		RequestKind: requestKind, Billable: provider.RequestIsBillable(req.Method, requestKind),
		APIFormat: apiFormat, Method: req.Method, Path: req.URL.Path, Model: metadata.Model,
		Status: status, StatusCode: statusCode, DurationMs: time.Since(startedAt).Milliseconds(),
		ErrorCode: errorCode, Error: errorText, ConcurrencyLimit: metadata.ConcurrencyLimit, UpstreamURL: req.URL.Scheme + "://" + req.URL.Host + req.URL.Path,
		ProviderRequestID: metadata.ProviderRequestID, RequestContentType: req.Header.Get("Content-Type"), RequestBody: platform.RequestPayloadForLog(req), ResponseBody: platform.SanitizeAPICallPayload(responseBody, ""),
	}
}
func applyProviderCallLogVideoSeconds(callLog *model.ApiCallLog, req *http.Request, metadata generation.ExecutionMetadata, requestKind string) {
	if requestKind != "create" || metadata.Capability != "video" {
		return
	}
	callLog.VideoSeconds = metadata.VideoSeconds
	if callLog.VideoSeconds > 0 {
		return
	}
	if strings.Contains(strings.ToLower(metadata.Model), "seedance") || strings.Contains(req.URL.Path, "/contents/generations/tasks") {
		callLog.VideoSeconds = 5
		return
	}
	callLog.VideoSeconds = 6
}
func providerRequestErrorDetails(err error) (string, string) {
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
func withUserVisibleLogError(requestErr error, stored string) string {
	stored = strings.TrimSpace(stored)
	visible := userVisibleFailureLabel(requestErr, stored)
	if visible == "" || strings.Contains(stored, visible) {
		return kernel.TruncateRunes(stored, 2_000)
	}
	if stored == "" {
		return visible
	}
	return kernel.TruncateRunes(visible+" "+stored, 2_000)
}
func userVisibleFailureLabel(requestErr error, stored string) string {
	texts := make([]string, 0, 3)
	if requestErr != nil {
		texts = append(texts, taskapp.FailureMessage(requestErr), requestErr.Error())
	}
	if stored != "" {
		texts = append(texts, stored)
	}
	network, unavailable := false, false
	for _, text := range texts {
		if provider.SpeechResourceDeniedUserMessage(text) != "" {
			return provider.VolcengineSpeechResourceDeniedMessage
		}
		switch taskmod.UserFacingError(text) {
		case taskmod.NetworkErrorMessage:
			network = true
		case taskmod.UnavailableErrorMessage:
			unavailable = true
		}
	}
	if network {
		return taskmod.NetworkErrorMessage
	}
	if unavailable {
		return taskmod.UnavailableErrorMessage
	}
	return ""
}
func (h *step16TransportEffects) logProviderCall(metadata generation.ExecutionMetadata, callLog model.ApiCallLog, channelSlotFailure bool) {
	if err := h.svc.LogAPICall(callLog); err != nil {
		if !channelSlotFailure && h.svc.TaskBillingRuntime() != nil {
			if uncertainErr := h.svc.TaskBillingRuntime().MarkBillingUncertain(metadata.BillingOrderID, "上游调用日志写入失败，费用状态待核对"); uncertainErr != nil {
				// 这里无法把日志落库错误返回给已完成的 HTTP 请求，只能把计费边界失败写入进程日志，交给待核对审计继续处理。
				log.Printf("provider billing uncertainty update failed: task_id=%s billing_order_id=%s error=%v", metadata.TaskID, metadata.BillingOrderID, uncertainErr)
			}
		}
	}
}
