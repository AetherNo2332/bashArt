package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/providercatalog"

	taskmod "yingce/backend/internal/task"
)

func applyChannelCapabilityDefaults(config map[string]any, capability string, profile *generation.ModelCapabilityConfig) {
	setDefault := func(key string, value any) {
		if existing, exists := config[key]; !exists || existing == nil || strings.TrimSpace(fmt.Sprint(existing)) == "" {
			// providerConfig uses string-valued controls, including booleans and counts.
			config[key] = fmt.Sprint(value)
		}
	}
	switch analytics.NormalizeCapability(capability) {
	case "image":
		if profile == nil || profile.Image == nil {
			return
		}
		if profile.Image.Parameters != nil {
			for _, parameter := range profile.Image.Parameters {
				if parameter.IsEnabled() && parameter.Default != nil && generation.IsCapabilityOptionFor("image", parameter.Name) {
					setDefault(parameter.Name, parameter.Default)
				}
			}
			return
		}
		if profile.Image.Size.Parameter != "none" {
			setDefault("size", profile.Image.Size.Default)
		}
		if profile.Image.Resolution.Supported {
			setDefault("imageResolution", profile.Image.Resolution.Default)
		}
		if profile.Image.Quality.Supported {
			setDefault("quality", profile.Image.Quality.Default)
		}
		setDefault("transparentBackground", profile.Image.TransparentBackground.Default)
		setDefault("count", 1)
	case "video":
		if profile == nil || profile.Video == nil {
			return
		}
		if generation.VideoDurationSupported(profile.Video) {
			setDefault("videoSeconds", profile.Video.Duration.Default)
		}
		setDefault("size", profile.Video.DefaultRatio)
		setDefault("vquality", profile.Video.DefaultResolution)
		setDefault("videoGenerateAudio", profile.Video.GenerateAudio.Default)
		setDefault("videoWatermark", profile.Video.Watermark.Default)
	}
}

func capabilityOptionsFromConfig(capability string, config map[string]any, declared map[string]generation.OptionConstraint) map[string]any {
	options := map[string]any{}
	if capability == "image" {
		if parameters, ok := config["imageParameters"].(map[string]any); ok {
			return maps.Clone(parameters)
		}
	}
	for key, value := range config {
		canonical := generation.CanonicalCapabilityOptionName(key)
		if !generation.IsCapabilityOptionFor(capability, canonical) || value == nil || strings.TrimSpace(fmt.Sprint(value)) == "" {
			continue
		}
		if declared != nil {
			if _, ok := declared[canonical]; !ok {
				continue
			}
		}
		options[canonical] = value
	}
	return options
}

func taskInputUsesCustomChannel(input map[string]any) bool {
	if hasWorkflowProviderInterface(input) {
		return false
	}
	config, ok := input["config"].(map[string]any)
	if !ok {
		return false
	}
	channelID, _ := config["channelId"].(string)
	baseURL, _ := config["baseUrl"].(string)
	apiKey, _ := config["apiKey"].(string)
	if strings.TrimSpace(channelID) != "" || systemChannelIDFromBaseURL(baseURL) != "" {
		return false
	}
	return strings.TrimSpace(baseURL) != "" && strings.TrimSpace(apiKey) != ""
}

func taskInputUsesSystemChannel(input map[string]any) bool {
	config, ok := input["config"].(map[string]any)
	if !ok {
		return false
	}
	channelID, _ := config["channelId"].(string)
	return strings.TrimSpace(channelID) != ""
}

func taskInputConfigInterfaceType(input map[string]any) string {
	config, ok := input["config"].(map[string]any)
	if !ok {
		return ""
	}
	return strings.TrimSpace(stringValue(config["interfaceType"]))
}

func hasWorkflowProviderInterface(input map[string]any) bool {
	if taskInputUsesSystemChannel(input) {
		return false
	}
	return isWorkflowProviderInterface(taskInputConfigInterfaceType(input))
}

