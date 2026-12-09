package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/provider"
	taskmod "yingce/backend/internal/task"
)

func postGeminiJSON(ctx context.Context, config providerConfig, path string, body interface{}, target interface{}) error {
	data, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("序列化上游请求失败：%w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, geminiVeoURL(config.BaseURL, path), bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("x-goog-api-key", config.APIKey)
	req.Header.Set("Content-Type", "application/json")
	ApplyOutboundHeaders(req, config.Headers)
	return doJSON(req, target)
}

func deleteGeminiCachedContent(ctx context.Context, config providerConfig, resourceName string) error {
	if err := validateGeminiCachedContentName(resourceName); err != nil {
		return err
	}
	suffix := strings.TrimPrefix(strings.TrimSpace(resourceName), "cachedContents/")
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, geminiVeoURL(config.BaseURL, "/cachedContents/"+suffix), nil)
	if err != nil {
		return err
	}
	req.Header.Set("x-goog-api-key", config.APIKey)
	ApplyOutboundHeaders(req, config.Headers)
	_, _, err = doBinary(req)
	if err == nil {
		return nil
	}
	var httpErr providerHTTPError
	if errors.As(err, &httpErr) && httpErr.StatusCode == http.StatusNotFound {
		return nil
	}
	return err
}

func getGeminiJSON(ctx context.Context, config providerConfig, path string, target interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, geminiVeoURL(config.BaseURL, path), nil)
	if err != nil {
		return err
	}
	req.Header.Set("x-goog-api-key", config.APIKey)
	ApplyOutboundHeaders(req, config.Headers)
	return doJSON(req, target)
}

func getGeminiBinary(ctx context.Context, config providerConfig, rawURL string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("x-goog-api-key", config.APIKey)
	ApplyOutboundHeaders(req, config.Headers)
	return doBinary(req)
}

func geminiVeoURL(baseURL string, path string) string {
	return provider.GeminiURL(baseURL, path)
}

func postStreamingBinary(ctx context.Context, config providerConfig, path string, body interface{}, onChunk func(string, []byte)) ([]byte, string, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, "", fmt.Errorf("序列化上游请求失败：%w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL(config.BaseURL, path), bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	applyProviderAuth(req, config)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	ApplyOutboundHeaders(req, config.Headers)
	return doBinaryWithConsumer(req, onChunk)
}

func postJSON(ctx context.Context, config providerConfig, path string, body interface{}, target interface{}) error {
	data, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("序列化上游请求失败：%w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL(config.BaseURL, path), bytes.NewReader(data))
	if err != nil {
		return err
	}
	applyProviderAuth(req, config)
	req.Header.Set("Content-Type", "application/json")
	ApplyOutboundHeaders(req, config.Headers)
	return doJSON(req, target)
}

func applyProviderAuth(req *http.Request, config providerConfig) {
	provider.ApplyAuth(req, config)
}

func postForm(ctx context.Context, config providerConfig, path string, contentType string, body io.Reader, target interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL(config.BaseURL, path), body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+config.APIKey)
	req.Header.Set("Content-Type", contentType)
	ApplyOutboundHeaders(req, config.Headers)
	return doJSON(req, target)
}

func getJSON(ctx context.Context, config providerConfig, path string, target interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL(config.BaseURL, path), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+config.APIKey)
	ApplyOutboundHeaders(req, config.Headers)
	return doJSON(req, target)
}

func postBinary(ctx context.Context, config providerConfig, path string, body interface{}) ([]byte, string, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, "", fmt.Errorf("序列化上游请求失败：%w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL(config.BaseURL, path), bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+config.APIKey)
	req.Header.Set("Content-Type", "application/json")
	ApplyOutboundHeaders(req, config.Headers)
	return doBinary(req)
}

func getBinary(ctx context.Context, config providerConfig, path string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL(config.BaseURL, path), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+config.APIKey)
	ApplyOutboundHeaders(req, config.Headers)
	return doBinary(req)
}

func getExternalBinary(ctx context.Context, rawURL string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	return doBinary(req)
}

func getProviderExternalBinary(ctx context.Context, config providerConfig, rawURL string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	if sameProviderOrigin(config.BaseURL, rawURL) {
		applyProviderAuth(req, config)
		ApplyOutboundHeaders(req, config.Headers)
	}
	return doBinary(req)
}

