package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/analytics/recording"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/generation/polling"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/provider/text"
	"yingce/backend/internal/provider/text/geminicache"
	"yingce/backend/internal/provider/transport"
	taskmod "yingce/backend/internal/task"
)

func legacyFixturePostGeminiJSON(ctx context.Context, config legacyFixtureProviderConfig, path string, body interface{}, target interface{}) error {
	data, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("序列化上游请求失败：%w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, legacyFixtureGeminiVeoURL(config.BaseURL, path), bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("x-goog-api-key", config.APIKey)
	req.Header.Set("Content-Type", "application/json")
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return legacyFixtureDoJSON(req, target)
}
func deleteGeminiCachedContent(ctx context.Context, config legacyFixtureProviderConfig, resourceName string) error {
	if err := geminicache.ValidateResourceName(resourceName); err != nil {
		return err
	}
	suffix := strings.TrimPrefix(strings.TrimSpace(resourceName), "cachedContents/")
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, legacyFixtureGeminiVeoURL(config.BaseURL, "/cachedContents/"+suffix), nil)
	if err != nil {
		return err
	}
	req.Header.Set("x-goog-api-key", config.APIKey)
	outbound.ApplyOutboundHeaders(req, config.Headers)
	_, _, err = legacyFixtureDoBinary(req)
	if err == nil {
		return nil
	}
	var httpErr providerHTTPError
	if errors.As(err, &httpErr) && httpErr.StatusCode == http.StatusNotFound {
		return nil
	}
	return err
}
func legacyFixtureGetGeminiJSON(ctx context.Context, config legacyFixtureProviderConfig, path string, target interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, legacyFixtureGeminiVeoURL(config.BaseURL, path), nil)
	if err != nil {
		return err
	}
	req.Header.Set("x-goog-api-key", config.APIKey)
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return legacyFixtureDoJSON(req, target)
}
func legacyFixtureGetGeminiBinary(ctx context.Context, config legacyFixtureProviderConfig, rawURL string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("x-goog-api-key", config.APIKey)
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return legacyFixtureDoBinary(req)
}
func legacyFixtureGeminiVeoURL(baseURL string, path string) string {
	return provider.GeminiURL(baseURL, path)
}
func legacyFixturePostStreamingBinary(ctx context.Context, config legacyFixtureProviderConfig, path string, body interface{}, onChunk func(string, []byte)) ([]byte, string, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, "", fmt.Errorf("序列化上游请求失败：%w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, legacyFixtureApiURL(config.BaseURL, path), bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	applyProviderAuth(req, config)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return legacyFixtureDoBinaryWithConsumer(req, onChunk)
}
func legacyFixturePostJSON(ctx context.Context, config legacyFixtureProviderConfig, path string, body interface{}, target interface{}) error {
	data, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("序列化上游请求失败：%w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, legacyFixtureApiURL(config.BaseURL, path), bytes.NewReader(data))
	if err != nil {
		return err
	}
	applyProviderAuth(req, config)
	req.Header.Set("Content-Type", "application/json")
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return legacyFixtureDoJSON(req, target)
}
func applyProviderAuth(req *http.Request, config legacyFixtureProviderConfig) {
	provider.ApplyAuth(req, config)
}
func legacyFixturePostForm(ctx context.Context, config legacyFixtureProviderConfig, path string, contentType string, body io.Reader, target interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, legacyFixtureApiURL(config.BaseURL, path), body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+config.APIKey)
	req.Header.Set("Content-Type", contentType)
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return legacyFixtureDoJSON(req, target)
}
func legacyFixtureGetJSON(ctx context.Context, config legacyFixtureProviderConfig, path string, target interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, legacyFixtureApiURL(config.BaseURL, path), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+config.APIKey)
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return legacyFixtureDoJSON(req, target)
}
func legacyFixturePostBinary(ctx context.Context, config legacyFixtureProviderConfig, path string, body interface{}) ([]byte, string, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, "", fmt.Errorf("序列化上游请求失败：%w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, legacyFixtureApiURL(config.BaseURL, path), bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+config.APIKey)
	req.Header.Set("Content-Type", "application/json")
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return legacyFixtureDoBinary(req)
}
func legacyFixtureGetBinary(ctx context.Context, config legacyFixtureProviderConfig, path string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, legacyFixtureApiURL(config.BaseURL, path), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+config.APIKey)
	outbound.ApplyOutboundHeaders(req, config.Headers)
	return legacyFixtureDoBinary(req)
}
func legacyFixtureGetExternalBinary(ctx context.Context, rawURL string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	return legacyFixtureDoBinary(req)
}
func getProviderExternalBinary(ctx context.Context, config legacyFixtureProviderConfig, rawURL string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	if sameProviderOrigin(config.BaseURL, rawURL) {
		applyProviderAuth(req, config)
		outbound.ApplyOutboundHeaders(req, config.Headers)
	}
	return legacyFixtureDoBinary(req)
}
func sameProviderOrigin(baseURL string, rawURL string) bool {
	return provider.SameProviderOrigin(baseURL, rawURL)
}
func legacyFixtureDoJSON(req *http.Request, target interface{}) error {
	data, mimeType, err := legacyFixtureDoBinary(req)
	if err != nil {
		return err
	}
	if !strings.Contains(mimeType, "json") && !json.Valid(data) {
		return provider.ResponseDecodeError{Err: fmt.Errorf("接口返回非 JSON 内容：%s", mimeType)}
	}
	if err := json.Unmarshal(data, target); err != nil {
		return provider.ResponseDecodeError{Err: err}
	}
	if payload, ok := target.(*legacyFixtureImageResponse); ok {
		if payload.Error != nil && payload.Error.Message != "" {
			return errors.New(provider.PayloadErrorMessage(payload.Error.Message))
		}
		if payload.Code != nil && *payload.Code != 0 {
			return errors.New(provider.PayloadErrorMessage(payload.Msg))
		}
	}
	if payload, ok := target.(*map[string]interface{}); ok {
		if _, rawMessage, failed := provider.PayloadBusinessFailure(*payload); failed {
			return generation.NewPayloadError(rawMessage, provider.PayloadErrorMessage(rawMessage))
		}
		if errValue, ok := (*payload)["error"].(map[string]interface{}); ok && stringField(errValue, "message") != "" {
			rawMessage := stringField(errValue, "message")
			return generation.NewPayloadError(rawMessage, provider.PayloadErrorMessage(rawMessage))
		}
	}
	return nil
}
func legacyFixtureWriteField(writer *multipart.Writer, key string, value string) {
	_ = writer.WriteField(key, value)
}
func legacyFixtureWriteMediaPart(writer *multipart.Writer, field string, media providerMedia) error {
	raw, mimeType, err := legacyFixtureMediaBytes(media)
	if err != nil {
		return err
	}
	filename := legacyFixtureProviderMediaFilename(media, mimeType)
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
func legacyFixtureProviderMediaFilename(media providerMedia, mimeType string) string {
	return provider.ProviderMediaFilename(media.ID, mimeType)
}
func legacyFixtureMediaBytes(media providerMedia) ([]byte, string, error) {
	value := media.DataURL
	if value == "" {
		value = media.URL
	}
	return provider.DecodeDataURLMedia(value, media.Type)
}

func step16TestTransport() *transport.Client {
	return &transport.Client{Ingestor: assets.NewMediaIngestor("", 0)}
}
func legacyFixtureDoBinary(req *http.Request) ([]byte, string, error) {
	return step16TestTransport().Do(req.Context(), req)
}
func legacyFixtureDoBinaryWithConsumer(req *http.Request, consume func(string, []byte)) ([]byte, string, error) {
	return step16TestTransport().DoWithConsumer(req.Context(), req, consume)
}

var defaultTestGenerationEngine = generation.NewEngine(generation.Deps{Transport: step16TestTransport(), Lifecycle: step16TestLifecycle{}})

func standaloneGenerationEngine() *generation.Engine { return defaultTestGenerationEngine }
func generationEngineForContext(ctx context.Context) *generation.Engine {
	_, effects, _ := generation.ExecutionFromContext(ctx)
	if effects.Engine != nil {
		return effects.Engine
	}
	return defaultTestGenerationEngine
}

// executeCachedAgentForTest mirrors the production cachedLate hook: the request
// body is executed through the engine rather than silently dropped. A nil hook
// panics at the call site, so the fixture must install a real one.
func executeCachedAgentForTest(ctx context.Context, input generation.Input, spec protocol.RequestSpec) ([]byte, error) {
	return generationEngineForContext(ctx).ExecuteProtocolRequest(ctx, input.Config, spec)
}

type step16TestLifecycle struct{}

func (step16TestLifecycle) ResumedProviderRequestID(ctx context.Context) string {
	return generation.ExecutionProviderRequestID(ctx)
}
func (step16TestLifecycle) SubmissionKey(ctx context.Context) string {
	return generation.SubmissionKeyFromContext(ctx)
}
func (step16TestLifecycle) RecordDetachedProviderTask(ctx context.Context, id string, next time.Time) error {
	_, effects, _ := generation.ExecutionFromContext(ctx)
	if effects.Lifecycle != nil {
		return effects.Lifecycle.RecordProviderTask(ctx, id, next)
	}
	return nil
}
func (step16TestLifecycle) RecordTerminalFailure(ctx context.Context, err generation.TerminalError) {
	_, effects, _ := generation.ExecutionFromContext(ctx)
	if effects.Lifecycle != nil {
		effects.Lifecycle.RecordTerminalFailure(ctx, err)
	}
}
func (step16TestLifecycle) RecoverProtocolMedia(ctx context.Context, c generation.Config, mode string, refs []protocol.MediaReference) (map[string]any, bool, error) {
	_, effects, _ := generation.ExecutionFromContext(ctx)
	if effects.RecoverMedia == nil {
		return nil, false, nil
	}
	raw, err := json.Marshal(refs)
	if err != nil {
		return nil, true, err
	}
	raw, ok, err := effects.RecoverMedia(ctx, c, mode, raw)
	if err != nil || !ok || raw == nil {
		return nil, ok, err
	}
	var result map[string]any
	err = logicalmodel.DecodeStateJSON(raw, &result)
	return result, ok, err
}
func (step16TestLifecycle) DefaultVideoPollPolicy() polling.Policy {
	return legacyFixtureDefaultVideoPollPolicy()
}
func resumedProviderRequestID(ctx context.Context) string {
	return generation.ExecutionProviderRequestID(ctx)
}

var withProviderRequestKind = generation.WithExecutionRequestKind
var providerRequestKindFromContext = generation.ExecutionRequestKind

func runVideoTaskWithPolicy(ctx context.Context, input generation.Input, p polling.Policy) (map[string]any, error) {
	runtime := &transport.VideoRuntime{Client: step16TestTransport(), Engine: generationEngineForContext(ctx)}
	raw, err := runtime.RunWithPolicy(ctx, input, p)
	if err != nil {
		return nil, err
	}
	var result map[string]any
	err = logicalmodel.DecodeStateJSON(raw, &result)
	return result, err
}
func runVideoTask(ctx context.Context, input generation.Input) (map[string]any, error) {
	return runVideoTaskWithPolicy(ctx, input, legacyFixtureDefaultVideoPollPolicy())
}
func withProviderAnalytics(ctx context.Context, s *Host, t model.Task) context.Context {
	metadata := generation.ExecutionMetadata{Task: &t, TaskID: t.ID, UserID: t.UserID, TraceID: t.TraceID, RequestID: t.RequestID, BillingOrderID: t.BillingOrderID, Capability: taskmod.CapabilityFromTaskType(t.Type), ProviderRequestID: t.ProviderRequestID}
	var input generation.Input
	if logicalmodel.DecodeStateJSON([]byte(t.InputJSON), &input) == nil {
		metadata.Capability = input.Mode
		metadata.ChannelID = input.Config.ChannelID
		metadata.Model = input.Config.Model
	}
	transportEffects := step16FixtureTransportEffects{s}
	client := step16TestTransport()
	client.Effects = transportEffects
	effects := generation.Effects{Engine: defaultTestGenerationEngine, HTTP: client, Transport: transportEffects}
	if s != nil {
		if s.GenerationEngine() != nil {
			effects.Engine = s.GenerationEngine()
		}
		effects.Lifecycle = step16TestLifecycleEffects{s}
		if s.TaskMediaRuntime != nil {
			effects.RecoverMedia = func(ctx context.Context, c generation.Config, mode string, refs json.RawMessage) (json.RawMessage, bool, error) {
				raw, err := json.Marshal(c)
				if err != nil {
					return nil, true, err
				}
				return s.TaskMediaRuntime.RecoverProtocolMediaRaw(ctx, raw, mode, refs)
			}
		}
	}
	return generation.WithExecution(ctx, metadata, effects)
}

type step16TestLifecycleEffects struct{ s *Host }

func (h step16TestLifecycleEffects) RecordProviderTask(ctx context.Context, id string, next time.Time) error {
	m, _, _ := generation.ExecutionFromContext(ctx)
	if m.TaskID == "" {
		return nil
	}
	return h.s.repo.UpdateTaskProviderState(m.TaskID, id, "accepted", &next)
}
func (h step16TestLifecycleEffects) RecordTerminalFailure(ctx context.Context, failure generation.TerminalError) {
	if h.s == nil || h.s.APICallRecording == nil {
		return
	}
	metadata, _, _ := generation.ExecutionFromContext(ctx)
	_ = h.s.APICallRecording.MarkAPICallRootTerminalFailure(model.ApiCallLog{TaskID: metadata.TaskID, UserID: metadata.UserID, ChannelID: metadata.ChannelID, Capability: metadata.Capability, ProviderRequestID: failure.TaskID}, recording.TerminalFailure{Status: failure.Status, Message: failure.Message})
}
func (h step16TestLifecycleEffects) NotifyPoll(ctx context.Context, event string, cause error) {
	m, _, _ := generation.ExecutionFromContext(ctx)
	message, level := "上游视频查询暂时异常，将继续轮询原任务", "warn"
	if event == string(polling.Recovered) {
		message, level = "上游视频查询已恢复", "info"
	}
	detail := ""
	if cause != nil {
		detail = cause.Error()
	}
	_ = h.s.ProjectLog(m.UserID, m.TaskID, level, message, detail)
}
func legacyFixtureNotifyTaskVideoPollEvent(ctx context.Context, _ string, event polling.Event, err error) {
	_, effects, _ := generation.ExecutionFromContext(ctx)
	if effects.Lifecycle != nil {
		effects.Lifecycle.NotifyPoll(ctx, string(event), err)
	}
}
func legacyFixtureDefaultVideoPollPolicy() polling.Policy {
	return polling.Policy{InitialDelay: polling.DefaultInterval, Interval: polling.DefaultInterval, MaxNotFoundMisses: 3, MaxMalformedResponses: 3, MaxDownloadTries: 3, RetryTransient: true, Sleep: polling.SleepContext, Notify: legacyFixtureNotifyTaskVideoPollEvent, Translate: step16FixturePollError}
}
func legacyFixtureProviderPollingDeadline(ctx context.Context) time.Time {
	if d, ok := ctx.Deadline(); ok {
		return d
	}
	return time.Now().Add(time.Hour)
}
func withoutProviderAnalytics(ctx context.Context) context.Context {
	return generation.WithoutExecutionEffects(ctx)
}
func runDeclarativeProtocolTask(ctx context.Context, input legacyFixtureCanvasGenerationInput) (map[string]interface{}, error) {
	return generationEngineForContext(ctx).RunDeclarative(ctx, input)
}
func runProtocolAdapterTaskWithPolicy(ctx context.Context, input legacyFixtureCanvasGenerationInput, adapter protocol.Adapter, policy videoPollPolicy) (map[string]interface{}, error) {
	return generationEngineForContext(ctx).RunProtocolAdapterTaskWithPolicy(ctx, input, adapter, policy)
}
func prepareProtocolCreateRequest(ctx context.Context, input legacyFixtureCanvasGenerationInput, adapter protocol.Adapter, request *protocol.GenerationRequest) (protocol.RequestSpec, error) {
	return generationEngineForContext(ctx).PrepareProtocolCreateRequest(ctx, input, adapter, request)
}
func queryProtocolAdapterVideoTask(ctx context.Context, input legacyFixtureCanvasGenerationInput, adapter protocol.Adapter, taskID string) (map[string]interface{}, string, error) {
	return generationEngineForContext(ctx).QueryProtocolVideoTask(ctx, input, adapter, taskID)
}
func finishDeclarativeTextCreate(ctx context.Context, input legacyFixtureCanvasGenerationInput, adapter protocol.Adapter, request protocol.GenerationRequest, spec protocol.RequestSpec, policy videoPollPolicy) (map[string]interface{}, error) {
	return generationEngineForContext(ctx).FinishDeclarativeTextCreate(ctx, input, adapter, request, spec, policy)
}
func uploadProtocolMedia(ctx context.Context, input legacyFixtureCanvasGenerationInput, adapter protocol.Adapter, request *protocol.GenerationRequest) error {
	return generationEngineForContext(ctx).UploadProtocolMedia(ctx, input, adapter, request)
}
func executeIdempotentProtocolCreate(ctx context.Context, input legacyFixtureCanvasGenerationInput, spec protocol.RequestSpec, idempotent bool) ([]byte, *protocol.Result, error) {
	return generationEngineForContext(ctx).ExecuteIdempotentProtocolCreate(ctx, input, spec, idempotent)
}
func executeProtocolRequest(ctx context.Context, config legacyFixtureProviderConfig, spec protocol.RequestSpec) ([]byte, error) {
	return generationEngineForContext(ctx).ExecuteProtocolRequest(ctx, config, spec)
}
func executeProtocolBinaryRequest(ctx context.Context, config legacyFixtureProviderConfig, spec protocol.RequestSpec) ([]byte, string, error) {
	return generationEngineForContext(ctx).ExecuteProtocolBinaryRequest(ctx, config, spec)
}
func executeProtocolBinaryRequestWithConsumer(ctx context.Context, config legacyFixtureProviderConfig, spec protocol.RequestSpec, consume func(string, []byte)) ([]byte, string, error) {
	return generationEngineForContext(ctx).ExecuteProtocolBinaryRequestWithConsumer(ctx, config, spec, consume)
}
func protocolRequestBody(ctx context.Context, config legacyFixtureProviderConfig, spec protocol.RequestSpec) (io.Reader, string, error) {
	return generationEngineForContext(ctx).ProtocolRequestBody(ctx, config, spec)
}
func finishProtocolResult(ctx context.Context, config legacyFixtureProviderConfig, mode string, taskID string, result *protocol.Result, pollPolicy videoPollPolicy) (map[string]interface{}, error) {
	return generationEngineForContext(ctx).FinishProtocolResult(ctx, config, mode, taskID, result, pollPolicy)
}
func finishProtocolAdapterResult(ctx context.Context, input legacyFixtureCanvasGenerationInput, adapter protocol.Adapter, request protocol.GenerationRequest, taskID string, result *protocol.Result, pollPolicy videoPollPolicy) (map[string]interface{}, error) {
	return generationEngineForContext(ctx).FinishProtocolAdapterResult(ctx, input, adapter, request, taskID, result, pollPolicy)
}
func protocolMediaBytes(ctx context.Context, config legacyFixtureProviderConfig, reference protocol.MediaReference) ([]byte, string, error) {
	return generationEngineForContext(ctx).ProtocolMediaBytes(ctx, config, reference)
}
func protocolMediaBytesOnce(ctx context.Context, config legacyFixtureProviderConfig, reference protocol.MediaReference) ([]byte, string, error) {
	return generationEngineForContext(ctx).ProtocolMediaBytesOnce(ctx, config, reference)
}
func providerTextRunner() text.Runner {
	return text.Runner{Host: text.Host{
		PostJSON: legacyFixturePostJSON, PostStream: legacyFixturePostStreamingBinary,
		ExecuteProtocol: executeProtocolRequest, ExecuteStream: executeProtocolBinaryRequestWithConsumer,
		DeclarativeTask: runDeclarativeProtocolTask, ExecuteCachedAgent: executeCachedAgentForTest,
		ImageInputURL: openAIImageInputURL, VideoInputURL: openAIVideoInputURL,
		ResponsePayloads: analytics.ProviderResponsePayloads,
		ApplyStrictTools: applyAgentStrictTools, StripStrictTools: stripAgentStrictTools,
		StrictToolsCompatibilityError: isAgentStrictToolsCompatibilityError,
		RememberStrictToolsRejected:   cloudAgentRememberStrictToolsRejected,
		StopReasons: text.StopReasonHooks{
			ApplyStopReason: cloudAgentApplyStopReason, ApplyStopFacts: cloudAgentApplyStopFacts,
			ResponsesStopReason: cloudAgentResponsesStopReason, ResponsesStatusFailed: cloudAgentResponsesStatusFailed,
		},
	}}
}
func runTextTask(ctx context.Context, input legacyFixtureCanvasGenerationInput) (map[string]interface{}, error) {
	return providerTextRunner().RunTextTask(ctx, input)
}
func executeProtocolCreateRequest(ctx context.Context, input legacyFixtureCanvasGenerationInput, spec protocol.RequestSpec) ([]byte, *protocol.Result, error) {
	return providerTextRunner().ExecuteProtocolCreateRequest(ctx, input, spec)
}
func runLegacyTextTask(ctx context.Context, input legacyFixtureCanvasGenerationInput) (map[string]interface{}, error) {
	return providerTextRunner().RunLegacyTextTask(ctx, input)
}
func runResponsesTextTask(ctx context.Context, input legacyFixtureCanvasGenerationInput) (map[string]interface{}, error) {
	return providerTextRunner().RunResponsesTextTask(ctx, input)
}
func runChatCompletionsTextTask(ctx context.Context, input legacyFixtureCanvasGenerationInput) (map[string]interface{}, error) {
	return providerTextRunner().RunChatCompletionsTextTask(ctx, input)
}
func runClaudeTextTask(ctx context.Context, input legacyFixtureCanvasGenerationInput) (map[string]interface{}, error) {
	return providerTextRunner().RunClaudeTextTask(ctx, input)
}
func claudeTextContent(input legacyFixtureCanvasGenerationInput) (interface{}, error) {
	return providerTextRunner().ClaudeTextContent(input)
}
func textResponseInput(input legacyFixtureCanvasGenerationInput) (interface{}, error) {
	return providerTextRunner().TextResponseInput(input)
}
func textResponseContent(input legacyFixtureCanvasGenerationInput) ([]map[string]interface{}, error) {
	return providerTextRunner().TextResponseContent(input)
}
func textChatContent(input legacyFixtureCanvasGenerationInput) (interface{}, error) {
	return providerTextRunner().TextChatContent(input)
}
func runAgentToolTask(ctx context.Context, input legacyFixtureCanvasGenerationInput) (map[string]interface{}, error) {
	return providerTextRunner().RunAgentToolTask(ctx, input)
}
func postAgentRequest(ctx context.Context, input legacyFixtureCanvasGenerationInput, path string, body map[string]interface{}, protocol string) (map[string]interface{}, error) {
	return providerTextRunner().PostAgentRequest(ctx, input, path, body, protocol)
}
func runDeclarativeAgentTask(ctx context.Context, input legacyFixtureCanvasGenerationInput, adapter protocol.AgentAdapter) (map[string]interface{}, error) {
	return providerTextRunner().RunDeclarativeAgentTask(ctx, input, adapter)
}
func parseAgentToolPayload(payload map[string]interface{}, protocol string) (map[string]interface{}, error) {
	return providerTextRunner().ParseAgentToolPayload(payload, protocol)
}
func postStreamingAgent(ctx context.Context, config legacyFixtureProviderConfig, path string, body map[string]interface{}, protocol string, onDelta func(string), onReasoning ...func(string)) (map[string]interface{}, error) {
	return providerTextRunner().PostStreamingAgent(ctx, config, path, body, protocol, onDelta, onReasoning...)
}
func retryAgentToolCompatibility(ctx context.Context, input legacyFixtureCanvasGenerationInput, path string, body map[string]interface{}, protocol string, result map[string]interface{}, err error) (map[string]interface{}, error) {
	return providerTextRunner().RetryAgentToolCompatibility(ctx, input, path, body, protocol, result, err)
}
func requestTextProvider(ctx context.Context, config legacyFixtureProviderConfig, path string, body map[string]interface{}, protocol string, stream bool, onDelta func(string)) (providerTextResult, error) {
	return providerTextRunner().RequestTextProvider(ctx, config, path, body, protocol, stream, onDelta)
}
func postStreamingText(ctx context.Context, config legacyFixtureProviderConfig, path string, body map[string]interface{}, protocol string, onDelta func(string)) (string, error) {
	return providerTextRunner().PostStreamingText(ctx, config, path, body, protocol, onDelta)
}
func postStreamingTextResult(ctx context.Context, config legacyFixtureProviderConfig, path string, body map[string]interface{}, protocol string, onDelta func(string)) (providerTextResult, error) {
	return providerTextRunner().PostStreamingTextResult(ctx, config, path, body, protocol, onDelta)
}
func providerPiUsageFromBody(body []byte, protocol string) map[string]any {
	return providerTextRunner().ProviderPiUsageFromBody(body, protocol)
}
