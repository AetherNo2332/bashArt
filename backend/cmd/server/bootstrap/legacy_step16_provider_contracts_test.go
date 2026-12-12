package bootstrap

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"time"
	"yingce/backend/internal/channeladmin"
	ecommerceapp "yingce/backend/internal/ecommercecatalog/application"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/generation/polling"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/provider/legacymedia"
	"yingce/backend/internal/provider/text"
	"yingce/backend/internal/provider/transport"
)

type legacyFixtureCanvasGenerationInput = generation.Input
type canvasTextOptions = generation.TextOptions
type agentToolRequests = generation.AgentToolRequests
type providerTextResult = text.TextResult
type legacyFixtureProviderConfig = generation.Config
type legacyFixtureImageResponse = generation.ImageResponse

const ThinkingLevelOff = text.LevelOff
const ThinkingLevelHigh = text.LevelHigh
const ThinkingIntentDeep = text.IntentDeep
const ThinkingModeNone = text.ModeNone
const ThinkingModeToggle = text.ModeToggle
const ThinkingModeLevels = text.ModeLevels
const ThinkingModeAlways = text.ModeAlways
const ThinkingSwitchEnableFlag = text.SwitchEnableFlag
const ThinkingIntensityBudget = text.IntensityBudget
const thinkingWireGemini = text.WireGemini

type TextThinkingConfig = text.Config
type ThinkingSwitchConfig = text.SwitchConfig
type ThinkingIntensityConfig = text.IntensityConfig
type textThinkingPlan = text.Plan

var textThinkingPresets = text.Presets()

const textModelImageMaxEdge = text.ImageMaxEdge

var errTextModelImageLimitNeedsPixels = text.ErrImageLimitNeedsPixels
var expandCanonicalAgentRequest = text.ExpandCanonicalAgentRequest
var canonicalAgentChatBody = text.CanonicalAgentChatBody
var canonicalAgentResponsesBody = text.CanonicalAgentResponsesBody
var canonicalAgentGeminiBody = text.CanonicalAgentGeminiBody
var canonicalAgentToolCalls = text.CanonicalAgentToolCalls
var validateCanonicalAgentContent = text.ValidateCanonicalAgentContent
var normalizeAgentToolChoice = text.NormalizeAgentToolChoice
var claudeAgentBody = text.ClaudeAgentBody
var parseTextEventStream = text.ParseTextEventStream
var interfaceSlice = text.InterfaceSlice
var compressImageForTextModel = text.CompressImage
var EnsureChatCompletionStreamUsageRequest = text.EnsureChatCompletionStreamUsageRequest
var StreamUsageOptionRejectedResponse = text.StreamUsageOptionRejectedResponse
var legacyTextThinkingConfig = text.LegacyConfig
var applyTextThinking = text.ApplyThinking
var writeTextThinking = text.WriteThinking
var normalizeTextThinkingConfig = text.NormalizeThinkingConfig
var resolveThinkingLevel = text.ResolveThinkingLevel
var ValidateThinkingLevelRequest = text.ValidateThinkingLevelRequest
var intFromAny = text.IntFromAny
var canonicalAssistantReasoning = text.CanonicalAssistantReasoning
var claudeToolLoopMissingThinking = text.ClaudeToolLoopMissingThinking
var shouldFallbackTextToChat = text.ShouldFallbackTextToChat
var applyAgentThinking = text.ApplyAgentThinking
var providerErrorDetail = generation.ErrorDetail
var providerErrorWithDetail = generation.ErrorWithDetail
var truncateRunes = kernel.TruncateRunes

func mustJSON(value any) string {
	data, _ := json.Marshal(value)
	return string(data)
}

type providerStatePendingError = provider.StatePendingError

const defaultVideoPollInterval = polling.DefaultInterval
const maxProviderResponseBytes = transport.MaxResponseBytes

type videoPollPolicy = polling.Policy

const videoPollEventRetrying = polling.Retrying
const videoPollEventRecovered = polling.Recovered
const asyncPollTransientRetriesEnv = "CANVAS_ASYNC_POLL_TRANSIENT_RETRIES"

var decodeProviderDataURL = generation.DecodeDataURL

const contentModerationErrorCode = provider.ContentModerationErrorCode

var validateOpenAIImageInput = legacymedia.ValidateOpenAIImageInput
var geminiImageConfigFor = legacymedia.GeminiImageConfigFor
var grokImageRequestBody = legacymedia.GrokImageRequestBody
var normalizeGrokImageResolution = legacymedia.NormalizeGrokImageResolution
var normalizeGrokImageAspectRatio = legacymedia.NormalizeGrokImageAspectRatio

const volcengineArkImageMinPixels = 3686400
const volcengineArkImageMaxPixels = 4624220

var volcengineArkImageBody = legacymedia.VolcengineArkImageBody

const jiMengSubmitAction = "CVSync2AsyncSubmitTask"
const jiMengResultAction = "CVSync2AsyncGetResult"
const detachedProviderTaskMaxAge = generation.DetachedProviderTaskMaxAge
const protocolLateResultMaxPolls = protocol.LateResultMaxPolls

