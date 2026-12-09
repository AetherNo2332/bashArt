package app

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
)

type (
	LogicalModelRequest = logicalmodel.LogicalModelRequest
	LogicalRouteRequest = logicalmodel.LogicalRouteRequest
	AdminLogicalRoute   = logicalmodel.AdminLogicalRoute
	AdminLogicalModel   = logicalmodel.AdminLogicalModel
)

type RouteSimulationCandidate struct {
	RouteID          string   `json:"routeId"`
	ChannelModelID   string   `json:"channelModelId"`
	ChannelModelKey  string   `json:"channelModelKey"`
	ChannelModelName string   `json:"channelModelName"`
	Priority         int      `json:"priority"`
	Weight           int      `json:"weight"`
	Enabled          bool     `json:"enabled"`
	Matched          bool     `json:"matched"`
	Blocked          bool     `json:"blocked"`
	InPool           bool     `json:"inPool"`
	Reasons          []string `json:"reasons,omitempty"`
}

type RouteSimulationResult struct {
	ProductMatch CapabilityMatch            `json:"productMatch"`
	Candidates   []RouteSimulationCandidate `json:"candidates"`
}

func (s *Service) AdminLogicalModels(actor *model.User) ([]AdminLogicalModel, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	return s.logicalModelDomainService().AdminModels()
}

func (s *Service) SaveAdminLogicalModel(actor *model.User, id string, req LogicalModelRequest) (*AdminLogicalModel, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	domain := s.logicalModelDomainService()
	bundle, err := domain.PrepareBundle(actor.ID, id, req)
	if err != nil {
		return nil, logicalModelDomainError(err)
	}
	if err := s.repo.SaveLogicalModelBundle(bundle.Item, bundle.Revision, bundle.Routes, bundle.Creating); err != nil {
		return nil, err
	}
	s.invalidateRouteCatalog()
	action := map[bool]string{true: "logical_model.create", false: "logical_model.update"}[bundle.Creating]
	if err := s.appendAdminAudit(actor, action, "logical_model", bundle.Item.ID, "保存前台模型及供应线路", map[string]any{"revisionId": bundle.Revision.ID, "routeCount": len(bundle.Routes)}); err != nil {
		return nil, err
	}
	admin, err := domain.AdminModel(bundle.Item.ID)
	return admin, logicalModelDomainError(err)
}

func (s *Service) DeleteAdminLogicalModel(actor *model.User, id string) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	item, err := s.repo.LogicalModel(strings.TrimSpace(id))
	if logicalModelNotFound(err) {
		return BadAuthRequest("前台模型不存在或已删除")
	}
	if err != nil {
		return err
	}
	if item.ArchivedAt != nil {
		return BadAuthRequest("前台模型不存在或已删除")
	}
	if item.SourceChannelModelID != "" {
		return BadAuthRequest("该前台模型由系统渠道自动同步，请在系统渠道模型中停用")
	}
	audit, err := newAdminAuditEvent(actor, "logical_model.archive", "logical_model", item.ID, "归档前台模型", map[string]any{"code": item.Code, "name": item.Name})
	if err != nil {
		return err
	}
	if err := s.repo.ArchiveLogicalModel(item.ID, audit, time.Now()); err != nil {
		if errors.Is(err, repository.ErrLogicalModelInUse) {
			return BadAuthRequest("前台模型仍被排队中或进行中任务使用，请等待任务结束后再归档")
		}
		if logicalModelNotFound(err) {
			return BadAuthRequest("前台模型不存在或已删除")
		}
		return err
	}
	s.invalidateRouteCatalog()
	return nil
}

func (s *Service) logicalModelBundle(actor *model.User, id string, req LogicalModelRequest) (*model.LogicalModel, *model.LogicalModelRevision, []model.LogicalModelRoute, bool, error) {
	bundle, err := s.logicalModelDomainService().PrepareBundle(actor.ID, id, req)
	if err != nil {
		return nil, nil, nil, false, logicalModelDomainError(err)
	}
	return bundle.Item, bundle.Revision, bundle.Routes, bundle.Creating, nil
}

func (s *Service) SimulateLogicalModelRoute(actor *model.User, id string, intent ModelRequestIntent) (*RouteSimulationResult, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	snapshot, err := s.routeCatalogSnapshot()
	if err != nil {
		return nil, err
	}
	cached, ok := snapshot.Models[id]
	if !ok {
		return nil, BadAuthRequest("前台模型未启用或尚未发布")
	}
	result := logicalmodel.SimulateRoute(domainCatalogModel(cached), logicalIntent(intent), logicalmodel.SimulationOptions{
		Match: func(spec logicalmodel.CapabilitySpec, domainIntent logicalmodel.Intent) logicalmodel.CapabilityMatch {
			return domainCapabilityMatch(MatchCapability(spec, appModelRequestIntent(domainIntent)))
		},
		RouteBlocked: s.domainRouteBlocked,
	})
	return appSimulationResult(result), nil
}

