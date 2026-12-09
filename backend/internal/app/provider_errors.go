// 供应商调用的错误类型与用户可读文案。
//
// 原始上游错误（状态码、响应体片段）只进诊断与调用日志；返回给用户的文案按类别归一，
// 不泄露密钥、内部地址或冗长响应体。

package app

import (
	"context"
	"encoding/json"
	"errors"
	stdlog "log"
	"strconv"
	"strings"
	"time"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/analytics/recording"
	"yingce/backend/internal/generation/polling"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/platform"
	step14task "yingce/backend/internal/task"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider"
)

type (
	providerError               = provider.UpstreamError
	providerPayloadError        = provider.PayloadError
	providerHTTPError           = provider.HTTPError
	providerResponseDecodeError = provider.ResponseDecodeError
	providerCircuitOpenError    = provider.CircuitOpenError
	providerStatePendingError   = provider.StatePendingError
)

type providerAnalyticsKey struct{}

type providerAnalyticsContext struct {
	Service           *Service
	Billing           taskBillingLifecycle
	UserID            string
	TaskID            string
	TraceID           string
	RequestID         string
	BillingOrderID    string
	BillingMode       string
	Capability        string
	Operation         string
	ChannelID         string
	ProxyURL          string
	Model             string
	VideoSeconds      int
	RequestKind       string
	ProviderRequestID string
	ConcurrencyLimit  int
}

func withProviderAnalytics(ctx context.Context, service *Service, task model.Task) context.Context {
	metadata := providerAnalyticsContext{Service: service, UserID: task.UserID, TaskID: task.ID, TraceID: task.TraceID, RequestID: task.RequestID, BillingOrderID: task.BillingOrderID, Capability: step14task.CapabilityFromTaskType(task.Type), Operation: task.Operation, Model: task.Model, ProviderRequestID: task.ProviderRequestID}
	if service != nil {
		metadata.Billing = service.taskBilling()
	}
	// 账单模式随请求上下文传递，流式协议据此只为 Token 计费开启 usage 终态块。
	if service != nil && task.BillingOrderID != "" {
		if order, err := service.repo.BillingOrder(task.BillingOrderID); err == nil {
			metadata.BillingMode = order.BillingMode
		}
	}
	var input struct {
		Mode   string         `json:"mode"`
		Config providerConfig `json:"config"`
	}
	if json.Unmarshal([]byte(task.InputJSON), &input) == nil {
		metadata.ChannelID = kernel.FirstNonEmpty(input.Config.ChannelID, systemChannelIDFromBaseURL(input.Config.BaseURL))
		metadata.Model = kernel.FirstNonEmpty(input.Config.ChannelModelKey, input.Config.Model, metadata.Model)
		metadata.VideoSeconds, _ = strconv.Atoi(input.Config.VideoSeconds)
		if normalized := analytics.NormalizeCapability(input.Mode); normalized != "" {
			metadata.Capability = normalized
		}
		if metadata.ChannelID != "" && service != nil {
			if ch, err := service.repo.SystemChannel(metadata.ChannelID); err == nil {
				metadata.ProxyURL = ch.ProxyURL
			}
		}
	}
	return context.WithValue(ctx, providerAnalyticsKey{}, metadata)
}

func resumedProviderRequestID(ctx context.Context) string {
	if id := generation.ResumedProviderRequestIDFromContext(ctx); id != "" {
		return id
	}
	metadata, _ := ctx.Value(providerAnalyticsKey{}).(providerAnalyticsContext)
	return strings.TrimSpace(metadata.ProviderRequestID)
}

func withProviderRequestKind(ctx context.Context, requestKind string) context.Context {
	ctx = generation.WithRequestKind(ctx, requestKind)
	metadata, ok := ctx.Value(providerAnalyticsKey{}).(providerAnalyticsContext)
	if !ok {
		return ctx
	}
	metadata.RequestKind = requestKind
	return context.WithValue(ctx, providerAnalyticsKey{}, metadata)
}

const volcengineSpeechResourceDeniedMessage = provider.VolcengineSpeechResourceDeniedMessage

func speechResourceDeniedUserMessage(raw string) string {
	return provider.SpeechResourceDeniedUserMessage(raw)
}

func providerUserFacingErrorMessage(err error) string {
	return provider.UserFacingErrorMessage(err)
}

func providerPayloadErrorCategory(raw string) (string, bool) {
	return provider.PayloadErrorCategory(raw)
}

