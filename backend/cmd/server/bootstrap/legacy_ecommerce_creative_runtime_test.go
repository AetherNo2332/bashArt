package bootstrap

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"yingce/backend/internal/assets"
	agentapp "yingce/backend/internal/ecommerceagent/application"
	"yingce/backend/internal/kernel"

	"gorm.io/gorm"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// The composition root supplies the same catalog, provider and task authorities
// used elsewhere; this adapter owns persistence translation only.
func newEcommerceCreativeTestRuntime(repo *repository.Repository, deps ecommerceagent.CreativeDeps) (*ecommerceagent.CreativeApplication, error) {
	if repo == nil {
		return nil, errors.New("ecommerce creative repository is required")
	}
	return ecommerceagent.NewCreativeApplication(ecommerceCreativeTestStore{repo: repo}, deps)
}

type ecommerceCreativeTestStore struct{ repo *repository.Repository }

var _ ecommerceagent.CreativeStore = ecommerceCreativeTestStore{}

type ecommerceCreativeTestStoreError struct{ cause error }

func (e ecommerceCreativeTestStoreError) Error() string { return e.cause.Error() }
func (e ecommerceCreativeTestStoreError) Unwrap() error { return e.cause }
func (e ecommerceCreativeTestStoreError) Is(target error) bool {
	return target == ecommerceagent.ErrCreativeNotFound
}
func mapEcommerceCreativeTestError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ecommerceCreativeTestStoreError{cause: err}
	}
	return err
}
func (s ecommerceCreativeTestStore) SystemSetting(key string) (*model.SystemSetting, error) {
	row, err := s.repo.SystemSetting(key)
	return row, mapEcommerceCreativeTestError(err)
}
func (s ecommerceCreativeTestStore) SaveSystemSetting(row *model.SystemSetting) error {
	return mapEcommerceCreativeTestError(s.repo.SaveSystemSetting(row))
}
func (s ecommerceCreativeTestStore) LogicalModel(id string) (*ecommerceagent.CreativeLogicalModel, error) {
	row, err := s.repo.LogicalModel(id)
	if err != nil {
		return nil, mapEcommerceCreativeTestError(err)
	}
	return &ecommerceagent.CreativeLogicalModel{ID: row.ID, Enabled: row.Enabled, Archived: row.ArchivedAt != nil}, nil
}
func (s ecommerceCreativeTestStore) ChannelModel(id string) (*ecommerceagent.CreativeChannelModel, error) {
	row, err := s.repo.ChannelModel(id)
	if err != nil {
		return nil, mapEcommerceCreativeTestError(err)
	}
	return &ecommerceagent.CreativeChannelModel{ID: row.ID, ChannelID: row.ChannelID, ModelKey: row.ModelKey, Capability: row.Capability, Enabled: row.Enabled, Deleted: row.DeletedAt.Valid, PriceConfigured: row.PriceConfigured}, nil
}
func (s ecommerceCreativeTestStore) SystemChannelsByIDs(ids []string, disabled bool) ([]ecommerceagent.CreativeChannel, error) {
	rows, err := s.repo.SystemChannelsByIDs(ids, disabled)
	if err != nil {
		return nil, mapEcommerceCreativeTestError(err)
	}
	result := make([]ecommerceagent.CreativeChannel, 0, len(rows))
	for _, row := range rows {
		result = append(result, ecommerceagent.CreativeChannel{Enabled: row.Enabled})
	}
	return result, nil
}
func (s ecommerceCreativeTestStore) SearchEcommerceKnowledgeEntries(category, query string) ([]model.EcommerceKnowledgeEntry, error) {
	return s.repo.SearchEcommerceKnowledgeEntries(category, query)
}
func (s ecommerceCreativeTestStore) EcommerceKnowledgeByIDs(ids []string) ([]model.EcommerceKnowledgeEntry, error) {
	return s.repo.EcommerceKnowledgeByIDs(ids)
}
func (s ecommerceCreativeTestStore) EcommerceKnowledgeSources() ([]model.EcommerceKnowledgeSource, error) {
	return s.repo.EcommerceKnowledgeSources()
}
func (s ecommerceCreativeTestStore) EcommerceRecommendation(userID, id string) (*model.EcommerceCreativeRecommendation, error) {
	row, err := s.repo.EcommerceRecommendation(userID, id)
	return row, mapEcommerceCreativeTestError(err)
}
func (s ecommerceCreativeTestStore) CreateEcommerceRecommendation(row *model.EcommerceCreativeRecommendation) error {
	return mapEcommerceCreativeTestError(s.repo.CreateEcommerceRecommendation(row))
}
func (s ecommerceCreativeTestStore) SelectEcommerceRecommendationStyle(userID, id, directionID, raw string) error {
	return mapEcommerceCreativeTestError(s.repo.SelectEcommerceRecommendationStyle(userID, id, directionID, raw))
}
func (s ecommerceCreativeTestStore) EcommerceAgentAnalysis(userID, signature string) (*model.EcommerceAgentAnalysis, error) {
	row, err := s.repo.EcommerceAgentAnalysis(userID, signature)
	return row, mapEcommerceCreativeTestError(err)
}
func (s ecommerceCreativeTestStore) SaveEcommerceAgentAnalysis(row *model.EcommerceAgentAnalysis) error {
	return mapEcommerceCreativeTestError(s.repo.SaveEcommerceAgentAnalysis(row))
}