func normalizeLogicalDefaults(spec CapabilitySpec, defaults map[string]any) (map[string]any, error) {
	if spec.Capability == "image" && spec.ImageParameters != nil {
		parameters := append([]protocol.ImageParameter(nil), spec.ImageParameters...)
		for index := range parameters {
			parameters[index].Required = false
		}
		if _, err := resolveImageParameterValues(parameters, defaults); err != nil {
			return nil, err
		}
	}
	return logicalmodel.NormalizeLogicalDefaults(spec, defaults)
}

func channelModelCapabilitySpec(channelModel model.ChannelModel, registries ...*protocol.Registry) (CapabilitySpec, error) {
	return logicalmodel.ChannelModelCapabilitySpec(channelModel, func(capability string, protocolID string, modelName string, config *generation.ModelCapabilityConfig) (*generation.ModelCapabilityConfig, error) {
		return NormalizeModelCapabilityConfigForModel(capability, protocolID, modelName, config, registries...)
	})
}

func capabilitySpecWithPriceTiers(spec CapabilitySpec, channelModel model.ChannelModel) CapabilitySpec {
	return logicalmodel.CapabilitySpecWithPriceTiers(spec, channelModel)
}

func channelModelDefaultOptions(channelModel model.ChannelModel, spec CapabilitySpec, registries ...*protocol.Registry) (map[string]any, error) {
	return logicalmodel.ChannelModelDefaultOptions(channelModel, spec, func(capability string, protocolID string, modelName string, config *generation.ModelCapabilityConfig) (*generation.ModelCapabilityConfig, error) {
		return NormalizeModelCapabilityConfigForModel(capability, protocolID, modelName, config, registries...)
	})
}

func supportsLogicalModelTokenBilling(capability string, protocols []model.ChannelInterfaceType) bool {
	return logicalmodel.SupportsLogicalModelTokenBilling(capability, protocols)
}

func logicalModelConfigurationError(product CapabilitySpec, routes []CapabilitySpec) string {
	return logicalmodel.LogicalModelConfigurationError(product, routes)
}

func logicalModelAvailabilityError(pricePolicy string, product CapabilitySpec, structural []CapabilitySpec, settlement []CapabilitySpec) string {
	return logicalmodel.LogicalModelAvailabilityError(pricePolicy, product, structural, settlement)
}

func logicalModelNotFound(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }

func logicalModelDomainError(err error) error {
	if errors.Is(err, logicalmodel.ErrNotFound) {
		return gorm.ErrRecordNotFound
	}
	return err
}

func (s *Service) logicalModelDomainService() *logicalmodel.Service {
	return logicalmodel.NewService(logicalModelStore{repo: s.repo}, logicalModelCapabilities{service: s})
}

type logicalModelStore struct {
	repo *repository.Repository
}

func (s logicalModelStore) LogicalModels(includeDisabled bool) ([]model.LogicalModel, error) {
	return s.repo.LogicalModels(includeDisabled)
}

func (s logicalModelStore) LogicalModelGraphs(items []model.LogicalModel, includeDisabled bool) (map[string]*logicalmodel.Graph, error) {
	graphs, err := s.repo.LogicalModelGraphs(items, includeDisabled)
	if err != nil {
		return nil, err
	}
	result := make(map[string]*logicalmodel.Graph, len(graphs))
	for id, graph := range graphs {
		if graph == nil {
			continue
		}
		result[id] = &logicalmodel.Graph{
			Revision: graph.Revision, Routes: graph.Routes, ChannelModels: graph.ChannelModels,
		}
	}
	return result, nil
}

func (s logicalModelStore) SystemChannelsByIDs(ids []string, includeDisabled bool) ([]model.ModelChannel, error) {
	return s.repo.SystemChannelsByIDs(ids, includeDisabled)
}

func (s logicalModelStore) ChannelModel(id string) (*model.ChannelModel, error) {
	item, err := s.repo.ChannelModel(id)
	return item, logicalModelStoreError(err)
}

func (s logicalModelStore) LogicalModel(id string) (*model.LogicalModel, error) {
	item, err := s.repo.LogicalModel(id)
	return item, logicalModelStoreError(err)
}

func (s logicalModelStore) AdminSystemChannel(id string) (*model.ModelChannel, error) {
	item, err := s.repo.AdminSystemChannel(id)
	return item, logicalModelStoreError(err)
}