func sameProviderOrigin(baseURL string, rawURL string) bool {
	return provider.SameProviderOrigin(baseURL, rawURL)
}

func doJSON(req *http.Request, target interface{}) error {
	data, mimeType, err := doBinary(req)
	if err != nil {
		return err
	}
	if !strings.Contains(mimeType, "json") && !json.Valid(data) {
		return providerResponseDecodeError{Err: fmt.Errorf("接口返回非 JSON 内容：%s", mimeType)}
	}
	if err := json.Unmarshal(data, target); err != nil {
		return providerResponseDecodeError{Err: err}
	}
	if payload, ok := target.(*imageResponse); ok {
		if payload.Error != nil && payload.Error.Message != "" {
			return errors.New(providerPayloadErrorMessage(payload.Error.Message))
		}
		if payload.Code != nil && *payload.Code != 0 {
			return errors.New(providerPayloadErrorMessage(payload.Msg))
		}
	}
	if payload, ok := target.(*map[string]interface{}); ok {
		if _, rawMessage, failed := providerPayloadBusinessFailure(*payload); failed {
			return generation.NewPayloadError(rawMessage, providerPayloadErrorMessage(rawMessage))
		}
		if errValue, ok := (*payload)["error"].(map[string]interface{}); ok && stringField(errValue, "message") != "" {
			rawMessage := stringField(errValue, "message")
			return generation.NewPayloadError(rawMessage, providerPayloadErrorMessage(rawMessage))
		}
	}
	return nil
}

func doBinary(req *http.Request) ([]byte, string, error) {
	return doBinaryWithConsumer(req, nil)
}

// doBinaryWithConsumer 是 Provider 出站响应的统一安全边界。JSON、SSE 和媒体下载最终都在这里执行
// 渠道并发/熔断、SSRF、超时、响应大小、HTTP 状态和审计检查；onChunk 仅观察已读取的流片段，
// 不会绕过完整响应的大小上限或错误判定。
func doBinaryWithConsumer(req *http.Request, onChunk func(string, []byte)) ([]byte, string, error) {
	startedAt := time.Now()
	req, runtime, err := prepareProviderHTTPRequest(req)
	if runtime.release != nil {
		defer runtime.release()
	}
	if err != nil {
		recordProviderRequest(req, startedAt, 0, nil, err)
		return nil, "", err
	}
	if _, err := ValidateOutboundURL(req.URL.String()); err != nil {
		recordProviderRequest(req, startedAt, 0, nil, err)
		return nil, "", err
	}
	ApplyDefaultOutboundHeaders(req)
	client := OutboundHTTPClientWithProxy(runtime.requestTimeout, runtime.channelProxyURL)
	resp, err := client.Do(req)
	if err != nil {
		err = providerConnectionError(err)
		recordProviderChannelResult(req.Context(), runtime, false, err)
		recordProviderRequest(req, startedAt, 0, nil, err)
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.ContentLength > runtime.responseLimit {
		err = providerResponseTooLargeError(runtime.responseLimit)
		recordProviderRequest(req, startedAt, resp.StatusCode, nil, err)
		return nil, "", err
	}
	mimeType := resp.Header.Get("Content-Type")
	data, err := readProviderResponseBody(resp.Body, runtime.responseLimit, mimeType, onChunk)
	if err != nil {
		recordProviderRequest(req, startedAt, resp.StatusCode, data, err)
		return nil, "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		recordProviderChannelResult(req.Context(), runtime, resp.StatusCode >= 500, nil)
		httpErr := providerHTTPError{StatusCode: resp.StatusCode, Status: resp.Status, Body: string(data), RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())}
		recordProviderRequest(req, startedAt, resp.StatusCode, data, httpErr)
		return nil, "", httpErr
	}
	recordProviderRequest(req, startedAt, resp.StatusCode, data, nil)
	recordProviderChannelResult(req.Context(), runtime, false, nil)
	return data, mimeType, nil
}

type providerHTTPRuntime struct {
	service         *Service
	channelID       string
	channelProxyURL string
	requestTimeout  time.Duration
	responseLimit   int64
	cacheManagement bool
	release         func()
}

