package transport

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider"
)

// CallLogPorts are the platform-owned request payload and channel-slot helpers
// used to build an API call log. They stay injected so the transport capability
// keeps no business-domain import.
type CallLogPorts struct {
	RequestPayload     func(*http.Request) string
	SanitizePayload    func([]byte, string) string
	SlotFailureDetails func(error) (string, string)
}

// CallLogBuilder projects one transport observation into the persisted API call
// log. Status, request kind, billable flag, channel-slot failure details and
// video seconds follow the provider wire rules; user-visible task labels stay a
// caller effect.
type CallLogBuilder struct {
	Ports CallLogPorts
}

// Build returns the call log and whether the failure came from a channel slot.
func (b CallLogBuilder) Build(metadata generation.ExecutionMetadata, observation generation.RequestObservation) (model.ApiCallLog, bool) {
	req := observation.Request
	if req == nil || req.URL == nil {
		return model.ApiCallLog{}, false
	}
	status, errorCode, errorText, requestKind := requestOutcome(req, observation.StatusCode, observation.Body, observation.Err)
	callLog := b.callLogFor(req, metadata, observation.StartedAt, observation.StatusCode, status, errorCode, errorText, requestKind, observation.Body)
	channelSlotFailure := false
	if b.Ports.SlotFailureDetails != nil {
		if code, message := b.Ports.SlotFailureDetails(observation.Err); code != "" {
			channelSlotFailure = true
			callLog.ErrorCode = code
			callLog.Error = message
		}
	}
	applyCallLogVideoSeconds(&callLog, req, metadata, requestKind)
	return callLog, channelSlotFailure
}

func (b CallLogBuilder) callLogFor(req *http.Request, metadata generation.ExecutionMetadata, startedAt time.Time, statusCode int, status model.ApiCallStatus, errorCode string, errorText string, requestKind string, responseBody []byte) model.ApiCallLog {
	apiFormat := "openai"
	if req.Header.Get("x-goog-api-key") != "" {
		apiFormat = "gemini"
	}
	requestBody, sanitizedBody := "", ""
	if b.Ports.RequestPayload != nil {
		requestBody = b.Ports.RequestPayload(req)
	}
	if b.Ports.SanitizePayload != nil {
		sanitizedBody = b.Ports.SanitizePayload(responseBody, "")
	}
	return model.ApiCallLog{
		UserID: metadata.UserID, TraceID: metadata.TraceID, RequestID: metadata.RequestID, ChannelID: metadata.ChannelID, TaskID: metadata.TaskID, BillingOrderID: metadata.BillingOrderID,
		Source: "backend-task", Capability: metadata.Capability, Operation: metadata.Operation,
		RequestKind: requestKind, Billable: provider.RequestIsBillable(req.Method, requestKind),
		APIFormat: apiFormat, Method: req.Method, Path: req.URL.Path, Model: metadata.Model,
		Status: status, StatusCode: statusCode, DurationMs: time.Since(startedAt).Milliseconds(),
		ErrorCode: errorCode, Error: errorText, ConcurrencyLimit: metadata.ConcurrencyLimit, UpstreamURL: req.URL.Scheme + "://" + req.URL.Host + req.URL.Path,
		ProviderRequestID: metadata.ProviderRequestID, RequestContentType: req.Header.Get("Content-Type"), RequestBody: requestBody, ResponseBody: sanitizedBody,
	}
}

func requestOutcome(req *http.Request, statusCode int, responseBody []byte, requestErr error) (model.ApiCallStatus, string, string, string) {
	status := model.ApiCallStatusSucceeded
	errorCode := ""
	errorText := ""
	if requestErr != nil || statusCode < 200 || statusCode >= 300 {
		status = model.ApiCallStatusFailed
		errorCode, errorText = requestErrorDetails(requestErr)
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

func applyCallLogVideoSeconds(callLog *model.ApiCallLog, req *http.Request, metadata generation.ExecutionMetadata, requestKind string) {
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

func requestErrorDetails(err error) (string, string) {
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
