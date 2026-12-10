package ecommerceagent

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/ecommerceskills"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var ErrCreativeNotFound = errors.New("ecommerce creative record not found")

type CreativeLogicalModel struct {
	ID       string
	Enabled  bool
	Archived bool
}
type CreativeChannelModel struct {
	ID, ChannelID, ModelKey, Capability string
	Enabled, Deleted, PriceConfigured   bool
}
type CreativeChannel struct{ Enabled bool }
type CreativeCatalogModel struct {
	ID, Capability string
	Available      bool
	ImageMax       int
	Channel        bool
}
type CreativeSkillPolicy struct {
	ID      string
	Enabled bool
}

type CreativeSettingStore interface {
	SystemSetting(string) (*model.SystemSetting, error)
	SaveSystemSetting(*model.SystemSetting) error
	LogicalModel(string) (*CreativeLogicalModel, error)
	ChannelModel(string) (*CreativeChannelModel, error)
	SystemChannelsByIDs([]string, bool) ([]CreativeChannel, error)
}
type CreativeKnowledgeStore interface {
	SearchEcommerceKnowledgeEntries(string, string) ([]model.EcommerceKnowledgeEntry, error)
	EcommerceKnowledgeByIDs([]string) ([]model.EcommerceKnowledgeEntry, error)
	EcommerceKnowledgeSources() ([]model.EcommerceKnowledgeSource, error)
}
type CreativeRecommendationStore interface {
	EcommerceRecommendation(string, string) (*model.EcommerceCreativeRecommendation, error)
	CreateEcommerceRecommendation(*model.EcommerceCreativeRecommendation) error
	SelectEcommerceRecommendationStyle(string, string, string, string) error
	EcommerceAgentAnalysis(string, string) (*model.EcommerceAgentAnalysis, error)
	SaveEcommerceAgentAnalysis(*model.EcommerceAgentAnalysis) error
}
type CreativeStore interface {
	CreativeSettingStore
	CreativeKnowledgeStore
	CreativeRecommendationStore
}

type CreativeModelPort interface {
	CreativeModelCatalog(*model.User) ([]CreativeCatalogModel, error)
	CreativeDefaultVisionModels() ([]CreativeCatalogModel, error)
	CreativeChannelMatches(string, bool) (bool, error)
}
type CreativeProjectPort interface {
	EcommerceProject(string, string) (*model.EcommerceProject, error)
	ValidateEcommercePlan(string, *model.EcommercePlan) error
	ValidateEcommerceReferencePlan(string, ecommercecatalog.Draft, *model.EcommercePlan) error
}
type CreativeKnowledgePort interface {
	ManagedSkillPolicy() ([]CreativeSkillPolicy, error)
	ManagedSkillBlock(ecommercecatalog.Draft, json.RawMessage) (string, []ecommerceskills.ManagedInvocation, error)
	BuiltinKnowledgeFallback([]model.EcommerceKnowledgeSource) []model.EcommerceKnowledgeEntry
}

// A session closes over the already resolved provider configuration; credentials
// and routing authority never become application DTOs.
type CreativeTextSession struct {
	Mode, TextModel string
	Chat            func(context.Context, string, string, string, []string) (json.RawMessage, error)
}
type CreativeProviderPort interface {
	CreativeMode() string
	CreativeVisionSession(string) (CreativeTextSession, error)
	CreativeReference(string, string) (string, error)
}
type CreativeDirectionPort interface {
	RecommendCreativeDirections(string, DirectionsRequest) (json.RawMessage, error)
	SelectCreativeDirection(string, string, string) (json.RawMessage, error)
}
type CreativeDeps struct {
	Models         CreativeModelPort
	Projects       CreativeProjectPort
	Knowledge      CreativeKnowledgePort
	Provider       CreativeProviderPort
	Directions     CreativeDirectionPort
	RequireFeature func() error
	RequireAdmin   func(*model.User) error
	Audit          func(*model.User, string, string, string, string, json.RawMessage) error
	NewID          func() string
}
type CreativeApplication struct {
	repo CreativeStore
	deps CreativeDeps
}

func creativeDependencyMissing(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}
func NewCreativeApplication(store CreativeStore, deps CreativeDeps) (*CreativeApplication, error) {
	runtime := &CreativeApplication{repo: store, deps: deps}
	if err := runtime.ready(); err != nil {
		return nil, err
	}
	return runtime, nil
}
func (s *CreativeApplication) Ready() error { return s.ready() }
func (s *CreativeApplication) ready() error {
	if s == nil {
		return kernel.NewAppError(503, "电商创意服务未配置")
	}
	if creativeDependencyMissing(s.repo) {
		return kernel.NewAppError(503, "电商创意仓储未配置")
	}
	if creativeDependencyMissing(s.deps.Models) || creativeDependencyMissing(s.deps.Projects) || creativeDependencyMissing(s.deps.Knowledge) || creativeDependencyMissing(s.deps.Provider) || creativeDependencyMissing(s.deps.Directions) || s.deps.RequireFeature == nil || s.deps.RequireAdmin == nil || s.deps.Audit == nil || s.deps.NewID == nil {
		return kernel.NewAppError(503, "电商创意服务未配置")
	}
	return nil
}
func (s *CreativeApplication) ecommerceManagedSkillPolicy() (map[string]bool, error) {
	rows, err := s.deps.Knowledge.ManagedSkillPolicy()
	if err != nil {
		return nil, err
	}
	result := make(map[string]bool, len(rows))
	for _, row := range rows {
		result[row.ID] = row.Enabled
	}
	return result, nil
}
func (s *CreativeApplication) ecommerceManagedSkillBlock(draft ecommercecatalog.Draft, strategy map[string]any) (string, []ecommerceskills.ManagedInvocation, error) {
	raw, err := json.Marshal(strategy)
	if err != nil {
		return "", nil, err
	}
	return s.deps.Knowledge.ManagedSkillBlock(draft, raw)
}
func (s *CreativeApplication) ecommerceWorkbenchEnabled() bool {
	mode := s.deps.Provider.CreativeMode()
	return mode == "live" || mode == "mock"
}
func (s *CreativeApplication) ecommerceChatJSON(ctx context.Context, cfg CreativeTextSession, taskID, system, prompt string, images []string, out any) error {
	if cfg.Chat == nil {
		return kernel.NewAppError(503, "电商模型会话未配置")
	}
	raw, err := cfg.Chat(ctx, taskID, system, prompt, images)
	if err != nil {
		return err
	}
	return ParseJSON(string(raw), out)
}

func (s *CreativeApplication) appendCreativeAudit(actor *model.User, action, targetType, targetID, summary string, metadata any) error {
	raw, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	return s.deps.Audit(actor, action, targetType, targetID, summary, raw)
}
func (s *CreativeApplication) recommendCreativeDirections(userID string, req DirectionsRequest) (*DirectionsResponse, error) {
	raw, err := s.deps.Directions.RecommendCreativeDirections(userID, req)
	if err != nil {
		return nil, err
	}
	var out DirectionsResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
func (s *CreativeApplication) selectCreativeDirection(userID, id, directionID string) (*DirectionSelection, error) {
	raw, err := s.deps.Directions.SelectCreativeDirection(userID, id, directionID)
	if err != nil {
		return nil, err
	}
	var out DirectionSelection
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