func isUnsupportedCreationRouteRequest(req CreateTaskRequest) bool {
	if strings.EqualFold(strings.TrimSpace(req.RouteKind), TaskRouteWorkflow) {
		return true
	}
	return hasWorkflowProviderInterface(req.Input) || isTextReplayTaskRequest(req.Input)
}

type taskRouteSignals struct {
	logicalModelID    string
	systemChannel     bool
	customChannel     bool
	workflowInterface bool
}

// resolveExplicitTaskRouteKind enforces explicit routeKind declarations for workflow
// tasks instead of inferring workflow mode implicitly from config.interfaceType.
func resolveExplicitTaskRouteKind(req CreateTaskRequest, input map[string]any) (string, error) {
	routeKind := strings.ToLower(strings.TrimSpace(req.RouteKind))
	signals := taskRouteSignals{
		logicalModelID:    strings.TrimSpace(req.LogicalModelID),
		systemChannel:     taskInputUsesSystemChannel(input),
		customChannel:     taskInputUsesCustomChannel(input),
		workflowInterface: isWorkflowProviderInterface(taskInputConfigInterfaceType(input)),
	}
	if routeKind == "" {
		if !signals.systemChannel && signals.workflowInterface {
			return "", InvalidModelSelection("工作流任务必须显式声明 routeKind=workflow")
		}
		return "", nil
	}
	return validateDeclaredTaskRouteKind(routeKind, signals)
}

func validateDeclaredTaskRouteKind(routeKind string, s taskRouteSignals) (string, error) {
	switch routeKind {
	case TaskRouteWorkflow:
		if s.logicalModelID != "" || s.systemChannel || !s.workflowInterface {
			return "", BadAuthRequest("工作流任务必须指定有效的工作流协议，且不能混用逻辑模型或系统渠道")
		}
		return TaskRouteWorkflow, nil
	case TaskRouteLogicalModel:
		if s.logicalModelID == "" || s.systemChannel || s.customChannel || s.workflowInterface {
			return "", InvalidModelSelection("逻辑模型路由声明与请求参数不匹配")
		}
		return TaskRouteLogicalModel, nil
	case TaskRouteSystemChannel:
		if s.logicalModelID != "" || !s.systemChannel {
			return "", InvalidModelSelection("系统渠道路由声明与请求参数不匹配")
		}
		return TaskRouteSystemChannel, nil
	case TaskRouteCustomChannel:
		if s.logicalModelID != "" || s.systemChannel || s.workflowInterface || !s.customChannel {
			return "", InvalidModelSelection("自定义渠道路由声明与请求参数不匹配")
		}
		return TaskRouteCustomChannel, nil
	default:
		return "", BadAuthRequest("不支持的任务路由类型：" + routeKind)
	}
}

func (s *Service) prepareTaskModelRoute(userID string, req CreateTaskRequest, taskType string, normalizedInput map[string]any) (*logicalmodel.RoutedModel, map[string]any, error) {
	routeKind, err := resolveExplicitTaskRouteKind(req, normalizedInput)
	if err != nil {
		return nil, normalizedInput, err
	}
	if routeKind == TaskRouteWorkflow {
		if err := s.RequireWorkflowPluginForUser(userID, taskInputConfigInterfaceType(normalizedInput)); err != nil {
			return nil, normalizedInput, err
		}
		return nil, normalizedInput, nil
	}
	// 工作流是独立执行器；普通模型仍严格使用主线的目录、FeatureFrontendModels 与路由校验。
	frontendEnabled, err := s.Platform().FeatureEnabled(FeatureFrontendModels)
	if err != nil {
		return nil, normalizedInput, err
	}
	return s.resolveTaskModelSelection(userID, normalizedInput, strings.TrimSpace(req.LogicalModelID), taskType, req.Operation, frontendEnabled, req.creationPrepare)
}

func compactPersistedValue(value interface{}) interface{} {
	return taskmod.CompactPersistedValue(value)
}

