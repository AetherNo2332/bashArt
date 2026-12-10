package logicalmodel

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var logicalModelCodePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,79}$`)

type Store interface {
	LogicalModels(includeDisabled bool) ([]model.LogicalModel, error)
	LogicalModelGraphs(items []model.LogicalModel, includeDisabled bool) (map[string]*Graph, error)
	SystemChannelsByIDs(ids []string, includeDisabled bool) ([]model.ModelChannel, error)
	ChannelModel(id string) (*model.ChannelModel, error)
	LogicalModel(id string) (*model.LogicalModel, error)
	AdminSystemChannel(id string) (*model.ModelChannel, error)
	NextPrefixedID(prefix string) (string, error)
}

type CapabilityPort interface {
	NormalizeSpec(CapabilitySpec) (CapabilitySpec, error)
	DecodeSpec(raw string) (CapabilitySpec, error)
	DecodeDefaults(raw string, spec CapabilitySpec) (map[string]any, error)
	SpecForChannelModel(model.ChannelModel) (CapabilitySpec, error)
	DefaultsForChannelModel(model.ChannelModel, CapabilitySpec) (map[string]any, error)
	ProjectImageSpec(CapabilitySpec, []CapabilitySpec) CapabilitySpec
}

type Service struct {
	store        Store
	capabilities CapabilityPort
	clock        Clock
}

func NewService(store Store, capabilities CapabilityPort, clocks ...Clock) *Service {
	clock := time.Now
	if len(clocks) > 0 && clocks[0] != nil {
		clock = clocks[0]
	}
	return &Service{store: store, capabilities: capabilities, clock: clock}
}

type preparedRequest struct {
	code          string
	name          string
	capability    string
	sourceModelID string
	pricePolicy   string
	billingMode   string
	spec          CapabilitySpec
	defaults      map[string]any
	enabled       bool
	creating      bool
}

func (s *Service) PrepareBundle(createdBy string, id string, req LogicalModelRequest) (*Bundle, error) {
	prepared, err := s.prepareRequest(&req, id)
	if err != nil {
		return nil, err
	}
	item, err := s.loadBundleItem(id, prepared.creating)
	if err != nil {
		return nil, err
	}
	revision, err := s.newRevision(item, createdBy, prepared)
	if err != nil {
		return nil, err
	}
	if err := s.applyBundleFields(item, req, prepared); err != nil {
		return nil, err
	}
	routes, structural, settlement, protocols, err := s.buildRoutes(item, revision, req.Routes, prepared)
	if err != nil {
		return nil, err
	}
	if err := s.reconcileImageSpec(revision, prepared, structural); err != nil {
		return nil, err
	}
	if err := validateEnabledBundle(prepared, structural, settlement, protocols); err != nil {
		return nil, err
	}
	return &Bundle{Item: item, Revision: revision, Routes: routes, Creating: prepared.creating}, nil
}

func (s *Service) prepareRequest(req *LogicalModelRequest, id string) (*preparedRequest, error) {
	code := strings.ToLower(strings.TrimSpace(req.Code))
	name := strings.TrimSpace(req.Name)
	capability := generation.NormalizeCapability(req.Capability)
	if !logicalModelCodePattern.MatchString(code) {
		return nil, kernel.BadAuthRequest("模型 code 需为 2-80 位小写字母、数字、点、下划线或连字符")
	}
	if name == "" || len([]rune(name)) > 120 {
		return nil, kernel.BadAuthRequest("请填写 1-120 个字符的模型名称")
	}
	creating := strings.TrimSpace(id) == ""
	sourceModelID := sourceChannelID(req.SourceChannelModelID)
	if sourceModelID != "" {
		var err error
		capability, err = s.applySource(req, sourceModelID, creating)
		if err != nil {
			return nil, err
		}
	}
	spec, defaults, err := s.normalizeRequestSpec(req, capability)
	if err != nil {
		return nil, err
	}
	pricePolicy, billingMode, err := normalizePriceMode(req, capability)
	if err != nil {
		return nil, err
	}
	return &preparedRequest{
		code: code, name: name, capability: capability, sourceModelID: sourceModelID,
		pricePolicy: pricePolicy, billingMode: billingMode, spec: spec, defaults: defaults,
		enabled: req.Enabled, creating: creating,
	}, nil
}

func (s *Service) applySource(req *LogicalModelRequest, sourceModelID string, creating bool) (string, error) {
	source, err := s.store.ChannelModel(sourceModelID)
	if err != nil {
		return "", kernel.BadAuthRequest("系统渠道模型不存在")
	}
	if _, err := s.store.AdminSystemChannel(source.ChannelID); err != nil {
		return "", kernel.BadAuthRequest("前台模型只能同步系统渠道模型")
	}
	spec, err := s.capabilities.SpecForChannelModel(*source)
	if err != nil {
		return "", err
	}
	defaults, err := s.capabilities.DefaultsForChannelModel(*source, spec)
	if err != nil {
		return "", err
	}
	return ApplySource(req, *source, spec, defaults, creating), nil
}

func (s *Service) normalizeRequestSpec(req *LogicalModelRequest, capability string) (CapabilitySpec, map[string]any, error) {
	spec, err := s.capabilities.NormalizeSpec(req.CapabilitySpec)
	if err != nil {
		return CapabilitySpec{}, nil, err
	}
	req.CapabilitySpec = spec
	if generation.NormalizeCapability(spec.Capability) != capability {
		return CapabilitySpec{}, nil, kernel.BadAuthRequest("前台模型类型与能力配置不一致")
	}
	defaults, err := NormalizeLogicalDefaults(spec, req.DefaultOptions)
	if err != nil {
		return CapabilitySpec{}, nil, err
	}
	req.DefaultOptions = defaults
	return spec, defaults, nil
}

func normalizePriceMode(req *LogicalModelRequest, capability string) (string, string, error) {
	if hasNegativePrice(req) {
		return "", "", kernel.BadAuthRequest("用户价格不能为负数")
	}
	pricePolicy := strings.TrimSpace(req.PricePolicy)
	if pricePolicy != "channel" && pricePolicy != "unified" {
		return "", "", kernel.BadAuthRequest("请选择跟随供应价格或统一定价")
	}
	billingMode := strings.TrimSpace(req.BillingMode)
	if pricePolicy == "channel" {
		clearLogicalModelPrices(req)
		return pricePolicy, "fixed_request", nil
	}
	if billingMode != "fixed_request" && billingMode != "per_second" && billingMode != "token" {
		return "", "", kernel.BadAuthRequest("前台模型计费方式仅支持按次、按秒或 Token")
	}
	if billingMode == "per_second" && capability != "video" && capability != "audio" {
		return "", "", kernel.BadAuthRequest("只有视频或音频前台模型可以按秒计费")
	}
	if billingMode == "token" {
		if err := validateTokenPrices(capability, req.InputPriceMicrocredits, req.OutputPriceMicrocredits, req.CachedPriceMicrocredits, req.CacheWritePriceMicrocredits); err != nil {
			return "", "", err
		}
	}
	return pricePolicy, billingMode, nil
}

func hasNegativePrice(req *LogicalModelRequest) bool {
	return req.UnitPriceMicrocredits < 0 || req.InputPriceMicrocredits < 0 || req.OutputPriceMicrocredits < 0 ||
		req.CachedPriceMicrocredits < 0 || req.CacheWritePriceMicrocredits < 0
}

func clearLogicalModelPrices(req *LogicalModelRequest) {
	req.UnitPriceMicrocredits = 0
	req.InputPriceMicrocredits = 0
	req.OutputPriceMicrocredits = 0
	req.CachedPriceMicrocredits = 0
	req.CacheWritePriceMicrocredits = 0
}

func validateTokenPrices(capability string, input int64, output int64, cached int64, cacheWrite int64) error {
	if input < 0 || output < 0 || cached < 0 || cacheWrite < 0 {
		return kernel.BadAuthRequest("模型积分价格不能小于 0")
	}
	if capability == "video" && (input != 0 || cached != 0 || cacheWrite != 0) {
		return kernel.BadAuthRequest("视频 Token 仅按视频用量计费，输入和缓存 Token 价格必须为 0")
	}
	maxPrice := int64(1_000_000) * model.CreditScale
	if input > maxPrice || output > maxPrice || cached > maxPrice || cacheWrite > maxPrice {
		return kernel.BadAuthRequest("Token 每百万用量价格不能超过 1,000,000 积分")
	}
	return nil
}

func (s *Service) loadBundleItem(id string, creating bool) (*model.LogicalModel, error) {
	if creating {
		newID, err := s.store.NextPrefixedID("LMODEL")
		if err != nil {
			return nil, err
		}
		return &model.LogicalModel{ID: newID, CreatedAt: s.clock()}, nil
	}
	item, err := s.store.LogicalModel(id)
	if err != nil {
		return nil, err
	}
	if item.ArchivedAt != nil {
		return nil, kernel.BadAuthRequest("前台模型不存在或已删除")
	}
	return item, nil
}

func (s *Service) newRevision(item *model.LogicalModel, createdBy string, prepared *preparedRequest) (*model.LogicalModelRevision, error) {
	revisionID, err := s.store.NextPrefixedID("REVISION")
	if err != nil {
		return nil, err
	}
	specJSON, err := json.Marshal(prepared.spec)
	if err != nil {
		return nil, fmt.Errorf("序列化前台模型能力合同失败：%w", err)
	}
	defaultsJSON, err := json.Marshal(defaultMap(prepared.defaults))
	if err != nil {
		return nil, fmt.Errorf("序列化前台模型默认参数失败：%w", err)
	}
	return &model.LogicalModelRevision{
		ID: revisionID, LogicalModelID: item.ID, CapabilitySpecJSON: string(specJSON),
		DefaultOptionsJSON: string(defaultsJSON), CreatedBy: createdBy, CreatedAt: s.clock(),
	}, nil
}

func (s *Service) applyBundleFields(item *model.LogicalModel, req LogicalModelRequest, prepared *preparedRequest) error {
	item.Code = prepared.code
	item.Name = prepared.name
	item.Icon = strings.TrimSpace(req.Icon)
	item.Description = strings.TrimSpace(req.Description)
	item.Capability = prepared.capability
	if prepared.sourceModelID != "" {
		item.SourceChannelModelID = prepared.sourceModelID
	}
	item.Enabled = req.Enabled
	item.SortOrder = req.SortOrder
	item.PricePolicy = prepared.pricePolicy
	item.BillingMode = prepared.billingMode
	applyLogicalModelPrices(item, req)
	if req.LegacyModelIDs != nil {
		legacyJSON, err := json.Marshal(NormalizeLegacyModelIDs(req.LegacyModelIDs))
		if err != nil {
			return err
		}
		item.LegacyModelIDsJSON = string(legacyJSON)
	}
	item.UpdatedAt = s.clock()
	return nil
}

func applyLogicalModelPrices(item *model.LogicalModel, req LogicalModelRequest) {
	item.UnitPriceMicrocredits = req.UnitPriceMicrocredits
	item.InputPriceMicrocredits = req.InputPriceMicrocredits
	item.OutputPriceMicrocredits = req.OutputPriceMicrocredits
	item.CachedPriceMicrocredits = req.CachedPriceMicrocredits
	item.CacheWritePriceMicrocredits = req.CacheWritePriceMicrocredits
}

func (s *Service) buildRoutes(item *model.LogicalModel, revision *model.LogicalModelRevision, inputs []LogicalRouteRequest, prepared *preparedRequest) ([]model.LogicalModelRoute, []CapabilitySpec, []CapabilitySpec, []model.ChannelInterfaceType, error) {
	routes := make([]model.LogicalModelRoute, 0, len(inputs))
	seen := make(map[string]bool, len(inputs))
	structural := make([]CapabilitySpec, 0, len(inputs))
	settlement := make([]CapabilitySpec, 0, len(inputs))
	protocols := make([]model.ChannelInterfaceType, 0, len(inputs))
	for _, input := range inputs {
		channelModelID := strings.TrimSpace(input.ChannelModelID)
		if channelModelID == "" || seen[channelModelID] {
			return nil, nil, nil, nil, kernel.BadAuthRequest("供应线路必须选择不重复的渠道模型")
		}
		seen[channelModelID] = true
		facts, err := s.routeFacts(channelModelID, input, prepared)
		if err != nil {
			return nil, nil, nil, nil, err
		}
		if input.Enabled {
			protocols = append(protocols, facts.channelModel.Protocol)
		}
		if prepared.enabled && input.Enabled && facts.channelModel.Enabled {
			structural = append(structural, facts.spec)
			if prepared.pricePolicy != "channel" || facts.channelModel.PriceConfigured {
				settlement = append(settlement, facts.spec)
			}
		}
		route, err := s.newLogicalRoute(input, facts.channelModel.ID)
		if err != nil {
			return nil, nil, nil, nil, err
		}
		routes = append(routes, route)
	}
	return routes, structural, settlement, protocols, nil
}

type routeFacts struct {
	channelModel model.ChannelModel
	spec         CapabilitySpec
}

func (s *Service) routeFacts(channelModelID string, input LogicalRouteRequest, prepared *preparedRequest) (*routeFacts, error) {
	channelModel, err := s.store.ChannelModel(channelModelID)
	if err != nil {
		return nil, kernel.BadAuthRequest("供应线路引用的渠道模型不存在")
	}
	spec, err := s.capabilities.SpecForChannelModel(*channelModel)
	if err != nil {
		return nil, err
	}
	if generation.NormalizeCapability(spec.Capability) != prepared.capability {
		return nil, kernel.BadAuthRequest("供应线路能力类型与前台模型不一致")
	}
	if err := validateRouteWeight(input, prepared); err != nil {
		return nil, err
	}
	if _, err := s.store.AdminSystemChannel(channelModel.ChannelID); err != nil {
		return nil, kernel.BadAuthRequest("供应线路只能选择系统渠道模型")
	}
	return &routeFacts{channelModel: *channelModel, spec: spec}, nil
}

func validateRouteWeight(input LogicalRouteRequest, prepared *preparedRequest) error {
	if prepared.enabled && input.Enabled && input.Weight <= 0 {
		return kernel.BadAuthRequest("启用供应线路的同级权重必须大于 0")
	}
	if input.Weight < 0 {
		return kernel.BadAuthRequest("供应线路的同级权重不能为负数")
	}
	return nil
}

func (s *Service) newLogicalRoute(input LogicalRouteRequest, channelModelID string) (model.LogicalModelRoute, error) {
	routeID, err := s.store.NextPrefixedID("ROUTE")
	if err != nil {
		return model.LogicalModelRoute{}, err
	}
	now := s.clock()
	return model.LogicalModelRoute{
		ID: routeID, ChannelModelID: channelModelID, Enabled: input.Enabled,
		Priority: input.Priority, Weight: input.Weight, CreatedAt: now, UpdatedAt: now,
	}, nil
}

func (s *Service) reconcileImageSpec(revision *model.LogicalModelRevision, prepared *preparedRequest, structural []CapabilitySpec) error {
	rawSpec := prepared.spec
	if generation.NormalizeCapability(rawSpec.Capability) != "image" || len(structural) == 0 {
		return nil
	}
	reconciled := s.capabilities.ProjectImageSpec(rawSpec, structural)
	if reconciled.ImageParameters == nil {
		return nil
	}
	if err := ValidateProductSpecWithinRoutes(rawSpec, structural); err != nil {
		return err
	}
	encoded, err := json.Marshal(reconciled)
	if err != nil {
		return err
	}
	revision.CapabilitySpecJSON = string(encoded)
	prepared.spec = reconciled
	return nil
}

func validateEnabledBundle(prepared *preparedRequest, structural []CapabilitySpec, settlement []CapabilitySpec, protocols []model.ChannelInterfaceType) error {
	if prepared.pricePolicy == "unified" && prepared.billingMode == "token" && !SupportsLogicalModelTokenBilling(prepared.capability, protocols) {
		return kernel.BadAuthRequest("Token 计费仅支持文本和视频前台模型")
	}
	if !prepared.enabled {
		return nil
	}
	if len(structural) == 0 {
		return kernel.BadAuthRequest("启用前台模型前至少需要一条已启用的供应线路")
	}
	if err := ValidateProductSpecWithinRoutes(prepared.spec, structural); err != nil {
		return err
	}
	if message := LogicalModelAvailabilityError(prepared.pricePolicy, prepared.spec, structural, settlement); message != "" {
		return kernel.BadAuthRequest(message)
	}
	return nil
}

func (s *Service) AdminModels() ([]AdminLogicalModel, error) {
	items, err := s.store.LogicalModels(true)
	if err != nil {
		return nil, err
	}
	graphs, err := s.store.LogicalModelGraphs(items, true)
	if err != nil {
		return nil, err
	}
	channels, err := s.adminSystemChannels(graphs)
	if err != nil {
		return nil, err
	}
	return BuildAdminModels(items, graphs, channels, s.capabilities), nil
}

func (s *Service) AdminModel(id string) (*AdminLogicalModel, error) {
	item, err := s.store.LogicalModel(id)
	if err != nil {
		return nil, err
	}
	items := []model.LogicalModel{*item}
	graphs, err := s.store.LogicalModelGraphs(items, true)
	if err != nil {
		return nil, err
	}
	channels, err := s.adminSystemChannels(graphs)
	if err != nil {
		return nil, err
	}
	models := BuildAdminModels(items, graphs, channels, s.capabilities)
	if len(models) == 0 {
		return nil, ErrModelNotFound
	}
	return &models[0], nil
}

func (s *Service) adminSystemChannels(graphs map[string]*Graph) ([]model.ModelChannel, error) {
	ids := graphChannelIDs(graphs)
	return s.store.SystemChannelsByIDs(ids, true)
}

func BuildAdminModels(items []model.LogicalModel, graphs map[string]*Graph, channels []model.ModelChannel, capabilities CapabilityPort) []AdminLogicalModel {
	systemChannelByID := make(map[string]model.ModelChannel, len(channels))
	for _, channel := range channels {
		systemChannelByID[channel.ID] = channel
	}
	result := make([]AdminLogicalModel, 0, len(items))
	for _, item := range items {
		graph := graphs[item.ID]
		if graph == nil || graph.Revision == nil {
			continue
		}
		admin, err := BuildAdminLogicalModel(item, graph, systemChannelByID, capabilities)
		if err != nil {
			result = append(result, invalidAdminLogicalModel(item, graph, err))
			continue
		}
		result = append(result, *admin)
	}
	return result
}

func invalidAdminLogicalModel(item model.LogicalModel, graph *Graph, err error) AdminLogicalModel {
	return AdminLogicalModel{
		PublicLogicalModel: PublicLogicalModel{ID: item.ID, Code: item.Code, Name: item.Name, Capability: item.Capability, Available: false},
		Enabled:            item.Enabled, ActiveRevisionID: graph.Revision.ID, RevisionVersion: graph.Revision.Version,
		ConfigurationError: err.Error(), Routes: []AdminLogicalRoute{},
	}
}

func BuildAdminLogicalModel(item model.LogicalModel, graph *Graph, systemChannelByID map[string]model.ModelChannel, capabilities CapabilityPort) (*AdminLogicalModel, error) {
	productSpec, err := capabilities.DecodeSpec(graph.Revision.CapabilitySpecJSON)
	if err != nil {
		return nil, err
	}
	channelModelByID := channelModelsByID(graph.ChannelModels)
	admin := AdminLogicalModel{
		PublicLogicalModel: publicLogicalModelWithoutRoutes(item, productSpec),
		Enabled:            item.Enabled, ActiveRevisionID: graph.Revision.ID, RevisionVersion: graph.Revision.Version,
		Routes: []AdminLogicalRoute{},
	}
	projectionRoutes, err := adminRoutes(&admin, graph.Routes, channelModelByID, systemChannelByID, item, capabilities)
	if err != nil {
		return nil, err
	}
	productSpec = CapabilitySpecWithRoutePresets(productSpec, allAdminRouteSpecs(admin.Routes), capabilities.ProjectImageSpec)
	defaults, err := capabilities.DecodeDefaults(graph.Revision.DefaultOptionsJSON, productSpec)
	if err != nil {
		return nil, err
	}
	admin.PublicLogicalModel = ProjectPublicLogicalModel(CatalogModel{
		Model: item, Revision: *graph.Revision, ProductSpec: productSpec, Defaults: defaults, Routes: projectionRoutes,
	}, false, capabilities.ProjectImageSpec)
	admin.CapabilitySpec = productSpec
	admin.DefaultOptions = defaults
	structural := adminRouteSpecs(admin.Routes, true)
	settlement := adminRouteSpecs(admin.Routes, false)
	admin.ConfigurationError = LogicalModelConfigurationError(productSpec, structural)
	admin.AvailabilityError = LogicalModelAvailabilityError(item.PricePolicy, productSpec, structural, settlement)
	admin.Available = len(settlement) > 0 && admin.ConfigurationError == "" && admin.AvailabilityError == ""
	return &admin, nil
}

func publicLogicalModelWithoutRoutes(item model.LogicalModel, productSpec CapabilitySpec) PublicLogicalModel {
	return ProjectPublicLogicalModel(CatalogModel{
		Model: item, ProductSpec: productSpec, Defaults: map[string]any{},
	}, false, nil)
}

func channelModelsByID(channelModels []model.ChannelModel) map[string]model.ChannelModel {
	result := make(map[string]model.ChannelModel, len(channelModels))
	for _, channelModel := range channelModels {
		result[channelModel.ID] = channelModel
	}
	return result
}

func adminRoutes(admin *AdminLogicalModel, routes []model.LogicalModelRoute, channelModels map[string]model.ChannelModel, systemChannels map[string]model.ModelChannel, item model.LogicalModel, capabilities CapabilityPort) ([]CatalogRoute, error) {
	projection := make([]CatalogRoute, 0, len(routes))
	for _, route := range routes {
		channelModel, ok := channelModels[route.ChannelModelID]
		if !ok {
			return nil, errors.New("供应线路引用的渠道模型不存在")
		}
		spec, err := capabilities.SpecForChannelModel(channelModel)
		if err != nil {
			return nil, err
		}
		_, channelOK := systemChannels[channelModel.ChannelID]
		structural := route.Enabled && route.Weight > 0 && channelModel.Enabled && channelOK
		available := structural && adminBillingAvailable(item, channelModel)
		if structural {
			projection = append(projection, CatalogRoute{Route: route, CapabilitySpec: spec, ChannelModel: channelModel})
		}
		admin.Routes = append(admin.Routes, AdminLogicalRoute{
			ID: route.ID, ChannelModelID: channelModel.ID, ChannelID: channelModel.ChannelID,
			ChannelModelKey: channelModel.ModelKey, ChannelModelName: channelModel.DisplayName,
			Enabled: route.Enabled, Priority: route.Priority, Weight: route.Weight,
			Available: available, structurallyAvailable: structural, CapabilitySpec: spec,
		})
	}
	return projection, nil
}

func adminBillingAvailable(item model.LogicalModel, channelModel model.ChannelModel) bool {
	return (item.PricePolicy != "unified" || item.BillingMode != "token" || SupportsTokenBilling(item.Capability, channelModel.Protocol)) &&
		(item.PricePolicy != "channel" || channelModel.PriceConfigured)
}

func adminRouteSpecs(routes []AdminLogicalRoute, structural bool) []CapabilitySpec {
	result := make([]CapabilitySpec, 0, len(routes))
	for _, route := range routes {
		if (structural && route.structurallyAvailable) || (!structural && route.Available) {
			result = append(result, route.CapabilitySpec)
		}
	}
	return result
}

func allAdminRouteSpecs(routes []AdminLogicalRoute) []CapabilitySpec {
	result := make([]CapabilitySpec, 0, len(routes))
	for _, route := range routes {
		result = append(result, route.CapabilitySpec)
	}
	return result
}

func LogicalModelConfigurationError(product CapabilitySpec, routes []CapabilitySpec) string {
	if len(routes) == 0 || (len(routes) > 0 && ValidateProductSpecWithinRoutes(product, routes) == nil) {
		return ""
	}
	return "供应线路已无法完整覆盖创作端能力，请调整线路或能力范围"
}

func LogicalModelAvailabilityError(pricePolicy string, product CapabilitySpec, structural []CapabilitySpec, settlement []CapabilitySpec) string {
	if pricePolicy != "channel" || len(structural) == 0 {
		return ""
	}
	if len(settlement) == 0 {
		return "供应线路尚未配置可结算价格，请先完善渠道模型价格"
	}
	if ValidateProductSpecWithinRoutes(product, settlement) != nil {
		return "部分创作端能力只能由未配置价格的渠道模型承接，请完善对应价格"
	}
	return ""
}
