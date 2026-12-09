package shortplay

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"

	"yingce/backend/internal/production"
)

// 短剧设置保存：分步骤模型、参考图方案、风格与语言。
// 画幅权威在 projects 容器行；请求里的 aspectRatio 被覆盖成容器值。

// UpdateSettings 校验并整份保存设置。
func (s *Service) UpdateSettings(userID, projectID string, raw json.RawMessage) (SettingsUpdateResult, error) {
	if err := s.runtimeAvailable(); err != nil {
		return SettingsUpdateResult{}, err
	}
	owner, err := s.RowForUser(userID, projectID)
	if err != nil {
		return SettingsUpdateResult{}, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return SettingsUpdateResult{}, validation("设置不能为空")
	}
	var incoming Settings
	if err := json.Unmarshal(raw, &incoming); err != nil {
		return SettingsUpdateResult{}, validation("设置格式无效：" + err.Error())
	}
	next := incoming.Normalized()
	project, err := s.store.ProjectForUser(owner.UserID, owner.ProjectID)
	if err != nil {
		return SettingsUpdateResult{}, err
	}
	next.AspectRatio = firstNonEmpty(strings.TrimSpace(project.AspectRatio), production.AspectRatios[0])
	if !production.ValidAspectRatio(next.AspectRatio) {
		next.AspectRatio = production.AspectRatios[0]
	}
	if problem := production.ValidateAssetPrompts(next.Assets); problem != "" {
		return SettingsUpdateResult{}, validation(problem)
	}
	if err := s.validateModels(userID, next.Models); err != nil {
		return SettingsUpdateResult{}, err
	}
	if err := s.validateImageSettings(next.Models, next.Assets); err != nil {
		return SettingsUpdateResult{}, err
	}
	if _, err := s.writingSkill(userID, next.ExtractSkill); err != nil {
		return SettingsUpdateResult{}, err
	}
	encoded, err := next.Encode()
	if err != nil {
		return SettingsUpdateResult{}, err
	}
	if err := s.store.UpdateShortplaySettings(owner.ID, encoded); err != nil {
		return SettingsUpdateResult{}, err
	}
	// 投影「默认图片模型」到容器行；失败只记日志，设置本身已保存。
	if err := s.store.UpdateProjectDefaultImageModel(owner.UserID, owner.ProjectID, DefaultImageModelText(next.Models)); err != nil {
		slog.Warn("短剧默认图片模型投影失败，设置本身已保存",
			"projectId", owner.ProjectID, "shortplayId", owner.ID, "error", err)
	}
	return SettingsUpdateResult{SettingsJSON: encoded}, nil
}

// validateModels 只接受当前用户可用目录里的模型。
func (s *Service) validateModels(userID string, models Models) error {
	for _, item := range []struct {
		capability string
		choice     ModelChoice
	}{
		{"text", models.Text},
		{"text", models.BibleText},
		{"image", models.Image},
		{"image", models.CharacterImage},
		{"image", models.PropImage},
		{"image", models.SceneImage},
		{"audio", models.Audio},
	} {
		if item.choice.Empty() {
			continue
		}
		if err := s.runtime.RequireModel(userID, item.capability, item.choice); err != nil {
			return err
		}
	}
	return nil
}

// validateImageSettings 确认角色、道具、场景的图片模型能按该类画幅与档位出图。
func (s *Service) validateImageSettings(models Models, settings production.AssetSettings) error {
	for _, kind := range AssetKinds {
		choice := models.ImageFor(kind)
		if choice.Empty() {
			continue
		}
		request := s.runtime.ImageRequest(choice, AssetImageRatio(settings, kind), settings.ResolutionFor(kind))
		if request.Issue != "" {
			return validation(AssetKindLabel(kind) + "参考图设置与图片模型不匹配：" + request.Issue)
		}
	}
	return nil
}

// writingSkill 读取资产提取选定的写作技能；技能不可读时报错。
func (s *Service) writingSkill(userID string, ref *SkillRef) (*production.WritingSkill, error) {
	if ref == nil {
		return nil, nil
	}
	return s.runtime.WritingSkill(userID, ref)
}