func (s *Service) prepareEcommerceTaskModel(req CreateTaskRequest, normalizedInput map[string]any) error {
	if metadata, ok := normalizedInput["metadata"].(map[string]any); ok && stringValue(metadata["source"]) == "ecommerce-agent" {
		stage := stringValue(metadata["stage"])
		if stage == "planning" || stage == "creative-directions" || stage == "product-understanding" {
			setting, settingErr := s.EcommerceAgentSetting()
			if settingErr != nil {
				return settingErr
			}
			raw, encodeErr := json.Marshal(normalizedInput)
			if encodeErr != nil {
				return encodeErr
			}
			ref := setting.VisionRef()
			if stage == "planning" {
				ref = setting.PlanningRef()
			}
			usesModel, matchErr := ecommerceagent.TaskUsesModel(ref, req.LogicalModelID, raw)
			if matchErr != nil {
				return matchErr
			}
			if stage == "planning" {
				if !usesModel {
					return InvalidModelSelection("电商 Agent 策划模型已由管理员更新，请刷新页面后重试")
				}
			} else if !usesModel {
				return InvalidModelSelection("电商 Agent 识图模型已由管理员更新，请刷新页面后重试")
			}
			// 工作台走通用任务队列，阶段思考意图同模型一样由后台配置决定，不能信任客户端覆盖。
			thinking := setting.VisionThinkingLevel
			if stage == "planning" {
				thinking = setting.ThinkingLevel
			}
			options, _ := normalizedInput["textOptions"].(map[string]any)
			if options == nil {
				options = map[string]any{}
			}
			options["thinkingLevel"] = defaultString(strings.TrimSpace(thinking), ThinkingIntentAuto)
			normalizedInput["textOptions"] = options
		}
	}
	return nil
}

func (h creationHost) PrepareEcommerceWorkbench(userID string, input map[string]any, prompt string) (string, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return "", err
	}
	updated, raw, err := h.service.PrepareWorkbenchTask(userID, raw, prompt)
	if err != nil {
		return "", err
	}
	var values map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&values); err != nil {
		return "", err
	}
	values, err = taskmod.NormalizeInput(values)
	if err != nil {
		return "", err
	}
	clear(input)
	for key, value := range values {
		input[key] = value
	}
	return updated, nil
}

type pinnedLogicalRoute = logicalmodel.PinnedRoute
type creationTaskPreparation struct {
	Order                            *model.BillingOrder
	Routed                           *logicalmodel.RoutedModel
	PinnedRoute                      *logicalmodel.PinnedRoute
	ChannelID, ChannelModelID        string
	ChannelModel                     *model.ChannelModel
	ChannelUpdatedAt, ModelUpdatedAt time.Time
}