func (s logicalModelStore) NextPrefixedID(prefix string) (string, error) {
	return s.repo.NextPrefixedID(prefix)
}

func logicalModelStoreError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return logicalmodel.ErrNotFound
	}
	return err
}

type logicalModelCapabilities struct {
	service *Service
}

func (p logicalModelCapabilities) NormalizeSpec(spec logicalmodel.CapabilitySpec) (logicalmodel.CapabilitySpec, error) {
	return NormalizeCapabilitySpec(spec)
}

func (p logicalModelCapabilities) DecodeSpec(raw string) (logicalmodel.CapabilitySpec, error) {
	return DecodeCapabilitySpec(raw)
}

func (p logicalModelCapabilities) DecodeDefaults(raw string, spec logicalmodel.CapabilitySpec) (map[string]any, error) {
	return decodeLogicalDefaults(raw, spec)
}

func (p logicalModelCapabilities) SpecForChannelModel(channelModel model.ChannelModel) (logicalmodel.CapabilitySpec, error) {
	return channelModelCapabilitySpec(channelModel, p.service.protocolRegistry())
}

func (p logicalModelCapabilities) DefaultsForChannelModel(channelModel model.ChannelModel, spec logicalmodel.CapabilitySpec) (map[string]any, error) {
	return channelModelDefaultOptions(channelModel, spec, p.service.protocolRegistry())
}

func (p logicalModelCapabilities) ProjectImageSpec(spec logicalmodel.CapabilitySpec, routes []logicalmodel.CapabilitySpec) logicalmodel.CapabilitySpec {
	return effectiveImageParameterSpec(spec, routes)
}

type (
	ModelCapabilityConfig = generation.ModelCapabilityConfig
	TextCapabilityConfig  = generation.TextCapabilityConfig
	TextReferenceConfig   = generation.TextReferenceConfig
	ImageCapabilityConfig = generation.ImageCapabilityConfig
	ImageReferenceConfig  = generation.ImageReferenceConfig
	ImageSizeConfig       = generation.ImageSizeConfig
	ImageSizePreset       = generation.ImageSizePreset
	ImageQualityConfig    = generation.ImageQualityConfig
	ImageResolutionConfig = generation.ImageResolutionConfig
	ParameterSupport      = generation.ParameterSupport
	VideoCapabilityConfig = generation.VideoCapabilityConfig
	VideoProcessingConfig = generation.VideoProcessingConfig
	VideoScreenSpecConfig = generation.VideoScreenSpecConfig
	VideoReferenceConfig  = generation.VideoReferenceConfig
	VideoDurationConfig   = generation.VideoDurationConfig
	VideoBooleanConfig    = generation.VideoBooleanConfig
)

const (
	VideoProcessingFPSKeepSource           = generation.VideoProcessingFPSKeepSource
	VideoProcessingFPSUserSelect           = generation.VideoProcessingFPSUserSelect
	DefaultVideoProcessingMaxSourceSeconds = generation.DefaultVideoProcessingMaxSourceSeconds
	VideoProcessingOperationEnhance        = generation.VideoProcessingOperationEnhance
	VolcengineMediaKitEnhanceVideoProtocol = generation.VolcengineMediaKitEnhanceVideoProtocol
	DefaultVideoPromptMaxChars             = generation.DefaultVideoPromptMaxChars
)

type (
	CapabilityView               = generation.CapabilityView
	ModelRequestIntent           = logicalmodel.Intent
	CapabilityIssue              = logicalmodel.CapabilityIssue
	CapabilityMatch              = logicalmodel.CapabilityMatch
	RoutedModel                  = logicalmodel.RoutedModel
	CapabilityImageSizePreset    = generation.CapabilityImageSizePreset
	CapabilityImageSize          = generation.CapabilityImageSize
	CapabilitySpec               = generation.CapabilitySpec
	InputConstraint              = generation.InputConstraint
	OptionConstraint             = generation.OptionConstraint
	modelCapabilityArgumentError = generation.CapabilityArgumentError
)