// Catalog facts remain projections of the existing group visibility, pricing,
// protocol registry and admission capability authorities.
type ecommerceCreativeTestModels struct{ svc *Host }

var _ ecommerceagent.CreativeModelPort = ecommerceCreativeTestModels{}

func (m ecommerceCreativeTestModels) CreativeModelCatalog(actor *model.User) ([]ecommerceagent.CreativeCatalogModel, error) {
	if m.svc == nil || m.svc.ModelRuntime == nil {
		return nil, kernel.NewAppError(503, "电商模型目录未配置")
	}
	catalog, err := m.svc.ModelCatalogForUser(actor, nil)
	if err != nil {
		return nil, err
	}
	result := make([]ecommerceagent.CreativeCatalogModel, 0, len(catalog.Models))
	for _, channel := range catalog.Channels {
		for _, item := range channel.Models {
			result = append(result, ecommerceagent.CreativeCatalogModel{ID: item.ID, Capability: item.Capability, Available: item.Available, ImageMax: ecommerceCreativeTestImageMax(item.CapabilityConfig), Channel: true})
		}
	}
	for _, raw := range catalog.Models {
		var item PublicLogicalModel
		if err := decodeModelHostJSON(raw, &item); err != nil {
			return nil, err
		}
		result = append(result, ecommerceagent.CreativeCatalogModel{ID: item.ID, Capability: item.Capability, Available: item.Available, ImageMax: item.CapabilitySpec.Inputs["image"].Max})
	}
	return result, nil
}
func (m ecommerceCreativeTestModels) CreativeDefaultVisionModels() ([]ecommerceagent.CreativeCatalogModel, error) {
	if m.svc == nil || m.svc.ModelRuntime == nil {
		return nil, kernel.NewAppError(503, "电商模型目录未配置")
	}
	raw, err := m.svc.ModelRuntime.PublicSystemLogicalModelsRaw()
	if err != nil {
		return nil, err
	}
	var models []PublicLogicalModel
	if err := decodeModelHostJSON(raw, &models); err != nil {
		return nil, err
	}
	result := make([]ecommerceagent.CreativeCatalogModel, 0, len(models))
	for _, item := range models {
		result = append(result, ecommerceagent.CreativeCatalogModel{ID: item.ID, Capability: item.Capability, Available: item.Available, ImageMax: item.CapabilitySpec.Inputs["image"].Max})
	}
	return result, nil
}
func (m ecommerceCreativeTestModels) CreativeChannelMatches(id string, vision bool) (bool, error) {
	if m.svc == nil || m.svc.ModelRuntime == nil {
		return false, kernel.NewAppError(503, "电商模型目录未配置")
	}
	return m.svc.ModelRuntime.EcommerceChannelModelMatchesIntent(id, vision)
}
func ecommerceCreativeTestImageMax(config map[string]any) int {
	text, _ := config["text"].(map[string]any)
	refs, _ := text["references"].(map[string]any)
	return assets.IntValue(refs["maxImages"])
}

