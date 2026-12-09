// 声明式协议插件宿主与接口类型校验：核心执行引擎已迁至 internal/generation。

package app

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"
	"yingce/backend/internal/generation/polling"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/provider/legacymedia"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/protocol"
)

func runDeclarativeProtocolTask(ctx context.Context, input canvasGenerationInput) (map[string]interface{}, error) {
	return generationEngineForContext(ctx).RunDeclarative(ctx, input)
}

func runProtocolAdapterTask(ctx context.Context, input canvasGenerationInput, adapter protocol.Adapter) (map[string]interface{}, error) {
	return runProtocolAdapterTaskWithPolicy(ctx, input, adapter, declarativeProtocolPollPolicy(input.Mode))
}

func declarativeProtocolPollPolicy(mode string) videoPollPolicy {
	return standaloneGenerationEngine().DeclarativePollPolicy(context.Background(), mode, asyncPollTransientRetries())
}

const asyncPollTransientRetriesEnv = "CANVAS_ASYNC_POLL_TRANSIENT_RETRIES"

func asyncPollTransientRetries() int {
	return generation.AsyncPollTransientRetries()
}

func runProtocolAdapterTaskWithPolicy(ctx context.Context, input canvasGenerationInput, adapter protocol.Adapter, policy videoPollPolicy) (map[string]interface{}, error) {
	return generationEngineForContext(ctx).RunProtocolAdapterTaskWithPolicy(ctx, input, adapter, policy)
}

func prepareProtocolCreateRequest(ctx context.Context, input canvasGenerationInput, adapter protocol.Adapter, request *protocol.GenerationRequest) (protocol.RequestSpec, error) {
	return generationEngineForContext(ctx).PrepareProtocolCreateRequest(ctx, input, adapter, request)
}

func parseProtocolCreateResult(ctx context.Context, adapter protocol.Adapter, request protocol.GenerationRequest, body []byte, streamedResult *protocol.Result) (protocol.CreateResult, error) {
	return generation.ParseProtocolCreateResult(ctx, adapter, request, body, streamedResult)
}

func extractProviderTaskID(body []byte) (string, error) {
	return generation.ExtractProviderTaskID(body)
}

func queryProtocolAdapterVideoTask(ctx context.Context, input canvasGenerationInput, adapter protocol.Adapter, taskID string) (map[string]interface{}, string, error) {
	return generationEngineForContext(ctx).QueryProtocolVideoTask(ctx, input, adapter, taskID)
}

func validateGenerationInterface(mode string, interfaceType string) error {
	return generation.ValidateInterfaceStandalone(mode, interfaceType)
}

func (s *Service) validateGenerationInterface(mode string, interfaceType string) error {
	return s.GenerationEngine().ValidateInterface(mode, interfaceType)
}

func validateGenerationInterfaceWithRegistry(registry *protocol.Registry, mode string, interfaceType string) error {
	return generation.ValidateInterfaceWithRegistry(registry, mode, interfaceType)
}

func finishDeclarativeTextCreate(ctx context.Context, input canvasGenerationInput, adapter protocol.Adapter, request protocol.GenerationRequest, spec protocol.RequestSpec, policy videoPollPolicy) (map[string]interface{}, error) {
	return generationEngineForContext(ctx).FinishDeclarativeTextCreate(ctx, input, adapter, request, spec, policy)
}

func runAudioTask(ctx context.Context, input canvasGenerationInput) (map[string]interface{}, error) {
	return legacyMediaRuntime().RunAudioTask(ctx, input)
}

func runAsyncAudioTask(ctx context.Context, input canvasGenerationInput, body map[string]interface{}, format string) (map[string]interface{}, error) {
	return legacyMediaRuntime().RunAsyncAudioTask(ctx, input, body, format)
}

var asyncAudioPayload = legacymedia.AsyncAudioPayload

var asyncAudioSucceeded = legacymedia.AsyncAudioSucceeded

func asyncAudioResult(ctx context.Context, config providerConfig, id string, state map[string]interface{}, format string) (map[string]interface{}, error) {
	return legacyMediaRuntime().AsyncAudioResult(ctx, config, id, state, format)
}

var asyncAudioResultURL = legacymedia.AsyncAudioResultURL

var asyncAudioErrorMessage = legacymedia.AsyncAudioErrorMessage

var decodeProviderDataURL = generation.DecodeDataURL

var validateGeneratedAudio = legacymedia.ValidateGeneratedAudio

var audioSignatureMatches = legacymedia.AudioSignatureMatches

var audioFormatMimeType = legacymedia.AudioFormatMimeType