func providerPayloadErrorMessage(raw string) string {
	return provider.PayloadErrorMessage(raw)
}

const defaultVideoPollInterval = polling.DefaultInterval

type (
	videoPollPolicy    = polling.Policy
	videoPollEvent     = polling.Event
	videoPollOutcome   = polling.Outcome
	videoDownloadError = polling.DownloadError
)

const (
	videoPollEventRetrying  = polling.Retrying
	videoPollEventRecovered = polling.Recovered
)

func defaultVideoPollPolicy() videoPollPolicy {
	return videoPollPolicy{
		InitialDelay:          defaultVideoPollInterval,
		Interval:              defaultVideoPollInterval,
		MaxNotFoundMisses:     3,
		MaxMalformedResponses: 3,
		MaxDownloadTries:      3,
		RetryTransient:        true,
		Sleep:                 sleepContext,
		Notify:                notifyTaskVideoPollEvent,
		Translate:             translateVideoPollError,
	}
}

func translateVideoPollError(err error) error {
	var recovery *mediaRecoveryError
	if errors.As(err, &recovery) {
		return &polling.UnretryableSignal{Cause: err}
	}
	var httpErr providerHTTPError
	if errors.As(err, &httpErr) {
		return &polling.HTTPStatusError{StatusCode: httpErr.StatusCode, Status: httpErr.Status, Body: httpErr.Body, RetryAfter: httpErr.RetryAfter, Cause: err}
	}
	var decode providerResponseDecodeError
	if errors.As(err, &decode) {
		return &polling.ResponseDecodeError{Cause: err}
	}
	var circuit providerCircuitOpenError
	if errors.As(err, &circuit) {
		return &polling.RetryableSignal{Cause: err}
	}
	if code, _ := platform.ChannelSlotFailureDetails(err); code != "" {
		return &polling.RetryableSignal{Cause: err}
	}
	return err
}

func runVideoPollLoop(ctx context.Context, taskID string, policy videoPollPolicy, query func(context.Context) (videoPollOutcome, error)) (map[string]interface{}, error) {
	return polling.Run(ctx, taskID, policy, query)
}

var runVideoDownload = polling.Download

func providerRetryAfter(err error) time.Duration {
	var httpErr providerHTTPError
	if errors.As(err, &httpErr) && httpErr.RetryAfter > 0 {
		return httpErr.RetryAfter
	}
	return 0
}

func isTransientTransportError(err error) bool {
	return polling.IsTransientTransport(err)
}

func notifyTaskVideoPollEvent(ctx context.Context, _ string, event videoPollEvent, eventErr error) {
	metadata, ok := ctx.Value(providerAnalyticsKey{}).(providerAnalyticsContext)
	if !ok || metadata.Service == nil || metadata.Service.repo == nil || metadata.TaskID == "" {
		return
	}
	message := "上游视频查询暂时异常，将继续轮询原任务"
	level := "warn"
	payload := ""
	if eventErr != nil {
		payload = eventErr.Error()
	}
	if event == videoPollEventRecovered {
		message = "上游视频查询已恢复"
		level = "info"
	}
	_ = metadata.Service.log(metadata.UserID, metadata.TaskID, level, message, payload)
}

func isProviderTaskNotReadyError(httpErr providerHTTPError) bool {
	return polling.TaskNotReady(httpErr.StatusCode, httpErr.Body)
}

func recordProviderTaskTerminalFailure(ctx context.Context, failure providerTaskTerminalError) {
	metadata, ok := ctx.Value(providerAnalyticsKey{}).(providerAnalyticsContext)
	if !ok || metadata.Service == nil || metadata.Service.repo == nil {
		return
	}
	probe := model.ApiCallLog{TaskID: metadata.TaskID, UserID: metadata.UserID, ChannelID: metadata.ChannelID, Capability: metadata.Capability, ProviderRequestID: kernel.FirstNonEmpty(failure.TaskID, metadata.ProviderRequestID)}
	if probe.TaskID == "" && probe.ProviderRequestID == "" {
		return
	}
	if err := metadata.Service.APICallRecording.MarkAPICallRootTerminalFailure(probe, recording.TerminalFailure{Status: failure.Status, Message: failure.Message}); err != nil {
		stdlog.Printf("provider terminal state log update failed: task_id=%s provider_request_id=%s error=%v", probe.TaskID, probe.ProviderRequestID, err)
	}
}