// Explicit fixture composition uses the same three domain instances as cmd.
func injectEcommerceCreativeTestRuntime(t *testing.T, s *Host) {
	t.Helper()
	injectModelTestRuntime(t, s)
	if s.EcommerceCreativeApplication != nil {
		return
	}
	if s.EcommerceCatalogRuntime == nil {
		injectEcommerceCatalogTestRuntime(t, s)
	}
	runtime, err := newEcommerceCreativeTestRuntime(s.repo, ecommerceagent.CreativeDeps{
		Models: ecommerceCreativeTestModels{svc: s}, Projects: s.EcommerceCatalogRuntime,
		Knowledge: s.EcommerceCatalogRuntime, Directions: s.EcommerceCatalogRuntime,
		Provider:       ecommerceCreativeTestProvider{svc: s},
		RequireFeature: func() error { return s.Platform().RequireFeature(FeatureEcommerce) }, RequireAdmin: s.RequireAdmin,
		NewID: newID, Audit: func(actor *model.User, action, targetType, targetID, summary string, raw json.RawMessage) error {
			var metadata any
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.UseNumber()
			if err := decoder.Decode(&metadata); err != nil {
				return err
			}
			return s.appendAdminAudit(actor, action, targetType, targetID, summary, metadata)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	s.EcommerceCreativeApplication = runtime
	injectEcommerceAgentTestRuntime(t, s)
}

type ecommerceCreativeTestProvider struct{ svc *Host }

func (p ecommerceCreativeTestProvider) CreativeMode() string {
	if p.svc.EcommerceAgentRuntime == nil {
		return ""
	}
	return p.svc.EcommerceAgentRuntime.CreativeMode()
}
func (p ecommerceCreativeTestProvider) CreativeVisionSession(userID string) (ecommerceagent.CreativeTextSession, error) {
	if p.svc.EcommerceAgentRuntime == nil {
		return ecommerceagent.CreativeTextSession{}, agentapp.ErrUnavailable
	}
	return p.svc.EcommerceAgentRuntime.CreativeVisionSession(userID)
}
func (p ecommerceCreativeTestProvider) CreativeReference(userID, url string) (string, error) {
	if p.svc.EcommerceAgentRuntime == nil {
		return "", agentapp.ErrUnavailable
	}
	return p.svc.EcommerceAgentRuntime.CreativeReference(userID, url)
}

// Legacy private test consumers retain assertions and delegate to the owner.
const ecommerceAgentSettingKey = "ecommerce_agent_planning_model"
const ecommerceOrchestrationSettingKey = "ecommerce_agent_orchestration_v1"
const ecommerceProductAnchor = ecommerceagent.ProductAnchor

var ecommerceWorkbenchPlatform = ecommerceagent.WorkbenchPlatform
var ecommerceFastDirectionsRequest = ecommerceagent.WorkbenchFastDirectionsRequest
var ecommerceWorkbenchDirectionsPrompt = ecommerceagent.WorkbenchDirectionsPrompt
var ecommerceCompactStrategy = ecommerceagent.CompactStrategy
var ecommerceDraftKnowledgeRequest = ecommerceagent.DraftKnowledgeRequest
var ecommerceWorkbenchDirectionsRequest = ecommerceagent.WorkbenchDirectionsRequest

func (s *Host) prepareEcommerceWorkbenchTask(userID string, input map[string]any, prompt string) (string, error) {
	if s.EcommerceCreativeApplication == nil {
		return "", agentapp.ErrUnavailable
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return "", err
	}
	prompt, raw, err = s.EcommerceCreativeApplication.PrepareWorkbenchTask(userID, raw, prompt)
	if err != nil {
		return "", err
	}
	next, err := normalizeTaskInputRawForFixture(raw)
	if err != nil {
		return "", err
	}
	clear(input)
	for key, value := range next {
		input[key] = value
	}
	return prompt, nil
}
func (s *Host) validateEcommerceWorkbenchResult(userID string, input legacyFixtureCanvasGenerationInput, result map[string]any) error {
	return step16TestPostProcessWorkbenchResult(s, userID, input, result)
}
func (s *Host) ecommerceCreativeContext(req ecommerceagent.DirectionsRequest) (string, []model.EcommerceKnowledgeEntry, error) {
	return s.EcommerceCreativeApplication.CreativeContext(req)
}
func (s *Host) retrieveEcommerceKnowledge(req ecommerceagent.DirectionsRequest) (*ecommerceagent.KnowledgeRetrieval, error) {
	return s.EcommerceCreativeApplication.RetrieveKnowledge(req)
}
func (s *Host) storedEcommerceOrchestrationSetting() (ecommerceagent.OrchestrationSetting, bool, error) {
	return s.EcommerceCreativeApplication.StoredOrchestrationSetting()
}

type EcommerceAgentModelRef = ecommerceagent.AgentModelRef
type EcommerceAgentSetting = ecommerceagent.AgentSetting
type EcommerceOrchestrationModel = ecommerceagent.OrchestrationModel
type EcommerceOrchestrationRole = ecommerceagent.OrchestrationRole
type EcommerceOrchestrationSetting = ecommerceagent.OrchestrationSetting
type EcommerceStyleChoice = ecommerceagent.EcommerceStyleChoice

// Exercise the owner's public result boundary instead of restoring its former
// private app method. A complete analysis follows the normal persistence path.
func storeEcommerceTestDirections(s *Host, userID, projectID string, draft legacyFixtureEcommerceDraft, analysis ecommerceagent.Analysis) (*ecommerceagent.DirectionsResponse, error) {
	metadata, err := json.Marshal(map[string]any{
		"ecommerceAgentAdapter": "workbench-v1", "stage": "creative-directions",
		"ecommerceProjectId": projectID, "ecommerceDraft": draft,
	})
	if err != nil {
		return nil, err
	}
	text, err := json.Marshal(analysis)
	if err != nil {
		return nil, err
	}
	result, err := json.Marshal(map[string]string{"text": string(text)})
	if err != nil {
		return nil, err
	}
	updated, err := s.EcommerceCreativeApplication.ValidateWorkbenchResult(userID, ecommerceagent.WorkbenchInput{Metadata: metadata}, result)
	if err != nil {
		return nil, err
	}
	var output struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(updated, &output); err != nil {
		return nil, err
	}
	var response ecommerceagent.DirectionsResponse
	if err := json.Unmarshal([]byte(output.Text), &response); err != nil {
		return nil, err
	}
	return &response, nil
}

func validateOrchestrationCatalogModel(catalog *ModelCatalogResponse, choice EcommerceOrchestrationModel, vision bool) error {
	rows := make([]ecommerceagent.CreativeCatalogModel, 0, len(catalog.Models))
	for _, channel := range catalog.Channels {
		for _, item := range channel.Models {
			rows = append(rows, ecommerceagent.CreativeCatalogModel{ID: item.ID, Available: item.Available, Capability: item.Capability, ImageMax: ecommerceCreativeTestImageMax(item.CapabilityConfig), Channel: true})
		}
	}
	for _, raw := range catalog.Models {
		var item PublicLogicalModel
		if err := decodeModelHostJSON(raw, &item); err != nil {
			return err
		}
		rows = append(rows, ecommerceagent.CreativeCatalogModel{ID: item.ID, Available: item.Available, Capability: item.Capability, ImageMax: item.CapabilitySpec.Inputs["image"].Max})
	}
	return ecommerceagent.ValidateOrchestrationCatalogModel(rows, choice, vision)
}