func pinnedRouteFromPreparedTask(t *model.Task, o *model.BillingOrder) *pinnedLogicalRoute {
	return logicalmodel.PinnedRouteFromPreparedTask(t, o)
}
func (s *Service) resolveTaskLogicalModel(a *userGroupAccess, id string, i logicalmodel.Intent, prep ...*creationTaskPreparation) (*logicalmodel.RoutedModel, error) {
	var pinned *logicalmodel.PinnedRoute
	if len(prep) > 0 && prep[0] != nil {
		pinned = prep[0].PinnedRoute
	}
	raw, e := json.Marshal(i)
	if e != nil {
		return nil, e
	}
	raw, e = s.ModelRuntime.ResolveTaskLogicalModelStateRaw(s.modelAccess(a), id, raw, pinned)
	if e != nil {
		return nil, e
	}
	return logicalmodel.DecodeRoutedState(raw)
}
func (s *Service) ResolveLogicalModel(a *userGroupAccess, id string, i logicalmodel.Intent) (*logicalmodel.RoutedModel, error) {
	return s.resolveTaskLogicalModel(a, id, i)
}
func (s *Service) ResolvePinnedLogicalModel(a *userGroupAccess, id string, i logicalmodel.Intent, pinned logicalmodel.PinnedRoute) (*logicalmodel.RoutedModel, error) {
	return s.resolveTaskLogicalModel(a, id, i, &creationTaskPreparation{PinnedRoute: &pinned})
}
func (s *Service) ValidateTaskCapability(input map[string]any) error {
	raw, e := json.Marshal(input)
	if e != nil {
		return e
	}
	next, validationErr := s.ModelRuntime.ValidateTaskCapabilityRaw(raw)
	// Unconditional writeback preserves normalization that occurred before a later failure.
	if len(next) > 0 {
		if e := replaceModelHostInput(input, next); e != nil {
			return e
		}
	}
	return validationErr
}
func replaceModelHostInput(input map[string]any, raw json.RawMessage) error {
	var next map[string]any
	if e := logicalmodel.DecodeStateJSON(raw, &next); e != nil {
		return e
	}
	for key := range input {
		delete(input, key)
	}
	for key, v := range next {
		input[key] = v
	}
	return nil
}
func (s *Service) beginTaskRouteAttempt(t *model.Task) (*model.RouteAttempt, error) {
	return s.ModelRuntime.BeginTaskRouteAttempt(t)
}
func (s *Service) markRouteAttemptDispatching(a *model.RouteAttempt) error {
	return s.ModelRuntime.MarkRouteAttemptDispatching(a)
}
func (s *Service) nextRouteAttemptAfterFailure(t *model.Task, a *model.RouteAttempt, e error) (*model.RouteAttempt, error) {
	return s.ModelRuntime.NextRouteAttemptAfterFailure(t, a, e)
}
func (s *Service) finishTaskRouteAttempt(a *model.RouteAttempt, t *model.Task, e error) {
	s.ModelRuntime.FinishTaskRouteAttempt(a, t, e)
}
func (s *Service) prepareLogicalTaskRetry(t *model.Task, input map[string]any) error {
	raw, e := json.Marshal(input)
	if e != nil {
		return e
	}
	next, retryErr := s.ModelRuntime.PrepareLogicalTaskRetryRaw(t, raw)
	if len(next) > 0 {
		if e := replaceModelHostInput(input, next); e != nil {
			return e
		}
	}
	return retryErr
}
func (s *Service) taskBillingOrder(id string, t *model.Task, input map[string]any) (*model.BillingOrder, error) {
	raw, e := json.Marshal(input)
	if e != nil {
		return nil, e
	}
	return s.ModelRuntime.TaskBillingOrderRaw(id, t, raw)
}
func (s *Service) newBillingOrder(userID, taskID, key, channelID, modelKey, capability, scene string, q int64, e billing.TokenEstimate) (*model.BillingOrder, error) {
	return s.ModelRuntime.NewBillingOrder(userID, taskID, key, channelID, modelKey, capability, scene, q, e)
}
func (s *Service) newBillingOrderWithPriceTier(userID, taskID, key, channelID, modelKey, capability, scene string, q int64, e billing.TokenEstimate, tier string, intents ...logicalmodel.Intent) (*model.BillingOrder, error) {
	return s.newBillingOrderWithPriceTierAt(time.Now(), userID, taskID, key, channelID, modelKey, capability, scene, q, e, tier, intents...)
}
func (s *Service) newBillingOrderWithPriceTierAt(at time.Time, userID, taskID, key, channelID, modelKey, capability, scene string, q int64, e billing.TokenEstimate, tier string, intents ...logicalmodel.Intent) (*model.BillingOrder, error) {
	var raw json.RawMessage
	if len(intents) > 0 {
		var err error
		raw, err = json.Marshal(intents[0])
		if err != nil {
			return nil, err
		}
	}
	return s.ModelRuntime.NewBillingOrderWithPriceTierAtRaw(at, userID, taskID, key, channelID, modelKey, capability, scene, q, e, tier, raw)
}
func (s *Service) ModelCatalog(a *userGroupAccess, i *logicalmodel.Intent) (*providercatalog.ModelCatalogResponse, error) {
	var raw json.RawMessage
	var e error
	if i != nil {
		raw, e = json.Marshal(i)
		if e != nil {
			return nil, e
		}
	}
	raw, e = s.ModelRuntime.ModelCatalogStateRaw(s.modelAccess(a), raw)
	if e != nil {
		return nil, e
	}
	return logicalmodel.DecodeCatalogState(raw)
}

