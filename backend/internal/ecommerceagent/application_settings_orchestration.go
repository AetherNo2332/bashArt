package ecommerceagent

import (
	"encoding/json"
	"errors"
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider/text"
)

const ecommerceOrchestrationSettingKey = "ecommerce_agent_orchestration_v1"

// The stage configuration is the administrator's only ecommerce Agent model
// choice. The /ecommerce page resolves its two analysis models from it (see
// AgentSetting): Vision recognises the product and proposes the four
// directions; Director writes the copy, storyboard and image prompts. Marketing
// is the older name of the planning stage: Director may still reuse it, and a
// planning model saved there keeps working. The legacy Enabled flag stays false.
//
// DTOs and the empty-model rule are owned by ecommerceagent; the app keeps the
// catalog validation, persistence and audit.
func (s *CreativeApplication) EcommerceOrchestrationSetting(actor *model.User) (OrchestrationSetting, error) {
	if err := s.ready(); err != nil {
		return OrchestrationSetting{}, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return OrchestrationSetting{}, err
	}
	setting, _, err := s.StoredOrchestrationSetting()
	return setting, err
}

// storedOrchestrationSetting reports whether an administrator has
// saved the stage configuration; until then the legacy choice still applies.
func (s *CreativeApplication) StoredOrchestrationSetting() (OrchestrationSetting, bool, error) {
	if err := s.ready(); err != nil {
		return OrchestrationSetting{}, false, err
	}
	row, err := s.repo.SystemSetting(ecommerceOrchestrationSettingKey)
	if errors.Is(err, ErrCreativeNotFound) {
		return OrchestrationSetting{Version: 1}, false, nil
	}
	if err != nil {
		return OrchestrationSetting{}, false, err
	}
	var setting OrchestrationSetting
	if err := json.Unmarshal([]byte(row.ValueJSON), &setting); err != nil {
		return OrchestrationSetting{}, false, err
	}
	if setting.Version != 1 || setting.Enabled {
		return OrchestrationSetting{}, false, kernel.BadAuthRequest("电商 Agent 阶段模型配置版本无效")
	}
	return setting, true, nil
}

func (s *CreativeApplication) UpdateEcommerceOrchestrationSetting(actor *model.User, setting OrchestrationSetting) (OrchestrationSetting, error) {
	if err := s.ready(); err != nil {
		return OrchestrationSetting{}, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return OrchestrationSetting{}, err
	}
	if setting.Version != 1 || setting.Enabled {
		return OrchestrationSetting{}, kernel.BadAuthRequest("电商 Agent 阶段模型配置版本无效")
	}
	catalog, err := s.deps.Models.CreativeModelCatalog(actor)
	if err != nil {
		return OrchestrationSetting{}, err
	}
	// The workbench sends the product images to the recognition task and to the
	// planning task (Director, or the Marketing model it reuses), so every
	// stage that can run must read images.
	roles := []struct {
		name   string
		role   *OrchestrationRole
		reuse  string
		vision bool
	}{
		{"商品识别与视觉方向", &setting.Vision, "", true}, {"整套策划", &setting.Marketing, "", true},
		{"整套策划", &setting.Director, "marketing", true},
	}
	for _, item := range roles {
		if err := s.validateOrchestrationRole(catalog, *item.role, item.name, item.reuse, item.vision); err != nil {
			return OrchestrationSetting{}, err
		}
	}
	if EmptyOrchestrationModel(setting.Vision.Model) {
		return OrchestrationSetting{}, kernel.BadAuthRequest("请选择商品识别与视觉方向主模型")
	}
	if EmptyOrchestrationModel(setting.Marketing.Model) && (setting.Director.Reuse == "marketing" || EmptyOrchestrationModel(setting.Director.Model)) {
		return OrchestrationSetting{}, kernel.BadAuthRequest("请选择整套策划主模型")
	}
	if setting.Director.Reuse == "marketing" && EmptyOrchestrationModel(setting.Marketing.Model) {
		return OrchestrationSetting{}, kernel.BadAuthRequest("整套策划复用的模型已清空，请重新选择整套策划主模型")
	}
	encoded, err := json.Marshal(setting)
	if err != nil {
		return OrchestrationSetting{}, err
	}
	row := model.SystemSetting{Key: ecommerceOrchestrationSettingKey, ValueJSON: string(encoded), UpdatedBy: actor.ID}
	old, err := s.repo.SystemSetting(ecommerceOrchestrationSettingKey)
	if err == nil {
		row.CreatedAt = old.CreatedAt
	} else if !errors.Is(err, ErrCreativeNotFound) {
		return OrchestrationSetting{}, err
	}
	if err := s.repo.SaveSystemSetting(&row); err != nil {
		return OrchestrationSetting{}, err
	}
	if err := s.appendCreativeAudit(actor, "ecommerce_agent.orchestration.update", "system_setting", ecommerceOrchestrationSettingKey, "保存电商 Agent 阶段模型", map[string]any{"version": 1, "vision": setting.Vision.Model, "marketing": setting.Marketing.Model, "director": setting.Director.Model, "directorReuse": setting.Director.Reuse}); err != nil {
		return OrchestrationSetting{}, err
	}
	return setting, nil
}

