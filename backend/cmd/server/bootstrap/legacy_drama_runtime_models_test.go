package bootstrap

import (
	"encoding/json"
	"errors"
	"strings"
	"yingce/backend/internal/drama"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/production"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
)

type dramaIntegrationModels struct {
	svc    *Host
	repo   *repository.Repository
	skills *skills.Service
}

var _ drama.ModelPort = (*dramaIntegrationModels)(nil)

func (h *dramaIntegrationModels) UserAccess(userID string) (*logicalmodel.Access, error) {
	return h.svc.ModelUserAccess(userID)
}
func (h *dramaIntegrationModels) ModelCatalogStateRaw(a *logicalmodel.Access, raw json.RawMessage) (json.RawMessage, error) {
	return h.svc.ModelRuntime.ModelCatalogStateRaw(a, raw)
}
func (h *dramaIntegrationModels) PublicLogicalModelsStateRaw(a *logicalmodel.Access, raw json.RawMessage) (json.RawMessage, error) {
	return h.svc.ModelRuntime.PublicLogicalModelsStateRaw(a, raw)
}
func (h *dramaIntegrationModels) ResolveTaskLogicalModelStateRaw(a *logicalmodel.Access, id string, raw json.RawMessage, pinned *logicalmodel.PinnedRoute) (json.RawMessage, error) {
	return h.svc.ModelRuntime.ResolveTaskLogicalModelStateRaw(a, id, raw, pinned)
}
func (h *dramaIntegrationModels) RouteCatalogStateRaw() (json.RawMessage, error) {
	return h.svc.ModelRuntime.RouteCatalogStateRaw()
}
func (h *dramaIntegrationModels) QuoteLogicalModelRaw(userID, id string, raw json.RawMessage) (json.RawMessage, error) {
	return h.svc.ModelRuntime.QuoteLogicalModelRaw(userID, id, raw)
}
func (h *dramaIntegrationModels) QuoteChannelModelRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	return h.svc.ModelRuntime.QuoteChannelModelRaw(userID, raw)
}
func (h *dramaIntegrationModels) FrontendModelsEnabled() (bool, error) {
	return h.svc.Platform().FeatureEnabled(platform.FeatureFrontendModels)
}

func (h *dramaIntegrationModels) CapabilityRaw(choice drama.ModelChoice) (json.RawMessage, error) {
	row, err := h.capabilityModel(choice)
	if err != nil {
		return nil, err
	}
	state, err := marshalModelFixtureChannelModel(row)
	if err != nil {
		return nil, err
	}
	// runtimeState uses the model owner's full-state wire, including price and
	// capability fields intentionally excluded from public JSON.
	raw, err := json.Marshal(struct {
		RuntimeState json.RawMessage `json:"runtimeState"`
	}{state})
	if err != nil {
		return nil, err
	}
	return h.svc.ModelRuntime.NormalizedChannelModelCapabilityRaw(raw)
}

func (h *dramaIntegrationModels) capabilityModel(choice drama.ModelChoice) (*model.ChannelModel, error) {
	if choice.LogicalModelID == "" {
		if choice.ChannelID == "" || choice.ModelKey == "" {
			return nil, errors.New("请选择视频模型")
		}
		row, err := h.repo.ChannelModelByKey(choice.ChannelID, choice.ModelKey)
		return row, dramaIntegrationStoreError(err)
	}
	intent := logicalmodel.Intent{Capability: "video"}
	raw, err := json.Marshal(intent)
	if err != nil {
		return nil, err
	}
	raw, err = h.svc.ModelRuntime.ResolveTaskLogicalModelStateRaw(nil, choice.LogicalModelID, raw, nil)
	if err != nil {
		intent.Inputs = map[string]int{"image": 1}
		raw, err = json.Marshal(intent)
		if err != nil {
			return nil, err
		}
		raw, err = h.svc.ModelRuntime.ResolveTaskLogicalModelStateRaw(nil, choice.LogicalModelID, raw, nil)
	}
	if err != nil {
		return nil, err
	}
	selected, err := logicalmodel.DecodeRoutedState(raw)
	if err != nil {
		return nil, err
	}
	if selected == nil {
		return nil, errors.New("视频模型路由不存在")
	}
	return &selected.ChannelModel, nil
}

func (h *dramaIntegrationModels) WritingSkill(userID string, ref *drama.SkillRef, label string) (*production.WritingSkill, error) {
	if ref == nil {
		return nil, nil
	}
	file, err := h.skills.SkillPackageFile(userID, ref.SkillID, ref.Path)
	if err != nil {
		return nil, kernel.BadAuthRequest(label + "技能「" + kernel.FirstNonEmpty(ref.SkillName, ref.SkillID) + "」不可用：" + err.Error())
	}
	if file.Binary || strings.TrimSpace(file.Content) == "" {
		return nil, kernel.BadAuthRequest(label + "技能文件 " + ref.Path + " 不是文本或为空")
	}
	return &production.WritingSkill{Name: kernel.FirstNonEmpty(ref.SkillName, ref.SkillID), Path: ref.Path, Content: file.Content}, nil
}