// prepareProviderHTTPRequest 解析请求上下文里的渠道运行时策略：响应上限、熔断与并发槽。
// 它不读取响应体；所有错误都带回已解析的 runtime，调用方负责审计与释放并发槽。
func prepareProviderHTTPRequest(req *http.Request) (*http.Request, providerHTTPRuntime, error) {
	runtime := providerHTTPRuntime{requestTimeout: providerHTTPTimeout, responseLimit: maxProviderResponseBytes}
	if deadline, ok := req.Context().Deadline(); ok {
		if remaining := time.Until(deadline); remaining > 0 {
			runtime.requestTimeout = remaining
		}
	}
	requestKind := providerRequestKindFromContext(req.Context())
	runtime.cacheManagement = requestKind == "cache-create" || requestKind == "cache-delete"
	metadata, ok := req.Context().Value(providerAnalyticsKey{}).(providerAnalyticsContext)
	if !ok || metadata.Service == nil {
		return req, runtime, nil
	}
	runtime.service = metadata.Service
	runtime.channelID = metadata.ChannelID
	runtime.channelProxyURL = metadata.ProxyURL
	policy, err := metadata.Service.Platform().RuntimePolicy()
	if err != nil {
		return req, runtime, fmt.Errorf("读取生成资源限制失败：%w", err)
	}
	runtime.responseLimit = kernel.Megabytes(policy.Resource.GeneratedFileMB)
	if runtime.cacheManagement {
		return req, runtime, nil
	}
	open, err := metadata.Service.coordinator.CircuitOpen(req.Context(), runtime.channelID)
	if err != nil {
		return req, runtime, fmt.Errorf("读取渠道熔断状态失败：%w", err)
	}
	if open {
		return req, runtime, providerCircuitOpenError{}
	}
	slotID := runtime.channelID
	if slotID == "" {
		slotID = "custom:" + strings.ToLower(req.URL.Host)
	}
	release, concurrencyLimit, err := metadata.Service.Platform().AcquireChannelSlot(req.Context(), runtime.channelID, slotID, runtime.requestTimeout+time.Minute)
	metadata.ConcurrencyLimit = concurrencyLimit
	req = req.WithContext(context.WithValue(req.Context(), providerAnalyticsKey{}, metadata))
	runtime.release = release
	return req, runtime, err
}