var (
	NewCapabilityView                       = generation.NewCapabilityView
	CapabilityViewFromModelConfig           = generation.CapabilityViewFromModelConfig
	DecodeModelCapabilityConfig             = generation.DecodeModelCapabilityConfig
	CapabilitySpecFromModelCapabilityConfig = generation.CapabilitySpecFromModelCapabilityConfig
	DecodeCapabilitySpec                    = generation.DecodeCapabilitySpec
	ValidateCapabilitySpec                  = generation.ValidateCapabilitySpec
	NormalizeCapabilitySpec                 = generation.NormalizeCapabilitySpec
	ModelRequestIntentFromTaskInput         = logicalmodel.IntentFromTaskInput
	MatchCapability                         = logicalmodel.MatchCapability
	normalizeModelRequestOption             = generation.NormalizeModelRequestOption
	decodeLogicalDefaults                   = logicalmodel.DecodeLogicalDefaults
	resolveModelRequestIntent               = logicalmodel.ResolveIntent
	normalizeImageSizeIntent                = logicalmodel.NormalizeImageSizeIntent
	capabilityImageSizePresetMatches        = generation.CapabilityImageSizePresetMatches
	inactiveCapabilityOptionValue           = generation.InactiveCapabilityOptionValue
	matchOptionConstraint                   = generation.MatchOptionConstraint
	containsNormalized                      = generation.ContainsNormalized
	normalizedScalar                        = generation.NormalizedScalar
	numericScalar                           = generation.NumericScalar
	capabilityOptionValuesEqual             = generation.CapabilityOptionValuesEqual
	normalizeLegacyImageResolutionConfig    = generation.NormalizeLegacyImageResolutionConfig
	legacyImageResolutionProtocol           = generation.LegacyImageResolutionProtocol
	legacyImageSizeValues                   = generation.LegacyImageSizeValues
	effectiveImageParameterSpec             = logicalmodel.EffectiveImageParameterSpec
	validateProductSpecWithinRoutes         = logicalmodel.ValidateProductSpecWithinRoutes
	inputConstraintCovered                  = logicalmodel.InputConstraintCovered
	optionConstraintCovered                 = logicalmodel.OptionConstraintCovered
	optionValueSupported                    = logicalmodel.OptionValueSupported
	isWildcardOptionConstraint              = logicalmodel.IsWildcardOptionConstraint
	continuousOptionRangeCovered            = logicalmodel.ContinuousOptionRangeCovered
	anyValues                               = logicalmodel.AnyValues
	boolValues                              = logicalmodel.BoolValues
	numericRange                            = logicalmodel.NumericRange
	projectImageParameters                  = generation.ProjectImageParameters
	singleImageSizeTier                     = generation.SingleImageSizeTier
	activeImageSizePresets                  = generation.ActiveImageSizePresets
	imageParameterConstraints               = generation.ImageParameterConstraints
	imageParameterDefaults                  = generation.ImageParameterDefaults
	imageParameterValue                     = generation.ImageParameterValue
	imageParameterUnsupportedMessage        = generation.ImageParameterUnsupportedMessage
	formatImageParameterBound               = generation.FormatImageParameterBound
	imageParameterAdmissionError            = generation.ImageParameterAdmissionError
	resolveImageParameterValues             = generation.ResolveImageParameterValues
	declaredImageParameterValues            = generation.DeclaredImageParameterValues
	applyImageParameterValues               = generation.ApplyImageParameterValues
	resolveImageCapabilityParameters        = generation.ResolveImageCapabilityParameters
	validateImageParameterPriceSelector     = logicalmodel.ValidateImageParameterPriceSelector
	imagePriceSelectorForParameters         = logicalmodel.ImagePriceSelectorForParameters
	imagePriceParametersForChannel          = logicalmodel.ImagePriceParametersForChannel
)

var capabilityInputLabel = logicalmodel.CapabilityInputLabel

var capabilityOptionLabel = logicalmodel.CapabilityOptionLabel

var modelCapabilityMismatchError = logicalmodel.CapabilityMismatchError

func (s *Service) RequireChannelForUser(userID, channelID string) error {
	access, err := s.userGroupAccess(userID)
	if err != nil {
		return err
	}
	return access.requireChannel(channelID)
}
func (s *Service) ResolveLogicalModelRaw(userID, logicalID string, raw json.RawMessage) (json.RawMessage, error) {
	access, err := s.userGroupAccess(userID)
	if err != nil {
		return nil, err
	}
	var intent ModelRequestIntent
	if err := json.Unmarshal(raw, &intent); err != nil {
		return nil, err
	}
	resolved, err := s.ResolveLogicalModel(access, logicalID, intent)
	if err != nil {
		return nil, err
	}
	return json.Marshal(resolved.ChannelModel)
}
func (s *Service) NormalizedChannelModelCapabilityRaw(raw json.RawMessage) (json.RawMessage, error) {
	var selected model.ChannelModel
	if err := json.Unmarshal(raw, &selected); err != nil {
		return nil, err
	}
	capability, err := normalizedChannelModelCapability(&selected, s.protocolRegistry())
	if err != nil {
		return nil, err
	}
	return json.Marshal(capability)
}
