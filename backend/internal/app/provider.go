package app

// 画布生成任务调度、输入水合与跨能力共享类型/辅助函数。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"
	"yingce/backend/internal/analytics"

	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/provider/text"
)

var sseFrameBoundaryPattern = regexp.MustCompile(`\r?\n\r?\n`)

type (
	canvasGenerationInput = generation.Input
	canvasTextOptions     = generation.TextOptions
	agentToolRequests     = generation.AgentToolRequests
	providerTextMessage   = generation.TextMessage
	providerConfig        = generation.Config
	providerMedia         = generation.Media
	imageResponse         = generation.ImageResponse
)

const providerHTTPTimeout = 5 * time.Minute

const videoPollTimeout = time.Hour

const maxProviderResponseBytes int64 = 64 << 20

func (s *Service) processCanvasGenerationTask(ctx context.Context, userID string, taskProjectID string, taskType string, fallbackPrompt string, rawInput string) (map[string]interface{}, error) {
	return s.GenerationEngine().Execute(ctx, generation.ExecuteRequest{
		UserID:         userID,
		ProjectID:      taskProjectID,
		TaskType:       taskType,
		FallbackPrompt: fallbackPrompt,
		RawInput:       rawInput,
	})
}

type providerMediaHydrationPolicy struct {
	forceBase64       bool
	explicitTransport string
	requireURL        bool
	preferURL         bool
	imageOnly         bool
	maxBytes          int64
}

func providerMediaHydrationPolicyFor(ctx context.Context, input canvasGenerationInput) providerMediaHydrationPolicy {
	policy := generation.MediaHydrationPolicyFor(ctx, input)
	return providerMediaHydrationPolicy{
		forceBase64:       policy.ForceBase64,
		explicitTransport: policy.ExplicitTransport,
		requireURL:        policy.RequireURL,
		preferURL:         policy.PreferURL,
		imageOnly:         policy.ImageOnly,
		maxBytes:          policy.MaxBytes,
	}
}

func providerPrefersMediaURLs(interfaceType string, input canvasGenerationInput) bool {
	return generation.ProviderPrefersMediaURLs(interfaceType, input)
}

func (s *Service) resolveProviderConfig(config providerConfig) (providerConfig, error) {
	headers, err := NormalizeOutboundHeaders(config.Headers)
	if err != nil {
		return providerConfig{}, err
	}
	config.Headers = headers
	if isRunningHubInterface(config.InterfaceType) && strings.TrimSpace(config.BaseURL) == "" {
		config.BaseURL = "https://www.runninghub.cn"
	}
	channelID := strings.TrimSpace(config.ChannelID)
	if channelID == "" {
		channelID = systemChannelIDFromBaseURL(config.BaseURL)
	}
	if channelID == "" {
		if _, err := ValidateOutboundURL(config.BaseURL); err != nil {
			return providerConfig{}, err
		}
		return config, nil
	}
	channel, err := s.SystemChannel(channelID)
	if err != nil {
		return providerConfig{}, errors.New("系统渠道不存在或已停用")
	}
	modelKey := strings.TrimPrefix(strings.TrimSpace(config.ChannelModelKey), "models/")
	requestedModel := strings.TrimPrefix(strings.TrimSpace(config.Model), "models/")
	if modelKey == "" {
		modelKey = requestedModel
	}
	if modelKey == "" {
		modelKey, err = s.defaultProviderChannelModelKey(channel)
		if err != nil {
			return providerConfig{}, err
		}
	}
	if _, err := ValidateOutboundURL(channel.BaseURL); err != nil {
		return providerConfig{}, err
	}
	config.ChannelID = channel.ID
	config.APIFormat = channel.APIFormat
	channelModel, modelErr := s.repo.ChannelModelByKey(channel.ID, modelKey)
	if modelErr != nil {
		// ModelsJSON 只是旧渠道表上的目录缓存。SKU 合并后它不能代表可执行模型，
		// 唯一授权来源必须是已启用的 channel_models 记录。
		return providerConfig{}, errors.New("当前系统渠道未授权该模型")
	}
	if channelModel.Protocol == "" {
		return providerConfig{}, errors.New("当前模型尚未配置请求协议")
	}
	if analytics.NormalizeCapability(channelModel.Capability) == "text" {
		// Admission strips client capabilities; restore the authoritative text
		// contract for both queued tasks and Agent steps before resolving thinking.
		config.CapabilityConfig, err = normalizedChannelModelCapability(channelModel, s.protocolRegistry())
		if err != nil {
			return providerConfig{}, InvalidModelSelection("指定的模型能力配置无效，请联系管理员")
		}
	}
	providerModelKey, err := resolveProviderPriceTierModel(config, channelModel, modelKey, requestedModel)
	if err != nil {
		return providerConfig{}, err
	}
	config.InterfaceType = string(channelModel.Protocol)
	config.APIFormat = channelAPIFormatForProtocol(channel.APIFormat, channelModel.Protocol)
	config.BaseURL = channel.BaseURL
	config.APIKey = channel.APIKey
	config.SecretKey = channel.SecretKey
	config.Headers, err = ParseOutboundHeadersJSON(channel.HeadersJSON)
	if err != nil {
		return providerConfig{}, err
	}
	if err := s.applyProviderMediaTransport(&config, channel, channelModel); err != nil {
		return providerConfig{}, err
	}
	config.ChannelModelKey = modelKey
	config.ProviderModelKey = providerModelKey
	config.Model = kernel.FirstNonEmpty(providerModelKey, channelModel.ProviderModelKey, modelKey)
	return config, nil
}