// readProviderResponseBody 在大小上限内读取响应体，并把已读取片段交给流式观察者。
func readProviderResponseBody(body io.Reader, limit int64, mimeType string, onChunk func(string, []byte)) ([]byte, error) {
	var buffered bytes.Buffer
	reader := io.LimitReader(body, limit+1)
	chunk := make([]byte, 32<<10)
	for {
		readCount, readErr := reader.Read(chunk)
		if readCount > 0 {
			if int64(buffered.Len()+readCount) > limit {
				return buffered.Bytes(), providerResponseTooLargeError(limit)
			}
			_, _ = buffered.Write(chunk[:readCount])
			if onChunk != nil {
				onChunk(mimeType, chunk[:readCount])
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return buffered.Bytes(), providerConnectionError(readErr)
		}
	}
	if int64(buffered.Len()) > limit {
		return buffered.Bytes(), providerResponseTooLargeError(limit)
	}
	return buffered.Bytes(), nil
}

func providerResponseTooLargeError(limit int64) error {
	return fmt.Errorf("上游响应超过 %s 限制", formatStorageLimit(limit))
}

func recordProviderChannelResult(ctx context.Context, runtime providerHTTPRuntime, failed bool, cause error) {
	if runtime.service == nil || runtime.cacheManagement {
		return
	}
	if cause != nil {
		failed = !errors.Is(cause, context.Canceled)
	}
	_ = runtime.service.Platform().RecordChannelResult(ctx, runtime.channelID, failed)
}

func providerRequestKindFromContext(ctx context.Context) string {
	metadata, _ := ctx.Value(providerAnalyticsKey{}).(providerAnalyticsContext)
	if strings.TrimSpace(metadata.RequestKind) != "" {
		return strings.TrimSpace(metadata.RequestKind)
	}
	return generation.RequestKindFromContext(ctx)
}

func providerConnectionError(err error) error {
	return provider.ConnectionError(err)
}
func parseRetryAfter(value string, now time.Time) time.Duration {
	return provider.ParseRetryAfter(value, now)
}

func providerPollingDeadline(ctx context.Context) time.Time {
	if deadline, ok := ctx.Deadline(); ok {
		return deadline
	}
	return time.Now().Add(videoPollTimeout)
}

func recordProviderRequest(req *http.Request, startedAt time.Time, statusCode int, responseBody []byte, requestErr error) {
	metadata, ok := req.Context().Value(providerAnalyticsKey{}).(providerAnalyticsContext)
	if !ok || metadata.Service == nil {
		return
	}
	status, errorCode, errorText, requestKind := providerRequestOutcome(req, statusCode, responseBody, requestErr)
	if status == model.ApiCallStatusSucceeded && (requestKind == "create" || requestKind == "poll") && (metadata.Capability == "image" || metadata.Capability == "video") {
		metadata.Service.syncProviderTaskProgress(metadata.TaskID, responseBody)
	}
	callLog := providerCallLogFor(req, metadata, startedAt, statusCode, status, errorCode, errorText, requestKind, responseBody)
	channelSlotFailure := false
	if code, message := platform.ChannelSlotFailureDetails(requestErr); code != "" {
		channelSlotFailure = true
		callLog.ErrorCode = code
		callLog.Error = message
	}
	applyProviderCallLogVideoSeconds(&callLog, req, metadata, requestKind)
	metadata.Service.EnrichAPICallLog(&callLog, responseBody)
	callLog.Error = withUserVisibleLogError(requestErr, callLog.Error)
	logProviderCall(metadata, callLog, channelSlotFailure)
}

func providerRequestOutcome(req *http.Request, statusCode int, responseBody []byte, requestErr error) (model.ApiCallStatus, string, string, string) {
	status := model.ApiCallStatusSucceeded
	errorCode := ""
	errorText := ""
	if requestErr != nil || statusCode < 200 || statusCode >= 300 {
		status = model.ApiCallStatusFailed
		errorCode, errorText = providerRequestErrorDetails(requestErr)
	} else if businessCode, businessMessage, failed := providerResponseBusinessFailure(responseBody); failed {
		status = model.ApiCallStatusFailed
		errorCode = businessCode
		errorText = businessMessage
	}
	requestKind := providerRequestKindFromContext(req.Context())
	if requestKind == "" {
		requestKind = providerRequestKind(req.Method, req.URL.Path)
	}
	return status, errorCode, errorText, requestKind
}

func providerCallLogFor(req *http.Request, metadata providerAnalyticsContext, startedAt time.Time, statusCode int, status model.ApiCallStatus, errorCode string, errorText string, requestKind string, responseBody []byte) model.ApiCallLog {
	apiFormat := "openai"
	if req.Header.Get("x-goog-api-key") != "" {
		apiFormat = "gemini"
	}
	return model.ApiCallLog{
		UserID: metadata.UserID, TraceID: metadata.TraceID, RequestID: metadata.RequestID, ChannelID: metadata.ChannelID, TaskID: metadata.TaskID, BillingOrderID: metadata.BillingOrderID,
		Source: "backend-task", Capability: metadata.Capability, Operation: metadata.Operation,
		RequestKind: requestKind, Billable: providerRequestIsBillable(req.Method, requestKind),
		APIFormat: apiFormat, Method: req.Method, Path: req.URL.Path, Model: metadata.Model,
		Status: status, StatusCode: statusCode, DurationMs: time.Since(startedAt).Milliseconds(),
		ErrorCode: errorCode, Error: errorText, ConcurrencyLimit: metadata.ConcurrencyLimit, UpstreamURL: req.URL.Scheme + "://" + req.URL.Host + req.URL.Path,
		ProviderRequestID: metadata.ProviderRequestID, RequestContentType: req.Header.Get("Content-Type"), RequestBody: platform.RequestPayloadForLog(req), ResponseBody: platform.SanitizeAPICallPayload(responseBody, ""),
	}
}

func applyProviderCallLogVideoSeconds(callLog *model.ApiCallLog, req *http.Request, metadata providerAnalyticsContext, requestKind string) {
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

func logProviderCall(metadata providerAnalyticsContext, callLog model.ApiCallLog, channelSlotFailure bool) {
	if err := metadata.Service.LogAPICall(callLog); err != nil {
		if !channelSlotFailure && metadata.Billing != nil {
			if uncertainErr := metadata.Billing.MarkBillingUncertain(metadata.BillingOrderID, "上游调用日志写入失败，费用状态待核对"); uncertainErr != nil {
				// 这里无法把日志落库错误返回给已完成的 HTTP 请求，只能把计费边界失败写入进程日志，交给待核对审计继续处理。
				log.Printf("provider billing uncertainty update failed: task_id=%s billing_order_id=%s error=%v", metadata.TaskID, metadata.BillingOrderID, uncertainErr)
			}
		}
	}
}

func providerRequestIsBillable(method, requestKind string) bool {
	return provider.RequestIsBillable(method, requestKind)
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
	return "", safeProviderLogError(err)
}

// withUserVisibleLogError 把画布上实际展示的失败原因写进请求日志，同时保留原始诊断。
// 语音合成权限/音色不匹配和网络异常都会被前端改写成固定中文；只存上游原文时，后台按用户看到的文案检索不到。
func withUserVisibleLogError(requestErr error, stored string) string {
	stored = strings.TrimSpace(stored)
	visible := userVisibleFailureLabel(requestErr, stored)
	if visible == "" || strings.Contains(stored, visible) {
		return truncateRunes(stored, 2_000)
	}
	if stored == "" {
		return visible
	}
	return truncateRunes(visible+" "+stored, 2_000)
}

func userVisibleFailureLabel(requestErr error, stored string) string {
	texts := make([]string, 0, 3)
	if requestErr != nil {
		texts = append(texts, taskFailureMessage(requestErr), requestErr.Error())
	}
	if stored != "" {
		texts = append(texts, stored)
	}
	network, unavailable := false, false
	for _, text := range texts {
		if speechResourceDeniedUserMessage(text) != "" {
			return volcengineSpeechResourceDeniedMessage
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

func safeProviderLogError(err error) string {
	return provider.SafeLogError(err)
}

func providerRequestKind(method string, path string) string {
	return provider.RequestKind(method, path)
}

func apiURL(baseURL string, path string) string {
	return provider.APIURL(baseURL, path)
}

// ChannelAPIURL 是 Provider 请求拼接 URL 的唯一公共入口。
// 渠道地址可配置为 host、host/、host/v1 或 host/v1/；调用方应传协议路径，避免重复硬编码版本前缀。
func ChannelAPIURL(baseURL string, path string) string {
	return provider.APIURL(baseURL, path)
}

// ChannelAPIURLForProtocol 把协议默认版本收敛在传输边界：Gemini 默认 v1beta，
// OpenAI 兼容协议默认 v1；baseURL 或 path 中显式出现的版本始终优先。
func ChannelAPIURLForProtocol(baseURL string, path string, interfaceType model.ChannelInterfaceType) string {
	return provider.APIURLForProtocol(baseURL, path, interfaceType)
}

func apiURLWithDefaultPrefix(baseURL string, path string, defaultPrefix string) string {
	return provider.APIURLWithDefaultPrefix(baseURL, path, defaultPrefix)
}

func requestAPIPathPrefix(value string) string {
	return provider.RequestAPIPathPrefix(value)
}

func writeField(writer *multipart.Writer, key string, value string) {
	_ = writer.WriteField(key, value)
}

func writeMediaPart(writer *multipart.Writer, field string, media providerMedia) error {
	raw, mimeType, err := mediaBytes(media)
	if err != nil {
		return err
	}
	filename := providerMediaFilename(media, mimeType)
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": field, "filename": filename}))
	header.Set("Content-Type", mimeType)
	part, err := writer.CreatePart(header)
	if err != nil {
		return err
	}
	_, err = part.Write(raw)
	return err
}

func providerMediaFilename(media providerMedia, mimeType string) string {
	return provider.ProviderMediaFilename(media.ID, mimeType)
}

func mediaBytes(media providerMedia) ([]byte, string, error) {
	value := media.DataURL
	if value == "" {
		value = media.URL
	}
	return provider.DecodeDataURLMedia(value, media.Type)
}