type providerTaskTerminalError = generation.TerminalError
type grokImageRequest = provider.GrokImageRequest

var isSeedanceVideoConfig = provider.IsSeedanceVideoConfig
var isArkPlanVideoConfig = provider.IsArkPlanVideoConfig
var imageSizeParameterWithTier = legacymedia.ImageSizeParameterWithTier
var normalizePixelSize = generation.NormalizePixelSize
var applyAutoDLVideoScreenSpec = generation.ApplyAutoDLVideoScreenSpec
var splitCreationDataURL = generation.SplitResourceImageDataURL

type legacyFixtureEcommerceDraft = ecommerceapp.EcommerceDraft

func dataURL(mimeType string, data []byte) string {
	return generation.DataURL(mimeType, data)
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
func isProviderTaskNotReadyError(httpErr providerHTTPError) bool {
	return polling.TaskNotReady(httpErr.StatusCode, httpErr.Body)
}
func providerConnectionError(err error) error {
	return provider.ConnectionError(err)
}
func providerRequestIsBillable(method, requestKind string) bool {
	return provider.RequestIsBillable(method, requestKind)
}
func ChannelAPIURL(baseURL string, path string) string {
	return provider.APIURL(baseURL, path)
}
func ChannelAPIURLForProtocol(baseURL string, path string, interfaceType model.ChannelInterfaceType) string {
	return provider.APIURLForProtocol(baseURL, path, interfaceType)
}
func extractProviderTaskID(body []byte) (string, error) {
	return generation.ExtractProviderTaskID(body)
}
func providerFailureDetails(payload map[string]any) (string, string) {
	return provider.FailureDetails(payload)
}
func providerResponseBusinessFailure(responseBody []byte) (string, string, bool) {
	return provider.ResponseBusinessFailure(responseBody)
}
func providerPayloadBusinessFailure(payload map[string]any) (string, string, bool) {
	return provider.PayloadBusinessFailure(payload)
}
func isContentModerationFailure(value string) bool {
	return provider.IsContentModerationFailure(value)
}
func protocolRequestURL(baseURL string, spec protocol.RequestSpec) (string, error) {
	return generation.ProtocolRequestURL(baseURL, spec)
}
func protocolRequestFromInput(input legacyFixtureCanvasGenerationInput) protocol.GenerationRequest {
	return generation.ProtocolRequestFromInput(input)
}
func providerProgressFromResponse(responseBody []byte) (int, bool) {
	return provider.ProgressFromResponse(responseBody)
}

// Test adapters preserve old private call sites and delegate to extracted owners.
type providerMediaHydrationPolicy struct {
	forceBase64                      bool
	explicitTransport                string
	requireURL, preferURL, imageOnly bool
	maxBytes                         int64
}

func (p providerMediaHydrationPolicy) domain() generation.MediaHydrationPolicy {
	return generation.MediaHydrationPolicy{ForceBase64: p.forceBase64, ExplicitTransport: p.explicitTransport, RequireURL: p.requireURL, PreferURL: p.preferURL, ImageOnly: p.imageOnly, MaxBytes: p.maxBytes}
}
func providerMediaHydrationPolicyFor(ctx context.Context, input generation.Input) providerMediaHydrationPolicy {
	p := generation.MediaHydrationPolicyFor(ctx, input)
	return providerMediaHydrationPolicy{p.ForceBase64, p.ExplicitTransport, p.RequireURL, p.PreferURL, p.ImageOnly, p.MaxBytes}
}

type step16TestMediaSource struct{ s *Host }

func (h step16TestMediaSource) OpenResource(user, id string) (*model.Resource, io.ReadCloser, error) {
	return h.s.OpenResource(user, id)
}
func (h step16TestMediaSource) ProviderResourceURL(r *model.Resource, t time.Time) (string, error) {
	return h.s.ProviderResourceURL(r, t)
}
func (h step16TestMediaSource) ResourceUploadLimitMB() (int64, error) {
	p, e := h.s.Platform().RuntimePolicy()
	return p.Resource.ResourceUploadMB, e
}
func (s *Host) hydrateGenerationMedia(user string, input *generation.Input, p providerMediaHydrationPolicy) error {
	return (&transport.MediaHydrator{Store: s.repo, Source: step16TestMediaSource{s}}).Hydrate(user, input, p.domain())
}
func (s *Host) hydrateProviderMedia(user string, media *generation.Media, p providerMediaHydrationPolicy) error {
	return (&transport.MediaHydrator{Store: s.repo, Source: step16TestMediaSource{s}}).HydrateMedia(user, media, p.domain())
}

type step16TestConfigStore struct{ s *Host }

func (h step16TestConfigStore) SystemChannel(id string) (*model.ModelChannel, error) {
	return h.s.SystemChannel(id)
}
func (h step16TestConfigStore) ChannelModels(id string, all bool) ([]model.ChannelModel, error) {
	return h.s.repo.ChannelModels(id, all)
}
func (h step16TestConfigStore) ChannelModelByKey(id, key string) (*model.ChannelModel, error) {
	return h.s.repo.ChannelModelByKey(id, key)
}
func (h step16TestConfigStore) ChannelMediaTransport(id string) (*generation.ReferenceMediaTransport, error) {
	return channeladmin.New(h.s.repo, channeladmin.Deps{}).ChannelMediaTransport(id)
}
func (s *Host) step16TestConfigResolver() *transport.ConfigResolver {
	return &transport.ConfigResolver{Store: step16TestConfigStore{s}, Registry: func() *protocol.Registry {
		if s.PluginApplication != nil {
			return s.PluginApplication.ProtocolRegistry()
		}
		if s.PluginState.Runtime() != nil {
			return s.PluginState.Runtime().RegistrySnapshot()
		}
		return nil
	}, Normalize: NormalizeModelCapabilityConfigForModel}
}
func (s *Host) resolveProviderConfig(c generation.Config) (generation.Config, error) {
	return s.step16TestConfigResolver().Resolve(c)
}
func (s *Host) validateResolvedImageCapability(input *generation.Input) error {
	return s.step16TestConfigResolver().ValidateImageCapability(input)
}
func (s *Host) validateResolvedVideoCapability(input *generation.Input) error {
	return s.step16TestConfigResolver().ValidateVideoCapability(input)
}
func resolveAgentResourcePlaceholders(input generation.Input, hydrate bool) (generation.Input, error) {
	return generation.ResolveAgentResourcePlaceholders(input, hydrate)
}
func validateAgentResourcePlaceholders(input generation.Input) error {
	_, err := generation.ResolveAgentResourcePlaceholders(input, false)
	return err
}
func systemChannelIDFromBaseURL(value string) string {
	return transport.SystemChannelIDFromBaseURL(value)
}

var readProviderResponseBody = transport.ReadResponseBody
var legacyFixtureApiURL = provider.APIURL
var asyncPollTransientRetries = generation.AsyncPollTransientRetries
var openAIImageInputURL = provider.OpenAIImageInputURL
var openAIVideoInputURL = provider.OpenAIVideoInputURL
var retryableProtocolMediaDownload = protocol.RetryableMediaDownload
var legacyFixtureTranslateVideoPollError = step16FixturePollError
var seedanceVideosRequestBody = transport.SeedanceVideosRequestBody
var shouldSendNewAPIVideoImages = transport.ShouldSendNewAPIVideoImages
var newAPIVideoPromptText = transport.NewAPIVideoPromptText
var seedancePromptText = transport.SeedancePromptText
var seedanceVideosPromptText = transport.SeedanceVideosPromptText

func legacyFixtureMetadataString(values map[string]interface{}, key string) string {
	return strings.TrimSpace(generation.StringField(values, key))
}
func referenceMediaPolicy(policy providerMediaHydrationPolicy, mode string, hasMask bool) (providerMediaHydrationPolicy, error) {
	next, err := generation.ReferenceMediaPolicy(policy.domain(), mode, hasMask)
	return providerMediaHydrationPolicy{forceBase64: next.ForceBase64, explicitTransport: next.ExplicitTransport, requireURL: next.RequireURL, preferURL: next.PreferURL, imageOnly: next.ImageOnly, maxBytes: next.MaxBytes}, err
}
func validateGenerationInterface(mode, interfaceType string) error {
	return generation.ValidateInterfaceStandalone(mode, interfaceType)
}
func resourceUsesObjectStorage(resource *model.Resource) bool {
	return resource != nil && provider.ResourceUsesObjectStorage(resource.Provider)
}
func legacyFixtureIsArkPrivateAssetVideoConfig(config generation.Config) bool {
	iface := strings.TrimSpace(config.InterfaceType)
	if iface == string(model.ChannelInterfaceVolcengineArkImage) || iface == "volcengine-ark-agent-plan-image" {
		return false
	}
	return iface == string(model.ChannelInterfaceVolcengineArkVideo) || iface == "volcengine-ark-agent-plan-video" || provider.IsArkPlanVideoConfig(config)
}

func NormalizeModelCapabilityConfigForModel(capability, protocolID, modelName string, input *generation.ModelCapabilityConfig, registries ...*protocol.Registry) (*generation.ModelCapabilityConfig, error) {
	var registry *protocol.Registry
	if len(registries) > 0 {
		registry = registries[0]
	}
	return provider.NormalizeModelCapabilityConfigWith(capability, protocolID, modelName, input, registry, func(profile *generation.VideoCapabilityConfig, key string) (*generation.VideoCapabilityConfig, error) {
		raw, err := json.Marshal(profile)
		if err != nil {
			return nil, err
		}
		raw, err = (channelFixtureChannelHost{}).NormalizeVideoScreenSpec(raw, key)
		if err != nil {
			return nil, err
		}
		var value *generation.VideoCapabilityConfig
		err = json.Unmarshal(raw, &value)
		return value, err
	})
}