func channelAPIFormatForProtocol(channelDefault string, protocol model.ChannelInterfaceType) string {
	return generation.ChannelAPIFormatForProtocol(channelDefault, protocol)
}

func providerChannelModelKey(config providerConfig) string {
	return generation.ChannelModelKey(config)
}

func systemChannelIDFromBaseURL(baseURL string) string {
	value := strings.TrimSpace(baseURL)
	lowerValue := strings.ToLower(value)
	for _, marker := range []string{"/api/ai/system/", "/api/"} {
		index := strings.LastIndex(lowerValue, marker)
		if index < 0 {
			continue
		}
		id := strings.Trim(value[index+len(marker):], "/")
		if queryIndex := strings.IndexAny(id, "?#"); queryIndex >= 0 {
			id = id[:queryIndex]
		}
		if slash := strings.Index(id, "/"); slash >= 0 {
			continue
		}
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		switch strings.ToLower(id) {
		case "v1", "v1beta", "v2", "v3", "plan", "ai":
			continue
		default:
			return id
		}
	}
	return ""
}

func openAIImageInputURL(media providerMedia) (string, error) {
	return provider.OpenAIImageInputURL(media)
}

func openAIVideoInputURL(media providerMedia) (string, error) {
	return provider.OpenAIVideoInputURL(media)
}

func firstNonEmptyString(values ...string) string {
	return kernel.FirstNonEmpty(values...)
}

func dataURL(mimeType string, data []byte) string {
	return generation.DataURL(mimeType, data)
}

func stringField(payload map[string]interface{}, key string) string {
	return generation.StringField(payload, key)
}

func withSystemPrompt(config providerConfig, prompt string) string {
	systemPrompt := strings.TrimSpace(config.SystemPrompt)
	if systemPrompt == "" {
		return prompt
	}
	return systemPrompt + "\n\n" + prompt
}

func metadataString(metadata map[string]interface{}, key string) string {
	return strings.TrimSpace(stringField(metadata, key))
}

func (s *Service) defaultProviderChannelModelKey(channel *model.ModelChannel) (string, error) {
	modelKey := ""
	channelModels, listErr := s.repo.ChannelModels(channel.ID, false)
	if listErr != nil {
		return "", listErr
	}
	if len(channelModels) > 0 {
		modelKey = channelModels[0].ModelKey
	} else {
		models := channelModelNames(*channel)
		if len(models) == 0 {
			return "", errors.New("系统渠道未配置可用模型")
		}
		modelKey = models[0]
	}
	return modelKey, nil
}