const (
	contentModerationErrorCode    = provider.ContentModerationErrorCode
	contentModerationRetryMessage = provider.ContentModerationRetryMessage
)

func providerFailureDetails(payload map[string]any) (string, string) {
	return provider.FailureDetails(payload)
}

func providerResponseBusinessFailure(responseBody []byte) (string, string, bool) {
	return provider.ResponseBusinessFailure(responseBody)
}

func providerPayloadBusinessFailure(payload map[string]any) (string, string, bool) {
	return provider.PayloadBusinessFailure(payload)
}

func normalizedProviderErrorCode(value any) string {
	return provider.NormalizedErrorCode(value)
}

func isContentModerationFailure(value string) bool {
	return provider.IsContentModerationFailure(value)
}

func runImageTask(ctx context.Context, input canvasGenerationInput) (map[string]interface{}, error) {
	return legacyMediaRuntime().RunImageTask(ctx, input)
}

var validateOpenAIImageInput = legacymedia.ValidateOpenAIImageInput

func runGeminiImageTask(ctx context.Context, input canvasGenerationInput) (map[string]interface{}, error) {
	return legacyMediaRuntime().RunGeminiImageTask(ctx, input)
}

var geminiImageConfigFor = legacymedia.GeminiImageConfigFor

var geminiImageBytes = legacymedia.GeminiImageBytes

var geminiImageReferences = legacymedia.GeminiImageReferences

func runGrokImageTask(ctx context.Context, input canvasGenerationInput) (map[string]interface{}, error) {
	return legacyMediaRuntime().RunGrokImageTask(ctx, input)
}

var grokImageRequestBody = legacymedia.GrokImageRequestBody

var grokImageResponseFormat = generation.GrokImageResponseFormat

var normalizeGrokImageResolution = legacymedia.NormalizeGrokImageResolution

var normalizeGrokImageAspectRatio = legacymedia.NormalizeGrokImageAspectRatio

var grokImageInputURL = legacymedia.GrokImageInputURL

const (
	volcengineArkImageMinPixels = 3686400
	volcengineArkImageMaxPixels = 4624220
)

func runVolcengineArkImageTask(ctx context.Context, input canvasGenerationInput) (map[string]interface{}, error) {
	return legacyMediaRuntime().RunVolcengineArkImageTask(ctx, input)
}

var volcengineArkImageBody = legacymedia.VolcengineArkImageBody

var normalizeVolcengineArkImageSize = legacymedia.NormalizeVolcengineArkImageSize

func imageDataURLs(ctx context.Context, config providerConfig, payload imageResponse) (map[string]interface{}, error) {
	return legacyMediaRuntime().ImageDataURLs(ctx, config, payload)
}

var imageURLReference = legacymedia.ImageURLReference

const (
	jiMengSubmitAction = "CVSync2AsyncSubmitTask"
	jiMengResultAction = "CVSync2AsyncGetResult"
	jiMengAPIVersion   = "2022-08-31"
)

type jiMengResponse = legacymedia.JiMengResponse

var isVolcengineJiMengProtocol = legacymedia.IsVolcengineJiMengProtocol

func runVolcengineJiMengImageTask(ctx context.Context, input canvasGenerationInput) (map[string]interface{}, error) {
	return legacyMediaRuntime().RunVolcengineJiMengImageTask(ctx, input)
}

func submitJiMengTask(ctx context.Context, config providerConfig, body map[string]interface{}) (string, error) {
	return legacyMediaRuntime().SubmitJiMengTask(ctx, config, body)
}

func pollJiMengTask(ctx context.Context, config providerConfig, taskID string, reqJSON string) (jiMengResponse, error) {
	return legacyMediaRuntime().PollJiMengTask(ctx, config, taskID, reqJSON)
}

func postJiMengJSON(ctx context.Context, config providerConfig, action string, body interface{}, target interface{}) error {
	return legacyMediaRuntime().PostJiMengJSON(ctx, config, action, body, target)
}

var validateJiMengResponse = legacymedia.ValidateJiMengResponse

func jiMengImageDataURLs(ctx context.Context, payload jiMengResponse) ([]string, error) {
	return legacyMediaRuntime().JiMengImageDataURLs(ctx, payload)
}

var jiMengImageDimensions = legacymedia.JiMengImageDimensions

const (
	detachedProviderTaskMaxAge = generation.DetachedProviderTaskMaxAge
	detachedProviderPollDelay  = generation.DetachedProviderPollDelay
	idempotentCreateAttempts   = generation.IdempotentCreateMaxAttempts
)