func (s *Service) publicSystemChannelCatalog(a *userGroupAccess, intent *logicalmodel.Intent) ([]providercatalog.PublicChannelCatalog, error) {
	if s == nil || s.ModelRuntime == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	var raw json.RawMessage
	var err error
	if intent != nil {
		raw, err = json.Marshal(intent)
		if err != nil {
			return nil, err
		}
	}
	raw, err = s.ModelRuntime.PublicSystemChannelCatalogStateRaw(s.modelAccess(a), raw)
	if err != nil {
		return nil, err
	}
	catalog, err := logicalmodel.DecodeCatalogState(raw)
	if err != nil {
		return nil, err
	}
	return catalog.Channels, nil
}
func (s *Service) PublicLogicalModels(a *userGroupAccess, i *logicalmodel.Intent) ([]logicalmodel.PublicLogicalModel, error) {
	var raw json.RawMessage
	var e error
	if i != nil {
		raw, e = json.Marshal(i)
		if e != nil {
			return nil, e
		}
	}
	raw, e = s.ModelRuntime.PublicLogicalModelsStateRaw(s.modelAccess(a), raw)
	if e != nil {
		return nil, e
	}
	var rows []logicalmodel.PublicLogicalModel
	e = logicalmodel.DecodeStateJSON(raw, &rows)
	return rows, e
}
func (s *Service) PublicSystemLogicalModels() ([]logicalmodel.PublicLogicalModel, error) {
	raw, e := s.ModelRuntime.PublicSystemLogicalModelsRaw()
	if e != nil {
		return nil, e
	}
	var rows []logicalmodel.PublicLogicalModel
	e = logicalmodel.DecodeStateJSON(raw, &rows)
	return rows, e
}
func (s *Service) QuoteLogicalModel(id, logicalID string, i logicalmodel.Intent) (*logicalmodel.LogicalModelQuote, error) {
	raw, e := json.Marshal(i)
	if e != nil {
		return nil, e
	}
	raw, e = s.ModelRuntime.QuoteLogicalModelRaw(id, logicalID, raw)
	if e != nil {
		return nil, e
	}
	var v logicalmodel.LogicalModelQuote
	e = logicalmodel.DecodeStateJSON(raw, &v)
	return &v, e
}
func (s *Service) QuoteChannelModel(id string, req logicalmodel.ChannelModelQuoteRequest) (*logicalmodel.LogicalModelQuote, error) {
	raw, e := json.Marshal(req)
	if e != nil {
		return nil, e
	}
	raw, e = s.ModelRuntime.QuoteChannelModelRaw(id, raw)
	if e != nil {
		return nil, e
	}
	var v logicalmodel.LogicalModelQuote
	e = logicalmodel.DecodeStateJSON(raw, &v)
	return &v, e
}
func (s *Service) invalidateRouteCatalog() { s.ModelRuntime.InvalidateRouteCatalog() }

func (s *Service) routeCatalogSnapshot() (*logicalmodel.CatalogSnapshot, error) {
	if s == nil || s.ModelRuntime == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	raw, err := s.ModelRuntime.RouteCatalogStateRaw()
	if err != nil {
		return nil, err
	}
	return logicalmodel.DecodeRouteCatalogState(raw)
}

// AdminLogicalModelsRaw/SaveAdminLogicalModelRaw/DeleteAdminLogicalModel and HTTP JSON methods
// are promoted directly by *ModelRuntime. Prefer Raw entry points for external ports.

func (h creationHost) PrepareVideoProcessing(userID string, input map[string]any) (*taskmod.VideoProcessing, error) {
	if h.service == nil || h.service.VideoProcessingRuntime == nil {
		return nil, errors.New("video processing runtime unavailable")
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	processing, err := h.service.VideoProcessingRuntime.PrepareRaw(userID, raw)
	if err != nil {
		return nil, err
	}
	if err := replaceModelHostInput(input, processing.Input); err != nil {
		return nil, err
	}
	if !processing.Handled {
		return nil, err
	}
	return &taskmod.VideoProcessing{Prompt: processing.Prompt}, nil
}