func (s *Service) applyProviderMediaTransport(config *providerConfig, channel *model.ModelChannel, channelModel *model.ChannelModel) error {
	channelTransport, err := channeladmin.New(s.repo, channeladmin.Deps{}).ChannelMediaTransport(channel.ID)
	if err != nil {
		return err
	}
	modelCapability, err := generation.DecodeModelCapabilityConfig(channelModel.CapabilityConfigJSON)
	if err != nil {
		return err
	}
	var modelTransport *generation.ReferenceMediaTransport
	if modelCapability != nil {
		modelTransport = modelCapability.MediaTransport
	}
	modelTransport, err = generation.NormalizeReferenceMediaTransport(modelTransport)
	if err != nil {
		return err
	}
	config.SetMediaTransport(generation.ResolveReferenceMediaTransport(channelTransport, modelTransport))
	return nil
}

const (
	ThinkingLevelOff     = text.LevelOff
	ThinkingLevelMinimal = text.LevelMinimal
	ThinkingLevelLow     = text.LevelLow
	ThinkingLevelMedium  = text.LevelMedium
	ThinkingLevelHigh    = text.LevelHigh
	ThinkingLevelMax     = text.LevelMax

	// 请求侧的意图值，不是档位：auto = 用模型默认值；deep = 模型支持的最高档（不含 max）。
	ThinkingIntentAuto = text.IntentAuto
	ThinkingIntentDeep = text.IntentDeep

	ThinkingModeNone   = text.ModeNone
	ThinkingModeToggle = text.ModeToggle
	ThinkingModeLevels = text.ModeLevels
	ThinkingModeAlways = text.ModeAlways

	ThinkingSwitchNone         = text.SwitchNone
	ThinkingSwitchOmit         = text.SwitchOmit
	ThinkingSwitchEffortNone   = text.SwitchEffortNone
	ThinkingSwitchEnableFlag   = text.SwitchEnableFlag
	ThinkingSwitchThinkingType = text.SwitchThinkingType
	ThinkingSwitchBudgetZero   = text.SwitchBudgetZero

	ThinkingIntensityNone        = text.IntensityNone
	ThinkingIntensityEffort      = text.IntensityEffort
	ThinkingIntensityBudget      = text.IntensityBudget
	ThinkingIntensityGeminiLevel = text.IntensityGeminiLevel
	ThinkingIntensityModelSuffix = text.IntensityModelSuffix

	// thinkingWireGemini 只用于思考参数写入：Gemini generateContent 的请求和响应仍由插件映射。
	thinkingWireGemini = text.WireGemini
)

// TextThinkingConfig 与内部子结构归属 internal/generation。
type (
	TextThinkingConfig      = text.Config
	ThinkingSwitchConfig    = text.SwitchConfig
	ThinkingIntensityConfig = text.IntensityConfig
)

// textThinkingPlan 是 app 侧沿用的思考计划名。
type textThinkingPlan = text.Plan

// textThinkingPresets 是后台快捷模板的只读快照，规则本体在 text 子包。
var textThinkingPresets = text.Presets()

const (
	textModelImageCompressionMaxInput = text.ImageCompressionMaxInput
	textModelImageMaxEdge             = text.ImageMaxEdge
)

type textModelImage = text.CompressedImage
type canonicalAgentRequest = generation.CanonicalAgentRequest
type providerTextResult = text.TextResult
type streamingTextDeltaParser = text.StreamingTextDeltaParser

var errTextModelImageLimitNeedsPixels = text.ErrImageLimitNeedsPixels
var ErrTextModelImageOversized = text.ErrImageOversized