func (s *CreativeApplication) validateOrchestrationRole(catalog []CreativeCatalogModel, role OrchestrationRole, name, reuse string, vision bool) error {
	if err := text.ValidateLevelRequest(role.ThinkingLevel); err != nil {
		return kernel.BadAuthRequest(name + "的思考等级无效")
	}
	if role.Reuse != "" {
		if role.Reuse != reuse || !EmptyOrchestrationModel(role.Model) || !EmptyOrchestrationModel(role.Fallback) {
			return kernel.BadAuthRequest(name + "的复用配置无效")
		}
		return nil
	}
	for _, choice := range []OrchestrationModel{role.Model, role.Fallback} {
		if EmptyOrchestrationModel(choice) {
			continue
		}
		if err := validateOrchestrationCatalogModel(catalog, choice, vision); err != nil {
			return kernel.BadAuthRequest(name + "：" + err.Error())
		}
		if choice.ChannelModelID != "" {
			channelModel, err := s.repo.ChannelModel(choice.ChannelModelID)
			if err != nil {
				return kernel.BadAuthRequest(name + "：模型已失效")
			}
			matched, err := s.deps.Models.CreativeChannelMatches(channelModel.ID, vision)
			if err != nil || !matched {
				return kernel.BadAuthRequest(name + "：模型不满足所需能力")
			}
		}
	}
	if !EmptyOrchestrationModel(role.Fallback) && (EmptyOrchestrationModel(role.Model) || role.Model == role.Fallback) {
		return kernel.BadAuthRequest(name + "的备用模型必须与主模型不同")
	}
	return nil
}

func validateOrchestrationCatalogModel(catalog []CreativeCatalogModel, choice OrchestrationModel, vision bool) error {
	if strings.TrimSpace(choice.ChannelModelID) != choice.ChannelModelID || strings.TrimSpace(choice.LogicalModelID) != choice.LogicalModelID || (choice.ChannelModelID == "") == (choice.LogicalModelID == "") {
		return kernel.BadAuthRequest("请选择唯一的目录模型")
	}
	for _, item := range catalog {
		if choice.ChannelModelID != "" && item.Channel && item.ID == choice.ChannelModelID {
			if !item.Available || item.Capability != "text" {
				return kernel.BadAuthRequest("模型不可用或不是文本模型")
			}
			if vision && item.ImageMax < 1 {
				return kernel.BadAuthRequest("图片输入能力未知或不可用")
			}
			return nil
		}
		if choice.LogicalModelID != "" && !item.Channel && item.ID == choice.LogicalModelID && item.Available && item.Capability == "text" {
			if vision && item.ImageMax < 1 {
				return kernel.BadAuthRequest("图片输入能力未知或不可用")
			}
			return nil
		}
	}
	return kernel.BadAuthRequest("模型不在当前账号可用目录中")
}