func protocolDetachedPolling(adapter protocol.Adapter, mode string) bool {
	return generation.ProtocolDetachedPolling(adapter, mode)
}

func uploadProtocolMedia(ctx context.Context, input canvasGenerationInput, adapter protocol.Adapter, request *protocol.GenerationRequest) error {
	return generationEngineForContext(ctx).UploadProtocolMedia(ctx, input, adapter, request)
}

func executeIdempotentProtocolCreate(ctx context.Context, input canvasGenerationInput, spec protocol.RequestSpec, idempotent bool) ([]byte, *protocol.Result, error) {
	return generationEngineForContext(ctx).ExecuteIdempotentProtocolCreate(ctx, input, spec, idempotent)
}

func recordProtocolProviderTask(ctx context.Context, providerTaskID string) error {
	metadata, ok := ctx.Value(providerAnalyticsKey{}).(providerAnalyticsContext)
	if !ok || metadata.Service == nil || metadata.TaskID == "" || strings.TrimSpace(providerTaskID) == "" {
		return nil
	}
	next := time.Now().Add(detachedProviderPollDelay)
	return metadata.Service.recordWorkflowProviderRequest(ctx, providerTaskID, "accepted", &next)
}

func detachedProtocolPending(taskID string, stage string, queueAhead int) error {
	return generation.DetachedProtocolPending(taskID, stage, queueAhead)
}

func detachedPollDelay(queueAhead int) time.Duration {
	return generation.DetachedPollDelay(queueAhead)
}

func applyProtocolAuth(req *http.Request, config providerConfig, auth protocol.ManifestAuth) error {
	return generation.ApplyProtocolAuth(req, config, auth)
}

func protocolCredentialField(config providerConfig, field string) string {
	return generation.ProtocolCredentialField(config, field)
}

func protocolAuthUsesSecretKey(auth protocol.ManifestAuth) bool {
	return generation.ProtocolAuthUsesSecretKey(auth)
}

func protocolRequestURL(baseURL string, spec protocol.RequestSpec) (string, error) {
	return generation.ProtocolRequestURL(baseURL, spec)
}

func protocolRequestFromInput(input canvasGenerationInput) protocol.GenerationRequest {
	return generation.ProtocolRequestFromInput(input)
}

func protocolImageReferences(input canvasGenerationInput) []protocol.MediaReference {
	return generation.ProtocolImageReferences(input)
}

func protocolMediaReferences(values []providerMedia, kind string) []protocol.MediaReference {
	return generation.ProtocolMediaReferences(values, kind)
}

func executeProtocolRequest(ctx context.Context, config providerConfig, spec protocol.RequestSpec) ([]byte, error) {
	return generationEngineForContext(ctx).ExecuteProtocolRequest(ctx, config, spec)
}

func executeProtocolBinaryRequest(ctx context.Context, config providerConfig, spec protocol.RequestSpec) ([]byte, string, error) {
	return generationEngineForContext(ctx).ExecuteProtocolBinaryRequest(ctx, config, spec)
}

func executeProtocolBinaryRequestWithConsumer(ctx context.Context, config providerConfig, spec protocol.RequestSpec, consume func(string, []byte)) ([]byte, string, error) {
	return generationEngineForContext(ctx).ExecuteProtocolBinaryRequestWithConsumer(ctx, config, spec, consume)
}

func protocolRequestBody(ctx context.Context, config providerConfig, spec protocol.RequestSpec) (io.Reader, string, error) {
	return generationEngineForContext(ctx).ProtocolRequestBody(ctx, config, spec)
}

func protocolBodyObject(value any) map[string]any {
	result, _ := value.(map[string]any)
	return result
}

func appendProtocolQuery(rawURL string, values map[string][]string) (string, error) {
	return protocol.AppendQuery(rawURL, values)
}

func finishProtocolResult(ctx context.Context, config providerConfig, mode string, taskID string, result *protocol.Result, pollPolicy videoPollPolicy) (map[string]interface{}, error) {
	return generationEngineForContext(ctx).FinishProtocolResult(ctx, config, mode, taskID, result, pollPolicy)
}

func finishProtocolAdapterResult(ctx context.Context, input canvasGenerationInput, adapter protocol.Adapter, request protocol.GenerationRequest, taskID string, result *protocol.Result, pollPolicy videoPollPolicy) (map[string]interface{}, error) {
	return generationEngineForContext(ctx).FinishProtocolAdapterResult(ctx, input, adapter, request, taskID, result, pollPolicy)
}

var errProtocolResultNotReady = generation.ErrProtocolResultNotReady