var (
	readableAgentToolMentions                  = text.ReadableToolMentions
	readableAgentMessages                      = text.ReadableMessages
	expandCanonicalAgentRequest                = text.ExpandCanonicalAgentRequest
	canonicalAgentChatBody                     = text.CanonicalAgentChatBody
	canonicalAgentResponsesBody                = text.CanonicalAgentResponsesBody
	canonicalAgentGeminiBody                   = text.CanonicalAgentGeminiBody
	canonicalAgentToolCalls                    = text.CanonicalAgentToolCalls
	validateCanonicalAgentContent              = text.ValidateCanonicalAgentContent
	normalizeAgentToolChoice                   = text.NormalizeAgentToolChoice
	claudeAgentBody                            = text.ClaudeAgentBody
	isAutoAgentToolChoice                      = text.IsAutoAgentToolChoice
	extractTextPayload                         = text.ExtractTextPayload
	validateTextPayload                        = text.ValidatePayload
	parseTextEventStream                       = text.ParseTextEventStream
	streamContentText                          = text.StreamContentText
	newStreamingTextDeltaParser                = text.NewStreamingTextDeltaParser
	extractResponseText                        = text.ExtractResponseText
	extractChatCompletionText                  = text.ExtractChatCompletionText
	extractResponseReasoning                   = text.ExtractResponseReasoning
	interfaceSlice                             = text.InterfaceSlice
	cloneStringAnyMap                          = text.CloneStringAnyMap
	attachProviderPiUsage                      = text.AttachPiUsage
	providerPiUsageFromManifestUsage           = text.ProjectManifestUsage
	providerPiUsageFromProviderUsage           = text.ProjectProviderUsage
	textModelImageOversizedMessage             = text.ImageOversizedMessage
	textModelImageRejectable                   = text.ImageRejectable
	compressImageForTextModel                  = text.CompressImage
	compressTextModelImageDataURL              = text.CompressImageDataURL
	EnsureChatCompletionStreamUsageRequest     = text.EnsureChatCompletionStreamUsageRequest
	ensureChatCompletionStreamUsage            = text.EnsureChatCompletionStreamUsage
	isThinkingLevel                            = text.IsLevel
	legacyTextThinkingConfig                   = text.LegacyConfig
	effectiveTextThinkingConfig                = text.EffectiveConfig
	textThinkingWire                           = text.ThinkingWire
	thinkingWireForProtocol                    = text.WireForProtocol
	isGeminiGenerateContentPath                = text.IsGeminiGenerateContentPath
	applyTextThinking                          = text.ApplyThinking
	writeTextThinking                          = text.WriteThinking
	intFromAny                                 = text.IntFromAny
	markAgentReasoningWire                     = text.MarkReasoningWire
	canonicalAssistantReasoning                = text.CanonicalAssistantReasoning
	attachCanonicalAgentReasoning              = text.AttachCanonicalAgentReasoning
	claudeToolLoopMissingThinking              = text.ClaudeToolLoopMissingThinking
	providerResultUsage                        = text.ProviderResultUsage
	providerTextTaskResult                     = text.ProviderTextTaskResult
	applyTextOutputLimit                       = text.ApplyTextOutputLimit
	splitDataURL                               = text.SplitDataURL
	validatedTextHistory                       = text.ValidatedTextHistory
	shouldFallbackTextToChat                   = text.ShouldFallbackTextToChat
	cloudAgentOutputTokens                     = text.AgentOutputTokens
	applyAgentOutputLimit                      = text.ApplyAgentOutputLimit
	isAgentParallelToolCallsCompatibilityError = text.IsAgentParallelToolCallsCompatibilityError
	agentStepOutputLimit                       = text.AgentStepOutputLimit
	applyAgentThinking                         = text.ApplyAgentThinking
	isAgentToolChoiceCompatibilityError        = text.IsAgentToolChoiceCompatibilityError
	providerErrorDetail                        = generation.ErrorDetail
	providerErrorWithDetail                    = generation.ErrorWithDetail
	appendProviderErrorDetail                  = generation.AppendErrorDetail
	resultString                               = generation.StringField
)

func providerTextRunner() text.Runner {
	return text.Runner{Host: text.Host{
		PostJSON: postJSON, PostStream: postStreamingBinary,
		ExecuteProtocol: executeProtocolRequest, ExecuteStream: executeProtocolBinaryRequestWithConsumer,
		DeclarativeTask: runDeclarativeProtocolTask, ExecuteCachedAgent: executeDeclarativeAgentWithGeminiCache,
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

func runTextTask(ctx context.Context, input canvasGenerationInput) (map[string]interface{}, error) {
	return providerTextRunner().RunTextTask(ctx, input)
}

func executeProtocolCreateRequest(ctx context.Context, input canvasGenerationInput, spec protocol.RequestSpec) ([]byte, *protocol.Result, error) {
	return providerTextRunner().ExecuteProtocolCreateRequest(ctx, input, spec)
}

func runLegacyTextTask(ctx context.Context, input canvasGenerationInput) (map[string]interface{}, error) {
	return providerTextRunner().RunLegacyTextTask(ctx, input)
}

func runResponsesTextTask(ctx context.Context, input canvasGenerationInput) (map[string]interface{}, error) {
	return providerTextRunner().RunResponsesTextTask(ctx, input)
}

func runChatCompletionsTextTask(ctx context.Context, input canvasGenerationInput) (map[string]interface{}, error) {
	return providerTextRunner().RunChatCompletionsTextTask(ctx, input)
}

func runClaudeTextTask(ctx context.Context, input canvasGenerationInput) (map[string]interface{}, error) {
	return providerTextRunner().RunClaudeTextTask(ctx, input)
}

func claudeTextContent(input canvasGenerationInput) (interface{}, error) {
	return providerTextRunner().ClaudeTextContent(input)
}

func textResponseInput(input canvasGenerationInput) (interface{}, error) {
	return providerTextRunner().TextResponseInput(input)
}

func textResponseContent(input canvasGenerationInput) ([]map[string]interface{}, error) {
	return providerTextRunner().TextResponseContent(input)
}

func textChatContent(input canvasGenerationInput) (interface{}, error) {
	return providerTextRunner().TextChatContent(input)
}

func runAgentToolTask(ctx context.Context, input canvasGenerationInput) (map[string]interface{}, error) {
	return providerTextRunner().RunAgentToolTask(ctx, input)
}

func postAgentRequest(ctx context.Context, input canvasGenerationInput, path string, body map[string]interface{}, protocol string) (map[string]interface{}, error) {
	return providerTextRunner().PostAgentRequest(ctx, input, path, body, protocol)
}

func runDeclarativeAgentTask(ctx context.Context, input canvasGenerationInput, adapter protocol.AgentAdapter) (map[string]interface{}, error) {
	return providerTextRunner().RunDeclarativeAgentTask(ctx, input, adapter)
}

func parseAgentToolPayload(payload map[string]interface{}, protocol string) (map[string]interface{}, error) {
	return providerTextRunner().ParseAgentToolPayload(payload, protocol)
}

func postStreamingAgent(ctx context.Context, config providerConfig, path string, body map[string]interface{}, protocol string, onDelta func(string), onReasoning ...func(string)) (map[string]interface{}, error) {
	return providerTextRunner().PostStreamingAgent(ctx, config, path, body, protocol, onDelta, onReasoning...)
}

func retryAgentToolCompatibility(ctx context.Context, input canvasGenerationInput, path string, body map[string]interface{}, protocol string, result map[string]interface{}, err error) (map[string]interface{}, error) {
	return providerTextRunner().RetryAgentToolCompatibility(ctx, input, path, body, protocol, result, err)
}

func requestTextProvider(ctx context.Context, config providerConfig, path string, body map[string]interface{}, protocol string, stream bool, onDelta func(string)) (providerTextResult, error) {
	return providerTextRunner().RequestTextProvider(ctx, config, path, body, protocol, stream, onDelta)
}

func postStreamingText(ctx context.Context, config providerConfig, path string, body map[string]interface{}, protocol string, onDelta func(string)) (string, error) {
	return providerTextRunner().PostStreamingText(ctx, config, path, body, protocol, onDelta)
}

func postStreamingTextResult(ctx context.Context, config providerConfig, path string, body map[string]interface{}, protocol string, onDelta func(string)) (providerTextResult, error) {
	return providerTextRunner().PostStreamingTextResult(ctx, config, path, body, protocol, onDelta)
}

func providerPiUsageFromBody(body []byte, protocol string) map[string]any {
	return providerTextRunner().ProviderPiUsageFromBody(body, protocol)
}

// Provider snapshots cross domain ports as JSON; protocol and routing remain here.
func (s *Service) ResolveProviderSnapshot(raw json.RawMessage) (json.RawMessage, error) {
	var config providerConfig
	if err := json.Unmarshal(raw, &config); err != nil {
		return nil, err
	}
	resolved, err := s.resolveProviderConfig(config)
	if err != nil {
		return nil, err
	}
	return json.Marshal(resolved)
}
func (s *Service) RunTextJSON(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	var input canvasGenerationInput
	if err := json.Unmarshal(raw, &input); err != nil {
		return nil, err
	}
	result, err := runTextTask(generation.WithProtocolRegistry(ctx, s.protocolRegistry()), input)
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}
func (s *Service) PostProviderForm(ctx context.Context, raw json.RawMessage, path, contentType string, body []byte) (json.RawMessage, error) {
	var config providerConfig
	if err := json.Unmarshal(raw, &config); err != nil {
		return nil, err
	}
	var result json.RawMessage
	if err := postForm(ctx, config, path, contentType, bytes.NewReader(body), &result); err != nil {
		return nil, err
	}
	return result, nil
}

// Main: insert into an EXISTING app host (e.g. service_exports.go).
// Imports: bytes, context, encoding/json, errors, io;
// internal/channeladmin, internal/generation, internal/kernel.
// Port signature: channeladmin.ModelTestPort.RunAdminModelTest(context.Context, channeladmin.ModelTestRequest) error.
// cmd adapter can delegate svc.RunAdminModelTest(ctx, request) without map boundaries.
// Do not substitute Engine.Execute/RunMode: the old probe bypasses task
// preparation and workbench postprocessing. run*Task already uses the same
// svc.GenerationEngine through providerAnalyticsContext when needed.

func (s *Service) RunAdminModelTest(ctx context.Context, req channeladmin.ModelTestRequest) error {
	if s == nil || s.repo == nil {
		return errors.New("未配置模型测试宿主")
	}
	decode := func(raw json.RawMessage, target any) error {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(target); err != nil {
			return err
		}
		var trailing json.RawMessage
		if err := decoder.Decode(&trailing); err != io.EOF {
			if err != nil {
				return err
			}
			return errors.New("模型测试参数包含多余 JSON")
		}
		return nil
	}
	if len(bytes.TrimSpace(req.Input)) == 0 || bytes.Equal(bytes.TrimSpace(req.Input), []byte("null")) {
		return errors.New("模型测试缺少输入")
	}
	var input generation.Input
	if err := decode(req.Input, &input); err != nil {
		return err
	}
	if len(req.ImageCapability) > 0 {
		if err := decode(req.ImageCapability, &input.ImageCapability); err != nil {
			return err
		}
	}
	if len(req.VideoCapability) > 0 {
		if err := decode(req.VideoCapability, &input.VideoCapability); err != nil {
			return err
		}
	}
	if input.Mode != req.Capability || input.Config.ChannelID != req.ChannelID {
		return errors.New("模型测试上下文与输入不一致")
	}
	registry := s.ProtocolRegistry()
	if registry == nil {
		return errors.New("未配置模型测试协议注册表")
	}
	ctx = context.WithValue(ctx, providerAnalyticsKey{}, providerAnalyticsContext{
		Service: s, Billing: s.taskBilling(), UserID: req.UserID, ChannelID: req.ChannelID,
		Capability: req.Capability, Operation: "admin_model_test", Model: req.Model,
		VideoSeconds: req.VideoSeconds, ProxyURL: req.ProxyURL,
	})
	ctx = generation.WithProtocolRegistry(ctx, registry)
	var err error
	switch req.Capability {
	case "text":
		_, err = runTextTask(ctx, input)
	case "image":
		_, err = runImageTask(ctx, input)
	case "video":
		_, err = runVideoTask(ctx, input)
	case "audio":
		_, err = runAudioTask(ctx, input)
	default:
		return kernel.BadAuthRequest("不支持的模型测试能力")
	}
	return err
}