const (
	protocolLateResultGrace    = protocol.LateResultGrace
	protocolLateResultMaxPolls = protocol.LateResultMaxPolls
	protocolLateResultStage    = protocol.LateResultStage
)

type protocolLateResultWait struct {
	protocol.LateResultWait
}

func (w *protocolLateResultWait) keepWaiting(now time.Time) bool {
	return w.LateResultWait.KeepWaiting(now)
}

func protocolResultReady(mode string, result *protocol.Result, adapter protocol.Adapter) bool {
	return protocol.ResultReady(mode, result, adapter)
}

func protocolMediaBytes(ctx context.Context, config providerConfig, reference protocol.MediaReference) ([]byte, string, error) {
	return generationEngineForContext(ctx).ProtocolMediaBytes(ctx, config, reference)
}

func protocolMediaBytesOnce(ctx context.Context, config providerConfig, reference protocol.MediaReference) ([]byte, string, error) {
	return generationEngineForContext(ctx).ProtocolMediaBytesOnce(ctx, config, reference)
}

func retryableProtocolMediaDownload(err error) bool {
	return protocol.RetryableMediaDownload(err)
}

type providerTaskTerminalError = generation.TerminalError

func protocolTaskFailure(ctx context.Context, status protocol.Status, message, taskID string) error {
	message = strings.TrimSpace(message)
	if message == "" {
		message = "上游返回失败状态"
	}
	failure := providerTaskTerminalError{TaskID: taskID, Status: status, Message: message}
	recordProviderTaskTerminalFailure(ctx, failure)
	return failure
}

func resolveProtocolResultMediaURLs(baseURL string, spec protocol.RequestSpec, result *protocol.Result) error {
	manifestURL, parseErr := protocolRequestURL(baseURL, spec)
	if parseErr != nil {
		return parseErr
	}
	return protocol.ResolveResultMediaURLs(manifestURL, result)
}

func requestAsMap(value interface{}) (map[string]interface{}, error) {
	return provider.RequestAsMap(value)
}

type (
	seedanceVideosRequest       = provider.SeedanceVideosRequest
	grokImageRequest            = provider.GrokImageRequest
	grokImageInput              = provider.GrokImageInput
	geminiImageRequest          = provider.GeminiImageRequest
	geminiImageContent          = provider.GeminiImageContent
	geminiImageContentPart      = provider.GeminiImageContentPart
	geminiImageInlineData       = provider.GeminiImageInlineData
	geminiImageGenerationConfig = provider.GeminiImageGenerationConfig
	geminiImageConfig           = provider.GeminiImageConfig
	seedanceAgentPlanRequest    = provider.SeedanceAgentPlanRequest
)

var isPublicMediaURL = provider.IsPublicMediaURL

var isSeedanceVideoConfig = provider.IsSeedanceVideoConfig

var isGrokVideoConfig = provider.IsGrokVideoConfig

var isArkPlanVideoConfig = provider.IsArkPlanVideoConfig

var normalizeImageQuality = provider.NormalizeImageQuality

var imageParameterSupported = generation.ImageParameterSupported

var configuredImageResponseFormat = generation.ConfiguredImageResponseFormat

var imageQualitySupported = legacymedia.ImageQualitySupported

var imageTransparentBackgroundSupported = legacymedia.ImageTransparentBackgroundSupported

var imageSizeParameter = legacymedia.ImageSizeParameter

var imageSizeParameterWithTier = legacymedia.ImageSizeParameterWithTier

var normalizeImageAspectRatio = generation.NormalizeImageAspectRatio

var imageDimensionGCD = legacymedia.ImageDimensionGCD

var normalizePixelSize = generation.NormalizePixelSize

var normalizeVideoSize = legacymedia.NormalizeVideoSize

var normalizeVideoResolution = generation.NormalizeVideoResolution

var videoResolutionNameRequest = generation.VideoResolutionNameRequest

var isAutomaticVideoResolution = legacymedia.IsAutomaticVideoResolution

var normalizeSeedanceDuration = legacymedia.NormalizeSeedanceDuration

var normalizeSeedanceVideosDuration = legacymedia.NormalizeSeedanceVideosDuration

var normalizeSeedanceRatio = legacymedia.NormalizeSeedanceRatio

var normalizeSeedanceVideosRatio = legacymedia.NormalizeSeedanceVideosRatio

var normalizeSeedanceResolution = legacymedia.NormalizeSeedanceResolution

var parseBool = generation.ParseBool

var parseFloat = legacymedia.ParseFloat

var sleepContext = polling.SleepContext
